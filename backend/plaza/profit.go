package plaza

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	profitFreshFor = 2 * time.Minute
	profitTimeout  = 60 * time.Second
	profitWorkers  = 4
	maxProfitDays  = 92
)

// ListPrice 网关价目表里的官方原价，每 token 美元。上游按「官方原价 × 分组倍率」扣费。
type ListPrice struct {
	Input, Output, CacheRead, CacheWrite float64
	Guess                                bool // 价目表里没有这个模型，用的是同系列的后备价
}

func (p ListPrice) empty() bool { return p.Input == 0 && p.Output == 0 }

// Profit 一段时间的收入和上游成本，单位是元：
// 收入 = 扣用户的额度 × 每 1 美元额度的售价；成本 = 扣自己的上游额度 ÷ 上游充值倍率。
type Profit struct {
	From        time.Time     `json:"from"`
	To          time.Time     `json:"to"`
	SyncedAt    time.Time     `json:"synced_at"`
	CreditPrice float64       `json:"credit_price"`
	Total       ProfitLine    `json:"total"`
	Groups      []ProfitGroup `json:"groups"`
}

// ProfitLine 利润 = 收入 − 未知部分 − 成本。
type ProfitLine struct {
	Requests int64   `json:"requests"`
	Revenue  float64 `json:"revenue"`
	Unknown  float64 `json:"unknown"` // 收入里不知道成本的部分，不算进利润
	Cost     float64 `json:"cost"`
	Guessed  float64 `json:"guessed"` // 成本里只能估算的部分：不知道当时的上游倍率，或者没有官方价

	// 用量和额度来自 sub2api，额度单位是美元
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	ListCredits         float64 `json:"list_credits"` // 乘分组倍率之前的标准价
	PaidCredits         float64 `json:"paid_credits"` // 实际扣用户的额度
}

func (l *ProfitLine) add(o ProfitLine) {
	l.Requests += o.Requests
	l.Revenue += o.Revenue
	l.Unknown += o.Unknown
	l.Cost += o.Cost
	l.Guessed += o.Guessed
	l.InputTokens += o.InputTokens
	l.OutputTokens += o.OutputTokens
	l.CacheReadTokens += o.CacheReadTokens
	l.CacheCreationTokens += o.CacheCreationTokens
	l.ListCredits += o.ListCredits
	l.PaidCredits += o.PaidCredits
}

// Margin 毛利率范围，0.2 表示 20%。多条线路倍率不同时，Low 对应最贵的一条。
type Margin struct {
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
	Guess bool    `json:"guess"` // 没有官方价，按同系列的价格估的
}

type ProfitGroup struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
	ProfitLine
	Now    *Margin       `json:"now"` // 按现在的售价和线路，组内最差的模型
	Models []ProfitModel `json:"models"`
}

type ProfitModel struct {
	Name string `json:"name"`
	ProfitLine
	Now *Margin `json:"now"`
}

// CostSettings 「成本来源」设置和可选项。
type CostSettings struct {
	CreditPrice float64                     `json:"credit_price"`
	Sources     []storage.Sub2APICostSource `json:"sources"`
	Accounts    []CostAccount               `json:"accounts"`
	Keys        []storage.GatewayKeyName    `json:"keys"`
	Upstreams   []CostUpstream              `json:"upstreams"`
}

type CostAccount struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Groups []string `json:"groups"`
}

type CostUpstream struct {
	ChannelID   uint    `json:"channel_id"`
	ChannelName string  `json:"channel_name"`
	Group       string  `json:"group"`
	Ratio       float64 `json:"ratio"`
}

// UseCosts 接上成本数据；没接时利润功能不可用。
func (s *Service) UseCosts(costs *storage.Sub2APICosts, listPrice func(model string) ListPrice) {
	s.costs, s.listPrice = costs, listPrice
}

func creditPrice(site *storage.Sub2APISite) float64 {
	if site.CreditPrice > 0 {
		return site.CreditPrice
	}
	return 1
}

