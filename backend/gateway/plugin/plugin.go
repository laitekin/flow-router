// Package plugin 是网关的插件机制：在请求经过网关的几个固定位置插入额外逻辑。
//
// 插件有两种来源，管理方式完全一样：
//   - 内置：Go 代码，随 Flow Router 编译（Builtin）；
//   - 上传：一个 JS 文件，在沙箱里运行，上传后立即生效（见 script.go 和 GUIDE.md）。
//
// 设计参照 sub2api 的插件体系：先声明能力再由宿主接线、默认停用、绑定到具体范围后才生效、
// 数据库是多实例之间的权威状态。
//
// 贯穿始终的约定：插件出错、超时一律按「没有这个插件」继续，不影响请求。
//
// 扩展方法：
//   - 加一个挂载点：在 Hooks 加一个字段，在 dispatch.go 加分发方法，在网关对应位置调用；
//   - 加一种绑定范围：在 Info 里补上事实，在 Info.matches 里加一个分支。
package plugin

import (
	"context"
	_ "embed"
	"time"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
)

// Guide 上传插件的开发说明，可以整份交给 AI。里面的示例由测试保证能用。
//
//go:embed GUIDE.md
var Guide string

// Hook 挂载点名称。
type Hook string

const (
	HookAdmit    Hook = "admit"    // 请求刚进来、还没选上游：放行或拒绝
	HookRequest  Hook = "request"  // 发往上游之前：改请求体和请求头
	HookResponse Hook = "response" // 收到完整响应（非流式，或上游报错）：改状态码和正文
	HookStream   Hook = "stream"   // 收到流式响应：逐个事件保留、修改、丢弃或插入
	HookDone     Hook = "done"     // 一次上游调用结束并记账之后：只通知，不影响请求
)

// Hooks 插件实现的挂载点，nil 表示没有实现。
type Hooks struct {
	Admit    func(context.Context, *AdmitRequest) (*Denial, error)
	Request  func(context.Context, *Request) error
	Response func(context.Context, *Response) error
	Stream   func(context.Context, *Info) (StreamFilter, error) // 返回 nil 表示不处理这条流
	Done     func(context.Context, *Result) error
}

func (h Hooks) list() []Hook {
	out := []Hook{}
	for _, item := range []struct {
		hook Hook
		set  bool
	}{
		{HookAdmit, h.Admit != nil}, {HookRequest, h.Request != nil}, {HookResponse, h.Response != nil},
		{HookStream, h.Stream != nil}, {HookDone, h.Done != nil},
	} {
		if item.set {
			out = append(out, item.hook)
		}
	}
	return out
}

// Manifest 插件声明。
type Manifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Author      string `json:"author,omitempty"`
	// Hooks 由实现得出，不用声明。
	Hooks []Hook `json:"hooks"`
	// Protocols 限定上游协议，空表示不限；对 admit 和 done 不起作用。
	Protocols []protocol.Kind `json:"protocols,omitempty"`
	// Network 允许访问的主机名，空表示不能联网。
	Network []string      `json:"network,omitempty"`
	Config  []ConfigField `json:"config,omitempty"`
}

// Plugin 一个插件。Open 在启用、改配置或换版本时调用；返回的 Hooks 会被并发调用。
type Plugin interface {
	Manifest() Manifest
	Open(Host) (Hooks, error)
}

// Host 宿主提供给插件的能力。
type Host struct {
	Config map[string]any
	KV     KV
	Fetch  func(context.Context, FetchRequest) (*FetchResponse, error)
	Log    func(string)
}

// Builtin 内置插件。
func Builtin() []Plugin {
	return []Plugin{sseDedupe{}}
}

// Binding 插件的生效范围。
type Binding = storage.GatewayPluginBinding

const (
	BindAll      = "all"      // 全部请求
	BindGroup    = "group"    // 网关组
	BindMonitor  = "monitor"  // 同步渠道
	BindProvider = "provider" // 直连渠道
)

