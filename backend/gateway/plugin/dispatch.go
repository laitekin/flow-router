package plugin

import (
	"bytes"
	"context"
	"io"
	"maps"
	"slices"
	"sync/atomic"
	"time"
)

// active 一个启用中的插件。
type active struct {
	manifest Manifest
	hooks    Hooks
	bindings []Binding
	state    *state
}

func (a *active) covers(info *Info) bool {
	return slices.ContainsFunc(a.bindings, info.matches)
}

// speaks 判断插件是否处理该上游协议。
func (a *active) speaks(info *Info) bool {
	return len(a.manifest.Protocols) == 0 || slices.Contains(a.manifest.Protocols, info.UpstreamProtocol)
}

// call 在时限内运行一个挂载点。返回 false 表示应当作没有这个插件。
// 客户端断开不中止插件，免得算成插件出错。
func (a *active) call(ctx context.Context, hook Hook, timeout time.Duration, fn func(context.Context) (changed bool, err error)) bool {
	if !a.state.begin(hook) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	changed, err := func() (changed bool, err error) {
		defer recoverTo(&err)
		return fn(ctx)
	}()
	if err != nil {
		a.state.fail(hook, err)
		return false
	}
	a.state.succeed(hook, changed)
	return true
}

func (m *Manager) snapshot() []*active {
	if m == nil {
		return nil
	}
	if list := m.active.Load(); list != nil {
		return *list
	}
	return nil
}

// Idle 没有启用任何插件。调用方据此跳过准备工作。
func (m *Manager) Idle() bool { return len(m.snapshot()) == 0 }

// Admit 依次询问准入插件，第一个拒绝的说了算；返回 nil 表示放行。
func (m *Manager) Admit(ctx context.Context, r *AdmitRequest) *Denial {
	for _, a := range m.snapshot() {
		if a.hooks.Admit == nil || !a.covers(&r.Info) {
			continue
		}
		var denial *Denial
		ok := a.call(ctx, HookAdmit, hookTimeout, func(ctx context.Context) (bool, error) {
			d, err := a.hooks.Admit(ctx, r)
			denial = d
			return d != nil, err
		})
		if ok && denial != nil {
			m.log.Info("gateway plugin rejected a request", "plugin", a.manifest.ID, "request_id", r.RequestID,
				"group_id", r.Group.ID, "key_id", r.Key.ID, "status", denial.Status, "message", denial.Message)
			return denial
		}
	}
	return nil
}

// Request 让插件依次修改发往上游的请求；某个插件出错时丢弃它的改动。
func (m *Manager) Request(ctx context.Context, r *Request) {
	for _, a := range m.snapshot() {
		if a.hooks.Request == nil || !a.covers(&r.Info) || !a.speaks(&r.Info) {
			continue
		}
		next := *r
		next.Headers = maps.Clone(r.Headers)
		if a.call(ctx, HookRequest, hookTimeout, func(ctx context.Context) (bool, error) {
			err := a.hooks.Request(ctx, &next)
			return !bytes.Equal(next.Body, r.Body) || !maps.Equal(next.Headers, r.Headers), err
		}) {
			*r = next
		}
	}
}

// Response 让插件依次修改上游的完整响应。
func (m *Manager) Response(ctx context.Context, r *Response) {
	for _, a := range m.snapshot() {
		if a.hooks.Response == nil || !a.covers(&r.Info) || !a.speaks(&r.Info) {
			continue
		}
		next := *r
		if a.call(ctx, HookResponse, hookTimeout, func(ctx context.Context) (bool, error) {
			err := a.hooks.Response(ctx, &next)
			return next.Status != r.Status || !bytes.Equal(next.Body, r.Body), err
		}) {
			r.Status, r.Body = next.Status, next.Body
		}
	}
}

// WrapStream 让插件处理流式响应体；没有插件命中时原样返回。
func (m *Manager) WrapStream(ctx context.Context, info *Info, body io.ReadCloser) io.ReadCloser {
	for _, a := range m.snapshot() {
		if a.hooks.Stream == nil || !a.covers(info) || !a.speaks(info) || !a.state.begin(HookStream) {
			continue
		}
		openCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hookTimeout)
		filter, err := func() (f StreamFilter, err error) {
			defer recoverTo(&err)
			return a.hooks.Stream(openCtx, info)
		}()
		cancel()
		if err != nil {
			a.state.fail(HookStream, err)
			continue
		}
		if filter == nil {
			a.state.succeed(HookStream, false)
			continue
		}
		rec := &recorder{state: a.state}
		if info.Upstream != nil {
			rec.upstream = Binding{Kind: info.Upstream.Kind, ID: info.Upstream.ID}
		}
		body = newFilteredBody(body, filter, rec)
	}
	return body
}

// Done 在后台通知插件，不等待结果。
func (m *Manager) Done(r Result) {
	for _, a := range m.snapshot() {
		if a.hooks.Done == nil || !a.covers(&r.Info) {
			continue
		}
		select {
		case m.doneSlots <- struct{}{}:
		default:
			m.log.Warn("gateway plugin done hooks are backed up, skipping one", "plugin", a.manifest.ID, "request_id", r.RequestID)
			continue
		}
		go func() {
			defer func() { <-m.doneSlots }()
			a.call(context.Background(), HookDone, doneTimeout, func(ctx context.Context) (bool, error) {
				return false, a.hooks.Done(ctx, &r)
			})
		}()
	}
}

// recorder 记录一条流的结果。Close 可能和 Read 并发。
type recorder struct {
	state     *state
	upstream  Binding
	isChanged atomic.Bool
	finished  atomic.Bool
}

func (r *recorder) verdict(v Verdict) {
	r.state.upstream(r.upstream, func(u *UpstreamStats) {
		u.Checked++
		if v == Clean {
			u.CleanStreak++
			return
		}
		now := time.Now()
		u.Affected++
		u.CleanStreak = 0
		u.LastAffectedAt = &now
	})
}

func (r *recorder) changed() {
	r.isChanged.Store(true)
	r.state.upstream(r.upstream, func(u *UpstreamStats) { u.ChangedEvents++ })
}

func (r *recorder) failed(err error) {
	if !r.finished.Swap(true) {
		r.state.fail(HookStream, err)
	}
}

func (r *recorder) closed() {
	if !r.finished.Swap(true) {
		r.state.succeed(HookStream, r.isChanged.Load())
	}
}