func (s *Service) requireSite() (*storage.Sub2APISite, error) {
	site, err := s.sites.Get()
	if err != nil {
		return nil, err
	}
	if site == nil || s.costs == nil {
		return nil, ErrNotConfigured
	}
	return site, nil
}

func (s *Service) CostSettings(ctx context.Context) (*CostSettings, error) {
	site, err := s.requireSite()
	if err != nil {
		return nil, err
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	out := &CostSettings{CreditPrice: creditPrice(site), Accounts: []CostAccount{}, Upstreams: []CostUpstream{}}
	accounts, err := c.accounts(ctx, "")
	if err != nil {
		return nil, err
	}
	cat, err := s.load(ctx, false)
	if err != nil {
		return nil, err
	}
	var sourceErr, keyErr, channelErr, ratioErr error
	var channels []storage.Channel
	var ratios []storage.RateSnapshot
	out.Sources, sourceErr = s.costs.Sources(site.BaseURL)
	out.Keys, keyErr = s.costs.Keys()
	channels, channelErr = s.costs.Channels()
	ratios, ratioErr = s.costs.Ratios()
	if err := errors.Join(sourceErr, keyErr, channelErr, ratioErr); err != nil {
		return nil, err
	}

	set := map[int64]bool{}
	for _, src := range out.Sources {
		set[src.AccountID] = true
	}
	names := map[int64]string{}
	for _, g := range cat.groups {
		names[g.ID] = g.Name
	}
	for _, a := range accounts {
		// 没绑分组的账号不会产生收入；设置过的留着，还能改
		if !set[a.ID] && (len(a.GroupIDs) == 0 || a.Status != "active") {
			continue
		}
		view := CostAccount{ID: a.ID, Name: a.Name, Groups: []string{}}
		for _, id := range a.GroupIDs {
			if name := names[id]; name != "" {
				view.Groups = append(view.Groups, name)
			}
		}
		out.Accounts = append(out.Accounts, view)
	}
	byChannel := map[uint][]storage.RateSnapshot{}
	for _, r := range ratios {
		byChannel[r.ChannelID] = append(byChannel[r.ChannelID], r)
	}
	for _, ch := range channels {
		for _, r := range byChannel[ch.ID] {
			out.Upstreams = append(out.Upstreams, CostUpstream{ChannelID: ch.ID, ChannelName: ch.Name, Group: r.ModelName, Ratio: r.Ratio})
		}
	}
	return out, nil
}

func (s *Service) SaveCostSettings(price float64, sources []storage.Sub2APICostSource) error {
	site, err := s.requireSite()
	if err != nil {
		return err
	}
	if !(price > 0) || price > 1000 {
		return &InputError{"每 1 美元额度的售价要大于 0"}
	}
	seen := map[int64]bool{}
	clean := make([]storage.Sub2APICostSource, 0, len(sources))
	for _, src := range sources {
		if src.AccountID <= 0 || seen[src.AccountID] {
			return &InputError{"成本来源里的账号不对或重复了"}
		}
		seen[src.AccountID] = true
		next := storage.Sub2APICostSource{AccountID: src.AccountID, Kind: src.Kind}
		switch src.Kind {
		case storage.CostFromGateway:
			if src.GatewayKeyID == 0 {
				return &InputError{"请选择网关密钥"}
			}
			next.GatewayKeyID = src.GatewayKeyID
		case storage.CostFromUpstream:
			if src.ChannelID == 0 || strings.TrimSpace(src.SourceGroup) == "" {
				return &InputError{"请选择上游渠道和分组"}
			}
			next.ChannelID, next.SourceGroup = src.ChannelID, src.SourceGroup
		case storage.CostFromRate:
			if src.Rate < 0 || src.Rate > 1000 || math.IsNaN(src.Rate) {
				return &InputError{"倍率填写有误"}
			}
			next.Rate = src.Rate
		default:
			return &InputError{"成本来源的类型不对"}
		}
		clean = append(clean, next)
	}
	if err := s.costs.ReplaceSources(site.BaseURL, clean); err != nil {
		return err
	}
	site.CreditPrice = price
	if err := s.sites.Save(site); err != nil {
		return err
	}
	s.dropProfit()
	return nil
}

func (s *Service) dropProfit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profits = nil
}

