package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResponsesToOpenAIStream_FinalOutputDoesNotReplayText(t *testing.T) {
	for _, terminal := range []string{"response.completed", "response.done", "response.incomplete"} {
		for _, deltas := range [][]string{{"ASTRA_", "PRIORITY_OK"}, {"ha ", "ha"}} {
			t.Run(terminal+"/"+strings.Join(deltas, ""), func(t *testing.T) {
				conv := NewResponsesToOpenAIStream("gpt-6-astra")
				frames := conv.Feed("response.created", `{"response":{"id":"r1","model":"gpt-6-astra"}}`)
				for _, delta := range deltas {
					data, err := json.Marshal(map[string]any{"delta": delta})
					if err != nil {
						t.Fatal(err)
					}
					frames = append(frames, conv.Feed("response.output_text.delta", string(data))...)
				}
				status, finish := "completed", "stop"
				if terminal == "response.incomplete" {
					status, finish = "incomplete", "length"
				}
				data, err := json.Marshal(map[string]any{"response": map[string]any{
					"id": "r1", "model": "gpt-6-astra", "status": status,
					"output": []any{map[string]any{"type": "message", "role": "assistant", "content": []any{
						map[string]any{"type": "output_text", "text": strings.Join(deltas, "")},
					}}},
				}})
				if err != nil {
					t.Fatal(err)
				}
				frames = append(frames, conv.Feed(terminal, string(data))...)
				frames = append(frames, conv.Feed(terminal, string(data))...)
				frames = append(frames, conv.Close()...)
				assertResponsesChatText(t, frames, strings.Join(deltas, ""), finish)
			})
		}
	}
}

func TestResponsesToOpenAIStream_FinalOutputFallbackWithoutTextDeltas(t *testing.T) {
	for _, sendRole := range []bool{false, true} {
		t.Run(map[bool]string{false: "completion-only", true: "role-only"}[sendRole], func(t *testing.T) {
			conv := NewResponsesToOpenAIStream("m")
			var frames [][]byte
			if sendRole {
				frames = append(frames, conv.Feed("response.created", `{"response":{"id":"r1","model":"m"}}`)...)
				frames = append(frames, conv.Feed("response.output_text.delta", `{"delta":""}`)...)
			}
			frames = append(frames, conv.Feed("response.completed", `{"response":{"id":"r1","model":"m","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fallback text"}]}]}}`)...)
			frames = append(frames, conv.Close()...)
			assertResponsesChatText(t, frames, "fallback text", "stop")
		})
	}
}

func assertResponsesChatText(t *testing.T, frames [][]byte, wantText, wantFinish string) {
	t.Helper()
	var text strings.Builder
	roles, finishes, done := 0, 0, 0
	for _, frame := range frames {
		data := strings.TrimSpace(strings.TrimPrefix(string(frame), "data: "))
		if data == "[DONE]" {
			done++
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			t.Fatalf("invalid chunk %q: %v", data, err)
		}
		for _, choice := range chunk.Choices {
			text.WriteString(choice.Delta.Content)
			if choice.Delta.Role == "assistant" {
				roles++
			}
			if choice.FinishReason != nil {
				finishes++
				if *choice.FinishReason != wantFinish {
					t.Errorf("finish = %q, want %q", *choice.FinishReason, wantFinish)
				}
			}
		}
	}
	if text.String() != wantText {
		t.Errorf("assembled text = %q, want %q", text.String(), wantText)
	}
	if roles != 1 || finishes != 1 || done != 1 {
		t.Errorf("role/finish/DONE counts = %d/%d/%d, want 1/1/1", roles, finishes, done)
	}
}
