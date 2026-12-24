package channel

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	_ "image/gif"  // 注册解码器
	_ "image/jpeg" // 注册解码器
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	iconTimeout      = 8 * time.Second
	iconMaxPageBytes = 2 << 20   // 站点把 Logo 以 base64 内嵌在设置 / 首页里，几百 KB 很常见
	iconMaxRawBytes  = 128 << 10 // 不能缩放的格式（svg / ico / webp）原样返回的上限
	iconMaxPixels    = 9_000_000 // 防止小文件解出超大图
	iconSize         = 96        // 界面最大显示 44px，留 2 倍屏余量
)

// ErrNoSiteIcon 站点能访问，但没有可用的图标。
var ErrNoSiteIcon = errors.New("site has no usable icon")

// 同时解码的图标数，避免一次打开列表就占用大量内存
var iconDecodeSlots = make(chan struct{}, 2)

// SiteIcon 取站点图标并返回 data URL。依次尝试后台设置的 Logo、首页 <link rel="icon">、/favicon.ico。
// 位图会缩小到 iconSize；内容按实际字节识别，不信任上游声明的类型。
func (s *Service) SiteIcon(ctx context.Context, channelID uint) (string, error) {
	c, err := s.Channels.FindByID(channelID)
	if err != nil {
		return "", err
	}
	proxyURL := ""
	if c.ProxyEnabled {
		if proxyURL, err = s.proxyURL(); err != nil {
			return "", err
		}
	}
	site, err := url.Parse(strings.TrimRight(c.SiteURL, "/") + "/")
	if err != nil {
		return "", err
	}
	client, err := newIconClient(site, proxyURL)
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 2*iconTimeout)
	defer cancel()
	return fetchSiteIcon(ctx, client, site, c.Type)
}

func fetchSiteIcon(ctx context.Context, client *http.Client, site *url.URL, typ storage.ChannelType) (string, error) {
	reached := false
	sources := []func() (string, error){
		func() (string, error) { return configuredLogo(ctx, client, site, typ) },
		func() (string, error) { return linkedIcon(ctx, client, site) },
		func() (string, error) { return "/favicon.ico", nil },
	}
	for _, source := range sources {
		ref, err := source()
		if err != nil {
			continue
		}
		reached = true
		if ref = strings.TrimSpace(ref); ref == "" {
			continue
		}
		raw, err := loadIcon(ctx, client, site, ref)
		if err != nil {
			continue
		}
		if icon, err := normalizeIcon(raw); err == nil {
			return icon, nil
		}
	}
	// favicon 那一步总会置 reached，所以用上下文区分「站点没响应」和「没有图标」
	if ctx.Err() != nil || !reached {
		return "", fmt.Errorf("fetch site icon: %w", context.DeadlineExceeded)
	}
	return "", ErrNoSiteIcon
}

func configuredLogo(ctx context.Context, client *http.Client, site *url.URL, typ storage.ChannelType) (string, error) {
	path := "api/status"
	if typ == storage.ChannelTypeSub2API {
		path = "api/v1/settings/public"
	}
	body, err := iconGET(ctx, client, site.JoinPath(path).String())
	if err != nil {
		return "", err
	}
	var raw struct {
		Data struct {
			SiteLogo string `json:"site_logo"`
			Logo     string `json:"logo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", err
	}
	if raw.Data.SiteLogo != "" {
		return raw.Data.SiteLogo, nil
	}
	return raw.Data.Logo, nil
}

var (
	linkTagRe  = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	linkAttrRe = regexp.MustCompile(`(?is)\b(rel|href)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

func linkedIcon(ctx context.Context, client *http.Client, site *url.URL) (string, error) {
	body, err := iconGET(ctx, client, site.String())
	if err != nil {
		return "", err
	}
	return findIconLink(string(body)), nil
}

func findIconLink(page string) string {
	for _, tag := range linkTagRe.FindAllString(page, -1) {
		attrs := map[string]string{}
		for _, m := range linkAttrRe.FindAllStringSubmatch(tag, -1) {
			attrs[strings.ToLower(m[1])] = html.UnescapeString(m[2] + m[3])
		}
		// 按词匹配：排除 mask-icon（单色剪影）
		for _, rel := range strings.Fields(strings.ToLower(attrs["rel"])) {
			if (rel == "icon" || rel == "apple-touch-icon") && attrs["href"] != "" {
				return attrs["href"]
			}
		}
	}
	return ""
}

func loadIcon(ctx context.Context, client *http.Client, site *url.URL, ref string) ([]byte, error) {
	if len(ref) > 5 && strings.EqualFold(ref[:5], "data:") {
		return decodeDataURL(ref)
	}
	u, err := site.Parse(ref)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported icon scheme %q", u.Scheme)
	}
	return iconGET(ctx, client, u.String())
}

func decodeDataURL(ref string) ([]byte, error) {
	meta, data, ok := strings.Cut(ref[5:], ",")
	if !ok {
		return nil, errors.New("malformed data url")
	}
	decoded, err := url.PathUnescape(data)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(meta)), ";base64") {
		return base64.StdEncoding.DecodeString(strings.TrimSpace(decoded))
	}
	return []byte(decoded), nil
}

