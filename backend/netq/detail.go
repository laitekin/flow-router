package netq

import (
	"cmp"
	"slices"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

const detailRequests = 50

// Pick 往下看哪一部分。空的表示不限。
type Pick struct {
	ISP, Route string
	Person     string // 认得出的用户是编号，认不出的是 IP
	At         int64  // 某个整点开始的一小时，毫秒
	Slowest    bool   // 请求按慢的排；否则新的在前
}

// Request 页面上的一次请求。
type Request struct {
	At         int64   `json:"at"`
	DurationMS int64   `json:"duration"`
	Status     int     `json:"status"`
	Aborted    bool    `json:"aborted"`
	UserID     int64   `json:"user_id"`
	Email      string  `json:"email"`
	IP         string  `json:"ip"`
	Place      string  `json:"place"`
	RouteName  string  `json:"route_name"`
	RTT        float64 `json:"rtt"` // 整段往返；缺一段就是 0
	Edge       float64 `json:"edge"`
	Origin     float64 `json:"origin"`
	LossPct    float64 `json:"loss_pct"`
	FirstToken *int64  `json:"first_token"`
	Upstream   *int64  `json:"upstream"`
}

// Detail 一条线路、一个用户或一个小时里的情况，直到具体的请求。
type Detail struct {
	Stat
	Segments Segments   `json:"segments"`
	Users    []UserLine `json:"users"`
	List     []Request  `json:"list"`
}

func (s *Service) Detail(hours int, p Pick) (*Detail, error) {
	now := s.now()
	from := now.Add(-time.Duration(hours) * time.Hour)
	all, err := s.repo.Since(from)
	if err != nil {
		return nil, err
	}
	rows := slices.DeleteFunc(mainland(all), func(r *storage.NetqRequest) bool {
		return (p.ISP != "" && r.ISP != p.ISP) || (p.Route != "" && routeOf(r) != p.Route) || (p.Person != "" && person(r) != p.Person) ||
			(p.At > 0 && (r.AtMS < p.At || r.AtMS >= p.At+time.Hour.Milliseconds()))
	})
	d := &Detail{Stat: summarize(rows), Segments: segmentsOf(rows), Users: userLines(rows), List: []Request{}}
	if p.At > 0 {
		d.Stat = summarizeWith(rows, enoughPerHour)
	}
	slices.SortStableFunc(rows, func(a, b *storage.NetqRequest) int {
		if p.Slowest {
			return cmp.Or(cmp.Compare(totalRTT(b), totalRTT(a)), cmp.Compare(b.AtMS, a.AtMS))
		}
		return cmp.Compare(b.AtMS, a.AtMS)
	})
	for _, r := range rows[:min(detailRequests, len(rows))] {
		x := Request{At: r.AtMS, DurationMS: r.EndMS - r.AtMS, Status: r.Status, Aborted: r.Aborted, UserID: r.UserID, Email: r.UserEmail, IP: r.IP, Place: r.Province + r.ISP,
			RouteName: routeName(routeOf(r)), RTT: round(totalRTT(r), 0), Edge: round(r.EdgeRTT, 0), Origin: round(r.TCPRTT, 0), FirstToken: r.FirstToken, Upstream: r.Upstream}
		if r.Segments > 0 {
			x.LossPct = round(float64(r.Retrans)/float64(r.Segments)*100, 1)
		}
		d.List = append(d.List, x)
	}
	return d, nil
}

// Carrier 一家运营商合起来的情况。
type Carrier struct {
	ISP      string   `json:"isp"`
	Users    int      `json:"users"`
	Segments Segments `json:"segments"`
	Stat
}

func carriersOf(rows []*storage.NetqRequest) []Carrier {
	out := []Carrier{}
	for isp, group := range groupBy(rows, func(r *storage.NetqRequest) string { return r.ISP }) {
		out = append(out, Carrier{ISP: isp, Users: len(groupBy(group, person)), Segments: segmentsOf(group), Stat: summarize(group)})
	}
	slices.SortFunc(out, func(a, b Carrier) int { return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.ISP, b.ISP)) })
	return out
}
