package plugin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const scriptID = "test.plugin"

// js 拼出一个插件，body 是 module.exports 里 api、id、name 之后的部分。
func js(version, body string) string {
	return fmt.Sprintf("module.exports = { api: 1, id: %q, name: '测试', version: %q, %s }", scriptID, version, body)
}

func install(t *testing.T, m *Manager, source string) {
	t.Helper()
	if _, err := m.Install(source); err != nil {
		t.Fatal(err)
	}
}

func running(t *testing.T, body string, config map[string]any) *Manager {
	t.Helper()
	m := newManager(t)
	install(t, m, js("1", body))
	enable(t, m, scriptID, config)
	return m
}

func admit(m *Manager) *Denial {
	return m.Admit(context.Background(), &AdmitRequest{Info: info, Headers: map[string]string{"user-agent": "x"}, Body: []byte(`{"max_tokens":5}`)})
}

func send(m *Manager, body string, headers map[string]string) Request {
	r := Request{Info: info, Headers: headers, Body: []byte(body)}
	m.Request(context.Background(), &r)
	return r
}

// 开发说明里的完整示例必须能装上，自带的测试也要通过。
func TestGuideExamplesWork(t *testing.T) {
	t.Parallel()
	blocks := regexp.MustCompile("(?s)```js\n(module\\.exports.*?)```").FindAllStringSubmatch(Guide, -1)
	if len(blocks) != 4 {
		t.Fatalf("找到 %d 个示例", len(blocks))
	}
	for _, b := range blocks {
		s, err := Compile(b[1])
		if err != nil {
			t.Fatalf("%v\n%s", err, b[1])
		}
		if s.Tests() == 0 {
			t.Fatalf("%s 没有测试", s.manifest.ID)
		}
		if err := s.RunTests(); err != nil {
			t.Fatalf("%s：%v", s.manifest.ID, err)
		}
	}
}

func TestCompileRejectsBadPlugins(t *testing.T) {
	t.Parallel()
	ok := "hooks: { done() {} }"
	for name, tc := range map[string]struct{ source, want string }{
		"语法错误":      {"module.exports = {", "语法错误"},
		"没有导出":      {"module.exports = 1", "module.exports"},
		"接口版本不对":    {"module.exports = { api: 2, id: 'a.b', name: 'x', version: '1', " + ok + " }", "api 应为 1"},
		"字段写错":      {js("1", "hook: {}, "+ok), "hook"},
		"id 不规范":    {strings.Replace(js("1", ok), scriptID, "Bad", 1), "id"},
		"冒充内置":      {strings.Replace(js("1", ok), scriptID, SSEDedupeID, 1), "builtin"},
		"没有挂载点":     {js("1", "hooks: {}"), "至少"},
		"挂载点写错":     {js("1", "hooks: { onRequest() {} }"), "onRequest"},
		"主机名带通配符":   {js("1", "network: ['*.example.com'], "+ok), "network"},
		"配置类型不对":    {js("1", "config: [{ key: 'a', type: 'date' }], "+ok), "date"},
		"加载时死循环":    {"while (true) {}", "超时"},
		"加载时联网":     {"fetch('http://x'); " + js("1", ok), "加载时不能调用"},
		"自带测试没通过":   {js("1", ok+", tests: { '坏的'() { throw new Error('nope') } }"), "nope"},
		"用了 import": {"import x from 'x'\n" + js("1", ok), "语法错误"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := newManager(t).Install(tc.source); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v，应提到 %q", err, tc.want)
			}
		})
	}
}

