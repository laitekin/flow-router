package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const anthropicTestModel = "claude-opus-5-6"

// anthropicTestGateway 是一组按倍率从低到高排好的直连 Anthropic 上游。
type anthropicTestGateway struct {
	db       *gorm.DB
	svc      *Service
	group    *storage.GatewayGroup
	routeIDs []uint // 与传入的 handlers 同序
}

func newAnthropicTestGateway(t *testing.T, tweak func(*storage.GatewayGroup), handlers ...http.HandlerFunc) *anthropicTestGateway {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := openGatewayTestDB(t)
	gr, kr := storage.NewGatewayGroups(db), storage.NewGatewayKeys(db)
	rr, pr := storage.NewGatewayRoutes(db), storage.NewGatewayProviders(db)
	cipher, err := crypto.NewCipher("test-only-secret")
	if err != nil {
		t.Fatal(err)
	}
	group := &storage.GatewayGroup{
		Name: "anthropic-test", Status: storage.GatewayGroupStatusActive, ModelsMode: "manual",
		ModelsJSON:        `[{"id":"` + anthropicTestModel + `"},{"id":"claude-haiku-5-5"}]`,
		RateSortDirection: "asc", RetryEnabled: true, FailoverEnabled: true, FailoverMax: 8,
	}
	if tweak != nil {
		tweak(group)
	}
	if err := gr.Create(group); err != nil {
		t.Fatal(err)
	}
	// GORM 会把零值写成列默认 30s；显式关掉冷却，与线上 Claude Max 组一致。
	if err := db.Model(group).Update("cooldown_seconds", 0).Error; err != nil {
		t.Fatal(err)
	}
	routes := make([]storage.GatewayRoute, 0, len(handlers))
	providerIDs := make([]uint, 0, len(handlers))
	for i, h := range handlers {
		up := httptest.NewServer(h)
		t.Cleanup(up.Close)
		name := string(rune('a' + i))
		secret, _ := cipher.Encrypt("upstream-key-" + name)
		p := &storage.GatewayProvider{Name: name, BaseURL: up.URL, APIKeyCipher: secret, Enabled: true}
		if err := pr.Create(p); err != nil {
			t.Fatal(err)
		}
		providerIDs = append(providerIDs, p.ID)
		routes = append(routes, storage.GatewayRoute{
			SourceKind: "provider", GatewayProviderID: p.ID, Enabled: true, UpstreamProtocol: storage.GatewayUpstreamProtocolAnthropic,
			RateConvertMode: "custom", RateConvertValue: float64(i + 1),
		})
	}
	if err := rr.SaveForGroup(group.ID, routes); err != nil {
		t.Fatal(err)
	}
	saved, err := rr.ListByGroupID(group.ID)
	if err != nil {
		t.Fatal(err)
	}
	gw := &anthropicTestGateway{db: db, group: group, routeIDs: make([]uint, len(handlers))}
	for _, r := range saved {
		for i, id := range providerIDs {
			if r.GatewayProviderID == id {
				gw.routeIDs[i] = r.ID
			}
		}
	}
	key := &storage.GatewayKey{GroupID: group.ID, Name: "test", KeyHash: HashAPIKey("test-client"), KeyPrefix: KeyPrefix("test-client"), Status: storage.GatewayKeyStatusActive}
	if err := kr.Create(key); err != nil {
		t.Fatal(err)
	}
	gw.svc = NewService(gr, kr, rr, storage.NewGatewayUsageLogs(db), nil, nil, nil, cipher, nil)
	gw.svc.SetProviders(pr)
	return gw
}

// post 以 Claude Code 的形态发一次 /v1/messages。
func (g *anthropicTestGateway) post(query, body string, headers map[string]string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages"+query, strings.NewReader(body))
	c.Request.Header.Set("Authorization", "Bearer test-client")
	c.Request.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		c.Request.Header.Set(k, v)
	}
	g.svc.runtime().HandleForward(c, "/v1/messages", protocol.KindAnthropic)
	return rec
}

func writeAnthropicMessage(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"` + text + `"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`))
}

func writeAnthropicStream(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":3,\"output_tokens\":1}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"" + text + "\"}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":2}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
}
