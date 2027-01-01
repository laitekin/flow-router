package netq

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestTargetsAreWhereWeSayTheyAre(t *testing.T) {
	count := map[string]int{}
	for _, x := range probeTargets {
		count[x.ISP]++
		if x.ISP == GroupControl {
			continue
		}
		a, err := parseIP(x.Addr)
		if p := Locate(a); err != nil || p.Province+p.ISP != x.Name || p.ISP != x.ISP {
			t.Errorf("%s is %+v, not %s", x.Addr, p, x.Name)
		}
	}
	for _, g := range carriers {
		if count[g] < 3 {
			t.Errorf("%s has %d targets", g, count[g])
		}
	}
}

// link 一个目标此刻的真实情况。
type link struct{ rtt, loss float64 }

type world struct {
	t    *testing.T
	s    *Service
	now  time.Time
	sent []notify.Message
	// 第几次拨测时各目标怎么样
	at  func(t time.Time, x Target) link
	rng *rand.Rand
}

func usualLink(x Target) link {
	if x.ISP == GroupControl {
		return link{1.5, 0}
	}
	l := link{160 + float64(len(x.Name)%5)*12, 2}
	if x.Name == "湖北电信" {
		l.loss = 18 // 平时就爱丢
	}
	return l
}

func newWorld(t *testing.T, at func(time.Time, Target) link) *world {
	s, _ := newTestService(t, &[]plaza.UsageRef{})
	w := &world{t: t, s: s, now: now, at: at, rng: rand.New(rand.NewPCG(1, 2))}
	s.now = func() time.Time { return w.now }
	s.UseNotify(func(_ context.Context, m notify.Message) error { w.sent = append(w.sent, m); return nil })
	return w
}

func (w *world) window(at time.Time) []Window {
	var out []Window
	for _, x := range probeTargets {
		l := w.at(at, x)
		r := Window{Target: x.Addr, AtMS: at.UnixMilli(), Sent: 30}
		for range 30 {
			if w.rng.Float64()*100 >= l.loss {
				r.Received++
			}
		}
		if r.Received > 0 {
			r.RTT = l.rtt * (0.97 + w.rng.Float64()*0.06)
		}
		out = append(out, r)
	}
	return out
}

func (w *world) ingest(list []Window) *Plan {
	w.t.Helper()
	p, err := w.s.Ingest(&Batch{Windows: list})
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

// seed 前两天同一时段的历史。
func (w *world) seed(span time.Duration) {
	var all []Window
	for _, day := range []int{1, 2} {
		for d := -time.Hour; d < span+time.Hour; d += ProbeWindow {
			all = append(all, w.window(now.Add(-time.Duration(day)*24*time.Hour+d))...)
		}
	}
	w.ingest(all)
}

// run 一分钟一分钟往前走；窗口结束后才上报。
func (w *world) run(d time.Duration) {
	w.t.Helper()
	for end := w.now.Add(d); w.now.Before(end); {
		w.now = w.now.Add(time.Minute)
		if w.now.Truncate(ProbeWindow).Equal(w.now) {
			w.ingest(w.window(w.now.Add(-ProbeWindow)))
		}
		w.s.Tick(context.Background())
	}
}

func (w *world) open() []storage.NetqIncident {
	w.t.Helper()
	list, err := w.s.OpenIncidents()
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// breaking 从 from 到 to，groups 里的线路变成 bad 说的样子。
func breaking(from, to time.Duration, bad func(link) link, groups ...string) func(time.Time, Target) link {
	return func(at time.Time, x Target) link {
		l := usualLink(x)
		if d := at.Sub(now); d >= from && d < to && slices.Contains(groups, x.ISP) {
			return bad(l)
		}
		return l
	}
}

func slower(l link) link { return link{l.rtt + 130, l.loss} }

func TestOneCarrierBreaks(t *testing.T) {
	w := newWorld(t, breaking(0, 30*time.Minute, slower, "电信"))
	w.seed(2 * time.Hour)
	w.run(6 * time.Minute)
	if len(w.open()) != 0 {
		t.Fatal("two windows are not enough")
	}
	if p := w.s.plan(); len(p.TraceNow) != 1 || targetOf(p.TraceNow[0]).ISP != "电信" {
		t.Fatalf("no trace asked for while it happens: %+v", p.TraceNow)
	}
	w.run(6 * time.Minute) // 12 分钟内要提醒
	open := w.open()
	if len(open) != 1 || open[0].Scope != "电信" || open[0].StartedMS != now.UnixMilli() || open[0].Title != "电信的线路变差" || open[0].RTT-open[0].BaseRTT < 100 {
		t.Fatalf("open = %+v", open)
	}
	if len(w.sent) != 1 || w.sent[0].Event != storage.EventLineDegraded || !strings.Contains(w.sent[0].Body, "只有电信变差") {
		t.Fatalf("sent = %+v", w.sent)
	}
	w.run(28 * time.Minute)
	if len(w.open()) != 0 || len(w.sent) != 1 {
		t.Fatalf("not over: %+v %+v", w.open(), w.sent)
	}
	w.run(20 * time.Minute)
	if len(w.sent) != 2 || w.sent[1].Event != storage.EventLineRecovered || !strings.Contains(w.sent[1].Body, "30 分钟") {
		t.Fatalf("sent = %+v", w.sent)
	}
}

func TestWhoIsToBlame(t *testing.T) {
	lossy := func(l link) link { return link{l.rtt, 35} }
	dead := func(l link) link { return link{l.rtt, 100} }
	for name, c := range map[string]struct {
		bad    func(link) link
		groups []string
		title  string
		cause  string
	}{
		"all carriers":     {slower, carriers, "去国内的线路整体变差", "三家运营商一起变差"},
		"our own network":  {lossy, append([]string{GroupControl}, carriers...), "服务器自己的网络出了问题", "参照点"},
		"two carriers":     {slower, []string{"移动", "联通"}, "联通、移动的线路变差", "只有联通、移动变差"},
		"only losing":      {lossy, []string{"移动"}, "移动的线路变差", "丢包从平时的"},
		"no answer at all": {dead, []string{"联通"}, "联通的线路变差", "完全不通"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, breaking(0, time.Hour, c.bad, c.groups...))
			w.seed(time.Hour)
			w.run(12 * time.Minute)
			open := w.open()
			if len(open) != 1 || open[0].Title != c.title || !strings.Contains(open[0].Cause, c.cause) || len(w.sent) != 1 {
				t.Fatalf("open = %+v sent = %d", open, len(w.sent))
			}
		})
	}
}

