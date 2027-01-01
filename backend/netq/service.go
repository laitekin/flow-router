package netq

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	keepRequests = 30 * 24 * time.Hour
	keepFullIP   = 7 * 24 * time.Hour
	matchWithin  = 5 * time.Second // 两边记的结束时间最多差这么多
	firstMatch   = 48 * time.Hour  // 刚启动时往回认领多久
	rematch      = 20 * time.Minute
	guessAfter   = 3 * time.Minute
)

// ErrBadBatch 上报的内容不对，重发也没用。
var ErrBadBatch = errors.New("netq: bad batch")

// usageFeed sub2api 的用量，用来认出请求是谁发的。
type usageFeed func(ctx context.Context, since time.Time) ([]plaza.UsageRef, error)

type Service struct {
	repo *storage.Netq
	feed usageFeed
	log  *slog.Logger
	now  func() time.Time

	mu      sync.Mutex
	matched bool // 最近 firstMatch 以内的都认领过一遍了
	cleaned time.Time

	notify   notifier
	planMu   sync.Mutex // 单独一把锁：上报不用等定时任务做完
	traceNow []string   // 正在变差、要马上追踪路由的目标
	bases    map[string]baseline
	basesAt  time.Time
	usual    map[userKey]usual
	usualAt  time.Time
}

func New(repo *storage.Netq, feed usageFeed, log *slog.Logger) *Service {
	return &Service{repo: repo, feed: feed, log: log, now: time.Now}
}

// Ingest 收下采集器的一批结果，告诉它接下来拨测谁。
func (s *Service) Ingest(b *Batch) (*Plan, error) {
	if err := s.ingest(b); err != nil {
		return nil, err
	}
	return s.plan(), nil
}

func (s *Service) ingest(b *Batch) error {
	now := s.now()
	rows := make([]storage.NetqRequest, 0, len(b.Samples))
	late := false
	for i := range b.Samples {
		x := &b.Samples[i]
		ip, err := netip.ParseAddr(x.IP)
		if err != nil || x.ID == "" || len(x.ID) > 32 || (x.Entry != EntryCF && x.Entry != EntryDirect) || len(x.Colo) > 8 || len(x.Country) > 2 {
			return ErrBadBatch
		}
		ip = ip.Unmap()
		at := time.UnixMilli(x.AtMS)
		if x.DurationMS < 0 || at.After(now.Add(time.Hour)) {
			return ErrBadBatch
		}
		if now.Sub(at) > keepRequests {
			continue
		}
		late = late || now.Sub(at) > rematch
		place := Locate(ip)
		if place.ISP == "" && x.Country == "CN" {
			place.ISP = "其他" // Cloudflare 说在大陆，库里没有
		}
		rows = append(rows, storage.NetqRequest{
			ID: x.ID, AtMS: x.AtMS, EndMS: x.AtMS + x.DurationMS, Status: x.Status, Aborted: x.Aborted, Bytes: x.Bytes, Entry: x.Entry, Colo: x.Colo, Country: x.Country,
			Province: place.Province, ISP: place.ISP, IP: ip.String(), EdgeRTT: sane(x.EdgeRTT), TCPRTT: sane(x.TCPRTT), TCPMinRTT: sane(x.TCPMinRTT), TCPJitter: sane(x.TCPJitter),
			Segments: max(0, x.Segments), Retrans: max(0, x.Retrans),
		})
	}
	if err := s.repo.Add(rows); err != nil {
		return err
	}
	if err := s.ingestProbes(b); err != nil {
		return err
	}
	if late {
		// 补来的旧请求，平时每分钟只看最近一小段，认领不到它们
		s.mu.Lock()
		s.matched = false
		s.mu.Unlock()
	}
	return s.repo.SeenCollector(&storage.NetqCollector{Host: trim(b.Host, 128), Version: trim(b.Version, 32), LastSeen: now.UnixMilli()})
}

func sane(v float64) float64 {
	if math.IsNaN(v) || v < 0 || v > 60_000 {
		return 0
	}
	return v
}

func trim(s string, n int) string { return s[:min(len(s), n)] }

// Tick 每分钟一次：认出请求是谁的，看线路有没有变差，顺便清理过期的。
func (s *Service) Tick(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.match(ctx); err != nil && !errors.Is(err, plaza.ErrNotConfigured) {
		s.log.Warn("netq: match users", "err", err)
	}
	if err := s.watch(ctx, s.now()); err != nil {
		s.log.Warn("netq: watch lines", "err", err)
	}
	if now := s.now(); now.Sub(s.cleaned) > time.Hour {
		if err := s.clean(now); err != nil {
			s.log.Warn("netq: clean up", "err", err)
			return
		}
		s.cleaned = now
	}
}

