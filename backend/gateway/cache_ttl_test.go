package gateway

import (
	"math"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
)

// Anthropic 把 5 分钟和 1 小时的缓存写入放在 usage.cache_creation 里，两种单价不同。
func TestAnthropicCacheLifetimes(t *testing.T) {
	usage := `{"input_tokens":3,"output_tokens":1,"cache_creation_input_tokens":300,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":200}}`
	for name, got := range map[string]UsageTokens{
		"json": ParseUsage([]byte(`{"type":"message","usage":`+usage+`}`), false, protocol.KindAnthropic),
		"sse": ParseUsage([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":"+usage+"}}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":9,\"cache_creation_input_tokens\":300}}\n\n"), true, protocol.KindAnthropic),
	} {
		if got.CacheCreationTokens != 300 || got.CacheCreation5mTokens != 100 || got.CacheCreation1hTokens != 200 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestCacheWritesWithoutALifetimeAreStillBilled(t *testing.T) {
	got := cacheCreationCost(UsageTokens{CacheCreationTokens: 300, CacheCreation1hTokens: 200}, 1, 2, 1)
	if math.Abs(got-500) > 1e-9 {
		t.Fatalf("cost = %v, want 100×1 + 200×2", got)
	}
}
