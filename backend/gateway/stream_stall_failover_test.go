package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

const (
	stallCreated   = "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_%s\"}}\n\nevent: response.in_progress\ndata: {\"type\":\"response.in_progress\",\"response\":{\"id\":\"resp_%s\"}}\n\n"
	stallCompleted = "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"OK_%s\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_%s\",\"status\":\"completed\"}}\n\n"
)

// stallFixture 复现线上事故：主线便宜，对话却绑在备线上，组冷却为 0。
type stallFixture struct {
	svc                    *Service
	hitsMain, hitsBackup   atomic.Int32
	groupID, keyID, backup uint
	rr                     *storage.GatewayRoutes
}

func newStallFixture(t *testing.T, firstTokenSec int, backup func(w http.ResponseWriter, r *http.Request)) *stallFixture {
	t.Helper()
	f := &stallFixture{}
	serve := func(hits *atomic.Int32, h http.HandlerFunc) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			h(w, r)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	main := serve(&f.hitsMain, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, stallCreated+stallCompleted, "main", "main", "main", "main")
	})
	back := serve(&f.hitsBackup, backup)

	db := openGatewayTestDB(t)
	gr, kr, pr := storage.NewGatewayGroups(db), storage.NewGatewayKeys(db), storage.NewGatewayProviders(db)
	f.rr = storage.NewGatewayRoutes(db)
	cipher, err := crypto.NewCipher("test-only-secret")
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := cipher.Encrypt("k")
	group := &storage.GatewayGroup{
		Name: "stall", Status: storage.GatewayGroupStatusActive, ModelsMode: "manual", ModelsJSON: `[{"id":"gpt-6.3-astra"}]`,
		RateSortDirection: "asc", RetryEnabled: true, FailoverEnabled: true, FailoverMax: 3, FirstTokenTimeoutSec: firstTokenSec,
	}
	if err := gr.Create(group); err != nil {
		t.Fatal(err)
	}
	// 事故组的冷却就是 0；显式写库，避免被默认值盖掉。
	if err := db.Model(group).Update("cooldown_seconds", 0).Error; err != nil {
		t.Fatal(err)
	}
	pMain := &storage.GatewayProvider{Name: "main", BaseURL: main.URL, APIKeyCipher: secret, Enabled: true}
	pBack := &storage.GatewayProvider{Name: "backup", BaseURL: back.URL, APIKeyCipher: secret, Enabled: true}
	for _, p := range []*storage.GatewayProvider{pMain, pBack} {
		if err := pr.Create(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.rr.SaveForGroup(group.ID, []storage.GatewayRoute{
		{SourceKind: "provider", GatewayProviderID: pMain.ID, Enabled: true, RateConvertMode: "custom", RateConvertValue: 1},
		{SourceKind: "provider", GatewayProviderID: pBack.ID, Enabled: true, RateConvertMode: "custom", RateConvertValue: 2},
	}); err != nil {
		t.Fatal(err)
	}
	routes, _ := f.rr.ListByGroupID(group.ID)
	for _, route := range routes {
		if route.GatewayProviderID == pBack.ID {
			f.backup = route.ID
		}
	}
	key := &storage.GatewayKey{GroupID: group.ID, Name: "k", KeyHash: HashAPIKey("stall-client"), KeyPrefix: KeyPrefix("stall-client"), Status: storage.GatewayKeyStatusActive}
	if err := kr.Create(key); err != nil {
		t.Fatal(err)
	}
	f.groupID, f.keyID = group.ID, key.ID
	_, refs := splitContextReferences([]byte(stallBody()), false)
	if err := f.rr.RememberContextRoute(key.ID, group.ID, f.backup, refs); err != nil {
		t.Fatal(err)
	}
	f.svc = NewService(gr, kr, f.rr, storage.NewGatewayUsageLogs(db), nil, nil, nil, cipher, nil)
	f.svc.SetProviders(pr)
	return f
}

func stallBody() string {
	body, _ := json.Marshal(map[string]any{"model": "gpt-6.3-astra", "stream": true, "store": false, "input": []map[string]any{
		{"type": "reasoning", "encrypted_content": "enc_from_backup"}, {"role": "user", "content": "next"},
	}})
	return string(body)
}

func (f *stallFixture) call() *flushRecorder {
	rec := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(stallBody()))
	c.Request.Header.Set("Authorization", "Bearer stall-client")
	f.svc.runtime().HandleForward(c, "/v1/responses", protocol.KindOpenAIResponses)
	return rec
}

