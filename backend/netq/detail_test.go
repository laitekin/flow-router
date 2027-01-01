package netq

import (
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestDetailNarrowsDownToRequests(t *testing.T) {
	s, db := newTestService(t, &[]plaza.UsageRef{})
	id := 0
	add := func(n int, ago time.Duration, colo, ip string, edge float64) {
		for i := range n {
			id++
			ingest(t, s, sample(id, ago+time.Duration(i)*time.Second, EntryCF, colo, ip, edge+float64(i), 150))
		}
	}
	add(60, 2*time.Hour, "AMS", shTelecom, 240)
	add(5, 5*time.Hour, "HKG", shTelecom, 50)
	add(6, 2*time.Hour, "AMS", "110.185.3.4", 300)
	add(4, 2*time.Hour, "SEA", "117.136.5.5", 180) // 移动
	db.Model(&storage.NetqRequest{}).Where("ip = ?", shTelecom).Updates(map[string]any{"user_id": 7, "user_email": "a@x"})

	get := func(p Pick) *Detail {
		t.Helper()
		d, err := s.Detail(24, p)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := get(Pick{}); d.Requests != 75 || len(d.List) != detailRequests || d.List[0].At < d.List[1].At {
		t.Fatalf("all = %+v", d.Stat)
	}
	d := get(Pick{ISP: "电信", Route: "AMS", Slowest: true})
	if d.Requests != 66 || d.Level != LevelPoor || len(d.Users) != 2 || d.List[0].RTT != 455 || d.List[0].IP != "110.185.3.4" || d.List[0].RouteName != "阿姆斯特丹" || d.List[0].Place != "四川电信" {
		t.Fatalf("line = %+v %+v", d.Stat, d.List[0])
	}
	if d := get(Pick{Person: "7"}); d.Requests != 65 || len(d.Users) != 1 || d.List[0].Email != "a@x" {
		t.Fatalf("user = %+v", d.Stat)
	}
	if d := get(Pick{Person: "110.185.3.4"}); d.Requests != 6 {
		t.Fatalf("unknown user = %+v", d.Stat)
	}
	hour := now.Add(-5 * time.Hour).Truncate(time.Hour)
	if d := get(Pick{ISP: "电信", At: hour.UnixMilli()}); d.Requests == 0 || d.Requests > 5 {
		t.Fatalf("hour = %+v", d.Stat)
	}
	if d := get(Pick{ISP: "铁通"}); d.Requests != 0 || d.List == nil || d.Users == nil || d.Level != LevelUnknown {
		t.Fatalf("nothing = %+v", d)
	}
	o, err := s.Overview(24)
	if err != nil || len(o.Carriers) != 2 || o.Carriers[0].ISP != "电信" || o.Carriers[0].Users != 2 || o.Carriers[0].Requests != 71 || o.Carriers[1].Requests != 4 {
		t.Fatalf("carriers = %+v %v", o.Carriers, err)
	}
}
