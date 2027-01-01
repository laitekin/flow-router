package netq

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

// 评级。跨境线路从国内到美西最快也要一百五十毫秒左右，门槛按这个定。
const (
	LevelGood    = "good"
	LevelFair    = "fair"
	LevelPoor    = "poor"
	LevelUnknown = "unknown" // 样本不够，不下结论

	fairRTT, poorRTT   = 220.0, 320.0 // 毫秒
	fairLoss, poorLoss = 1.0, 3.0     // 重传率，%
	enoughSamples      = 20
	enoughPerHour      = 5 // 一小时一格，看的是趋势，要求低一些
	enoughSegments     = 2000
	slowUpstreamMS     = 8000
)

const (
	RouteDirect = "direct"
	// 每天的晚高峰和最闲的时段，北京时间
	eveningFrom, eveningTo = 20, 24
	dawnFrom, dawnTo       = 4, 9
)

var beijing = time.FixedZone("CST", 8*3600)

// routeOf 走的哪条路：直连，或者 Cloudflare 的哪个节点。
func routeOf(r *storage.NetqRequest) string {
	if r.Entry == EntryDirect {
		return RouteDirect
	}
	return cmp.Or(r.Colo, "?")
}

// totalRTT 用户到服务器的整段往返。缺哪段都不硬凑，返回 0。
func totalRTT(r *storage.NetqRequest) float64 {
	if r.Entry == EntryDirect {
		return r.TCPRTT
	}
	if r.EdgeRTT <= 0 || r.TCPRTT <= 0 {
		return 0
	}
	return r.EdgeRTT + r.TCPRTT
}

// Stat 一组请求合起来的情况。毫秒；没有数据的是 0。
type Stat struct {
	Requests int     `json:"requests"`
	Samples  int     `json:"samples"` // 其中知道整段延迟的
	P50      float64 `json:"p50"`
	P95      float64 `json:"p95"`
	Edge     float64 `json:"edge"`     // 用户到 Cloudflare
	Origin   float64 `json:"origin"`   // Cloudflare 到服务器；直连时是用户到服务器
	LossPct  float64 `json:"loss_pct"` // 服务器发出的包有多少要重发
	AbortPct float64 `json:"abort_pct"`
	Level    string  `json:"level"`
}

func summarize(rows []*storage.NetqRequest) Stat { return summarizeWith(rows, enoughSamples) }

// summarizeWith need 是至少要几个样本才评级。
func summarizeWith(rows []*storage.NetqRequest, need int) Stat {
	s := Stat{Requests: len(rows), Level: LevelUnknown}
	var total, edge, origin []float64
	var segs, retrans int64
	aborted := 0
	for _, r := range rows {
		if v := totalRTT(r); v > 0 {
			total = append(total, v)
		}
		if r.EdgeRTT > 0 {
			edge = append(edge, r.EdgeRTT)
		}
		if r.TCPRTT > 0 {
			origin = append(origin, r.TCPRTT)
		}
		segs += r.Segments
		retrans += r.Retrans
		if r.Aborted {
			aborted++
		}
	}
	s.Samples = len(total)
	s.P50, s.P95 = quantile(total, 0.5), quantile(total, 0.95)
	s.Edge, s.Origin = quantile(edge, 0.5), quantile(origin, 0.5)
	if segs > 0 {
		s.LossPct = round(float64(retrans)/float64(segs)*100, 2)
	}
	if len(rows) > 0 {
		s.AbortPct = round(float64(aborted)/float64(len(rows))*100, 1)
	}
	if s.Samples < need {
		return s
	}
	loss := s.LossPct
	if segs < enoughSegments {
		loss = 0 // 发出的包太少，丢一个就很吓人
	}
	switch {
	case s.P50 >= poorRTT || loss >= poorLoss:
		s.Level = LevelPoor
	case s.P50 >= fairRTT || loss >= fairLoss:
		s.Level = LevelFair
	default:
		s.Level = LevelGood
	}
	return s
}

func quantile(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return round(v[int(math.Ceil(q*float64(len(v))))-1], 0)
}

func round(v float64, digits int) float64 {
	m := math.Pow10(digits)
	return math.Round(v*m) / m
}

// Line 一家运营商走一条路的情况。
type Line struct {
	ISP       string `json:"isp"`
	Route     string `json:"route"`
	RouteName string `json:"route_name"`
	Users     int    `json:"users"`
	Stat
}

