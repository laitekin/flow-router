package netq

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	KindProbe = "probe" // 拨测发现的
	KindUsers = "users" // 拨测没事，但真实用户变慢

	streak       = 3                // 连续几个窗口都差才算变差，都好才算恢复
	reopenWithin = 15 * time.Minute // 恢复不到这么久又变差，算同一次
	// 又变差要过几个窗口才看得出来，所以说「恢复了」还要再多等这几个窗口
	settled  = reopenWithin + (streak+1)*ProbeWindow
	quietFor = 2 * time.Hour // 同一条线路多久内不重复提醒，除非更严重

	recentUsers   = 30 * time.Minute
	recentSamples = 3  // 一个用户最近至少几次请求才看
	usualSamples  = 20 // 平时至少几次才有得比
	minUsers      = 2
	idleEnds      = time.Hour // 没人用了，也没法再说它差
)

// notifier 发到用户配置的通知渠道。
type notifier func(ctx context.Context, msg notify.Message) error

// UseNotify 接上通知渠道；须在定时任务启动前调用。
func (s *Service) UseNotify(send notifier) { s.notify = send }

func parseIP(ip string) (netip.Addr, error) { return netip.ParseAddr(ip) }

func quantile1(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Clone(v)
	slices.Sort(v)
	return round(v[int(math.Ceil(q*float64(len(v))))-1], 1)
}

// groupState 一家运营商在一个窗口里的情况。
type groupState struct {
	severity       int // 0 正常，1 变差，2 很差
	rtt, base      float64
	loss, baseLoss float64
	worst          string // 最差的目标
}

// judgeGroup 多数目标都比平时差，才算这家运营商的线路差。能看的目标不到两个时不下结论。
func judgeGroup(group string, windows map[string]storage.NetqWindow, bases map[string]baseline) (st groupState, ok bool) {
	type one struct {
		target    string
		sev       int
		rtt, loss float64
		b         baseline
	}
	var all []one
	for _, t := range probeTargets {
		w, seen := windows[t.Addr]
		b := bases[t.Addr]
		if t.ISP != group || !seen || w.Sent < enoughPackets || !b.usable() {
			continue
		}
		loss := lossPct(w.Sent, w.Received)
		all = append(all, one{t.Addr, severity(w.RTT, loss, b), w.RTT, loss, b})
	}
	if len(all) < 2 {
		return st, false
	}
	bad := slices.DeleteFunc(slices.Clone(all), func(o one) bool { return o.sev == 0 })
	if len(bad)*2 <= len(all) {
		bad = nil
	}
	from := all
	if len(bad) > 0 {
		from = bad
	}
	var rtt, base, loss, baseLoss []float64
	awful := 0
	for _, o := range from {
		if o.rtt > 0 {
			rtt, base = append(rtt, o.rtt), append(base, o.b.RTT)
		}
		loss, baseLoss = append(loss, o.loss), append(baseLoss, o.b.Loss)
		if o.sev == 2 {
			awful++
		}
	}
	st = groupState{rtt: quantile1(rtt, 0.5), base: quantile1(base, 0.5), loss: quantile1(loss, 0.5), baseLoss: quantile1(baseLoss, 0.5)}
	if len(bad) > 0 {
		st.severity = 1
		if awful*2 > len(bad) {
			st.severity = 2
		}
		// 还有回应的里面最慢的，路由才看得到头
		st.worst = slices.MaxFunc(bad, func(a, b one) int {
			return cmp.Or(cmp.Compare(a.rtt/a.b.RTT, b.rtt/b.b.RTT), cmp.Compare(b.loss, a.loss))
		}).target
	}
	return st, true
}

// slot 一个窗口里各家的情况；看不清的不在里面。
type slot struct {
	at     int64
	groups map[string]groupState
}

