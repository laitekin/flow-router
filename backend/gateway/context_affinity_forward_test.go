package gateway

import (
	"encoding/json"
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

func TestForwardPinsContextAndDoesNotFallback(t *testing.T) {
	var hitA, hitB atomic.Int32
	var failA atomic.Bool
	makeUpstream := func(hits *atomic.Int32, canFail bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if canFail && failA.Load() {
				http.Error(w, `{"error":{"message":"unavailable"}}`, 503)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"resp_next","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}]}`))
		}))
	}
	a, b := makeUpstream(&hitA, true), makeUpstream(&hitB, false)
	defer a.Close()
	defer b.Close()
	db := openGatewayTestDB(t)
	gr, kr := storage.NewGatewayGroups(db), storage.NewGatewayKeys(db)
	rr, pr := storage.NewGatewayRoutes(db), storage.NewGatewayProviders(db)
	cipher, err := crypto.NewCipher("test-only-secret")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, _ := cipher.Encrypt("test-upstream-key")
	group := &storage.GatewayGroup{Name: "affinity-test", Status: storage.GatewayGroupStatusActive, ModelsMode: "manual", ModelsJSON: `[{"id":"gpt-6-sol"}]`, RateSortDirection: "asc", RetryEnabled: true, FailoverEnabled: true, FailoverMax: 1}
	if err := gr.Create(group); err != nil {
		t.Fatal(err)
	}
	pa := &storage.GatewayProvider{Name: "a", BaseURL: a.URL, APIKeyCipher: encrypted, Enabled: true}
	pb := &storage.GatewayProvider{Name: "b", BaseURL: b.URL, APIKeyCipher: encrypted, Enabled: true}
	if err := pr.Create(pa); err != nil {
		t.Fatal(err)
	}
	if err := pr.Create(pb); err != nil {
		t.Fatal(err)
	}
	if err := rr.SaveForGroup(group.ID, []storage.GatewayRoute{
		{SourceKind: "provider", GatewayProviderID: pa.ID, Enabled: true, RateConvertMode: "custom", RateConvertValue: 2},
		{SourceKind: "provider", GatewayProviderID: pb.ID, Enabled: true, RateConvertMode: "custom", RateConvertValue: 1},
	}); err != nil {
		t.Fatal(err)
	}
	routes, _ := rr.ListByGroupID(group.ID)
	var routeA uint
	for _, route := range routes {
		if route.GatewayProviderID == pa.ID {
			routeA = route.ID
		}
	}
	key := &storage.GatewayKey{GroupID: group.ID, Name: "test", KeyHash: HashAPIKey("test-client"), KeyPrefix: KeyPrefix("test-client"), Status: storage.GatewayKeyStatusActive}
	if err := kr.Create(key); err != nil {
		t.Fatal(err)
	}
	refs := contextReferences([]byte(`{"previous_response_id":"resp_seed"}`), false)
	if err := rr.RememberContextRoute(key.ID, group.ID, routeA, refs); err != nil {
		t.Fatal(err)
	}
	svc := NewService(gr, kr, rr, storage.NewGatewayUsageLogs(db), nil, nil, nil, cipher, nil)
	svc.SetProviders(pr)
	call := func(model string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"model": model, "input": "test", "previous_response_id": "resp_seed"})
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		ctx.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(string(body)))
		ctx.Request.Header.Set("Authorization", "Bearer test-client")
		svc.runtime().HandleForward(ctx, "/v1/responses", protocol.KindOpenAIResponses)
		return w
	}
	if w := call("gpt-6-sol"); w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if hitA.Load() != 1 || hitB.Load() != 0 {
		t.Fatal("context was sent to cheaper foreign route")
	}
	failA.Store(true)
	if w := call("gpt-6-sol"); w.Code != 503 {
		t.Fatalf("failure status=%d body=%s", w.Code, w.Body.String())
	}
	if hitB.Load() != 0 {
		t.Fatal("stateful request failed over")
	}
	if w := call("deepseek-v4-flash"); w.Code != 404 {
		t.Fatalf("unknown model status=%d", w.Code)
	}
	if hitA.Load() != 2 || hitB.Load() != 0 {
		t.Fatal("unknown model reached upstream")
	}
}

