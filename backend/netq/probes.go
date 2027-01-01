package netq

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

// GroupControl 参照点：离服务器很近、几乎不会坏的地方。它们也变差，就是服务器自己的网络出了问题。
const GroupControl = "参照"

var carriers = []string{"电信", "联通", "移动"}

// probeTargets 各省的公共 DNS，都从服务器试过，肯回应。同一家取多数，单个目标异常不算线路问题。
var probeTargets = []Target{
	{"202.96.128.86", "广东电信", "电信"}, {"202.96.209.133", "上海电信", "电信"}, {"218.2.2.2", "江苏电信", "电信"}, {"222.172.200.68", "云南电信", "电信"}, {"202.103.24.68", "湖北电信", "电信"},
	{"202.99.160.68", "河北联通", "联通"}, {"202.99.224.68", "内蒙古联通", "联通"}, {"202.98.0.68", "吉林联通", "联通"}, {"221.7.128.68", "广西联通", "联通"}, {"58.20.127.170", "湖南联通", "联通"},
	{"211.137.96.205", "四川移动", "移动"}, {"211.138.180.2", "安徽移动", "移动"}, {"211.136.192.6", "广东移动", "移动"}, {"211.140.13.188", "浙江移动", "移动"}, {"221.131.143.69", "江苏移动", "移动"},
	{"1.1.1.1", "Cloudflare", GroupControl}, {"8.8.8.8", "Google", GroupControl},
}

func targetOf(addr string) *Target {
	for i := range probeTargets {
		if probeTargets[i].Addr == addr {
			return &probeTargets[i]
		}
	}
	return nil
}

const (
	keepWindows = 30 * 24 * time.Hour
	keepTraces  = 90 * 24 * time.Hour
	baseDays    = 7
	// 平时的样子：过去几天同一时段（前后一小时）的中位数，至少要这么多个窗口
	baseWindows = 20
	// 窗口里发的包太少（比如采集器刚重启），不作数
	enoughPackets = 10
	// 平时就丢这么多的目标是对方在限速，不参与判断
	deafLoss = 50.0

	badRatio  = 1.5
	badExtra  = 60.0 // 毫秒
	badLoss   = 15.0 // 比平时多丢的百分点
	awfulRate = 2.5
	awfulLoss = 40.0
)

// baseline 一个目标平时的样子。
type baseline struct {
	RTT     float64 `json:"rtt"`
	Loss    float64 `json:"loss"`
	Windows int     `json:"windows"`
}

func (b baseline) usable() bool { return b.Windows >= baseWindows && b.RTT > 0 && b.Loss <= deafLoss }

func lossPct(sent, received int) float64 {
	if sent <= 0 {
		return 0
	}
	return round(float64(max(0, sent-received))/float64(sent)*100, 1)
}

func baselineOf(rows []storage.NetqWindow) baseline {
	var rtt, loss []float64
	for _, w := range rows {
		if w.Sent < enoughPackets {
			continue
		}
		loss = append(loss, lossPct(w.Sent, w.Received))
		if w.RTT > 0 {
			rtt = append(rtt, w.RTT)
		}
	}
	return baseline{RTT: quantile1(rtt, 0.5), Loss: quantile1(loss, 0.5), Windows: len(loss)}
}

// severity 一个窗口比平时差多少：0 正常，1 变差，2 很差。
func severity(rtt, loss float64, b baseline) int {
	extra := loss - b.Loss
	slow := rtt > 0 && rtt-b.RTT >= badExtra && rtt >= b.RTT*badRatio
	switch {
	case extra >= awfulLoss || slow && rtt >= b.RTT*awfulRate:
		return 2
	case extra >= badLoss || slow:
		return 1
	}
	return 0
}

// baselines 每个目标在这个时刻平时的样子。
func (s *Service) baselines(at time.Time) (map[string]baseline, error) {
	byTarget := map[string][]storage.NetqWindow{}
	for day := 1; day <= baseDays; day++ {
		mid := at.Add(-time.Duration(day) * 24 * time.Hour)
		rows, err := s.repo.Windows(mid.Add(-time.Hour), mid.Add(time.Hour))
		if err != nil {
			return nil, err
		}
		for _, w := range rows {
			byTarget[w.Target] = append(byTarget[w.Target], w)
		}
	}
	out := map[string]baseline{}
	for target, rows := range byTarget {
		out[target] = baselineOf(rows)
	}
	return out, nil
}

