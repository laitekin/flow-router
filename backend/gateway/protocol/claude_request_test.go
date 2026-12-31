package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestChatToClaude_ThinkingParameters(t *testing.T) {
	type m = map[string]any
	adaptive := func(effort string) m {
		return m{"max_tokens": 4096.0, "thinking": m{"type": "adaptive"}, "output_config": m{"effort": effort}}
	}
	budget := func(n float64) m {
		return m{"max_tokens": max(4096, n+1000), "thinking": m{"type": "enabled", "budget_tokens": n}}
	}
	for _, tc := range []struct {
		model, effort string
		want          m
	}{
		{"claude-opus-5-6", "xhigh", adaptive("xhigh")},
		{"claude-opus-5-6", "minimal", adaptive("low")},
		{"claude-opus-5-6", "none", m{"max_tokens": 4096.0, "output_config": m{"effort": "low"}}},
		{"claude-opus-5-6", "", m{"max_tokens": 4096.0}},
		{"anthropic/claude-opus-4.7", "high", adaptive("high")},
		{"claude-sonnet-5", "medium", adaptive("medium")},
		{"claude-sonnet-4-6", "xhigh", adaptive("high")},
		{"claude-haiku-4-5-20251001", "low", budget(1024)},
		{"claude-sonnet-4-20250514", "high", budget(24000)},
		{"claude-3-7-sonnet-20250219", "none", m{"max_tokens": 4096.0}},
	} {
		body, _ := json.Marshal(m{"reasoning_effort": tc.effort, "messages": []any{m{"role": "user", "content": "q"}}})
		out, err := OpenAIToAnthropicRequest(body, tc.model, false)
		if err != nil {
			t.Fatal(err)
		}
		got := decodeObject(t, out)
		for _, key := range []string{"model", "stream", "messages"} {
			delete(got, key)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %q: got %v want %v", tc.model, tc.effort, got, tc.want)
		}
	}
}

func TestChatToClaude_SamplingParameters(t *testing.T) {
	for _, tc := range []struct {
		model, effort string
		kept          bool
	}{
		{"claude-opus-5-6", "", false},
		{"claude-sonnet-4-6", "", true},
		{"claude-haiku-4-5", "", true},
		{"claude-haiku-4-5", "high", false},
	} {
		body := `{"temperature":0.5,"top_p":0.9,"reasoning_effort":"` + tc.effort + `","messages":[]}`
		out, err := OpenAIToAnthropicRequest([]byte(body), tc.model, false)
		if err != nil {
			t.Fatal(err)
		}
		got := decodeObject(t, out)
		if _, ok := got["temperature"]; ok != tc.kept {
			t.Errorf("%s %q: %s", tc.model, tc.effort, out)
		}
	}
}

func TestChatToClaude_ToolCallWithoutTextHasNoEmptyBlock(t *testing.T) {
	for _, content := range []string{`null`, `""`, `"on it"`} {
		out, err := OpenAIToAnthropicRequest([]byte(`{"messages":[{"role":"user","content":"q"},{"role":"assistant","content":`+content+`,
			"tool_calls":[{"id":"a","type":"function","function":{"name":"g","arguments":"{}"}}]}]}`), "claude-opus-5-6", false)
		if err != nil {
			t.Fatal(err)
		}
		blocks := decodeObject(t, out)["messages"].([]any)[1].(map[string]any)["content"].([]any)
		want := 1
		if content == `"on it"` {
			want = 2
		}
		if len(blocks) != want || blocks[want-1].(map[string]any)["type"] != "tool_use" {
			t.Fatalf("content %s: %v", content, blocks)
		}
	}
}
