package gateway

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestScaleFirstTokenTimeout(t *testing.T) {
	const kib, mib = 1 << 10, 1 << 20
	sec := func(n int) time.Duration { return time.Duration(n) * time.Second }
	cases := []struct {
		name       string
		configured time.Duration
		body       int
		effort     string
		thinking   bool
		ceiling    time.Duration
		forward    time.Duration
		want       time.Duration
	}{
		{"disabled stays disabled", 0, 4 * mib, "max", true, sec(300), sec(600), 0},
		{"small keeps base", sec(45), 200*kib - 1, "", false, sec(300), sec(600), sec(45)},
		{"small ignores reasoning", sec(45), 200*kib - 1, "max", true, sec(300), sec(600), sec(45)},
		{"medium lower bound", sec(45), 200 * kib, "", false, sec(300), sec(600), sec(75)},
		{"medium upper bound", sec(45), 800*kib - 1, "low", false, sec(300), sec(600), sec(75)},
		{"large lower bound", sec(45), 800 * kib, "", false, sec(300), sec(600), sec(105)},
		{"large upper bound", sec(45), 2*mib - 1, "medium", false, sec(300), sec(600), sec(105)},
		{"huge lower bound", sec(45), 2 * mib, "", false, sec(300), sec(600), sec(165)},
		{"effort high", sec(45), 200 * kib, "high", false, sec(300), sec(600), sec(105)},
		{"effort xhigh", sec(45), 200 * kib, "xhigh", false, sec(300), sec(600), sec(105)},
		{"thinking only", sec(45), 200 * kib, "", true, sec(300), sec(600), sec(105)},
		{"effort and thinking add once", sec(45), 2 * mib, "max", true, sec(300), sec(600), sec(195)},
		{"capped", sec(45), 4 * mib, "max", true, sec(100), sec(600), sec(100)},
		{"group above cap wins", sec(140), 4 * mib, "max", true, sec(100), sec(600), sec(140)},
		{"below forward timeout", sec(45), 4 * mib, "max", true, sec(300), sec(120), sec(119)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := (*Service)(nil).scaleFirstTokenTimeout(tc.configured, tc.body, tc.effort, tc.thinking, tc.ceiling, tc.forward)
			if got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}

// 同一条 1.5s 出首字的慢路由、1s 基准：短请求照常快速顺延，长请求留在原路由等完。
func TestForwardScalesFirstTokenTimeoutWithRequestSize(t *testing.T) {
	var hitB atomic.Int32
	gw := newAnthropicTestGateway(t, func(g *storage.GatewayGroup) { g.FirstTokenTimeoutSec = 1 },
		func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-time.After(1500 * time.Millisecond):
				writeAnthropicStream(w, "from-a")
			case <-r.Context().Done():
			}
		},
		func(w http.ResponseWriter, _ *http.Request) {
			hitB.Add(1)
			writeAnthropicStream(w, "from-b")
		})
	body := func(size int) string {
		return `{"model":"` + anthropicTestModel + `","stream":true,"messages":[{"role":"user","content":"` + strings.Repeat("x", size) + `"}]}`
	}
	if rec := gw.post("", body(10), nil); !strings.Contains(rec.Body.String(), "from-b") {
		t.Fatalf("short request should fail over: %s", rec.Body.String())
	}
	var log storage.GatewayUsageLog
	if err := gw.db.Where("error_type = ?", "transport").First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.ErrorMessage, "首字超时（1s）") || !strings.Contains(log.ErrorDetail, "configured: 1s\nrequest_bytes: ") {
		t.Fatalf("message=%q detail=%q", log.ErrorMessage, log.ErrorDetail)
	}
	if rec := gw.post("", body(firstTokenBodyMedium), nil); !strings.Contains(rec.Body.String(), "from-a") {
		t.Fatalf("long request should stay on the slow route: %s", rec.Body.String())
	}
	if hitB.Load() != 1 {
		t.Fatalf("hitB=%d", hitB.Load())
	}
}