func slotsOf(rows []storage.NetqWindow, bases map[string]baseline) []slot {
	byAt := map[int64]map[string]storage.NetqWindow{}
	for _, w := range rows {
		if byAt[w.AtMS] == nil {
			byAt[w.AtMS] = map[string]storage.NetqWindow{}
		}
		byAt[w.AtMS][w.Target] = w
	}
	out := []slot{}
	for at, windows := range byAt {
		sl := slot{at: at, groups: map[string]groupState{}}
		for _, g := range append([]string{GroupControl}, carriers...) {
			if st, ok := judgeGroup(g, windows, bases); ok {
				sl.groups[g] = st
			}
		}
		out = append(out, sl)
	}
	slices.SortFunc(out, func(a, b slot) int { return cmp.Compare(a.at, b.at) })
	return out
}

// lastStreak 一家运营商最近连着几个窗口都差（或都好），从什么时候开始。中间断了就重新数。
func lastStreak(slots []slot, group string) (bad bool, n int, since int64) {
	next := int64(0)
	for i := len(slots) - 1; i >= 0; i-- {
		st, ok := slots[i].groups[group]
		if !ok || n > 0 && (next-slots[i].at != ProbeWindow.Milliseconds() || bad != (st.severity > 0)) {
			break
		}
		bad, next, since = st.severity > 0, slots[i].at, slots[i].at
		n++
	}
	return bad, n, since
}

// watch 看拨测和真实用户有没有变差，记成事件并提醒。调用方已持锁。
func (s *Service) watch(ctx context.Context, now time.Time) error {
	if err := s.announceRecovered(ctx, now); err != nil {
		return err
	}
	open, err := s.repo.OpenIncidents()
	if err != nil {
		return err
	}
	var probe *storage.NetqIncident
	users := map[string]*storage.NetqIncident{}
	for i := range open {
		if open[i].Kind == KindProbe {
			probe = &open[i]
		} else {
			users[open[i].Scope] = &open[i]
		}
	}
	probe, err = s.watchProbes(ctx, now, probe)
	if err != nil {
		return err
	}
	return s.watchUsers(ctx, now, probe, users)
}

func (s *Service) watchProbes(ctx context.Context, now time.Time, open *storage.NetqIncident) (*storage.NetqIncident, error) {
	rows, err := s.repo.Windows(now.Add(-45*time.Minute), now.Add(time.Minute))
	if err != nil || len(rows) == 0 {
		s.setTraceNow(nil)
		return open, err
	}
	bases, err := s.baselinesCached(now)
	if err != nil {
		return open, err
	}
	slots := slotsOf(rows, bases)
	last := slots[len(slots)-1]
	var trace []string
	for _, g := range carriers {
		if st := last.groups[g]; st.severity > 0 && now.Sub(time.UnixMilli(last.at)) < 4*ProbeWindow {
			trace = append(trace, st.worst)
		}
	}
	s.setTraceNow(trace)

	var bad []string
	since := int64(0)
	recovered := map[string]int64{}
	for _, g := range carriers {
		isBad, n, from := lastStreak(slots, g)
		if n < streak {
			continue
		}
		if isBad {
			bad = append(bad, g)
			if since == 0 || from < since {
				since = from
			}
		} else {
			recovered[g] = from
		}
	}
	if open == nil {
		if len(bad) == 0 {
			return nil, nil
		}
		if open, err = s.openIncident(KindProbe, strings.Join(bad, ","), since, now); err != nil {
			return nil, err
		}
	}
	scope := strings.Split(open.Scope, ",")
	for _, g := range bad {
		if !slices.Contains(scope, g) {
			scope = append(scope, g)
		}
	}
	slices.SortFunc(scope, func(a, b string) int { return cmp.Compare(slices.Index(carriers, a), slices.Index(carriers, b)) })
	open.Scope = strings.Join(scope, ",")

	end := int64(0)
	for _, g := range scope {
		at, ok := recovered[g]
		if !ok {
			end = 0
			break
		}
		end = max(end, at)
	}
	if end > 0 {
		return nil, s.closeIncident(open, end)
	}
	control := false
	if isBad, n, _ := lastStreak(slots, GroupControl); isBad && n >= streak {
		control = true
	}
	// 记下最差的时候
	for _, g := range bad {
		st := last.groups[g]
		if st.severity > open.Severity || st.severity == open.Severity && (st.rtt-st.base > open.RTT-open.BaseRTT || open.RTT == 0) {
			open.RTT, open.BaseRTT, open.Target = st.rtt, st.base, cmp.Or(st.worst, open.Target)
		}
		if st.loss-st.baseLoss > open.LossPct-open.BaseLoss {
			open.LossPct, open.BaseLoss = st.loss, st.baseLoss
		}
		open.Severity = max(open.Severity, st.severity)
	}
	if len(scope) == len(carriers) || control {
		open.Severity = max(open.Severity, 2)
	}
	reqs, err := s.repo.Since(time.UnixMilli(open.StartedMS))
	if err != nil {
		return open, err
	}
	who := map[string]bool{}
	for _, r := range mainland(reqs) {
		if slices.Contains(scope, r.ISP) {
			who[person(r)] = true
		}
	}
	open.Users = len(who)
	route, err := s.compareRoute(open.Target, time.UnixMilli(open.StartedMS), now.Add(time.Minute))
	if err != nil {
		return open, err
	}
	explainProbe(open, scope, control, route)
	return open, s.saveAndNotify(ctx, open, now)
}