func iconGET(ctx context.Context, client *http.Client, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; upstream-ops)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, iconMaxPageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > iconMaxPageBytes {
		return nil, errors.New("response too large")
	}
	return body, nil
}

// newIconClient 图标地址由上游决定，所以除了管理员自己填的站点和代理之外，不允许连到内网地址。
// 检查放在建连时，域名解析到内网、重定向到内网都拦得住。
func newIconClient(site *url.URL, proxyURL string) (*http.Client, error) {
	trusted := map[string]bool{strings.ToLower(site.Hostname()): true}
	transport := &http.Transport{TLSHandshakeTimeout: iconTimeout, ResponseHeaderTimeout: iconTimeout}
	if proxyURL != "" {
		p, err := url.Parse(proxyURL)
		if err != nil {
			return nil, err
		}
		trusted[strings.ToLower(p.Hostname())] = true
		transport.Proxy = http.ProxyURL(p)
	}
	open := &net.Dialer{Timeout: iconTimeout}
	guarded := &net.Dialer{Timeout: iconTimeout, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		if ip := net.ParseIP(host); ip == nil || !isPublicIP(ip) {
			return fmt.Errorf("icon host resolves to non-public address %s", host)
		}
		return nil
	}}
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, _, err := net.SplitHostPort(addr); err == nil && trusted[strings.ToLower(host)] {
			return open.DialContext(ctx, network, addr)
		}
		return guarded.DialContext(ctx, network, addr)
	}
	return &http.Client{Transport: transport, Timeout: iconTimeout}, nil
}

var carrierNAT = &net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}

func isPublicIP(ip net.IP) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !carrierNAT.Contains(ip)
}

// normalizeIcon 校验内容确实是图片并转成 data URL；位图统一缩成小 PNG。
func normalizeIcon(raw []byte) (string, error) {
	mime := ""
	switch detected := http.DetectContentType(raw); {
	case detected == "image/png", detected == "image/jpeg", detected == "image/gif":
		small, err := shrinkIcon(raw)
		if err != nil {
			return "", err
		}
		raw, mime = small, "image/png"
	case detected == "image/x-icon", detected == "image/webp":
		mime = detected
	case isSVG(raw):
		// 只会放进 <img>，浏览器在这种场景下不执行 SVG 里的脚本
		mime = "image/svg+xml"
	default:
		return "", ErrNoSiteIcon
	}
	if len(raw) > iconMaxRawBytes {
		return "", errors.New("icon too large")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
}

func isSVG(raw []byte) bool {
	head := bytes.ToLower(raw[:min(len(raw), 1024)])
	return bytes.Contains(head, []byte("<svg")) && !bytes.Contains(head, []byte("<html")) && !bytes.Contains(head, []byte("<!doctype html"))
}

func shrinkIcon(raw []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > iconMaxPixels {
		return nil, fmt.Errorf("unsupported icon dimensions %dx%d", cfg.Width, cfg.Height)
	}
	iconDecodeSlots <- struct{}{}
	defer func() { <-iconDecodeSlots }()
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, downscale(src, iconSize)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// downscale 按面积平均缩小到最长边不超过 limit，保持比例；本来就小的原样返回。
func downscale(src image.Image, limit int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	longest := max(w, h)
	if longest <= limit {
		return src
	}
	dw, dh := max(1, w*limit/longest), max(1, h*limit/longest)
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0, y1 := y*h/dh, max(y*h/dh+1, (y+1)*h/dh)
		for x := 0; x < dw; x++ {
			x0, x1 := x*w/dw, max(x*w/dw+1, (x+1)*w/dw)
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					// RGBA() 已预乘 alpha，直接平均不会在透明边缘出现黑边
					cr, cg, cb, ca := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			dst.SetRGBA(x, y, color.RGBA{R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(bl / n >> 8), A: uint8(a / n >> 8)})
		}
	}
	return dst
}
