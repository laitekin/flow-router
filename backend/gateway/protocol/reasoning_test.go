package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

func decodeObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("invalid json: %v: %s", err, raw)
	}
	return m
}

// 每条消息缩写成 "role|reasoning|content|tool ids"，便于整段比较。
func chatShape(t *testing.T, raw []byte) []string {
	t.Helper()
	var out []string
	for _, item := range decodeObject(t, raw)["messages"].([]any) {
		msg := item.(map[string]any)
		s := msg["role"].(string) + "|"
		if r, ok := msg["reasoning_content"].(string); ok {
			s += r
		}
		s += "|"
		if c, ok := msg["content"].(string); ok {
			s += c
		}
		s += "|"
		if calls, ok := msg["tool_calls"].([]any); ok {
			for _, c := range calls {
				s += c.(map[string]any)["id"].(string) + ","
			}
		}
		if id, ok := msg["tool_call_id"].(string); ok {
			s += id
		}
		out = append(out, s)
	}
	return out
}

func assertShape(t *testing.T, raw []byte, want []string) {
	t.Helper()
	if got := chatShape(t, raw); !reflect.DeepEqual(got, want) {
		t.Fatalf("messages:\n got %q\nwant %q", got, want)
	}
}

const responsesToolHistory = `{"input":[
	{"role":"user","content":"q1"},
	{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"think1"}]},
	{"type":"message","role":"assistant","content":[{"type":"output_text","text":"checking"}]},
	{"type":"function_call","call_id":"a","name":"get","arguments":"{}"},
	{"type":"function_call","call_id":"b","name":"get","arguments":"{}"},
	{"type":"function_call_output","call_id":"a","output":"ra"},
	{"type":"function_call_output","call_id":"b","output":"rb"},
	{"type":"function_call","call_id":"c","name":"get","arguments":"{}"},
	{"type":"function_call_output","call_id":"c","output":"rc"},
	{"type":"reasoning","id":"rs_2","summary":[],"content":[{"type":"reasoning_text","text":"think2"}]},
	{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]},
	{"role":"user","content":"q2"},
	{"type":"reasoning","id":"rs_3","summary":[],"encrypted_content":"opaque"},
	{"type":"function_call","call_id":"d","name":"get","arguments":"{}"},
	{"type":"function_call_output","call_id":"d","output":"rd"}
]}`

func TestResponsesToChat_KeepsReasoningOnToolCalls(t *testing.T) {
	out, err := ResponsesToOpenAIChatRequest([]byte(responsesToolHistory), "deepseek-v4.1-flash", true)
	if err != nil {
		t.Fatal(err)
	}
	assertShape(t, out, []string{
		"user||q1|",
		"assistant|think1|checking|a,b,",
		"tool||ra|a",
		"tool||rb|b",
		// 同一轮里没有新思考的调用，沿用本轮思考
		"assistant|think1||c,",
		"tool||rc|c",
		"assistant|think2|done|",
		// 新一轮不沿用上一轮；只有密文的思考没有明文可带
		"user||q2|",
		"assistant|||d,",
		"tool||rd|d",
	})
}

func TestResponsesToChat_TextBetweenCallAndOutputStaysInOneMessage(t *testing.T) {
	out, err := ResponsesToOpenAIChatRequest([]byte(`{"input":[
		{"role":"user","content":"q"},
		{"type":"function_call","call_id":"a","name":"get","arguments":"{}"},
		{"role":"assistant","content":"note"},
		{"type":"function_call_output","call_id":"a","output":"ra"},
		{"role":"assistant","content":"one"},
		{"role":"assistant","content":"two"}
	]}`), "gpt-x", false)
	if err != nil {
		t.Fatal(err)
	}
	assertShape(t, out, []string{"user||q|", "assistant||note|a,", "tool||ra|a", "assistant||one|", "assistant||two|"})
}

const messagesToolHistory = `{"max_tokens":100,"thinking":{"type":"adaptive"},"output_config":{"effort":"max"},"messages":[
	{"role":"user","content":"q1"},
	{"role":"assistant","content":[
		{"type":"thinking","thinking":"think1","signature":""},
		{"type":"redacted_thinking","data":"x"},
		{"type":"text","text":"checking"},
		{"type":"tool_use","id":"a","name":"get","input":{}}]},
	{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"ra"}]},
	{"role":"assistant","content":[{"type":"tool_use","id":"b","name":"get","input":{}}]},
	{"role":"user","content":[{"type":"tool_result","tool_use_id":"b","content":"rb"}]}
]}`

func TestMessagesToChat_KeepsThinkingAndEffort(t *testing.T) {
	out, err := AnthropicToOpenAIRequest([]byte(messagesToolHistory), "deepseek-v4.1-flash", true)
	if err != nil {
		t.Fatal(err)
	}
	assertShape(t, out, []string{
		"user||q1|",
		"assistant|think1|checking|a,",
		"tool||ra|a",
		"assistant|think1||b,",
		"tool||rb|b",
	})
	if got := decodeObject(t, out)["reasoning_effort"]; got != "xhigh" {
		t.Fatalf("reasoning_effort=%v", got)
	}
}

// OpenAI、Gemini 等 Chat 上游不认识 reasoning_content，不能带过去。
func TestReasoningContentOnlySentToPassbackModels(t *testing.T) {
	fromResponses, err := ResponsesToOpenAIChatRequest([]byte(responsesToolHistory), "gpt-6.3-astra", true)
	if err != nil {
		t.Fatal(err)
	}
	fromMessages, err := AnthropicToOpenAIRequest([]byte(messagesToolHistory), "gemini-3-pro", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range [][]byte{fromResponses, fromMessages} {
		for _, raw := range decodeObject(t, out)["messages"].([]any) {
			if _, ok := raw.(map[string]any)["reasoning_content"]; ok {
				t.Fatalf("unexpected reasoning_content: %s", out)
			}
		}
	}
}

func TestMessagesToChat_Effort(t *testing.T) {
	for body, want := range map[string]any{
		`{"thinking":{"type":"enabled","budget_tokens":32000}}`:              "high",
		`{"thinking":{"type":"adaptive"},"output_config":{"effort":"low"}}`:  "low",
		`{"thinking":{"type":"disabled"},"output_config":{"effort":"high"}}`: nil,
		`{"thinking":{"type":"adaptive"}}`:                                   nil,
		`{}`:                                                                 nil,
	} {
		out, err := AnthropicToOpenAIRequest([]byte(body), "deepseek-v4.1-flash", false)
		if err != nil {
			t.Fatal(err)
		}
		if got := decodeObject(t, out)["reasoning_effort"]; got != want {
			t.Fatalf("%s: got %v want %v", body, got, want)
		}
	}
}