// 电信先坏，移动和联通跟着坏：还是同一件事，变严重了再提醒一次。
func TestItSpreads(t *testing.T) {
	w := newWorld(t, func(at time.Time, x Target) link {
		d := at.Sub(now)
		if x.ISP == "电信" || (x.ISP != GroupControl && d >= 30*time.Minute) {
			if d >= 0 {
				return slower(usualLink(x))
			}
		}
		return usualLink(x)
	})
	w.seed(time.Hour)
	w.run(50 * time.Minute)
	open := w.open()
	if len(open) != 1 || open[0].Scope != "电信,联通,移动" || open[0].Severity != 2 || len(w.sent) != 2 {
		t.Fatalf("open = %+v sent = %+v", open, w.sent)
	}
}

// 时好时坏的线路不能来回响。
func TestFlappingIsQuiet(t *testing.T) {
	w := newWorld(t, func(at time.Time, x Target) link {
		if d := at.Sub(now); x.ISP == "移动" && d >= 0 && d < 4*time.Hour && int(d.Minutes())/12%2 == 0 {
			return slower(usualLink(x))
		}
		return usualLink(x)
	})
	w.seed(5 * time.Hour)
	w.run(5 * time.Hour)
	list, _ := w.s.Incidents(50)
	if len(list) != 1 || list[0].EndedMS == nil || len(w.sent) != 2 {
		t.Fatalf("incidents = %+v sent = %d", list, len(w.sent))
	}
}

// 一个目标坏了是那个目标的事；没攒够平时的数据就不下结论；采集器停了不算线路坏。
func TestNotALineProblem(t *testing.T) {
	w := newWorld(t, func(at time.Time, x Target) link {
		if at.Before(now) || (x.Name != "上海电信" && x.Name != "广东移动") {
			return usualLink(x)
		}
		return link{900, 60}
	})
	w.seed(time.Hour)
	w.run(40 * time.Minute)
	if len(w.open()) != 0 {
		t.Fatalf("one target is not a line: %+v", w.open())
	}
	w.now = w.now.Add(3 * time.Hour)
	w.s.Tick(context.Background())
	if len(w.open()) != 0 {
		t.Fatal("silence is not an outage")
	}

	w = newWorld(t, breaking(0, time.Hour, slower, "电信"))
	w.run(30 * time.Minute)
	if len(w.open()) != 0 {
		t.Fatal("judged without knowing what is usual")
	}
	p, err := w.s.Probes(24)
	if err != nil || len(p.Lines) != len(probeTargets) || p.Lines[0].Base != nil || len(p.Lines[0].Points) != 2 {
		t.Fatalf("probes = %+v %v", p, err)
	}
}

