package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
)

// geminiResponseWriter translates the OpenAI response produced by HandleForward
// into the Gemini response format expected by native Gemini clients.
type geminiResponseWriter struct {
	gin.ResponseWriter
	stream bool
	buffer bytes.Buffer
}

func (w *geminiResponseWriter) WriteHeaderNow() {
	if w.stream {
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *geminiResponseWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *geminiResponseWriter) Write(p []byte) (int, error) {
	n := len(p)
	if !w.stream || w.Status() >= 400 {
		_, err := w.buffer.Write(p)
		return n, err
	}
	w.buffer.Write(p)
	for {
		line, err := w.buffer.ReadString('\n')
		if err != nil {
			w.buffer.WriteString(line)
			break
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" || data == "" {
			continue
		}
		converted, ok := openAIChatToGemini([]byte(data), true)
		if !ok {
			continue
		}
		if _, err := fmt.Fprintf(w.ResponseWriter, "data: %s\n\n", converted); err != nil {
			return n, err
		}
	}
	return n, nil
}

func (w *geminiResponseWriter) Flush() {
	if w.stream {
		w.ResponseWriter.Flush()
	}
}

func (w *geminiResponseWriter) finish() {
	if w.Status() >= 400 {
		w.Header().Del("Content-Length")
		_, _ = w.ResponseWriter.Write(w.buffer.Bytes())
		return
	}
	if w.stream {
		return
	}
	converted, ok := openAIChatToGemini(w.buffer.Bytes(), false)
	if !ok {
		w.Header().Del("Content-Length")
		_, _ = w.ResponseWriter.Write(w.buffer.Bytes())
		return
	}
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.ResponseWriter.Write(converted)
}

func openAIChatToGemini(raw []byte, stream bool) ([]byte, bool) {
	var input map[string]any
	if json.Unmarshal(raw, &input) != nil {
		return nil, false
	}
	if _, isError := input["error"]; isError {
		return raw, true
	}
	result := map[string]any{}
	choices, _ := input["choices"].([]any)
	candidates := make([]any, 0, len(choices))
	for _, rawChoice := range choices {
		choice, ok := rawChoice.(map[string]any)
		if !ok {
			continue
		}
		field := "message"
		if stream {
			field = "delta"
		}
		message, _ := choice[field].(map[string]any)
		parts := make([]any, 0, 2)
		if thought, ok := message["reasoning_content"].(string); ok && thought != "" {
			parts = append(parts, map[string]any{"text": thought, "thought": true})
		}
		if content, ok := message["content"].(string); ok && content != "" {
			parts = append(parts, map[string]any{"text": content})
		}
		candidate := map[string]any{"index": choice["index"], "content": map[string]any{"role": "model", "parts": parts}}
		if reason, ok := choice["finish_reason"].(string); ok && reason != "" {
			switch reason {
			case "stop":
				candidate["finishReason"] = "STOP"
			case "length":
				candidate["finishReason"] = "MAX_TOKENS"
			default:
				candidate["finishReason"] = "OTHER"
			}
		}
		if len(parts) > 0 || candidate["finishReason"] != nil || !stream {
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) > 0 {
		result["candidates"] = candidates
	}
	if usage, ok := input["usage"].(map[string]any); ok {
		metadata := map[string]any{
			"promptTokenCount":     usage["prompt_tokens"],
			"candidatesTokenCount": usage["completion_tokens"],
			"totalTokenCount":      usage["total_tokens"],
		}
		if details, ok := usage["prompt_tokens_details"].(map[string]any); ok {
			if cached, exists := details["cached_tokens"]; exists {
				metadata["cachedContentTokenCount"] = cached
			}
		}
		result["usageMetadata"] = metadata
	}
	if len(result) == 0 {
		return nil, false
	}
	converted, err := json.Marshal(result)
	return converted, err == nil
}
