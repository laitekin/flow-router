package plaza

import (
	"sort"
	"strings"
	"time"
)

// catalog 一次完整读取的结果，构建后不再修改。包含全部分组和模型，
// 对外输出前再按价格、账号和可见性筛选。
type catalog struct {
	syncedAt time.Time
	groups   []groupRecord
}

type groupRecord struct {
	adminGroup
	accounts int // 可调度的账号数
	source   string
	models   []modelRecord
}

type modelRecord struct {
	name             string
	vendor           string
	platform         string
	pricing          *Pricing // nil = 没有价格
	official         *OfficialPricing
	override         bool // 分组单独定过价
	longContextBasis string
	timePricing      rawTime
}

func canonical(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func (g *adminGroup) rate() float64 {
	if g.RateMultiplier == nil {
		return 1
	}
	return *g.RateMultiplier
}

func (g *adminGroup) active() bool { return g.Status == "" || g.Status == "active" }

func (g *adminGroup) override(model string) *Pricing {
	target := canonical(model)
	for i := range g.ModelPricing {
		for _, name := range g.ModelPricing[i].Models {
			if canonical(name) == target {
				return g.ModelPricing[i].Pricing.normalized()
			}
		}
	}
	return nil
}

var concretePlatforms = map[string]bool{
	"anthropic": true, "openai": true, "gemini": true, "antigravity": true, "grok": true, "deepseek": true, "ollama_cloud": true,
}

type builder struct {
	groups       []groupRecord
	native       map[int64]map[string]nativeModel
	nativeBase   map[string]nativeModel // 没被分组改过价的条目，可借给其他分组
	nativeOffice map[string]*OfficialPricing
	defaults     map[string]cachedPrice
}

func newBuilder(groups []adminGroup, accounts []adminAccount, native []nativeGroup) *builder {
	b := &builder{
		native: map[int64]map[string]nativeModel{}, nativeBase: map[string]nativeModel{},
		nativeOffice: map[string]*OfficialPricing{}, defaults: map[string]cachedPrice{},
	}
	byID := map[int64]*adminGroup{}
	for i := range groups {
		byID[groups[i].ID] = &groups[i]
	}
	for _, ng := range native {
		models := map[string]nativeModel{}
		for _, m := range ng.Models {
			key := canonical(m.Name)
			models[key] = m
			if official := m.OfficialPricing.normalized(); official != nil && b.nativeOffice[key] == nil {
				b.nativeOffice[key] = official
			}
			g := byID[ng.ID]
			if _, ok := b.nativeBase[key]; !ok && (g == nil || g.override(m.Name) == nil) {
				b.nativeBase[key] = m
			}
		}
		b.native[ng.ID] = models
	}

	accountCount := map[int64]int{}
	accountModels := map[int64][]string{}
	for _, a := range accounts {
		if a.Status != "active" || !a.Schedulable {
			continue
		}
		for _, id := range a.GroupIDs {
			accountCount[id]++
			g := byID[id]
			if g == nil {
				continue
			}
			if g.Platform == "composite" && !concretePlatforms[a.Platform] || g.Platform != "composite" && g.Platform != a.Platform {
				continue
			}
			for name := range a.Credentials.ModelMapping {
				accountModels[id] = append(accountModels[id], name)
			}
		}
	}

	for _, g := range groups {
		var channel, priced []string
		for _, m := range b.native[g.ID] {
			channel = append(channel, m.Name)
		}
		for _, p := range g.ModelPricing {
			priced = append(priced, p.Models...)
		}
		names, source := groupModelNames(g.ModelAllowlist, channel, priced, accountModels[g.ID])
		rec := groupRecord{adminGroup: g, accounts: accountCount[g.ID], source: source}
		for _, name := range names {
			rec.models = append(rec.models, modelRecord{name: name, vendor: vendorOf(name)})
		}
		b.groups = append(b.groups, rec)
	}
	return b
}

// groupModelNames 分组能用哪些模型：开了白名单按白名单，否则取渠道、分组定价和账号映射的并集。
// 同名不同大小写只留一个，优先全小写。
func groupModelNames(allow *modelAllowlist, channel, priced, account []string) ([]string, string) {
	add := func(set map[string]string, name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		key := canonical(name)
		if old, ok := set[key]; !ok || (old != key && name == key) {
			set[key] = name
		}
	}
	pool := map[string]string{}
	for _, list := range [][]string{channel, priced, account} {
		for _, name := range list {
			if !strings.HasSuffix(strings.TrimSpace(name), "*") {
				add(pool, name)
			}
		}
	}
	out, source := pool, "account"
	switch {
	case allow != nil && allow.Enabled && len(allow.Models) > 0:
		source = "allowlist"
		if len(channel) > 0 {
			source = "mixed"
		}
		out = map[string]string{}
		for _, pattern := range allow.Models {
			pattern = strings.TrimSpace(pattern)
			prefix, wild := strings.CutSuffix(pattern, "*")
			if !wild {
				add(out, pattern)
				continue
			}
			for key, name := range pool {
				if strings.HasPrefix(key, strings.ToLower(prefix)) {
					add(out, name)
				}
			}
		}
	case len(channel) > 0 && len(account) > 0:
		source = "mixed"
	case len(channel) > 0:
		source = "channel"
	}
	names := make([]string, 0, len(out))
	for _, name := range out {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return canonical(names[i]) < canonical(names[j]) })
	return names, source
}

// needDefaultPrice 自带广场里没有、要单独查默认价的模型。
func (b *builder) needDefaultPrice() []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range b.groups {
		for _, m := range g.models {
			key := canonical(m.name)
			if _, ok := b.nativeBase[key]; ok || seen[key] {
				continue
			}
			if _, ok := b.native[g.ID][key]; ok {
				continue
			}
			seen[key] = true
			out = append(out, m.name)
		}
	}
	return out
}

func (b *builder) build(now time.Time) *catalog {
	for i := range b.groups {
		g := &b.groups[i]
		for j := range g.models {
			b.price(g, &g.models[j])
		}
	}
	return &catalog{syncedAt: now, groups: b.groups}
}

func (b *builder) price(g *groupRecord, m *modelRecord) {
	key := canonical(m.name)
	m.platform = g.Platform
	m.override = g.override(m.name) != nil

	var pricing *Pricing
	if exact, ok := b.native[g.ID][key]; ok {
		if exact.Platform != "" {
			m.platform = exact.Platform
		}
		pricing = exact.Pricing.normalized()
		m.official = exact.OfficialPricing.normalized()
		m.longContextBasis, m.timePricing = exact.LongContextBasis, exact.TimePricing
	} else {
		fallback := b.defaults[key]
		if m.official = b.nativeOffice[key]; m.official == nil {
			m.official = fallback.official
		}
		base, hasBase := b.nativeBase[key]
		switch {
		case m.override:
			pricing = g.override(m.name)
		case hasBase && base.Pricing != nil:
			pricing = base.Pricing.normalized()
			// 这个分组没开长上下文计价：只按最低档收
			if g.LongContextPricingEnabled != nil && !*g.LongContextPricingEnabled && len(pricing.Intervals) > 1 {
				pricing.Intervals = []Interval{}
			} else {
				m.longContextBasis = base.LongContextBasis
			}
		default:
			pricing = fallback.pricing
		}
		pricing = pricing.withGroupImageTiers(&g.adminGroup)
	}
	if pricing.priced() {
		m.pricing = pricing
	}
}
