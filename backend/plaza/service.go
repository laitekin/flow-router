// Package plaza 连接你自己运营的 sub2api，把它的分组、模型和价格合成模型广场目录，
// 供管理页查看，也供门户网站展示。
//
// sub2api 自带的模型广场只列绑了渠道的分组；这里用管理接口补全其余分组。
// 分组、价格、倍率始终以 sub2api 为准。修改也直接写进 sub2api，这里只存修改记录。
package plaza

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	freshFor        = time.Minute      // 这段时间内直接用缓存
	servableFor     = 10 * time.Minute // 过期但仍可先返回，同时后台刷新
	retryAfterError = 10 * time.Second // 刷新失败后隔多久再试
	priceFreshFor   = 10 * time.Minute
	priceWorkers    = 8
	refreshTimeout  = 40 * time.Second
)

// ErrNotConfigured 还没有填写 sub2api 的地址和密钥。
var ErrNotConfigured = errors.New("还没有连接 sub2api")

// InputError 用户填写的内容有问题。
type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }

type Service struct {
	sites   *storage.Sub2APISites
	changes *storage.Sub2APIChanges
	cipher  *crypto.Cipher
	http    *http.Client
	log     *slog.Logger
	now     func() time.Time

	applyMu sync.Mutex // 同一时间只写一次

	userChanges *storage.Sub2APIUserChanges

	cacheWrites *storage.CacheWrites
	cacheNotify cacheNotifier
	cacheScanMu sync.Mutex

	whoami whoamiCache

	costs     *storage.Sub2APICosts
	listPrice func(model string) ListPrice
	profitMu  sync.Mutex
	profits   map[string]*Profit

	refreshMu sync.Mutex // 同一时间只刷新一次

	mu         sync.Mutex // 保护下面的字段
	epoch      int        // 换了站点就 +1，旧站点的刷新结果作废
	current    *catalog
	lastErr    error
	lastErrAt  time.Time
	refreshing bool
	prices     map[string]cachedPrice
}

type cachedPrice struct {
	pricing  *Pricing
	official *OfficialPricing
	at       time.Time
}

func New(sites *storage.Sub2APISites, changes *storage.Sub2APIChanges, cipher *crypto.Cipher, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{sites: sites, changes: changes, cipher: cipher, http: newHTTPClient(), log: log, now: time.Now, prices: map[string]cachedPrice{}}
}

func (s *Service) client() (*client, error) {
	site, err := s.sites.Get()
	if err != nil {
		return nil, err
	}
	if site == nil {
		return nil, ErrNotConfigured
	}
	key, err := s.cipher.Decrypt(site.AdminKeyCipher)
	if err != nil {
		return nil, fmt.Errorf("管理员密钥解密失败，请重新填写：%w", err)
	}
	return &client{http: s.http, baseURL: site.BaseURL, adminKey: key}, nil
}

// Site 当前连接；未配置时返回 nil。
func (s *Service) Site() (*storage.Sub2APISite, error) { return s.sites.Get() }

func normalizeBaseURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", &InputError{"地址要以 http:// 或 https:// 开头"}
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", &InputError{"只填网站地址，不要带参数"}
	}
	path := strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/api/v1")
	return u.Scheme + "://" + strings.ToLower(u.Host) + path, nil
}

