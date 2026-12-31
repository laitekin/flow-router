package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bejix/upstream-ops/backend/kv"
)

const (
	kvPrefix        = "gw:plugin:"
	kvMaxValueBytes = 256 << 10
	kvDefaultTTL    = 24 * time.Hour
	kvMaxTTL        = 90 * 24 * time.Hour
	fetchMaxBytes   = 4 << 20
)

// KV 插件自己的键值存储，按插件隔离。有 Redis 时多实例共享、重启不丢，否则只在内存里。
type KV interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
	// Incr 加一并返回新值；ttl 从第一次计数起算。
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, error)
}

type scopedKV struct {
	store  kv.Store
	prefix string
}

func newKV(store kv.Store, pluginID string) KV {
	return scopedKV{store: store, prefix: kvPrefix + pluginID + ":"}
}

func (s scopedKV) key(key string) (string, error) {
	if key == "" || len(key) > 256 {
		return "", errors.New("kv 的键长度应为 1 到 256")
	}
	return s.prefix + key, nil
}

func kvTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return kvDefaultTTL
	}
	return min(ttl, kvMaxTTL)
}

func (s scopedKV) Get(ctx context.Context, key string) (string, bool, error) {
	key, err := s.key(key)
	if err != nil {
		return "", false, err
	}
	v, ok, err := s.store.Get(ctx, key)
	return string(v), ok, err
}

func (s scopedKV) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	key, err := s.key(key)
	if err != nil {
		return err
	}
	if len(value) > kvMaxValueBytes {
		return fmt.Errorf("kv 的值不能超过 %d 字节", kvMaxValueBytes)
	}
	return s.store.Set(ctx, key, []byte(value), kvTTL(ttl))
}

func (s scopedKV) Del(ctx context.Context, key string) error {
	key, err := s.key(key)
	if err != nil {
		return err
	}
	return s.store.Del(ctx, key)
}

func (s scopedKV) Incr(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	key, err := s.key(key)
	if err != nil {
		return 0, err
	}
	// 先占住键并设好过期时间，自增会保留它
	if _, err := s.store.SetNX(ctx, key, []byte("0"), kvTTL(ttl)); err != nil {
		return 0, err
	}
	return s.store.Incr(ctx, key)
}

// FetchRequest 插件发起的 HTTP 请求。
type FetchRequest struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// FetchResponse 响应，正文按文本读取。
type FetchResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// newFetch 只允许访问声明过的主机，跳转后的地址同样受限。
func newFetch(hosts []string) func(context.Context, FetchRequest) (*FetchResponse, error) {
	check := func(req *http.Request) error {
		if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
			return errors.New("只支持 http 和 https")
		}
		if !slices.Contains(hosts, strings.ToLower(req.URL.Hostname())) {
			return fmt.Errorf("插件没有声明要访问 %s，请加到 network", req.URL.Hostname())
		}
		return nil
	}
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("跳转次数过多")
		}
		return check(req)
	}}
	return func(ctx context.Context, in FetchRequest) (*FetchResponse, error) {
		method := strings.ToUpper(in.Method)
		if method == "" {
			method = http.MethodGet
		}
		req, err := http.NewRequestWithContext(ctx, method, in.URL, strings.NewReader(in.Body))
		if err != nil {
			return nil, err
		}
		if err := check(req); err != nil {
			return nil, err
		}
		for k, v := range in.Headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, fetchMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(body) > fetchMaxBytes {
			return nil, fmt.Errorf("响应超过 %d 字节", fetchMaxBytes)
		}
		return &FetchResponse{Status: resp.StatusCode, Headers: plainHeaders(resp.Header), Body: string(body)}, nil
	}
}

func plainHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return out
}

// SafeHeaders 转成插件可见的请求头：小写键名，去掉密钥、Cookie 一类。
func SafeHeaders(h http.Header) map[string]string {
	out := plainHeaders(h)
	for k := range out {
		for _, word := range []string{"auth", "key", "token", "secret", "cookie", "password"} {
			if strings.Contains(k, word) {
				delete(out, k)
				break
			}
		}
	}
	return out
}

func clip(s string, runes int) string {
	if utf8.RuneCountInString(s) <= runes {
		return s
	}
	return string([]rune(s)[:runes]) + "…"
}
