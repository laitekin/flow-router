package collect

import (
	"context"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/netq"
)

const (
	probeEvery   = 30 * time.Second
	probePackets = 5
	probeGap     = 200 * time.Millisecond
	probeWait    = 2 * time.Second
	// 各目标错开发，不挤在同一瞬间
	stagger = 150 * time.Millisecond

	traceEvery   = 2 * time.Hour
	traceAgain   = 10 * time.Minute // 线路变差时，同一个目标多久再追踪一次
	traceMaxTTL  = 30
	tracePackets = 5
	traceCareful = 20 // 变差时多发一些，才看得出从哪一跳开始丢包
	traceGap     = 300 * time.Millisecond
)

// prober 按服务端给的计划拨测和追踪路由。自己一个协程，慢了也不耽误读日志。
type prober struct {
	log  *slog.Logger
	ping func(ctx context.Context, addr netip.Addr, ttl, count int, gap, wait time.Duration) ([]echo, error)

	mu      sync.Mutex
	plan    netq.Plan
	windows []netq.Window
	traces  []netq.Trace

	open    map[string]*tally // 还没结束的窗口
	traced  map[string]time.Time
	routine map[string]time.Time
	lastErr string
}

type tally struct {
	at   int64
	sent int
	rtts []float64
}

func newProber(log *slog.Logger) *prober {
	return &prober{log: log, ping: ping, open: map[string]*tally{}, traced: map[string]time.Time{}, routine: map[string]time.Time{}}
}

func (p *prober) setPlan(plan netq.Plan) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.plan = plan
}

// take 取走已经有结果的。
func (p *prober) take() ([]netq.Window, []netq.Trace) {
	p.mu.Lock()
	defer p.mu.Unlock()
	w, t := p.windows, p.traces
	p.windows, p.traces = nil, nil
	return w, t
}

func (p *prober) run(ctx context.Context) {
	for {
		now := time.Now()
		select {
		case <-ctx.Done():
			return
		case <-time.After(now.Truncate(probeEvery).Add(probeEvery).Sub(now)):
		}
		p.round(ctx, time.Now())
	}
}

// round 拨测一轮；上一个窗口结束了就交出去，该追踪的追踪一下。
func (p *prober) round(ctx context.Context, now time.Time) {
	p.mu.Lock()
	plan := p.plan
	p.mu.Unlock()
	at := now.Truncate(netq.ProbeWindow).UnixMilli()
	p.finish(at)

	var wg sync.WaitGroup
	results := make([][]echo, len(plan.Targets))
	for i, t := range plan.Targets {
		addr, err := netip.ParseAddr(t.Addr)
		if err != nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sleep(ctx, time.Duration(i)*stagger)
			echoes, err := p.ping(ctx, addr, 0, probePackets, probeGap, probeWait)
			if err != nil {
				p.warn(err)
				return
			}
			results[i] = echoes
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	for i, t := range plan.Targets {
		if results[i] == nil {
			continue // 没发出去，不能算对方丢包
		}
		w := p.open[t.Addr]
		if w == nil {
			w = &tally{at: at}
			p.open[t.Addr] = w
		}
		w.sent += len(results[i])
		for _, e := range results[i] {
			if e.arrived {
				w.rtts = append(w.rtts, float64(e.rtt.Microseconds())/1000)
			}
		}
	}
	p.trace(ctx, plan, now)
}

func (p *prober) warn(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := err.Error(); s != p.lastErr {
		p.lastErr = s
		p.log.Warn("ping failed", "err", err)
	}
}

func (p *prober) finish(current int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for target, w := range p.open {
		if w.at == current {
			continue
		}
		out := netq.Window{Target: target, AtMS: w.at, Sent: w.sent, Received: len(w.rtts)}
		if len(w.rtts) > 0 {
			out.RTT, out.Max = median(w.rtts), slices.Max(w.rtts)
		}
		p.windows = append(p.windows, out)
		delete(p.open, target)
	}
}

// trace 线路变差时服务端会点名；平时每两小时每个目标留一份，一轮最多做一个，免得扎堆。
func (p *prober) trace(ctx context.Context, plan netq.Plan, now time.Time) {
	known := map[string]bool{}
	for _, t := range plan.Targets {
		known[t.Addr] = true
	}
	for _, target := range plan.TraceNow {
		if known[target] && now.Sub(p.traced[target]) >= traceAgain {
			p.traced[target] = now
			p.traceOne(ctx, target, netq.TraceDegraded, now)
			return // 一轮只做一个，不耽误下一轮拨测
		}
	}
	if len(plan.TraceNow) > 0 {
		return // 正在变差，这时候的路由不能当平时的
	}
	for _, t := range plan.Targets {
		if now.Sub(p.routine[t.Addr]) >= traceEvery {
			p.routine[t.Addr] = now
			p.traceOne(ctx, t.Addr, netq.TraceRoutine, now)
			return
		}
	}
}

func (p *prober) traceOne(ctx context.Context, target, reason string, now time.Time) {
	addr, err := netip.ParseAddr(target)
	if err != nil {
		return
	}
	packets := tracePackets
	if reason == netq.TraceDegraded {
		packets = traceCareful
	}
	hops, err := p.route(ctx, addr, packets)
	if err != nil {
		p.warn(err)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.traces = append(p.traces, netq.Trace{Target: target, AtMS: now.UnixMilli(), Reason: reason, Hops: hops})
}

// route 各种跳数同时发，几秒就能看完整条路。
func (p *prober) route(ctx context.Context, addr netip.Addr, packets int) ([]netq.Hop, error) {
	all, errs := make([][]echo, traceMaxTTL), make([]error, traceMaxTTL)
	var wg sync.WaitGroup
	for i := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sleep(ctx, time.Duration(i)*20*time.Millisecond)
			all[i], errs[i] = p.ping(ctx, addr, i+1, packets, traceGap, probeWait)
		}()
	}
	wg.Wait()
	hops := []netq.Hop{}
	for i, echoes := range all {
		if errs[i] != nil {
			return nil, errs[i]
		}
		hop, arrived := summarizeHop(i+1, echoes)
		hops = append(hops, hop)
		if arrived {
			return hops, nil
		}
	}
	// 没走到目标：后面一直没人回的都去掉，只留一个表示断在这里
	for len(hops) > 1 && hops[len(hops)-1].IP == "" && hops[len(hops)-2].IP == "" {
		hops = hops[:len(hops)-1]
	}
	return hops, nil
}

// summarizeHop 同一跳可能有几台路由器轮流回，取回得最多的那台的地址。
func summarizeHop(ttl int, echoes []echo) (hop netq.Hop, arrived bool) {
	hop = netq.Hop{TTL: ttl, Sent: len(echoes)}
	votes := map[netip.Addr]int{}
	var rtts []float64
	for _, e := range echoes {
		if !e.from.IsValid() {
			continue
		}
		arrived = arrived || e.arrived
		votes[e.from]++
		rtts = append(rtts, float64(e.rtt.Microseconds())/1000)
		if best, err := netip.ParseAddr(hop.IP); err != nil || votes[e.from] > votes[best] {
			hop.IP = e.from.String()
		}
	}
	hop.Received = len(rtts)
	if len(rtts) > 0 {
		hop.RTT = median(rtts)
	}
	return hop, arrived
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
