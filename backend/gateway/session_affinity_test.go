package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
)

const testSessionID = "0b6f6b0e-8a55-4c0e-9f0e-2f1f6b7f3a11"

func TestSessionFromClaudeUserID(t *testing.T) {
	for in, want := range map[string]string{
		"user_abc_account_1111_session_" + testSessionID:                            testSessionID,
		"user_abc_account__session_" + testSessionID:                                testSessionID,
		"session_" + testSessionID:                                                  testSessionID,
		`{"device_id":"d","account_uuid":"a","session_id":"` + testSessionID + `"}`: testSessionID,
		`{"device_id":"d"}`:                                                         "",
		`{broken`:                                                                   "",
		"user-123":                                                                  "",
		"mysession_1":                                                               "",
		"":                                                                          "",
	} {
		if got := sessionFromClaudeUserID(in); got != want {
			t.Errorf("%q => %q, want %q", in, got, want)
		}
	}
}

func TestClaudeSessionRef(t *testing.T) {
	header := http.Header{}
	header.Set(headerClaudeCodeSession, testSessionID)
	const first = `{"role":"user","content":[{"type":"text","text":"build it"}]}`
	body := func(messages string) []byte {
		return []byte(`{"metadata":{"user_id":"user_x_account__session_` + testSessionID + `"},"messages":[` + messages + `]}`)
	}
	ref := func(h http.Header, model, messages string) string {
		return claudeSessionRef(h, protocol.KindAnthropic, model, body(messages))
	}
	base := ref(header, "opus", first)
	if base == "" {
		t.Fatal("no ref")
	}
	same := map[string]string{
		"metadata fallback":        ref(http.Header{}, "opus", first),
		"later turn":               ref(header, "opus", first+`,{"role":"assistant","content":"ok"},{"role":"user","content":"next"}`),
		"cache_control moved away": ref(header, "opus", `{"role":"user","content":[{"type":"text","text":"build it","cache_control":{"type":"ephemeral","ttl":"1h"}}]}`),
	}
	for name, got := range same {
		if got != base {
			t.Errorf("%s changed the ref", name)
		}
	}
	other := http.Header{}
	other.Set(headerClaudeCodeSession, "another-session")
	different := map[string]string{
		"other session": ref(other, "opus", first),
		"other model":   ref(header, "haiku", first),
		"subagent":      ref(header, "opus", `{"role":"user","content":"explore the repo"}`),
	}
	for name, got := range different {
		if got == "" || got == base {
			t.Errorf("%s should have its own ref", name)
		}
	}
	if got := claudeSessionRef(header, protocol.KindOpenAIResponses, "opus", body(first)); got != "" {
		t.Error("only Anthropic requests carry a Claude session")
	}
	if got := claudeSessionRef(http.Header{}, protocol.KindAnthropic, "opus", []byte(`{"messages":[`+first+`]}`)); got != "" {
		t.Error("request without a session must stay stateless")
	}
}

func TestSessionBindingFollowsFailoverAndExpires(t *testing.T) {
	r := storage.NewGatewayRoutes(openGatewayTestDB(t))
	bind := func(route uint, ttl time.Duration) {
		t.Helper()
		if err := r.BindSessionRoute(1, 2, route, "ref", ttl); err != nil {
			t.Fatal(err)
		}
	}
	want := func(key, group, route uint) {
		t.Helper()
		got, _, err := r.ResolveSessionRoute(key, group, "ref")
		if err != nil || got != route {
			t.Fatalf("key=%d group=%d route=%d err=%v, want %d", key, group, got, err, route)
		}
	}
	bind(394, time.Hour)
	want(1, 2, 394)
	bind(483, time.Hour)
	want(1, 2, 483)
	want(9, 2, 0)
	want(1, 9, 0)
	bind(483, -time.Minute)
	want(1, 2, 0)
}

// abUpstreams 是两条上游：A 更便宜；两条都可以单独切成故障。
type abUpstreams struct {
	hits [2]atomic.Int32
	fail [2]atomic.Bool
}

func (u *abUpstreams) handler(i int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u.hits[i].Add(1)
		if u.fail[i].Load() {
			http.Error(w, `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`, http.StatusServiceUnavailable)
			return
		}
		writeAnthropicStream(w, "from-"+string(rune('a'+i)))
	}
}

