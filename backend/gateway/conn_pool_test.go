package gateway

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type countedServer struct {
	*httptest.Server
	dials atomic.Int32
	conns sync.Map
}

func newCountedServer(t *testing.T, h http.HandlerFunc) *countedServer {
	t.Helper()
	s := &countedServer{}
	s.Server = httptest.NewUnstartedServer(h)
	s.Config.ConnState = func(c net.Conn, state http.ConnState) {
		if state == http.StateNew {
			s.dials.Add(1)
			s.conns.Store(c, true)
		}
	}
	s.Start()
	t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	return s
}

func (s *countedServer) post(t *testing.T, client *http.Client, body string) string {
	t.Helper()
	resp, err := client.Post(s.URL, "text/plain", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func echo(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(w, r.Body) }

func TestConnPoolReusesFinishedConnections(t *testing.T) {
	s, pool := newCountedServer(t, echo), &connPool{}
	for i := range 5 {
		client := &http.Client{Transport: pool.forProxy("")}
		if got := s.post(t, client, fmt.Sprint(i)); got != fmt.Sprint(i) {
			t.Fatalf("got %q", got)
		}
	}
	if n := s.dials.Load(); n != 1 {
		t.Fatalf("dialled %d times, want 1", n)
	}
}

func TestConnPoolNeverSharesABusyConnection(t *testing.T) {
	var inflight sync.WaitGroup
	inflight.Add(8)
	s, pool := newCountedServer(t, func(w http.ResponseWriter, r *http.Request) { inflight.Done(); inflight.Wait(); echo(w, r) }), &connPool{}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.post(t, &http.Client{Transport: pool.forProxy("")}, fmt.Sprint(i))
		}()
	}
	wg.Wait()
	if n := s.dials.Load(); n != 8 {
		t.Fatalf("8 concurrent requests used %d connections", n)
	}
}

// 上游关掉了空闲连接：对用户来说应当毫无感觉，请求体也要完整重发。
func TestConnPoolReplacesConnectionClosedByUpstream(t *testing.T) {
	s, pool := newCountedServer(t, echo), &connPool{}
	client := &http.Client{Transport: pool.forProxy("")}
	for i := range 20 {
		if got := s.post(t, client, fmt.Sprintf("body-%d", i)); got != fmt.Sprintf("body-%d", i) {
			t.Fatalf("got %q", got)
		}
		s.conns.Range(func(c, _ any) bool { _ = c.(net.Conn).Close(); s.conns.Delete(c); return true })
	}
}

// 新连接上的失败是真故障，不能悄悄重发。
func TestConnPoolDoesNotRetryFreshConnection(t *testing.T) {
	var hits atomic.Int32
	s, pool := newCountedServer(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		c, _, _ := w.(http.Hijacker).Hijack()
		_ = c.Close()
	}), &connPool{}
	if _, err := (&http.Client{Transport: pool.forProxy("")}).Post(s.URL, "text/plain", bytes.NewReader([]byte("x"))); err == nil {
		t.Fatal("want an error")
	}
	if hits.Load() != 1 {
		t.Fatalf("request was sent %d times", hits.Load())
	}
}

func TestConnPoolDropsStalledAndOldConnections(t *testing.T) {
	var stall atomic.Bool
	stall.Store(true)
	s, pool := newCountedServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, "start")
		w.(http.Flusher).Flush()
		if stall.Load() {
			<-r.Context().Done()
		}
	}), &connPool{}
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader([]byte("x")))
	resp, err := (&http.Client{Transport: pool.forProxy("")}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = resp.Body.Read(make([]byte, 5))
	time.Sleep(connQuietLimit + 100*time.Millisecond)
	cancel()
	_ = resp.Body.Close()
	if len(pool.idle) != 0 {
		t.Fatal("a stalled connection went back to the pool")
	}

	stall.Store(false)
	s.post(t, &http.Client{Transport: pool.forProxy("")}, "y")
	for key := range pool.idle {
		if pool.take(key, time.Now().Add(connIdleLimit)) != nil {
			t.Fatal("an old connection was handed out")
		}
	}
}

func TestConnPoolSeparatesProxies(t *testing.T) {
	s, pool := newCountedServer(t, echo), &connPool{}
	s.post(t, &http.Client{Transport: pool.forProxy("")}, "a")
	if pool.take("http://proxy:1|"+s.URL, time.Now()) != nil || pool.take("|"+s.URL, time.Now()) == nil {
		t.Fatal("connections must be kept apart by proxy")
	}
}