// 三天的真实起伏：每晚拥塞、随机丢包、偶尔一个窗口抽风，都是平时的样子，不该提醒。
func TestOrdinaryDaysAreQuiet(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	w := newWorld(t, nil)
	w.at = func(at time.Time, x Target) link {
		l := usualLink(x)
		if x.ISP == GroupControl {
			return l
		}
		if h := at.In(beijing); h.Hour() >= 19 { // 晚高峰：慢一倍，丢一成多，每晚不太一样
			p := math.Sin(float64(h.Hour()-19)*math.Pi/5+float64(h.Minute())*math.Pi/300) * (0.85 + 0.3*float64((h.Day()*7+len(x.Name))%10)/10)
			l.rtt *= 1 + p
			l.loss += 12 * p
		}
		if w.rng.Float64() < 0.03 {
			l.rtt, l.loss = l.rtt*3, 40
		}
		return l
	}
	start := now.Add(-2 * 24 * time.Hour)
	var all []Window
	for at := start; at.Before(now); at = at.Add(ProbeWindow) {
		if all = append(all, w.window(at)...); len(all) > 5000 {
			w.ingest(all)
			all = nil
		}
	}
	w.ingest(all)
	for end := now.Add(3 * 24 * time.Hour); w.now.Before(end); {
		w.now = w.now.Add(ProbeWindow)
		w.ingest(w.window(w.now.Add(-ProbeWindow)))
		if err := w.s.watch(context.Background(), w.now); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := w.s.Incidents(50); len(list) != 0 || len(w.sent) != 0 {
		t.Fatalf("%d false alarms: %+v", len(list), list[0])
	}
}

func hops(rtt ...float64) []Hop {
	out := []Hop{}
	for i, v := range rtt {
		h := Hop{TTL: i + 1, Sent: 20, Received: 20, RTT: v, IP: fmt.Sprintf("202.97.0.%d", i+1)}
		if v == 0 {
			h.Received, h.IP = 0, ""
		}
		out = append(out, h)
	}
	return out
}

func TestWhereTheRouteGoesBad(t *testing.T) {
	route := func(h []Hop) *Route {
		r := &Route{}
		for _, x := range h {
			r.Hops = append(r.Hops, RouteHop{Hop: x})
		}
		return r
	}
	normal := []*Route{route(hops(1, 2, 0, 150, 155, 160)), route(hops(1, 2, 3, 151, 156, 161))}
	if n := badFrom(normal, route(hops(1, 2, 0, 290, 295, 300))); n != 4 {
		t.Errorf("slow from %d", n)
	}
	if n := badFrom(normal, route(hops(1, 400, 0, 151, 156, 300))); n != 6 {
		t.Errorf("a slow router in the middle confused it: %d", n)
	}
	if n := badFrom(normal, route(hops(1, 2, 0, 151, 156, 161))); n != 0 {
		t.Errorf("nothing is wrong, got %d", n)
	}
	lossy := route(hops(1, 2, 3, 151, 156, 161))
	for i, got := range []int{20, 5, 20, 20, 12, 12} { // 第 2 跳只是懒得回
		lossy.Hops[i].Received = got
	}
	if n := badFrom(normal, lossy); n != 5 {
		t.Errorf("loses from %d", n)
	}
}

func TestIncidentSaysWhere(t *testing.T) {
	w := newWorld(t, breaking(0, time.Hour, slower, "电信"))
	w.seed(time.Hour)
	var traces []Trace
	for _, x := range probeTargets {
		traces = append(traces, Trace{Target: x.Addr, AtMS: now.Add(-time.Hour).UnixMilli(), Reason: TraceRoutine, Hops: hops(1, 2, 150, 160)},
			Trace{Target: x.Addr, AtMS: now.Add(5 * time.Minute).UnixMilli(), Reason: TraceDegraded, Hops: hops(1, 2, 280, 290)})
	}
	if _, err := w.s.Ingest(&Batch{Traces: traces}); err != nil {
		t.Fatal(err)
	}
	w.run(12 * time.Minute)
	open := w.open()
	if len(open) != 1 || !strings.Contains(open[0].Cause, "从第 3 跳（电信 163 骨干 202.97.0.3）开始变差") {
		t.Fatalf("open = %+v", open)
	}
	r, err := w.s.IncidentRoute(open[0].ID)
	if err != nil || r.Normal == nil || r.Degraded == nil || r.BadFrom != 3 {
		t.Fatalf("route = %+v %v", r, err)
	}
	if r, err := w.s.TargetRoute(probeTargets[0].Addr); err != nil || r.Normal == nil || r.Degraded == nil || r.BadFrom != 3 {
		t.Fatalf("target route = %+v %v", r, err)
	}
	if r, err := w.s.TargetRoute("9.9.9.9"); err != nil || r != nil {
		t.Fatal("unknown target")
	}
}

func TestBadProbesAreRefused(t *testing.T) {
	s, db := newTestService(t, &[]plaza.UsageRef{})
	at, addr := now.Add(-time.Hour).UnixMilli(), probeTargets[0].Addr
	for name, b := range map[string]Batch{
		"more back than sent": {Windows: []Window{{Target: addr, AtMS: at, Sent: 5, Received: 6}}},
		"misaligned":          {Windows: []Window{{Target: addr, AtMS: at + 1, Sent: 5}}},
		"no hops":             {Traces: []Trace{{Target: addr, AtMS: at, Reason: TraceRoutine}}},
		"odd reason":          {Traces: []Trace{{Target: addr, AtMS: at, Reason: "x", Hops: hops(1)}}},
	} {
		if _, err := s.Ingest(&b); err != ErrBadBatch {
			t.Errorf("%s: %v", name, err)
		}
	}
	good := Batch{Windows: []Window{{Target: addr, AtMS: at, Sent: 5, Received: 5, RTT: 9}, {Target: "9.9.9.9", AtMS: at, Sent: 1}}}
	for range 2 {
		p, err := s.Ingest(&good)
		if err != nil || len(p.Targets) != len(probeTargets) {
			t.Fatal(p, err)
		}
	}
	var n int64
	if db.Model(&storage.NetqWindow{}).Count(&n); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

// 真实用户：只和自己比，两个人以上都变慢才算。
func TestUsersGetSlower(t *testing.T) {
	ips := []string{"180.164.1.2", "110.185.3.4", "219.134.9.9"}
	build := func(slow int, entry, usualColo, nowColo string) *world {
		w := newWorld(t, func(_ time.Time, x Target) link { return usualLink(x) })
		id := 0
		add := func(ago time.Duration, ip, colo string, edge, tcp float64) {
			id++
			if entry == EntryDirect {
				colo, edge, tcp = "", 0, edge+tcp
			}
			ingest(t, w.s, sample(id, ago, entry, colo, ip, edge, tcp))
		}
		for i, ip := range ips {
			for k := range 24 {
				add(time.Duration(5+k)*time.Hour, ip, usualColo, 60+float64(i)*40, 150)
			}
			for k := range 4 {
				if i < slow {
					add(time.Duration(2+k)*time.Minute, ip, nowColo, 320, 150)
				} else {
					add(time.Duration(2+k)*time.Minute, ip, usualColo, 60+float64(i)*40, 150)
				}
			}
		}
		w.s.Tick(context.Background())
		return w
	}
	w := build(2, EntryCF, "LAX", "AMS")
	open := w.open()
	if len(open) != 1 || open[0].Kind != KindUsers || open[0].Users != 2 || open[0].Title != "电信用户被 Cloudflare 改接到阿姆斯特丹" || len(w.sent) != 1 {
		t.Fatalf("open = %+v", open)
	}
	w.now = now.Add(70 * time.Minute) // 都走了
	w.s.Tick(context.Background())
	if len(w.open()) != 0 {
		t.Fatal("still open with nobody there")
	}
	if open := build(3, EntryCF, "HKG", "HKG").open(); len(open) != 1 || open[0].Title != "电信经香港变慢" {
		t.Fatalf("open = %+v", open)
	}
	if open := build(2, EntryDirect, "", "").open(); len(open) != 1 || open[0].Title != "电信直连用户变慢" {
		t.Fatalf("open = %+v", open)
	}
	if open := build(1, EntryCF, "LAX", "AMS").open(); len(open) != 0 {
		t.Fatalf("one person is not a line: %+v", open)
	}
}
