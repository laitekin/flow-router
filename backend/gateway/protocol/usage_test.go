package protocol

import (
	"reflect"
	"testing"
)

func TestChatToMessages_Usage(t *testing.T) {
	want := map[string]any{
		"input_tokens": 20.0, "output_tokens": 20.0,
		"cache_read_input_tokens": 80.0, "cache_creation_input_tokens": 0.0,
	}

	resp, err := OpenAIToAnthropicResponse([]byte(chatReasoningResponse), "m")
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeObject(t, resp)["usage"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("non-stream usage=%v", got)
	}

	conv := NewOpenAIToAnthropicStream("m")
	for _, chunk := range chatReasoningChunks {
		conv.FeedData(chunk)
	}
	for _, f := range decodeFrames(t, conv.Close()) {
		if f.name == "message_delta" {
			if got := f.data["usage"]; !reflect.DeepEqual(got, want) {
				t.Fatalf("stream usage=%v", got)
			}
			return
		}
	}
	t.Fatal("no message_delta")
}

func TestChatUsageToAnthropic_CacheFields(t *testing.T) {
	for name, tc := range map[string]struct {
		in                           map[string]any
		input, read, created, output int
	}{
		"deepseek":         {map[string]any{"prompt_tokens": 100, "completion_tokens": 5, "prompt_cache_hit_tokens": 60}, 40, 60, 0, 5},
		"cache writes":     {map[string]any{"prompt_tokens": 100, "completion_tokens": 5, "cache_read_input_tokens": 60, "cache_creation_input_tokens": 30}, 10, 60, 30, 5},
		"never below zero": {map[string]any{"prompt_tokens": 10, "cache_read_input_tokens": 60}, 0, 60, 0, 0},
		"missing":          {nil, 0, 0, 0, 0},
	} {
		want := map[string]any{"input_tokens": tc.input, "output_tokens": tc.output, "cache_read_input_tokens": tc.read, "cache_creation_input_tokens": tc.created}
		if got := chatUsageToAnthropic(tc.in); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %v want %v", name, got, want)
		}
	}
}
