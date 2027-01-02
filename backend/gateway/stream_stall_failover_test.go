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
	"gorm.io/gorm"
)

const (
	stallCreated   = "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_%s\"}}\n\nevent: response.in_progress\ndata: {\"type\":\"response.in_progress\",\"response\":{\"id\":\"resp_%s\"}}\n\n"
	stallCompleted = "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"OK_%s\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_%s\",\"status\":\"completed\"}}\n\n"
)

// stallFixture 复现线上事故：主线便宜，对话却绑在备线上，组冷却为 0。
type stallFixture struct {
	svc                  *Service
	hitsMain, hitsBackup atomic.Int32
	groupID, keyID       uint
	main, backup         uint
	mainStatus           atomic.Int32 // 非 0 时主线直接回这个状态码
	rr                   *storage.GatewayRoutes
	db                   *gorm.DB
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
		if status := int(f.mainStatus.Load()); status != 0 {
			http.Error(w, `{"error":{"message":"main says no"}}`, status)
			return
		}
		fmt.Fprintf(w, stallCreated+stallCompleted, "main", "main", "main", "main")
	})
	back := serve(&f.hitsBackup, backup)

	db := openGatewayTestDB(t)
	f.db = db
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
		} else {
			f.main = route.ID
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

// setGroup 改组设置，并解除对话对备线的亲和，让请求从主线开始。
func (f *stallFixture) setGroup(t *testing.T, fields map[string]any) {
	t.Helper()
	if err := f.db.Model(&storage.GatewayGroup{}).Where("id = ?", f.groupID).Updates(fields).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("1 = 1").Delete(&storage.GatewayContextAffinity{}).Error; err != nil {
		t.Fatal(err)
	}
}

func (f *stallFixture) cooling(t *testing.T, routeID uint) bool {
	t.Helper()
	rows, err := f.rr.ModelCooldowns([]uint{routeID}, "gpt-6.3-astra", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return len(rows) > 0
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

func answerAsBackup(w http.ResponseWriter, _ *http.Request) {
	fmt.Fprintf(w, stallCreated+stallCompleted, "backup", "backup", "backup", "backup")
}

// 唯一的线路在冷却：照样试它。以前这里直接 503，所以单线路的组只能把冷却关掉。
func TestLoneCoolingRouteIsStillTried(t *testing.T) {
	f := newStallFixture(t, 30, answerAsBackup)
	f.setGroup(t, map[string]any{"cooldown_seconds": 30})
	if err := f.db.Model(&storage.GatewayRoute{}).Where("id = ?", f.backup).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	f.mainStatus.Store(503)
	f.call()
	if !f.cooling(t, f.main) {
		t.Fatal("a 503 must cool the route")
	}
	f.mainStatus.Store(0)
	if body := f.call().Body.String(); !strings.Contains(body, "OK_main") {
		t.Fatalf("lone cooling route was refused: %s", body)
	}
	if f.cooling(t, f.main) {
		t.Fatal("an answer must end the cooldown")
	}
	f.wantHits(t, "lone route", 2, 0)
}

// 冷却中的线路排最后：健康线路先上，它失败了才轮到冷却中的。
func TestCoolingRouteIsLastResort(t *testing.T) {
	f := newStallFixture(t, 30, answerAsBackup)
	f.setGroup(t, map[string]any{"cooldown_seconds": 30})
	if _, err := f.rr.NoteModelFailure(f.backup, "gpt-6.3-astra", "down", "r", time.Minute, time.Now()); err != nil {
		t.Fatal(err)
	}
	if body := f.call().Body.String(); !strings.Contains(body, "OK_main") {
		t.Fatalf("body=%s", body)
	}
	f.wantHits(t, "healthy first", 1, 0)
	f.mainStatus.Store(502)
	if body := f.call().Body.String(); !strings.Contains(body, "OK_backup") {
		t.Fatalf("cooling backup was not used as a last resort: %s", body)
	}
	f.wantHits(t, "last resort", 2, 1)
}

// 慢一次只切走，不冷却；连续两次才冷却。
func TestSlowStartCoolsOnlyWhenRepeated(t *testing.T) {
	f := newStallFixture(t, 1, func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})
	// 让挂死的备线当首选。
	f.setGroup(t, map[string]any{"cooldown_seconds": 30, "rate_sort_direction": "desc"})
	for turn := int32(1); turn <= 2; turn++ {
		if body := f.call().Body.String(); !strings.Contains(body, "OK_main") {
			t.Fatalf("turn %d body=%s", turn, body)
		}
		f.wantHits(t, "slow", turn, turn)
		if got := f.cooling(t, f.backup); got != (turn == 2) {
			t.Fatalf("turn %d: cooling=%v", turn, got)
		}
		f.setGroup(t, map[string]any{"cooldown_seconds": 30})
	}
	f.call()
	f.wantHits(t, "cooled", 3, 2)
}

// 开了 4xx 顺延的组里，一个用户的坏请求不能让线路对所有人冷却。
func TestRequestFaultDoesNotCoolRoute(t *testing.T) {
	f := newStallFixture(t, 30, answerAsBackup)
	f.setGroup(t, map[string]any{"cooldown_seconds": 30, "failover_on4xx": true})
	f.mainStatus.Store(400)
	f.call()
	if f.cooling(t, f.main) {
		t.Fatal("a 400 cooled the route for everyone")
	}
	f.mainStatus.Store(502)
	f.call()
	if !f.cooling(t, f.main) {
		t.Fatal("a 502 must cool the route")
	}
}

func TestIsRequestFault(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   bool
	}{
		{400, "", true}, {413, "", true}, {422, "", true},
		{403, `{"error":{"message":"内容审计命中风险规则，请调整输入后重试"}}`, true},
		{403, `{"error":{"message":"API Key 所属分组已删除"}}`, false},
		{401, "", false}, {404, "", false}, {429, "", false}, {503, "", false},
	} {
		if got := isRequestFault(tc.status, []byte(tc.body)); got != tc.want {
			t.Errorf("%d %s = %v, want %v", tc.status, tc.body, got, tc.want)
		}
	}
}

// 闲置超过一小时，缓存已失效：对话回到正常选路，不再赖在备线上。
func TestIdleConversationReturnsToMain(t *testing.T) {
	f := newStallFixture(t, 30, answerAsBackup)
	if body := f.call().Body.String(); !strings.Contains(body, "OK_backup") {
		t.Fatalf("a fresh conversation must stay with its cache: %s", body)
	}
	idle := time.Now().Add(7*24*time.Hour - 61*time.Minute)
	if err := f.db.Model(&storage.GatewayContextAffinity{}).Where("1 = 1").Update("expires_at", idle).Error; err != nil {
		t.Fatal(err)
	}
	if body := f.call().Body.String(); !strings.Contains(body, "OK_main") {
		t.Fatalf("an idle conversation stayed on the backup: %s", body)
	}
}
