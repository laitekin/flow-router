// 入站查询参数向上游的白名单透传。
package gateway

import (
	"net/url"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/gin-gonic/gin"
)

// anthropicForwardQuery 返回需要拼到上游路径后的查询串（含前导 "?"），没有则为空串。
//
// 仅当入站与上游都是 Anthropic 协议时透传 beta（Claude Code 用 /v1/messages?beta=true）；
// 其它参数可能带有客户端自己的鉴权或路由信息，一律不外传。
func anthropicForwardQuery(c *gin.Context, inbound, upstream protocolKind) string {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return ""
	}
	if protocol.NormalizeKind(inbound) != protocol.KindAnthropic || protocol.NormalizeKind(upstream) != protocol.KindAnthropic {
		return ""
	}
	beta := c.Request.URL.Query().Get("beta")
	if beta == "" {
		return ""
	}
	return "?" + url.Values{"beta": {beta}}.Encode()
}
