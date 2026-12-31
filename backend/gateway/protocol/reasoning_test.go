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

type sseFrame struct {
	name string
	data map[string]any
}

func decodeFrames(t *testing.T, frames [][]byte) []sseFrame {
	t.Helper()
	var out []sseFrame
	for _, ev := range parseSSEEvents(string(JoinSSEFrames(frames))) {
		if ev.Data == "[DONE]" {
			continue
		}
		data := decodeObject(t, []byte(ev.Data))
		name, _ := data["type"].(string)
		out = append(out, sseFrame{name, data})
	}
	return out
}

var chatReasoningChunks = []string{
	`{"id":"c1","choices":[{"delta":{"role":"assistant","content":"","reasoning_content":"thi"}}]}`,
	`{"id":"c1","choices":[{"delta":{"reasoning_content":"nk1"}}]}`,
	`{"id":"c1","choices":[{"delta":{"content":"checking"}}]}`,
	`{"id":"c1","choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"get","arguments":"{}"}}]}}]}`,
	`{"id":"c1","choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
	`{"id":"c1","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":80},"completion_tokens_details":{"reasoning_tokens":9}}}`,
}

// 按客户端的方式拼出 content，再带回下一轮，思考必须原样回到 reasoning_content。
func TestChatStreamToMessages_ThinkingRoundTrip(t *testing.T) {
	conv := NewOpenAIToAnthropicStream("deepseek-v4.1-flash")
	var frames [][]byte
	for _, chunk := range chatReasoningChunks {
		frames = append(frames, conv.FeedData(chunk)...)
	}
	frames = append(frames, conv.Close()...)

	var blocks []any
	open := -1
	for _, f := range decodeFrames(t, frames) {
		switch f.name {
		case "content_block_start":
			if index := int(f.data["index"].(float64)); open != -1 || index != len(blocks) {
				t.Fatalf("block %d started while %d open, have %d", index, open, len(blocks))
			}
			open = len(blocks)
			blocks = append(blocks, f.data["content_block"])
		case "content_block_delta":
			block, delta := blocks[open].(map[string]any), f.data["delta"].(map[string]any)
			switch delta["type"] {
			case "thinking_delta":
				block["thinking"] = block["thinking"].(string) + delta["thinking"].(string)
			case "text_delta":
				block["text"] = block["text"].(string) + delta["text"].(string)
			}
		case "content_block_stop":
			if int(f.data["index"].(float64)) != open {
				t.Fatalf("stop %v while %d open", f.data["index"], open)
			}
			open = -1
		}
	}
	if len(blocks) != 3 || open != -1 {
		t.Fatalf("blocks=%v open=%d", blocks, open)
	}
	if _, ok := blocks[0].(map[string]any)["signature"]; !ok {
		t.Fatalf("thinking block without signature: %v", blocks[0])
	}
	next, err := json.Marshal(map[string]any{"messages": []any{
		map[string]any{"role": "assistant", "content": blocks},
	}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := AnthropicToOpenAIRequest(next, "deepseek-v4.1-flash", true)
	if err != nil {
		t.Fatal(err)
	}
	assertShape(t, out, []string{"assistant|think1|checking|a,"})
}

func TestReasoningStreamToResponses_Lifecycle(t *testing.T) {
	chat := NewChatToResponsesStream("deepseek-v4.1-flash")
	var fromChat [][]byte
	for _, chunk := range chatReasoningChunks {
		fromChat = append(fromChat, chat.FeedData(chunk)...)
	}
	fromChat = append(fromChat, chat.Close()...)

	messages := NewAnthropicToResponsesStream("claude-x")
	var fromMessages [][]byte
	for _, data := range []string{
		`{"type":"message_start","message":{"id":"m","model":"claude-x"}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"think1"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_stop"}`,
	} {
		name, _ := decodeObject(t, []byte(data))["type"].(string)
		fromMessages = append(fromMessages, messages.Feed(name, data)...)
	}

	for source, frames := range map[string][][]byte{"chat": fromChat, "messages": fromMessages} {
		var got []string
		var item any
		for _, f := range decodeFrames(t, frames) {
			if f.data["output_index"] != float64(0) {
				continue
			}
			if n := len(got); n == 0 || got[n-1] != f.name {
				got = append(got, f.name)
			}
			if f.name == "response.output_item.done" {
				item = f.data["item"]
			}
		}
		want := []string{
			"response.output_item.added",
			"response.reasoning_summary_part.added",
			"response.reasoning_summary_text.delta",
			"response.reasoning_summary_text.done",
			"response.reasoning_summary_part.done",
			"response.output_item.done",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %v", source, got)
		}
		if text := responsesReasoningText(item.(map[string]any)); text != "think1" {
			t.Fatalf("%s: reasoning=%q", source, text)
		}
	}
}