// Ref 指向网关里的一个对象。
type Ref struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

// Upstream 选中的上游，Kind 为 monitor 或 provider。
type Upstream struct {
	Kind string `json:"kind"`
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

// Info 一次请求的基本事实。admit 时还没有选上游，相关字段为空。
type Info struct {
	RequestID        string        `json:"requestId"`
	Attempt          int           `json:"attempt"` // 第几次尝试，重试和换上游都会加一
	Test             bool          `json:"test"`    // 后台的模型测试，不是客户请求
	Path             string        `json:"path"`
	Protocol         protocol.Kind `json:"protocol"` // 客户端使用的协议
	Model            string        `json:"model"`    // 客户端请求的模型
	Stream           bool          `json:"stream"`
	ClientIP         string        `json:"clientIp"`
	UserAgent        string        `json:"userAgent"`
	Group            Ref           `json:"group"`
	Key              Ref           `json:"key"`
	Upstream         *Upstream     `json:"upstream"`
	UpstreamProtocol protocol.Kind `json:"upstreamProtocol"`
	UpstreamModel    string        `json:"upstreamModel"`
}

func (i *Info) matches(b Binding) bool {
	switch b.Kind {
	case BindAll:
		return true
	case BindGroup:
		return i.Group.ID != 0 && b.ID == i.Group.ID
	case BindMonitor, BindProvider:
		return i.Upstream != nil && i.Upstream.Kind == b.Kind && i.Upstream.ID == b.ID
	}
	return false
}

// AdmitRequest 准入检查的输入。Headers 不含密钥。
type AdmitRequest struct {
	Info
	Headers map[string]string
	Body    []byte
}

// Denial 拒绝请求。
type Denial struct {
	Status     int    `json:"status"`
	Type       string `json:"type"`
	Message    string `json:"message"`
	RetryAfter int    `json:"retryAfter"` // 秒，0 表示不告诉客户端
}

// Request 即将发往上游的请求，Headers 和 Body 可改。Headers 不含密钥。
type Request struct {
	Info
	Headers map[string]string
	Body    []byte
}

// Response 上游的完整响应，Status 和 Body 可改。
type Response struct {
	Info
	Status  int
	Headers map[string]string
	Body    []byte
}

// Result 一次上游调用的结果。
type Result struct {
	Info
	Success             bool    `json:"success"`
	Status              int     `json:"status"`
	ErrorType           string  `json:"errorType"`
	Error               string  `json:"error"`
	InputTokens         int     `json:"inputTokens"`
	OutputTokens        int     `json:"outputTokens"`
	CacheReadTokens     int     `json:"cacheReadTokens"`
	CacheCreationTokens int     `json:"cacheCreationTokens"`
	Cost                float64 `json:"cost"`
	DurationMS          int64   `json:"durationMs"`
	FirstTokenMS        *int64  `json:"firstTokenMs"`
}

// Event 一个完整的 SSE 事件。
type Event struct {
	Name string // event: 行，可能为空
	Data string // data: 行，多行以 \n 连接
}

// Verdict 插件对整条流有没有毛病的判断，只用于统计和提前退出。
type Verdict int

const (
	Pending  Verdict = iota // 还看不出来，或者插件不做这种判断
	Clean                   // 没有毛病，之后的内容不再经过插件
	Affected                // 有毛病，正在修补
	Skipped                 // 判断不了（如一上来就报错），同样不再经过插件，也不计入统计
)

// StreamFilter 处理一条流，每条流一个实例，不会并发调用。
// 返回要发出的事件：原样返回就是保留，空就是丢弃。
type StreamFilter interface {
	Filter(Event) ([]Event, Verdict, error)
}

// 各挂载点的时限，含插件自己联网的时间。
const (
	hookTimeout  = 3 * time.Second
	eventTimeout = 200 * time.Millisecond
	doneTimeout  = 30 * time.Second
	loadTimeout  = 3 * time.Second
)