// explainProbe 说清楚是谁的问题、该怎么办。
func explainProbe(i *storage.NetqIncident, scope []string, control bool, route *RouteCompare) {
	who := strings.Join(scope, "、")
	what := fmt.Sprintf("往返从平时的 %.0f 毫秒升到 %.0f 毫秒", i.BaseRTT, i.RTT)
	switch {
	case i.RTT == 0:
		what = "已经完全不通"
	case i.RTT-i.BaseRTT < badExtra || i.RTT < i.BaseRTT*badRatio:
		what = fmt.Sprintf("丢包从平时的 %.0f%% 升到 %.0f%%", i.BaseLoss, i.LossPct)
	case i.LossPct-i.BaseLoss >= badLoss:
		what += fmt.Sprintf("，丢包 %.0f%%", i.LossPct)
	}
	switch {
	case control:
		i.Title = "服务器自己的网络出了问题"
		i.Cause = fmt.Sprintf("连服务器附近的参照点（Cloudflare、Google）也一起变差，所以不是国内线路的问题。到%s，%s。", who, what)
		i.Advice = "找 UCloud 查机房网络。"
	case len(scope) == len(carriers):
		i.Title = "去国内的线路整体变差"
		i.Cause = fmt.Sprintf("三家运营商一起变差，%s；服务器附近的参照点正常，多半是机房去国内的国际线路。", what)
		i.Advice = "找 UCloud，把下面的路由对比发给他们。"
	default:
		i.Title = who + "的线路变差"
		i.Cause = fmt.Sprintf("只有%s变差，%s；别的运营商正常，是这家运营商的国际线路拥塞或故障。", who, what)
		i.Advice = "走直连入口的" + who + "用户受影响最大，可以让他们先改用主入口，再看「用户」里有没有好转。"
	}
	if route != nil && route.BadFrom > 0 {
		for _, h := range route.Degraded.Hops {
			if h.TTL == route.BadFrom {
				i.Cause += fmt.Sprintf("路由追踪显示，从第 %d 跳（%s）开始变差。", h.TTL, strings.TrimSpace(h.Net+" "+h.IP))
			}
		}
	}
}

// ---- 真实用户 ----

type userKey struct{ person, isp, entry string }

// usual 一个用户平时的延迟和走的节点。
type usual struct {
	rtt  float64
	colo string
}

func keyOf(r *storage.NetqRequest) userKey { return userKey{person(r), r.ISP, r.Entry} }

