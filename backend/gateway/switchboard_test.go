package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

type switchFixture struct {
	db     *gorm.DB
	svc    *Service
	groups map[string]uint
	lines  map[string]string
}

// keyAPI 上游能建新密钥，并记下建了几次。
type keyAPI struct {
	fakeChannelAPIForResort
	created int
	fail    bool
}

func (k *keyAPI) CreateAPIKey(context.Context, uint, connector.APIKeyCreateRequest) (*connector.APIKey, error) {
	if k.fail {
		return nil, errors.New("上游不让建")
	}
	k.created++
	return &connector.APIKey{ID: 77}, nil
}
func (k *keyAPI) RevealAPIKey(context.Context, uint, int64) (string, error) { return "sk-new", nil }

// newSwitchFixture 渠道甲有 plus / team / fresh 三个分组；A 组用 plus、team，B 组只用 plus。
func newSwitchFixture(t *testing.T, api ChannelAPI, siteURL string) *switchFixture {
	t.Helper()
	db := openGatewayTestDB(t)
	cipher, err := crypto.NewCipher("test-only-secret")
	if err != nil {
		t.Fatal(err)
	}
	channel := &storage.Channel{Name: "甲", Type: storage.ChannelTypeSub2API, SiteURL: siteURL, Username: "u", PasswordCipher: "x"}
	if err := db.Create(channel).Error; err != nil {
		t.Fatal(err)
	}
	f := &switchFixture{db: db, groups: map[string]uint{}, lines: map[string]string{}}
	ids := map[string]*int64{}
	for i, name := range []string{"plus", "team", "fresh"} {
		id := int64(i + 1)
		ids[name] = &id
		if err := db.Create(&storage.RateSnapshot{ChannelID: channel.ID, RemoteGroupID: &id, ModelName: name, Ratio: float64(3-i) / 10, FirstSeenAt: time.Now(), LastSeenAt: time.Now()}).Error; err != nil {
			t.Fatal(err)
		}
		f.lines[name] = fmt.Sprintf("c%d:g%d", channel.ID, id)
	}
	secret, _ := cipher.Encrypt("sk-old")
	route := func(line string) storage.GatewayRoute {
		return storage.GatewayRoute{SourceKind: "monitor", SourceChannelID: channel.ID, SourceGroupID: ids[line], SourceGroupName: line, Enabled: true, RateConvertMode: "raw", UpstreamProtocol: "auto"}
	}
	gr, rr := storage.NewGatewayGroups(db), storage.NewGatewayRoutes(db)
	for name, lines := range map[string][]string{"A": {"plus", "team"}, "B": {"plus"}} {
		g := &storage.GatewayGroup{Name: name, Status: storage.GatewayGroupStatusActive, RateSortDirection: "asc", RetryEnabled: true, FailoverEnabled: true, FailoverMax: 1, UserAgent: "keep me"}
		if err := gr.Create(g); err != nil {
			t.Fatal(err)
		}
		f.groups[name] = g.ID
		var routes []storage.GatewayRoute
		for _, line := range lines {
			routes = append(routes, route(line))
		}
		if err := rr.SaveForGroup(g.ID, routes); err != nil {
			t.Fatal(err)
		}
		for _, r := range routes {
			if err := rr.UpdateSourceKey(r.ID, 5, "old", secret); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.svc = NewService(gr, storage.NewGatewayKeys(db), rr, storage.NewGatewayUsageLogs(db), nil, storage.NewChannels(db), api, cipher, nil)
	return f
}

func (f *switchFixture) board(t *testing.T) *Switchboard {
	t.Helper()
	b, err := f.svc.Switchboard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *switchFixture) group(t *testing.T, name string) SwitchGroup {
	t.Helper()
	for _, g := range f.board(t).Groups {
		if g.Name == name {
			return g
		}
	}
	t.Fatalf("group %s missing", name)
	return SwitchGroup{}
}

func (f *switchFixture) names(g SwitchGroup) string {
	var out []string
	for _, r := range g.Routes {
		for name, key := range f.lines {
			if key == r.Line {
				out = append(out, name)
			}
		}
	}
	return strings.Join(out, ",")
}

func edited(g SwitchGroup, routes ...SwitchRoute) SwitchApplyGroup {
	return SwitchApplyGroup{ID: g.ID, Version: g.Version, SwitchGroupState: SwitchGroupState{Routes: routes, Settings: g.Settings}}
}

func TestSwitchboardApplyAndRevert(t *testing.T) {
	api := &keyAPI{}
	f := newSwitchFixture(t, api, "https://up.example")
	a := f.group(t, "A")
	if got := f.names(a); got != "team,plus" { // 低倍率在前
		t.Fatalf("before = %s", got)
	}
	// 把贵的 plus 提到最前，撤下 team，再接上没用过的 fresh
	want := edited(a, a.Routes[1], SwitchRoute{Line: f.lines["fresh"], Protocol: "openai_chat"})
	want.Settings.FailoverOn4xx, want.Settings.RetryCount = true, 2
	if err := f.svc.ApplySwitchboard(context.Background(), []SwitchApplyGroup{want}); err != nil {
		t.Fatal(err)
	}
	after := f.group(t, "A")
	if got := f.names(after); got != "plus,fresh" || after.Routes[1].Protocol != "openai_chat" || !after.Settings.FailoverOn4xx || after.Settings.RetryCount != 2 {
		t.Fatalf("after = %s %+v", got, after)
	}
	routes, _ := f.svc.Routes.ListByGroupID(a.ID)
	if len(routes) != 3 || routes[2].Enabled || routes[2].SourceGroupName != "team" || routes[2].SourceAPIKeyCipher == "" {
		t.Fatalf("a removed line must stay, disabled and with its key: %+v", routes)
	}
	if api.created != 1 || routes[1].SourceAPIKeyID != 77 || routes[1].BillingRateMultiplier != 0.1 {
		t.Fatalf("new line needs its own key and the real rate: %+v", routes[1])
	}
	// 真正选路时也是这个顺序
	group, _ := f.svc.Groups.FindByID(a.ID)
	picked := SortRoutes(routes, nil, group.RateSortDirection, time.Now(), nil)
	if len(picked) != 2 || picked[0].Route.SourceGroupName != "plus" {
		t.Fatalf("runtime order = %+v", picked)
	}
	if group.UserAgent != "keep me" {
		t.Fatal("other settings were touched")
	}

	history := f.board(t).History
	if len(history) != 1 || len(history[0].Groups) != 1 {
		t.Fatalf("history = %+v", history)
	}
	back := SwitchApplyGroup{ID: a.ID, Version: after.Version, SwitchGroupState: history[0].Groups[0].Before}
	if err := f.svc.ApplySwitchboard(context.Background(), []SwitchApplyGroup{back}); err != nil {
		t.Fatal(err)
	}
	restored := f.group(t, "A")
	if got := f.names(restored); got != "team,plus" || restored.Settings != a.Settings || restored.Routes[0].ID != a.Routes[0].ID {
		t.Fatalf("restored = %s %+v", got, restored)
	}
}

func TestSwitchboardReusesKeyFromOtherGroup(t *testing.T) {
	api := &keyAPI{}
	f := newSwitchFixture(t, api, "https://up.example")
	b := f.group(t, "B")
	if err := f.svc.ApplySwitchboard(context.Background(), []SwitchApplyGroup{edited(b, b.Routes[0], SwitchRoute{Line: f.lines["team"]})}); err != nil {
		t.Fatal(err)
	}
	routes, _ := f.svc.Routes.ListByGroupID(b.ID)
	if api.created != 0 || len(routes) != 2 || routes[1].SourceAPIKeyID != 5 || routes[1].SourceAPIKeyCipher == "" {
		t.Fatalf("created=%d routes=%+v", api.created, routes)
	}
}

// 任何一个组不能写，其它组也不能写。
func TestSwitchboardApplyIsAllOrNothing(t *testing.T) {
	f := newSwitchFixture(t, &keyAPI{fail: true}, "https://up.example")
	a, b := f.group(t, "A"), f.group(t, "B")
	flip := edited(a, a.Routes[1], a.Routes[0])

	stale := edited(b)
	stale.Version = "old"
	if err := f.svc.ApplySwitchboard(context.Background(), []SwitchApplyGroup{flip, stale}); !errors.Is(err, ErrSwitchConflict) {
		t.Fatalf("err = %v", err)
	}
	for name, bad := range map[string]SwitchApplyGroup{
		"no key":    edited(b, SwitchRoute{Line: f.lines["fresh"]}),
		"unknown":   edited(b, SwitchRoute{Line: "c1:g999"}),
		"duplicate": edited(b, b.Routes[0], b.Routes[0]),
	} {
		if err := f.svc.ApplySwitchboard(context.Background(), []SwitchApplyGroup{flip, bad}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// 计算之后、写入之前被别处改掉：事务里的校验要拦住，前面已经写的组也要退回
	group, _ := f.svc.Groups.FindByID(a.ID)
	other, _ := f.svc.Groups.FindByID(b.ID)
	routes, _ := f.svc.Routes.ListByGroupID(a.ID)
	routes[0], routes[1] = routes[1], routes[0]
	err := f.svc.Routes.ApplySwitch([]storage.GatewaySwitchChange{
		{Version: a.Version, Group: group, Routes: routes}, {Version: "old", Group: other},
	}, &storage.GatewaySwitchRecord{GroupsJSON: "[]"})
	if !errors.Is(err, ErrSwitchConflict) {
		t.Fatalf("err = %v", err)
	}
	if got := f.group(t, "A"); got.Version != a.Version || len(f.board(t).History) != 0 {
		t.Fatalf("a rejected apply left changes: %+v", got)
	}
}

func TestSwitchboardStats(t *testing.T) {
	f := newSwitchFixture(t, &keyAPI{}, "https://up.example")
	a := f.group(t, "A")
	log := func(route uint, inbound, model string, ok bool, status int, body string, attempt int, ago time.Duration) {
		t.Helper()
		first := int64(300)
		row := storage.GatewayUsageLog{GatewayGroupID: a.ID, RouteID: route, InboundProtocol: inbound, RequestedModel: model, Success: ok, StatusCode: status, UpstreamErrorBody: body, Attempt: attempt, FirstTokenMS: &first, RequestID: "r", CreatedAt: time.Now().Add(-ago)}
		if err := f.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	first, second := a.Routes[0].ID, a.Routes[1].ID
	log(first, "openai_responses", "gpt-good", true, 200, "", 1, time.Hour)
	log(first, "openai_responses", "gpt-gone", false, 404, `{"error":"Model gpt-gone not found"}`, 1, time.Hour)
	log(second, "openai_responses", "gpt-gone", false, 403, " <html>denied</html>", 2, time.Hour)
	log(first, "openai_chat", "gpt-good", true, 200, "", 1, 72*time.Hour)

	board := f.board(t)
	g := f.group(t, "A")
	if g.Requests != 2 || g.Demand["openai_responses"] != 2 || g.Demand["openai_chat"] != 1 {
		t.Fatalf("demand = %+v", g)
	}
	if strings.Join(g.Models, ",") != "gpt-good" {
		t.Fatalf("a model that never worked must not be used for checks: %v", g.Models)
	}
	s := board.Stats[first]
	if s.Total != 2 || s.OK != 1 || s.FirstTokenMS != 300 || strings.Join(s.MissingModels, ",") != "gpt-gone" || s.WebPage {
		t.Fatalf("first = %+v", s)
	}
	if s := board.Stats[second]; !s.WebPage || len(s.MissingModels) != 0 {
		t.Fatalf("second = %+v", s)
	}
}

// 上游按收到的内容长度算输入 token；丢思考的上游在算之前先把思考扔掉。
func switchUpstream(t *testing.T, dropReasoning, html bool) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "switchboard-no-such-model") {
			if html {
				_, _ = w.Write([]byte("<html>oops</html>"))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"no such model"}}`))
			return
		}
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		_ = json.Unmarshal(raw, &body)
		tokens := 50
		for _, m := range body.Messages {
			if text, _ := m["reasoning_content"].(string); !dropReasoning {
				tokens += len(strings.Fields(text))
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"18 degrees"}}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		fmt.Fprintf(w, `data: {"choices":[],"usage":{"prompt_tokens":%d,"completion_tokens":4,"total_tokens":9}}`+"\n\ndata: [DONE]\n\n", tokens)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestSwitchCheckMeasuresLine(t *testing.T) {
	for _, tc := range []struct {
		name          string
		model         string
		inbound       protocol.Kind
		drops, html   bool
		reasoning     string
		errorFormat   string
		factSaved     bool
		reasoningKept bool
	}{
		{"keeps", "deepseek-v4-pro", protocol.KindOpenAIChat, false, false, SwitchTestOK, SwitchTestOK, true, true},
		{"keeps after conversion", "deepseek-v4-pro", protocol.KindOpenAIResponses, false, false, SwitchTestOK, SwitchTestOK, true, true},
		{"keeps for messages users", "deepseek-v4-pro", protocol.KindAnthropic, false, false, SwitchTestOK, SwitchTestOK, true, true},
		{"drops", "deepseek-v4-pro", protocol.KindOpenAIChat, true, true, SwitchTestWarn, SwitchTestWarn, true, false},
		{"not a thinking model", "gpt-5.5", protocol.KindOpenAIChat, false, false, SwitchTestSkip, SwitchTestOK, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSwitchFixture(t, &keyAPI{}, switchUpstream(t, tc.drops, tc.html))
			got, err := f.svc.CheckSwitchLine(context.Background(), SwitchCheckInput{GroupID: f.groups["A"], Line: f.lines["plus"], Protocol: "openai_chat", Inbound: string(tc.inbound), Model: tc.model})
			if err != nil {
				t.Fatal(err)
			}
			status := map[string]string{}
			for _, test := range got.Tests {
				status[test.Name] = test.Status
			}
			if status["连通"] != SwitchTestOK || status["多轮工具调用"] != SwitchTestOK || status["用量返回"] != SwitchTestOK ||
				status["思考保留"] != tc.reasoning || status["报错格式"] != tc.errorFormat {
				t.Fatalf("tests = %+v", got.Tests)
			}
			facts := f.board(t).Facts
			if tc.factSaved != (len(facts) == 1) || (tc.factSaved && (facts[0].ReasoningKept != tc.reasoningKept || facts[0].Protocol != "openai_chat" || facts[0].Line != f.lines["plus"])) {
				t.Fatalf("facts = %+v", facts)
			}
		})
	}
}

func TestSwitchCheckReportsDeadLine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"balance is not enough"}}`))
	}))
	defer srv.Close()
	f := newSwitchFixture(t, &keyAPI{}, srv.URL)
	got, err := f.svc.CheckSwitchLine(context.Background(), SwitchCheckInput{GroupID: f.groups["A"], Line: f.lines["plus"], Protocol: "openai_chat", Inbound: "openai_chat", Model: "deepseek-v4-pro"})
	if err != nil || got.Tests[0].Status != SwitchTestFail || !strings.Contains(got.Tests[0].Detail, "balance is not enough") {
		t.Fatalf("got = %+v err = %v", got, err)
	}
	if len(f.board(t).Facts) != 0 {
		t.Fatal("a failed check must not record a fact")
	}
}
