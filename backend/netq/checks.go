package netq

import (
	"bytes"
	"cmp"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

// 从用户那边往外测。网页自动测的叫 web，用户跑诊断命令测的叫 cmd。
const (
	CheckWeb = "web"
	CheckCmd = "cmd"

	keepChecks   = 90 * 24 * time.Hour
	codeFor      = 24 * time.Hour
	codeRuns     = 5  // 一条命令最多跑几次
	codesPerDay  = 10 // 一个人一天最多几条
	checksPerDay = 20
	checkRounds  = 5

	// 两个入口差得够多、够稳才推荐：差 30 毫秒以上，而且占慢的那个 15% 以上
	betterBy    = 30.0
	betterRatio = 0.15
	agree       = 0.7 // 七成以上都指向同一个
	personNeeds = 3   // 一个人至少测过几次
	groupNeeds  = 2   // 一家运营商至少几个人
)

var (
	ErrCheckOff  = errors.New("测速还没有开启")
	ErrCheckMany = errors.New("今天测得够多了，明天再来")
	ErrBadCode   = errors.New("这条命令不存在或已经过期，请重新要一条")
	ErrBadCheck  = errors.New("测速结果的格式不对")
)

// CheckInputError 设置填得不对。
type CheckInputError struct{ Message string }

func (e *CheckInputError) Error() string { return e.Message }

func (s *Service) CheckSettings() (*storage.NetqCheckSettings, error) { return s.repo.CheckSettings() }

var hostRule = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// origin 只收 https://域名。这些地址会写进发给用户的脚本，所以字符卡得很死。
func origin(raw, name string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" ||
		!hostRule.MatchString(strings.ToLower(u.Host)) || !strings.Contains(u.Host, ".") {
		return "", &CheckInputError{name + "要填成 https://域名"}
	}
	return "https://" + strings.ToLower(u.Host), nil
}

func (s *Service) SaveCheckSettings(in storage.NetqCheckSettings) (*storage.NetqCheckSettings, error) {
	out := storage.NetqCheckSettings{Enabled: in.Enabled}
	for _, f := range []struct {
		raw, name string
		to        *string
	}{{in.MainURL, "主入口", &out.MainURL}, {in.DirectURL, "直连入口", &out.DirectURL}, {in.PortalURL, "门户地址", &out.PortalURL}} {
		if strings.TrimSpace(f.raw) == "" && !in.Enabled {
			continue
		}
		v, err := origin(f.raw, f.name)
		if err != nil {
			return nil, err
		}
		*f.to = v
	}
	if out.Enabled && out.MainURL == out.DirectURL {
		return nil, &CheckInputError{"主入口和直连入口是同一个地址，没法比"}
	}
	return &out, s.repo.SaveCheckSettings(&out)
}

func (s *Service) checksOn() (*storage.NetqCheckSettings, error) {
	c, err := s.repo.CheckSettings()
	if err != nil {
		return nil, err
	}
	if !c.Enabled {
		return nil, ErrCheckOff
	}
	return c, nil
}

// CheckPlan 网页要测什么。
type CheckPlan struct {
	Main   string `json:"main"`
	Direct string `json:"direct"`
	Path   string `json:"path"`
	Rounds int    `json:"rounds"`
}

func (s *Service) CheckPlan() (*CheckPlan, error) {
	c, err := s.checksOn()
	if err != nil {
		return nil, err
	}
	return &CheckPlan{Main: c.MainURL, Direct: c.DirectURL, Path: "/health", Rounds: checkRounds}, nil
}

// Reach 一个入口测出来的。毫秒。
type Reach struct {
	Cold  float64   `json:"cold"`  // 第一次，从零开始连
	Warm  []float64 `json:"warm"`  // 连上以后每个来回
	Fails int       `json:"fails"` // 没通的次数
}

// CheckDetail 一次测速的全部内容，给后台看。诊断命令的更细。
type CheckDetail struct {
	Main   Reach `json:"main"`
	Direct Reach `json:"direct"`
	// 下面只有诊断命令有
	OS    string               `json:"os,omitempty"`
	Proxy bool                 `json:"proxy,omitempty"` // 终端里开着代理，测的其实是代理
	Steps map[string]StepTimes `json:"steps,omitempty"`
	Ping  map[string]PingStat  `json:"ping,omitempty"`
	Trace []string             `json:"trace,omitempty"`
}

// StepTimes 每次重新连时各步的中位数。
type StepTimes struct {
	DNS     float64 `json:"dns"`
	Connect float64 `json:"connect"`
	TLS     float64 `json:"tls"`
	First   float64 `json:"first"` // 发出请求到第一个字节
}

type PingStat struct {
	Loss float64 `json:"loss"`
	Avg  float64 `json:"avg"`
}

var coloRule = regexp.MustCompile(`^[A-Z]{3}$`)

func (r *Reach) clean() bool {
	if len(r.Warm) > 20 || r.Fails < 0 || r.Fails > 50 {
		return false
	}
	r.Cold = round(sane(r.Cold), 1)
	warm := []float64{}
	for _, v := range r.Warm {
		if v = sane(v); v > 0 {
			warm = append(warm, round(v, 1))
		}
	}
	r.Warm = warm
	return true
}

func (s *Service) saveCheck(source, code string, userID int64, email, ip, colo string, d *CheckDetail) (*storage.NetqCheck, error) {
	if !d.Main.clean() || !d.Direct.clean() || len(d.Main.Warm)+len(d.Direct.Warm)+d.Main.Fails+d.Direct.Fails == 0 {
		return nil, ErrBadCheck
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return nil, ErrBadCheck
	}
	c := &storage.NetqCheck{AtMS: s.now().UnixMilli(), Source: source, Code: code, UserID: userID, UserEmail: trim(email, 255),
		Main: quantile1(d.Main.Warm, 0.5), Direct: quantile1(d.Direct.Warm, 0.5), MainCold: d.Main.Cold, DirectCold: d.Direct.Cold, DetailJSON: string(raw)}
	if coloRule.MatchString(colo) {
		c.Colo = colo
	}
	if a, err := netip.ParseAddr(ip); err == nil {
		a = a.Unmap()
		place := Locate(a)
		c.IP, c.Province, c.ISP = a.String(), place.Province, place.ISP
	}
	return c, s.repo.AddCheck(c)
}

// WebCheck 网页测完交上来的。
func (s *Service) WebCheck(userID int64, email, ip, colo string, d *CheckDetail) error {
	if _, err := s.checksOn(); err != nil {
		return err
	}
	n, err := s.repo.CountChecks(userID, CheckWeb, s.now().Add(-24*time.Hour))
	if err != nil {
		return err
	}
	if n >= checksPerDay {
		return ErrCheckMany
	}
	_, err = s.saveCheck(CheckWeb, "", userID, email, ip, colo, &CheckDetail{Main: d.Main, Direct: d.Direct})
	return err
}

// ---- 诊断命令 ----

// CheckCommand 发给用户的命令。
type CheckCommand struct {
	Code    string `json:"code"`
	Shell   string `json:"shell"`      // macOS 和 Linux
	Windows string `json:"powershell"` // Windows
	Expires int64  `json:"expires_at"`
}

const codeLetters = "23456789ABCDEFGHJKMNPQRSTUVWXYZ" // 去掉看着像的

func newCode() (string, error) {
	out := make([]byte, 0, 8)
	buf := make([]byte, 1)
	for len(out) < cap(out) {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		// 丢掉会让前几个字母出现得更多的那一截
		if int(buf[0]) < 256-256%len(codeLetters) {
			out = append(out, codeLetters[int(buf[0])%len(codeLetters)])
		}
	}
	return string(out), nil
}

func (s *Service) CheckCommand(userID int64, email string) (*CheckCommand, error) {
	set, err := s.checksOn()
	if err != nil {
		return nil, err
	}
	now := s.now()
	n, err := s.repo.CountCheckCodes(userID, now.Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	if n >= codesPerDay {
		return nil, ErrCheckMany
	}
	code, err := newCode()
	if err != nil {
		return nil, err
	}
	if err := s.repo.AddCheckCode(&storage.NetqCheckCode{Code: code, UserID: userID, UserEmail: trim(email, 255), CreatedMS: now.UnixMilli()}); err != nil {
		return nil, err
	}
	base := set.PortalURL + "/bff/line-check/run/" + code
	return &CheckCommand{Code: code, Shell: "curl -fsSL " + base + ".sh | sh", Windows: "irm " + base + ".ps1 | iex", Expires: now.Add(codeFor).UnixMilli()}, nil
}

//go:embed check.sh.tmpl
var shellScript string

//go:embed check.ps1.tmpl
var windowsScript string

var scripts = map[string]*template.Template{
	"sh":  template.Must(template.New("sh").Parse(shellScript)),
	"ps1": template.Must(template.New("ps1").Parse(windowsScript)),
}

var codeRule = regexp.MustCompile(`^[2-9A-HJ-NP-Z]{8}$`)

func (s *Service) checkCode(code string) (*storage.NetqCheckCode, error) {
	if !codeRule.MatchString(code) {
		return nil, ErrBadCode
	}
	c, err := s.repo.CheckCode(code, s.now().Add(-codeFor))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrBadCode
	}
	return c, err
}

// CheckScript 编号对应的脚本。kind 是 sh 或 ps1。
func (s *Service) CheckScript(code, kind string) (string, error) {
	t := scripts[kind]
	if t == nil {
		return "", ErrBadCode
	}
	set, err := s.checksOn()
	if err != nil {
		return "", err
	}
	c, err := s.checkCode(code)
	if err != nil {
		return "", err
	}
	if c.Runs >= codeRuns {
		return "", ErrBadCode
	}
	var out bytes.Buffer
	err = t.Execute(&out, map[string]any{"Code": c.Code, "Main": set.MainURL, "Direct": set.DirectURL, "MainHost": strings.TrimPrefix(set.MainURL, "https://"),
		"DirectHost": strings.TrimPrefix(set.DirectURL, "https://"), "Report": set.PortalURL + "/bff/line-check/run/" + c.Code, "Rounds": checkRounds})
	return out.String(), err
}

// CommandCheck 收脚本交上来的结果。一行一个「名字=值」，不认识的行不理。返回给用户看的一句话。
func (s *Service) CommandCheck(code, ip, body string) (string, error) {
	if _, err := s.checksOn(); err != nil {
		return "", err
	}
	c, err := s.checkCode(code)
	if err != nil {
		return "", err
	}
	d, colo := parseReport(body)
	if ok, err := s.repo.UseCheckCode(code, codeRuns); err != nil {
		return "", err
	} else if !ok {
		return "", ErrBadCode
	}
	saved, err := s.saveCheck(CheckCmd, code, c.UserID, c.UserEmail, ip, colo, d)
	if err != nil {
		return "", err
	}
	say := func(v float64) string {
		if v <= 0 {
			return "连不上"
		}
		return fmt.Sprintf("%.0f 毫秒", v)
	}
	return fmt.Sprintf("已收到，编号 %s。主入口 %s，直连入口 %s。", code, say(saved.Main), say(saved.Direct)), nil
}

func parseReport(body string) (*CheckDetail, string) {
	d, colo := &CheckDetail{Steps: map[string]StepTimes{}, Ping: map[string]PingStat{}}, ""
	tries := map[string][][5]float64{}
	num := func(s string) float64 {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return v
	}
	for _, line := range strings.SplitN(body, "\n", 400) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "os":
			d.OS = printable(value, 40)
		case "proxy":
			d.Proxy = value == "1"
		case "colo":
			colo = value
		case "main.try", "direct.try": // 解析域名,连上,加密握手完,第一个字节（都从开始算，秒）,状态码
			if p := strings.Split(value, ","); len(p) == 5 {
				name := strings.TrimSuffix(key, ".try")
				if len(tries[name]) < 20 {
					tries[name] = append(tries[name], [5]float64{num(p[0]) * 1000, num(p[1]) * 1000, num(p[2]) * 1000, num(p[3]) * 1000, num(p[4])})
				}
			}
		case "main.ping", "direct.ping": // 丢包百分比,平均毫秒
			if loss, avg, ok := strings.Cut(value, ","); ok && loss != "" {
				d.Ping[strings.TrimSuffix(key, ".ping")] = PingStat{Loss: min(100, max(0, num(loss))), Avg: round(sane(num(avg)), 1)}
			}
		case "trace":
			if len(d.Trace) < 40 {
				d.Trace = append(d.Trace, printable(value, 160))
			}
		}
	}
	for name, list := range tries {
		r := Reach{}
		var dns, connect, tls, first []float64
		for _, t := range list {
			if t[4] < 200 || t[4] >= 400 || t[3] <= 0 || t[1] < t[0] || t[2] < t[1] || t[3] < t[2] {
				r.Fails++
				continue
			}
			if r.Cold == 0 {
				r.Cold = t[3]
			}
			r.Warm = append(r.Warm, t[3]-t[2])
			dns, connect, tls, first = append(dns, t[0]), append(connect, t[1]-t[0]), append(tls, t[2]-t[1]), append(first, t[3]-t[2])
		}
		if len(first) > 0 {
			d.Steps[name] = StepTimes{DNS: quantile1(dns, 0.5), Connect: quantile1(connect, 0.5), TLS: quantile1(tls, 0.5), First: quantile1(first, 0.5)}
		}
		if name == "main" {
			d.Main = r
		} else {
			d.Direct = r
		}
	}
	return d, colo
}