// Overview 现在怎么样。
type Overview struct {
	Verdict    string                  `json:"verdict"`
	Level      string                  `json:"level"`
	Notes      []string                `json:"notes"`
	Lines      []Line                  `json:"lines"`
	Carriers   []Carrier               `json:"carriers"`
	All        Stat                    `json:"all"`
	Segments   Segments                `json:"segments"`
	Collectors []storage.NetqCollector `json:"collectors"`
	Hours      map[string][]HourStat   `json:"hours"` // 运营商 → 每小时
	From       int64                   `json:"from"`
	To         int64                   `json:"to"`
}

// Segments 一次请求的时间花在哪，各段的中位数，毫秒。
type Segments struct {
	Edge     float64 `json:"edge"`
	Origin   float64 `json:"origin"`
	Site     float64 `json:"site"`     // sub2api 和网关自己
	Upstream float64 `json:"upstream"` // 等上游第一个字
	Samples  int     `json:"samples"`  // 有首字时间的请求数
}

func segmentsOf(rows []*storage.NetqRequest) Segments {
	var edge, origin, site, upstream []float64
	for _, r := range rows {
		if r.EdgeRTT > 0 {
			edge = append(edge, r.EdgeRTT)
		}
		if r.TCPRTT > 0 {
			origin = append(origin, r.TCPRTT)
		}
		if r.FirstToken != nil && r.Upstream != nil {
			site = append(site, float64(*r.FirstToken-*r.Upstream))
			upstream = append(upstream, float64(*r.Upstream))
		}
	}
	return Segments{Edge: quantile(edge, 0.5), Origin: quantile(origin, 0.5), Site: quantile(site, 0.5), Upstream: quantile(upstream, 0.5), Samples: len(upstream)}
}

// mainland 只留大陆的请求。还没认出来的，如果这个 IP 只有一个人用过，先算在他头上，免得同一个人算两次。
func mainland(rows []storage.NetqRequest) []*storage.NetqRequest {
	out := make([]*storage.NetqRequest, 0, len(rows))
	owners := map[string]*storage.NetqRequest{}
	for i := range rows {
		r := &rows[i]
		if r.ISP == "" {
			continue
		}
		out = append(out, r)
		if r.UserID == 0 {
			continue
		}
		if o, ok := owners[r.IP]; !ok {
			owners[r.IP] = r
		} else if o != nil && o.UserID != r.UserID {
			owners[r.IP] = nil // 几个人共用
		}
	}
	for _, r := range out {
		if o := owners[r.IP]; r.UserID == 0 && o != nil {
			r.UserID, r.UserEmail = o.UserID, o.UserEmail
		}
	}
	return out
}

func groupBy[K comparable](rows []*storage.NetqRequest, key func(*storage.NetqRequest) K) map[K][]*storage.NetqRequest {
	out := map[K][]*storage.NetqRequest{}
	for _, r := range rows {
		k := key(r)
		out[k] = append(out[k], r)
	}
	return out
}

func linesOf(rows []*storage.NetqRequest) []Line {
	out := []Line{}
	for k, group := range groupBy(rows, func(r *storage.NetqRequest) [2]string { return [2]string{r.ISP, routeOf(r)} }) {
		who := map[string]bool{}
		for _, r := range group {
			who[person(r)] = true
		}
		out = append(out, Line{ISP: k[0], Route: k[1], RouteName: routeName(k[1]), Users: len(who), Stat: summarize(group)})
	}
	slices.SortFunc(out, func(a, b Line) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.ISP, b.ISP), cmp.Compare(a.Route, b.Route))
	})
	return out
}

// person 一个人：认得出用户就按用户，认不出按 IP。
func person(r *storage.NetqRequest) string {
	if r.UserID > 0 {
		return fmt.Sprint(r.UserID)
	}
	return r.IP
}

// HourStat 某个整点开始的一小时。
type HourStat struct {
	At int64 `json:"at"`
	Stat
}

func hoursOf(rows []*storage.NetqRequest) []HourStat {
	out := []HourStat{}
	for at, group := range groupBy(rows, func(r *storage.NetqRequest) int64 { return r.AtMS - r.AtMS%3_600_000 }) {
		out = append(out, HourStat{At: at, Stat: summarizeWith(group, enoughPerHour)})
	}
	slices.SortFunc(out, func(a, b HourStat) int { return cmp.Compare(a.At, b.At) })
	return out
}

