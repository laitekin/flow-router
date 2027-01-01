package netq

import (
	"net/netip"
	"testing"
)

func TestLocate(t *testing.T) {
	for ip, want := range map[string]Place{
		"202.96.209.133":  {"上海", "电信"},
		"::ffff:1.0.8.1":  {"广东", "电信"},
		"211.136.192.6":   {"广东", "移动"},
		"2001:250:400::1": {"北京", "教育网"},
		"8.8.8.8":         {},
		"127.0.0.1":       {},
		"2606:4700::1":    {},
		"0.0.0.0":         {},
		"255.255.255.255": {},
	} {
		if got := Locate(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s = %+v, want %+v", ip, got, want)
		}
	}
	list := regions().v4
	for i := 1; i < len(list); i++ {
		if list[i-1].to.Compare(list[i].from) >= 0 {
			t.Fatalf("segments overlap at %v", list[i].from)
		}
	}
}