// watchUsers 每个用户只和他自己平时比。同一家运营商、同一个入口有两个人以上、而且一半以上都变慢，才算。
func (s *Service) watchUsers(ctx context.Context, now time.Time, probe *storage.NetqIncident, open map[string]*storage.NetqIncident) error {
	before, err := s.usualUsers(now)
	if err != nil {
		return err
	}
	rows, err := s.repo.Since(now.Add(-idleEnds))
	if err != nil {
		return err
	}
	type line struct {
		seen, slow, fine int
		rtt, base        []float64
		colo             map[string]int // 现在走哪
		moved            map[string]int // 平时走哪（走的地方变了的人）
		movedCount       int
	}
	lines := map[string]*line{}
	for k, group := range groupBy(mainland(rows), keyOf) {
		id := k.isp + "/" + k.entry
		l := lines[id]
		if l == nil {
			l = &line{colo: map[string]int{}, moved: map[string]int{}}
			lines[id] = l
		}
		l.seen++
		var rtt []float64
		colos := map[string]int{}
		for _, r := range group {
			if v := totalRTT(r); v > 0 && now.Sub(time.UnixMilli(r.EndMS)) <= recentUsers {
				rtt = append(rtt, v)
				colos[routeOf(r)]++
			}
		}
		base, known := before[k]
		if len(rtt) < recentSamples || !known {
			continue
		}
		p50 := quantile1(rtt, 0.5)
		if severity(p50, 0, baseline{RTT: base.rtt}) == 0 {
			l.fine++
			continue
		}
		l.slow++
		l.rtt, l.base = append(l.rtt, p50), append(l.base, base.rtt)
		colo := most(colos)
		l.colo[colo]++
		if colo != base.colo {
			l.moved[base.colo]++
			l.movedCount++
		}
	}
	for id, l := range lines {
		isp, entry, _ := strings.Cut(id, "/")
		i := open[id]
		covered := probe != nil && slices.Contains(strings.Split(probe.Scope, ","), isp)
		switch {
		case l.slow >= minUsers && l.slow > l.fine && !covered:
			if i == nil {
				if i, err = s.openIncident(KindUsers, id, now.Add(-recentUsers).UnixMilli(), now); err != nil {
					return err
				}
			}
			rtt, base := quantile1(l.rtt, 0.5), quantile1(l.base, 0.5)
			if rtt-base > i.RTT-i.BaseRTT {
				i.RTT, i.BaseRTT = rtt, base
			}
			i.Severity = max(i.Severity, severity(rtt, 0, baseline{RTT: base}))
			i.Users = max(i.Users, l.slow)
			moved := ""
			if l.movedCount*2 > l.slow {
				moved = most(l.moved)
			}
			explainUsers(i, isp, entry, most(l.colo), moved)
			if err := s.saveAndNotify(ctx, i, now); err != nil {
				return err
			}
		case i != nil && l.fine > 0 && l.slow <= l.fine:
			if err := s.closeIncident(i, now.UnixMilli()); err != nil {
				return err
			}
		}
	}
	for id, i := range open {
		if lines[id] == nil { // 一小时没人用了
			if err := s.closeIncident(i, now.Add(-idleEnds).UnixMilli()); err != nil {
				return err
			}
		}
	}
	return nil
}

func explainUsers(i *storage.NetqIncident, isp, entry, colo, movedFrom string) {
	what := fmt.Sprintf("%d 个%s用户的往返从平时的 %.0f 毫秒升到 %.0f 毫秒", i.Users, isp, i.BaseRTT, i.RTT)
	switch {
	case entry == EntryDirect:
		i.Title = isp + "直连用户变慢"
		i.Cause = what + "，但对这家运营商的拨测正常，问题可能在他们当地的网络。"
		i.Advice = "先观察；持续不好，就让他们改用主入口试试。"
	case movedFrom != "":
		i.Title = fmt.Sprintf("%s用户被 Cloudflare 改接到%s", isp, routeName(colo))
		i.Cause = fmt.Sprintf("%s。平时从%s进来，现在绕到了%s。", what, routeName(movedFrom), routeName(colo))
		i.Advice = "让他们改用直连入口。"
	default:
		i.Title = fmt.Sprintf("%s经%s变慢", isp, routeName(colo))
		i.Cause = what + "，直接拨测这家运营商是正常的，问题在 Cloudflare 这条路上。"
		i.Advice = "让他们改用直连入口。"
	}
}

