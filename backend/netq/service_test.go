package netq

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

var now = time.Date(2027, 1, 1, 14, 0, 0, 0, time.UTC) // 北京时间 22 点

const (
	shTelecom = "180.164.1.2"
	shOther   = "202.96.209.133"
)

func newTestService(t *testing.T, usage *[]plaza.UsageRef) (*Service, *gorm.DB) {
	t.Helper()
	db, cleanup, err := storage.OpenTestDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	s := New(storage.NewNetq(db), func(context.Context, time.Time) ([]plaza.UsageRef, error) { return *usage, nil }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return now }
	return s, db
}

func sample(id int, ago time.Duration, entry, colo, ip string, edge, tcp float64) Sample {
	return Sample{ID: fmt.Sprintf("s%d", id), AtMS: now.Add(-ago).UnixMilli(), DurationMS: 2000, Status: 200, Entry: entry, Colo: colo, IP: ip, EdgeRTT: edge, TCPRTT: tcp, Segments: 200}
}

func ingest(t *testing.T, s *Service, list ...Sample) {
	t.Helper()
	if _, err := s.Ingest(&Batch{Version: "v", Host: "h", Samples: list}); err != nil {
		t.Fatal(err)
	}
}

func TestIngest(t *testing.T) {
	s, db := newTestService(t, &[]plaza.UsageRef{})
	a := sample(1, time.Hour, EntryCF, "AMS", "::ffff:"+shTelecom, 230, 150)
	foreign := sample(2, time.Hour, EntryDirect, "", "8.8.8.8", 0, 30)
	unlisted := sample(3, time.Hour, EntryCF, "HKG", "8.8.4.4", 50, 150)
	unlisted.Country = "CN"
	ingest(t, s, a, foreign, unlisted, sample(4, 40*24*time.Hour, EntryDirect, "", shTelecom, 0, 1))
	ingest(t, s, a) // 重发
	var rows []storage.NetqRequest
	if err := db.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Province != "上海" || rows[0].ISP != "电信" || rows[0].IP != shTelecom || rows[0].EndMS != a.AtMS+2000 || rows[1].ISP != "" || rows[2].ISP != "其他" {
		t.Fatalf("rows = %+v", rows)
	}
	for name, bad := range map[string]func(*Sample){
		"ip": func(s *Sample) { s.IP = "x" }, "id": func(s *Sample) { s.ID = "" }, "entry": func(s *Sample) { s.Entry = "?" },
		"future": func(s *Sample) { s.AtMS = now.Add(48 * time.Hour).UnixMilli() }, "duration": func(s *Sample) { s.DurationMS = -1 },
	} {
		x := sample(9, time.Hour, EntryCF, "AMS", shTelecom, 1, 1)
		bad(&x)
		if _, err := s.Ingest(&Batch{Samples: []Sample{x}}); err != ErrBadBatch {
			t.Errorf("%s was accepted", name)
		}
	}
	o, err := s.Overview(24)
	if err != nil || len(o.Collectors) != 1 || o.Collectors[0].LastSeen != now.UnixMilli() || o.All.Requests != 2 {
		t.Fatalf("overview = %+v err = %v", o, err)
	}
}

func ms(v int64) *int64 { return &v }

