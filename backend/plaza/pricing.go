package plaza

import (
	"encoding/json"
	"math"
	"strings"
)

// 价格的合成规则与 sub2api 的计费、展示口径一致。所有单价都是「每 token 美元」，
// 图片 / 按次模型用 per_request_price；nil 表示没有这一项。

// Interval 一个上下文长度档位（token 计费），或一个图片尺寸档位（按次计费）。
type Interval struct {
	MinTokens            float64  `json:"min_tokens"`
	MaxTokens            *float64 `json:"max_tokens"`
	TierLabel            string   `json:"tier_label,omitempty"`
	InputPrice           *float64 `json:"input_price"`
	OutputPrice          *float64 `json:"output_price"`
	CacheWritePrice      *float64 `json:"cache_write_price"`
	CacheReadPrice       *float64 `json:"cache_read_price"`
	PerRequestPrice      *float64 `json:"per_request_price"`
	CacheWrite1hPrice    *float64 `json:"cache_write_1h_price,omitempty"`
	CacheWrite12hPrice   *float64 `json:"cache_write_12h_price,omitempty"`
	InputMultiplier      *float64 `json:"input_multiplier,omitempty"`
	OutputMultiplier     *float64 `json:"output_multiplier,omitempty"`
	CacheWriteMultiplier *float64 `json:"cache_write_multiplier,omitempty"`
	CacheReadMultiplier  *float64 `json:"cache_read_multiplier,omitempty"`
}

// Pricing 一个模型的单价。既是 sub2api 返回的形状，也是对外输出的形状。
type Pricing struct {
	BillingMode                string             `json:"billing_mode"`
	InputPrice                 *float64           `json:"input_price"`
	OutputPrice                *float64           `json:"output_price"`
	CacheWritePrice            *float64           `json:"cache_write_price"`
	CacheReadPrice             *float64           `json:"cache_read_price"`
	PerRequestPrice            *float64           `json:"per_request_price"`
	CacheWrite1hPrice          *float64           `json:"cache_write_1h_price,omitempty"`
	CacheWrite12hPrice         *float64           `json:"cache_write_12h_price,omitempty"`
	ReasoningEffortMultipliers map[string]float64 `json:"reasoning_effort_multipliers,omitempty"`
	Intervals                  []Interval         `json:"intervals"`
}

// EffectivePricing 乘上分组倍率后的实付价。
type EffectivePricing struct {
	Pricing
	AppliedRate float64 `json:"applied_rate"`
}

// OfficialPricing 官方参考价。
type OfficialPricing struct {
	InputPrice         *float64 `json:"input_price"`
	OutputPrice        *float64 `json:"output_price"`
	CacheWritePrice    *float64 `json:"cache_write_price"`
	CacheReadPrice     *float64 `json:"cache_read_price"`
	CacheWrite1hPrice  *float64 `json:"cache_write_1h_price,omitempty"`
	CacheWrite12hPrice *float64 `json:"cache_write_12h_price,omitempty"`
}

