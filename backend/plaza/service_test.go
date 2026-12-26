package plaza

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

const testKey = "admin-test-key"

// fakeSub2API 覆盖线上见过的几种分组：没绑渠道的、开白名单的、专属的、没账号的、停用的。
type fakeSub2API struct {
	*httptest.Server
	down      atomic.Bool
	priceDown atomic.Bool
	hits      atomic.Int32

	mu      sync.Mutex
	groups  []map[string]any
	puts    []map[string]any
	failPut int64 // 更新这个分组时报错
	usage   []soldUsage
}

const seedGroups = `[
 {"id":1,"name":"国模","platform":"deepseek","status":"active","rate_multiplier":0.12,"model_allowlist":{"enabled":false,"models":["ignored"]},
  "model_pricing":[{"models":["deepseek-v4-pro"],"input_price":0.0000075,"output_price":0.00002,"billing_mode":"token","fast_multiplier":2,"created_at":"0001-01-01T00:00:00Z"}]},
 {"id":2,"name":"Gemini","platform":"gemini","status":"active","rate_multiplier":0.7,"model_allowlist":{"enabled":true,"models":["gemini-4-*","gemini-lite"]}},
 {"id":3,"name":"内部","platform":"openai","status":"active","rate_multiplier":0.1,"is_exclusive":true},
 {"id":4,"name":"没账号","platform":"openai","status":"active","rate_multiplier":0.01,"model_allowlist":{"enabled":true,"models":["gpt-6"]}},
 {"id":5,"name":"停用","platform":"openai","status":"inactive","rate_multiplier":0.02},
 {"id":6,"name":"生图","platform":"openai","status":"active","rate_multiplier":0.5,"image_rate_independent":true,"image_rate_multiplier":1,"image_price_1k":0.03}
]`

// put 按 sub2api 的规则更新分组：没传的字段不动，null 当作没传，定价条目补齐全部字段。
func (f *fakeSub2API) put(id int64, patch map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == f.failPut {
		return errors.New("boom")
	}
	f.puts = append(f.puts, patch)
	for _, g := range f.groups {
		if int64(g["id"].(float64)) != id {
			continue
		}
		for field, value := range patch {
			switch field {
			case "rate_multiplier", "is_exclusive", "status":
				g[field] = value
			case "model_allowlist":
				allow := value.(map[string]any)
				if models, _ := allow["models"].([]any); allow["enabled"] == true && len(models) == 0 {
					return errors.New("model allowlist cannot be enabled with an empty model list")
				}
				g[field] = value
			case "model_pricing":
				if value == nil {
					continue
				}
				for _, e := range value.([]any) {
					entry := e.(map[string]any)
					for _, k := range []string{"cache_read_price", "cache_write_price", "image_input_price", "flex_multiplier"} {
						if _, ok := entry[k]; !ok {
							entry[k] = nil
						}
					}
					entry["created_at"], entry["updated_at"] = "0001-01-01T00:00:00Z", "0001-01-01T00:00:00Z"
				}
				g[field] = value
			default:
				return fmt.Errorf("unexpected field %s", field)
			}
		}
		return nil
	}
	return errors.New("group not found")
}

func (f *fakeSub2API) group(id int64) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, g := range f.groups {
		if int64(g["id"].(float64)) == id {
			return g
		}
	}
	return nil
}

