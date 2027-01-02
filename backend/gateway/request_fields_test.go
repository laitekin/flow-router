package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
)

// 以下 old* 是改成一次解析之前的实现，作为对照答案。

func oldRewriteModel(body []byte, model string) []byte {
	var obj map[string]json.RawMessage
	if json.Unmarshal(body, &obj) != nil || obj == nil {
		return body
	}
	obj["model"], _ = json.Marshal(model)
	out, _ := json.Marshal(obj)
	return out
}

func oldRequestReferences(body []byte) map[string]bool {
	var root any
	if json.Unmarshal(body, &root) != nil {
		return nil
	}
	out := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				if s, ok := item.(string); ok && s != "" {
					switch k {
					case "encrypted_content":
						out[contextHash("encrypted", s)] = true
					case "previous_response_id":
						out[contextHash("response", s)] = true
					}
				}
				walk(item)
			}
		case []any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(root)
	return out
}

var nastyStrings = []string{
	"", "plain", "中文 内容", `quote " inside`, `back\slash`, `ends with \`, `\\"`, "line\nbreak\ttab", "emoji 😀", "<b>&amp;</b>",
	`"encrypted_content":"fake"`, `{"model":"fake","previous_response_id":"x"}`, `\"encrypted_content\": \"y\"`, "encrypted_content", "image_generation", "}]{[,:", "\u2028",
}

func randomJSON(r *rand.Rand, depth int) any {
	switch n := r.Intn(9); {
	case n < 3 || depth <= 0:
		return nastyStrings[r.Intn(len(nastyStrings))]
	case n == 3:
		return r.Intn(100000) - 500
	case n == 4:
		return r.Float64() * 1e9
	case n == 5:
		return []any{true, false, nil}[r.Intn(3)]
	case n == 6:
		out := make([]any, r.Intn(4))
		for i := range out {
			out[i] = randomJSON(r, depth-1)
		}
		return out
	default:
		out := map[string]any{}
		keys := append([]string{"type", "name", "tools", "encrypted_content", "previous_response_id", "model", "content", "input"}, nastyStrings...)
		for range r.Intn(5) {
			out[keys[r.Intn(len(keys))]] = randomJSON(r, depth-1)
		}
		return out
	}
}

func randomRequest(r *rand.Rand) []byte {
	req := map[string]any{}
	maybe := func(key string, values ...any) {
		switch r.Intn(4) {
		case 0:
			req[key] = randomJSON(r, 2)
		case 1, 2:
			req[key] = values[r.Intn(len(values))]
		}
	}
	tool := map[string]any{"type": "image_generation"}
	maybe("model", "gpt-6.3-astra", " glm-5 ", "o3-xhigh", "kimi-k3")
	maybe("stream", true, false)
	maybe("service_tier", "fast", "priority", "Flex", "auto", " ")
	maybe("reasoning", map[string]any{"effort": "high"}, map[string]any{"effort": "x-high", "summary": "auto"}, nil)
	maybe("reasoning_effort", "low", "max")
	maybe("output_config", map[string]any{"effort": "medium"})
	maybe("thinking", map[string]any{"type": "enabled"}, map[string]any{"type": "disabled"})
	maybe("n", 3, 2.0)
	maybe("size", "1024x1024")
	maybe("resolution", "720p")
	maybe("duration", 8)
	maybe("tools", []any{tool}, []any{map[string]any{"type": "namespace", "name": "image_gen"}}, []any{map[string]any{"type": "function"}})
	maybe("input", "text", []any{
		map[string]any{"type": "reasoning", "encrypted_content": "gAAAA" + fmt.Sprint(r.Intn(50))},
		map[string]any{"type": "additional_tools", "tools": []any{tool}}, randomJSON(r, 3), randomJSON(r, 3),
	}, []any{map[string]any{"type": " additional_tools ", "tools": randomJSON(r, 3)}, randomJSON(r, 4)})
	maybe("previous_response_id", "resp_1")
	maybe("metadata", randomJSON(r, 4))
	var out []byte
	switch r.Intn(3) {
	case 0:
		out, _ = json.Marshal(req)
	case 1:
		out, _ = json.MarshalIndent(req, " ", "\t")
	default: // 不转义 HTML，贴近真实客户端
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(req)
		out = buf.Bytes()
	}
	if r.Intn(12) == 0 && len(out) > 2 { // 截断或弄坏
		cut := 1 + r.Intn(len(out)-1)
		return append(out[:cut:cut], []string{"", "x", "}"}[r.Intn(3)]...)
	}
	return out
}

