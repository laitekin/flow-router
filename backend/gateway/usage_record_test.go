package gateway

import (
	"io"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
)

// Anthropic 的 input_tokens 不含缓存，命中缓存时也要如数记账。数字取自一次真实的长对话。
func TestAnthropicInputIsRecordedAlongsideCache(t *testing.T) {
	const usage = `"input_tokens":3620,"cache_read_input_tokens":116929,"cache_creation_input_tokens":2138,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":2138}`
	g := newPluginGateway(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"stream":true`) {
			_, _ = io.WriteString(w, `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"usage":{`+usage+`,"output_tokens":38}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `event: message_start
data: {"type":"message_start","message":{"id":"m","role":"assistant","usage":{`+usage+`,"output_tokens":1}}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":38}}

event: message_stop
data: {"type":"message_stop"}

`)
	})
	for _, stream := range []string{"false", "true"} {
		if rec := g.ask(`{"model":"claude-opus-4-5","stream":` + stream + `,"messages":[]}`); rec.Code != 200 {
			t.Fatalf("stream=%s: %d %s", stream, rec.Code, rec.Body)
		}
	}
	page, err := g.Usage.List(storage.GatewayUsageQuery{Page: 1, PageSize: 10})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("%+v %v", page, err)
	}
	price := g.Pricing.Resolve("claude-opus-4-5").InputPricePerToken
	for _, it := range page.Items {
		if it.InputTokens != 3620 || it.CacheReadTokens != 116929 || it.CacheCreationTokens != 2138 || it.OutputTokens != 38 {
			t.Fatalf("stream=%v: %+v", it.Stream, it)
		}
		if price <= 0 || math.Abs(it.InputCost-3620*price) > 1e-9 {
			t.Fatalf("stream=%v: input cost %v, price %v", it.Stream, it.InputCost, price)
		}
	}
}

func TestUsageBucketsFollowUpstreamProtocol(t *testing.T) {
	raw := UsageTokens{InputTokens: 1000, CacheReadTokens: 700, CacheCreationTokens: 100}
	for kind, want := range map[protocol.Kind]int{
		protocol.KindAnthropic: 1000, protocol.KindOpenAI: 200, protocol.KindOpenAIChat: 200, protocol.KindOpenAIResponses: 200,
	} {
		if got := usageBuckets(raw, kind).InputTokens; got != want {
			t.Errorf("%s: input %d, want %d", kind, got, want)
		}
	}
}