func TestScriptAdmit(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		body string
		want *Denial
	}{
		"不返回就放行": {"admit(ctx) {}", nil},
		"字符串":    {"admit(ctx) { return '不行' }", &Denial{Status: 403, Type: "permission_error", Message: "不行"}},
		"对象":     {"admit: async (ctx) => ({ status: 429, type: 't', message: 'm' + ctx.body.max_tokens + ctx.group.name, retryAfter: 9 })", &Denial{Status: 429, Type: "t", Message: "m5Claude", RetryAfter: 9}},
		"出错就放行":  {"admit(ctx) { return ctx.nope.nope }", nil},
		"状态码不对":  {"admit(ctx) { return { status: 200 } }", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := admit(running(t, "hooks: { "+tc.body+" }", nil))
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestScriptRequest(t *testing.T) {
	t.Parallel()
	m := running(t, `hooks: { request(ctx) {
		if (ctx.model === 'skip') return
		ctx.body.stop = [ctx.upstream.name]; delete ctx.body.drop
		ctx.headers['X-New'] = 'a'; delete ctx.headers['anthropic-beta']
	} }`, nil)
	r := send(m, `{"z":1,"drop":2,"a":3}`, map[string]string{"anthropic-beta": "b", "keep": "c"})
	if string(r.Body) != `{"z":1,"a":3,"stop":["河图"]}` {
		t.Fatalf("body=%s", r.Body)
	}
	if fmt.Sprint(r.Headers) != "map[keep:c x-new:a]" {
		t.Fatalf("headers=%v", r.Headers)
	}
	// 没改动时一个字节都不能变：大整数经过 JS 会丢精度
	raw := `{ "id": 12345678901234567890 }`
	r = Request{Info: info, Headers: map[string]string{}, Body: []byte(raw)}
	r.Model = "skip"
	if m.Request(context.Background(), &r); string(r.Body) != raw {
		t.Fatalf("body=%s", r.Body)
	}
}

func TestScriptFailureDiscardsChanges(t *testing.T) {
	t.Parallel()
	m := running(t, `hooks: { request(ctx) { ctx.body.x = 1; ctx.headers.h = '1'; throw new Error('坏了') } }`, nil)
	for i := range breakerFailures + 3 {
		if r := send(m, `{}`, map[string]string{}); string(r.Body) != `{}` || len(r.Headers) != 0 {
			t.Fatalf("%d: %s %v", i, r.Body, r.Headers)
		}
	}
	s := status(t, m, scriptID)
	if s.Stats.Failures != breakerFailures || s.Stats.PausedUntil == nil || !strings.Contains(s.Stats.LastError, "坏了") || len(s.Logs) == 0 {
		t.Fatalf("连续出错应暂停：%+v", s.Stats)
	}
	// 换上修好的代码应立即恢复，不用等暂停结束
	install(t, m, js("2", `hooks: { request(ctx) { ctx.body.x = 1 } }`))
	if r := send(m, `{}`, map[string]string{}); string(r.Body) != `{"x":1}` {
		t.Fatalf("body=%s", r.Body)
	}
}

func TestScriptTimeout(t *testing.T) {
	t.Parallel()
	m := running(t, `hooks: { request(ctx) { while (true) {} }, stream() { return () => { while (true) {} } } }`, nil)
	start := time.Now()
	in := msgStart + delta("好")
	if got := through(t, m, strings.NewReader(in)); got != in {
		t.Fatalf("got %q", got)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("事件超时用了 %s", d)
	}
	if r := send(m, `{}`, nil); string(r.Body) != `{}` {
		t.Fatalf("body=%s", r.Body)
	}
	if s := status(t, m, scriptID).Stats; s.Failures != 2 || !strings.Contains(s.LastError, "超时") {
		t.Fatalf("stats=%+v", s)
	}
}

func TestScriptResponse(t *testing.T) {
	t.Parallel()
	respond := func(code string, status int, body string) Response {
		r := Response{Info: info, Status: status, Body: []byte(body)}
		running(t, "hooks: { response(ctx) { "+code+" } }", nil).Response(context.Background(), &r)
		return r
	}
	if r := respond("if (ctx.body.error) ctx.status = 502", 200, `{"error":1}`); r.Status != 502 || string(r.Body) != `{"error":1}` {
		t.Fatalf("%+v", r)
	}
	if r := respond("ctx.body = { text: ctx.body }", 500, "<html>"); string(r.Body) != `{"text":"<html>"}` {
		t.Fatalf("%s", r.Body)
	}
	if r := respond("ctx.status = 200", 500, `{}`); r.Status != 500 {
		t.Fatal("失败不能改成成功")
	}
}

func TestScriptStream(t *testing.T) {
	t.Parallel()
	m := running(t, `hooks: { stream(ctx) {
		let n = 0
		return (ev) => {
			if (ev.data.type === 'ping') return null
			if (ev.data.type !== 'content_block_delta') return
			n++
			if (n === 1) { ev.data.delta.text = '改'; return }
			if (n === 2) return [ev, { data: { type: 'extra', n } }]
			return { name: ev.name, data: 'a\nb' }
		}
	} }`, nil)
	got := through(t, m, strings.NewReader(msgStart+ping+delta("一")+delta("二")+delta("三")+"data: [DONE]\n\n"))
	want := msgStart + delta("改") + delta("二") + "event: extra\ndata: {\"type\":\"extra\",\"n\":2}\n\n" +
		"event: content_block_delta\ndata: a\ndata: b\n\n" + "data: [DONE]\n\n"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestScriptHostServices(t *testing.T) {
	t.Parallel()
	requests := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "http://elsewhere.test/", http.StatusFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		requests <- r.Method + " " + r.Header.Get("Content-Type") + " " + string(body)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()
	host, _ := url.Parse(srv.URL)

	m := running(t, `network: ['`+host.Hostname()+`'], config: [{ key: 'url', type: 'string', secret: true }], hooks: {
		async done(ctx) {
			const resp = await fetch(config.url, { method: 'POST', body: { cost: ctx.cost, n: kv.incr('n', 60) } })
			kv.set('last', { got: resp.json().ok })
			log('发送', kv.get('last'), crypto.hmacSHA256('k', 'm', 'base64').length, base64.decode(base64.encode('好')))
		},
		admit() { return fetch('http://elsewhere.test/').text() },
		request(ctx) { fetch(config.url + '/away') },
	}`, map[string]any{"url": srv.URL})
	m.Done(Result{Info: info, Cost: 0.5})
	select {
	case got := <-requests:
		if got != `POST application/json {"cost":0.5,"n":1}` {
			t.Fatal(got)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("没有收到通知：%+v", status(t, m, scriptID))
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(status(t, m, scriptID).Logs) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if logs := status(t, m, scriptID).Logs; len(logs) != 1 || logs[0].Text != `发送 {"got":true} 44 好` {
		t.Fatalf("logs=%+v", logs)
	}
	if admit(m) != nil || !strings.Contains(status(t, m, scriptID).Stats.LastError, "elsewhere.test") {
		t.Fatal("没声明的主机应访问不了")
	}
	send(m, `{}`, nil)
	if s := status(t, m, scriptID).Stats; s.Failures != 2 || !strings.HasPrefix(s.LastError, "request") {
		t.Fatalf("跳转到没声明的主机应失败：%+v", s)
	}
}

func TestInstallUpdateAndRollback(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	denyWith := func(msg string) string { return "hooks: { admit() { return '" + msg + "' } }" }
	install(t, m, js("1", denyWith("一")))
	if admit(m) != nil {
		t.Fatal("装上后默认停用")
	}
	if err := m.Save(scriptID, Settings{Enabled: true}); err == nil {
		t.Fatal("没选范围不能启用")
	}
	if err := m.Save(scriptID, Settings{Enabled: true, Bindings: []Binding{hetune}}); err == nil {
		t.Fatal("准入检查绑定上游永远不会运行，应拒绝")
	}
	enable(t, m, scriptID, nil)

	check, err := m.Check(js("2", "network: ['a.test'], "+denyWith("二")))
	if err != nil || check.CurrentVersion != "1" || !check.Enabled || len(check.NewNetwork) != 1 {
		t.Fatalf("%+v %v", check, err)
	}
	if admit(m).Message != "一" {
		t.Fatal("检查不应改变正在运行的版本")
	}
	install(t, m, js("2", denyWith("二")))
	if admit(m).Message != "二" {
		t.Fatal("更新应立即生效")
	}
	// 另一个实例靠定期重新加载跟上
	other := NewManager(m.Deps)
	if err := other.Reload(); err != nil || admit(other).Message != "二" {
		t.Fatalf("%v", err)
	}
	if _, err := m.Install(js("3", "hooks: { admit() { return }, tests: {} }")); err == nil {
		t.Fatal("坏代码应装不上")
	}
	if admit(m).Message != "二" {
		t.Fatal("装不上时应保持原样")
	}

	revs, err := m.Revisions(scriptID)
	if err != nil || len(revs) != 2 || revs[1].Version != "1" || revs[0].Source != "" {
		t.Fatalf("%+v %v", revs, err)
	}
	if err := m.Activate(scriptID, revs[1].ID); err != nil || admit(m).Message != "一" {
		t.Fatalf("回退失败：%v", err)
	}
	if err := m.Delete(scriptID); err != nil || admit(m) != nil {
		t.Fatalf("删除失败：%v", err)
	}
	if revs, _ := m.Revisions(scriptID); len(revs) != 0 {
		t.Fatal("删除应连同历史版本")
	}
	if err := m.Delete(scriptID); err != ErrNotFound {
		t.Fatalf("err=%v", err)
	}
	if err := m.Delete(SSEDedupeID); err != ErrBuiltin {
		t.Fatalf("err=%v", err)
	}
}

func TestOldRevisionsArePruned(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	for i := range 23 {
		install(t, m, js(fmt.Sprint(i), "hooks: { done() {} }"))
	}
	revs, err := m.Revisions(scriptID)
	if err != nil || len(revs) != 20 || revs[0].Version != "22" {
		t.Fatalf("%d %v", len(revs), err)
	}
}

func TestConfig(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	body := `config: [
		{ key: 'token', label: '令牌', type: 'string', secret: true, required: true },
		{ key: 'limit', type: 'number', default: 3 },
	], hooks: { admit() { return config.token + config.limit } }`
	install(t, m, js("1", body))
	all := []Binding{{Kind: BindAll}}
	if err := m.Save(scriptID, Settings{Enabled: true, Bindings: all}); err == nil || !strings.Contains(err.Error(), "令牌") {
		t.Fatalf("缺必填项不能启用：%v", err)
	}
	if err := m.Save(scriptID, Settings{Enabled: true, Bindings: all, Config: map[string]any{"token": "s", "limit": "x"}}); err == nil {
		t.Fatal("类型不对应拒绝")
	}
	enable(t, m, scriptID, map[string]any{"token": "s3cret"})
	st := status(t, m, scriptID)
	if fmt.Sprint(st.Values, st.SecretsSet) != "map[limit:3] [token]" {
		t.Fatalf("密文不能返回：%v %v", st.Values, st.SecretsSet)
	}
	rows, _ := m.Repo.List()
	if !strings.HasPrefix(rows[0].ConfigCipher, "enc:") {
		t.Fatal("配置应加密保存")
	}
	enable(t, m, scriptID, map[string]any{"token": "", "limit": 5.0})
	if got := admit(m).Message; got != "s3cret5" {
		t.Fatalf("密文留空应保留原值：%s", got)
	}
	// 新版本多出必填项：不能悄悄让正在运行的插件失效
	next := js("2", strings.Replace(body, "config: [", "config: [{ key: 'more', type: 'string', required: true },", 1))
	if _, err := m.Install(next); err == nil || !strings.Contains(err.Error(), "停用") {
		t.Fatalf("err=%v", err)
	}
	if err := m.Save(scriptID, Settings{Bindings: all}); err != nil {
		t.Fatal(err)
	}
	install(t, m, next)
}

func TestSafeHeadersHideSecrets(t *testing.T) {
	t.Parallel()
	got := SafeHeaders(http.Header{"Authorization": {"a"}, "X-Api-Key": {"b"}, "Cookie": {"c"}, "Anthropic-Beta": {"d", "e"}})
	if fmt.Sprint(got) != "map[anthropic-beta:d, e]" {
		t.Fatal(got)
	}
}
