package plaza

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

const healthRange = "24h"

// PublicCatalog 门户网站的模型广场数据。
type PublicCatalog struct {
	Description string        `json:"description"` // 固定为空：说明文字由门户自己写
	Summary     PublicSummary `json:"summary"`
	Vendors     []VendorView  `json:"vendors"`
	Groups      []PublicGroup `json:"groups"`
}

type PublicSummary struct {
	UniqueModelCount  int       `json:"unique_model_count"`
	GroupCount        int       `json:"group_count"`
	VendorCount       int       `json:"vendor_count"`
	MinRateMultiplier *float64  `json:"min_rate_multiplier"`
	Source            string    `json:"source"`
	SyncedAt          time.Time `json:"synced_at"`
}

type PublicGroup struct {
	ID                        int64         `json:"id"`
	Name                      string        `json:"name"`
	Description               string        `json:"description"`
	Platform                  string        `json:"platform"`
	SubscriptionType          string        `json:"subscription_type"`
	RateMultiplier            float64       `json:"rate_multiplier"`
	UserRateMultiplier        *float64      `json:"user_rate_multiplier,omitempty"`
	EffectiveRate             float64       `json:"effective_rate"`
	PeakRateEnabled           bool          `json:"peak_rate_enabled"`
	PeakStart                 string        `json:"peak_start"`
	PeakEnd                   string        `json:"peak_end"`
	PeakRateMultiplier        float64       `json:"peak_rate_multiplier"`
	IsExclusive               bool          `json:"is_exclusive"`
	ImageRateIndependent      bool          `json:"image_rate_independent"`
	ImageRateMultiplier       *float64      `json:"image_rate_multiplier,omitempty"`
	VideoRateIndependent      bool          `json:"video_rate_independent"`
	VideoRateMultiplier       *float64      `json:"video_rate_multiplier,omitempty"`
	LongContextPricingEnabled *bool         `json:"long_context_pricing_enabled,omitempty"`
	ModelSource               string        `json:"model_source"`
	Health                    *GroupHealth  `json:"health,omitempty"`
	Models                    []PublicModel `json:"models"`
}

type PublicModel struct {
	Name             string            `json:"name"`
	CanonicalName    string            `json:"canonical_name"`
	Vendor           string            `json:"vendor"`
	Platform         string            `json:"platform"`
	HasPriceOverride bool              `json:"has_price_override,omitempty"`
	PricingStatus    string            `json:"pricing_status"`
	Pricing          *Pricing          `json:"pricing"`
	EffectivePricing *EffectivePricing `json:"effective_pricing"`
	OfficialPricing  *OfficialPricing  `json:"official_pricing"`
	LongContextBasis string            `json:"long_context_basis,omitempty"`
	TimePricing      rawTime           `json:"time_pricing,omitempty"`
}

type GroupHealth struct {
	Overall      string   `json:"overall"`
	Score        *float64 `json:"score"`
	SuccessRate  *float64 `json:"success_rate"`
	RequestCount float64  `json:"request_count"`
	P50TTFTMs    *float64 `json:"p50_ttft_ms"`
	AvgTTFTMs    *float64 `json:"avg_ttft_ms"`
	Range        string   `json:"range"`
}

// viewer 当前访客在 sub2api 里的可见分组和专属倍率。allowed 为 nil 表示未登录。
type viewer struct {
	allowed map[int64]bool
	rates   map[int64]float64
	health  map[int64]*GroupHealth
}

