package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
)

// pluginGateway 搭一个完整的网关：一个组、一把密钥、按顺序的几个直连渠道。
type pluginGateway struct {
	*Service
	engine *gin.Engine
	secret string
}

func newPluginGateway(t *testing.T, upstreams ...http.HandlerFunc) *pluginGateway {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, cleanup, err := storage.OpenTestDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	cipher, err := crypto.NewCipher("test-secret-test-secret-test-secret")
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(storage.NewGatewayGroups(db), storage.NewGatewayKeys(db), storage.NewGatewayRoutes(db), storage.NewGatewayUsageLogs(db),
		storage.NewModelPriceOverrides(db), storage.NewChannels(db), nil, cipher, nil)
	svc.SetProviders(storage.NewGatewayProviders(db))
	svc.Plugins = plugin.NewManager(plugin.Deps{Repo: storage.NewGatewayPlugins(db), Cipher: cipher, Builtin: plugin.Builtin()})

	yes, one := true, 1
	group, err := svc.Admin.CreateGroup(CreateGroupInput{Name: "g", RetryEnabled: &yes, FailoverEnabled: &yes, FailoverMax: &one})
	if err != nil {
		t.Fatal(err)
	}
	key, err := svc.Admin.CreateKey(CreateKeyInput{GroupID: group.ID, Name: "k"})
	if err != nil {
		t.Fatal(err)
	}
	var routes []RouteInput
	for i, handler := range upstreams {
		srv := httptest.NewServer(handler)
		t.Cleanup(srv.Close)
		p, err := svc.Admin.CreateProvider(CreateProviderInput{Name: string(rune('a' + i)), BaseURL: srv.URL, APIKey: "sk-upstream", UpstreamProtocol: "anthropic", DefaultBillingRate: float64(i + 1)})
		if err != nil {
			t.Fatal(err)
		}
		routes = append(routes, RouteInput{SourceKind: "provider", GatewayProviderID: p.ID, Weight: 1, Enabled: true, RateConvertMode: "raw", RateConvertValue: 1, BillingRateMultiplier: 1, UpstreamProtocol: "auto"})
	}
	if _, err := svc.Admin.SaveRoutes(group.ID, routes); err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	RegisterPublic(engine, svc)
	return &pluginGateway{Service: svc, engine: engine, secret: key.Secret}
}

func (g *pluginGateway) plug(t *testing.T, hooks string) {
	t.Helper()
	id, err := g.Plugins.Install("module.exports = { api: 1, id: 'test.p', name: 'p', version: '1', hooks: { " + hooks + " } }")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Plugins.Save(id, plugin.Settings{Enabled: true, Bindings: []plugin.Binding{{Kind: plugin.BindAll}}}); err != nil {
		t.Fatal(err)
	}
}

func (g *pluginGateway) ask(body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", g.secret)
	req.Header.Set("anthropic-beta", "client-beta")
	rec := httptest.NewRecorder()
	g.engine.ServeHTTP(rec, req)
	return rec
}

const pluginOKBody = `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":3,"output_tokens":4}}`