func most(count map[string]int) string {
	best := ""
	for k, n := range count {
		if best == "" || n > count[best] || n == count[best] && k < best {
			best = k
		}
	}
	return best
}

// usualUsers 每个用户过去七天（不含最近一小时）的样子，一小时算一次。
func (s *Service) usualUsers(now time.Time) (map[userKey]usual, error) {
	if s.usual != nil && now.Sub(s.usualAt) < time.Hour {
		return s.usual, nil
	}
	rows, err := s.repo.Since(now.Add(-baseDays * 24 * time.Hour))
	if err != nil {
		return nil, err
	}
	out := map[userKey]usual{}
	for k, group := range groupBy(mainland(rows), keyOf) {
		var rtt []float64
		colos := map[string]int{}
		for _, r := range group {
			if v := totalRTT(r); v > 0 && now.Sub(time.UnixMilli(r.EndMS)) > time.Hour {
				rtt = append(rtt, v)
				colos[routeOf(r)]++
			}
		}
		if len(rtt) >= usualSamples {
			out[k] = usual{rtt: quantile1(rtt, 0.5), colo: most(colos)}
		}
	}
	s.usual, s.usualAt = out, now
	return out, nil
}

// baselinesCached 基线每十分钟算一次就够。
func (s *Service) baselinesCached(now time.Time) (map[string]baseline, error) {
	if s.bases != nil && now.Sub(s.basesAt) < 10*time.Minute {
		return s.bases, nil
	}
	b, err := s.baselines(now)
	if err != nil {
		return nil, err
	}
	s.bases, s.basesAt = b, now
	return b, nil
}

// ---- 事件的开合和提醒 ----

// openIncident 刚恢复不久又变差的算同一次，接着记。
func (s *Service) openIncident(kind, scope string, since int64, now time.Time) (*storage.NetqIncident, error) {
	recent, err := s.repo.Incidents(20)
	if err != nil {
		return nil, err
	}
	for i := range recent {
		r := &recent[i]
		if r.Kind == kind && overlaps(r.Scope, scope) && r.EndedMS != nil && !r.Announced && since-*r.EndedMS < reopenWithin.Milliseconds() {
			r.EndedMS = nil
			return r, nil
		}
	}
	i := &storage.NetqIncident{Kind: kind, Scope: scope, StartedMS: since}
	for _, r := range recent {
		if r.Kind == kind && overlaps(r.Scope, scope) && now.UnixMilli()-r.NotifiedMS < quietFor.Milliseconds() {
			i.NotifiedMS, i.NotifiedSeverity = r.NotifiedMS, r.NotifiedSeverity // 刚提醒过，没更严重就不再响
			break
		}
	}
	return i, nil
}

func overlaps(a, b string) bool {
	list := strings.Split(b, ",")
	return slices.ContainsFunc(strings.Split(a, ","), func(x string) bool { return slices.Contains(list, x) })
}