// Profit 从 from 到 to（YYYY-MM-DD，含首尾两天）的利润。日期按 tz 时区划分，和 sub2api 后台的统计一致。
func (s *Service) Profit(ctx context.Context, from, to, tz string) (*Profit, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "" || tz == "Local" {
		return nil, &InputError{"时区不对"}
	}
	first, fromErr := time.ParseInLocation(time.DateOnly, from, loc)
	last, toErr := time.ParseInLocation(time.DateOnly, to, loc)
	switch {
	case fromErr != nil || toErr != nil:
		return nil, &InputError{"日期格式不对"}
	case last.Before(first):
		return nil, &InputError{"结束日期不能早于开始日期"}
	case first.After(s.now()):
		return nil, &InputError{"不能看还没到的日期"}
	case !last.Before(first.AddDate(0, 0, maxProfitDays)):
		return nil, &InputError{fmt.Sprintf("一次最多看 %d 天", maxProfitDays)}
	}
	s.profitMu.Lock() // 一次只算一份：要查十几次 sub2api
	defer s.profitMu.Unlock()
	key := from + "|" + to + "|" + tz
	s.mu.Lock()
	hit, epoch := s.profits[key], s.epoch
	s.mu.Unlock()
	if hit != nil && s.now().Sub(hit.SyncedAt) < profitFreshFor {
		return hit, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), profitTimeout)
	defer cancel()
	out, err := s.computeProfit(ctx, first, last)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.epoch == epoch {
		if s.profits == nil {
			s.profits = map[string]*Profit{}
		}
		for k, old := range s.profits { // 日期可以任选，过期的不留着
			if s.now().Sub(old.SyncedAt) >= profitFreshFor {
				delete(s.profits, k)
			}
		}
		s.profits[key] = out
	}
	return out, nil
}