func firstPrice(values ...*float64) *float64 {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

func times(v *float64, factor float64) *float64 {
	if v == nil {
		return nil
	}
	out := *v * factor
	return &out
}

func positive(v *float64) *float64 {
	if v == nil || *v <= 0 || math.IsInf(*v, 0) || math.IsNaN(*v) {
		return nil
	}
	return v
}

// tierPrice 档位价：写了绝对价用绝对价，否则用基础价 × 档位倍率（没写倍率按 1）。
func tierPrice(absolute, multiplier, base *float64) *float64 {
	if absolute != nil {
		return absolute
	}
	if multiplier == nil {
		return base
	}
	return times(base, *multiplier)
}

func (iv Interval) resolve(base Pricing) Interval {
	out := iv
	out.InputPrice = tierPrice(iv.InputPrice, iv.InputMultiplier, base.InputPrice)
	out.OutputPrice = tierPrice(iv.OutputPrice, iv.OutputMultiplier, base.OutputPrice)
	out.CacheWritePrice = tierPrice(iv.CacheWritePrice, iv.CacheWriteMultiplier, base.CacheWritePrice)
	out.CacheReadPrice = tierPrice(iv.CacheReadPrice, iv.CacheReadMultiplier, base.CacheReadPrice)
	out.CacheWrite1hPrice = firstPrice(iv.CacheWrite1hPrice, iv.CacheWritePrice,
		tierPrice(nil, iv.CacheWriteMultiplier, base.CacheWrite1hPrice))
	if iv.CacheWrite12hPrice == nil && base.CacheWrite12hPrice != nil {
		out.CacheWrite12hPrice = firstPrice(iv.CacheWritePrice,
			tierPrice(nil, iv.CacheWriteMultiplier, base.CacheWrite12hPrice))
	}
	return out
}

// normalized 补默认计费方式、把只写了倍率的档位换算成绝对价、去掉没有意义的推理倍率。
func (p *Pricing) normalized() *Pricing {
	if p == nil {
		return nil
	}
	out := *p
	if out.BillingMode == "" {
		out.BillingMode = "token"
	}
	out.Intervals = make([]Interval, 0, len(p.Intervals))
	for _, iv := range p.Intervals {
		// 只有 token 档位相对基础价计算；图片 / 按次档位自带单价。
		if out.BillingMode == "token" {
			iv = iv.resolve(out)
		}
		out.Intervals = append(out.Intervals, iv)
	}
	out.ReasoningEffortMultipliers = nil
	for effort, v := range p.ReasoningEffortMultipliers {
		if v > 0 && v != 1 {
			if out.ReasoningEffortMultipliers == nil {
				out.ReasoningEffortMultipliers = map[string]float64{}
			}
			out.ReasoningEffortMultipliers[effort] = v
		}
	}
	return &out
}

// priced 至少有一项大于 0 的价格。没有价格的模型 sub2api 会按 $0 计费。
func (p *Pricing) priced() bool {
	if p == nil {
		return false
	}
	for _, v := range []*float64{p.InputPrice, p.OutputPrice, p.CacheWritePrice, p.CacheReadPrice, p.PerRequestPrice} {
		if positive(v) != nil {
			return true
		}
	}
	for _, iv := range p.Intervals {
		for _, v := range []*float64{iv.InputPrice, iv.OutputPrice, iv.CacheWritePrice, iv.CacheReadPrice, iv.PerRequestPrice} {
			if positive(v) != nil {
				return true
			}
		}
	}
	return false
}

// filledFrom 按 token 计费时，空着的项用 base 的价格补上。
func (p *Pricing) filledFrom(base *Pricing) *Pricing {
	if p == nil || base == nil || p.BillingMode != "token" {
		return p
	}
	out := *p
	out.InputPrice = firstPrice(p.InputPrice, base.InputPrice)
	out.OutputPrice = firstPrice(p.OutputPrice, base.OutputPrice)
	out.CacheWritePrice = firstPrice(p.CacheWritePrice, base.CacheWritePrice)
	out.CacheReadPrice = firstPrice(p.CacheReadPrice, base.CacheReadPrice)
	return &out
}

func (p *Pricing) scaled(rate float64) *EffectivePricing {
	if p == nil {
		return nil
	}
	out := EffectivePricing{Pricing: *p, AppliedRate: rate}
	out.InputPrice = times(p.InputPrice, rate)
	out.OutputPrice = times(p.OutputPrice, rate)
	out.CacheWritePrice = times(p.CacheWritePrice, rate)
	out.CacheReadPrice = times(p.CacheReadPrice, rate)
	out.PerRequestPrice = times(p.PerRequestPrice, rate)
	out.CacheWrite1hPrice = times(p.CacheWrite1hPrice, rate)
	out.CacheWrite12hPrice = times(p.CacheWrite12hPrice, rate)
	out.Intervals = make([]Interval, len(p.Intervals))
	for i, iv := range p.Intervals {
		iv.InputPrice = times(iv.InputPrice, rate)
		iv.OutputPrice = times(iv.OutputPrice, rate)
		iv.CacheWritePrice = times(iv.CacheWritePrice, rate)
		iv.CacheReadPrice = times(iv.CacheReadPrice, rate)
		iv.PerRequestPrice = times(iv.PerRequestPrice, rate)
		iv.CacheWrite1hPrice = times(iv.CacheWrite1hPrice, rate)
		iv.CacheWrite12hPrice = times(iv.CacheWrite12hPrice, rate)
		out.Intervals[i] = iv
	}
	return &out
}

// normalized 只保留大于 0 的参考价；一项都没有时返回 nil。
func (p *OfficialPricing) normalized() *OfficialPricing {
	if p == nil {
		return nil
	}
	out := OfficialPricing{
		InputPrice: positive(p.InputPrice), OutputPrice: positive(p.OutputPrice),
		CacheWritePrice: positive(p.CacheWritePrice), CacheReadPrice: positive(p.CacheReadPrice),
		CacheWrite1hPrice: positive(p.CacheWrite1hPrice), CacheWrite12hPrice: positive(p.CacheWrite12hPrice),
	}
	if firstPrice(out.InputPrice, out.OutputPrice, out.CacheWritePrice, out.CacheReadPrice) == nil {
		return nil
	}
	return &out
}

// withGroupImageTiers 分组图片价 > 渠道同档位价 > 渠道默认按次价，与 sub2api 实收一致。
func (p *Pricing) withGroupImageTiers(g *adminGroup) *Pricing {
	if p == nil || p.BillingMode != "image" || firstPrice(g.ImagePrice1K, g.ImagePrice2K, g.ImagePrice4K) == nil {
		return p
	}
	out := *p
	out.Intervals = []Interval{}
	for _, tier := range []struct {
		label string
		price *float64
	}{{"1K", g.ImagePrice1K}, {"2K", g.ImagePrice2K}, {"4K", g.ImagePrice4K}} {
		price := tier.price
		if price == nil {
			price = p.PerRequestPrice
			for _, iv := range p.Intervals {
				if strings.EqualFold(iv.TierLabel, tier.label) && iv.PerRequestPrice != nil {
					price = iv.PerRequestPrice
					break
				}
			}
		}
		if price != nil {
			out.Intervals = append(out.Intervals, Interval{TierLabel: tier.label, PerRequestPrice: price})
		}
	}
	return &out
}

// defaultPrice 是 GET /admin/channels/model-pricing 的返回。
type defaultPrice struct {
	Found bool `json:"found"`
	Pricing
}

func (d defaultPrice) split() (*Pricing, *OfficialPricing) {
	if !d.Found {
		return nil, nil
	}
	official := (&OfficialPricing{
		InputPrice: d.InputPrice, OutputPrice: d.OutputPrice,
		CacheWritePrice: d.CacheWritePrice, CacheReadPrice: d.CacheReadPrice, CacheWrite1hPrice: d.CacheWrite1hPrice,
	}).normalized()
	if official == nil {
		return nil, nil
	}
	pricing := &Pricing{
		InputPrice: official.InputPrice, OutputPrice: official.OutputPrice,
		CacheWritePrice: official.CacheWritePrice, CacheReadPrice: official.CacheReadPrice, CacheWrite1hPrice: official.CacheWrite1hPrice,
		ReasoningEffortMultipliers: d.ReasoningEffortMultipliers,
	}
	return pricing.normalized(), official
}

// rawTime 分时倍率原样透传。
type rawTime = json.RawMessage
