// Package plugin 是网关的上游插件机制：给个别上游的毛病打补丁，上游修好后关掉即可。
//
// 设计对齐 sub2api 的插件体系：插件用 Manifest 声明能力，默认停用；启用时绑定到具体上游，
// 没绑定的上游完全不经过插件；插件只挂在「拿到上游响应」这一处，交还标准的响应体，
// 后面的协议转换、用量统计和计费照旧。
//
// 与 sub2api 不同的两点：
//   - 插件随 Flow Router 一起编译，不是独立进程，所以没有上传、签名和进程管理；
//   - 插件出错时放行原始响应（sub2api 的插件负责发请求，出错只能报错；这里只是修补响应）。
//
// 新增插件：实现 Plugin，加进 Builtin。
package plugin

import "github.com/bejix/upstream-ops/backend/gateway/protocol"

// CapabilityStreamFilter 逐个检查上游 SSE 事件并决定去留。
const CapabilityStreamFilter = "upstream.stream_filter.v1"

// Manifest 插件声明。
type Manifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Capability  string `json:"capability"`
	// Protocols 只处理这些上游协议的流。
	Protocols []protocol.Kind `json:"protocols"`
}

// Event 一个完整的 SSE 事件。
type Event struct {
	Name string // event: 行，可能为空
	Data string // data: 行，多行以 \n 连接
}

// Verdict 插件对整条流的判断。
type Verdict int

const (
	Pending  Verdict = iota // 还看不出来
	Clean                   // 没有这个毛病，之后的内容不再经过插件
	Affected                // 有这个毛病，正在修补
	Skipped                 // 判断不了（如一上来就报错），同样不再经过插件，也不计入统计
)

// StreamFilter 处理一条流，每条流一个实例，不会并发调用。
type StreamFilter interface {
	Filter(Event) (drop bool, verdict Verdict)
}

// Plugin 流过滤插件。
type Plugin interface {
	Manifest() Manifest
	NewStreamFilter() StreamFilter
}

// Builtin 内置插件。
func Builtin() []Plugin {
	return []Plugin{sseDedupe{}}
}
