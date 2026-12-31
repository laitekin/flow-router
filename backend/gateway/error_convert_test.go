package gateway

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestConvertErrorBody(t *testing.T) {
	const (
		chat, responses, messages = protocol.KindOpenAIChat, protocol.KindOpenAIResponses, protocol.KindAnthropic
		balance                   = `{"code":"INSUFFICIENT_BALANCE","message":"Insufficient account balance"}`
	)
	for name, tc := range map[string]struct {
		status           int
		client, upstream protocolKind
		body, want       string
	}{
		"sub2api shape to messages": {403, messages, chat, balance,
			`{"type":"error","error":{"type":"billing_error","code":"INSUFFICIENT_BALANCE","message":"Insufficient account balance"}}`},
		"sub2api shape to responses": {403, responses, chat, balance,
			`{"error":{"type":"billing_error","code":"INSUFFICIENT_BALANCE","message":"Insufficient account balance"}}`},
		"sub2api shape from claude": {403, chat, messages, `{"code":"GROUP_DELETED","message":"分组已删除"}`,
			`{"error":{"type":"permission_error","code":"GROUP_DELETED","message":"分组已删除"}}`},
		"openai error to messages": {404, messages, responses, `{"error":{"message":"no such model","type":"model_not_found"}}`,
			`{"type":"error","error":{"type":"model_not_found","message":"no such model"}}`},
		"claude error to chat": {529, chat, messages, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			`{"error":{"type":"overloaded_error","message":"Overloaded"}}`},
		"error without type": {429, messages, chat, `{"error":{"message":"slow down","type":null}}`,
			`{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`},
		"string error": {400, messages, chat, `{"error":"bad input"}`,
			`{"type":"error","error":{"type":"invalid_request_error","message":"bad input"}}`},
		"plain text": {503, messages, chat, "Service migration in progress.\n",
			`{"type":"error","error":{"type":"api_error","message":"Service migration in progress."}}`},
		"html page": {502, responses, chat, "<!DOCTYPE html><html>…</html>",
			`{"error":{"type":"api_error","message":"upstream returned HTTP 502"}}`},
		"unknown json": {500, messages, chat, `{"ok":false}`,
			`{"type":"error","error":{"type":"api_error","message":"upstream returned HTTP 500"}}`},
		"openai error stays as is": {400, responses, chat, `{"error":{"message":"bad","type":"x","param":"input"}}`,
			`{"error":{"message":"bad","type":"x","param":"input"}}`},
	} {
		var got, want any
		out := (&Service{}).convertErrorBody(tc.status, []byte(tc.body), tc.client, tc.upstream, true)
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
		_ = json.Unmarshal([]byte(tc.want), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %s want %s", name, out, tc.want)
		}
	}

	if out := (&Service{}).convertErrorBody(403, []byte(balance), messages, messages, false); string(out) != balance {
		t.Fatalf("same protocol must pass through: %s", out)
	}
}

// Messages 客户端 + Chat 上游，走完整的转发流程。
func newChatUpstreamForMessages(t *testing.T, handler http.HandlerFunc) *anthropicTestGateway {
	t.Helper()
	gw := newAnthropicTestGateway(t, nil, handler)
	if err := gw.db.Model(&storage.GatewayRoute{}).Where("id = ?", gw.routeIDs[0]).Update("upstream_protocol", "openai_chat").Error; err != nil {
		t.Fatal(err)
	}
	return gw
}

func TestMessagesClientSeesChatUpstreamError(t *testing.T) {
	for _, stream := range []string{"true", "false"} {
		// 余额不足会让凭据进入冷却，每次用新的网关
		gw := newChatUpstreamForMessages(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"INSUFFICIENT_BALANCE","message":"Insufficient account balance"}`))
		})
		rec := gw.post("", `{"model":"claude-haiku-5-5","max_tokens":10,"stream":`+stream+`,"messages":[{"role":"user","content":"q"}]}`, nil)
		var got struct {
			Type  string
			Error struct{ Type, Message string }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusForbidden || got.Type != "error" || got.Error.Type != "billing_error" || got.Error.Message != "Insufficient account balance" {
			t.Fatalf("stream=%s: %d %s", stream, rec.Code, rec.Body)
		}
	}
}

// 有的上游先回 200，再在流里给一帧没有事件名的 error。
func TestMessagesClientSeesChatStreamError(t *testing.T) {
	gw := newChatUpstreamForMessages(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"error\":{\"message\":\"rate limited by vendor\",\"type\":\"x\"}}\n\ndata: [DONE]\n\n"))
	})
	rec := gw.post("", `{"model":"claude-haiku-5-5","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"q"}]}`, nil)
	body := rec.Body.String()
	if strings.Count(body, "event: error") != 1 || !strings.Contains(body, "rate limited by vendor") || strings.Contains(body, "message_stop") {
		t.Fatalf("body=%s", body)
	}
	var log storage.GatewayUsageLog
	if err := gw.db.Last(&log).Error; err != nil {
		t.Fatal(err)
	}
	if log.Success || !strings.Contains(log.ErrorMessage, "rate limited by vendor") {
		t.Fatalf("success=%v error=%q", log.Success, log.ErrorMessage)
	}
}