func TestEncryptedContentSoftAffinitySticksWhenHealthyAndFailsOver(t *testing.T) {
	var hitA, hitB, hitC atomic.Int32
	var modeA atomic.Int32 // 0=ok, 1=insufficient user balance
	makeUpstream := func(hits *atomic.Int32, tag string, checkMode bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := hits.Add(1)
			if checkMode && modeA.Load() == 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"message":"Insufficient user balance. Please top up your user balance.","type":"billing_error"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"id":     "resp_" + tag,
				"object": "response",
				"status": "completed",
				"output": []map[string]any{
					{"type": "reasoning", "encrypted_content": tag + "_enc_" + string(rune('0'+n))},
					{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": "OK_" + tag}}},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		}))
	}
	a := makeUpstream(&hitA, "a", true)
	b := makeUpstream(&hitB, "b", false)
	c := makeUpstream(&hitC, "c", false)
	defer a.Close()
	defer b.Close()
	defer c.Close()

	db := openGatewayTestDB(t)
	gr, kr := storage.NewGatewayGroups(db), storage.NewGatewayKeys(db)
	rr, pr := storage.NewGatewayRoutes(db), storage.NewGatewayProviders(db)
	cipher, err := crypto.NewCipher("test-only-secret")
	if err != nil {
		t.Fatal(err)
	}
	encKeyA, _ := cipher.Encrypt("key-a")
	encKeyB, _ := cipher.Encrypt("key-b")
	encKeyC, _ := cipher.Encrypt("key-c")
	group := &storage.GatewayGroup{
		Name:                      "soft-affinity-test",
		Status:                    storage.GatewayGroupStatusActive,
		ModelsMode:                "manual",
		ModelsJSON:                `[{"id":"gpt-6.3-astra"}]`,
		RateSortDirection:         "asc",
		RetryEnabled:              true,
		FailoverEnabled:           true,
		FailoverMax:               3,
		BalanceFailoverEnabled:    true,
		BalanceCooldownSeconds:    300,
		BalanceCooldownMaxSeconds: 1800,
	}
	if err := gr.Create(group); err != nil {
		t.Fatal(err)
	}
	pa := &storage.GatewayProvider{Name: "a", BaseURL: a.URL, APIKeyCipher: encKeyA, Enabled: true}
	pb := &storage.GatewayProvider{Name: "b", BaseURL: b.URL, APIKeyCipher: encKeyB, Enabled: true}
	pc := &storage.GatewayProvider{Name: "c", BaseURL: c.URL, APIKeyCipher: encKeyC, Enabled: true}
	for _, p := range []*storage.GatewayProvider{pa, pb, pc} {
		if err := pr.Create(p); err != nil {
			t.Fatal(err)
		}
	}
	// Route B is cheaper (1) than Route A (2), and Route C is backup (3).
	if err := rr.SaveForGroup(group.ID, []storage.GatewayRoute{
		{SourceKind: "provider", GatewayProviderID: pa.ID, Enabled: true, RateConvertMode: "custom", RateConvertValue: 2},
		{SourceKind: "provider", GatewayProviderID: pb.ID, Enabled: true, RateConvertMode: "custom", RateConvertValue: 1},
		{SourceKind: "provider", GatewayProviderID: pc.ID, Enabled: true, RateConvertMode: "custom", RateConvertValue: 3},
	}); err != nil {
		t.Fatal(err)
	}
	routes, _ := rr.ListByGroupID(group.ID)
	var routeA, routeB uint
	for _, route := range routes {
		if route.GatewayProviderID == pa.ID {
			routeA = route.ID
		} else if route.GatewayProviderID == pb.ID {
			routeB = route.ID
		}
	}
	key := &storage.GatewayKey{GroupID: group.ID, Name: "test", KeyHash: HashAPIKey("soft-client"), KeyPrefix: KeyPrefix("soft-client"), Status: storage.GatewayKeyStatusActive}
	if err := kr.Create(key); err != nil {
		t.Fatal(err)
	}
	// Seed soft affinity for enc_seed_a -> routeA (simulating an ongoing Codex conversation on A).
	_, softRefs := splitContextReferences([]byte(`{"input":[{"type":"reasoning","encrypted_content":"enc_seed_a"}]}`), false)
	if len(softRefs) != 1 {
		t.Fatalf("want 1 soft ref, got %v", softRefs)
	}
	if err := rr.RememberContextRoute(key.ID, group.ID, routeA, softRefs); err != nil {
		t.Fatal(err)
	}

	svc := NewService(gr, kr, rr, storage.NewGatewayUsageLogs(db), nil, nil, nil, cipher, nil)
	svc.SetProviders(pr)
	call := func(encItems ...string) *httptest.ResponseRecorder {
		inputs := make([]map[string]any, 0, len(encItems)+1)
		for _, enc := range encItems {
			inputs = append(inputs, map[string]any{"type": "reasoning", "encrypted_content": enc})
		}
		inputs = append(inputs, map[string]any{"role": "user", "content": "next turn"})
		body, _ := json.Marshal(map[string]any{"model": "gpt-6.3-astra", "store": false, "input": inputs})
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		ctx.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(string(body)))
		ctx.Request.Header.Set("Authorization", "Bearer soft-client")
		svc.runtime().HandleForward(ctx, "/v1/responses", protocol.KindOpenAIResponses)
		return w
	}

	// 1. Healthy routeA: soft affinity sticks to routeA even though routeB is cheaper.
	if w := call("enc_seed_a"); w.Code != 200 || !strings.Contains(w.Body.String(), "OK_a") {
		t.Fatalf("turn1 status=%d body=%s", w.Code, w.Body.String())
	}
	if hitA.Load() != 1 || hitB.Load() != 0 {
		t.Fatalf("soft affinity did not stick when healthy: hitA=%d hitB=%d", hitA.Load(), hitB.Load())
	}

	// 2. routeA runs out of balance: same request MUST automatically fail over to routeB!
	modeA.Store(1)
	time.Sleep(5 * time.Millisecond) // ensure newer expires_at for routeB's output ref
	if w := call("enc_seed_a"); w.Code != 200 || !strings.Contains(w.Body.String(), "OK_b") {
		t.Fatalf("failover on balance exhausted failed: status=%d body=%s", w.Code, w.Body.String())
	}
	if hitA.Load() != 2 || hitB.Load() != 1 {
		t.Fatalf("unexpected hit counts after failover: hitA=%d hitB=%d", hitA.Load(), hitB.Load())
	}

	// 3. Subsequent turn carries BOTH old routeA encrypted_content AND new routeB encrypted_content:
	//    must NOT 409 conflict and must stick cleanly to routeB without hitting cooled routeA.
	if w := call("enc_seed_a", "b_enc_1"); w.Code != 200 || !strings.Contains(w.Body.String(), "OK_b") {
		t.Fatalf("mixed soft refs failed: status=%d body=%s", w.Code, w.Body.String())
	}
	if hitA.Load() != 2 || hitB.Load() != 2 {
		t.Fatalf("cooled routeA was hit again: hitA=%d hitB=%d", hitA.Load(), hitB.Load())
	}

	// 4. Another ongoing session carrying ONLY enc_seed_a while routeA is in balance cooldown:
	//    must NOT 503 context_bound_credential_cooling_down; routes directly to routeB.
	if w := call("enc_seed_a"); w.Code != 200 || !strings.Contains(w.Body.String(), "OK_b") {
		t.Fatalf("cooled soft affinity failed: status=%d body=%s", w.Code, w.Body.String())
	}
	if hitA.Load() != 2 || hitB.Load() != 3 {
		t.Fatalf("expected direct routeB hit: hitA=%d hitB=%d", hitA.Load(), hitB.Load())
	}

	// 5. Disable routeB without clearing affinities: request carrying b_enc_1 unpins and hits routeC.
	if err := db.Model(&storage.GatewayRoute{}).Where("id = ?", routeB).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if w := call("b_enc_1"); w.Code != 200 || !strings.Contains(w.Body.String(), "OK_c") {
		t.Fatalf("disabled soft affinity failed: status=%d body=%s", w.Code, w.Body.String())
	}
	if hitC.Load() != 1 {
		t.Fatalf("expected routeC hit, got %d", hitC.Load())
	}
}