func (s *Service) ingestProbes(b *Batch) error {
	now := s.now()
	var windows []storage.NetqWindow
	var traces []storage.NetqTrace
	for _, w := range b.Windows {
		at := time.UnixMilli(w.AtMS)
		if targetOf(w.Target) == nil {
			continue // 目标换过了，旧采集器还在报
		}
		if w.Sent <= 0 || w.Received < 0 || w.Received > w.Sent || at.After(now.Add(time.Hour)) || w.AtMS%ProbeWindow.Milliseconds() != 0 {
			return ErrBadBatch
		}
		if now.Sub(at) < keepWindows {
			windows = append(windows, storage.NetqWindow{Target: w.Target, AtMS: w.AtMS, Sent: w.Sent, Received: w.Received, RTT: sane(w.RTT), MaxRTT: sane(w.Max)})
		}
	}
	for _, t := range b.Traces {
		at := time.UnixMilli(t.AtMS)
		if targetOf(t.Target) == nil {
			continue
		}
		if len(t.Hops) == 0 || len(t.Hops) > 64 || (t.Reason != TraceRoutine && t.Reason != TraceDegraded) || at.After(now.Add(time.Hour)) {
			return ErrBadBatch
		}
		for i := range t.Hops {
			if len(t.Hops[i].IP) > 45 {
				return ErrBadBatch
			}
			t.Hops[i].RTT = sane(t.Hops[i].RTT)
		}
		raw, err := json.Marshal(t.Hops)
		if err != nil {
			return ErrBadBatch
		}
		if now.Sub(at) < keepTraces {
			traces = append(traces, storage.NetqTrace{Target: t.Target, AtMS: t.AtMS, Reason: t.Reason, HopsJSON: string(raw)})
		}
	}
	return s.repo.AddProbes(windows, traces)
}

// plan 采集器接下来做什么。
func (s *Service) plan() *Plan {
	s.planMu.Lock()
	defer s.planMu.Unlock()
	return &Plan{Targets: probeTargets, TraceNow: s.traceNow}
}

func (s *Service) setTraceNow(targets []string) {
	s.planMu.Lock()
	defer s.planMu.Unlock()
	s.traceNow = targets
}

// ---- 页面 ----

// ProbePoint 曲线上的一点。
type ProbePoint struct {
	At    int64   `json:"at"`
	RTT   float64 `json:"rtt"` // 0 表示一个都没回
	Loss  float64 `json:"loss"`
	Level int     `json:"level"` // 比平时差多少，见 severity；没有基线时是 0
}

type ProbeLine struct {
	Target
	Base   *baseline    `json:"base"` // 平时的样子；还没攒够是空
	Deaf   bool         `json:"deaf"` // 平时就不怎么回应，不参与判断
	RTT    float64      `json:"rtt"`  // 最近一次
	Loss   float64      `json:"loss"`
	LastAt int64        `json:"last_at"`
	Points []ProbePoint `json:"points"`
}

type Probes struct {
	Step  int64       `json:"step"` // 两点隔多久，毫秒
	From  int64       `json:"from"`
	To    int64       `json:"to"`
	Lines []ProbeLine `json:"lines"`
}

// Probes 每个目标的曲线。
func (s *Service) Probes(hours int) (*Probes, error) {
	now := s.now()
	step := 15 * time.Minute
	if hours > 24 {
		step = time.Duration(hours) * time.Hour / 168
	}
	from := now.Add(-time.Duration(hours) * time.Hour).Truncate(step)
	rows, err := s.repo.Windows(from, now.Add(time.Hour))
	if err != nil {
		return nil, err
	}
	bases, err := s.baselines(now)
	if err != nil {
		return nil, err
	}
	byTarget := map[string][]storage.NetqWindow{}
	for _, w := range rows {
		byTarget[w.Target] = append(byTarget[w.Target], w)
	}
	out := &Probes{Step: step.Milliseconds(), From: from.UnixMilli(), To: now.UnixMilli(), Lines: []ProbeLine{}}
	for _, t := range probeTargets {
		l := ProbeLine{Target: t, Points: []ProbePoint{}}
		b, known := bases[t.Addr]
		if known = known && b.Windows >= baseWindows; known {
			l.Base, l.Deaf = &b, !b.usable()
		}
		buckets := map[int64][]storage.NetqWindow{}
		for _, w := range byTarget[t.Addr] {
			buckets[w.AtMS-w.AtMS%out.Step] = append(buckets[w.AtMS-w.AtMS%out.Step], w)
			l.RTT, l.Loss, l.LastAt = w.RTT, lossPct(w.Sent, w.Received), w.AtMS
		}
		for at, group := range buckets {
			p := ProbePoint{At: at}
			sent, received := 0, 0
			var rtt []float64
			for _, w := range group {
				sent, received = sent+w.Sent, received+w.Received
				if w.RTT > 0 {
					rtt = append(rtt, w.RTT)
				}
			}
			p.RTT, p.Loss = quantile1(rtt, 0.5), lossPct(sent, received)
			if known && !l.Deaf {
				p.Level = severity(p.RTT, p.Loss, b)
			}
			l.Points = append(l.Points, p)
		}
		slices.SortFunc(l.Points, func(a, b ProbePoint) int { return cmp.Compare(a.At, b.At) })
		out.Lines = append(out.Lines, l)
	}
	return out, nil
}

// ---- 路由 ----

// RouteHop 页面上的一跳，带上是谁家的网络。
type RouteHop struct {
	Hop
	Net string `json:"net"`
}

