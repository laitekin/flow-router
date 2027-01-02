package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

var httpClient = &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 512, Proxy: nil}}

// conversation 模拟一段 Codex 对话：每轮都带上历史里的加密思考，并用固定的缓存键。
type conversation struct {
	sc      *scene
	id      string
	history []string
	padding string // 撑大请求体
}

// outcome 用户发出一次请求后看到的结果。
type outcome struct {
	ok      bool
	pool    string        // 回答来自哪个号池
	first   time.Duration // 到第一个字的时间
	total   time.Duration
	status  int
	errCode string
	cached  bool
	broken  string // 回复本身有问题（拼接、乱序、重复），任何情况下都不允许
}

func (c *conversation) send(ctx context.Context, text string) outcome {
	input := make([]map[string]any, 0, len(c.history)+1)
	for _, enc := range c.history {
		input = append(input, map[string]any{"type": "reasoning", "encrypted_content": enc})
	}
	input = append(input, map[string]any{"role": "user", "content": text + c.padding})
	body, _ := json.Marshal(map[string]any{"model": simModel, "stream": true, "store": false, "prompt_cache_key": c.id, "input": input})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.sc.url+"/v1/responses", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+c.sc.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("session_id", c.id)

	var out outcome
	start := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		out.errCode, out.total = "transport", time.Since(start)
		return out
	}
	defer resp.Body.Close()
	out.status = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		out.errCode, out.total = e.Error.Type, time.Since(start)
		return out
	}

	var created, terminals, chunks int
	var enc string
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		data, isData := strings.CutPrefix(scanner.Text(), "data: ")
		if !isData {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
			Item  struct {
				Encrypted string `json:"encrypted_content"`
			} `json:"item"`
			Response struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
				Usage struct {
					Details struct {
						Cached int `json:"cached_tokens"`
					} `json:"input_tokens_details"`
				} `json:"usage"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		if terminals > 0 {
			out.broken = "结束之后还有内容"
		}
		switch ev.Type {
		case "response.created":
			if created++; created > 1 {
				out.broken = "出现两个开头"
			}
		case "response.output_text.delta":
			if created == 0 {
				out.broken = "没有开头就出字"
			}
			if chunks == 0 {
				out.first = time.Since(start)
			}
			from, n, _ := strings.Cut(strings.TrimSpace(ev.Delta), ":")
			if out.pool != "" && out.pool != from {
				out.broken = "两条线路的文字拼在了一起"
			}
			if n != fmt.Sprint(chunks) {
				out.broken = "文字缺失或乱序"
			}
			out.pool = from
			chunks++
		case "response.output_item.done":
			enc = ev.Item.Encrypted
		case "response.completed":
			terminals++
			out.ok = true
			out.cached = ev.Response.Usage.Details.Cached > 0
		case "response.failed":
			terminals++
			out.errCode = ev.Response.Error.Code
		}
	}
	out.total = time.Since(start)
	if out.ok && chunks != answerChunks {
		out.broken = "文字缺失或乱序"
	}
	if out.ok && enc != "" {
		c.history = append(c.history, enc)
	}
	if !out.ok && terminals == 0 && out.errCode == "" {
		out.errCode = "cut"
	}
	c.sc.note(out)
	return out
}

// ask 像用户一样发一轮：失败就重试，最多 tries 次。返回最后结果、失败次数和总耗时。
func (c *conversation) ask(text string, tries int) (out outcome, failures int, took time.Duration) {
	start := time.Now()
	for range tries {
		out = c.send(context.Background(), text)
		if out.ok {
			break
		}
		failures++
		time.Sleep(100 * time.Millisecond)
	}
	return out, failures, time.Since(start)
}

func percentile(ds []time.Duration, p float64) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	return ds[min(len(ds)-1, int(float64(len(ds))*p))]
}
