package channel

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
)

func shopsFrom(t *testing.T, c *storage.Channel, settings string, notes ...string) []Shop {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, settings) }))
	t.Cleanup(srv.Close)
	site, _ := url.Parse(srv.URL + "/")
	client, err := newIconClient(site, "")
	if err != nil {
		t.Fatal(err)
	}
	// 外站一律不真的访问
	client.Transport = onlyHost{site.Host, client.Transport}
	return findShops(context.Background(), client, site, c, notes)
}

type onlyHost struct {
	host string
	next http.RoundTripper
}

func (o onlyHost) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != o.host {
		return nil, fmt.Errorf("blocked %s", r.URL.Host)
	}
	return o.next.RoundTrip(r)
}

func TestShopsComeFromTheSiteMenu(t *testing.T) {
	c := &storage.Channel{Type: storage.ChannelTypeSub2API}
	got := shopsFrom(t, c, `{"data":{"custom_menu_items":[
		{"label":"生图中心","url":"https://image.example.com"},
		{"label":"余额购买地址","url":"https://catfk.com/shop/A1"},
		{"label":"充值说明","url":"md:recharge"},
		{"label":"备用","url":"https://catfk.com/shop/B2"}]}}`, "旧公告 https://catfk.com/shop/OLD")
	if len(got) != 2 || got[0].Title != "余额购买地址" || got[1].URL != "https://catfk.com/shop/B2" || !got[0].Embeddable {
		t.Fatalf("shops = %+v", got)
	}
}

func TestShopsFallBackToAnnouncements(t *testing.T) {
	c := &storage.Channel{Type: storage.ChannelTypeSub2API}
	got := shopsFrom(t, c, `{"data":{}}`, "买卡 https://catfk.com/shop/A1，群 https://t.me/x", "再发一次 https://catfk.com/shop/A1")
	if len(got) != 1 || got[0].URL != "https://catfk.com/shop/A1" {
		t.Fatalf("shops = %+v", got)
	}
	if got := shopsFrom(t, c, `not json`, "官网 https://example.com/shop/1"); got != nil {
		t.Fatalf("unknown links were taken for shops: %+v", got)
	}
}

func TestShopsPreferTheChannelsOwnAddress(t *testing.T) {
	c := &storage.Channel{Type: storage.ChannelTypeNewAPI, RechargeURL: "http://shop.example.com/a"}
	got := shopsFrom(t, c, `{"data":{"top_up_link":"https://shop.example.com/b"}}`)
	if len(got) != 2 || got[0].URL != c.RechargeURL || got[0].Embeddable || !got[1].Embeddable {
		t.Fatalf("shops = %+v", got)
	}
}

func TestFramingAllowed(t *testing.T) {
	for _, tc := range []struct {
		name, xfo, csp string
		want           bool
	}{
		{"nothing said", "", "", true},
		{"denied", "DENY", "", false},
		{"same origin", "SAMEORIGIN", "", false},
		{"other policies", "", "default-src 'self'; img-src *", true},
		{"ancestors none", "", "default-src *; frame-ancestors 'none'", false},
		{"listed sites", "", "frame-ancestors 'self' https://a.com", false},
		{"ancestors win", "DENY", "frame-ancestors *", true},
	} {
		h := http.Header{}
		if tc.xfo != "" {
			h.Set("X-Frame-Options", tc.xfo)
		}
		if tc.csp != "" {
			h.Set("Content-Security-Policy", tc.csp)
		}
		if framingAllowed(h) != tc.want {
			t.Errorf("%s: want %v", tc.name, tc.want)
		}
	}
}