func printable(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == 0xFFFD {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---- 推荐走哪个入口 ----

const (
	PickMain   = "main"
	PickDirect = "direct"
	PickSame   = "same"
	PickUnsure = "unsure" // 测得还不够，或者时好时坏
)

// gap 主入口比直连慢多少毫秒。只有一个通时当作差很多；都不通就不算。
func gap(c *storage.NetqCheck) (diff, slower float64, ok bool) {
	const far = 1000.0
	switch {
	case c.Main > 0 && c.Direct > 0:
		return c.Main - c.Direct, max(c.Main, c.Direct), true
	case c.Main > 0:
		return -far, far, true
	case c.Direct > 0:
		return far, far, true
	}
	return 0, 0, false
}

func side(diff, slower float64) string {
	switch {
	case math.Abs(diff) < betterBy || math.Abs(diff) < slower*betterRatio:
		return PickSame
	case diff > 0:
		return PickDirect
	}
	return PickMain
}

// verdict 多次结果合起来推荐哪个。votes 是每一次（或每个人）各自指向哪个。
func verdict(votes []string, need int) string {
	if len(votes) < need {
		return PickUnsure
	}
	count := map[string]int{}
	for _, v := range votes {
		count[v]++
	}
	for _, v := range []string{PickMain, PickDirect, PickSame} {
		if float64(count[v]) >= agree*float64(len(votes)) {
			return v
		}
	}
	return PickUnsure
}

// CheckPerson 一个人测出来的样子。
type CheckPerson struct {
	UserID int64   `json:"user_id"`
	Email  string  `json:"email"`
	Place  string  `json:"place"`
	ISP    string  `json:"isp"`
	Checks int     `json:"checks"`
	Main   float64 `json:"main"`
	Direct float64 `json:"direct"`
	Pick   string  `json:"pick"`
	LastAt int64   `json:"last_at"`
}

type CheckCarrier struct {
	ISP    string  `json:"isp"`
	Users  int     `json:"users"`
	Checks int     `json:"checks"`
	Main   float64 `json:"main"`
	Direct float64 `json:"direct"`
	Pick   string  `json:"pick"`
}

type CheckRow struct {
	ID        uint         `json:"id"`
	At        int64        `json:"at"`
	Source    string       `json:"source"`
	Code      string       `json:"code"`
	UserID    int64        `json:"user_id"`
	Email     string       `json:"email"`
	IP        string       `json:"ip"`
	Place     string       `json:"place"`
	RouteName string       `json:"route_name"` // 主入口从哪个节点进
	Main      float64      `json:"main"`
	Direct    float64      `json:"direct"`
	Detail    *CheckDetail `json:"detail"`
}

type Checks struct {
	Carriers []CheckCarrier `json:"carriers"`
	People   []CheckPerson  `json:"people"`
	List     []CheckRow     `json:"list"`
	Needs    [2]int         `json:"needs"` // 一个人至少几次、一家运营商至少几个人才下结论
}

// Checks 最近几天从用户那边测的结果，和该走哪个入口。
func (s *Service) Checks(days int) (*Checks, error) {
	rows, err := s.repo.ChecksSince(s.now().Add(-time.Duration(days)*24*time.Hour), 5000)
	if err != nil {
		return nil, err
	}
	out := &Checks{Carriers: []CheckCarrier{}, People: []CheckPerson{}, List: []CheckRow{}, Needs: [2]int{personNeeds, groupNeeds}}
	type key struct {
		user int64
		isp  string
	}
	people := map[key][]*storage.NetqCheck{}
	var order []key
	for i := range rows {
		c := &rows[i]
		if len(out.List) < 100 {
			r := CheckRow{ID: c.ID, At: c.AtMS, Source: c.Source, Code: c.Code, UserID: c.UserID, Email: c.UserEmail, IP: c.IP, Place: cmp.Or(c.Province+c.ISP, "大陆以外"), Main: c.Main, Direct: c.Direct}
			if c.Colo != "" {
				r.RouteName = routeName(c.Colo)
			}
			_ = json.Unmarshal([]byte(c.DetailJSON), &r.Detail)
			out.List = append(out.List, r)
		}
		// 开着代理测的是代理那边，不能算他的运营商；大陆以外的也不看
		if c.ISP == "" || strings.Contains(c.DetailJSON, `"proxy":true`) {
			continue
		}
		k := key{c.UserID, c.ISP}
		if people[k] == nil {
			order = append(order, k)
		}
		people[k] = append(people[k], c)
	}
	carriers := map[string][]CheckPerson{}
	for _, k := range order {
		group := people[k]
		p := CheckPerson{UserID: k.user, Email: group[0].UserEmail, Place: group[0].Province + k.isp, ISP: k.isp, Checks: len(group), LastAt: group[0].AtMS}
		var main, direct []float64
		var votes []string
		for _, c := range group {
			if c.Main > 0 {
				main = append(main, c.Main)
			}
			if c.Direct > 0 {
				direct = append(direct, c.Direct)
			}
			if diff, slower, ok := gap(c); ok {
				votes = append(votes, side(diff, slower))
			}
		}
		p.Main, p.Direct, p.Pick = quantile(main, 0.5), quantile(direct, 0.5), verdict(votes, personNeeds)
		out.People = append(out.People, p)
		carriers[k.isp] = append(carriers[k.isp], p)
	}
	// 一家运营商里每个人算一票，测得勤的人不多占
	for isp, list := range carriers {
		c := CheckCarrier{ISP: isp, Users: len(list)}
		var main, direct []float64
		var votes []string
		for _, p := range list {
			c.Checks += p.Checks
			if p.Main > 0 {
				main = append(main, p.Main)
			}
			if p.Direct > 0 {
				direct = append(direct, p.Direct)
			}
			if p.Pick != PickUnsure {
				votes = append(votes, p.Pick)
			}
		}
		c.Main, c.Direct, c.Pick = quantile(main, 0.5), quantile(direct, 0.5), verdict(votes, groupNeeds)
		out.Carriers = append(out.Carriers, c)
	}
	slices.SortFunc(out.Carriers, func(a, b CheckCarrier) int { return cmp.Or(cmp.Compare(b.Checks, a.Checks), cmp.Compare(a.ISP, b.ISP)) })
	return out, nil
}
