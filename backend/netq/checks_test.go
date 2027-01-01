package netq

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/bejix/upstream-ops/backend/storage"
)

const mobile = "117.136.5.5"

func checkService(t *testing.T) *Service {
	t.Helper()
	s, _ := newTestService(t, &[]plaza.UsageRef{})
	if _, err := s.SaveCheckSettings(storage.NetqCheckSettings{Enabled: true, MainURL: "https://api.example.com/", DirectURL: "https://Direct.example.com", PortalURL: "https://hub.example.com"}); err != nil {
		t.Fatal(err)
	}
	return s
}

func reach(ms float64) Reach {
	if ms == 0 {
		return Reach{Fails: 5}
	}
	return Reach{Cold: ms * 4, Warm: []float64{ms, ms + 2, ms - 2}}
}

func TestCheckSettings(t *testing.T) {
	s, _ := newTestService(t, &[]plaza.UsageRef{})
	if _, err := s.CheckPlan(); err != ErrCheckOff {
		t.Fatalf("on by default: %v", err)
	}
	for _, bad := range []string{"", "http://a.example.com", "https://a.example.com/path", "https://a.example.com'; rm -rf ~", "https://localhost", "https://u:p@a.example.com", "https://a.example.com?x=1", "https://$(id).example.com"} {
		if _, err := s.SaveCheckSettings(storage.NetqCheckSettings{Enabled: true, MainURL: bad, DirectURL: "https://d.example.com", PortalURL: "https://p.example.com"}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, err := s.SaveCheckSettings(storage.NetqCheckSettings{Enabled: true, MainURL: "https://a.example.com", DirectURL: "https://A.example.com", PortalURL: "https://p.example.com"}); err == nil {
		t.Error("comparing an entry with itself")
	}
	if p, err := checkService(t).CheckPlan(); err != nil || p.Main != "https://api.example.com" || p.Direct != "https://direct.example.com" || p.Path != "/health" {
		t.Fatalf("plan = %+v %v", p, err)
	}
}

func TestWhichEntryToUse(t *testing.T) {
	s := checkService(t)
	web := func(user int64, ip string, main, direct float64, times int) {
		t.Helper()
		for range times {
			if err := s.WebCheck(user, fmt.Sprintf("u%d@x", user), ip, "HKG", &CheckDetail{Main: reach(main), Direct: reach(direct)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	web(1, mobile, 330, 190, 9) // 测得勤，也只算一个人
	web(2, mobile, 320, 200, 3)
	web(3, shTelecom, 200, 195, 3)     // 差不多
	web(4, "110.185.3.4", 180, 0, 3)   // 直连不通
	web(5, "163.125.7.7", 300, 100, 2) // 次数不够
	web(6, "8.8.8.8", 300, 100, 3)     // 大陆以外
	out, err := s.Checks(14)
	if err != nil {
		t.Fatal(err)
	}
	picks := map[int64]string{}
	for _, p := range out.People {
		picks[p.UserID] = p.Pick
	}
	want := map[int64]string{1: PickDirect, 2: PickDirect, 3: PickSame, 4: PickMain, 5: PickUnsure}
	if fmt.Sprint(picks) != fmt.Sprint(want) {
		t.Errorf("people = %v", picks)
	}
	carriers := map[string]string{}
	for _, c := range out.Carriers {
		carriers[c.ISP] = c.Pick
	}
	// 电信两个人各说各的，联通只有一个人还测得少：都不下结论
	if fmt.Sprint(carriers) != fmt.Sprint(map[string]string{"移动": PickDirect, "电信": PickUnsure, "联通": PickUnsure}) {
		t.Errorf("carriers = %v", carriers)
	}
	if out.List[0].Place != "大陆以外" || out.List[len(out.List)-1].RouteName != "香港" {
		t.Errorf("list = %+v", out.List[0])
	}
	// 有时快有时慢的不推荐
	if v := verdict([]string{PickMain, PickDirect, PickDirect, PickMain}, 3); v != PickUnsure {
		t.Errorf("wavering = %s", v)
	}
}

func TestWebChecksAreLimited(t *testing.T) {
	s := checkService(t)
	d := &CheckDetail{Main: reach(300), Direct: reach(200)}
	for range checksPerDay {
		if err := s.WebCheck(1, "a@x", mobile, "HKG", d); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.WebCheck(1, "a@x", mobile, "HKG", d); err != ErrCheckMany {
		t.Fatalf("no limit: %v", err)
	}
	for name, bad := range map[string]*CheckDetail{"empty": {}, "too many": {Main: Reach{Warm: make([]float64, 21)}}, "negative": {Main: Reach{Fails: -1, Warm: []float64{1}}}} {
		if err := s.WebCheck(2, "b@x", mobile, "", bad); err != ErrBadCheck {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDiagnosticCommand(t *testing.T) {
	s := checkService(t)
	cmd, err := s.CheckCommand(7, "a@x")
	if err != nil || !codeRule.MatchString(cmd.Code) || cmd.Shell != "curl -fsSL https://hub.example.com/bff/line-check/run/"+cmd.Code+".sh | sh" || !strings.HasSuffix(cmd.Windows, cmd.Code+".ps1 | iex") {
		t.Fatalf("command = %+v %v", cmd, err)
	}
	for kind, must := range map[string]string{"sh": "DIRECT='https://direct.example.com'", "ps1": "'https://direct.example.com/health'"} {
		text, err := s.CheckScript(cmd.Code, kind)
		if err != nil || !strings.Contains(text, must) || !strings.Contains(text, cmd.Code) || strings.Contains(text, "{{") {
			t.Fatalf("%s = %v\n%s", kind, err, text)
		}
	}
	for _, bad := range []string{"", "AAAAAAAA", "'; id", strings.ToLower(cmd.Code)} {
		if _, err := s.CheckScript(bad, "sh"); err != ErrBadCode {
			t.Errorf("code %q: %v", bad, err)
		}
	}
	report := `os=Darwin
colo=HKG
main.try=0.010,0.060,0.120,0.450,200
direct.try=0.010,0.190,0.380,0.560,200
main.try=0.001,0.051,0.101,0.421,200
direct.try=0,0,0,0,000
main.ping=0,48.2
direct.ping=10,181.5
trace= 1  192.168.1.1  2.1 ms
trace=` + "\x1b[31m 2  * \n" + `nonsense
what=ever`
	say, err := s.CommandCheck(cmd.Code, mobile, report)
	if err != nil || say != "已收到，编号 "+cmd.Code+"。主入口 320 毫秒，直连入口 180 毫秒。" {
		t.Fatalf("say = %q %v", say, err)
	}
	out, _ := s.Checks(1)
	r := out.List[0]
	if r.Source != CheckCmd || r.Code != cmd.Code || r.Email != "a@x" || r.Detail.Direct.Fails != 1 || r.Detail.Steps["main"].Connect != 50 || r.Detail.Ping["direct"].Loss != 10 || len(r.Detail.Trace) != 2 || strings.ContainsRune(r.Detail.Trace[1], 0x1b) {
		t.Fatalf("row = %+v %+v", r, r.Detail)
	}
	for range codeRuns - 1 {
		if _, err := s.CommandCheck(cmd.Code, mobile, report); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CommandCheck(cmd.Code, mobile, report); err != ErrBadCode {
		t.Fatalf("no end of runs: %v", err)
	}
	s.now = func() time.Time { return now.Add(25 * time.Hour) }
	if _, err := s.CheckScript(cmd.Code, "sh"); err != ErrBadCode {
		t.Fatalf("never expires: %v", err)
	}
}

func TestProxiedChecksDoNotCount(t *testing.T) {
	s := checkService(t)
	for range 3 {
		cmd, _ := s.CheckCommand(7, "a@x")
		if _, err := s.CommandCheck(cmd.Code, mobile, "proxy=1\nmain.try=0,0.1,0.2,0.3,200\ndirect.try=0,0.1,0.2,0.9,200"); err != nil {
			t.Fatal(err)
		}
	}
	if out, _ := s.Checks(1); len(out.People) != 0 || len(out.List) != 3 || !out.List[0].Detail.Proxy {
		t.Fatalf("out = %+v", out)
	}
}

func TestOldChecksAreTrimmed(t *testing.T) {
	s := checkService(t)
	d := &CheckDetail{Main: reach(300), Direct: reach(200)}
	_ = s.WebCheck(1, "a@x", mobile, "HKG", d)
	if err := s.clean(now.Add(8 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rows, _ := s.repo.ChecksSince(time.Time{}, 9); len(rows) != 1 || rows[0].IP != "117.136.5.0/24" {
		t.Fatalf("rows = %+v", rows)
	}
	_ = s.clean(now.Add(91 * 24 * time.Hour))
	if rows, _ := s.repo.ChecksSince(time.Time{}, 9); len(rows) != 0 {
		t.Fatal("kept for ever")
	}
}
