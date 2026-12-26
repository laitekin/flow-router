package plaza

import (
	"context"
	"sort"
	"time"
)

// Overview 管理页看到的全貌，包含网站上不展示的分组和模型，以及原因。
type Overview struct {
	SyncedAt time.Time       `json:"synced_at"`
	Error    string          `json:"error,omitempty"` // 最近一次刷新失败；此时数据是上一次的
	Vendors  []VendorView    `json:"vendors"`
	Groups   []OverviewGroup `json:"groups"`
	Models   []OverviewModel `json:"models"`
}

type OverviewGroup struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Platform       string  `json:"platform"`
	Active         bool    `json:"active"`
	IsExclusive    bool    `json:"is_exclusive"`
	RateMultiplier float64 `json:"rate_multiplier"`
	Accounts       int     `json:"accounts"`
	Allowlist      bool    `json:"allowlist"`     // 是否开了模型白名单
	OpenAccounts   int     `json:"open_accounts"` // 没有限定模型的账号数
	ModelCount     int     `json:"model_count"`   // 能调用的，不含未上架的
	UnpricedCount  int     `json:"unpriced_count"`
}

// OverviewModel 一个模型在各分组里的情况。
type OverviewModel struct {
	Name   string          `json:"name"`
	Vendor string          `json:"vendor"`
	Listed bool            `json:"listed"` // 至少在一个公开分组里展示
	Offers []OverviewOffer `json:"offers"`
}

type OverviewOffer struct {
	GroupID     int64    `json:"group_id"`
	BillingMode string   `json:"billing_mode,omitempty"`
	Listed      bool     `json:"listed"`    // 在这个分组里能不能调用
	Supported   bool     `json:"supported"` // 有账号配置了这个模型
	Priced      bool     `json:"priced"`
	Override    bool     `json:"override"`
	InputPrice  *float64 `json:"input_price"` // 实付价，每 token / 每次
	OutputPrice *float64 `json:"output_price"`
	UnitPrice   *float64 `json:"unit_price"`
	// 分组自己定的缓存价；沿用默认价时为空
	CacheReadPrice  *float64 `json:"cache_read_price"`
	CacheWritePrice *float64 `json:"cache_write_price"`
}

func (s *Service) Overview(ctx context.Context, refresh bool) (*Overview, error) {
	cat, err := s.load(ctx, refresh)
	out := &Overview{Groups: []OverviewGroup{}, Models: []OverviewModel{}}
	if err != nil {
		// 手动刷新失败：有旧数据就给旧数据，并说明原因
		out.Error = err.Error()
		if cat, _ = s.load(ctx, false); cat == nil {
			return nil, err
		}
	}
	s.mu.Lock()
	if out.Error == "" && s.lastErr != nil {
		out.Error = s.lastErr.Error()
	}
	s.mu.Unlock()

	out.SyncedAt = cat.syncedAt
	models := map[string]*OverviewModel{}
	for i := range cat.groups {
		g := &cat.groups[i]
		view := OverviewGroup{
			ID: g.ID, Name: g.Name, Platform: g.Platform, Active: g.active(), IsExclusive: g.IsExclusive,
			RateMultiplier: g.rate(), Accounts: g.accounts,
			Allowlist: g.ModelAllowlist.on(), OpenAccounts: g.openAccounts,
		}
		for _, m := range g.models {
			key := canonical(m.name)
			row := models[key]
			if row == nil {
				row = &OverviewModel{Name: m.name, Vendor: m.vendor, Offers: []OverviewOffer{}}
				models[key] = row
			}
			offer := OverviewOffer{GroupID: g.ID, Listed: m.listed, Supported: m.supported, Priced: m.pricing != nil, Override: m.override}
			if m.listed {
				view.ModelCount++
				if m.pricing == nil {
					view.UnpricedCount++
				}
			}
			if own := g.override(m.name); own != nil {
				paid := own.scaled(g.rate())
				offer.CacheReadPrice, offer.CacheWritePrice = paid.CacheReadPrice, paid.CacheWritePrice
			}
			if m.pricing != nil {
				paid := m.pricing.scaled(g.appliedRate(m.pricing.BillingMode, g.rate()))
				offer.BillingMode, offer.InputPrice, offer.OutputPrice = paid.BillingMode, paid.InputPrice, paid.OutputPrice
				offer.UnitPrice = paid.unitPrice()
				row.Listed = row.Listed || (m.listed && view.Active && !g.IsExclusive && g.accounts > 0)
			}
			row.Offers = append(row.Offers, offer)
		}
		out.Groups = append(out.Groups, view)
	}
	counts := map[string]int{}
	for _, row := range models {
		// 数量和默认顺序按网站上展示的算，与 Public 一致；没有在售模型的厂商排在最后
		if row.Listed {
			counts[row.Vendor]++
		} else {
			counts[row.Vendor] += 0
		}
		out.Models = append(out.Models, *row)
	}
	sort.Slice(out.Models, func(i, j int) bool { return canonical(out.Models[i].Name) < canonical(out.Models[j].Name) })
	sort.SliceStable(out.Groups, func(i, j int) bool { return out.Groups[i].RateMultiplier < out.Groups[j].RateMultiplier })
	if out.Vendors, err = s.orderVendors(counts); err != nil {
		return nil, err
	}
	return out, nil
}

// unitPrice 按次计费的价格；分尺寸定价时取最低一档。
func (p *EffectivePricing) unitPrice() *float64 {
	lowest := positive(p.PerRequestPrice)
	if p.BillingMode == "token" {
		return lowest
	}
	for _, iv := range p.Intervals {
		if v := positive(iv.PerRequestPrice); v != nil && (lowest == nil || *v < *lowest) {
			lowest = v
		}
	}
	return lowest
}
