package channel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	shopsFreshFor = 10 * time.Minute
	shopWorkers   = 6
	maxShops      = 4 // 每个渠道最多列几个
)

// Shop 上游卖兑换码的店铺。
type Shop struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	// Embeddable 为 false 表示对方明确禁止嵌入，只能新开标签页
	Embeddable bool `json:"embeddable"`
}

type shopCache struct {
	mu   sync.Mutex // 一次只查一遍：要访问所有渠道的站点
	at   time.Time
	list map[uint][]Shop
}

var (
	shopLabelRe = regexp.MustCompile(`卡密|兑换码|充值|购买|发卡|买卡`)
	// 公告里什么链接都有，只认已知卡网的店铺地址
	shopLinkRe = regexp.MustCompile(`https://(?:www\.)?catfk\.com/shop/[A-Za-z0-9_-]+`)
)

// Shops 各渠道的卡网店铺，按渠道 ID 索引，没有店铺的渠道不出现。
// 依次取：渠道设置里填的充值地址、站点菜单或设置里的购买链接；都没有时看公告。
func (s *Service) Shops(ctx context.Context, announcements []storage.UpstreamAnnouncement, refresh bool) (map[uint][]Shop, error) {
	s.shops.mu.Lock()
	defer s.shops.mu.Unlock()
	if !refresh && s.shops.list != nil && time.Since(s.shops.at) < shopsFreshFor {
		return s.shops.list, nil
	}
	channels, err := s.Channels.List()
	if err != nil {
		return nil, err
	}
	notes := map[uint][]string{}
	for _, a := range announcements {
		notes[a.ChannelID] = append(notes[a.ChannelID], a.Content, a.Link)
	}

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		out   = map[uint][]Shop{}
		slots = make(chan struct{}, shopWorkers)
	)
	for i := range channels {
		c := &channels[i]
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			if found := s.channelShops(ctx, c, notes[c.ID]); len(found) > 0 {
				mu.Lock()
				out[c.ID] = found
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil { // 页面已关掉，结果不全，不缓存
		return nil, err
	}
	s.shops.list, s.shops.at = out, time.Now()
	return out, nil
}

func (s *Service) channelShops(ctx context.Context, c *storage.Channel, notes []string) []Shop {
	site, err := url.Parse(strings.TrimRight(c.SiteURL, "/") + "/")
	if err != nil {
		return nil
	}
	proxyURL := ""
	if c.ProxyEnabled {
		if proxyURL, err = s.proxyURL(); err != nil {
			return nil
		}
	}
	// 和取图标一样：地址由上游决定，不允许连到内网
	client, err := newIconClient(site, proxyURL)
	if err != nil {
		return nil
	}
	defer client.CloseIdleConnections()
	return findShops(ctx, client, site, c, notes)
}

func findShops(ctx context.Context, client *http.Client, site *url.URL, c *storage.Channel, notes []string) []Shop {
	var out []Shop
	seen := map[string]bool{}
	add := func(title, link string) {
		u, err := url.Parse(strings.TrimSpace(link))
		// 站点自己的充值页要登录才能用，嵌进来也看不到东西
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.EqualFold(u.Hostname(), site.Hostname()) {
			return
		}
		if seen[u.String()] || len(out) >= maxShops {
			return
		}
		seen[u.String()] = true
		out = append(out, Shop{Title: title, URL: u.String()})
	}

	add("充值地址", c.RechargeURL)
	for _, item := range siteShopLinks(ctx, client, site, c.Type) {
		add(item.Title, item.URL)
	}
	if len(out) == 0 {
		for _, text := range notes {
			for _, link := range shopLinkRe.FindAllString(text, -1) {
				add("公告里的店铺", link)
			}
		}
	}
	for i := range out {
		out[i].Embeddable = embeddable(ctx, client, out[i].URL)
	}
	return out
}

// siteShopLinks 读站点的公开设置，不需要登录。
func siteShopLinks(ctx context.Context, client *http.Client, site *url.URL, typ storage.ChannelType) []Shop {
	path := "api/status"
	if typ == storage.ChannelTypeSub2API {
		path = "api/v1/settings/public"
	}
	body, err := iconGET(ctx, client, site.JoinPath(path).String())
	if err != nil {
		return nil
	}
	var raw struct {
		Data struct {
			TopUpLink   string `json:"top_up_link"`
			PurchaseURL string `json:"purchase_subscription_url"`
			Menu        []struct {
				Label string `json:"label"`
				URL   string `json:"url"`
			} `json:"custom_menu_items"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &raw) != nil {
		return nil
	}
	list := []Shop{{Title: "购买兑换码", URL: raw.Data.TopUpLink}, {Title: "购买", URL: raw.Data.PurchaseURL}}
	for _, item := range raw.Data.Menu {
		if shopLabelRe.MatchString(item.Label) || shopLinkRe.MatchString(item.URL) {
			list = append(list, Shop{Title: strings.TrimSpace(item.Label), URL: item.URL})
		}
	}
	return list
}

// embeddable 只有对方明确禁止时才返回 false；读不到时先当作可以，页面上始终留着「新标签页打开」。
func embeddable(ctx context.Context, client *http.Client, link string) bool {
	if !strings.HasPrefix(link, "https://") { // 浏览器不让 https 页面嵌 http
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; upstream-ops)")
	resp, err := client.Do(req)
	if err != nil {
		return true
	}
	defer resp.Body.Close()
	return framingAllowed(resp.Header)
}

func framingAllowed(h http.Header) bool {
	for _, policy := range h.Values("Content-Security-Policy") {
		for _, directive := range strings.Split(policy, ";") {
			words := strings.Fields(strings.ToLower(directive))
			if len(words) == 0 || words[0] != "frame-ancestors" {
				continue
			}
			// 有 frame-ancestors 时浏览器不看 X-Frame-Options
			for _, source := range words[1:] {
				if source == "*" || source == "https:" {
					return true
				}
			}
			return false
		}
	}
	return h.Get("X-Frame-Options") == ""
}
