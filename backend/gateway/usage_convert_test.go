package gateway

import (
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
)

// 经过 Chat → Responses 转换后，下游读到的用量必须和上游给的一样，否则会多收或少收用户的钱。
func TestChatToResponsesKeepsTheBilledUsage(t *testing.T) {
	for name, usage := range map[string]string{
		"openai":   `{"prompt_tokens":1000,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":900},"completion_tokens_details":{"reasoning_tokens":5}}`,
		"deepseek": `{"prompt_tokens":1000,"completion_tokens":20,"prompt_cache_hit_tokens":900,"prompt_cache_miss_tokens":100}`,
		"both":     `{"prompt_tokens":1000,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":900},"prompt_cache_hit_tokens":1}`,
		"no cache": `{"prompt_tokens":1000,"completion_tokens":20}`,
		"zero hit": `{"prompt_tokens":1000,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":0},"prompt_cache_hit_tokens":0}`,
		"null":     `{"prompt_tokens":1000,"completion_tokens":20,"prompt_tokens_details":null}`,
		"writes":   `{"prompt_tokens":1000,"completion_tokens":20,"cache_read_input_tokens":600,"cache_creation_input_tokens":300}`,
	} {
		t.Run(name, func(t *testing.T) {
			want := ParseOpenAIUsage([]byte(`{"usage":` + usage + `}`))
			if want.InputTokens != 1000 {
				t.Fatalf("bad case: %+v", want)
			}

			stream := protocol.NewChatToResponsesStream("m")
			var last string
			for _, data := range []string{
				`{"id":"c","choices":[{"index":0,"delta":{"role":"assistant","content":"hi"}}]}`,
				`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
				`{"id":"c","choices":[],"usage":` + usage + `}`,
			} {
				for _, frame := range stream.FeedData(data) {
					last = string(frame)
				}
			}
			for _, frame := range stream.Close() {
				if strings.Contains(string(frame), "response.completed") {
					last = string(frame)
				}
			}
			_, data, ok := strings.Cut(last, "data: ")
			if !ok || !strings.Contains(last, "response.completed") {
				t.Fatalf("no completed event: %q", last)
			}
			if got := ParseOpenAIUsage([]byte(data)); got != want {
				t.Errorf("stream: got %+v, want %+v", got, want)
			}

			body, err := protocol.OpenAIChatToResponsesResponse([]byte(`{"id":"c","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":`+usage+`}`), "m")
			if err != nil {
				t.Fatal(err)
			}
			if got := ParseOpenAIUsage(body); got != want {
				t.Errorf("json: got %+v, want %+v", got, want)
			}
		})
	}
}
