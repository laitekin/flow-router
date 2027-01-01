package collect

import (
	"net/netip"
	"slices"
	"time"

	"github.com/bejix/upstream-ops/backend/netq"
)

// point 某一刻一条连接的状态。segs 和 retrans 是从连接建立起的累计。
type point struct {
	at               time.Time
	rtt, jitter, min float64 // 毫秒
	segs, retrans    int64
}

type socket struct {
	peer   netip.AddrPort
	cookie uint64 // 内核给每条连接的编号，端口被重用时会变
	point  point
}

const (
	keepPoints = time.Hour        // 很长的请求也只看最近一小时
	keepClosed = 10 * time.Minute // 连接关掉后，日志可能晚一点才到
	nearby     = time.Minute      // 很短的请求可能没采到，用同一条连接一分钟内的
)

type conn struct {
	cookie uint64
	points []point
}

type connTable map[netip.AddrPort]*conn

func (t connTable) add(at time.Time, sockets []socket) {
	for _, s := range sockets {
		c := t[s.peer]
		if c == nil || c.cookie != s.cookie {
			c = &conn{cookie: s.cookie}
			t[s.peer] = c
		}
		s.point.at = at
		if i := slices.IndexFunc(c.points, func(p point) bool { return at.Sub(p.at) <= keepPoints }); i > 0 {
			c.points = slices.Delete(c.points, 0, i)
		}
		c.points = append(c.points, s.point)
	}
	for peer, c := range t {
		if at.Sub(c.points[len(c.points)-1].at) > keepClosed {
			delete(t, peer)
		}
	}
}

// fill 把请求期间连接的情况写进 s。没采到就留空。
func (t connTable) fill(peer netip.AddrPort, s *netq.Sample) {
	c := t[peer]
	if c == nil {
		return
	}
	start := time.UnixMilli(s.AtMS)
	end := start.Add(time.Duration(s.DurationMS) * time.Millisecond)
	var during []point
	var before *point
	for i := range c.points {
		p := &c.points[i]
		switch {
		case p.at.Before(start):
			before = p
		case !p.at.After(end.Add(2 * time.Second)):
			during = append(during, *p)
		}
	}
	if len(during) == 0 {
		if before == nil || start.Sub(before.at) > nearby {
			return
		}
		during = []point{*before}
	}
	rtts, jitters := make([]float64, len(during)), make([]float64, len(during))
	for i, p := range during {
		rtts[i], jitters[i] = p.rtt, p.jitter
	}
	last := during[len(during)-1]
	s.TCPRTT, s.TCPJitter, s.TCPMinRTT = median(rtts), median(jitters), last.min
	if before == nil {
		before = &during[0]
		// 请求刚开始连接就出现了，是为它新建的，从零算起
		if c.points[0].at.Sub(start) < 5*time.Second {
			before = &point{}
		}
	}
	s.Segments, s.Retrans = last.segs-before.segs, last.retrans-before.retrans
}

func median(v []float64) float64 {
	slices.Sort(v)
	return v[len(v)/2]
}
