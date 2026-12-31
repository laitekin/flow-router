package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// ConfigField 一项配置，管理页按它生成表单。
type ConfigField struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description,omitempty"`
	Type        string   `json:"type"` // string | text | number | boolean | select
	Options     []string `json:"options,omitempty"`
	Default     any      `json:"default,omitempty"`
	Required    bool     `json:"required,omitempty"`
	// Secret 只写不读：保存后接口不再返回。
	Secret bool `json:"secret,omitempty"`
}

var configKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

func (f ConfigField) validate() error {
	if !configKeyPattern.MatchString(f.Key) {
		return fmt.Errorf("配置项名称 %q 只能用字母、数字和下划线", f.Key)
	}
	if !slices.Contains([]string{"string", "text", "number", "boolean", "select"}, f.Type) {
		return fmt.Errorf("配置项 %s 的类型 %q 不支持", f.Key, f.Type)
	}
	if f.Type == "select" && len(f.Options) == 0 {
		return fmt.Errorf("配置项 %s 缺少 options", f.Key)
	}
	if f.Secret && f.Type != "string" && f.Type != "text" {
		return fmt.Errorf("配置项 %s：只有文本可以设为 secret", f.Key)
	}
	if f.Default != nil {
		if err := f.check(f.Default); err != nil {
			return fmt.Errorf("默认值不对：%w", err)
		}
	}
	return nil
}

func (f ConfigField) check(v any) error {
	ok := false
	switch f.Type {
	case "number":
		n, isNum := v.(float64)
		ok = isNum && !math.IsNaN(n) && !math.IsInf(n, 0)
	case "boolean":
		_, ok = v.(bool)
	case "select":
		s, isStr := v.(string)
		ok = isStr && slices.Contains(f.Options, s)
	default:
		_, ok = v.(string)
	}
	if !ok {
		return fmt.Errorf("配置「%s」的值不对", f.Label)
	}
	return nil
}

// ErrMissingConfig 有必填配置没填。
var ErrMissingConfig = errors.New("请先填写配置")

// resolveConfig 按声明整理配置：补默认值，去掉已不存在的项。
func resolveConfig(fields []ConfigField, values map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(fields))
	for _, f := range fields {
		v, ok := values[f.Key]
		if !ok || v == nil {
			v = f.Default
		}
		if v == nil || v == "" {
			if f.Required {
				return nil, fmt.Errorf("%w「%s」", ErrMissingConfig, f.Label)
			}
			if v == nil {
				continue
			}
			if f.Type == "select" { // 可选的下拉没选
				continue
			}
		}
		if err := f.check(v); err != nil {
			return nil, err
		}
		out[f.Key] = v
	}
	return out, nil
}

// mergeConfig 用提交的值更新已保存的值。密文留空表示不改。
func mergeConfig(fields []ConfigField, saved, submitted map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for _, f := range fields {
		v, ok := submitted[f.Key]
		if f.Secret && (!ok || v == nil || v == "") {
			v, ok = saved[f.Key]
		}
		if ok && v != nil {
			out[f.Key] = v
		}
	}
	return out
}

// publicConfig 返回可展示的值，以及已经填过的密文项名称。
func publicConfig(fields []ConfigField, saved map[string]any) (values map[string]any, secrets []string) {
	values, secrets = map[string]any{}, []string{}
	for _, f := range fields {
		v, ok := saved[f.Key]
		if f.Secret {
			if ok && v != "" {
				secrets = append(secrets, f.Key)
			}
			continue
		}
		if !ok {
			v = f.Default
		}
		if v != nil {
			values[f.Key] = v
		}
	}
	return values, secrets
}

func parseConfig(raw string) (map[string]any, error) {
	values := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return values, nil
	}
	return values, json.Unmarshal([]byte(raw), &values)
}