func (f *stallFixture) wantHits(t *testing.T, step string, main, backup int32) {
	t.Helper()
	if f.hitsMain.Load() != main || f.hitsBackup.Load() != backup {
		t.Fatalf("%s: main=%d backup=%d, want %d/%d", step, f.hitsMain.Load(), f.hitsBackup.Load(), main, backup)
	}
}

func TestStalledAfterCreatedFailsOverAndUnpins(t *testing.T) {
	f := newStallFixture(t, 1, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, stallCreated, "backup", "backup")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})
	started := time.Now()
	body := f.call().Body.String()
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("stalled route held the request for %s", took)
	}
	if !strings.Contains(body, "OK_main") || strings.Contains(body, "resp_backup") {
		t.Fatalf("want only the main route's stream, got %s", body)
	}
	f.wantHits(t, "first turn", 1, 1)

	// 用户重试同一段对话：冷却为 0 也不能再回到刚挂死的线路。
	if body := f.call().Body.String(); !strings.Contains(body, "OK_main") {
		t.Fatalf("retry body=%s", body)
	}
	f.wantHits(t, "retry", 2, 1)
}

func TestFailedBeforeOutputFailsOver(t *testing.T) {
	f := newStallFixture(t, 30, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, stallCreated, "backup", "backup")
		fmt.Fprint(w, "event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"server_error\",\"message\":\"Upstream produced no output before the deadline\"}}}\n\n")
	})
	if body := f.call().Body.String(); !strings.Contains(body, "OK_main") || strings.Contains(body, "response.failed") {
		t.Fatalf("body=%s", body)
	}
	f.wantHits(t, "failover", 1, 1)
}

// 请求自身的问题换路由也没用，原样交给客户端（Codex 靠它压缩对话）。
func TestRequestErrorBeforeOutputIsNotReplayed(t *testing.T) {
	f := newStallFixture(t, 30, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, stallCreated, "backup", "backup")
		fmt.Fprint(w, "event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"context_length_exceeded\",\"message\":\"too long\"}}}\n\n")
	})
	body := f.call().Body.String()
	created, failed := strings.Index(body, "response.created"), strings.Index(body, "context_length_exceeded")
	if created < 0 || failed < created {
		t.Fatalf("body=%s", body)
	}
	f.wantHits(t, "request error", 0, 1)
}

// 已经出字后才失败：本次无法重放，但下一次不能再粘回去。
func TestCommittedFailureUnpinsConversation(t *testing.T) {
	f := newStallFixture(t, 30, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, stallCreated, "backup", "backup")
		fmt.Fprint(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
		fmt.Fprint(w, "event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"message\":\"boom\"}}}\n\n")
	})
	if body := f.call().Body.String(); !strings.Contains(body, "partial") || strings.Contains(body, "OK_main") {
		t.Fatalf("body=%s", body)
	}
	f.wantHits(t, "committed failure", 0, 1)
	if body := f.call().Body.String(); !strings.Contains(body, "OK_main") {
		t.Fatalf("retry body=%s", body)
	}
	f.wantHits(t, "retry", 1, 1)
}

// 健康线路：扣住的事件按原顺序一个不少地补发，亲和保持不变。
func TestHealthyStreamKeepsEventOrderAndAffinity(t *testing.T) {
	f := newStallFixture(t, 30, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, stallCreated+stallCompleted, "backup", "backup", "backup", "backup")
	})
	for turn := int32(1); turn <= 2; turn++ {
		body := f.call().Body.String()
		at := -1
		for _, event := range []string{"event: response.created", "event: response.in_progress", "event: response.output_text.delta", "event: response.completed"} {
			if strings.Count(body, event) != 1 || strings.Index(body, event) < at {
				t.Fatalf("turn %d: %q missing, repeated or out of order: %s", turn, event, body)
			}
			at = strings.Index(body, event)
		}
		f.wantHits(t, "healthy", 0, turn)
	}
}
