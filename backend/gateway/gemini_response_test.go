package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGeminiResponseConversion(t *testing.T) {
	out, ok := openAIChatToGemini([]byte(`{"choices":[{"index":0,"message":{"content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5,"prompt_tokens_details":{"cached_tokens":1}}}`), false)
	if !ok {
		t.Fatal("conversion failed")
	}
	var response struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
			Finish string `json:"finishReason"`
		} `json:"candidates"`
		Usage struct {
			Total  int `json:"totalTokenCount"`
			Cached int `json:"cachedContentTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(out, &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Candidates) != 1 || response.Candidates[0].Content.Parts[0].Text != "hello" || response.Candidates[0].Finish != "STOP" || response.Usage.Total != 5 || response.Usage.Cached != 1 {
		t.Fatalf("unexpected response: %s", out)
	}
}

func TestGeminiStreamConversionHandlesSplitFrames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	w := &geminiResponseWriter{ResponseWriter: c.Writer, stream: true}
	for _, part := range []string{`data: {"choices":[{"index":0,"delta":{"content":"he`, `llo"},"finish_reason":null}]}` + "\n\n", `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n", "data: [DONE]\n\n"} {
		if _, err := w.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	w.finish()
	body := rec.Body.String()
	if !strings.Contains(body, `"text":"hello"`) || !strings.Contains(body, `"finishReason":"STOP"`) || strings.Contains(body, "[DONE]") {
		t.Fatalf("unexpected stream: %s", body)
	}
}

func TestGeminiStreamUsagePreservesCachedTokens(t *testing.T) {
	raw := []byte(`{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":7,"total_tokens":107,"prompt_tokens_details":{"cached_tokens":80}}}`)
	out, ok := openAIChatToGemini(raw, true)
	if !ok || !strings.Contains(string(out), `"cachedContentTokenCount":80`) {
		t.Fatalf("cached usage lost: %s", out)
	}
}