// Connect 先用新配置真的读一次分组，成功才保存。
// adminKey 留空表示沿用已保存的，但换了地址就必须重填，免得把旧密钥发到新地址。
func (s *Service) Connect(ctx context.Context, rawURL, adminKey string) (*storage.Sub2APISite, error) {
	baseURL, err := normalizeBaseURL(rawURL)
	if err != nil {
		return nil, err
	}
	site, err := s.sites.Get()
	if err != nil {
		return nil, err
	}
	adminKey = strings.TrimSpace(adminKey)
	if adminKey == "" {
		if site == nil || site.BaseURL != baseURL {
			return nil, &InputError{"请填写这个地址的管理员密钥"}
		}
		if adminKey, err = s.cipher.Decrypt(site.AdminKeyCipher); err != nil {
			return nil, &InputError{"已保存的密钥无法读取，请重新填写"}
		}
	}
	if _, err := (&client{http: s.http, baseURL: baseURL, adminKey: adminKey}).groups(ctx); err != nil {
		var status *statusError
		if errors.As(err, &status) && (status.status == http.StatusUnauthorized || status.status == http.StatusForbidden) {
			return nil, &InputError{"sub2api 不接受这个管理员密钥"}
		}
		return nil, &InputError{err.Error()}
	}
	encrypted, err := s.cipher.Encrypt(adminKey)
	if err != nil {
		return nil, err
	}
	if site == nil {
		site = &storage.Sub2APISite{}
	}
	site.BaseURL, site.AdminKeyCipher = baseURL, encrypted
	if err := s.sites.Save(site); err != nil {
		return nil, err
	}
	s.reset()
	return site, nil
}

func (s *Service) Disconnect() error {
	if err := s.sites.Delete(); err != nil {
		return err
	}
	s.reset()
	return nil
}

func (s *Service) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.epoch++
	s.current, s.lastErr, s.profits = nil, nil, nil
	s.prices = map[string]cachedPrice{}
}

// load 取目录。旧目录优先于报错：sub2api 短暂不可用时，网站照常显示上一次的数据。
func (s *Service) load(ctx context.Context, force bool) (*catalog, error) {
	s.mu.Lock()
	current, age := s.current, time.Duration(0)
	if current != nil {
		age = s.now().Sub(current.syncedAt)
	}
	failedRecently := s.lastErr != nil && s.now().Sub(s.lastErrAt) < retryAfterError
	lastErr := s.lastErr
	background := false
	if !force && current != nil && (age < servableFor || failedRecently) {
		if age >= freshFor && !failedRecently && !s.refreshing {
			s.refreshing, background = true, true
		}
		s.mu.Unlock()
		if background {
			go func() {
				defer func() {
					s.mu.Lock()
					s.refreshing = false
					s.mu.Unlock()
				}()
				_, _ = s.refresh(context.Background(), current)
			}()
		}
		return current, nil
	}
	s.mu.Unlock()
	if !force && failedRecently {
		return nil, lastErr
	}
	// 刷新不随单个请求取消：别的请求也在等它。
	fresh, err := s.refresh(context.WithoutCancel(ctx), current)
	if err != nil && current != nil && !force {
		return current, nil
	}
	return fresh, err
}

// refresh 重新合成目录。seen 是调用方看到的旧目录：等锁期间别人已经刷新过就直接用。
func (s *Service) refresh(ctx context.Context, seen *catalog) (*catalog, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	s.mu.Lock()
	epoch := s.epoch
	if s.current != nil && s.current != seen {
		defer s.mu.Unlock()
		return s.current, nil
	}
	s.mu.Unlock()

	c, err := s.client()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	fresh, err := s.build(ctx, c)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.epoch != epoch {
		return nil, errors.New("sub2api 的连接刚刚改过，请重试")
	}
	if err != nil {
		s.log.Warn("plaza: refresh failed", "err", err)
		s.lastErr, s.lastErrAt = err, s.now()
		return nil, err
	}
	s.current, s.lastErr = fresh, nil
	return fresh, nil
}

func (s *Service) build(ctx context.Context, c *client) (*catalog, error) {
	var (
		wg                   sync.WaitGroup
		groups               []adminGroup
		accounts             []adminAccount
		native               []nativeGroup
		groupErr, accountErr error
	)
	wg.Add(3)
	go func() { defer wg.Done(); groups, groupErr = c.groups(ctx) }()
	go func() { defer wg.Done(); accounts, accountErr = c.accounts(ctx, "active") }()
	go func() {
		defer wg.Done()
		var err error
		// 自带的广场可能被关闭；没有它只是少了阶梯价等细节。
		if native, err = c.nativePlaza(ctx); err != nil {
			s.log.Warn("plaza: native model plaza unavailable", "err", err)
		}
	}()
	wg.Wait()
	if err := errors.Join(groupErr, accountErr); err != nil {
		return nil, err
	}
	b := newBuilder(groups, accounts, native)
	s.fillDefaultPrices(ctx, c, b)
	return b.build(s.now()), nil
}