const chatReasoningResponse = `{"id":"c1","choices":[{"message":{"role":"assistant","content":"checking","reasoning_content":"think1",
	"tool_calls":[{"id":"a","type":"function","function":{"name":"get","arguments":"{}"}}]},"finish_reason":"tool_calls"}],
	"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":80}}}`

func TestChatResponse_NonStreamReasoningRoundTrip(t *testing.T) {
	want := []string{"assistant|think1|checking|a,"}

	resp, err := OpenAIChatToResponsesResponse([]byte(chatReasoningResponse), "deepseek-v4.1-flash")
	if err != nil {
		t.Fatal(err)
	}
	next, _ := json.Marshal(map[string]any{"input": decodeObject(t, resp)["output"]})
	out, err := ResponsesToOpenAIChatRequest(next, "deepseek-v4.1-flash", false)
	if err != nil {
		t.Fatal(err)
	}
	assertShape(t, out, want)

	msg, err := OpenAIToAnthropicResponse([]byte(chatReasoningResponse), "deepseek-v4.1-flash")
	if err != nil {
		t.Fatal(err)
	}
	next, _ = json.Marshal(map[string]any{"messages": []any{
		map[string]any{"role": "assistant", "content": decodeObject(t, msg)["content"]},
	}})
	if out, err = AnthropicToOpenAIRequest(next, "deepseek-v4.1-flash", false); err != nil {
		t.Fatal(err)
	}
	assertShape(t, out, want)
}

func TestMessagesToChat_ToolResultsComeBeforeText(t *testing.T) {
	out, err := AnthropicToOpenAIRequest([]byte(`{"messages":[
		{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"get","input":{}}]},
		{"role":"user","content":[{"type":"text","text":"reminder"},{"type":"tool_result","tool_use_id":"a","content":"ra"}]}
	]}`), "deepseek-v4.1-flash", false)
	if err != nil {
		t.Fatal(err)
	}
	assertShape(t, out, []string{"assistant|||a,", "tool||ra|a", "user||reminder|"})
}

// 拼出 Chat 客户端看到的思考、正文和最后一次用量。
func readChatStream(t *testing.T, frames [][]byte) (reasoning, text string, usage any) {
	t.Helper()
	for _, f := range decodeFrames(t, frames) {
		if u, ok := f.data["usage"]; ok {
			usage = u
		}
		delta, _ := f.data["choices"].([]any)[0].(map[string]any)["delta"].(map[string]any)
		r, _ := delta["reasoning_content"].(string)
		c, _ := delta["content"].(string)
		reasoning, text = reasoning+r, text+c
	}
	return
}

var chatUsageWithCache = map[string]any{
	"prompt_tokens": 100.0, "completion_tokens": 20.0, "total_tokens": 120.0,
	"prompt_tokens_details": map[string]any{"cached_tokens": 80.0},
}

const responsesReasoningBody = `{"id":"r","status":"completed","output":[
	{"type":"reasoning","summary":[{"type":"summary_text","text":"why"}]},
	{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi"}]}],
	"usage":{"input_tokens":100,"output_tokens":20,"input_tokens_details":{"cached_tokens":80}}}`

