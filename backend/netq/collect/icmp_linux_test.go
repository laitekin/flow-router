package collect

import (
	"context"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func threads(t *testing.T) string {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, "Threads:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func TestPingLoopback(t *testing.T) {
	addr := netip.MustParseAddr("127.0.0.1")
	echoes, err := ping(context.Background(), addr, 0, 3, 20*time.Millisecond, time.Second)
	if err != nil {
		t.Skip("这台机器不让普通权限发 ping：", err)
	}
	for _, e := range echoes {
		if !e.arrived || e.from != addr || e.rtt <= 0 || e.rtt > 500*time.Millisecond {
			t.Fatalf("echoes = %+v", echoes)
		}
	}
	hops, err := newProber(slog.New(slog.NewTextHandler(io.Discard, nil))).route(context.Background(), addr, 2)
	if err != nil || len(hops) != 1 || hops[0].IP != "127.0.0.1" {
		t.Fatalf("hops = %+v %v", hops, err)
	}
	if _, err := ping(context.Background(), netip.MustParseAddr("::1"), 0, 1, 0, 0); err == nil {
		t.Fatal("IPv6 accepted")
	}
}

// systemd 给采集器最多 32 个线程，同时等几十个回应也不能每个占一个。
func TestWaitingDoesNotTakeThreads(t *testing.T) {
	addr := netip.MustParseAddr("192.0.2.1") // 保留地址，没人回
	if _, err := ping(context.Background(), addr, 0, 1, 0, time.Millisecond); err != nil {
		t.Skip(err)
	}
	done := make(chan struct{})
	for range 60 {
		go func() {
			_, _ = ping(context.Background(), addr, 5, 2, 200*time.Millisecond, 300*time.Millisecond)
			done <- struct{}{}
		}()
	}
	time.Sleep(150 * time.Millisecond)
	if n := threads(t); len(n) > 2 || n > "24" && len(n) == 2 {
		t.Fatalf("%s threads", n)
	}
	for range 60 {
		<-done
	}
}