var routeNames = map[string]string{
	RouteDirect: "直连入口", "AMS": "阿姆斯特丹", "FRA": "法兰克福", "LHR": "伦敦", "CDG": "巴黎", "ARN": "斯德哥尔摩", "HKG": "香港", "SIN": "新加坡", "NRT": "东京", "KIX": "大阪",
	"ICN": "首尔", "TPE": "台北", "LAX": "洛杉矶", "SJC": "圣何塞", "SEA": "西雅图", "SLC": "盐湖城", "ORD": "芝加哥", "YYZ": "多伦多",
}

func routeName(route string) string { return cmp.Or(routeNames[route], route) }

// judge 用一句话说现在怎么样：先挑影响人最多的差线路，再和同一家运营商的别的路比。
func judge(lines []Line, all Stat) (verdict, level string, notes []string) {
	notes = []string{}
	known := slices.DeleteFunc(slices.Clone(lines), func(l Line) bool { return l.Level == LevelUnknown })
	edgeMissing := slices.ContainsFunc(lines, func(l Line) bool { return l.Route != RouteDirect && l.Edge == 0 && l.Origin > 0 })
	if edgeMissing {
		notes = append(notes, "还不知道用户到 Cloudflare 这段有多慢：要在 Cloudflare 加一条规则，加好后这里会自动有数据。")
	}
	if len(known) == 0 {
		if all.Requests == 0 {
			return "这段时间没有国内用户的请求。", LevelUnknown, notes
		}
		return "样本还不够，先不下结论。", LevelUnknown, notes
	}
	rank := map[string]int{LevelPoor: 2, LevelFair: 1, LevelGood: 0}
	worst := slices.MaxFunc(known, func(a, b Line) int {
		return cmp.Or(cmp.Compare(rank[a.Level], rank[b.Level]), cmp.Compare(a.Users, b.Users), cmp.Compare(a.Requests, b.Requests))
	})
	if worst.Level == LevelGood {
		return "国内线路都正常。", LevelGood, notes
	}
	word := map[string]string{LevelPoor: "很慢", LevelFair: "偏慢"}[worst.Level]
	verdict = fmt.Sprintf("%s走%s%s：往返 %.0f 毫秒，影响 %d 个用户。", worst.ISP, routeName(worst.Route), word, worst.P50, worst.Users)
	if worst.LossPct >= fairLoss {
		verdict = fmt.Sprintf("%s走%s%s：往返 %.0f 毫秒，重传 %.1f%%，影响 %d 个用户。", worst.ISP, routeName(worst.Route), word, worst.P50, worst.LossPct, worst.Users)
	}
	var better *Line
	for i := range known {
		l := &known[i]
		if l.ISP == worst.ISP && l.Route != worst.Route && l.P50 < worst.P50*0.8 && l.LossPct <= max(worst.LossPct, fairLoss) && (better == nil || l.P50 < better.P50) {
			better = l
		}
	}
	if better != nil {
		verdict += fmt.Sprintf("同是%s，走%s只要 %.0f 毫秒。", worst.ISP, routeName(better.Route), better.P50)
	}
	return verdict, worst.Level, notes
}

// Overview 最近几小时的总体情况，只看大陆用户。
func (s *Service) Overview(hours int) (*Overview, error) {
	now := s.now()
	from := now.Add(-time.Duration(hours) * time.Hour)
	all, err := s.repo.Since(from)
	if err != nil {
		return nil, err
	}
	collectors, err := s.repo.Collectors()
	if err != nil {
		return nil, err
	}
	rows := mainland(all)
	o := &Overview{Lines: linesOf(rows), Carriers: carriersOf(rows), All: summarize(rows), Segments: segmentsOf(rows), Collectors: collectors, Hours: map[string][]HourStat{}, From: from.UnixMilli(), To: now.UnixMilli()}
	o.Verdict, o.Level, o.Notes = judge(o.Lines, o.All)
	for isp, group := range groupBy(rows, func(r *storage.NetqRequest) string { return r.ISP }) {
		o.Hours[isp] = hoursOf(group)
	}
	return o, nil
}

// Filter 只看一部分。空的表示不限。
type Filter struct{ ISP, Province, Route string }

// Timeline 几天里每个小时的情况，用来看晚高峰。
type Timeline struct {
	Hours     []HourStat          `json:"hours"`
	Evening   Stat                `json:"evening"` // 20 到 24 点
	Dawn      Stat                `json:"dawn"`    // 4 到 9 点
	Peak      float64             `json:"peak"`    // 晚高峰是清晨的几倍；样本不够是 0
	Options   map[string][]string `json:"options"`
	RouteName map[string]string   `json:"route_names"`
}