type Route struct {
	At   int64      `json:"at"`
	Hops []RouteHop `json:"hops"`
}

// RouteCompare 平时和变差时的路由放在一起。
type RouteCompare struct {
	Target   Target `json:"target"`
	Normal   *Route `json:"normal"`
	Degraded *Route `json:"degraded"`
	BadFrom  int    `json:"bad_from"` // 从第几跳开始变差；0 表示看不出
}

// 国际段常见的骨干网。地址段取自各家公开的路由登记。
var backbones = []struct{ prefix, name string }{
	{"59.43.", "电信 CN2"}, {"202.97.", "电信 163 骨干"}, {"219.158.", "联通 169 骨干"}, {"218.105.", "联通 9929"}, {"210.51.", "联通 9929"},
	{"223.118.", "移动国际"}, {"223.119.", "移动国际"}, {"223.120.", "移动国际"}, {"223.121.", "移动国际"}, {"221.183.", "移动骨干"}, {"221.176.", "移动骨干"},
	{"62.115.", "Arelion"}, {"80.239.", "Arelion"}, {"195.12.", "Arelion"}, {"129.250.", "NTT"}, {"4.68.", "Lumen"}, {"4.69.", "Lumen"}, {"154.54.", "Cogent"}, {"63.218.", "PCCW"}, {"63.223.", "PCCW"},
	{"10.", "机房内部"}, {"100.64.", "机房内部"}, {"192.168.", "机房内部"},
}

func networkName(ip string) string {
	for _, b := range backbones {
		if strings.HasPrefix(ip, b.prefix) {
			return b.name
		}
	}
	if a, err := parseIP(ip); err == nil {
		p := Locate(a)
		return p.Province + p.ISP
	}
	return ""
}

func routeFrom(t *storage.NetqTrace) *Route {
	var hops []Hop
	if json.Unmarshal([]byte(t.HopsJSON), &hops) != nil {
		return nil
	}
	r := &Route{At: t.AtMS, Hops: make([]RouteHop, len(hops))}
	for i, h := range hops {
		r.Hops[i] = RouteHop{Hop: h}
		if h.IP != "" {
			r.Hops[i].Net = networkName(h.IP)
		}
	}
	return r
}

// compareRoute 一个目标在某段时间里变差时的路由，和之前平时的放在一起。没有变差时的，就只给平时的。
func (s *Service) compareRoute(target string, from, to time.Time) (*RouteCompare, error) {
	t := targetOf(target)
	if t == nil {
		return nil, nil
	}
	out := &RouteCompare{Target: *t}
	normal, err := s.repo.Traces(target, TraceRoutine, from, 12)
	if err != nil {
		return nil, err
	}
	var routes []*Route
	for i := range normal {
		if r := routeFrom(&normal[i]); r != nil {
			routes = append(routes, r)
		}
	}
	if len(routes) > 0 {
		out.Normal = routes[0]
	}
	bad, err := s.repo.Traces(target, TraceDegraded, to, 1)
	if err != nil || len(bad) == 0 || bad[0].AtMS < from.UnixMilli() {
		return out, err
	}
	out.Degraded = routeFrom(&bad[0])
	if out.Degraded != nil {
		out.BadFrom = badFrom(routes, out.Degraded)
	}
	return out, nil
}

// badFrom 从哪一跳开始变差，而且一直差到最后。
//
// 中间的路由器常常懒得回应 ping，看着像丢包，其实不影响转发，所以只有一路差到终点的才算。
// 同一跳每次可能是不同的路由器（多条线分担流量），所以按第几跳比，不按地址比。
func badFrom(normal []*Route, bad *Route) int {
	usual := map[int][]float64{}
	for _, r := range normal {
		for _, h := range r.Hops {
			if h.RTT > 0 {
				usual[h.TTL] = append(usual[h.TTL], h.RTT)
			}
		}
	}
	tail := func(isBad func(h RouteHop) (bad, known bool)) int {
		from := 0
		for i := len(bad.Hops) - 1; i >= 0; i-- {
			b, known := isBad(bad.Hops[i])
			if known && !b {
				break
			}
			if known {
				from = bad.Hops[i].TTL
			}
		}
		return from
	}
	if len(bad.Hops) == 0 {
		return 0
	}
	last := bad.Hops[len(bad.Hops)-1]
	extra := last.RTT - quantile1(usual[last.TTL], 0.5)
	if last.RTT > 0 && len(usual[last.TTL]) > 0 && extra >= badExtra {
		return tail(func(h RouteHop) (bool, bool) {
			base := usual[h.TTL]
			if h.RTT == 0 || len(base) == 0 {
				return false, false
			}
			return h.RTT-quantile1(base, 0.5) >= extra/2, true
		})
	}
	if loss := lossPct(last.Sent, last.Received); last.Received > 0 && loss >= badLoss {
		return tail(func(h RouteHop) (bool, bool) {
			if h.Received == 0 {
				return false, false
			}
			return lossPct(h.Sent, h.Received) >= loss/2, true
		})
	}
	return 0
}
