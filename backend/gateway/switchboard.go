// 接线台：一屏看清每个组用哪些上游、谁先谁后，改完先用真实请求测，再一次写入。
package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

// SwitchLine 一条上游线路，放进哪个组都一样。
type SwitchLine struct {
	Key  string   `json:"key"`
	Name string   `json:"name"`
	Rate *float64 `json:"rate,omitempty"` // 上游真实倍率；上游没有这个分组了就为空
	Gone bool     `json:"gone,omitempty"` // 上游已经没有这个分组
	// Protocol 直连渠道自己设的协议；路由选「自动」时用它。
	Protocol string `json:"protocol,omitempty"`
}

// SwitchUpstream 一个上游渠道。直连渠道没有源分组，全部归在 ID 为 0 的一项下。
type SwitchUpstream struct {
	ChannelID uint         `json:"channel_id"`
	Name      string       `json:"name"`
	Balance   *float64     `json:"balance,omitempty"`
	Lines     []SwitchLine `json:"lines"`
}

type SwitchRoute struct {
	ID       uint   `json:"id,omitempty"` // 0 = 新加的
	Line     string `json:"line"`
	Protocol string `json:"protocol"`
}

type SwitchSettings struct {
	Failover        bool `json:"failover"`
	FailoverOn4xx   bool `json:"failover_on_4xx"`
	BalanceFailover bool `json:"balance_failover"`
	RetryCount      int  `json:"retry_count"`
}

// SwitchGroupState 一个组的接线：启用的线路按先后排好，加上容错设置。
type SwitchGroupState struct {
	Routes   []SwitchRoute  `json:"routes"`
	Settings SwitchSettings `json:"settings"`
}