func TestMatchUsers(t *testing.T) {
	end := func(ago time.Duration) time.Time { return now.Add(-ago) }
	usage := []plaza.UsageRef{
		{UserID: 1, Email: "a@x", IP: shTelecom, EndedAt: end(10*time.Minute - time.Second), OutputTokens: 77, FirstTokenMS: ms(3000)},
		{UserID: 2, Email: "b@x", IP: shOther, EndedAt: end(9 * time.Minute), OutputTokens: 5, FirstTokenMS: ms(900)},
		{UserID: 3, Email: "c@x", IP: "1.0.8.1", EndedAt: end(9 * time.Minute)},
		{UserID: 4, Email: "d@x", IP: "1.0.8.1", EndedAt: end(8 * time.Minute)},
	}
	s, db := newTestService(t, &usage)
	if err := db.Create(&storage.GatewayUsageLog{RequestID: "r", RequestedModel: "m", Success: true, OutputTokens: 77, FirstTokenMS: ms(2600), CreatedAt: end(10 * time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	at := func(id int, ended time.Duration, ip string) Sample {
		return sample(id, ended+2*time.Second, EntryDirect, "", ip, 0, 160)
	}
	ingest(t, s,
		at(1, 10*time.Minute, shTelecom), at(2, 10*time.Minute+3*time.Second, shTelecom), // 同一 IP 两个请求，只有近的那个是用量那条
		at(3, 30*time.Second, shTelecom), // 刚结束，用量可能还没到
		at(4, 9*time.Minute, shOther),
		at(5, 30*time.Minute, "1.0.8.1"), // 这个 IP 有两个人用，不能猜
	)
	s.Tick(context.Background())
	got := map[string]storage.NetqRequest{}
	var rows []storage.NetqRequest
	db.Find(&rows)
	for _, r := range rows {
		got[r.ID] = r
	}
	if r := got["s1"]; r.UserID != 1 || r.UserEmail != "a@x" || *r.FirstToken != 3000 || r.Upstream == nil || *r.Upstream != 2600 {
		t.Fatalf("s1 = %+v", r)
	}
	if r := got["s2"]; r.UserID != 1 || r.FirstToken != nil {
		t.Fatalf("s2 took someone else's timing: %+v", r)
	}
	if got["s3"].UserID != 0 || got["s5"].UserID != 0 {
		t.Fatalf("guessed too early or for a shared address: %+v %+v", got["s3"], got["s5"])
	}
	if r := got["s4"]; r.UserID != 2 || r.Upstream != nil {
		t.Fatalf("s4 = %+v", r)
	}
}

// 采集器第一次装上时，历史请求比第一次认领来得晚。
func TestBackfilledRequestsAreMatchedToo(t *testing.T) {
	ended := now.Add(-30 * time.Hour)
	usage := []plaza.UsageRef{{UserID: 1, Email: "a@x", IP: shTelecom, EndedAt: ended, OutputTokens: 7, FirstTokenMS: ms(900)}}
	s, db := newTestService(t, &usage)
	s.Tick(context.Background())
	ingest(t, s, sample(1, 30*time.Hour+2*time.Second, EntryCF, "AMS", shTelecom, 0, 0))
	s.Tick(context.Background())
	var r storage.NetqRequest
	db.First(&r)
	if r.UserID != 1 || r.FirstToken == nil {
		t.Fatalf("row = %+v", r)
	}
}

func TestOldDataIsTrimmed(t *testing.T) {
	s, db := newTestService(t, &[]plaza.UsageRef{})
	day := 24 * time.Hour
	ingest(t, s, sample(1, 2*day, EntryDirect, "", shTelecom, 0, 1), sample(2, 8*day, EntryDirect, "", shTelecom, 0, 1), sample(3, 8*day, EntryDirect, "", "240e:382:1:2::3", 0, 1), sample(4, 29*day, EntryDirect, "", shTelecom, 0, 1))
	s.now = func() time.Time { return now.Add(2 * day) }
	s.Tick(context.Background())
	var rows []storage.NetqRequest
	db.Order("id").Find(&rows)
	if len(rows) != 3 || rows[0].IP != shTelecom || rows[1].IP != "180.164.1.0/24" || rows[2].IP != "240e:382:1::/48" {
		t.Fatalf("rows = %+v", rows)
	}
}

// 照线上真实情况：电信经 Cloudflare 绕阿姆斯特丹，直连只要一百六十毫秒。
func detour(t *testing.T, s *Service) {
	t.Helper()
	list := []Sample{}
	for i := range 30 {
		ago := time.Duration(i) * time.Minute
		slow := sample(100+i, ago, EntryCF, "AMS", shTelecom, 240+float64(i%3), 150)
		slow.Aborted = i%10 == 0
		list = append(list, slow, sample(200+i, ago, EntryDirect, "", shOther, 0, 160+float64(i%3)), sample(300+i, ago, EntryCF, "LAX", "8.8.8.8", 20, 2))
	}
	ingest(t, s, append(list, sample(400, time.Hour, EntryCF, "HKG", "211.136.192.6", 60, 150))...)
}

func TestOverviewFindsTheDetour(t *testing.T) {
	s, _ := newTestService(t, &[]plaza.UsageRef{})
	if o, err := s.Overview(24); err != nil || !strings.Contains(o.Verdict, "没有国内用户") || o.Level != LevelUnknown {
		t.Fatalf("empty = %+v err = %v", o, err)
	}
	detour(t, s)
	o, err := s.Overview(24)
	if err != nil {
		t.Fatal(err)
	}
	if want := "电信走阿姆斯特丹很慢：往返 391 毫秒，影响 1 个用户。同是电信，走直连入口只要 161 毫秒。"; o.Verdict != want || o.Level != LevelPoor {
		t.Fatalf("verdict = %q level = %s", o.Verdict, o.Level)
	}
	if len(o.Lines) != 3 || o.All.Requests != 61 || len(o.Hours["电信"]) == 0 {
		t.Fatalf("foreign users must not count: %+v", o.Lines)
	}
	for _, l := range o.Lines {
		if l.Route == "HKG" && l.Level != LevelUnknown {
			t.Fatalf("one sample is no verdict: %+v", l)
		}
		if l.Route == "AMS" && (l.AbortPct != 10 || l.Edge != 241 || l.Origin != 150) {
			t.Fatalf("AMS = %+v", l)
		}
	}
}

func TestMissingEdgeTimingIsSaidNotGuessed(t *testing.T) {
	s, _ := newTestService(t, &[]plaza.UsageRef{})
	for i := range 30 {
		ingest(t, s, sample(i, time.Minute, EntryCF, "AMS", shTelecom, 0, 150))
	}
	o, err := s.Overview(24)
	if err != nil || o.Level != LevelUnknown || o.Lines[0].P50 != 0 || o.Lines[0].Origin != 150 || len(o.Notes) != 1 {
		t.Fatalf("overview = %+v err = %v", o, err)
	}
}

func TestLossDecidesToo(t *testing.T) {
	rows := []*storage.NetqRequest{}
	for range 30 {
		rows = append(rows, &storage.NetqRequest{Entry: EntryDirect, TCPRTT: 160, Segments: 100, Retrans: 5})
	}
	if s := summarize(rows); s.LossPct != 5 || s.Level != LevelPoor {
		t.Fatalf("stat = %+v", s)
	}
	for _, r := range rows {
		r.Segments, r.Retrans = 10, 1
	}
	if s := summarize(rows); s.Level != LevelGood {
		t.Fatalf("too few packets to judge loss: %+v", s)
	}
}

func TestTimelineComparesEveningWithDawn(t *testing.T) {
	s, _ := newTestService(t, &[]plaza.UsageRef{})
	list := []Sample{}
	for i := range 25 {
		list = append(list,
			sample(i, time.Duration(i)*time.Minute+time.Hour, EntryDirect, "", shTelecom, 0, 300),        // 北京时间 20 点多
			sample(100+i, time.Duration(i)*time.Minute+16*time.Hour, EntryDirect, "", shTelecom, 0, 150), // 5 点多
			sample(200+i, time.Duration(i)*time.Minute+time.Hour, EntryCF, "HKG", "211.136.192.6", 40, 150))
	}
	ingest(t, s, list...)
	tl, err := s.Timeline(7, Filter{ISP: "电信"})
	if err != nil || tl.Peak != 2 || tl.Evening.P50 != 300 || tl.Dawn.P50 != 150 {
		t.Fatalf("timeline = %+v err = %v", tl, err)
	}
	if len(tl.Options["isp"]) != 2 || len(tl.Options["route"]) != 2 {
		t.Fatalf("options = %+v", tl.Options)
	}
	n := 0
	for _, h := range tl.Hours {
		n += h.Requests
	}
	if n != 50 {
		t.Fatalf("filter let others in: %d", n)
	}
}

func TestUsersShowWhoIsSlowAndWhy(t *testing.T) {
	s, db := newTestService(t, &[]plaza.UsageRef{})
	detour(t, s)
	db.Model(&storage.NetqRequest{}).Where("ip = ?", shOther).Updates(map[string]any{"user_id": 5, "user_email": "e@x", "first_token": 9500, "upstream": 9000})
	list, err := s.Users(24)
	if err != nil || len(list) != 3 {
		t.Fatalf("users = %+v err = %v", list, err)
	}
	// 刚来的请求还没认领，不能多算一个人
	db.Model(&storage.NetqRequest{}).Where("id = ?", "s200").Updates(map[string]any{"user_id": 0, "user_email": ""})
	if again, _ := s.Users(24); len(again) != 3 || again[1].Requests != 30 {
		t.Fatalf("one person counted twice: %+v", again)
	}
	if list[0].Blame != BlameLine || list[0].Places[0] != "上海电信" || list[0].Routes[0] != "阿姆斯特丹" {
		t.Fatalf("first = %+v", list[0])
	}
	if u := list[1]; u.Email != "e@x" || u.Blame != BlameUpstream || u.Segments.Site != 500 || u.Segments.Upstream != 9000 {
		t.Fatalf("second = %+v", u)
	}
	if list[2].Blame != BlameUnknown {
		t.Fatalf("third = %+v", list[2])
	}
}
