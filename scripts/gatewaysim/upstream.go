package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// turnRequest 假上游关心的请求字段。
type turnRequest struct {
	Conv  string `json:"prompt_cache_key"`
	Input []struct {
		Content string `json:"content"`
	} `json:"input"`
	size int
}

func (r turnRequest) text() string {
	if len(r.Input) == 0 {
		return ""
	}
	return r.Input[len(r.Input)-1].Content
}

type behavior func(p *pool, w http.ResponseWriter, r *http.Request, req turnRequest)

// 只有 Linux 上的 Go 能用环境变量让被测程序信任测试证书，其他系统退回明文。
const simTLS = runtime.GOOS == "linux"

// pool 一个假上游号池：记录命中数、并发峰值，并像真实上游一样记住哪些对话在自己这里有缓存。
type pool struct {
	name           string
	srv            *httptest.Server
	hits, inflight atomic.Int64
	peak           atomic.Int64
	lastSize       atomic.Int64
	dials          atomic.Int64 // 网关新建了多少条连接
	seq            atomic.Int64
	behave         atomic.Value // behavior

	mu     sync.Mutex
	cached map[string]bool
}

func newPool(name string) *pool {
	p := &pool{name: name, cached: map[string]bool{}}
	p.set(answer)
	p.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req turnRequest
		_ = json.Unmarshal(raw, &req)
		req.size = len(raw)
		p.hits.Add(1)
		p.lastSize.Store(int64(len(raw)))
		n := p.inflight.Add(1)
		defer p.inflight.Add(-1)
		for {
			old := p.peak.Load()
			if n <= old || p.peak.CompareAndSwap(old, n) {
				break
			}
		}
		p.behave.Load().(behavior)(p, w, r, req)
	}))
	p.srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			p.dials.Add(1)
		}
	}
	p.srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	if simTLS { // 与真实上游一样走 HTTPS + HTTP/2
		p.srv.EnableHTTP2 = true
		p.srv.StartTLS()
	} else {
		p.srv.Start()
	}
	return p
}

func (p *pool) set(b behavior) { p.behave.Store(b) }

func sse(w http.ResponseWriter, event string, data map[string]any) {
	data["type"] = event
	raw, _ := json.Marshal(data)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func (p *pool) begin(w http.ResponseWriter) string {
	id := fmt.Sprintf("resp_%s_%d", p.name, p.seq.Add(1))
	w.Header().Set("Content-Type", "text/event-stream")
	sse(w, "response.created", map[string]any{"response": map[string]any{"id": id}})
	sse(w, "response.in_progress", map[string]any{"response": map[string]any{"id": id}})
	return id
}

const answerChunks = 5

// answer 正常回答：约 60ms 首字，5 段文字，带一段加密思考（对话亲和靠它）。
func answer(p *pool, w http.ResponseWriter, r *http.Request, req turnRequest) {
	if !pause(r, 40*time.Millisecond) {
		return
	}
	id := p.begin(w)
	if !pause(r, 20*time.Millisecond) {
		return
	}
	for i := range answerChunks {
		sse(w, "response.output_text.delta", map[string]any{"delta": fmt.Sprintf("%s:%d ", p.name, i)})
		if !pause(r, 10*time.Millisecond) {
			return
		}
	}
	sse(w, "response.output_item.done", map[string]any{"item": map[string]any{"type": "reasoning", "encrypted_content": "enc_" + id}})
	p.mu.Lock()
	hit := p.cached[req.Conv]
	p.cached[req.Conv] = true
	p.mu.Unlock()
	cachedTokens := 0
	if hit {
		cachedTokens = 9500
	}
	sse(w, "response.completed", map[string]any{"response": map[string]any{"id": id, "status": "completed",
		"usage": map[string]any{"input_tokens": 10000, "output_tokens": 50, "input_tokens_details": map[string]any{"cached_tokens": cachedTokens}}}})
}

func pause(r *http.Request, d time.Duration) bool {
	select {
	case <-r.Context().Done():
		return false
	case <-time.After(d):
		return true
	}
}

func failed(w http.ResponseWriter, code, message string) {
	sse(w, "response.failed", map[string]any{"response": map[string]any{"status": "failed", "error": map[string]any{"code": code, "message": message}}})
}

// stallAfterCreated 事故里怪癖线路的表现：接单后一个字不出，到上游自己的期限才报失败。
func stallAfterCreated(p *pool, w http.ResponseWriter, r *http.Request, _ turnRequest) {
	p.begin(w)
	if pause(r, simStall) {
		failed(w, "server_error", "Upstream produced no output before the deadline")
	}
}

// silent 连响应头都不回。
func silent(_ *pool, _ http.ResponseWriter, r *http.Request, _ turnRequest) { pause(r, simStall) }

func status(code int, message string) behavior {
	return func(_ *pool, w http.ResponseWriter, _ *http.Request, _ turnRequest) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"error":{"message":%q}}`, message)
	}
}

// once 前 n 次按 first 表现，之后按 then。
func once(n int64, first, then behavior) behavior {
	var count atomic.Int64
	return func(p *pool, w http.ResponseWriter, r *http.Request, req turnRequest) {
		if count.Add(1) <= n {
			first(p, w, r, req)
			return
		}
		then(p, w, r, req)
	}
}

// every 每 n 次里有一次按 bad 表现；用计数而不是随机数，结果可复现。
func every(n int64, bad, good behavior) behavior {
	var count atomic.Int64
	return func(p *pool, w http.ResponseWriter, r *http.Request, req turnRequest) {
		if count.Add(1)%n == 0 {
			bad(p, w, r, req)
			return
		}
		good(p, w, r, req)
	}
}

// limited 同时超过 max 个请求就回 429，像中转站的并发限制。
func limited(max int64) behavior {
	return func(p *pool, w http.ResponseWriter, r *http.Request, req turnRequest) {
		if p.inflight.Load() > max {
			status(http.StatusTooManyRequests, "Concurrency limit exceeded")(p, w, r, req)
			return
		}
		answer(p, w, r, req)
	}
}

// rejectBad 用户内容含 BAD 就回 400，其余正常。
func rejectBad(p *pool, w http.ResponseWriter, r *http.Request, req turnRequest) {
	if strings.Contains(req.text(), "BAD") {
		status(http.StatusBadRequest, "invalid request")(p, w, r, req)
		return
	}
	answer(p, w, r, req)
}

func contextTooLong(p *pool, w http.ResponseWriter, _ *http.Request, _ turnRequest) {
	p.begin(w)
	failed(w, "context_length_exceeded", "too long")
}

// cutMidway 出了字之后断流。
func cutMidway(p *pool, w http.ResponseWriter, _ *http.Request, _ turnRequest) {
	p.begin(w)
	sse(w, "response.output_text.delta", map[string]any{"delta": p.name + ":0 "})
}
