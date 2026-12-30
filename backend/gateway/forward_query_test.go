package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestAnthropicForwardQueryWhitelist(t *testing.T) {
	cases := []struct {
		name, url string
		in, up    protocolKind
		want      string
	}{
		{"beta", "/v1/messages?beta=true", protocol.KindAnthropic, protocol.KindAnthropic, "?beta=true"},
		{"none", "/v1/messages", protocol.KindAnthropic, protocol.KindAnthropic, ""},
		{"empty", "/v1/messages?beta=", protocol.KindAnthropic, protocol.KindAnthropic, ""},
		{"others dropped", "/v1/messages?key=secret&beta=true&x=1", protocol.KindAnthropic, protocol.KindAnthropic, "?beta=true"},
		{"escaped", "/v1/messages?beta=a%26key%3Db", protocol.KindAnthropic, protocol.KindAnthropic, "?beta=a%26key%3Db"},
		{"converted upstream", "/v1/messages?beta=true", protocol.KindAnthropic, protocol.KindOpenAIChat, ""},
		{"openai inbound", "/v1/chat/completions?beta=true", protocol.KindOpenAIChat, protocol.KindAnthropic, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, tc.url, nil)
			if got := anthropicForwardQuery(c, tc.in, tc.up); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
	if got := anthropicForwardQuery(nil, protocol.KindAnthropic, protocol.KindAnthropic); got != "" {
		t.Fatalf("nil context => %q", got)
	}
}

func TestForwardPassesBetaQueryAndKeepsSystemPrompt(t *testing.T) {
	var gotURI, gotBody string
	gw := newAnthropicTestGateway(t, func(g *storage.GatewayGroup) {
		g.SystemPromptRulesJSON = `[{"enabled":true,"text":"gateway prompt","override":true,"key_scope":"all"}]`
	}, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotURI, gotBody = r.URL.RequestURI(), string(b)
		if strings.Contains(gotBody, `"stream":true`) {
			writeAnthropicStream(w, "ok")
			return
		}
		writeAnthropicMessage(w, "ok")
	})
	for _, stream := range []string{"true", "false"} {
		body := `{"model":"` + anthropicTestModel + `","stream":` + stream + `,"messages":[{"role":"user","content":"hi"}]}`
		if rec := gw.post("?beta=true&key=secret", body, nil); rec.Code != http.StatusOK {
			t.Fatalf("stream=%s status=%d body=%s", stream, rec.Code, rec.Body.String())
		}
		if gotURI != "/v1/messages?beta=true" {
			t.Fatalf("stream=%s upstream uri=%q", stream, gotURI)
		}
		if !strings.Contains(gotBody, "gateway prompt") {
			t.Fatalf("stream=%s system prompt not injected: %s", stream, gotBody)
		}
	}
	// 用量里的端点保持干净，完整 URL 才带 query。
	var log storage.GatewayUsageLog
	if err := gw.db.Order("id DESC").First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if log.UpstreamEndpoint != "/v1/messages" || !strings.HasSuffix(log.UpstreamURL, "/v1/messages?beta=true") {
		t.Fatalf("endpoint=%q url=%q", log.UpstreamEndpoint, log.UpstreamURL)
	}
}

func TestCountTokensPassesBetaQuery(t *testing.T) {
	var gotURI string
	gw := newAnthropicTestGateway(t, nil, func(w http.ResponseWriter, r *http.Request) {
		gotURI = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"input_tokens":7}`))
	})
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages/count_tokens?beta=true", strings.NewReader(`{"model":"`+anthropicTestModel+`","messages":[]}`))
	c.Request.Header.Set("Authorization", "Bearer test-client")
	gw.svc.runtime().HandleCountTokens(c)
	if rec.Code != http.StatusOK || gotURI != "/v1/messages/count_tokens?beta=true" {
		t.Fatalf("status=%d uri=%q body=%s", rec.Code, gotURI, rec.Body.String())
	}
}
