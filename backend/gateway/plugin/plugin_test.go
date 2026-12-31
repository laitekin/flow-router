package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	msgStart  = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\"}}\n\n"
	ping      = "event: ping\ndata: {\"type\":\"ping\"}\n\n"
	blockOpen = "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0}\n\n"
	msgStop   = "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
)

func delta(text string) string {
	return fmt.Sprintf("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":%q}}\n\n", text)
}

func twice(events ...string) string {
	var b strings.Builder
	for _, ev := range events {
		b.WriteString(ev + ev)
	}
	return b.String()
}

// plainCipher 测试用，只做标记，便于确认写库前确实加密过。
type plainCipher struct{}

func (plainCipher) Encrypt(s string) (string, error) { return "enc:" + s, nil }
func (plainCipher) Decrypt(s string) (string, error) { return strings.TrimPrefix(s, "enc:"), nil }

var (
	hetune = Binding{Kind: BindProvider, ID: 1}
	info   = Info{
		Group: Ref{ID: 7, Name: "Claude"}, Key: Ref{ID: 9}, Upstream: &Upstream{Kind: BindProvider, ID: 1, Name: "河图"},
		Protocol: protocol.KindAnthropic, UpstreamProtocol: protocol.KindAnthropic, Model: "claude-opus-5-6",
	}
)

func newManager(t *testing.T, builtin ...Plugin) *Manager {
	t.Helper()
	db, cleanup, err := storage.OpenTestDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	return NewManager(Deps{Repo: storage.NewGatewayPlugins(db), Cipher: plainCipher{}, Builtin: builtin})
}

func enable(t *testing.T, m *Manager, id string, config map[string]any, bindings ...Binding) {
	t.Helper()
	if len(bindings) == 0 {
		bindings = []Binding{{Kind: BindAll}}
	}
	if err := m.Save(id, Settings{Enabled: true, Bindings: bindings, Config: config}); err != nil {
		t.Fatal(err)
	}
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	m := newManager(t, Builtin()...)
	enable(t, m, SSEDedupeID, nil, hetune)
	return m
}

func through(t *testing.T, m *Manager, in io.Reader) string {
	t.Helper()
	out, err := io.ReadAll(m.WrapStream(context.Background(), &info, io.NopCloser(in)))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func status(t *testing.T, m *Manager, id string) Status {
	t.Helper()
	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range list {
		if st.ID == id {
			return st
		}
	}
	t.Fatalf("没有插件 %s", id)
	return Status{}
}

func TestSSEDedupe(t *testing.T) {
	t.Parallel()
	big := delta(strings.Repeat("长", 50_000)) // 比读缓冲大
	cases := []struct{ name, in, want string }{
		{"每个事件发两遍", twice(msgStart, blockOpen, delta("先看"), delta("清"), msgStop), msgStart + blockOpen + delta("先看") + delta("清") + msgStop},
		{"落单的事件保留", twice(msgStart) + ping + twice(blockOpen, delta("好")) + msgStop, msgStart + ping + blockOpen + delta("好") + msgStop},
		{"模型真的重复时留两遍", twice(msgStart, delta("哈"), delta("哈"), msgStop), msgStart + delta("哈") + delta("哈") + msgStop},
		{"ping 插在一对中间", msgStart + ping + msgStart + delta("好") + ping + delta("好"), msgStart + ping + delta("好") + ping},
		{"两份的消息 ID 不同", msgStart + strings.Replace(msgStart, "m1", "m2", 1) + twice(delta("好")), msgStart + delta("好")},
		{"没有 event 行", twice("data: {\"type\":\"message_start\"}\n\n", "data: {\"type\":\"x\"}\n\n"), "data: {\"type\":\"message_start\"}\n\ndata: {\"type\":\"x\"}\n\n"},
		{"CRLF", strings.ReplaceAll(twice(msgStart, delta("好")), "\n", "\r\n"), strings.ReplaceAll(msgStart+delta("好"), "\n", "\r\n")},
		{"超过读缓冲的长行", twice(msgStart, big), msgStart + big},
		{"末尾没有空行", twice(msgStart) + msgStop + strings.TrimSpace(msgStop), msgStart + msgStop},
		{"正常的流原样放行", msgStart + ping + blockOpen + delta("哈") + delta("哈") + msgStop, msgStart + ping + blockOpen + delta("哈") + delta("哈") + msgStop},
		{"直接报错的流原样放行", twice("event: error\ndata: {}\n\n"), twice("event: error\ndata: {}\n\n")},
		{"注释原样放行", ": hi\n\n" + twice(msgStart), ": hi\n\n" + msgStart},
		{"空响应", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := through(t, newTestManager(t), strings.NewReader(tc.in)); got != tc.want {
				t.Fatalf("got  %.300q\nwant %.300q", got, tc.want)
			}
		})
	}
	t.Run("一个字节一个字节地到", func(t *testing.T) {
		if got := through(t, newTestManager(t), iotest.OneByteReader(strings.NewReader(cases[0].in))); got != cases[0].want {
			t.Fatalf("got %q", got)
		}
	})
}