func checkRequestFields(t *testing.T, body []byte) {
	t.Helper()
	fields := parseRequestFields(body)
	head := fields.meta()
	if got, want := ExtractModelFromBody(head), ExtractModelFromBody(body); got != want {
		t.Fatalf("model %q, want %q: %s", got, want, body)
	}
	if got, want := ExtractStreamFlag(head), ExtractStreamFlag(body); got != want {
		t.Fatalf("stream %v, want %v: %s", got, want, body)
	}
	gotTier, gotEffort := ExtractMetaFromBody(head)
	wantTier, wantEffort := ExtractMetaFromBody(body)
	if gotTier != wantTier || gotEffort != wantEffort {
		t.Fatalf("meta %q/%q, want %q/%q: %s", gotTier, gotEffort, wantTier, wantEffort, body)
	}
	if got, want := bodyHasThinkingEnabled(head), bodyHasThinkingEnabled(body); got != want {
		t.Fatalf("thinking %v, want %v: %s", got, want, body)
	}
	for _, path := range []string{"/v1/responses", "/v1/images/generations", "/v1/videos/generations"} {
		if got, want := billingInputFromRequest(path, fields.billing()), billingInputFromRequest(path, body); got != want {
			t.Fatalf("%s billing %+v, want %+v: %s", path, got, want, body)
		}
	}
	if !json.Valid(body) {
		return
	}
	var got, want any
	if err := json.Unmarshal(RewriteModelInBody(body, `new "模型"`), &got); err != nil {
		t.Fatalf("rewrite broke the body: %v: %s", err, body)
	}
	_ = json.Unmarshal(oldRewriteModel(body, `new "模型"`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rewrite got %v\nwant %v", got, want)
	}
	hard, soft := splitContextReferences(body, false)
	refs := map[string]bool{}
	for _, ref := range append(hard, soft...) {
		refs[ref] = true
	}
	if old := oldRequestReferences(body); len(refs) != len(old) || (len(old) > 0 && !reflect.DeepEqual(refs, old)) {
		t.Fatalf("references %d, want %d: %s", len(refs), len(old), body)
	}
}

func TestRequestFieldsMatchFullParse(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for range 15000 {
		checkRequestFields(t, randomRequest(r))
	}
	for _, body := range []string{"", "null", "[]", `"s"`, "{}", " { } ", `{"Model":"a"}`, `{"model":"a","model":"b"}`, `{"model":1,"stream":true}`, `{"model":"a"}}`, `{"m\u006fdel":"a"}`, `{"a":1,}`} {
		if body == `{"model":"a","model":"b"}` || body == "null" {
			_ = parseRequestFields([]byte(body)).meta()
			continue
		}
		checkRequestFields(t, []byte(body))
	}
}

func FuzzRequestFields(f *testing.F) {
	f.Add([]byte(`{"model":"a","input":[{"type":"additional_tools"}]}`))
	f.Add([]byte(`{"a\"":"\\","b":[{},[]]}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		// 只查不崩溃、不越界，且改写不会弄坏合法的请求体；重复键的取舍不比较。
		fields := parseRequestFields(body)
		_, _ = fields.meta(), fields.billing()
		splitContextReferences(body, false)
		if fields.ok && !json.Valid(RewriteModelInBody(body, "m")) {
			t.Fatalf("rewrite broke %q", body)
		}
		if dropped, ok := dropField(body, "model"); ok && fields.ok && !json.Valid(dropped) {
			t.Fatalf("drop broke %q", body)
		}
		if fields.ok && (!json.Valid(fields.meta()) || !json.Valid(fields.billing())) {
			t.Fatalf("picked fields are not JSON: %q", body)
		}
	})
}

func TestRewriteKeepsOtherBytes(t *testing.T) {
	body := []byte(`{"z":"<b> & é","model" : "a", "n":1e3}`)
	if got := string(RewriteModelInBody(body, "b")); got != `{"z":"<b> & é","model" : "b", "n":1e3}` {
		t.Fatal(got)
	}
	if same := RewriteModelInBody(body, "a"); &same[0] != &body[0] {
		t.Fatal("an unchanged model must not copy the body")
	}
}

func TestServiceTierRewriteKeepsRequest(t *testing.T) {
	key, body := &storage.GatewayKey{ID: 1}, []byte(`{"input":"hi","service_tier":"fast","model":"gpt-6"}`)
	for rules, want := range map[string]string{
		"":                                   `{"input":"hi","service_tier":"priority","model":"gpt-6"}`,
		`[{"tier":"all","action":"filter"}]`: `{"input":"hi","model":"gpt-6"}`,
	} {
		out, err := (&Runtime{}).applyServiceTierRules(&storage.GatewayGroup{ServiceTierRulesJSON: rules}, key, protocol.KindOpenAIResponses, "gpt-6", parseRequestFields(body))
		if err != nil || string(out) != want {
			t.Fatalf("rules %q: %s %v", rules, out, err)
		}
	}
}

// 对话里的思考块超过上限时要保留最新的：只有它们说明对话现在在哪条线路上。
func TestLongConversationKeepsNewestReferences(t *testing.T) {
	var items []string
	for i := range 300 {
		items = append(items, fmt.Sprintf(`{"type":"reasoning","encrypted_content":"enc%d"}`, i))
	}
	_, soft := splitContextReferences([]byte(`{"input":[`+strings.Join(items, ",")+`]}`), false)
	if len(soft) != maxContextReferences || soft[len(soft)-1] != contextHash("encrypted", "enc299") || soft[0] != contextHash("encrypted", "enc172") {
		t.Fatalf("kept %d references, not the newest", len(soft))
	}
}

func benchmarkBody(size int) []byte {
	var items []map[string]any
	for i := 0; i*2000 < size; i++ {
		items = append(items, map[string]any{"type": "reasoning", "encrypted_content": fmt.Sprint(i) + strings.Repeat("gAAA", 200)},
			map[string]any{"type": "function_call_output", "output": strings.Repeat("line \"x\"\n路径 main.go\t", 50)})
	}
	body, _ := json.Marshal(map[string]any{"model": "gpt-6.3-astra", "stream": true, "input": items})
	return body
}

func BenchmarkRequestFields(b *testing.B) {
	body := benchmarkBody(650_000)
	b.SetBytes(int64(len(body)))
	for range b.N {
		fields := parseRequestFields(body)
		head := fields.meta()
		ExtractModelFromBody(head)
		ExtractStreamFlag(head)
		ExtractMetaFromBody(head)
		bodyHasThinkingEnabled(head)
		billingInputFromRequest("/v1/responses", fields.billing())
		splitContextReferences(body, false)
		RewriteModelInBody(body, "other")
	}
}

func BenchmarkRequestFullParse(b *testing.B) {
	body := benchmarkBody(650_000)
	b.SetBytes(int64(len(body)))
	for range b.N {
		ExtractModelFromBody(body)
		ExtractStreamFlag(body)
		ExtractMetaFromBody(body)
		bodyHasThinkingEnabled(body)
		billingInputFromRequest("/v1/responses", body)
		oldRequestReferences(body)
		oldRewriteModel(body, "other")
	}
}
