// 上游转发目标（baseURL / key / channel / provider）。
package gateway

import (
	"net/http"
	"strings"

	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/storage"
)

type upstreamTarget struct {
	BaseURL  string
	APIKey   string
	Channel  *storage.Channel
	Provider *storage.GatewayProvider
	// UserAgentOverride 非空时覆盖发往上游的 User-Agent（组+路由策略解析结果）。
	UserAgentOverride string
}

func (t *upstreamTarget) pluginTarget() plugin.Target {
	switch {
	case t.Provider != nil:
		return plugin.Target{SourceKind: storage.GatewayRouteSourceProvider, SourceID: t.Provider.ID}
	case t.Channel != nil:
		return plugin.Target{SourceKind: storage.GatewayRouteSourceMonitor, SourceID: t.Channel.ID}
	}
	return plugin.Target{}
}

// applyStreamPlugins 让绑定到该上游的插件处理流式响应体，之后的读流、转换和计费不变。
// 忽略 stream=true、直接回 JSON 的上游不是 SSE，跳过。
func (s *Service) applyStreamPlugins(target *upstreamTarget, kind protocolKind, resp *http.Response) {
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") {
		return
	}
	resp.Body = s.Plugins.WrapStream(target.pluginTarget(), kind, resp.Body)
}
