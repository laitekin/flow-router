package plugin

import (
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

type memRepo struct {
	rows []storage.GatewayPlugin
	err  error
}

func (r *memRepo) List() ([]storage.GatewayPlugin, error) { return r.rows, r.err }
func (r *memRepo) Save(string, bool, []Target) error      { return errors.New("not used") }

var hetune = Target{SourceKind: "provider", SourceID: 1}

func newTestManager(t *testing.T, plugins ...Plugin) *Manager {
	t.Helper()
	if len(plugins) == 0 {
		plugins = Builtin()
	}
	m := NewManager(&memRepo{rows: []storage.GatewayPlugin{{
		PluginKey: plugins[0].Manifest().ID, Enabled: true, TargetsJSON: `[{"source_kind":"provider","source_id":1}]`,
	}}}, plugins, nil)
	if err := m.Reload(); err != nil {
		t.Fatal(err)
	}
	return m
}

func through(t *testing.T, m *Manager, in io.Reader) string {
	t.Helper()
	out, err := io.ReadAll(m.WrapStream(hetune, protocol.KindAnthropic, io.NopCloser(in)))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func stats(t *testing.T, m *Manager) TargetStats {
	t.Helper()
	list, err := m.List()
	if err != nil || len(list) != 1 || len(list[0].Stats) != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	return list[0].Stats[0]
}

func TestSSEDedupe(t *testing.T) {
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
	pr, pw := io.Pipe()
	defer pw.Close()
	body := newTestManager(t).WrapStream(hetune, protocol.KindAnthropic, pr)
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
	boom := errors.New("connection reset")
	body := newTestManager(t).WrapStream(hetune, protocol.KindAnthropic,
		io.NopCloser(io.MultiReader(strings.NewReader(twice(msgStart)+"event: con"), iotest.ErrReader(boom))))
	out, err := io.ReadAll(body)
	if !errors.Is(err, boom) || string(out) != msgStart+"event: con" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestWrapStreamOnlyTouchesBoundUpstreams(t *testing.T) {
	src := io.NopCloser(strings.NewReader(""))
	m := newTestManager(t)
	if m.WrapStream(Target{SourceKind: "monitor", SourceID: 1}, protocol.KindAnthropic, src) != src {
		t.Fatal("没绑定的上游不该经过插件")
	}
	if m.WrapStream(hetune, protocol.KindOpenAIChat, src) != src {
		t.Fatal("插件没声明的协议不该经过插件")
	}
	if (*Manager)(nil).WrapStream(hetune, protocol.KindAnthropic, src) != src {
		t.Fatal("没有插件管理器时应原样返回")
	}
	m.repo.(*memRepo).rows[0].Enabled = false
	if err := m.Reload(); err != nil {
		t.Fatal(err)
	}
	if m.WrapStream(hetune, protocol.KindAnthropic, src) != src {
		t.Fatal("停用后不该经过插件")
	}
}

func TestStatsShowWhenUpstreamIsFixed(t *testing.T) {
	m := newTestManager(t)
	through(t, m, strings.NewReader(twice(msgStart, delta("好"), msgStop)))
	if s := stats(t, m); s.Checked != 1 || s.Affected != 1 || s.DroppedEvents != 3 || s.CleanStreak != 0 || s.LastAffectedAt == nil {
		t.Fatalf("stats=%+v", s)
	}
	for range 2 {
		through(t, m, strings.NewReader(msgStart+delta("好")+msgStop))
	}
	through(t, m, strings.NewReader("event: error\ndata: {}\n\n")) // 直接报错不算正常
	if s := stats(t, m); s.Checked != 3 || s.Affected != 1 || s.CleanStreak != 2 {
		t.Fatalf("stats=%+v", s)
	}
}

func TestReloadFailureKeepsCurrentPlugins(t *testing.T) {
	m := newTestManager(t)
	m.repo.(*memRepo).err = errors.New("db down")
	if m.Reload() == nil {
		t.Fatal("want error")
	}
	if got := through(t, m, strings.NewReader(twice(msgStart))); got != msgStart {
		t.Fatalf("got %q", got)
	}
}

type panicky struct{ sseDedupe }

func (panicky) NewStreamFilter() StreamFilter { return panicky{} }
func (panicky) Filter(Event) (bool, Verdict)  { panic("boom") }

func TestPanickingPluginPassesStreamThrough(t *testing.T) {
	m := newTestManager(t, panicky{})
	in := twice(msgStart, delta("好"))
	if got := through(t, m, strings.NewReader(in)); got != in {
		t.Fatalf("got %q", got)
	}
	if s := stats(t, m); s.LastError != "boom" {
		t.Fatalf("stats=%+v", s)
	}
}