func claudeCodeBody(first string, turns int) string {
	messages := []map[string]any{{"role": "user", "content": first}}
	for i := 0; i < turns; i++ {
		messages = append(messages, map[string]any{"role": "assistant", "content": "ok"}, map[string]any{"role": "user", "content": fmt.Sprint("turn ", i)})
	}
	b, _ := json.Marshal(map[string]any{
		"model": anthropicTestModel, "stream": true, "messages": messages,
		"metadata": map[string]string{"user_id": "user_x_account__session_" + testSessionID},
	})
	return string(b)
}

func TestClaudeSessionStaysOnFailoverRoute(t *testing.T) {
	up := &abUpstreams{}
	gw := newAnthropicTestGateway(t, nil, up.handler(0), up.handler(1))
	expect := func(step, body, from string) {
		t.Helper()
		if rec := gw.post("?beta=true", body, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), from) {
			t.Fatalf("%s: want %s, status=%d body=%s", step, from, rec.Code, rec.Body.String())
		}
	}

	expect("main starts on the cheapest route", claudeCodeBody("main", 0), "from-a")

	// 子代理与主对话共用会话 ID；它顺延到 B 不能带走主对话。
	up.fail[0].Store(true)
	expect("subagent fails over", claudeCodeBody("subagent", 0), "from-b")
	up.fail[0].Store(false)
	expect("subagent stays with its cache", claudeCodeBody("subagent", 1), "from-b")
	expect("main is not dragged along", claudeCodeBody("main", 1), "from-a")

	// 主对话自己顺延后，A 恢复了也留在 B。
	up.fail[0].Store(true)
	expect("main fails over", claudeCodeBody("main", 2), "from-b")
	up.fail[0].Store(false)
	hitsA := up.hits[0].Load()
	expect("main follows its cache", claudeCodeBody("main", 3), "from-b")
	if got := up.hits[0].Load(); got != hitsA {
		t.Fatalf("route A was tried again: %d -> %d", hitsA, got)
	}

	// 软亲和：B 故障时照常顺延回 A，并改绑到 A。
	up.fail[1].Store(true)
	expect("sticky route down", claudeCodeBody("main", 4), "from-a")
	up.fail[1].Store(false)
	expect("rebound to A", claudeCodeBody("main", 5), "from-a")

	// 绑定的路由被禁用：不报错，直接走其它路由。
	if err := gw.db.Model(&storage.GatewayRoute{}).Where("id = ?", gw.routeIDs[0]).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	expect("sticky route disabled", claudeCodeBody("main", 6), "from-b")
	if err := gw.db.Model(&storage.GatewayRoute{}).Where("id = ?", gw.routeIDs[0]).Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}

	// 闲置过期后回到按倍率选路。
	if err := gw.db.Model(&storage.GatewayContextAffinity{}).Where("1 = 1").Update("expires_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	expect("expired binding", claudeCodeBody("main", 7), "from-a")
}

func TestClaudeSessionBindsNonStreamAndSkipsFailedStream(t *testing.T) {
	gw := newAnthropicTestGateway(t, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headerClaudeCodeSession) == "broken" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: ping\ndata: {\"type\":\"ping\"}\n\nevent: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"busy\"}}\n\n"))
			return
		}
		writeAnthropicMessage(w, "ok")
	})
	bindings := func() (n int64) {
		gw.db.Model(&storage.GatewayContextAffinity{}).Count(&n)
		return n
	}
	body := func(stream bool) string {
		return fmt.Sprintf(`{"model":%q,"stream":%v,"messages":[{"role":"user","content":"hi"}]}`, anthropicTestModel, stream)
	}
	gw.post("", body(true), map[string]string{headerClaudeCodeSession: "broken"})
	if n := bindings(); n != 0 {
		t.Fatalf("failed stream was bound: %d", n)
	}
	gw.post("", body(false), nil)
	if n := bindings(); n != 0 {
		t.Fatalf("request without a session was bound: %d", n)
	}
	gw.post("", body(false), map[string]string{headerClaudeCodeSession: testSessionID})
	if n := bindings(); n != 1 {
		t.Fatalf("bindings=%d, want 1", n)
	}
}