func (s *Service) saveAndNotify(ctx context.Context, i *storage.NetqIncident, now time.Time) error {
	muted := i.NotifiedMS < i.StartedMS && now.UnixMilli()-i.NotifiedMS >= quietFor.Milliseconds() // 上一次的安静期过了，这次还没说过
	if i.Severity > i.NotifiedSeverity || muted {
		lines := []string{i.Cause, "**建议** " + i.Advice, "**开始** " + time.UnixMilli(i.StartedMS).In(beijing).Format("01-02 15:04") + "（北京时间）"}
		if i.Users > 0 {
			lines = append(lines, fmt.Sprintf("**用户** 这期间有 %d 个用户在用这条线路", i.Users))
		}
		word := "线路变差"
		if i.Severity > 1 {
			word = "线路很差"
		}
		s.send(ctx, notify.Message{Event: storage.EventLineDegraded, Subject: "【" + word + "】" + i.Title, Body: strings.Join(lines, "\n\n") + "\n\n到后台「线路质量」的「事件」里看详情。"})
		i.NotifiedMS, i.NotifiedSeverity = now.UnixMilli(), i.Severity
	}
	return s.repo.SaveIncident(i)
}

func (s *Service) closeIncident(i *storage.NetqIncident, end int64) error {
	end = max(end, i.StartedMS)
	i.EndedMS = &end
	return s.repo.SaveIncident(i)
}

// announceRecovered 提醒过的事件，恢复并稳住一会儿以后再说一声，免得时好时坏时来回响。
func (s *Service) announceRecovered(ctx context.Context, now time.Time) error {
	recent, err := s.repo.Incidents(20)
	if err != nil {
		return err
	}
	for k := range recent {
		i := &recent[k]
		if i.Announced || i.EndedMS == nil || i.NotifiedMS < i.StartedMS || now.UnixMilli()-*i.EndedMS < settled.Milliseconds() {
			continue
		}
		i.Announced = true
		if err := s.repo.SaveIncident(i); err != nil {
			return err
		}
		s.send(ctx, notify.Message{Event: storage.EventLineRecovered, Subject: "【已恢复】" + i.Title,
			Body: fmt.Sprintf("持续了 %s，恢复后已经稳定 %d 分钟。\n\n当时的情况：%s", lasted(time.Duration(*i.EndedMS-i.StartedMS)*time.Millisecond), int(settled.Minutes()), i.Cause)})
	}
	return nil
}

func lasted(d time.Duration) string {
	m := max(1, int(d.Round(time.Minute).Minutes()))
	if m < 60 {
		return fmt.Sprintf("%d 分钟", m)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", m/60, m%60)
}

func (s *Service) send(ctx context.Context, msg notify.Message) {
	if s.notify == nil {
		return
	}
	if err := s.notify(ctx, msg); err != nil && !errors.Is(err, context.Canceled) {
		s.log.Warn("netq: notify", "err", err)
	}
}

// ---- 页面 ----

// Incidents 最近的事件，新的在前。
func (s *Service) Incidents(limit int) ([]storage.NetqIncident, error) {
	return s.repo.Incidents(limit)
}

// OpenIncidents 还没恢复的。
func (s *Service) OpenIncidents() ([]storage.NetqIncident, error) { return s.repo.OpenIncidents() }

// IncidentRoute 一次事件当时的路由对比；真实用户发现的没有。
func (s *Service) IncidentRoute(id uint) (*RouteCompare, error) {
	i, err := s.repo.Incident(id)
	if err != nil {
		return nil, err
	}
	end := s.now().Add(time.Minute)
	if i.EndedMS != nil {
		end = time.UnixMilli(*i.EndedMS)
	}
	return s.compareRoute(i.Target, time.UnixMilli(i.StartedMS), end)
}

// TargetRoute 一个目标最近的路由：平时的，加上一周内最近一次变差时的。
func (s *Service) TargetRoute(target string) (*RouteCompare, error) {
	now := s.now()
	out, err := s.compareRoute(target, now.Add(time.Minute), now.Add(time.Minute))
	if err != nil || out == nil {
		return out, err
	}
	bad, err := s.repo.Traces(target, TraceDegraded, now.Add(time.Minute), 1)
	if err != nil || len(bad) == 0 || now.Sub(time.UnixMilli(bad[0].AtMS)) > baseDays*24*time.Hour {
		return out, err
	}
	return s.compareRoute(target, time.UnixMilli(bad[0].AtMS), time.UnixMilli(bad[0].AtMS+1))
}
