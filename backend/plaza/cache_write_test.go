package plaza

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
)

var cacheNow = time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)

// usedRow 一条用量：ago 前结束，写了 write、读了 read。Opus 的单价：写 1 小时缓存 $8/百万，读 $0.2/百万。
func usedRow(id int64, ago time.Duration, session string, write, read int) usageRow {
	r := usageRow{ID: id, UserID: 7, APIKeyID: 1, Model: "claude-opus-5-6", SessionID: session, InputTokens: 4, WriteTokens: write, Write1h: write, ReadTokens: read,
		WriteCost: float64(write) * 8e-6, ReadCost: float64(read) * 2e-7, RateMultiplier: 1, DurationMS: 5000, CreatedAt: cacheNow.Add(-ago)}
	r.TotalCost = r.WriteCost + r.ReadCost
	r.ActualCost = r.TotalCost
	r.User.Email = "u@x.com"
	return r
}

func shortTTL(r usageRow) usageRow { r.Write5m, r.Write1h = r.WriteTokens, 0; return r }

// 数字都来自线上真实发生过的请求。
func TestJudgeCacheWrite(t *testing.T) {
	m := time.Minute
	other := usedRow(1, 2*m, "a", 0, 711_139)
	other.UserID = 8
	slow := usedRow(1, 2*time.Second, "a", 500_000, 0)
	for name, tc := range map[string]struct {
		rows   []usageRow
		want   string
		lost   int
		amount float64
	}{
		"pool switched": {[]usageRow{usedRow(1, 72*time.Second, "a", 21_117, 690_022), usedRow(2, 0, "a", 906_228, 0)}, CacheSwitched, 711_139, 5.55},
		"small side request in between": {[]usageRow{
			usedRow(1, 2*m, "a", 12_349, 475_876), usedRow(2, m, "a", 17_000, 0), usedRow(3, 0, "a", 488_927, 0)}, CacheSwitched, 488_225, 3.81},
		"new session, same content":      {[]usageRow{usedRow(1, 13*m, "a", 25_019, 926_167), usedRow(2, 0, "b", 980_653, 0)}, CacheMaybe, 951_186, 7.42},
		"start of the prompt still read": {[]usageRow{usedRow(1, 87*time.Second, "a", 2_791, 926_845), usedRow(2, 0, "a", 921_931, 14_571)}, CacheChanged, 915_065, 7.14},
		"conversation compacted":         {[]usageRow{usedRow(1, 10*time.Second, "a", 980_653, 0), usedRow(2, 0, "a", 182_801, 0)}, CacheShrunk, 0, 0},
		"left for hours":                 {[]usageRow{usedRow(1, 4*time.Hour, "a", 518, 382_756), usedRow(2, 0, "a", 229_282, 0)}, CacheExpired, 0, 0},
		"short cache ran out": {[]usageRow{
			shortTTL(usedRow(1, 14*m, "a", 732, 564_690)), shortTTL(usedRow(2, 0, "a", 584_939, 0))}, CacheExpired, 0, 0},
		"switch after compacting": {[]usageRow{
			usedRow(1, 20*m, "a", 980_000, 0), usedRow(2, 10*m, "a", 180_000, 0), usedRow(3, 0, "a", 190_000, 0)}, CacheSwitched, 180_000, 1.40},
		"first request":        {[]usageRow{usedRow(1, 0, "a", 200_000, 0)}, CacheNew, 0, 0},
		"someone else's cache": {[]usageRow{other, usedRow(2, 0, "a", 906_228, 0)}, CacheNew, 0, 0},
		// 前一个还没答完就又发了一个，缓存本来就用不上
		"overlapping requests": {[]usageRow{slow, usedRow(2, 0, "a", 500_000, 0)}, CacheNew, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			s := &Service{listPrice: func(string) ListPrice { return ListPrice{CacheRead: 2e-7} }}
			e := s.cacheWriteEvent(tc.rows, len(tc.rows)-1, &UserGroup{ID: 1})
			if e.Verdict != tc.want || e.LostTokens != tc.lost || math.Abs(e.Suggested-tc.amount) > 0.011 {
				t.Fatalf("got %s lost=%d $%.2f, want %s lost=%d $%.2f", e.Verdict, e.LostTokens, e.Suggested, tc.want, tc.lost, tc.amount)
			}
			wantStatus := storage.CacheWriteSkipped
			if tc.want == CacheSwitched || tc.want == CacheMaybe {
				wantStatus = storage.CacheWritePending
			}
			if e.Status != wantStatus {
				t.Fatalf("status = %s", e.Status)
			}
		})
	}
}