// Public 组装给网站的数据。authorization 是访客自己的 sub2api 登录凭证，
// 原样交给 sub2api 判断他能看到哪些分组，这里不解析也不保存。
func (s *Service) Public(ctx context.Context, authorization, acceptLanguage string) (*PublicCatalog, error) {
	cat, err := s.load(ctx, false)
	if err != nil {
		return nil, err
	}
	who := s.viewer(ctx, strings.TrimSpace(authorization))
	restricted := who.restrictsPublic(cat)

	out := &PublicCatalog{Groups: []PublicGroup{}}
	models := map[string]string{}
	for i := range cat.groups {
		g := &cat.groups[i]
		if !g.active() || g.accounts == 0 || !who.sees(g, restricted) {
			continue
		}
		view := g.public(who, acceptLanguage)
		if len(view.Models) == 0 {
			continue
		}
		for _, m := range view.Models {
			models[m.CanonicalName] = m.Vendor
		}
		if min := out.Summary.MinRateMultiplier; min == nil || view.EffectiveRate < *min {
			rate := view.EffectiveRate
			out.Summary.MinRateMultiplier = &rate
		}
		out.Groups = append(out.Groups, view)
	}
	sort.SliceStable(out.Groups, func(i, j int) bool {
		a, b := out.Groups[i], out.Groups[j]
		if a.EffectiveRate != b.EffectiveRate {
			return a.EffectiveRate < b.EffectiveRate
		}
		return a.Name < b.Name
	})
	counts := map[string]int{}
	for _, vendor := range models {
		counts[vendor]++
	}
	if out.Vendors, err = s.orderVendors(counts); err != nil {
		return nil, err
	}
	out.Summary.UniqueModelCount, out.Summary.VendorCount, out.Summary.GroupCount = len(models), len(counts), len(out.Groups)
	out.Summary.Source, out.Summary.SyncedAt = "flow-router", cat.syncedAt
	return out, nil
}

