package plaza

import (
	"context"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

var profitNow = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

// 官方原价：输入 1、输出 2、缓存读取 0.1（每 token，方便口算）
func testListPrice(model string) ListPrice {
	switch canonical(model) {
	case "deepseek-v4-pro", "doubao-seed", "gemini-4-neon", "deepseek-v4-flash":
		return ListPrice{Input: 0.00001, Output: 0.00002, CacheRead: 0.000001}
	}
	if canonical(model) == "deepseek-unknown" {
		return ListPrice{Input: 0.00001, Output: 0.00002, Guess: true}
	}
	return ListPrice{}
}

func profitService(t *testing.T) (*Service, *fakeSub2API, *gorm.DB) {
	t.Helper()
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret")
	if err != nil {
		t.Fatal(err)
	}
	s := New(storage.NewSub2APISites(db), storage.NewSub2APIChanges(db), cipher, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return profitNow }
	s.UseCosts(storage.NewSub2APICosts(db), testListPrice)
	f := newFake(t)
	if _, err := s.Connect(context.Background(), f.URL, testKey); err != nil {
		t.Fatal(err)
	}
	return s, f, db
}

func create(t *testing.T, db *gorm.DB, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func used(key, channel uint, group, model string, list, rate float64, at time.Time) *storage.GatewayUsageLog {
	return &storage.GatewayUsageLog{
		GatewayKeyID: key, ChannelID: channel, SourceGroupName: group, RequestID: "r", RequestedModel: model,
		TotalCost: list, ActualCost: list * rate, RateMultiplier: rate, Success: true, CreatedAt: at,
	}
}

func soldBy(account, group int64, model, upstream string, requests, input int64, paid float64) soldUsage {
	return soldUsage{account, group, model, upstream, usageStat{Requests: requests, InputTokens: input, Cost: paid, ActualCost: paid}}
}

func save(t *testing.T, s *Service, credit float64, sources ...storage.Sub2APICostSource) {
	t.Helper()
	if err := s.SaveCostSettings(credit, sources); err != nil {
		t.Fatal(err)
	}
}

func profit(t *testing.T, s *Service, days int) *Profit {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	today := profitNow.In(loc)
	out, err := s.Profit(context.Background(), today.AddDate(0, 0, 1-days).Format(time.DateOnly), today.Format(time.DateOnly), "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func findGroup(t *testing.T, p *Profit, id int64) ProfitGroup {
	t.Helper()
	for _, g := range p.Groups {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("group %d missing in %+v", id, p.Groups)
	return ProfitGroup{}
}

func about(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func viaKey(account int64, key uint) storage.Sub2APICostSource {
	return storage.Sub2APICostSource{AccountID: account, Kind: storage.CostFromGateway, GatewayKeyID: key}
}

// 路由倍率是为了排优先级填的，成本必须按上游真实倍率算。
func TestCostUsesTheRealUpstreamRatio(t *testing.T) {
	s, f, db := profitService(t)
	hour := profitNow.Add(-time.Hour)
	recorded := used(7, 1, "便宜", "deepseek-v4-pro", 100, 0.103, hour)
	recorded.SourceRatio = ptr(0.05)
	failed := used(7, 1, "便宜", "deepseek-v4-pro", 100, 0.103, hour)
	failed.Success = false
	create(t, db,
		&storage.Channel{ID: 1, Name: "A", Type: "sub2api", SiteURL: "https://a", Username: "u", PasswordCipher: "x"},
		&storage.RateSnapshot{ChannelID: 1, ModelName: "便宜", Ratio: 0.08},
		&storage.RateChangeLog{ChannelID: 1, ModelName: "便宜", OldRatio: ptr(0.06), NewRatio: 0.07, ChangedAt: hour.Add(-2 * time.Hour)},
		&storage.RateChangeLog{ChannelID: 1, ModelName: "便宜", OldRatio: ptr(0.07), NewRatio: 0.08, ChangedAt: hour.Add(30 * time.Minute)},
		&storage.GatewayProvider{ID: 3, Name: "直连", BaseURL: "https://p", APIKeyCipher: "x", DefaultBillingRate: 0.2},
		recorded, failed,
		used(7, 1, "便宜", "deepseek-v4-pro", 100, 0.103, hour),                       // 当时是 0.07
		used(7, 1, "便宜", "deepseek-v4-pro", 100, 0.103, hour.Add(-3*time.Hour)),     // 当时是 0.06
		used(7, 1, "便宜", "deepseek-v4-pro", 100, 0.103, hour.Add(-90*24*time.Hour)), // 不在时间范围
		used(7, 1, "删掉的", "deepseek-v4-pro", 100, 0.12, hour),                       // 查不到，按路由倍率估
	)
	direct := used(7, 0, "", "deepseek-v4-pro", 100, 0.9, hour)
	direct.GatewayProviderID = 3
	create(t, db, direct)
	f.usage = []soldUsage{soldBy(11, 1, "deepseek-v4-pro", "deepseek-v4-pro", 6, 1000, 80)}
	save(t, s, 1, viaKey(11, 7))

	g := findGroup(t, profit(t, s, 1), 1)
	about(t, "cost", g.Cost, 5+7+6+12+20)
	about(t, "guessed", g.Guessed, 12)
	about(t, "revenue", g.Revenue, 80)
	about(t, "unknown", g.Unknown, 0)
}

func TestMoneyUnitsOnBothSides(t *testing.T) {
	s, f, db := profitService(t)
	log := used(7, 1, "g", "deepseek-v4-pro", 100, 1, profitNow.Add(-time.Hour))
	log.SourceRatio = ptr(0.1)
	create(t, db,
		&storage.Channel{ID: 1, Name: "A", Type: "newapi", SiteURL: "https://a", Username: "u", PasswordCipher: "x", RechargeMultiplier: ptr(2.0)},
		log)
	f.usage = []soldUsage{soldBy(11, 1, "deepseek-v4-pro", "deepseek-v4-pro", 1, 1000, 30)}
	save(t, s, 0.5, viaKey(11, 7))
	g := findGroup(t, profit(t, s, 1), 1)
	about(t, "revenue", g.Revenue, 15)
	about(t, "cost", g.Cost, 5)
}

func TestASharedKeyIsSplitByUsageAndMappedModelsMatch(t *testing.T) {
	s, f, db := profitService(t)
	log := used(7, 1, "g", "DeepSeek-v4-pro", 100, 1, profitNow.Add(-time.Hour))
	log.SourceRatio = ptr(1.0)
	create(t, db, log)
	f.usage = []soldUsage{
		soldBy(11, 1, "my-alias", "deepseek-v4-pro", 3, 3000, 90),
		soldBy(11, 2, "deepseek-v4-pro", "deepseek-v4-pro", 1, 1000, 20),
	}
	save(t, s, 1, viaKey(11, 7))
	p := profit(t, s, 1)
	about(t, "group 1", findGroup(t, p, 1).Cost, 75)
	about(t, "group 2", findGroup(t, p, 2).Cost, 25)
	about(t, "total", p.Total.Cost, 100)
	if name := findGroup(t, p, 1).Models[0].Name; name != "my-alias" {
		t.Fatalf("model = %q", name)
	}
}

func TestWhatHasNoKnownCostIsNotProfit(t *testing.T) {
	s, f, db := profitService(t)
	create(t, db, used(7, 1, "g", "mystery", 0, 1, profitNow.Add(-time.Hour)))
	f.usage = []soldUsage{
		soldBy(11, 1, "mystery", "mystery", 1, 1000, 10),                 // 网关没有价格，记的是 0
		soldBy(99, 1, "deepseek-v4-pro", "deepseek-v4-pro", 1, 1000, 20), // 账号没有设置来源
		soldBy(99, 77, "x", "x", 1, 1, 5),                                // 分组已经删掉
	}
	save(t, s, 1, viaKey(11, 7))
	p := profit(t, s, 1)
	g := findGroup(t, p, 1)
	about(t, "unknown", g.Unknown, 30)
	about(t, "cost", g.Cost, 0)
	if old := findGroup(t, p, 77); old.Name != "旧名字" || old.Unknown != 5 {
		t.Fatalf("deleted group = %+v", old)
	}
}

func TestFallbackPricesAreMarkedAsGuesses(t *testing.T) {
	s, f, db := profitService(t)
	log := used(7, 1, "g", "deepseek-unknown", 100, 1, profitNow.Add(-time.Hour))
	log.SourceRatio = ptr(0.1)
	create(t, db, log)
	f.usage = []soldUsage{
		soldBy(11, 1, "deepseek-unknown", "deepseek-unknown", 1, 1000, 20),
		soldBy(12, 2, "deepseek-unknown", "deepseek-unknown", 1, 1_000_000, 20),
	}
	save(t, s, 1, viaKey(11, 7), storage.Sub2APICostSource{AccountID: 12, Kind: storage.CostFromRate, Rate: 0.5})
	p := profit(t, s, 1)
	for id, want := range map[int64]float64{1: 10, 2: 5} {
		g := findGroup(t, p, id)
		about(t, "cost", g.Cost, want)
		about(t, "guessed", g.Guessed, want)
	}
}

func TestDirectAccounts(t *testing.T) {
	s, f, db := profitService(t)
	create(t, db,
		&storage.Channel{ID: 1, Name: "A", Type: "sub2api", SiteURL: "https://a", Username: "u", PasswordCipher: "x"},
		&storage.RateSnapshot{ChannelID: 1, ModelName: "Ultra", Ratio: 0.6})
	f.usage = []soldUsage{
		soldBy(13, 2, "gemini-4-neon", "gemini-4-neon", 1, 1_000_000, 9),
		soldBy(11, 1, "deepseek-v4-pro", "deepseek-v4-pro", 1, 1_000_000, 9),
	}
	save(t, s, 1,
		storage.Sub2APICostSource{AccountID: 13, Kind: storage.CostFromUpstream, ChannelID: 1, SourceGroup: "Ultra"},
		storage.Sub2APICostSource{AccountID: 11, Kind: storage.CostFromRate, Rate: 0.3})
	p := profit(t, s, 1)
	about(t, "upstream", findGroup(t, p, 2).Cost, 6)
	about(t, "rate", findGroup(t, p, 1).Cost, 3)
}

func TestAnAccountsShareOfTheRevenue(t *testing.T) {
	s, f, db := profitService(t)
	log := used(7, 1, "g", "deepseek-v4-pro", 100, 1, profitNow.Add(-time.Hour))
	log.SourceRatio = ptr(0.1)
	create(t, db, log)
	f.usage = []soldUsage{
		{11, 1, "deepseek-v4-pro", "deepseek-v4-pro", usageStat{Requests: 1, InputTokens: 1000, Cost: 300, ActualCost: 30}},
		{99, 1, "deepseek-v4-pro", "deepseek-v4-pro", usageStat{Requests: 1, InputTokens: 1000, Cost: 100, ActualCost: 10}},
	}
	save(t, s, 1, viaKey(11, 7))
	g := findGroup(t, profit(t, s, 1), 1)
	about(t, "revenue", g.Revenue, 40)
	about(t, "unknown", g.Unknown, 10)
}

// 没单独定价的模型，售价跟着官方价走，官方价打折时不能误报亏本。
func TestMarginNowIgnoresTimeOfDayDiscounts(t *testing.T) {
	s, _, _ := profitService(t)
	save(t, s, 1)
	rate := 0.12
	g := &groupRecord{adminGroup: adminGroup{RateMultiplier: &rate}}
	half := &Pricing{BillingMode: "token", InputPrice: ptr(0.000005), OutputPrice: ptr(0.00001)}
	official := &OfficialPricing{InputPrice: ptr(0.000005), OutputPrice: ptr(0.00001)}
	m := &modelRecord{name: "deepseek-v4-pro", pricing: half, official: official}
	about(t, "default price", s.marginNow(g, m, 0.09, 0.09, 1).Low, 0.25)
	m.override = true // 单独定的价不会跟着打折，按平时的成本算
	about(t, "own price", s.marginNow(g, m, 0.09, 0.09, 1).Low, -0.5)
	m.name, m.official = "no such model", nil
	if s.marginNow(g, m, 0.09, 0.09, 1) != nil {
		t.Fatal("nothing to compare with")
	}
}

// 分组 1 倍率 0.12：deepseek-v4-pro 单独定价（输入 0.75 倍官方价），deepseek-v4-flash 用默认价。
func TestMarginNowFlagsLossesNobodyHasHitYet(t *testing.T) {
	s, _, db := profitService(t)
	create(t, db,
		&storage.Channel{ID: 1, Name: "A", Type: "sub2api", SiteURL: "https://a", Username: "u", PasswordCipher: "x"},
		&storage.RateSnapshot{ChannelID: 1, ModelName: "便宜", Ratio: 0.05},
		&storage.RateSnapshot{ChannelID: 1, ModelName: "贵", Ratio: 0.1},
		&storage.GatewayKey{ID: 7, GroupID: 4, Name: "k", KeyHash: "h", KeyPrefix: "p", KeyCipher: "c"},
		&storage.GatewayRoute{GatewayGroupID: 4, Position: 0, SourceChannelID: 1, SourceGroupName: "便宜", Enabled: true},
		&storage.GatewayRoute{GatewayGroupID: 4, Position: 1, SourceChannelID: 1, SourceGroupName: "贵", Enabled: true},
	)
	save(t, s, 1, viaKey(11, 7))
	g := findGroup(t, profit(t, s, 1), 1)
	if len(g.Models) != 1 || g.Models[0].Name != "deepseek-v4-pro" {
		t.Fatalf("only the losing model should be listed: %+v", g.Models)
	}
	about(t, "pro low", g.Models[0].Now.Low, 1-0.1/0.09)
	about(t, "pro high", g.Models[0].Now.High, 1-0.05/0.09)
	if g.Now.Low != g.Models[0].Now.Low || g.Requests != 0 {
		t.Fatalf("group = %+v", g)
	}

	// 提价后不再亏，也就不用列出来
	apply(t, s, Edits{Models: []ModelEdit{{GroupID: 1, Model: "deepseek-v4-pro", Price: &PriceEdit{Input: 1.8, Output: 3.6, CacheRead: ptr(0.18), CacheWrite: ptr(1.8)}}}})
	if p := profit(t, s, 1); len(p.Groups) != 0 {
		t.Fatalf("stale after a price change: %+v", p.Groups)
	}
}

func TestProfitIsCachedUntilSettingsChange(t *testing.T) {
	s, f, _ := profitService(t)
	f.usage = []soldUsage{soldBy(11, 1, "deepseek-v4-pro", "deepseek-v4-pro", 1, 1_000_000, 9)}
	first := profit(t, s, 7)
	before := f.hits.Load()
	if profit(t, s, 7) != first || f.hits.Load() != before {
		t.Fatal("not cached")
	}
	save(t, s, 2)
	about(t, "revenue", profit(t, s, 7).Total.Revenue, 18)
}

// 看过去的某一天时，那天之后的成本不能算进来。
func TestProfitOfAPastDay(t *testing.T) {
	s, f, db := profitService(t)
	at := func(day, hour int) time.Time { // 北京时间
		return time.Date(2026, 12, day, hour-8, 0, 0, 0, time.UTC)
	}
	for _, when := range []time.Time{at(24, 23), at(25, 0), at(25, 23), at(26, 0)} {
		log := used(7, 1, "g", "deepseek-v4-pro", 100, 1, when)
		log.SourceRatio = ptr(0.1)
		create(t, db, log)
	}
	sale := soldBy(11, 1, "deepseek-v4-pro", "deepseek-v4-pro", 2, 1000, 50)
	sale.OutputTokens, sale.CacheReadTokens, sale.CacheCreationTokens, sale.Cost = 200, 3000, 40, 400
	f.usage = []soldUsage{sale}
	save(t, s, 0.5, viaKey(11, 7))
	p, err := s.Profit(context.Background(), "2026-12-25", "2026-12-25", "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	about(t, "cost", p.Total.Cost, 20)
	if want := at(26, 0); !p.To.Equal(want) {
		t.Fatalf("to = %v, want %v", p.To, want)
	}
	got := p.Total
	if got.InputTokens != 1000 || got.OutputTokens != 200 || got.CacheReadTokens != 3000 || got.CacheCreationTokens != 40 || got.ListCredits != 400 || got.PaidCredits != 50 {
		t.Fatalf("usage = %+v", got)
	}
}

func TestProfitDates(t *testing.T) {
	s, _, _ := profitService(t)
	for name, days := range map[string][2]string{
		"missing": {"", ""}, "backwards": {"2026-12-26", "2026-12-25"}, "future": {"2026-12-27", "2026-12-27"},
		"too long": {"2026-09-25", "2026-12-26"}, "not a date": {"2026-13-01", "2026-13-02"},
	} {
		if _, err := s.Profit(context.Background(), days[0], days[1], "Asia/Shanghai"); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := s.Profit(context.Background(), "2026-09-26", "2026-12-26", "Asia/Shanghai"); err != nil {
		t.Errorf("92 days: %v", err)
	}
}

func TestCostSettings(t *testing.T) {
	s, _, db := profitService(t)
	create(t, db,
		&storage.Channel{ID: 1, Name: "A", Type: "sub2api", SiteURL: "https://a", Username: "u", PasswordCipher: "x"},
		&storage.RateSnapshot{ChannelID: 1, ModelName: "Ultra", Ratio: 0.6})
	save(t, s, 0.8, storage.Sub2APICostSource{AccountID: 13, Kind: storage.CostFromUpstream, ChannelID: 1, SourceGroup: "Ultra", Rate: 9, GatewayKeyID: 4})
	got, err := s.CostSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.CreditPrice != 0.8 || len(got.Sources) != 1 || got.Sources[0].Rate != 0 || got.Sources[0].GatewayKeyID != 0 {
		t.Fatalf("settings = %+v", got)
	}
	if len(got.Accounts) != 6 || got.Accounts[0].Name == "" || got.Accounts[0].Groups[0] != "国模" || len(got.Upstreams) != 1 {
		t.Fatalf("options = %+v", got)
	}
	for name, bad := range map[string][]storage.Sub2APICostSource{
		"no key":    {{AccountID: 1, Kind: storage.CostFromGateway}},
		"no group":  {{AccountID: 1, Kind: storage.CostFromUpstream, ChannelID: 1}},
		"negative":  {{AccountID: 1, Kind: storage.CostFromRate, Rate: -1}},
		"bad kind":  {{AccountID: 1, Kind: "x"}},
		"duplicate": {{AccountID: 1, Kind: storage.CostFromRate}, {AccountID: 1, Kind: storage.CostFromRate}},
	} {
		if s.SaveCostSettings(1, bad) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if s.SaveCostSettings(0, nil) == nil {
		t.Error("a zero price was accepted")
	}
	for _, tz := range []string{"", "Local", "Nowhere/None"} {
		if _, err := s.Profit(context.Background(), "2026-12-26", "2026-12-26", tz); err == nil {
			t.Errorf("timezone %q was accepted", tz)
		}
	}
}

// 接线台要知道每个网关密钥供给哪些 sub2api 分组：账号 13 在哪些分组里，密钥 4 就供给哪些分组。
func TestGatewayUses(t *testing.T) {
	s, _, _ := profitService(t)
	save(t, s, 1, storage.Sub2APICostSource{AccountID: 13, Kind: storage.CostFromGateway, GatewayKeyID: 4})
	got, err := s.GatewayUses(context.Background())
	if err != nil || len(got) == 0 {
		t.Fatalf("uses = %+v err = %v", got, err)
	}
	for _, use := range got {
		if use.KeyID != 4 || use.Name == "" || use.RateMultiplier <= 0 {
			t.Fatalf("use = %+v", use)
		}
	}
}