func TestCacheWriteAmountFollowsWhatWasCharged(t *testing.T) {
	s := &Service{}
	rows := []usageRow{usedRow(1, time.Minute, "a", 1000, 499_000), usedRow(2, 0, "a", 500_000, 0)}
	rows[1].ActualCost = rows[1].TotalCost * 0.25 // 分组打了 2.5 折
	if e := s.cacheWriteEvent(rows, 1, &UserGroup{}); e.Suggested != 0.98 || math.Abs(e.Charged-1) > 1e-9 {
		t.Fatalf("event = %+v", e)
	}
	plan := int64(3)
	rows[1].SubscriptionID = &plan
	if e := s.cacheWriteEvent(rows, 1, &UserGroup{}); e.Status != storage.CacheWriteSkipped || !e.Subscription {
		t.Fatalf("a subscription is not paid from the balance: %+v", e)
	}
}

// cacheSite 假的 sub2api：有一个 Claude Max 分组，用量按倒序分页，余额接口可以弄坏。
type cacheSite struct {
	rows     []usageRow
	credits  []string // 真正入账的备注
	keys     map[string]bool
	mode     string // "" 正常 / "lost" 入账了但没回音 / "down" 没入账也没回音 / "refuse" 明确拒绝
	messages []notify.Message
}