// fillDefaultPrices 查 sub2api 的默认价。查询出错和「确实没有价格」必须分开：
// 前者沿用旧价并在下次重查，不能让有价格的模型因为一次超时就从网站上消失。
func (s *Service) fillDefaultPrices(ctx context.Context, c *client, b *builder) {
	names := b.needDefaultPrice()
	now := s.now()
	var todo []string
	stale := map[string]cachedPrice{}
	s.mu.Lock()
	prices := s.prices // 换了站点会换成新的 map，旧站点的价格不会写进去
	for _, name := range names {
		key := canonical(name)
		hit, ok := prices[key]
		if ok && now.Sub(hit.at) < priceFreshFor {
			b.defaults[key] = hit
			continue
		}
		if ok {
			stale[key] = hit
		}
		todo = append(todo, name)
	}
	s.mu.Unlock()

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed error
		fresh  = map[string]cachedPrice{}
		jobs   = make(chan string)
	)
	for range min(priceWorkers, len(todo)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for name := range jobs {
				key := canonical(name)
				raw, err := c.defaultPrice(ctx, name)
				mu.Lock()
				if err != nil {
					failed = err
					if old, ok := stale[key]; ok {
						b.defaults[key] = old
					}
				} else {
					pricing, official := raw.split()
					fresh[key] = cachedPrice{pricing, official, now}
					b.defaults[key] = fresh[key]
				}
				mu.Unlock()
			}
		}()
	}
	for _, name := range todo {
		jobs <- name
	}
	close(jobs)
	wg.Wait()
	if failed != nil {
		s.log.Warn("plaza: some default prices could not be read", "err", failed)
	}
	s.mu.Lock()
	for key, price := range fresh {
		prices[key] = price
	}
	s.mu.Unlock()
}

// SaveVendors 保存厂商的名称和顺序；名称留空表示用默认名称。
func (s *Service) SaveVendors(list []storage.PlazaVendor) error {
	seen := map[string]bool{}
	for i := range list {
		v := &list[i]
		v.Label = strings.TrimSpace(v.Label)
		if !knownVendor(v.Key) || seen[v.Key] {
			return &InputError{"厂商列表有误，请刷新后再试"}
		}
		if len([]rune(v.Label)) > 20 {
			return &InputError{"厂商名称最多 20 个字"}
		}
		if v.Label == defaultVendorLabel(v.Key) {
			v.Label = ""
		}
		seen[v.Key] = true
	}
	return s.sites.ReplaceVendors(list)
}

// VendorView 一个厂商；列表顺序就是展示顺序。
type VendorView struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	ModelCount int    `json:"model_count"`
}

// orderVendors 先按保存的顺序，其余按模型数从多到少。
func (s *Service) orderVendors(counts map[string]int) ([]VendorView, error) {
	saved, err := s.sites.Vendors()
	if err != nil {
		return nil, err
	}
	out := make([]VendorView, 0, len(counts))
	placed := map[string]bool{}
	for _, v := range saved {
		if n, ok := counts[v.Key]; ok {
			label := v.Label
			if label == "" {
				label = defaultVendorLabel(v.Key)
			}
			out = append(out, VendorView{Key: v.Key, Label: label, ModelCount: n})
			placed[v.Key] = true
		}
	}
	rest := make([]VendorView, 0, len(counts))
	for key, n := range counts {
		if !placed[key] {
			rest = append(rest, VendorView{Key: key, Label: defaultVendorLabel(key), ModelCount: n})
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		a, b := rest[i], rest[j]
		if (a.Key == otherVendor) != (b.Key == otherVendor) {
			return b.Key == otherVendor
		}
		if a.ModelCount != b.ModelCount {
			return a.ModelCount > b.ModelCount
		}
		return a.Key < b.Key
	})
	return append(out, rest...), nil
}
