// 网关与插件的接线：在固定位置把请求交给 plugin.Manager。
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

// pluginInfo 请求进来时就知道的事实；选定上游后由 withUpstream 补全。
func (rt *Runtime) pluginInfo(c *gin.Context, key *storage.GatewayKey, group *storage.GatewayGroup, reqID, path string, kind protocolKind, model string, stream bool) plugin.Info {
	return plugin.Info{
		RequestID: reqID, Path: path, Protocol: protocol.NormalizeKind(kind), Model: model, Stream: stream,
		ClientIP: c.ClientIP(), UserAgent: c.Request.UserAgent(),
		Group: plugin.Ref{ID: group.ID, Name: group.Name}, Key: plugin.Ref{ID: key.ID, Name: key.Name},
	}
}

func withUpstream(info plugin.Info, target *upstreamTarget, kind protocolKind, model string, attempt int) *plugin.Info {
	info.Attempt = attempt
	info.UpstreamProtocol, info.UpstreamModel = protocol.NormalizeKind(kind), model
	if target != nil {
		switch {
		case target.Provider != nil:
			info.Upstream = &plugin.Upstream{Kind: plugin.BindProvider, ID: target.Provider.ID, Name: target.Provider.Name}
		case target.Channel != nil:
			info.Upstream = &plugin.Upstream{Kind: plugin.BindMonitor, ID: target.Channel.ID, Name: target.Channel.Name}
		}
	}
	return &info
}

// admitRequest 问准入插件是否放行。
func (rt *Runtime) admitRequest(c *gin.Context, info plugin.Info, body []byte) *plugin.Denial {
	if rt.Plugins.Idle() {
		return nil
	}
	return rt.Plugins.Admit(c.Request.Context(), &plugin.AdmitRequest{Info: info, Headers: plugin.SafeHeaders(c.Request.Header), Body: body})
}

func (rt *Runtime) writePluginDenial(c *gin.Context, kind protocolKind, d *plugin.Denial) {
	if d.RetryAfter > 0 {
		c.Header("Retry-After", strconv.Itoa(d.RetryAfter))
	}
	rt.writeGatewayError(c, kind, d.Status, d.Type, d.Message)
}

// 插件不能改的请求头：鉴权由网关负责，其余由 HTTP 客户端决定。
var pluginLockedHeaders = map[string]bool{
	"authorization": true, "x-api-key": true, "host": true, "content-length": true,
	"transfer-encoding": true, "connection": true, "accept-encoding": true,
}

// applyRequestPlugins 让插件修改即将发出的请求。只处理有正文的 JSON 请求。
func (s *Service) applyRequestPlugins(req *http.Request, target *upstreamTarget, body []byte) {
	if s.Plugins.Idle() || target.Plugin == nil || len(body) == 0 || !json.Valid(body) {
		return
	}
	before := plugin.SafeHeaders(req.Header)
	r := plugin.Request{Info: *target.Plugin, Headers: before, Body: body}
	s.Plugins.Request(req.Context(), &r)
	for k := range before {
		if _, ok := r.Headers[k]; !ok && !pluginLockedHeaders[k] {
			req.Header.Del(k)
		}
	}
	for k, v := range r.Headers {
		if old, ok := before[k]; (!ok || old != v) && !pluginLockedHeaders[k] {
			req.Header.Set(k, v)
		}
	}
	if !bytes.Equal(r.Body, body) {
		next := r.Body
		req.Body = io.NopCloser(bytes.NewReader(next))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(next)), nil }
		req.ContentLength = int64(len(next))
	}
}

// applyResponsePlugins 让插件修改完整的响应：非流式的成功响应，以及任何形式的上游报错。
func (s *Service) applyResponsePlugins(ctx context.Context, target *upstreamTarget, status int, headers http.Header, body []byte) (int, []byte) {
	if s.Plugins.Idle() || target.Plugin == nil {
		return status, body
	}
	r := plugin.Response{Info: *target.Plugin, Status: status, Headers: plugin.SafeHeaders(headers), Body: body}
	s.Plugins.Response(ctx, &r)
	return r.Status, r.Body
}

// applyStreamPlugins 让插件处理流式响应体，之后的读流、转换和计费不变。
// 忽略 stream=true、直接回 JSON 的上游不是 SSE，跳过。
func (s *Service) applyStreamPlugins(ctx context.Context, target *upstreamTarget, resp *http.Response) {
	if s.Plugins.Idle() || target.Plugin == nil || strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") {
		return
	}
	resp.Body = s.Plugins.WrapStream(ctx, target.Plugin, resp.Body)
}

// notifyPlugins 一次上游调用记账后通知插件。
func (rt *Runtime) notifyPlugins(info *plugin.Info, item *storage.GatewayUsageLog) {
	if rt.Plugins.Idle() {
		return
	}
	rt.Plugins.Done(plugin.Result{
		Info: *info, Success: item.Success, Status: item.StatusCode, ErrorType: item.ErrorType, Error: item.ErrorMessage,
		InputTokens: item.InputTokens, OutputTokens: item.OutputTokens,
		CacheReadTokens: item.CacheReadTokens, CacheCreationTokens: item.CacheCreationTokens,
		Cost: item.ActualCost, DurationMS: item.DurationMS, FirstTokenMS: item.FirstTokenMS,
	})
}
