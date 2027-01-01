package netq

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/hex"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// regions.tsv.gz 中国大陆的 IP 段、省份和运营商，由 scripts/build-ip-regions.py 生成。
//
//go:embed regions.tsv.gz
var regionsGZ []byte

// Place 一个 IP 在哪、用谁家的网。不在大陆时两项都是空的。
type Place struct{ Province, ISP string }

type region struct {
	from, to netip.Addr
	place    Place
}

var regions = sync.OnceValue(func() (out struct{ v4, v6 []region }) {
	z, err := gzip.NewReader(bytes.NewReader(regionsGZ))
	if err != nil {
		panic(err)
	}
	seen := map[string]string{} // 省份和运营商来回就那么几十个，共用字符串
	same := func(s string) string {
		if v, ok := seen[s]; ok {
			return v
		}
		seen[strings.Clone(s)] = strings.Clone(s)
		return seen[s]
	}
	lines := bufio.NewScanner(z)
	for lines.Scan() {
		f := strings.Split(lines.Text(), "\t")
		r := region{hexAddr(f[0]), hexAddr(f[1]), Place{same(f[2]), same(f[3])}}
		if r.from.Is4() {
			out.v4 = append(out.v4, r)
		} else {
			out.v6 = append(out.v6, r)
		}
	}
	if err := lines.Err(); err != nil {
		panic(err)
	}
	return out
})

func hexAddr(s string) netip.Addr {
	raw, err := hex.DecodeString(s)
	a, ok := netip.AddrFromSlice(raw)
	if err != nil || !ok {
		panic(fmt.Sprintf("regions.tsv.gz: bad address %q", s))
	}
	return a
}

// Locate 查 IP 属于哪个省、哪家运营商。
func Locate(ip netip.Addr) Place {
	ip = ip.Unmap()
	list := regions().v6
	if ip.Is4() {
		list = regions().v4
	}
	i := sort.Search(len(list), func(i int) bool { return list[i].from.Compare(ip) > 0 }) - 1
	if i < 0 || list[i].to.Compare(ip) < 0 {
		return Place{}
	}
	return list[i].place
}