func TestPluginRejectsBeforeUpstream(t *testing.T) {
	var calls atomic.Int32
	g := newPluginGateway(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); _, _ = io.WriteString(w, pluginOKBody) })
	g.plug(t, `admit(ctx) { if (ctx.model === 'blocked') return { status: 429, type: 'rate_limit_error', message: '满了', retryAfter: 30 } }`)
	rec := g.ask(`{"model":"blocked","messages":[]}`)
	if rec.Code != 429 || rec.Header().Get("Retry-After") != "30" || !strings.Contains(rec.Body.String(), "满了") || calls.Load() != 0 {
		t.Fatalf("%d %v %s calls=%d", rec.Code, rec.Header(), rec.Body, calls.Load())
	}
	if rec := g.ask(`{"model":"ok","messages":[]}`); rec.Code != 200 || calls.Load() != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPluginRejectsWebSocket(t *testing.T) {
	g := newPluginGateway(t)
	g.plug(t, `admit(ctx) { if (ctx.protocol === 'openai_responses' && ctx.body.input === 'x') return '不行' }`)
	srv := httptest.NewServer(g.engine)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/v1/responses",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + g.secret}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.create","model":"m","input":"x"}`)); err != nil {
		t.Fatal(err)
	}
	_, msg, err := conn.Read(ctx)
	if err != nil || !strings.Contains(string(msg), "response.failed") || !strings.Contains(string(msg), "不行") {
		t.Fatalf("%s %v", msg, err)
	}
}

func TestPluginEditsRequestAndSeesResult(t *testing.T) {
	var seen http.Header
	var sent string
	g := newPluginGateway(t, func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		sent = string(raw)
		_, _ = io.WriteString(w, pluginOKBody)
	})
	g.plug(t, `
		request(ctx) {
			delete ctx.body.metadata
			ctx.headers['x-extra'] = ctx.upstream.name
			ctx.headers.authorization = 'stolen'
			delete ctx.headers['anthropic-beta']
			log('headers', Object.keys(ctx.headers).filter(k => /key|auth/.test(k)).length)
		},
		done(ctx) { log('done', ctx.success, ctx.inputTokens, ctx.outputTokens, ctx.upstream.name, ctx.key.name, ctx.attempt) }`)
	if rec := g.ask(`{"model":"m","messages":[],"metadata":{"a":1}}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Contains(sent, "metadata") || seen.Get("X-Extra") != "a" || seen.Get("Anthropic-Beta") != "" || seen.Get("Authorization") != "Bearer sk-upstream" {
		t.Fatalf("body=%s headers=%v", sent, seen)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		list, err := g.Plugins.List()
		if err != nil {
			t.Fatal(err)
		}
		if logs := list[1].Logs; len(logs) == 2 {
			if logs[0].Text != "headers 1" || logs[1].Text != "done true 3 4 a k 1" { // 1 是插件自己刚写的 authorization
				t.Fatalf("%+v", logs)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("done 没有运行")
}

// 上游用 200 返回错误：插件改判后应当换到下一个上游。
func TestPluginResponseTriggersFailover(t *testing.T) {
	g := newPluginGateway(t,
		func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"type":"error","error":{"message":"busy"}}`)
		},
		func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, pluginOKBody) },
	)
	ask := func() string { return g.ask(`{"model":"m","messages":[]}`).Body.String() }
	if body := ask(); !strings.Contains(body, "busy") {
		t.Fatalf("没有插件时应原样返回：%s", body)
	}
	g.plug(t, `response(ctx) { if (ctx.status === 200 && ctx.body.type === 'error') ctx.status = 502 }`)
	if body := ask(); !strings.Contains(body, `"hi"`) {
		t.Fatalf("应换到下一个上游：%s", body)
	}
}

// 上游把每个事件发两遍；开着插件时客户端只收到一份，换协议、用量也都对。
func TestForwardStreamDedupesBoundUpstream(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, data := range []string{
			`{"type":"message_start","message":{"id":"m1","role":"assistant","usage":{"input_tokens":12,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"测试"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"正常"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
			`{"type":"message_stop"}`,
		} {
			name := strings.SplitN(data, `"`, 5)[3]
			for range 2 {
				_, _ = io.WriteString(w, "event: "+name+"\ndata: "+data+"\n\n")
				w.(http.Flusher).Flush()
			}
		}
	}))
	defer upstream.Close()
	g := newPluginGateway(t)
	provider := &storage.GatewayProvider{ID: 3}
	bindings := []plugin.Binding{{Kind: plugin.BindProvider, ID: provider.ID}}

	forward := func(inbound protocol.Kind) (string, streamAttemptResult) {
		rec := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		target := &upstreamTarget{BaseURL: upstream.URL, APIKey: "k", Provider: provider}
		target.Plugin = withUpstream(plugin.Info{Protocol: inbound}, target, protocol.KindAnthropic, "m", 1)
		res := g.forwardStream(c.Request.Context(), c, target,
			"/v1/messages", http.MethodPost, http.Header{}, []byte(`{"stream":true}`),
			inbound, protocol.KindAnthropic, "claude-opus-5-6", inbound != protocol.KindAnthropic, 0)
		if res.Err != nil || res.StreamErr != nil || !res.DownstreamComplete {
			t.Fatalf("%s: %+v", inbound, res)
		}
		return rec.Body.String(), res
	}
	deltas := func(body, text string) int {
		n := 0
		for _, line := range strings.Split(body, "\n") {
			if strings.Contains(line, "delta") && strings.Contains(line, `"`+text+`"`) {
				n++
			}
		}
		return n
	}
	if body, _ := forward(protocol.KindAnthropic); deltas(body, "测试") != 2 {
		t.Fatalf("默认停用，应原样转发：%s", body)
	}
	if err := g.Plugins.Save(plugin.SSEDedupeID, plugin.Settings{Enabled: true, Bindings: bindings}); err != nil {
		t.Fatal(err)
	}
	for _, inbound := range []protocol.Kind{protocol.KindAnthropic, protocol.KindOpenAIChat, protocol.KindOpenAIResponses} {
		body, res := forward(inbound)
		if deltas(body, "测试") != 1 || deltas(body, "正常") != 1 {
			t.Fatalf("%s: %s", inbound, body)
		}
		if res.Tokens.InputTokens != 12 || res.Tokens.OutputTokens != 7 {
			t.Fatalf("%s tokens: %+v", inbound, res.Tokens)
		}
	}
	if err := g.Plugins.Save(plugin.SSEDedupeID, plugin.Settings{Bindings: bindings}); err != nil {
		t.Fatal(err)
	}
	if body, _ := forward(protocol.KindAnthropic); deltas(body, "测试") != 2 {
		t.Fatalf("停用后应立即恢复原样：%s", body)
	}
}