type SwitchGroup struct {
	SwitchGroupState
	ID      uint   `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	// Shared 有同倍率的线路在按权重分流；应用后会变成固定先后。
	Shared   bool             `json:"shared,omitempty"`
	Requests int64            `json:"requests"` // 近 24 小时
	Demand   map[string]int64 `json:"demand"`   // 近 7 天各协议的请求数
	Models   []string         `json:"models"`   // 近 7 天用得最多的模型
}

type SwitchRouteStat struct {
	Total         int64    `json:"total"`
	OK            int64    `json:"ok"`
	FirstTokenMS  int64    `json:"first_token_ms,omitempty"`
	MissingModels []string `json:"missing_models,omitempty"`
	WebPage       bool     `json:"web_page,omitempty"`
}

type SwitchRecordGroup struct {
	GroupID uint             `json:"group_id"`
	Name    string           `json:"name"`
	Before  SwitchGroupState `json:"before"`
	After   SwitchGroupState `json:"after"`
}

type SwitchRecordView struct {
	ID        uint                `json:"id"`
	CreatedAt time.Time           `json:"created_at"`
	Groups    []SwitchRecordGroup `json:"groups"`
}

type Switchboard struct {
	Upstreams []SwitchUpstream          `json:"upstreams"`
	Groups    []SwitchGroup             `json:"groups"`
	Stats     map[uint]*SwitchRouteStat `json:"stats"` // 路由 ID → 近 24 小时
	Facts     []storage.GatewayLineFact `json:"facts"`
	History   []SwitchRecordView        `json:"history"`
	At        time.Time                 `json:"at"`
}

func switchSettingsOf(g *storage.GatewayGroup) SwitchSettings {
	return SwitchSettings{
		// 重试总开关关着时，顺延也不会发生
		Failover: g.RetryEnabled && g.FailoverEnabled, FailoverOn4xx: g.FailoverOn4xx,
		BalanceFailover: g.BalanceFailoverEnabled, RetryCount: g.RetryCount,
	}
}

func switchStateOf(g *storage.GatewayGroup, ordered []storage.GatewayRoute) SwitchGroupState {
	state := SwitchGroupState{Routes: []SwitchRoute{}, Settings: switchSettingsOf(g)}
	for i := range ordered {
		if r := &ordered[i]; r.Enabled {
			state.Routes = append(state.Routes, SwitchRoute{ID: r.ID, Line: storage.GatewayLineKey(r), Protocol: r.UpstreamProtocol})
		}
	}
	return state
}

func snapshotsByChannel(rates []storage.RateSnapshot) map[uint][]connector.APIKeyGroup {
	out := map[uint][]connector.APIKeyGroup{}
	for _, s := range rates {
		out[s.ChannelID] = append(out[s.ChannelID], connector.APIKeyGroup{ID: s.RemoteGroupID, Name: s.ModelName, Ratio: s.Ratio})
	}
	return out
}

// Switchboard 当前的全部接线和判断依据。
func (a *AdminService) Switchboard(_ context.Context) (*Switchboard, error) {
	now := time.Now()
	groups, err := a.Groups.List()
	if err != nil {
		return nil, err
	}
	routes, err := a.Routes.ListAll()
	if err != nil {
		return nil, err
	}
	rates, err := a.Routes.SourceRates()
	if err != nil {
		return nil, err
	}
	demand, err := a.Usage.Demand(now.AddDate(0, 0, -7))
	if err != nil {
		return nil, err
	}
	recent, err := a.Usage.Demand(now.Add(-24 * time.Hour))
	if err != nil {
		return nil, err
	}
	stats, err := a.Usage.RouteModelStats(now.Add(-24 * time.Hour))
	if err != nil {
		return nil, err
	}
	facts, err := a.Routes.LineFacts()
	if err != nil {
		return nil, err
	}
	history, err := a.switchHistory(10)
	if err != nil {
		return nil, err
	}
	upstreams, err := a.switchUpstreams(routes, rates)
	if err != nil {
		return nil, err
	}

	byGroup := map[uint][]storage.GatewayRoute{}
	for _, r := range routes {
		byGroup[r.GatewayGroupID] = append(byGroup[r.GatewayGroupID], r)
	}
	ratios := snapshotsByChannel(rates)
	board := &Switchboard{Upstreams: upstreams, Groups: []SwitchGroup{}, Stats: foldRouteStats(stats), Facts: facts, History: history, At: now}
	for i := range groups {
		g := &groups[i]
		if g.Status != storage.GatewayGroupStatusActive {
			continue
		}
		ordered := OrderRoutesByRate(byGroup[g.ID], ratios, g.RateSortDirection)
		view := SwitchGroup{
			SwitchGroupState: switchStateOf(g, ordered), ID: g.ID, Name: g.Name,
			Version: storage.GatewaySwitchVersion(g, byGroup[g.ID]),
			Shared:  hasSharedTier(ordered, ratios, g.RateSortDirection),
			Demand:  map[string]int64{},
		}
		for _, d := range recent {
			if d.GatewayGroupID == g.ID {
				view.Requests += d.Total
			}
		}
		for _, d := range demand {
			if d.GatewayGroupID == g.ID {
				view.Demand[d.InboundProtocol] += d.Total
			}
		}
		view.Models = topModels(demand, g.ID, 5)
		board.Groups = append(board.Groups, view)
	}
	return board, nil
}

// hasSharedTier 启用的线路里有没有同倍率、正在按权重分流的。
func hasSharedTier(ordered []storage.GatewayRoute, ratios map[uint][]connector.APIKeyGroup, direction string) bool {
	if normalizeRouteOrder(direction) == RouteOrderManual {
		return false
	}
	seen := map[float64]bool{}
	for i := range ordered {
		if !ordered[i].Enabled {
			continue
		}
		rate := RateForRoute(&ordered[i], ratios[ordered[i].SourceChannelID])
		if seen[rate] {
			return true
		}
		seen[rate] = true
	}
	return false
}

// topModels 组里用得最多、并且至少成功过一次的模型；从没成功过的多半是名字写错了。
func topModels(demand []storage.GatewayDemand, groupID uint, limit int) []string {
	type count struct{ total, ok int64 }
	counts := map[string]*count{}
	for _, d := range demand {
		if d.GatewayGroupID != groupID || strings.TrimSpace(d.RequestedModel) == "" {
			continue
		}
		c := counts[d.RequestedModel]
		if c == nil {
			c = &count{}
			counts[d.RequestedModel] = c
		}
		c.total += d.Total
		c.ok += d.OK
	}
	names := []string{}
	for name, c := range counts {
		if c.ok > 0 {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(x, y string) int {
		return cmp.Or(cmp.Compare(counts[y].total, counts[x].total), strings.Compare(x, y))
	})
	return names[:min(limit, len(names))]
}

func foldRouteStats(rows []storage.GatewayRouteModelStat) map[uint]*SwitchRouteStat {
	out := map[uint]*SwitchRouteStat{}
	sum, n, pages := map[uint]float64{}, map[uint]int64{}, map[uint]int64{}
	for _, row := range rows {
		s := out[row.RouteID]
		if s == nil {
			s = &SwitchRouteStat{}
			out[row.RouteID] = s
		}
		s.Total += row.Total
		s.OK += row.OK
		sum[row.RouteID] += row.FirstTokenSum
		n[row.RouteID] += row.FirstTokenN
		pages[row.RouteID] += row.WebPage
		if row.Missing > 0 && row.OK == 0 {
			s.MissingModels = append(s.MissingModels, row.RequestedModel)
		}
	}
	for id, s := range out {
		slices.Sort(s.MissingModels)
		if n[id] > 0 {
			s.FirstTokenMS = int64(sum[id] / float64(n[id]))
		}
		// 偶尔一次网页多半是对方的网关抖动，一次都没成功过才算接错了地方
		s.WebPage = s.OK == 0 && pages[id] > 0
	}
	return out
}

// switchUpstreams 可以拖的线路 = 上游现有的分组，加上路由里还引用着、但上游已经没有的。
func (a *AdminService) switchUpstreams(routes []storage.GatewayRoute, rates []storage.RateSnapshot) ([]SwitchUpstream, error) {
	channels, err := a.Channels.List()
	if err != nil {
		return nil, err
	}
	lines, seen := map[uint][]SwitchLine{}, map[string]bool{}
	for i := range rates {
		s := &rates[i]
		key := storage.GatewayLineKey(&storage.GatewayRoute{SourceChannelID: s.ChannelID, SourceGroupID: s.RemoteGroupID, SourceGroupName: s.ModelName})
		if !seen[key] {
			seen[key] = true
			lines[s.ChannelID] = append(lines[s.ChannelID], SwitchLine{Key: key, Name: s.ModelName, Rate: &s.Ratio})
		}
	}
	for i := range routes {
		r := &routes[i]
		if r.NormalizeSourceKind() == storage.GatewayRouteSourceProvider {
			continue
		}
		if key := storage.GatewayLineKey(r); !seen[key] {
			seen[key] = true
			name := cmp.Or(strings.TrimSpace(r.SourceGroupName), "默认分组")
			lines[r.SourceChannelID] = append(lines[r.SourceChannelID], SwitchLine{Key: key, Name: name, Gone: r.SourceGroupID != nil || r.SourceGroupName != ""})
		}
	}
	out := []SwitchUpstream{}
	for i := range channels {
		c := &channels[i]
		if len(lines[c.ID]) > 0 {
			out = append(out, SwitchUpstream{ChannelID: c.ID, Name: strings.TrimSpace(c.Name), Balance: c.LastBalance, Lines: lines[c.ID]})
		}
	}
	if a.Providers != nil {
		providers, err := a.Providers.ListOptions("")
		if err != nil {
			return nil, err
		}
		direct := SwitchUpstream{Name: "直连渠道"}
		for i := range providers {
			p := &providers[i]
			key := fmt.Sprintf("p%d", p.ID)
			seen[key] = true
			direct.Lines = append(direct.Lines, SwitchLine{Key: key, Name: p.Name, Rate: &p.DefaultBillingRate, Protocol: a.normalizeProviderProtocol(p.UpstreamProtocol)})
		}
		// 停用了的直连渠道还可能接在组里，要让人看得见
		for i := range routes {
			r := &routes[i]
			key := storage.GatewayLineKey(r)
			if r.NormalizeSourceKind() != storage.GatewayRouteSourceProvider || seen[key] {
				continue
			}
			seen[key] = true
			name := fmt.Sprintf("直连 #%d", r.GatewayProviderID)
			if p, err := a.Providers.FindByID(r.GatewayProviderID); err == nil {
				name = p.Name
			}
			direct.Lines = append(direct.Lines, SwitchLine{Key: key, Name: name, Gone: true})
		}
		if len(direct.Lines) > 0 {
			out = append(out, direct)
		}
	}
	return out, nil
}

func (a *AdminService) switchHistory(limit int) ([]SwitchRecordView, error) {
	records, err := a.Routes.SwitchRecords(limit)
	if err != nil {
		return nil, err
	}
	out := []SwitchRecordView{}
	for i := range records {
		view := SwitchRecordView{ID: records[i].ID, CreatedAt: records[i].CreatedAt}
		if err := records[i].DecodeSwitchGroups(&view.Groups); err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

// SwitchApplyGroup 一个组要改成的样子；Version 是看到它时的指纹。
type SwitchApplyGroup struct {
	SwitchGroupState
	ID      uint   `json:"id"`
	Version string `json:"version"`
}

// ErrSwitchConflict 见 storage.ErrSwitchConflict。
var ErrSwitchConflict = storage.ErrSwitchConflict

// ApplySwitchboard 一次写入几个组的接线。撤下的线路只停用，不删除。
func (a *AdminService) ApplySwitchboard(ctx context.Context, in []SwitchApplyGroup) error {
	if len(in) == 0 {
		return errors.New("没有改动")
	}
	a.switchMu.Lock()
	defer a.switchMu.Unlock()
	all, err := a.Routes.ListAll()
	if err != nil {
		return err
	}
	rates, err := a.Routes.SourceRates()
	if err != nil {
		return err
	}
	ratios := snapshotsByChannel(rates)
	changes := make([]storage.GatewaySwitchChange, 0, len(in))
	record := make([]SwitchRecordGroup, 0, len(in))
	seen := map[uint]bool{}
	for i := range in {
		want := &in[i]
		if seen[want.ID] {
			return fmt.Errorf("分组 %d 重复了", want.ID)
		}
		seen[want.ID] = true
		group, err := a.Groups.FindByID(want.ID)
		if err != nil {
			return err
		}
		existing, err := a.Routes.ListByGroupID(want.ID)
		if err != nil {
			return err
		}
		// 先比一次，免得过期的草稿还去上游建密钥；写入时在事务里会再比一次
		if storage.GatewaySwitchVersion(group, existing) != want.Version {
			return fmt.Errorf("%w: %s", ErrSwitchConflict, group.Name)
		}
		ordered := OrderRoutesByRate(existing, ratios, group.RateSortDirection)
		change := storage.GatewaySwitchChange{Version: want.Version, Group: group, Keys: map[int]storage.GatewaySourceKey{}}
		before := switchStateOf(group, ordered)
		if err := a.planSwitchRoutes(ctx, &change, want.Routes, ordered, all); err != nil {
			return fmt.Errorf("%s：%w", group.Name, err)
		}
		applySwitchSettings(group, want.Settings, len(want.Routes))
		changes = append(changes, change)
		record = append(record, SwitchRecordGroup{GroupID: group.ID, Name: group.Name, Before: before, After: switchStateOf(group, change.Routes)})
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := a.Routes.ApplySwitch(changes, &storage.GatewaySwitchRecord{GroupsJSON: string(raw)}); err != nil {
		return err
	}
	for id := range seen {
		a.invalidateModelsCache(id)
	}
	return nil
}

func applySwitchSettings(group *storage.GatewayGroup, want SwitchSettings, routes int) {
	group.RateSortDirection = RouteOrderManual
	group.FailoverEnabled = want.Failover
	if want.Failover {
		group.RetryEnabled = true
		// 顺延次数不够时，排在后面的备用永远轮不到
		group.FailoverMax = max(group.FailoverMax, routes-1)
	}
	group.FailoverOn4xx = want.FailoverOn4xx
	group.BalanceFailoverEnabled = want.BalanceFailover
	group.RetryCount = min(max(want.RetryCount, 0), 5)
}

// planSwitchRoutes 排出这个组的全部路由：要用的在前，其余停用后跟在后面。
func (a *AdminService) planSwitchRoutes(ctx context.Context, change *storage.GatewaySwitchChange, want []SwitchRoute, ordered, all []storage.GatewayRoute) error {
	used := map[uint]bool{}
	lines := map[string]bool{}
	for _, w := range want {
		if lines[w.Line] {
			return errors.New("同一条线路放了两次")
		}
		lines[w.Line] = true
		row, err := a.findSwitchRoute(w, ordered, all)
		if err != nil {
			return err
		}
		if row.ID > 0 {
			used[row.ID] = true
		}
		row.Enabled = true
		row.UpstreamProtocol = a.normalizeUpstreamProtocol(w.Protocol)
		if row.NormalizeSourceKind() != storage.GatewayRouteSourceProvider && strings.TrimSpace(row.SourceAPIKeyCipher) == "" {
			key, err := a.provisionSourceKey(ctx, row)
			if err != nil {
				return fmt.Errorf("%s 拿不到上游密钥：%w", row.SourceGroupName, err)
			}
			change.Keys[len(change.Routes)] = *key
		} else if row.ID == 0 && row.SourceAPIKeyCipher != "" {
			change.Keys[len(change.Routes)] = storage.GatewaySourceKey{ID: row.SourceAPIKeyID, Name: row.SourceAPIKeyName, Cipher: row.SourceAPIKeyCipher}
		}
		change.Routes = append(change.Routes, *row)
	}
	for _, r := range ordered {
		if !used[r.ID] {
			r.Enabled = false
			change.Routes = append(change.Routes, r)
		}
	}
	return nil
}

// findSwitchRoute 找到要用的路由：组里已有的（含停用的）直接用，没有就按线路新建一条。
func (a *AdminService) findSwitchRoute(want SwitchRoute, inGroup, all []storage.GatewayRoute) (*storage.GatewayRoute, error) {
	var match *storage.GatewayRoute
	for i := range inGroup {
		if storage.GatewayLineKey(&inGroup[i]) != want.Line {
			continue
		}
		if inGroup[i].ID == want.ID {
			match = &inGroup[i]
			break
		}
		if match == nil || (inGroup[i].Enabled && !match.Enabled) {
			match = &inGroup[i]
		}
	}
	if match != nil {
		row := *match
		return &row, nil
	}
	return a.newSwitchRoute(want.Line, all)
}

// newSwitchRoute 按线路建一条新路由，倍率用上游真实值。别的组用过这条线路就沿用它的密钥。
func (a *AdminService) newSwitchRoute(line string, all []storage.GatewayRoute) (*storage.GatewayRoute, error) {
	row := &storage.GatewayRoute{Weight: 1, RateConvertMode: "raw", RateConvertValue: 1, BillingRateMultiplier: 1, Concurrency: 100, UpstreamProtocol: storage.GatewayUpstreamProtocolAuto}
	for i := range all {
		r := &all[i]
		if storage.GatewayLineKey(r) != line {
			continue
		}
		row.SourceKind, row.SourceChannelID, row.GatewayProviderID = r.SourceKind, r.SourceChannelID, r.GatewayProviderID
		row.SourceGroupID, row.SourceGroupName = r.SourceGroupID, r.SourceGroupName
		if row.SourceAPIKeyCipher == "" {
			row.SourceAPIKeyID, row.SourceAPIKeyName, row.SourceAPIKeyCipher = r.SourceAPIKeyID, r.SourceAPIKeyName, r.SourceAPIKeyCipher
		}
	}
	rates, err := a.Routes.SourceRates()
	if err != nil {
		return nil, err
	}
	for i := range rates {
		s := &rates[i]
		probe := &storage.GatewayRoute{SourceChannelID: s.ChannelID, SourceGroupID: s.RemoteGroupID, SourceGroupName: s.ModelName}
		if storage.GatewayLineKey(probe) == line {
			row.SourceKind, row.SourceChannelID = storage.GatewayRouteSourceMonitor, s.ChannelID
			row.SourceGroupID, row.SourceGroupName, row.BillingRateMultiplier = s.RemoteGroupID, s.ModelName, s.Ratio
			break
		}
	}
	var providerID uint
	if _, err := fmt.Sscanf(line, "p%d", &providerID); err == nil && a.Providers != nil {
		p, err := a.Providers.FindByID(providerID)
		if err != nil {
			return nil, err
		}
		row.SourceKind, row.GatewayProviderID, row.BillingRateMultiplier = storage.GatewayRouteSourceProvider, p.ID, p.DefaultBillingRate
	}
	if row.SourceChannelID == 0 && row.GatewayProviderID == 0 {
		return nil, errors.New("找不到这条线路，可能上游已经下架，请刷新后再试")
	}
	return row, nil
}