func (s *Service) Timeline(days int, f Filter) (*Timeline, error) {
	all, err := s.repo.Since(s.now().Add(-time.Duration(days) * 24 * time.Hour))
	if err != nil {
		return nil, err
	}
	rows := mainland(all)
	t := &Timeline{Options: map[string][]string{}, RouteName: routeNames}
	for name, key := range map[string]func(*storage.NetqRequest) string{
		"isp": func(r *storage.NetqRequest) string { return r.ISP }, "province": func(r *storage.NetqRequest) string { return r.Province }, "route": routeOf,
	} {
		groups := groupBy(rows, key)
		list := []string{}
		for k := range groups {
			if k != "" {
				list = append(list, k)
			}
		}
		slices.SortFunc(list, func(a, b string) int { return cmp.Or(cmp.Compare(len(groups[b]), len(groups[a])), cmp.Compare(a, b)) })
		t.Options[name] = list
	}
	var evening, dawn []*storage.NetqRequest
	rows = slices.DeleteFunc(rows, func(r *storage.NetqRequest) bool {
		return (f.ISP != "" && r.ISP != f.ISP) || (f.Province != "" && r.Province != f.Province) || (f.Route != "" && routeOf(r) != f.Route)
	})
	for _, r := range rows {
		switch h := time.UnixMilli(r.AtMS).In(beijing).Hour(); {
		case h >= eveningFrom && h < eveningTo:
			evening = append(evening, r)
		case h >= dawnFrom && h < dawnTo:
			dawn = append(dawn, r)
		}
	}
	t.Hours, t.Evening, t.Dawn = hoursOf(rows), summarize(evening), summarize(dawn)
	if t.Evening.Samples >= enoughSamples && t.Dawn.Samples >= enoughSamples && t.Dawn.P50 > 0 {
		t.Peak = round(t.Evening.P50/t.Dawn.P50, 2)
	}
	return t, nil
}

// UserLine 一个用户的线路情况。
type UserLine struct {
	UserID   int64    `json:"user_id"`
	Email    string   `json:"email"`
	IP       string   `json:"ip"` // 最近用的
	Places   []string `json:"places"`
	Routes   []string `json:"routes"`
	LastAt   int64    `json:"last_at"`
	Blame    string   `json:"blame"`
	Segments Segments `json:"segments"`
	Stat
}

// 慢在哪。
const (
	BlameNone     = "ok"
	BlameLine     = "line"
	BlameUpstream = "upstream"
	BlameUnknown  = "unknown"
)

func blame(s Stat, seg Segments) string {
	switch {
	case s.Level == LevelPoor || s.Level == LevelFair:
		return BlameLine
	case seg.Samples >= enoughSamples && seg.Upstream >= slowUpstreamMS:
		return BlameUpstream
	case s.Level == LevelUnknown:
		return BlameUnknown
	}
	return BlameNone
}

// Users 每个国内用户的情况，差的在前。
func (s *Service) Users(hours int) ([]UserLine, error) {
	all, err := s.repo.Since(s.now().Add(-time.Duration(hours) * time.Hour))
	if err != nil {
		return nil, err
	}
	return userLines(mainland(all)), nil
}

func userLines(rows []*storage.NetqRequest) []UserLine {
	out := []UserLine{}
	for _, group := range groupBy(rows, person) {
		last := group[len(group)-1]
		u := UserLine{UserID: last.UserID, Email: last.UserEmail, IP: last.IP, LastAt: last.AtMS, Stat: summarize(group), Segments: segmentsOf(group),
			Places: common(group, func(r *storage.NetqRequest) string { return r.Province + r.ISP }), Routes: common(group, func(r *storage.NetqRequest) string { return routeName(routeOf(r)) })}
		u.Blame = blame(u.Stat, u.Segments)
		out = append(out, u)
	}
	rank := map[string]int{LevelPoor: 0, LevelFair: 1, LevelGood: 2, LevelUnknown: 3}
	slices.SortFunc(out, func(a, b UserLine) int {
		return cmp.Or(cmp.Compare(rank[a.Level], rank[b.Level]), cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.IP, b.IP))
	})
	return out
}

// common 出现最多的几个。
func common(rows []*storage.NetqRequest, key func(*storage.NetqRequest) string) []string {
	groups := groupBy(rows, key)
	out := make([]string, 0, len(groups))
	for k := range groups {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(cmp.Compare(len(groups[b]), len(groups[a])), cmp.Compare(a, b)) })
	return out[:min(3, len(out))]
}
