package channel

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fetchFrom(t *testing.T, typ storage.ChannelType, routes map[string]string) (string, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := routes[r.URL.Path]; ok {
			fmt.Fprint(w, body)
			return
		}
		// 单页应用：任何未知路径都返回首页 HTML 和 200
		fmt.Fprint(w, "<!doctype html><html><head></head></html>")
	}))
	t.Cleanup(srv.Close)
	site, _ := url.Parse(srv.URL + "/")
	client, err := newIconClient(site, "")
	if err != nil {
		t.Fatal(err)
	}
	return fetchSiteIcon(context.Background(), client, site, typ)
}

func TestSiteIconPrefersConfiguredLogoAndShrinksIt(t *testing.T) {
	logo := "data:image/png;base64," + base64.StdEncoding.EncodeToString(testPNG(t, 400, 200))
	icon, err := fetchFrom(t, storage.ChannelTypeSub2API, map[string]string{
		"/api/v1/settings/public": `{"data":{"site_logo":"` + logo + `"}}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(icon, "data:image/png;base64,"))
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 96 || b.Dy() != 48 {
		t.Fatalf("size = %v", b)
	}
	if r, g, b, a := img.At(40, 20).RGBA(); r>>8 != 200 || g>>8 != 100 || b>>8 != 50 || a>>8 != 255 {
		t.Fatalf("color changed: %d %d %d %d", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestSiteIconFallsBackToLinkThenFavicon(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg"/>`
	icon, err := fetchFrom(t, storage.ChannelTypeNewAPI, map[string]string{
		"/":          `<link rel="mask-icon" href="/mask.svg"><link href='/brand.svg' rel='shortcut icon'>`,
		"/brand.svg": svg,
	})
	if err != nil || !strings.HasPrefix(icon, "data:image/svg+xml;base64,") {
		t.Fatalf("link icon = %q, %v", icon, err)
	}
	icon, err = fetchFrom(t, storage.ChannelTypeNewAPI, map[string]string{"/favicon.ico": string(testPNG(t, 16, 16))})
	if err != nil || !strings.HasPrefix(icon, "data:image/png;base64,") {
		t.Fatalf("favicon = %q, %v", icon, err)
	}
}

func TestSiteIconRejectsHTMLServedAsFavicon(t *testing.T) {
	if _, err := fetchFrom(t, storage.ChannelTypeSub2API, nil); !errors.Is(err, ErrNoSiteIcon) {
		t.Fatalf("err = %v", err)
	}
}

func TestSiteIconBlocksInternalAddressesChosenByUpstream(t *testing.T) {
	hit := false
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		_, _ = w.Write(testPNG(t, 8, 8))
	}))
	defer internal.Close()
	// 站点用 localhost 访问（受信），图标却指向 127.0.0.1：主机名不同，应按内网地址拦下
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"data":{"logo":%q}}`, internal.URL+"/logo.png")
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL, http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	site, _ := url.Parse(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/")
	client, _ := newIconClient(site, "")
	if _, err := fetchSiteIcon(context.Background(), client, site, storage.ChannelTypeNewAPI); err == nil || hit {
		t.Fatalf("internal address reached: hit=%v err=%v", hit, err)
	}
}

func TestIsPublicIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.0.0.1": false, "172.18.0.5": false, "169.254.169.254": false,
		"100.100.100.200": false, "0.0.0.0": false, "::1": false, "fd00::1": false, "::ffff:10.0.0.1": false,
	} {
		if got := isPublicIP(net.ParseIP(ip)); got != want {
			t.Errorf("%s = %v", ip, got)
		}
	}
}

func TestDecodeDataURL(t *testing.T) {
	for in, want := range map[string]string{
		"data:image/svg+xml,%3Csvg%20a%3D%22+%22%3E": `<svg a="+">`,
		"data:text/plain;base64,aGk=":                "hi",
		"data:text/plain;charset=utf-8;base64,aGk=":  "hi",
	} {
		got, err := decodeDataURL(in)
		if err != nil || string(got) != want {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
	if _, err := decodeDataURL("data:broken"); err == nil {
		t.Error("malformed url accepted")
	}
}