// usageStat sub2api 后台的用量统计。
type usageStat struct {
	Model               string  `json:"model"`
	Requests            int64   `json:"requests"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	Cost                float64 `json:"cost"`
	ActualCost          float64 `json:"actual_cost"`
}

type groupUsage struct {
	GroupID    int64   `json:"group_id"`
	GroupName  string  `json:"group_name"`
	Requests   int64   `json:"requests"`
	ActualCost float64 `json:"actual_cost"`
}

func (c *client) groupUsage(ctx context.Context, q url.Values) ([]groupUsage, error) {
	var data struct {
		Groups []groupUsage `json:"groups"`
	}
	return data.Groups, c.admin(ctx, "/dashboard/groups?"+q.Encode(), &data)
}

func (c *client) modelUsage(ctx context.Context, q url.Values) ([]usageStat, error) {
	var data struct {
		Models []usageStat `json:"models"`
	}
	return data.Models, c.admin(ctx, "/dashboard/models?"+q.Encode(), &data)
}

// soldUsage 一个账号在一个分组里卖出去的一个模型。
// 按账号查询时，sub2api 的 actual_cost 是账号倍率口径，不是用户实付，不能当收入用。
type soldUsage struct {
	accountID int64
	groupID   int64
	requested string
	upstream  string
	usageStat
}

func (s *Service) computeProfit(ctx context.Context, from, last time.Time) (*Profit, error) {
	site, err := s.requireSite()
	if err != nil {
		return nil, err
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	cat, err := s.load(ctx, false)
	if err != nil {
		return nil, err
	}
	now := s.now()
	to := last.AddDate(0, 0, 1)
	if to.After(now) {
		to = now
	}
	out := &Profit{From: from, To: to, SyncedAt: now, CreditPrice: creditPrice(site), Groups: []ProfitGroup{}}

	costs, err := s.loadCosts(site, from, to)
	if err != nil {
		return nil, err
	}
	period := func(extra ...string) url.Values {
		q := url.Values{"start_date": {from.Format(time.DateOnly)}, "end_date": {last.Format(time.DateOnly)}, "timezone": {from.Location().String()}}
		for i := 0; i+1 < len(extra); i += 2 {
			q.Set(extra[i], extra[i+1])
		}
		return q
	}
	totals, err := c.groupUsage(ctx, period())
	if err != nil {
		return nil, err
	}
	revenue, sold, err := s.readUsage(ctx, c, totals, costs, period)
	if err != nil {
		return nil, err
	}

	// 先按收入建行，全部算「成本未知」，再把算得出成本的部分填进去
	groups := map[int64]*profitBuilder{}
	group := func(id int64) *profitBuilder {
		if groups[id] == nil {
			groups[id] = &profitBuilder{lines: map[string]*ProfitModel{}}
		}
		return groups[id]
	}
	for id, stats := range revenue {
		for _, st := range stats {
			paid := st.ActualCost * out.CreditPrice
			group(id).line(st.Model).add(ProfitLine{
				Requests: st.Requests, Revenue: paid, Unknown: paid,
				InputTokens: st.InputTokens, OutputTokens: st.OutputTokens,
				CacheReadTokens: st.CacheReadTokens, CacheCreationTokens: st.CacheCreationTokens,
				ListCredits: st.Cost, PaidCredits: st.ActualCost,
			})
		}
	}
	paid := paidShare(revenue)
	costs.assign(sold, func(u soldUsage, cost, guessed float64) {
		line := group(u.groupID).line(u.requested)
		line.Unknown -= paid(u) * out.CreditPrice
		line.Cost += cost
		line.Guessed += guessed
	})

	for i := range cat.groups {
		g := &cat.groups[i]
		b := groups[g.ID]
		if b == nil {
			b = &profitBuilder{lines: map[string]*ProfitModel{}}
		}
		delete(groups, g.ID)
		if view := s.groupProfit(g, b, costs); view.Requests > 0 || len(view.Models) > 0 {
			out.Groups = append(out.Groups, view)
		}
	}
	names := map[int64]string{}
	for _, g := range totals {
		names[g.GroupID] = g.GroupName
	}
	for id, b := range groups { // 已经删掉的分组
		view := b.group()
		view.ID, view.Name = id, names[id]
		if view.Name == "" {
			view.Name = "已删除的分组"
		}
		out.Groups = append(out.Groups, view)
	}
	for _, g := range out.Groups {
		out.Total.add(g.ProfitLine)
	}
	sort.SliceStable(out.Groups, func(i, j int) bool { return out.Groups[i].Revenue > out.Groups[j].Revenue })
	return out, nil
}

// readUsage 读各分组的收入，以及每个设置了成本来源的账号卖了什么。
func (s *Service) readUsage(ctx context.Context, c *client, totals []groupUsage, costs *costBook, period func(...string) url.Values) (map[int64][]usageStat, []soldUsage, error) {
	var (
		mu      sync.Mutex
		failed  error
		revenue = map[int64][]usageStat{}
		sold    []soldUsage
	)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	run := func(jobs []func() error) {
		slots := make(chan struct{}, profitWorkers)
		var wg sync.WaitGroup
		for _, job := range jobs {
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer func() { <-slots; wg.Done() }()
				if err := job(); err != nil {
					mu.Lock()
					if failed == nil {
						failed = err
						cancel()
					}
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}

	type pair struct{ account, group int64 }
	var jobs []func() error
	var pairs []pair
	for _, g := range totals {
		if g.Requests == 0 {
			continue
		}
		jobs = append(jobs, func() error {
			stats, err := c.modelUsage(ctx, period("group_id", strconv.FormatInt(g.GroupID, 10)))
			mu.Lock()
			revenue[g.GroupID] = stats
			mu.Unlock()
			return err
		})
	}
	for id := range costs.sources {
		jobs = append(jobs, func() error {
			used, err := c.groupUsage(ctx, period("account_id", strconv.FormatInt(id, 10)))
			mu.Lock()
			for _, g := range used {
				if g.Requests > 0 && g.GroupID > 0 {
					pairs = append(pairs, pair{id, g.GroupID})
				}
			}
			mu.Unlock()
			return err
		})
	}
	run(jobs)
	if failed != nil {
		return nil, nil, failed
	}
	jobs = nil
	for _, p := range pairs {
		jobs = append(jobs, func() error {
			stats, err := c.modelUsage(ctx, period("account_id", strconv.FormatInt(p.account, 10), "group_id", strconv.FormatInt(p.group, 10), "model_source", "mapping"))
			mu.Lock()
			defer mu.Unlock()
			for _, st := range stats {
				requested, upstream, ok := strings.Cut(st.Model, " -> ")
				if !ok {
					upstream = requested
				}
				sold = append(sold, soldUsage{p.account, p.group, requested, upstream, st})
			}
			return err
		})
	}
	run(jobs)
	return revenue, sold, failed
}

// paidShare 一个账号卖出的用量里用户实付多少：按原价占比从分组的实收里拆。
func paidShare(revenue map[int64][]usageStat) func(soldUsage) float64 {
	type key struct {
		group int64
		model string
	}
	totals := map[key]usageStat{}
	for id, stats := range revenue {
		for _, st := range stats {
			k := key{id, canonical(st.Model)}
			sum := totals[k]
			sum.Requests += st.Requests
			sum.Cost += st.Cost
			sum.ActualCost += st.ActualCost
			totals[k] = sum
		}
	}
	return func(u soldUsage) float64 {
		all := totals[key{u.groupID, canonical(u.requested)}]
		switch {
		case all.Cost > 0:
			return all.ActualCost * u.Cost / all.Cost
		case all.Requests > 0:
			return all.ActualCost * float64(u.Requests) / float64(all.Requests)
		}
		return 0
	}
}

type profitBuilder struct{ lines map[string]*ProfitModel }

func (b *profitBuilder) line(model string) *ProfitModel {
	key := canonical(model)
	if b.lines[key] == nil {
		b.lines[key] = &ProfitModel{Name: model}
	}
	return b.lines[key]
}

func (b *profitBuilder) group() ProfitGroup {
	out := ProfitGroup{Models: make([]ProfitModel, 0, len(b.lines))}
	for _, line := range b.lines {
		// 两次统计之间又有新请求时会差一点点，不算「不知道成本」
		if line.Unknown < line.Revenue*0.005 {
			line.Unknown = 0
		}
		out.add(line.ProfitLine)
		out.Models = append(out.Models, *line)
	}
	sort.Slice(out.Models, func(i, j int) bool {
		a, b := out.Models[i], out.Models[j]
		if a.Revenue != b.Revenue {
			return a.Revenue > b.Revenue
		}
		return a.Name < b.Name
	})
	return out
}

func (s *Service) groupProfit(g *groupRecord, b *profitBuilder, costs *costBook) ProfitGroup {
	low, high, known := costs.groupRates(g)
	margins := map[string]*Margin{}
	if known && g.active() {
		for i := range g.models {
			m := &g.models[i]
			if margin := s.marginNow(g, m, low, high, costs.creditPrice); margin != nil && m.listed {
				margins[canonical(m.name)] = margin
				if margin.Low < -1e-9 { // 还没人用过，但现在卖就会亏
					b.line(m.name)
				}
			}
		}
	}
	out := b.group()
	out.ID, out.Name, out.Active = g.ID, g.Name, g.active()
	for i := range out.Models {
		now := margins[canonical(out.Models[i].Name)]
		out.Models[i].Now = now
		if now != nil && (out.Now == nil || now.Low < out.Now.Low) {
			out.Now = now
		}
	}
	return out
}

// marginNow 按现在的售价和线路算毛利率。输入、输出、缓存读取的加价可能不同，取最低的一项。
func (s *Service) marginNow(g *groupRecord, m *modelRecord, low, high, credit float64) *Margin {
	if m.pricing == nil || m.pricing.BillingMode != "token" {
		return nil
	}
	list := s.listPrice(m.name)
	// sub2api 的官方价可能分时段。没单独定价的，售价跟着它变，成本也要按同一份算；
	// 单独定价的售价不变，按两份里贵的算。
	if o := m.official; o != nil {
		if official := (ListPrice{Input: price(o.InputPrice), Output: price(o.OutputPrice), CacheRead: price(o.CacheReadPrice)}); !official.empty() {
			if m.override {
				official = ListPrice{Input: max(official.Input, list.Input), Output: max(official.Output, list.Output), CacheRead: max(official.CacheRead, list.CacheRead)}
			} else {
				list.Guess = false
			}
			official.Guess = list.Guess
			list = official
		}
	}
	markup := math.Inf(1)
	for _, pair := range [][2]float64{
		{price(m.pricing.InputPrice), list.Input}, {price(m.pricing.OutputPrice), list.Output}, {price(m.pricing.CacheReadPrice), list.CacheRead},
	} {
		if pair[0] > 0 && pair[1] > 0 {
			markup = min(markup, pair[0]*g.rate()*credit/pair[1])
		}
	}
	if math.IsInf(markup, 1) { // 没有官方价可比
		return nil
	}
	return &Margin{Low: 1 - high/markup, High: 1 - low/markup, Guess: list.Guess}
}

func price(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// costBook 一次计算用到的全部成本数据。
type costBook struct {
	creditPrice float64
	sources     map[int64]storage.Sub2APICostSource
	usage       []storage.KeyCost
	routes      map[uint][]float64 // 密钥 → 启用线路的成本倍率（已除以充值倍率）
	ratios      map[string]float64 // 渠道/分组 → 成本倍率
	channels    map[uint]storage.Channel
	listPrice   func(string) ListPrice
}

func ratioKey(channelID uint, group string) string {
	return strconv.FormatUint(uint64(channelID), 10) + "/" + group
}

func (s *Service) loadCosts(site *storage.Sub2APISite, from, to time.Time) (*costBook, error) {
	b := &costBook{
		creditPrice: creditPrice(site), sources: map[int64]storage.Sub2APICostSource{}, routes: map[uint][]float64{},
		ratios: map[string]float64{}, channels: map[uint]storage.Channel{}, listPrice: s.listPrice,
	}
	sources, sourceErr := s.costs.Sources(site.BaseURL)
	usage, usageErr := s.costs.KeyCosts(from, to)
	routes, routeErr := s.costs.KeyRoutes()
	channels, channelErr := s.costs.Channels()
	ratios, ratioErr := s.costs.Ratios()
	if err := errors.Join(sourceErr, usageErr, routeErr, channelErr, ratioErr); err != nil {
		return nil, err
	}
	b.usage = usage
	for _, src := range sources {
		b.sources[src.AccountID] = src
	}
	for _, ch := range channels {
		b.channels[ch.ID] = ch
	}
	for _, r := range ratios {
		b.ratios[ratioKey(r.ChannelID, r.ModelName)] = b.money(r.ChannelID, r.Ratio)
	}
	for _, r := range routes {
		if r.Ratio != nil {
			b.routes[r.KeyID] = append(b.routes[r.KeyID], b.money(r.ChannelID, *r.Ratio))
		}
	}
	return b, nil
}

// money 上游额度折成实际花的钱。渠道没设充值倍率时按 1 元 = 1 美元额度。
func (b *costBook) money(channelID uint, credit float64) float64 {
	ch := b.channels[channelID]
	if ch.RechargeMultiplier == nil || *ch.RechargeMultiplier <= 0 {
		return credit
	}
	if connector.NormalizeRechargeMultiplierMode(ch.RechargeMultiplierMode) == connector.RechargeMultiplierModeMultiply {
		return credit * *ch.RechargeMultiplier
	}
	return credit / *ch.RechargeMultiplier
}

// rates 一个账号现在可能走的成本倍率。
func (b *costBook) rates(accountID int64) []float64 {
	src, ok := b.sources[accountID]
	if !ok {
		return nil
	}
	switch src.Kind {
	case storage.CostFromGateway:
		return b.routes[src.GatewayKeyID]
	case storage.CostFromUpstream:
		if ratio, ok := b.ratios[ratioKey(src.ChannelID, src.SourceGroup)]; ok {
			return []float64{ratio}
		}
		return nil
	default:
		return []float64{src.Rate}
	}
}

func (b *costBook) groupRates(g *groupRecord) (low, high float64, known bool) {
	low = math.Inf(1)
	for _, id := range g.accountIDs {
		for _, rate := range b.rates(id) {
			low, high, known = min(low, rate), max(high, rate), true
		}
	}
	return low, high, known
}

// listCost 这些用量按官方原价要多少钱；没有价格时返回 0。guess 表示用的是后备价。
func (b *costBook) listCost(u soldUsage) (cost float64, guess bool) {
	p := b.listPrice(u.upstream)
	if p.empty() {
		p = b.listPrice(u.requested)
	}
	write := p.CacheWrite
	if write == 0 {
		write = p.Input
	}
	return float64(u.InputTokens)*p.Input + float64(u.OutputTokens)*p.Output +
		float64(u.CacheReadTokens)*p.CacheRead + float64(u.CacheCreationTokens)*write, p.Guess
}

// assign 把成本分到卖出去的用量上。算不出成本的用量不会回调。
func (b *costBook) assign(sold []soldUsage, done func(u soldUsage, cost, guessed float64)) {
	type bucket struct {
		cost, guessed, list float64
		sold                []soldUsage
	}
	pools := map[uint]map[string]*bucket{}
	for _, row := range b.usage {
		if pools[row.KeyID] == nil {
			pools[row.KeyID] = map[string]*bucket{}
		}
		key := canonical(row.Model)
		if pools[row.KeyID][key] == nil {
			pools[row.KeyID][key] = &bucket{}
		}
		k := pools[row.KeyID][key]
		k.cost += b.money(row.ChannelID, row.Cost)
		if b.listPrice(row.Model).Guess {
			k.guessed += b.money(row.ChannelID, row.Cost)
		} else {
			k.guessed += b.money(row.ChannelID, row.Guessed)
		}
		k.list += row.ListCost
	}
	for _, u := range sold {
		src := b.sources[u.accountID]
		if src.Kind != storage.CostFromGateway {
			list, guess := b.listCost(u)
			if rates := b.rates(u.accountID); list > 0 && len(rates) > 0 {
				cost, guessed := list*rates[0], 0.0
				if guess {
					guessed = cost
				}
				done(u, cost, guessed)
			}
			continue
		}
		pool := pools[src.GatewayKeyID]
		k := pool[canonical(u.upstream)]
		if k == nil {
			k = pool[canonical(u.requested)]
		}
		// 网关没有这个模型的价格时，成本记的是 0，不能当成不花钱
		if k != nil && k.list > 0 {
			k.sold = append(k.sold, u)
		}
	}
	// 几个分组共用一个密钥时，按用量分摊
	for _, pool := range pools {
		for _, k := range pool {
			weights, total := make([]float64, len(k.sold)), 0.0
			for i, u := range k.sold {
				if weights[i], _ = b.listCost(u); weights[i] == 0 {
					weights[i] = u.Cost
				}
				total += weights[i]
			}
			for i, u := range k.sold {
				share := 1 / float64(len(k.sold))
				if total > 0 {
					share = weights[i] / total
				}
				done(u, k.cost*share, k.guessed*share)
			}
		}
	}
}