func (s *Service) match(ctx context.Context) error {
	back := rematch
	if !s.matched {
		back = firstMatch
	}
	from := s.now().Add(-back)
	rows, err := s.repo.Unmatched(from)
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		usage, err := s.feed(ctx, from.Add(-time.Minute))
		if err != nil {
			return err
		}
		timings, err := s.repo.GatewayTimings(from.Add(-time.Minute))
		if err != nil {
			return err
		}
		if err := s.repo.SaveMatches(matchUsers(rows, usage, timings, s.now())); err != nil {
			return err
		}
	}
	s.matched = true
	return nil
}

// matchUsers 把请求和 sub2api 的用量对上：IP 相同、几乎同时结束。返回认出来的。
func matchUsers(rows []storage.NetqRequest, usage []plaza.UsageRef, timings []storage.GatewayTiming, now time.Time) []storage.NetqRequest {
	type owner struct {
		id     int64
		email  string
		shared bool
	}
	byIP, owners := map[string][]*plaza.UsageRef{}, map[string]owner{}
	for i := range usage {
		u := &usage[i]
		ip, err := netip.ParseAddr(u.IP)
		if err != nil {
			continue
		}
		key := ip.Unmap().String()
		byIP[key] = append(byIP[key], u)
		if o, ok := owners[key]; ok && o.id != u.UserID {
			o.shared = true
			owners[key] = o
		} else if !ok {
			owners[key] = owner{id: u.UserID, email: u.Email}
		}
	}
	type pair struct {
		row  int
		ref  *plaza.UsageRef
		diff time.Duration
	}
	var pairs []pair
	for i := range rows {
		end := time.UnixMilli(rows[i].EndMS)
		for _, u := range byIP[rows[i].IP] {
			if d := end.Sub(u.EndedAt).Abs(); d <= matchWithin {
				pairs = append(pairs, pair{i, u, d})
			}
		}
	}
	// 时间最接近的先配，一条用量只配一个请求
	slices.SortStableFunc(pairs, func(a, b pair) int { return cmp.Compare(a.diff, b.diff) })
	taken, done := map[*plaza.UsageRef]bool{}, map[int]bool{}
	for _, p := range pairs {
		if taken[p.ref] || done[p.row] {
			continue
		}
		taken[p.ref], done[p.row] = true, true
		row := &rows[p.row]
		row.UserID, row.UserEmail, row.FirstToken = p.ref.UserID, p.ref.Email, p.ref.FirstTokenMS
		if row.FirstToken != nil {
			row.Upstream = upstreamTiming(p.ref, timings)
		}
	}
	out := []storage.NetqRequest{}
	for i := range rows {
		if !done[i] {
			// 用量可能晚一点才记上，先等等；等不到再按「这个 IP 只有一个人用」来认
			o, ok := owners[rows[i].IP]
			if !ok || o.shared || now.Sub(time.UnixMilli(rows[i].EndMS)) < guessAfter {
				continue
			}
			rows[i].UserID, rows[i].UserEmail = o.id, o.email
		}
		out = append(out, rows[i])
	}
	return out
}

// upstreamTiming 同一个请求在网关里的记录：输出 token 数一样、几乎同时结束。有两条都像就不认。
func upstreamTiming(u *plaza.UsageRef, timings []storage.GatewayTiming) *int64 {
	if u.OutputTokens == 0 {
		return nil
	}
	var found *int64
	for i := range timings {
		t := &timings[i]
		if t.OutputTokens != u.OutputTokens || t.EndedAt.Sub(u.EndedAt).Abs() > matchWithin || t.FirstTokenMS > *u.FirstTokenMS {
			continue
		}
		if found != nil {
			return nil
		}
		found = &t.FirstTokenMS
	}
	return found
}

// clean 完整 IP 只留几天，之后截到网段；再久就整条删掉。
func (s *Service) clean(now time.Time) error {
	if err := s.repo.DeleteBefore(now.Add(-keepRequests)); err != nil {
		return err
	}
	if err := s.repo.DeleteProbesBefore(now.Add(-keepWindows), now.Add(-keepTraces)); err != nil {
		return err
	}
	if err := s.repo.TrimChecks(now.Add(-keepChecks), now.Add(-keepFullIP), network); err != nil {
		return err
	}
	for {
		rows, err := s.repo.WithFullIP(now.Add(-keepFullIP), 500)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := s.repo.SetIP(r.ID, network(r.IP)); err != nil {
				return err
			}
		}
		if len(rows) < 500 {
			return nil
		}
	}
}

func network(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	bits := 24
	if a.Is6() {
		bits = 48
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return ""
	}
	return p.String()
}
