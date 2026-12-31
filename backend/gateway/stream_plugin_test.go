package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

// 上游把每个事件发两遍；开着插件时客户端只收到一份，换协议、用量也都对。
func TestForwardStreamDedupesBoundUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, data := range []string{
			`{"type":"message_start","message":{"id":"m1","role":"assistant","usage":{"input_tokens":12,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"测试"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"正常"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
			`{"type":"message_stop"}`,
		} {
			name := strings.SplitN(data, `"`, 5)[3]
			for range 2 {
				_, _ = io.WriteString(w, "event: "+name+"\ndata: "+data+"\n\n")
				w.(http.Flusher).Flush()
			}
		}
	}))
	defer upstream.Close()

	db, cleanup, err := storage.OpenTestDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	provider := &storage.GatewayProvider{ID: 3}
	target := plugin.Target{SourceKind: storage.GatewayRouteSourceProvider, SourceID: provider.ID}
	svc := &Service{Plugins: plugin.NewManager(storage.NewGatewayPlugins(db), plugin.Builtin(), nil)}

	forward := func(inbound protocol.Kind) (string, streamAttemptResult) {
		rec := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		res := svc.forwardStream(c.Request.Context(), c, &upstreamTarget{BaseURL: upstream.URL, APIKey: "k", Provider: provider},
			"/v1/messages", http.MethodPost, http.Header{}, []byte(`{"stream":true}`),
			inbound, protocol.KindAnthropic, "claude-opus-5-6", inbound != protocol.KindAnthropic, 0)
		if res.Err != nil || res.StreamErr != nil || !res.DownstreamComplete {
			t.Fatalf("%s: %+v", inbound, res)
		}
		return rec.Body.String(), res
	}

	inbounds := []protocol.Kind{protocol.KindAnthropic, protocol.KindOpenAIChat, protocol.KindOpenAIResponses}
	deltas := func(body, text string) int {
		n := 0
		for _, line := range strings.Split(body, "\n") {
			if strings.Contains(line, "delta") && strings.Contains(line, `"`+text+`"`) {
				n++
			}
		}
		return n
	}
	if body, _ := forward(protocol.KindAnthropic); deltas(body, "测试") != 2 {
		t.Fatalf("默认停用，应原样转发：%s", body)
	}
	if err := svc.Plugins.Save(plugin.SSEDedupeID, true, []plugin.Target{target}); err != nil {
		t.Fatal(err)
	}
	for _, inbound := range inbounds {
		body, res := forward(inbound)
		if deltas(body, "测试") != 1 || deltas(body, "正常") != 1 {
			t.Fatalf("%s: %s", inbound, body)
		}
		if res.Tokens.InputTokens != 12 || res.Tokens.OutputTokens != 7 {
			t.Fatalf("%s tokens: %+v", inbound, res.Tokens)
		}
	}
	if err := svc.Plugins.Save(plugin.SSEDedupeID, false, []plugin.Target{target}); err != nil {
		t.Fatal(err)
	}
	if body, _ := forward(protocol.KindAnthropic); deltas(body, "测试") != 2 {
		t.Fatalf("停用后应立即恢复原样：%s", body)
	}
}