func (s *Service) viewer(ctx context.Context, authorization string) viewer {
	if authorization == "" {
		return viewer{}
	}
	c, err := s.client()
	if err != nil {
		return viewer{}
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	var (
		wg     sync.WaitGroup
		groups []struct {
			ID int64 `json:"id"`
		}
		groupErr error
		who      viewer
	)
	wg.Add(3)
	go func() { defer wg.Done(); groupErr = c.user(ctx, "/groups/available", authorization, &groups) }()
	go func() { defer wg.Done(); _ = c.user(ctx, "/groups/rates", authorization, &who.rates) }()
	go func() { defer wg.Done(); who.health = c.groupHealth(ctx, authorization) }()
	wg.Wait()
	if groupErr != nil {
		// 登录过期或 sub2api 不认：按未登录处理，绝不露出专属分组。
		return viewer{}
	}
	who.allowed = map[int64]bool{}
	for _, g := range groups {
		who.allowed[g.ID] = true
	}
	return who
}

// restrictsPublic 这个用户被限制了公开分组：公开的一个都不在他的可用列表里。
func (v viewer) restrictsPublic(cat *catalog) bool {
	if v.allowed == nil {
		return false
	}
	hasStandard := false
	for i := range cat.groups {
		g := &cat.groups[i]
		if g.IsExclusive {
			continue
		}
		if v.allowed[g.ID] {
			return false
		}
		hasStandard = hasStandard || g.SubscriptionType != "subscription"
	}
	return hasStandard
}

func (v viewer) sees(g *groupRecord, restricted bool) bool {
	if v.allowed == nil {
		return !g.IsExclusive
	}
	if v.allowed[g.ID] {
		return true
	}
	// 没开通的公开订阅分组照样展示，方便用户了解
	return !g.IsExclusive && !restricted && g.SubscriptionType == "subscription"
}

func (g *groupRecord) public(who viewer, acceptLanguage string) PublicGroup {
	peak := 1.0
	if g.PeakRateMultiplier != nil {
		peak = *g.PeakRateMultiplier
	}
	out := PublicGroup{
		ID: g.ID, Name: localized(g.I18n.Name, acceptLanguage, g.Name),
		Description: localized(g.I18n.Description, acceptLanguage, g.Description),
		Platform:    g.Platform, SubscriptionType: g.SubscriptionType,
		RateMultiplier: g.rate(), EffectiveRate: g.rate(),
		PeakRateEnabled: g.PeakRateEnabled, PeakStart: g.PeakStart, PeakEnd: g.PeakEnd, PeakRateMultiplier: peak,
		IsExclusive:          g.IsExclusive,
		ImageRateIndependent: g.ImageRateIndependent, ImageRateMultiplier: g.ImageRateMultiplier,
		VideoRateIndependent: g.VideoRateIndependent, VideoRateMultiplier: g.VideoRateMultiplier,
		LongContextPricingEnabled: g.LongContextPricingEnabled,
		ModelSource:               g.source, Health: who.health[g.ID], Models: []PublicModel{},
	}
	if out.SubscriptionType == "" {
		out.SubscriptionType = "standard"
	}
	if rate, ok := who.rates[g.ID]; ok {
		out.UserRateMultiplier, out.EffectiveRate = &rate, rate
	}
	for _, m := range g.models {
		// 没有价格的模型 sub2api 按 $0 计费，定价之前不对外展示
		if !m.listed || m.pricing == nil {
			continue
		}
		out.Models = append(out.Models, PublicModel{
			Name: m.name, CanonicalName: canonical(m.name), Vendor: m.vendor, Platform: m.platform,
			HasPriceOverride: m.override, PricingStatus: "priced", Pricing: m.pricing,
			EffectivePricing: m.pricing.scaled(g.appliedRate(m.pricing.BillingMode, out.EffectiveRate)),
			OfficialPricing:  m.official, LongContextBasis: m.longContextBasis, TimePricing: m.timePricing,
		})
	}
	return out
}

// appliedRate 图片、视频可以有不跟随分组的独立倍率。
func (g *groupRecord) appliedRate(mode string, groupRate float64) float64 {
	independent, rate := false, (*float64)(nil)
	switch mode {
	case "image":
		independent, rate = g.ImageRateIndependent, g.ImageRateMultiplier
	case "video":
		independent, rate = g.VideoRateIndependent, g.VideoRateMultiplier
	}
	if !independent {
		return groupRate
	}
	if rate == nil {
		return 1
	}
	return *rate
}

func localized(texts map[string]string, acceptLanguage, fallback string) string {
	for _, part := range strings.Split(acceptLanguage, ",") {
		lang := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if lang == "" {
			continue
		}
		if text := texts[lang]; text != "" {
			return text
		}
		if text := texts[strings.SplitN(lang, "-", 2)[0]]; text != "" {
			return text
		}
	}
	return fallback
}

// groupHealth 线路可用率，锦上添花：监控没开就没有。
func (c *client) groupHealth(ctx context.Context, authorization string) map[int64]*GroupHealth {
	var data struct {
		Items []struct {
			GroupID *int64 `json:"group_id"`
			Metrics struct {
				RequestCount float64  `json:"request_count"`
				SuccessRate  *float64 `json:"success_rate"`
				TTFT         struct {
					P50 *float64 `json:"p50_ms"`
					Avg *float64 `json:"avg_ms"`
				} `json:"ttft"`
			} `json:"metrics"`
			Health struct {
				Overall string   `json:"overall"`
				Score   *float64 `json:"score"`
			} `json:"health"`
		} `json:"items"`
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := c.user(ctx, "/channel-monitor-v2/matrix?range="+healthRange+"&group_by=platform_group", authorization, &data); err != nil {
		return nil
	}
	out := map[int64]*GroupHealth{}
	for _, row := range data.Items {
		if row.GroupID == nil || row.Metrics.RequestCount <= 0 {
			continue
		}
		overall := row.Health.Overall
		if overall == "" {
			overall = "unknown"
		}
		out[*row.GroupID] = &GroupHealth{
			Overall: overall, Score: row.Health.Score, SuccessRate: row.Metrics.SuccessRate,
			RequestCount: row.Metrics.RequestCount, P50TTFTMs: row.Metrics.TTFT.P50, AvgTTFTMs: row.Metrics.TTFT.Avg, Range: healthRange,
		}
	}
	return out
}