// 每个事件一到就要发出去，不能等第二份。
func TestWrapStreamDoesNotDelayEvents(t *testing.T) {
	t.Parallel()
	pr, pw := io.Pipe()
	defer pw.Close()
	body := newTestManager(t).WrapStream(context.Background(), &info, pr)
	buf := make([]byte, 4096)
	for _, ev := range []string{msgStart + msgStart + blockOpen, blockOpen + delta("好")} {
		go io.WriteString(pw, ev)
		want := map[bool]string{true: msgStart, false: delta("好")}[strings.HasPrefix(ev, msgStart)]
		n, err := body.Read(buf)
		if err != nil || string(buf[:n]) != want {
			t.Fatalf("got %q err=%v", buf[:n], err)
		}
		if strings.HasPrefix(ev, msgStart) {
			if n, _ = body.Read(buf); string(buf[:n]) != blockOpen {
				t.Fatalf("got %q", buf[:n])
			}
		}
	}
}

func TestWrapStreamKeepsReadError(t *testing.T) {
	t.Parallel()
	boom := errors.New("connection reset")
	body := newTestManager(t).WrapStream(context.Background(), &info,
		io.NopCloser(io.MultiReader(strings.NewReader(twice(msgStart)+"event: con"), iotest.ErrReader(boom))))
	out, err := io.ReadAll(body)
	if !errors.Is(err, boom) || string(out) != msgStart+"event: con" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestOnlyBoundRequestsReachPlugins(t *testing.T) {
	t.Parallel()
	src := io.NopCloser(strings.NewReader(""))
	m := newTestManager(t)
	wrapped := func(change func(*Info)) bool {
		i := info
		change(&i)
		return m.WrapStream(context.Background(), &i, src) != src
	}
	if !wrapped(func(*Info) {}) {
		t.Fatal("绑定的上游应经过插件")
	}
	if wrapped(func(i *Info) { i.Upstream = &Upstream{Kind: BindMonitor, ID: 1} }) {
		t.Fatal("没绑定的上游不该经过插件")
	}
	if wrapped(func(i *Info) { i.UpstreamProtocol = protocol.KindOpenAIChat }) {
		t.Fatal("插件没声明的协议不该经过插件")
	}
	enable(t, m, SSEDedupeID, nil, Binding{Kind: BindGroup, ID: 7})
	if !wrapped(func(*Info) {}) || wrapped(func(i *Info) { i.Group.ID = 8 }) {
		t.Fatal("绑定网关组时应只看网关组")
	}
	if err := m.Save(SSEDedupeID, Settings{Bindings: []Binding{hetune}}); err != nil {
		t.Fatal(err)
	}
	if wrapped(func(*Info) {}) || !m.Idle() || !(*Manager)(nil).Idle() {
		t.Fatal("停用后不该经过插件")
	}
}

func TestUpstreamStatsShowWhenUpstreamIsFixed(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	stats := func() UpstreamStats { return status(t, m, SSEDedupeID).Upstreams[0] }
	through(t, m, strings.NewReader(twice(msgStart, delta("好"), msgStop)))
	if s := stats(); s.Checked != 1 || s.Affected != 1 || s.ChangedEvents != 3 || s.CleanStreak != 0 || s.LastAffectedAt == nil {
		t.Fatalf("stats=%+v", s)
	}
	for range 2 {
		through(t, m, strings.NewReader(msgStart+delta("好")+msgStop))
	}
	through(t, m, strings.NewReader("event: error\ndata: {}\n\n")) // 直接报错不算正常
	if s := stats(); s.Checked != 3 || s.Affected != 1 || s.CleanStreak != 2 {
		t.Fatalf("stats=%+v", s)
	}
}

type brokenRepo struct{ Repository }

func (brokenRepo) List() ([]storage.GatewayPlugin, error) { return nil, errors.New("db down") }

func TestReloadFailureKeepsCurrentPlugins(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	m.Repo = brokenRepo{m.Repo}
	if m.Reload() == nil {
		t.Fatal("want error")
	}
	if got := through(t, m, strings.NewReader(twice(msgStart))); got != msgStart {
		t.Fatalf("got %q", got)
	}
}

type panicky struct{ sseDedupe }

func (panicky) Open(Host) (Hooks, error) {
	return Hooks{Stream: func(context.Context, *Info) (StreamFilter, error) { return panicky{}, nil }}, nil
}
func (panicky) Filter(Event) ([]Event, Verdict, error) { panic("boom") }

func TestPanickingPluginPassesStreamThrough(t *testing.T) {
	t.Parallel()
	m := newManager(t, panicky{})
	enable(t, m, SSEDedupeID, nil)
	in := twice(msgStart, delta("好"))
	if got := through(t, m, strings.NewReader(in)); got != in {
		t.Fatalf("got %q", got)
	}
	if s := status(t, m, SSEDedupeID).Stats; s.Failures != 1 || !strings.Contains(s.LastError, "boom") {
		t.Fatalf("stats=%+v", s)
	}
}
