package collect

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/netq"
)

func line(ts, dur float64, remote, client, uri, headers string, status int) string {
	return fmt.Sprintf(`{"level":"info","ts":%f,"msg":"handled request","request":{"remote_ip":"%s","remote_port":"5555","client_ip":"%s","proto":"HTTP/2.0","method":"POST","uri":"%s","headers":{%s}},"duration":%f,"size":10,"status":%d}`,
		ts, remote, client, uri, headers, dur, status)
}

const cfHeaders = `"Cf-Ray":["abc123-AMS"],"Cf-Ipcountry":["CN"],"X-User-Rtt":["231"],"X-Api-Key":["sk-secret"]`

func TestParseLine(t *testing.T) {
	s, peer, ok := parseLine([]byte(line(1000.5, 2.5, "::ffff:172.71.1.2", "180.164.1.2", "/v1/messages?key=sk-secret", cfHeaders, 200)))
	if !ok || s.Entry != netq.EntryCF || s.Colo != "AMS" || s.Country != "CN" || s.EdgeRTT != 231 || s.IP != "180.164.1.2" || s.AtMS != 998000 || s.DurationMS != 2500 {
		t.Fatalf("sample = %+v ok = %v", s, ok)
	}
	if peer != netip.MustParseAddrPort("172.71.1.2:5555") {
		t.Fatalf("peer = %v", peer)
	}
	if raw, _ := json.Marshal(s); strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "messages") {
		t.Fatalf("a secret or path was kept: %s", raw)
	}
	// 直连用户自己塞的 Cloudflare 请求头不算数
	s, _, ok = parseLine([]byte(line(1000, 1, "180.164.1.2", "180.164.1.2", "/v1/messages", cfHeaders, 0)))
	if !ok || s.Entry != netq.EntryDirect || s.Colo != "" || s.EdgeRTT != 0 || !s.Aborted {
		t.Fatalf("direct = %+v", s)
	}
	for _, bad := range []string{"", "{}", "not json", line(1000, 1, "1.1.1.1", "1.1.1.1", "/admin/users", "", 200), line(1000, 1, "x", "1.1.1.1", "/v1/x", "", 200)} {
		if _, _, ok := parseLine([]byte(bad)); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestOnlyInferenceCounts(t *testing.T) {
	for _, c := range []struct {
		method, uri string
		status      int
		want        bool
	}{
		{"POST", "/v1/messages?beta=true", 200, true}, {"POST", "/responses", 200, true}, {"POST", "/v1/responses/compact", 200, true},
		{"POST", "/chat/completions", 499, true}, {"POST", "/v1/images/generations", 502, true}, {"POST", "/antigravity/v1/messages", 200, true},
		{"POST", "/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse", 200, true},
		{"GET", "/responses", 101, true}, {"GET", "/v1/responses", 101, true}, // WebSocket
		{"GET", "/v1/responses", 401, false}, {"GET", "/v1/usage", 200, false}, {"GET", "/v1/models", 200, false}, {"GET", "/v1beta/models", 200, false},
		{"GET", "/v1/sub2api/billing", 200, false}, {"OPTIONS", "/v1/images/generations", 204, false}, {"GET", "/chat/index.html", 200, false},
		{"POST", "/v1/messages/count_tokens?beta=true", 200, false}, {"POST", "/v1beta/models/gemini-3-pro:countTokens", 200, false}, {"POST", "/v1/alpha/search", 200, false},
		{"POST", "/api/v1/auth/login", 200, false}, {"POST", "/admin?next=/v1/messages", 200, false},
	} {
		raw := strings.Replace(line(1000, 1, "180.164.1.2", "180.164.1.2", c.uri, "", c.status), `"method":"POST"`, `"method":"`+c.method+`"`, 1)
		if _, _, ok := parseLine([]byte(raw)); ok != c.want {
			t.Errorf("%s %s %d counted = %v, want %v", c.method, c.uri, c.status, ok, c.want)
		}
	}
}

func TestConnectionNumbersBelongToTheRequest(t *testing.T) {
	peer := netip.MustParseAddrPort("180.164.1.2:5555")
	t0 := time.UnixMilli(1_000_000)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	table := connTable{}
	add := func(s int, cookie uint64, rtt float64, segs, retrans int64) {
		table.add(at(s), []socket{{peer: peer, cookie: cookie, point: point{rtt: rtt, min: 150, segs: segs, retrans: retrans}}})
	}
	get := func(from, seconds int) netq.Sample {
		s := netq.Sample{AtMS: at(from).UnixMilli(), DurationMS: int64(seconds) * 1000}
		table.fill(peer, &s)
		return s
	}
	add(1, 1, 160, 10, 0)
	add(3, 1, 170, 100, 2)
	if s := get(0, 4); s.Segments != 100 || s.Retrans != 2 || s.TCPMinRTT != 150 {
		t.Fatalf("a new connection counts from zero: %+v", s)
	}
	add(60, 1, 300, 200, 2)
	add(62, 1, 320, 260, 8)
	add(64, 1, 310, 300, 12)
	if s := get(59, 5); s.TCPRTT != 310 || s.Segments != 200 || s.Retrans != 10 {
		t.Fatalf("only what happened during this request: %+v", s)
	}
	// 一闪而过的请求用附近的延迟，但不知道丢没丢包
	if s := get(90, 0); s.TCPRTT != 310 || s.Segments != 0 {
		t.Fatalf("short request = %+v", s)
	}
	if s := get(300, 0); s.TCPRTT != 0 {
		t.Fatalf("old numbers were used: %+v", s)
	}
	// 连接刚建好就答完了，稍后才采到
	if s := get(-20, 0); s.TCPRTT != 160 || s.Segments != 0 {
		t.Fatalf("sampled just after = %+v", s)
	}
	// 端口被另一条连接重用
	add(400, 2, 20, 5, 0)
	if s := get(399, 2); s.TCPRTT != 20 || s.Segments != 5 {
		t.Fatalf("reused port = %+v", s)
	}
	table.add(at(2000), nil)
	if len(table) != 0 {
		t.Fatal("closed connections are kept forever")
	}
}

func TestTailFollowsRotationAndResumes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	write := func(s string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_, _ = f.WriteString(s)
	}
	var got []string
	read := func(tl *tail) string {
		got = nil
		if err := tl.read(func(b []byte) { got = append(got, string(b)) }); err != nil {
			t.Fatal(err)
		}
		return strings.Join(got, ",")
	}
	write("old\n")
	tl, err := openTail(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	write("one\ntw")
	if s := read(tl); s != "one" {
		t.Fatal(s)
	}
	at := tl.position()
	write("o\n")
	if s := read(tl); s != "two" {
		t.Fatal(s)
	}
	// 重启后从没读完的那一行接着读
	again, err := openTail(path, &at)
	if err != nil {
		t.Fatal(err)
	}
	if s := read(again); s != "two" {
		t.Fatal(s)
	}
	write("three\n")
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	if s := read(tl); s != "three" {
		t.Fatal(s)
	}
	write("four\n")
	if s := read(tl); s != "four" {
		t.Fatal(s)
	}
}

// 整个流程：补历史、跟新日志、服务端坏掉时先攒着、恢复后一条不多一条不少。
func TestCollectorDeliversEverythingOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub2api.log")
	now := float64(time.Now().UnixMilli()) / 1000
	old, err := os.Create(filepath.Join(dir, "sub2api-2026-12-30T00-00-00.000-size.log.gz"))
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(old)
	fmt.Fprintln(z, line(now-3600, 1, "172.71.1.2", "180.164.1.2", "/v1/a", cfHeaders, 200))
	fmt.Fprintln(z, line(now-30*86400, 1, "172.71.1.2", "180.164.1.2", "/v1/a", cfHeaders, 200)) // 太早
	z.Close()
	old.Close()
	if err := os.WriteFile(path, []byte(line(now-60, 1, "172.71.1.2", "180.164.1.3", "/v1/a", cfHeaders, 200)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	seen, down, refused := map[string]int{}, true, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			refused++
		}
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		z, _ := gzip.NewReader(r.Body)
		var b netq.Batch
		_ = json.NewDecoder(z).Decode(&b)
		for _, s := range b.Samples {
			seen[s.ID]++
		}
	}))
	defer srv.Close()
	c := New(Config{Logs: []string{path}, Port: 1, URL: srv.URL, Token: "tok", StateDir: filepath.Join(dir, "state"), Backfill: 24 * time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := os.MkdirAll(c.spoolDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	c.start()
	if c.upload(context.Background()) == nil {
		t.Fatal("a failed upload looked fine")
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	fmt.Fprintln(f, line(now, 1, "180.164.1.4", "180.164.1.4", "/v1/b", "", 200))
	f.Close()
	c.readLogs()
	c.match(time.Now())
	if len(c.fresh) != 1 {
		t.Fatal("did not wait for the connection to be sampled")
	}
	c.match(time.Now().Add(time.Minute))
	c.spool()
	mu.Lock()
	down = false
	mu.Unlock()
	for range 2 {
		if err := c.upload(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 3 || refused != 0 {
		t.Fatalf("seen = %v refused = %d", seen, refused)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("%s was sent %d times", id, n)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(c.spoolDir(), "*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestReadSockets(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip()
	}
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(addr, func(t *testing.T) {
			l, err := net.Listen("tcp", addr)
			if err != nil {
				t.Skip("no loopback for", addr)
			}
			defer l.Close()
			client, err := net.Dial("tcp", l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			server, err := l.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer server.Close()
			_, _ = server.Write([]byte("hello"))
			_, _ = io.ReadFull(client, make([]byte, 5))
			list, err := readSockets(uint16(l.Addr().(*net.TCPAddr).Port))
			if err != nil {
				t.Skip("netlink not available here:", err)
			}
			want := client.LocalAddr().(*net.TCPAddr).AddrPort()
			found := false
			for _, s := range list {
				found = found || (s.peer == want && s.point.rtt > 0 && s.point.segs >= 1 && s.cookie != 0)
			}
			if !found || len(list) != 1 {
				t.Fatalf("%s: want peer %v, got %+v", addr, want, list)
			}
		})
	}
}
