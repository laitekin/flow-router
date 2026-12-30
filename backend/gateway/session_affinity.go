// Claude 会话软亲和：让同一段对话留在已建好 prompt cache 的路由上。
package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/gin-gonic/gin"
)

const (
	headerClaudeCodeSession = "X-Claude-Code-Session-Id"

	// 与 Anthropic 最长的 prompt cache（1h）对齐：闲置更久缓存已失效，应回到按倍率选路。
	sessionAffinityTTL = time.Hour
	// 路由没变且绑定还新时不重复写库。
	sessionAffinityRefresh = 10 * time.Minute

	ctxKeySessionRef        = "context_session_ref"
	ctxKeySessionRoute      = "context_session_route"
	ctxKeySessionExpiresAt  = "context_session_expires_at"
	ctxKeySessionRemembered = "context_session_remembered"
)

// claudeSessionRef 返回一段 Claude 对话的亲和指纹；识别不到会话时为空串。
//
// 指纹 = 会话 ID + 模型 + 首条消息文本。只用会话 ID 不够：Claude Code 的子代理与主对话
// 共用会话 ID，但各有各的 prompt cache，子代理顺延时不能把主对话一起带走。
func claudeSessionRef(header http.Header, kind protocolKind, model string, body []byte) string {
	if protocol.NormalizeKind(kind) != protocol.KindAnthropic {
		return ""
	}
	var req struct {
		Metadata struct {
			UserID string `json:"user_id"`
		} `json:"metadata"`
		Messages []json.RawMessage `json:"messages"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	session := strings.TrimSpace(header.Get(headerClaudeCodeSession))
	if session == "" {
		session = sessionFromClaudeUserID(req.Metadata.UserID)
	}
	if session == "" {
		return ""
	}
	first := ""
	if len(req.Messages) > 0 {
		first = messageText(req.Messages[0])
	}
	h := sha256.New()
	for _, part := range []string{"claude-session", session, model, first} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// sessionFromClaudeUserID 解析 metadata.user_id 中的会话 ID，兼容两种形态：
//   - user_<hash>_account_<uuid>_session_<uuid>
//   - {"device_id":"…","account_uuid":"…","session_id":"…"}
func sessionFromClaudeUserID(userID string) string {
	userID = strings.TrimSpace(userID)
	if strings.HasPrefix(userID, "{") {
		var obj struct {
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal([]byte(userID), &obj) != nil {
			return ""
		}
		return strings.TrimSpace(obj.SessionID)
	}
	const marker = "session_"
	i := strings.LastIndex(userID, marker)
	if i < 0 || (i > 0 && userID[i-1] != '_') {
		return ""
	}
	return userID[i+len(marker):]
}

// messageText 只取文本，忽略 cache_control 等每轮会移动的标记。
func messageText(raw json.RawMessage) string {
	var msg struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return ""
	}
	var text string
	if json.Unmarshal(msg.Content, &text) == nil {
		return text
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(msg.Content, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, block := range blocks {
		b.WriteString(block.Text)
		b.WriteByte(0)
	}
	return b.String()
}

// resolveClaudeSession 查出本对话上次所在的路由，并把会话信息留给 rememberClaudeSession。
func (rt *Runtime) resolveClaudeSession(c *gin.Context, keyID, groupID uint, ref string) uint {
	if ref == "" {
		return 0
	}
	c.Set(ctxKeySessionRef, ref)
	routeID, expiresAt, err := rt.Routes.ResolveSessionRoute(keyID, groupID, ref)
	if err != nil {
		if rt.Log != nil {
			rt.Log.Warn("resolve claude session affinity failed", "group_id", groupID, "err", err)
		}
		return 0
	}
	c.Set(ctxKeySessionRoute, routeID)
	c.Set(ctxKeySessionExpiresAt, expiresAt)
	return routeID
}

// rememberClaudeSession 把对话绑到刚刚成功响应的路由；每个请求最多写一次。
func (rt *Runtime) rememberClaudeSession(c *gin.Context) {
	if c == nil || rt.Service == nil || rt.Routes == nil || c.GetBool(ctxKeySessionRemembered) {
		return
	}
	ref, routeID := c.GetString(ctxKeySessionRef), c.GetUint("context_route_id")
	if ref == "" || routeID == 0 {
		return
	}
	c.Set(ctxKeySessionRemembered, true)
	previous := c.GetUint(ctxKeySessionRoute)
	if previous == routeID && time.Until(c.GetTime(ctxKeySessionExpiresAt)) > sessionAffinityTTL-sessionAffinityRefresh {
		return
	}
	groupID := c.GetUint("context_group_id")
	if err := rt.Routes.BindSessionRoute(c.GetUint("context_key_id"), groupID, routeID, ref, sessionAffinityTTL); err != nil {
		if rt.Log != nil {
			rt.Log.Warn("save claude session affinity failed", "route_id", routeID, "err", err)
		}
		return
	}
	if previous != 0 && previous != routeID && rt.Log != nil {
		rt.Log.Info("claude session moved to another route",
			"request_id", rt.ensureGatewayRequestID(c), "group_id", groupID, "from_route_id", previous, "to_route_id", routeID)
	}
}