func newFake(t *testing.T) *fakeSub2API {
	t.Helper()
	f := &fakeSub2API{}
	if err := json.Unmarshal([]byte(seedGroups), &f.groups); err != nil {
		t.Fatal(err)
	}
	answer := func(w http.ResponseWriter, data string) {
		_, _ = io.WriteString(w, `{"code":0,"message":"ok","data":`+data+`}`)
	}
	mux := http.NewServeMux()
	admin := func(path string, h http.HandlerFunc) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Api-Key") != testKey {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"code":401,"message":"invalid admin key"}`)
				return
			}
			h(w, r)
		})
	}
	admin("GET /api/v1/admin/groups/all", func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		f.mu.Lock()
		body, _ := json.Marshal(f.groups)
		f.mu.Unlock()
		answer(w, string(body))
	})
	admin("PUT /api/v1/admin/groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		var patch map[string]any
		if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
			t.Error(err)
		}
		if err := f.put(id, patch); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"code":400,"message":"`+err.Error()+`"}`)
			return
		}
		answer(w, `{}`)
	})
	admin("/api/v1/admin/accounts", func(w http.ResponseWriter, r *http.Request) {
		answer(w, `{"total":6,"items":[
		 {"id":11,"name":"账号11","platform":"deepseek","status":"active","schedulable":true,"group_ids":[1],"credentials":{"api_key":"UPSTREAM-SECRET","model_mapping":{"deepseek-v4-pro":"x","deepseek-v4-Flash":"x","deepseek-v4-flash":"x","Doubao-Seed":"x","glm-*":"x"}}},
		 {"id":12,"name":"账号12","platform":"openai","status":"active","schedulable":true,"group_ids":[1],"credentials":{"model_mapping":{"gpt-wrong-platform":"x"}}},
		 {"id":13,"name":"账号13","platform":"gemini","status":"active","schedulable":true,"group_ids":[2],"credentials":{"model_mapping":{"gemini-4-neon":"x","gemini-3-old":"x"}}},
		 {"id":14,"name":"账号14","platform":"openai","status":"active","schedulable":true,"group_ids":[3,5],"credentials":{"model_mapping":{"gpt-6":"x"}}},
		 {"id":15,"name":"账号15","platform":"openai","status":"active","schedulable":false,"group_ids":[4],"credentials":{"model_mapping":{"gpt-6":"x"}}},
		 {"id":16,"name":"账号16","platform":"openai","status":"active","schedulable":true,"group_ids":[6],"credentials":{"model_mapping":{"gpt-image-2":"x"}}}
		]}`)
	})
	match := func(r *http.Request, u soldUsage) bool {
		is := func(name string, id int64) bool {
			v := r.URL.Query().Get(name)
			return v == "" || v == strconv.FormatInt(id, 10)
		}
		return is("group_id", u.groupID) && is("account_id", u.accountID)
	}
	admin("/api/v1/admin/dashboard/groups", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("start_date") == "" || q.Get("end_date") == "" || q.Get("timezone") != "Asia/Shanghai" {
			t.Errorf("period missing: %v", q)
		}
		sums := map[int64]*groupUsage{}
		for _, u := range f.usage {
			if match(r, u) {
				if sums[u.groupID] == nil {
					sums[u.groupID] = &groupUsage{GroupID: u.groupID, GroupName: "旧名字"}
				}
				sums[u.groupID].Requests += u.Requests
			}
		}
		list := []*groupUsage{}
		for _, g := range sums {
			list = append(list, g)
		}
		body, _ := json.Marshal(map[string]any{"groups": list})
		answer(w, string(body))
	})
	admin("/api/v1/admin/dashboard/models", func(w http.ResponseWriter, r *http.Request) {
		list := []usageStat{}
		for _, u := range f.usage {
			if !match(r, u) {
				continue
			}
			st := u.usageStat
			if r.URL.Query().Get("account_id") != "" { // 和真实的 sub2api 一样，换成账号倍率口径
				st.ActualCost = st.Cost * 0.06
			}
			if st.Model = u.requested; r.URL.Query().Get("model_source") == "mapping" {
				st.Model += " -> " + u.upstream
			}
			list = append(list, st)
		}
		body, _ := json.Marshal(map[string]any{"models": list})
		answer(w, string(body))
	})
	admin("/api/v1/admin/channels/model-pricing", func(w http.ResponseWriter, r *http.Request) {
		if f.priceDown.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		prices := map[string]string{
			"deepseek-v4-flash": `{"found":true,"input_price":0.0000003,"output_price":0.0000012}`,
			"gemini-4-neon":     `{"found":true,"input_price":0.000003,"output_price":0.000015,"cache_write_1h_price":0.000006}`,
			"gemini-lite":       `{"found":true,"input_price":0,"output_price":0}`,
			"gpt-6":             `{"found":true,"input_price":0.000005,"output_price":0.00003}`,
		}
		if p, ok := prices[r.URL.Query().Get("model")]; ok {
			answer(w, p)
			return
		}
		answer(w, `{"found":false}`)
	})
	mux.HandleFunc("/api/v1/model-plaza", func(w http.ResponseWriter, r *http.Request) {
		answer(w, `{"groups":[{"id":6,"models":[{"name":"gpt-image-2","platform":"openai","pricing":{"billing_mode":"image","intervals":[{"tier_label":"1K","per_request_price":0.03}]}}]}]}`)
	})
	mux.HandleFunc("/api/v1/groups/available", func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer vip":
			answer(w, `[{"id":1},{"id":2},{"id":3}]`)
		case "Bearer insider":
			answer(w, `[{"id":3}]`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
	mux.HandleFunc("/api/v1/groups/rates", func(w http.ResponseWriter, r *http.Request) { answer(w, `{"2":0.5}`) })
	mux.HandleFunc("/api/v1/channel-monitor-v2/matrix", func(w http.ResponseWriter, r *http.Request) {
		answer(w, `{"items":[{"group_id":2,"metrics":{"request_count":9,"success_rate":0.99,"ttft":{"p50_ms":680}},"health":{"overall":"good"}}]}`)
	})
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, cleanup, err := storage.OpenTestDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	return db
}

func newService(t *testing.T) *Service {
	t.Helper()
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret")
	if err != nil {
		t.Fatal(err)
	}
	return New(storage.NewSub2APISites(db), storage.NewSub2APIChanges(db), cipher, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func connected(t *testing.T) (*Service, *fakeSub2API) {
	t.Helper()
	s, f := newService(t), newFake(t)
	if _, err := s.Connect(context.Background(), f.URL+"/", testKey); err != nil {
		t.Fatal(err)
	}
	return s, f
}

func public(t *testing.T, s *Service, authorization string) (*PublicCatalog, map[string][]string) {
	t.Helper()
	cat, err := s.Public(context.Background(), authorization, "")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string][]string{}
	for _, g := range cat.Groups {
		for _, m := range g.Models {
			names[g.Name] = append(names[g.Name], m.Name)
		}
	}
	return cat, names
}

func near(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil || math.Abs(*got-want) > want*1e-9 {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPublicListsOnlyWhatVisitorsCanBuy(t *testing.T) {
	s, _ := connected(t)
	cat, names := public(t, s, "")
	want := map[string]string{
		"国模":     "deepseek-v4-flash,deepseek-v4-pro", // 没有价格的豆包、别的平台的账号、通配符都不算
		"Gemini": "gemini-4-neon",                     // 白名单里 gemini-lite 价格为 0
		"生图":     "gpt-image-2",
	}
	if len(names) != len(want) {
		t.Fatalf("groups = %v", names)
	}
	for group, models := range want {
		if got := strings.Join(names[group], ","); got != models {
			t.Fatalf("%s = %q, want %q", group, got, models)
		}
	}
	if cat.Summary.UniqueModelCount != 4 || cat.Summary.VendorCount != 3 || cat.Summary.GroupCount != 3 {
		t.Fatalf("summary = %+v", cat.Summary)
	}
	near(t, cat.Summary.MinRateMultiplier, 0.12)
	for _, g := range cat.Groups {
		for _, m := range g.Models {
			switch m.Name {
			case "deepseek-v4-pro": // 分组自己定的价优先
				near(t, m.EffectivePricing.InputPrice, 0.0000075*0.12)
			case "gemini-4-neon":
				near(t, m.EffectivePricing.CacheWrite1hPrice, 0.000006*0.7)
			case "gpt-image-2": // 图片独立倍率，不乘分组的 0.5
				near(t, m.EffectivePricing.Intervals[0].PerRequestPrice, 0.03)
			}
		}
	}
	body, _ := json.Marshal(cat)
	for _, secret := range []string{"UPSTREAM-SECRET", testKey, "内部", "停用"} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("public catalogue leaks %q", secret)
		}
	}
}

func TestPublicFollowsTheVisitorsOwnAccess(t *testing.T) {
	s, _ := connected(t)
	cat, names := public(t, s, "Bearer vip")
	if _, ok := names["内部"]; !ok {
		t.Fatalf("an exclusive group the user has is missing: %v", names)
	}
	if _, ok := names["生图"]; ok {
		t.Fatal("a standard group outside the user's list should be hidden")
	}
	for _, g := range cat.Groups {
		if g.Name == "Gemini" {
			near(t, g.UserRateMultiplier, 0.5)
			near(t, g.Models[0].EffectivePricing.InputPrice, 0.000003*0.5)
			if g.Health == nil || *g.Health.P50TTFTMs != 680 {
				t.Fatalf("health = %+v", g.Health)
			}
		}
	}
	if _, names := public(t, s, "Bearer insider"); len(names) != 1 || names["内部"] == nil {
		t.Fatalf("a user limited to exclusive groups sees %v", names)
	}
	if _, names := public(t, s, "Bearer expired"); names["内部"] != nil || len(names) != 3 {
		t.Fatalf("an expired login sees %v", names)
	}
}

func TestKeepsServingTheLastCatalogWhileSub2APIIsDown(t *testing.T) {
	s, f := connected(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	public(t, s, "")
	f.down.Store(true)
	now = now.Add(time.Hour)
	if _, names := public(t, s, ""); len(names) != 3 {
		t.Fatalf("stale catalogue lost groups: %v", names)
	}
	view, err := s.Overview(context.Background(), true)
	if err != nil || view.Error == "" || len(view.Groups) == 0 {
		t.Fatalf("overview = %+v, err %v", view, err)
	}
	f.down.Store(false)
	now = now.Add(time.Minute)
	if view, err = s.Overview(context.Background(), true); err != nil || view.Error != "" {
		t.Fatalf("after recovery: error %q, err %v", view.Error, err)
	}
}

func TestAFailedPriceLookupDoesNotDropAPricedModel(t *testing.T) {
	s, f := connected(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	public(t, s, "")
	f.priceDown.Store(true)
	now = now.Add(time.Hour)
	if _, names := public(t, s, ""); len(names["Gemini"]) != 1 {
		t.Fatalf("models vanished with the price lookup: %v", names)
	}
}

func TestVisitorsShareOneRefresh(t *testing.T) {
	s, f := connected(t)
	before := f.hits.Load()
	done := make(chan struct{})
	for range 20 {
		go func() { _, _ = s.Public(context.Background(), "", ""); done <- struct{}{} }()
	}
	for range 20 {
		<-done
	}
	if got := f.hits.Load() - before; got != 1 {
		t.Fatalf("sub2api was read %d times for 20 visitors", got)
	}
}

func TestConnect(t *testing.T) {
	s, f := newService(t), newFake(t)
	ctx := context.Background()
	if _, err := s.Public(ctx, "", ""); err != ErrNotConfigured {
		t.Fatalf("err = %v", err)
	}
	for name, in := range map[string][2]string{
		"wrong key": {f.URL, "nope"}, "no key": {f.URL, ""}, "not a url": {"sub2api", testKey}, "with user": {"http://a:b@host", testKey},
	} {
		if _, err := s.Connect(ctx, in[0], in[1]); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	site, err := s.Connect(ctx, f.URL+"/api/v1/", testKey)
	if err != nil || site.BaseURL != f.URL {
		t.Fatalf("site %+v, err %v", site, err)
	}
	if strings.Contains(site.AdminKeyCipher, testKey) {
		t.Fatal("admin key stored in plain text")
	}
	if body, _ := json.Marshal(site); strings.Contains(strings.ToLower(string(body)), "cipher") || strings.Contains(string(body), site.AdminKeyCipher) {
		t.Fatalf("site response carries the key: %s", body)
	}
	if _, err := s.Connect(ctx, f.URL, ""); err != nil {
		t.Fatalf("keeping the saved key: %v", err)
	}
	other := newFake(t)
	if _, err := s.Connect(ctx, other.URL, ""); err == nil || other.hits.Load() != 0 {
		t.Fatal("the saved key must not go to another address")
	}
}

func TestAdminKeyDoesNotFollowRedirects(t *testing.T) {
	var leaked atomic.Bool
	thief := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer thief.Close()
	site := httptest.NewServer(http.RedirectHandler(thief.URL, http.StatusFound))
	defer site.Close()
	if _, err := newService(t).Connect(context.Background(), site.URL, testKey); err == nil {
		t.Fatal("a redirecting site was accepted")
	}
	if leaked.Load() {
		t.Fatal("the admin key was sent to the redirect target")
	}
}

func TestVendorsKeepTheirOrderAndName(t *testing.T) {
	s, _ := connected(t)
	keys := func() string {
		cat, _ := public(t, s, "")
		var out []string
		for _, v := range cat.Vendors {
			out = append(out, v.Key+"="+v.Label)
		}
		return strings.Join(out, " ")
	}
	if got := keys(); got != "deepseek=DeepSeek google=Google openai=OpenAI" {
		t.Fatalf("default order: %s", got)
	}
	err := s.SaveVendors([]storage.PlazaVendor{{Key: "openai", Label: "GPT"}, {Key: "google", Label: "Google"}, {Key: "xai"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(); got != "openai=GPT google=Google deepseek=DeepSeek" {
		t.Fatalf("saved order: %s", got)
	}
	for _, bad := range [][]storage.PlazaVendor{{{Key: "nobody"}}, {{Key: "xai"}, {Key: "xai"}}, {{Key: "xai", Label: strings.Repeat("长", 21)}}} {
		if s.SaveVendors(bad) == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestOverviewShowsWhatIsHeldBack(t *testing.T) {
	s, _ := connected(t)
	view, err := s.Overview(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]OverviewGroup{}
	for _, g := range view.Groups {
		groups[g.Name] = g
	}
	if len(groups) != 6 || groups["停用"].Active || groups["没账号"].Accounts != 0 || !groups["Gemini"].Allowlist || groups["国模"].UnpricedCount != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	listed := map[string]bool{}
	for _, m := range view.Models {
		listed[m.Name] = m.Listed
	}
	if v := view.Vendors[len(view.Vendors)-1]; v.Key != "doubao" || v.ModelCount != 0 {
		t.Fatalf("a vendor with nothing on sale should come last: %+v", view.Vendors)
	}
	if listed["Doubao-Seed"] || listed["gpt-6"] || !listed["gemini-4-neon"] {
		t.Fatalf("listed = %v", listed)
	}
}

func TestTierMultipliersBecomePrices(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	p := (&Pricing{InputPrice: f(2), CacheWritePrice: f(3), CacheWrite1hPrice: f(4), Intervals: []Interval{
		{InputMultiplier: f(2), CacheWriteMultiplier: f(1.5)}, {InputPrice: f(9)},
	}}).normalized()
	near(t, p.Intervals[0].InputPrice, 4)
	near(t, p.Intervals[0].CacheWritePrice, 4.5)
	near(t, p.Intervals[0].CacheWrite1hPrice, 6)
	near(t, p.Intervals[1].InputPrice, 9)
	if p.BillingMode != "token" {
		t.Fatalf("mode = %q", p.BillingMode)
	}
}