func TestStreamToChat_KeepsThinkingAndUsage(t *testing.T) {
	for name, tc := range map[string]struct {
		conv interface {
			Feed(string, string) [][]byte
			Close() [][]byte
		}
		events []string
	}{
		"responses": {NewResponsesToOpenAIStream("m"), []string{
			`{"type":"response.created","response":{"id":"r"}}`,
			`{"type":"response.reasoning_summary_text.delta","delta":"why"}`,
			`{"type":"response.output_text.delta","delta":"hi"}`,
			`{"type":"response.completed","response":` + responsesReasoningBody + `}`,
		}},
		"responses, only the final event": {NewResponsesToOpenAIStream("m"), []string{
			`{"type":"response.completed","response":` + responsesReasoningBody + `}`,
		}},
		"messages": {NewAnthropicToOpenAIStream("m"), []string{
			`{"type":"message_start","message":{"id":"r","usage":{"input_tokens":20,"cache_read_input_tokens":80,"output_tokens":1}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"why"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"hi"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":0,"output_tokens":20}}`,
		}},
	} {
		var frames [][]byte
		for _, data := range tc.events {
			frames = append(frames, tc.conv.Feed("", data)...)
		}
		frames = append(frames, tc.conv.Close()...)
		reasoning, text, usage := readChatStream(t, frames)
		if reasoning != "why" || text != "hi" || !reflect.DeepEqual(usage, chatUsageWithCache) {
			t.Fatalf("%s: reasoning=%q text=%q usage=%v", name, reasoning, text, usage)
		}
	}
}

func TestResponseToChat_KeepsThinkingAndUsage(t *testing.T) {
	fromResponses, err := ResponsesToOpenAIChatResponse([]byte(responsesReasoningBody), "m")
	if err != nil {
		t.Fatal(err)
	}
	messagesBody := `{"id":"r","type":"message","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"why","signature":"s"},{"type":"text","text":"hi"}],
		"usage":{"input_tokens":20,"cache_read_input_tokens":80,"output_tokens":20}}`
	fromMessages, err := AnthropicToOpenAIResponse([]byte(messagesBody), "m")
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range [][]byte{fromResponses, fromMessages} {
		m := decodeObject(t, out)
		msg := m["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
		if msg["reasoning_content"] != "why" || msg["content"] != "hi" || !reflect.DeepEqual(m["usage"], chatUsageWithCache) {
			t.Fatalf("got %s", out)
		}
	}

	// Claude 上游 → Responses 客户端也经过这里：输入总数要含缓存
	resp := ConvertResponse(KindOpenAIResponses, KindAnthropic, []byte(messagesBody), "m")
	usage := decodeObject(t, resp)["usage"].(map[string]any)
	if usage["input_tokens"] != 100.0 || usage["input_tokens_details"].(map[string]any)["cached_tokens"] != 80.0 {
		t.Fatalf("usage=%v", usage)
	}
}

// 工具返回的图片（截图、看图工具）放到这一批工具结果后面的 user 消息里。
func TestToolResultImagesToChat(t *testing.T) {
	fromResponses, err := ResponsesToOpenAIChatRequest([]byte(`{"input":[
		{"type":"function_call","call_id":"a","name":"view","arguments":"{}"},
		{"type":"function_call","call_id":"b","name":"view","arguments":"{}"},
		{"type":"function_call_output","call_id":"a","output":[{"type":"input_text","text":"shot"},{"type":"input_image","image_url":"data:image/png;base64,AAAA"}]},
		{"type":"function_call_output","call_id":"b","output":[{"type":"input_image","image_url":"data:image/png;base64,BBBB"}]},
		{"role":"user","content":"next"}
	]}`), "glm-5v-turbo", false)
	if err != nil {
		t.Fatal(err)
	}
	assertShape(t, fromResponses, []string{"assistant|||a,b,", "tool||shot|a", "tool||(image)|b", "user|||", "user||next|"})

	fromMessages, err := AnthropicToOpenAIRequest([]byte(`{"messages":[
		{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"view","input":{}},{"type":"tool_use","id":"b","name":"view","input":{}}]},
		{"role":"user","content":[
			{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"shot"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}]},
			{"type":"tool_result","tool_use_id":"b","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"BBBB"}}]}]}
	]}`), "glm-5v-turbo", false)
	if err != nil {
		t.Fatal(err)
	}
	assertShape(t, fromMessages, []string{"assistant|||a,b,", "tool||shot|a", "tool||(empty)|b", "user|||"})

	for _, out := range [][]byte{fromResponses, fromMessages} {
		images := decodeObject(t, out)["messages"].([]any)[3].(map[string]any)["content"]
		want := []any{
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,BBBB"}},
		}
		if !reflect.DeepEqual(images, want) {
			t.Fatalf("images=%v", images)
		}
	}
}