func newCacheSite(t *testing.T) (*Service, *cacheSite) {
	t.Helper()
	f := &cacheSite{keys: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/admin")
		ok := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": v}) }
		switch {
		case path == "/groups/all":
			ok([]map[string]any{{"id": 35, "name": "Claude Max", "platform": "anthropic", "status": "active"}, {"id": 37, "name": "Claude Kiro", "platform": "anthropic", "status": "active"}})
		case path == "/usage":
			rows := []usageRow{}
			if r.URL.Query().Get("group_id") == "35" {
				rows = slices.Clone(f.rows)
			}
			slices.SortFunc(rows, func(a, b usageRow) int { return b.CreatedAt.Compare(a.CreatedAt) })
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
			from := min(len(rows), (page-1)*size)
			ok(map[string]any{"items": rows[from:min(len(rows), from+size)], "total": len(rows)})
		case path == "/users/7" && r.Method == http.MethodGet:
			ok(map[string]any{"id": 7, "email": "u@x.com", "balance": 1})
		case path == "/users/7/balance-history":
			items := []map[string]string{}
			for _, note := range f.credits {
				items = append(items, map[string]string{"notes": note})
			}
			ok(map[string]any{"items": items})
		case path == "/users/7/balance":
			var in BalanceEdit
			_ = json.NewDecoder(r.Body).Decode(&in)
			key := r.Header.Get("Idempotency-Key")
			if f.mode == "refuse" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"code":400,"message":"no"}`)
				return
			}
			if f.mode != "down" && !f.keys[key] {
				f.keys[key] = true
				f.credits = append(f.credits, in.Notes)
			}
			if f.mode != "" {
				conn, _, _ := w.(http.Hijacker).Hijack()
				conn.Close()
				return
			}
			ok(map[string]any{"id": 7, "balance": 2})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret")
	if err != nil {
		t.Fatal(err)
	}
	s := New(storage.NewSub2APISites(db), storage.NewSub2APIChanges(db), cipher, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return cacheNow }
	s.UseUserChanges(storage.NewSub2APIUserChanges(db))
	s.UseCacheWrites(storage.NewCacheWrites(db), func(_ context.Context, m notify.Message) error { f.messages = append(f.messages, m); return nil })
	if _, err := s.Connect(context.Background(), srv.URL, testKey); err != nil {
		t.Fatal(err)
	}
	return s, f
}

func cacheList(t *testing.T, s *Service, view string) []storage.CacheWriteEvent {
	t.Helper()
	list, err := s.CacheWrites(view)
	if err != nil {
		t.Fatal(err)
	}
	return list.Items
}

func TestScanCacheWrites(t *testing.T) {
	s, f := newCacheSite(t)
	h := time.Hour
	f.rows = []usageRow{
		usedRow(1, 50*h+time.Minute, "a", 1000, 400_000), usedRow(2, 50*h, "a", 405_000, 0), // 前天的：进列表，不推送
		usedRow(3, 2*time.Minute, "b", 1000, 700_000), usedRow(4, time.Minute, "b", 702_000, 0), // 刚发生
		usedRow(5, 30*time.Second, "c", 60_000, 0),  // 不到门槛
		usedRow(6, 20*time.Second, "d", 300_000, 0), // 首次写入
	}
	s.ScanCacheWrites(context.Background())
	pending := cacheList(t, s, "pending")
	if len(pending) != 2 || pending[0].UsageID != 4 || pending[1].UsageID != 2 || pending[0].UserEmail != "u@x.com" || pending[0].GroupName != "Claude Max" {
		t.Fatalf("pending = %+v", pending)
	}
	if skipped := cacheList(t, s, "skipped"); len(skipped) != 1 || skipped[0].Verdict != CacheNew {
		t.Fatalf("skipped = %+v", skipped)
	}
	if len(f.messages) != 1 || f.messages[0].Event != storage.EventCacheWrite || !strings.Contains(f.messages[0].Subject, "1 笔") || !strings.Contains(f.messages[0].Body, "u@x.com") {
		t.Fatalf("messages = %+v", f.messages)
	}
	sum, err := s.CacheWriteSummary()
	if err != nil || sum.Count != 2 || sum.Users != 1 || math.Abs(sum.Amount-pending[0].Suggested-pending[1].Suggested) > 1e-9 {
		t.Fatalf("summary = %+v err = %v", sum, err)
	}

	// 再扫一遍不重复；晚到的记录补得上，一次翻多页也不漏
	f.rows = append(f.rows, usedRow(7, 3*time.Minute, "e", 1000, 200_000), usedRow(8, 150*time.Second, "e", 201_000, 0))
	for i := range cacheScanPageSize {
		row := usedRow(int64(1000+i), time.Duration(i)*time.Millisecond, "z", 10, 10)
		row.UserID = 9
		f.rows = append(f.rows, row)
	}
	s.ScanCacheWrites(context.Background())
	if got := cacheList(t, s, "pending"); len(got) != 3 || len(f.messages) != 2 {
		t.Fatalf("pending = %d messages = %d", len(got), len(f.messages))
	}

	// 门槛调低，之前没到门槛的也会找出来
	if err := s.SaveCacheWriteSettings(context.Background(), []int64{35}, 50_000); err != nil {
		t.Fatal(err)
	}
	s.ScanCacheWrites(context.Background())
	if got := cacheList(t, s, "skipped"); len(got) != 2 {
		t.Fatalf("skipped = %+v", got)
	}
}

func TestCreditCacheWriteOnlyOnce(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*Service, *cacheSite, storage.CacheWriteEvent) {
		s, f := newCacheSite(t)
		f.rows = []usageRow{usedRow(3, 2*time.Minute, "b", 1000, 700_000), usedRow(4, time.Minute, "b", 702_000, 0)}
		s.ScanCacheWrites(ctx)
		return s, f, cacheList(t, s, "pending")[0]
	}
	t.Run("normal", func(t *testing.T) {
		s, f, e := setup(t)
		done, err := s.CreditCacheWrite(ctx, e.ID, e.Suggested)
		if err != nil || done.Status != storage.CacheWriteCredited || done.Credited != e.Suggested || done.HandledAt == nil {
			t.Fatalf("done = %+v err = %v", done, err)
		}
		if _, err := s.CreditCacheWrite(ctx, e.ID, 1); err == nil || len(f.credits) != 1 || !strings.HasPrefix(f.credits[0], "缓存补偿#4 ") {
			t.Fatalf("credited twice: %v err = %v", f.credits, err)
		}
		if len(cacheList(t, s, "handled")) != 1 || len(cacheList(t, s, "pending")) != 0 {
			t.Fatal("lists are wrong")
		}
	})
	for mode, landed := range map[string]bool{"lost": true, "down": false} {
		t.Run("no answer: "+mode, func(t *testing.T) {
			s, f, e := setup(t)
			f.mode = mode
			if _, err := s.CreditCacheWrite(ctx, e.ID, 5); err == nil {
				t.Fatal("an unanswered credit looked fine")
			}
			stuck := cacheList(t, s, "pending")[0]
			if stuck.Status != storage.CacheWriteCrediting || stuck.Credited != 5 || stuck.Error == "" {
				t.Fatalf("stuck = %+v", stuck)
			}
			f.mode, f.keys = "", map[string]bool{} // sub2api 那边的防重复记录已经过期
			if landed != (len(f.credits) == 1) {
				t.Fatalf("credits = %v", f.credits)
			}
			done, err := s.CreditCacheWrite(ctx, e.ID, 9)
			if err != nil || done.Credited != 5 || len(f.credits) != 1 {
				t.Fatalf("done = %+v err = %v credits = %v", done, err, f.credits)
			}
		})
	}
	t.Run("refused", func(t *testing.T) {
		s, f, e := setup(t)
		f.mode = "refuse"
		if _, err := s.CreditCacheWrite(ctx, e.ID, 5); err == nil {
			t.Fatal("a refused credit looked fine")
		}
		if got := cacheList(t, s, "pending")[0]; got.Status != storage.CacheWritePending || got.Credited != 0 || got.Error == "" {
			t.Fatalf("got = %+v", got)
		}
	})
	t.Run("ignore and take back", func(t *testing.T) {
		s, _, e := setup(t)
		if err := s.IgnoreCacheWrite(e.ID, true); err != nil || len(cacheList(t, s, "handled")) != 1 {
			t.Fatalf("err = %v", err)
		}
		if err := s.IgnoreCacheWrite(e.ID, true); err == nil {
			t.Fatal("ignored twice")
		}
		if err := s.IgnoreCacheWrite(e.ID, false); err != nil || len(cacheList(t, s, "pending")) != 1 {
			t.Fatalf("err = %v", err)
		}
	})
}
