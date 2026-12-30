package plaza

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 32 << 20

// client 访问你自己的 sub2api。管理员密钥只随请求头发往 baseURL。
type client struct {
	http     *http.Client
	baseURL  string
	adminKey string
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		// 不跟随重定向：Go 会把自定义请求头带到新地址，管理员密钥就泄露了。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type statusError struct {
	status  int
	message string
	reason  string // sub2api 的错误码，如 USER_NOT_FOUND
}

func (e *statusError) Error() string {
	return fmt.Sprintf("sub2api 返回 %d：%s", e.status, e.message)
}

func (c *client) get(ctx context.Context, path string, header http.Header, out any) error {
	return c.do(ctx, http.MethodGet, path, header, nil, out)
}

func (c *client) do(ctx context.Context, method, path string, header http.Header, in, out any) error {
	var payload io.Reader
	if in != nil {
		body, err := json.Marshal(in)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, payload)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // 去掉错误里的完整地址
		}
		return fmt.Errorf("连不上 sub2api：%w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("读取 sub2api 响应：%w", err)
	}
	var envelope struct {
		Code    *json.Number    `json:"code"`
		Message string          `json:"message"`
		Reason  string          `json:"reason"`
		Data    json.RawMessage `json:"data"`
	}
	decodeErr := json.Unmarshal(body, &envelope)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		message := envelope.Message
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		return &statusError{resp.StatusCode, message, envelope.Reason}
	}
	if decodeErr != nil || envelope.Code == nil {
		return errors.New("对方的响应不是 sub2api 的格式，请检查地址")
	}
	if envelope.Code.String() != "0" {
		return fmt.Errorf("sub2api 报错：%s", envelope.Message)
	}
	if out == nil {
		return nil
	}
	if raw, ok := out.(*json.RawMessage); ok { // 原样交给调用方，没有内容也不算错
		*raw = envelope.Data
		return nil
	}
	if err := json.Unmarshal(envelope.Data, out); err != nil {
		return fmt.Errorf("解析 sub2api 响应 %s：%w", strings.SplitN(path, "?", 2)[0], err)
	}
	return nil
}

func (c *client) admin(ctx context.Context, path string, out any) error {
	return c.get(ctx, "/api/v1/admin"+path, http.Header{"X-Api-Key": {c.adminKey}}, out)
}

func (c *client) user(ctx context.Context, path, authorization string, out any) error {
	return c.get(ctx, "/api/v1"+path, http.Header{"Authorization": {authorization}}, out)
}

type modelAllowlist struct {
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"`
}

// groupModelPricing 分组单独定的价。raw 保留 sub2api 返回的原样，
// 改价时在原样上改，不认识的字段不会丢。
type groupModelPricing struct {
	Models []string `json:"models"`
	Pricing
	raw json.RawMessage
}

func (p *groupModelPricing) UnmarshalJSON(data []byte) error {
	type plain groupModelPricing
	if err := json.Unmarshal(data, (*plain)(p)); err != nil {
		return err
	}
	p.raw = append(json.RawMessage(nil), data...)
	return nil
}

type adminGroup struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	I18n        struct {
		Name        map[string]string `json:"name"`
		Description map[string]string `json:"description"`
	} `json:"i18n"`
	Platform                  string              `json:"platform"`
	Status                    string              `json:"status"`
	SubscriptionType          string              `json:"subscription_type"`
	RateMultiplier            *float64            `json:"rate_multiplier"`
	IsExclusive               bool                `json:"is_exclusive"`
	PeakRateEnabled           bool                `json:"peak_rate_enabled"`
	PeakStart                 string              `json:"peak_start"`
	PeakEnd                   string              `json:"peak_end"`
	PeakRateMultiplier        *float64            `json:"peak_rate_multiplier"`
	ImageRateIndependent      bool                `json:"image_rate_independent"`
	ImageRateMultiplier       *float64            `json:"image_rate_multiplier"`
	VideoRateIndependent      bool                `json:"video_rate_independent"`
	VideoRateMultiplier       *float64            `json:"video_rate_multiplier"`
	ImagePrice1K              *float64            `json:"image_price_1k"`
	ImagePrice2K              *float64            `json:"image_price_2k"`
	ImagePrice4K              *float64            `json:"image_price_4k"`
	LongContextPricingEnabled *bool               `json:"long_context_pricing_enabled"`
	ModelAllowlist            *modelAllowlist     `json:"model_allowlist"`
	ModelPricing              []groupModelPricing `json:"model_pricing"`
}

// adminAccount 只取需要的字段：上游的 Key 等凭据根本不解析，更不会存下来。
type adminAccount struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Platform    string  `json:"platform"`
	Status      string  `json:"status"`
	Schedulable bool    `json:"schedulable"`
	GroupIDs    []int64 `json:"group_ids"`
	Credentials struct {
		ModelMapping map[string]any `json:"model_mapping"`
	} `json:"credentials"`
	Extra struct {
		OpenAIPassthrough any `json:"openai_passthrough"`
	} `json:"extra"`
}

// openToAll 账号没有限定模型：什么模型都会转给上游。
func (a *adminAccount) openToAll() bool {
	return len(a.Credentials.ModelMapping) == 0 || a.Extra.OpenAIPassthrough == true
}

type nativeModel struct {
	Name             string           `json:"name"`
	Platform         string           `json:"platform"`
	Pricing          *Pricing         `json:"pricing"`
	OfficialPricing  *OfficialPricing `json:"official_pricing"`
	LongContextBasis string           `json:"long_context_basis"`
	TimePricing      rawTime          `json:"time_pricing"`
}

type nativeGroup struct {
	ID     int64         `json:"id"`
	Models []nativeModel `json:"models"`
}

func (c *client) groups(ctx context.Context) ([]adminGroup, error) {
	var out []adminGroup
	return out, c.admin(ctx, "/groups/all?include_inactive=true", &out)
}

// updateGroup 只传要改的字段，其余的 sub2api 保持不变。
func (c *client) updateGroup(ctx context.Context, id int64, patch map[string]any) error {
	return c.do(ctx, http.MethodPut, "/api/v1/admin/groups/"+strconv.FormatInt(id, 10), http.Header{"X-Api-Key": {c.adminKey}}, patch, nil)
}

// accounts status 为空时包括停用的。
func (c *client) accounts(ctx context.Context, status string) ([]adminAccount, error) {
	const pageSize = 100
	var all []adminAccount
	for page := 1; page <= 50; page++ {
		var data struct {
			Items []adminAccount `json:"items"`
			Total int            `json:"total"`
		}
		q := url.Values{"page": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(pageSize)}}
		if status != "" {
			q.Set("status", status)
		}
		if err := c.admin(ctx, "/accounts?"+q.Encode(), &data); err != nil {
			return nil, err
		}
		all = append(all, data.Items...)
		if len(data.Items) < pageSize || len(all) >= data.Total {
			break
		}
	}
	return all, nil
}

// nativePlaza sub2api 自带的模型广场：只含绑了渠道的分组，但价格和阶梯最完整。
func (c *client) nativePlaza(ctx context.Context) ([]nativeGroup, error) {
	var data struct {
		Groups []nativeGroup `json:"groups"`
	}
	return data.Groups, c.get(ctx, "/api/v1/model-plaza", nil, &data)
}

func (c *client) defaultPrice(ctx context.Context, model string) (defaultPrice, error) {
	var out defaultPrice
	return out, c.admin(ctx, "/channels/model-pricing?"+url.Values{"model": {model}}.Encode(), &out)
}
