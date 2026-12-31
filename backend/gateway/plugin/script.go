package plugin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/dop251/goja"
)

const (
	// ScriptAPI 上传插件使用的接口版本。只增不改时不用动；有不兼容的改动才加一。
	ScriptAPI = 1
	// ScriptMaxBytes 上传代码的大小上限。
	ScriptMaxBytes = 512 << 10
	// 超过这个大小的正文不交给脚本，避免解析拖慢请求
	scriptMaxBody = 16 << 20
	scriptMaxTest = 50
	builtinPrefix = "builtin."
)

var (
	scriptIDPattern   = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)+$`)
	scriptHostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	errScriptTimeout  = errors.New("执行超时")
	promiseType       = reflect.TypeOf((*goja.Promise)(nil))
)

// Script 上传的 JS 插件。每次调用都在全新的沙箱里运行（一条流从头到尾用同一个），
// 请求之间不共享任何变量；沙箱里没有文件、进程和环境变量，联网只能去声明过的主机。
type Script struct {
	manifest Manifest
	program  *goja.Program
	hooks    []Hook
	tests    []string
}

// Compile 解析并检查插件代码，不运行自带的测试。
func Compile(source string) (*Script, error) {
	if len(source) > ScriptMaxBytes {
		return nil, fmt.Errorf("代码不能超过 %d KB", ScriptMaxBytes>>10)
	}
	program, err := goja.Compile("plugin.js", "(function (module, exports) {"+source+"\n})", true)
	if err != nil {
		return nil, fmt.Errorf("语法错误：%w", err)
	}
	s := &Script{program: program}
	ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
	defer cancel()
	sb, err := s.boot(ctx, offlineHost("加载时不能调用"))
	if err != nil {
		return nil, err
	}
	if err := sb.run(ctx, func() error { return s.readDeclaration(sb) }); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Script) readDeclaration(sb *sandbox) error {
	raw, err := sb.toJSON(sb.exports)
	if err != nil {
		return err
	}
	var decl struct {
		API int `json:"api"`
		Manifest
		Hooks json.RawMessage `json:"hooks"` // 函数不会序列化，下面单独读
		Tests json.RawMessage `json:"tests"`
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&decl); err != nil {
		return fmt.Errorf("module.exports 的内容不对：%w", err)
	}
	if decl.API != ScriptAPI {
		return fmt.Errorf("api 应为 %d", ScriptAPI)
	}
	m := decl.Manifest
	if !scriptIDPattern.MatchString(m.ID) || len(m.ID) > 100 {
		return errors.New("id 应为小写、带命名空间的标识，如 me.fix-usage")
	}
	if strings.HasPrefix(m.ID, builtinPrefix) {
		return errors.New("id 不能以 builtin. 开头")
	}
	if strings.TrimSpace(m.Name) == "" || utf8.RuneCountInString(m.Name) > 60 {
		return errors.New("name 不能为空，最多 60 个字")
	}
	if strings.TrimSpace(m.Version) == "" || len(m.Version) > 40 {
		return errors.New("version 不能为空，最多 40 个字符")
	}
	for i, p := range m.Protocols {
		if !slices.Contains([]protocol.Kind{protocol.KindAnthropic, protocol.KindOpenAIChat, protocol.KindOpenAIResponses}, p) {
			return fmt.Errorf("protocols[%d]：%q 不支持，可选 anthropic、openai_chat、openai_responses", i, p)
		}
	}
	for i, host := range m.Network {
		host = strings.ToLower(strings.TrimSpace(host))
		if !scriptHostPattern.MatchString(host) {
			return fmt.Errorf("network[%d]：%q 应为完整主机名，不带协议、端口和通配符", i, host)
		}
		m.Network[i] = host
	}
	keys := map[string]bool{}
	for i, f := range m.Config {
		if f.Label == "" {
			m.Config[i].Label = f.Key
		}
		if err := m.Config[i].validate(); err != nil {
			return err
		}
		if keys[f.Key] {
			return fmt.Errorf("配置项 %s 重复", f.Key)
		}
		keys[f.Key] = true
	}

	hooks, err := sb.functions("hooks")
	if err != nil {
		return err
	}
	known := []Hook{HookAdmit, HookRequest, HookResponse, HookStream, HookDone}
	for _, name := range hooks {
		if !slices.Contains(known, Hook(name)) {
			return fmt.Errorf("不认识的挂载点 %q，可选 admit、request、response、stream、done", name)
		}
	}
	if len(hooks) == 0 {
		return errors.New("hooks 里至少要有一个函数")
	}
	for _, hook := range known {
		if slices.Contains(hooks, string(hook)) {
			s.hooks = append(s.hooks, hook)
		}
	}
	if s.tests, err = sb.functions("tests"); err != nil {
		return err
	}
	if len(s.tests) > scriptMaxTest {
		return fmt.Errorf("tests 最多 %d 个", scriptMaxTest)
	}
	m.Hooks = s.hooks
	s.manifest = m
	return nil
}

// Manifest 实现 Plugin。
func (s *Script) Manifest() Manifest { return s.manifest }

// Tests 自带测试的数量。
func (s *Script) Tests() int { return len(s.tests) }

// RunTests 逐个运行插件自带的测试，抛错即失败。配置取默认值，kv 是临时的，不能联网。
func (s *Script) RunTests() error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*loadTimeout)
	defer cancel()
	for _, name := range s.tests {
		host := offlineHost("测试里不能调用")
		host.KV = memoryKV{}
		host.Config = map[string]any{}
		for _, f := range s.manifest.Config {
			if f.Default != nil {
				host.Config[f.Key] = f.Default
			}
		}
		err := func() error {
			ctx, cancel := context.WithTimeout(ctx, loadTimeout)
			defer cancel()
			sb, err := s.boot(ctx, host)
			if err != nil {
				return err
			}
			return sb.run(ctx, func() error {
				_, err := sb.call("tests", name)
				return err
			})
		}()
		if err != nil {
			return fmt.Errorf("测试「%s」没通过：%w", name, err)
		}
	}
	return nil
}

// Open 实现 Plugin。
func (s *Script) Open(host Host) (Hooks, error) {
	var h Hooks
	for _, hook := range s.hooks {
		switch hook {
		case HookAdmit:
			h.Admit = func(ctx context.Context, r *AdmitRequest) (*Denial, error) { return s.admit(ctx, host, r) }
		case HookRequest:
			h.Request = func(ctx context.Context, r *Request) error { return s.request(ctx, host, r) }
		case HookResponse:
			h.Response = func(ctx context.Context, r *Response) error { return s.response(ctx, host, r) }
		case HookStream:
			h.Stream = func(ctx context.Context, info *Info) (StreamFilter, error) { return s.stream(ctx, host, info) }
		case HookDone:
			h.Done = func(ctx context.Context, r *Result) error {
				return s.invoke(ctx, host, HookDone, r, func(sb *sandbox, arg *goja.Object) error {
					_, err := sb.call("hooks", string(HookDone), arg)
					return err
				})
			}
		}
	}
	return h, nil
}

// invoke 开一个沙箱，把 facts 转成 JS 对象后交给 fn。
func (s *Script) invoke(ctx context.Context, host Host, hook Hook, facts any, fn func(*sandbox, *goja.Object) error) error {
	sb, err := s.boot(ctx, host)
	if err != nil {
		return err
	}
	return sb.run(ctx, func() error {
		arg, err := sb.fromGo(facts)
		if err != nil {
			return err
		}
		return fn(sb, arg.ToObject(sb.vm))
	})
}

func (s *Script) admit(ctx context.Context, host Host, r *AdmitRequest) (denial *Denial, err error) {
	err = s.invoke(ctx, host, HookAdmit, struct {
		Info
		Headers map[string]string `json:"headers"`
	}{r.Info, r.Headers}, func(sb *sandbox, arg *goja.Object) error {
		// 正文可能有几百 KB，多数准入检查用不到，读到时才解析
		var body goja.Value
		getter := sb.vm.ToValue(func(goja.FunctionCall) goja.Value {
			if body == nil {
				body = sb.parseBody(r.Body)
			}
			return body
		})
		if err := arg.DefineAccessorProperty("body", getter, nil, goja.FLAG_FALSE, goja.FLAG_TRUE); err != nil {
			return err
		}
		v, err := sb.call("hooks", string(HookAdmit), arg)
		if err != nil || isNil(v) || v.StrictEquals(sb.vm.ToValue(true)) {
			return err
		}
		out := Denial{}
		if text, ok := v.Export().(string); ok {
			out.Message = text
		} else if _, ok := v.(*goja.Object); ok {
			if err := sb.toGo(v, &out); err != nil {
				return fmt.Errorf("admit 的返回值不对：%w", err)
			}
		}
		if out.Status == 0 {
			out.Status = 403
		}
		if out.Status < 400 || out.Status > 599 {
			return fmt.Errorf("admit 返回的 status %d 应在 400 到 599 之间", out.Status)
		}
		if out.Type == "" {
			out.Type = "permission_error"
		}
		if out.Message == "" {
			out.Message = "request rejected"
		}
		denial = &out
		return nil
	})
	return denial, err
}

func (s *Script) request(ctx context.Context, host Host, r *Request) error {
	if len(r.Body) > scriptMaxBody {
		return nil
	}
	return s.invoke(ctx, host, HookRequest, struct {
		Info
		Headers map[string]string `json:"headers"`
	}{r.Info, r.Headers}, func(sb *sandbox, arg *goja.Object) error {
		body, err := sb.editBody(arg, r.Body, HookRequest)
		if err != nil {
			return err
		}
		var headers map[string]*string
		if err := sb.toGo(arg.Get("headers"), &headers); err != nil {
			return fmt.Errorf("headers 的值应为字符串：%w", err)
		}
		next := make(map[string]string, len(headers))
		for k, v := range headers {
			if v != nil {
				next[strings.ToLower(k)] = *v
			}
		}
		r.Body, r.Headers = body, next
		return nil
	})
}

func (s *Script) response(ctx context.Context, host Host, r *Response) error {
	if len(r.Body) > scriptMaxBody || !utf8.Valid(r.Body) {
		return nil
	}
	return s.invoke(ctx, host, HookResponse, struct {
		Info
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
	}{r.Info, r.Status, r.Headers}, func(sb *sandbox, arg *goja.Object) error {
		body, err := sb.editBody(arg, r.Body, HookResponse)
		if err != nil {
			return err
		}
		var status int
		if err := sb.toGo(arg.Get("status"), &status); err != nil {
			return fmt.Errorf("status 应为整数：%w", err)
		}
		// 只允许把响应改判为失败：失败改成成功会绕过重试和换上游
		if status != r.Status && (status < 400 || status > 599) {
			return fmt.Errorf("status 只能改成 400 到 599，收到 %d", status)
		}
		r.Body, r.Status = body, status
		return nil
	})
}

func (s *Script) stream(ctx context.Context, host Host, info *Info) (StreamFilter, error) {
	var filter StreamFilter
	err := s.invoke(ctx, host, HookStream, info, func(sb *sandbox, arg *goja.Object) error {
		v, err := sb.call("hooks", string(HookStream), arg)
		if err != nil || isNil(v) {
			return err
		}
		handler, ok := goja.AssertFunction(v)
		if !ok {
			return errors.New("stream 应返回处理事件的函数，或什么都不返回")
		}
		filter = &scriptFilter{sb: sb, handler: handler}
		return nil
	})
	return filter, err
}

type scriptFilter struct {
	sb      *sandbox
	handler goja.Callable
}

func (f *scriptFilter) Filter(ev Event) (out []Event, _ Verdict, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), eventTimeout)
	defer cancel()
	err = f.sb.run(ctx, func() error {
		vm := f.sb.vm
		arg := vm.NewObject()
		data := f.sb.parseBody([]byte(ev.Data))
		_ = arg.Set("name", ev.Name)
		_ = arg.Set("data", data)
		before, err := f.sb.toJSON(arg)
		if err != nil {
			return err
		}
		v, err := f.sb.settle(f.handler(goja.Undefined(), arg))
		if err != nil {
			return err
		}
		convert := func(v goja.Value) error {
			if v == goja.Value(arg) {
				after, err := f.sb.toJSON(arg)
				if err != nil {
					return err
				}
				if after == before {
					out = append(out, ev)
					return nil
				}
			}
			item, err := f.sb.toEvent(v)
			out = append(out, item)
			return err
		}
		switch {
		case goja.IsUndefined(v) || v.StrictEquals(vm.ToValue(true)):
			return convert(arg)
		case goja.IsNull(v) || v.StrictEquals(vm.ToValue(false)):
			return nil
		}
		obj, ok := v.(*goja.Object)
		if !ok {
			return errors.New("事件处理函数应返回事件、事件数组、null 或不返回")
		}
		if obj.ClassName() != "Array" {
			return convert(v)
		}
		for i := range int(obj.Get("length").ToInteger()) {
			if err := convert(obj.Get(fmt.Sprint(i))); err != nil {
				return err
			}
		}
		return nil
	})
	return out, Pending, err
}

// sandbox 一个 JS 运行环境，只能单线程使用。
type sandbox struct {
	vm               *goja.Runtime
	exports          *goja.Object
	parse, stringify goja.Callable
	host             Host
	ctx              context.Context // 当前调用的时限，宿主函数使用
}

func (s *Script) boot(ctx context.Context, host Host) (*sandbox, error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(1000)
	sb := &sandbox{vm: vm, host: host}
	err := sb.run(ctx, func() error {
		lib := vm.Get("JSON").ToObject(vm)
		sb.parse, _ = goja.AssertFunction(lib.Get("parse"))
		sb.stringify, _ = goja.AssertFunction(lib.Get("stringify"))
		if err := sb.install(); err != nil {
			return err
		}
		v, err := vm.RunProgram(s.program)
		if err != nil {
			return err
		}
		main, _ := goja.AssertFunction(v)
		module, exports := vm.NewObject(), vm.NewObject()
		_ = module.Set("exports", exports)
		if _, err := main(goja.Undefined(), module, exports); err != nil {
			return err
		}
		obj, ok := module.Get("exports").(*goja.Object)
		if !ok {
			return errors.New("请用 module.exports = { … } 导出插件")
		}
		sb.exports = obj
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sb, nil
}

// run 在时限内执行 fn，把 JS 异常、超时和意外的 panic 都变成 error。
func (sb *sandbox) run(ctx context.Context, fn func() error) (err error) {
	sb.ctx = ctx
	stop := context.AfterFunc(ctx, func() { sb.vm.Interrupt(errScriptTimeout) })
	defer func() {
		if !stop() { // 时限已到，中断可能还没生效，这个沙箱不能再用
			err = errScriptTimeout
		}
	}()
	defer func() {
		var ex *goja.Exception
		if errors.As(err, &ex) {
			err = errors.New(clip(strings.TrimSpace(ex.String()), 600))
		}
	}()
	defer recoverTo(&err)
	return fn()
}

// functions 列出 exports[group] 里的函数名。
func (sb *sandbox) functions(group string) ([]string, error) {
	v := sb.exports.Get(group)
	if isNil(v) {
		return nil, nil
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil, fmt.Errorf("%s 应为对象", group)
	}
	names := obj.Keys()
	for _, name := range names {
		if _, ok := goja.AssertFunction(obj.Get(name)); !ok {
			return nil, fmt.Errorf("%s.%s 应为函数", group, name)
		}
	}
	return names, nil
}

func (sb *sandbox) call(group, name string, args ...goja.Value) (goja.Value, error) {
	owner := sb.exports.Get(group).ToObject(sb.vm)
	fn, ok := goja.AssertFunction(owner.Get(name))
	if !ok {
		return nil, fmt.Errorf("%s.%s 应为函数", group, name)
	}
	return sb.settle(fn(owner, args...))
}

// settle 取出 async 函数的结果。宿主函数都是同步的，返回时应该已经完成。
func (sb *sandbox) settle(v goja.Value, err error) (goja.Value, error) {
	obj, ok := v.(*goja.Object)
	if err != nil || !ok || obj.ExportType() != promiseType {
		return v, err
	}
	p := obj.Export().(*goja.Promise)
	switch p.State() {
	case goja.PromiseStateFulfilled:
		return p.Result(), nil
	case goja.PromiseStateRejected:
		reason := p.Result()
		if o, ok := reason.(*goja.Object); ok {
			if stack := o.Get("stack"); !isNil(stack) {
				return nil, errors.New(clip(stack.String(), 600))
			}
		}
		return nil, errors.New(clip(reason.String(), 600))
	}
	return nil, errors.New("Promise 没有完成；沙箱里没有定时器，请不要等待它")
}

func (sb *sandbox) toJSON(v goja.Value) (string, error) {
	out, err := sb.stringify(goja.Undefined(), v)
	if err != nil {
		return "", err
	}
	if goja.IsUndefined(out) {
		return "null", nil
	}
	return out.String(), nil
}

func (sb *sandbox) toGo(v goja.Value, dst any) error {
	if v == nil {
		return nil
	}
	raw, err := sb.toJSON(v)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), dst)
}

func (sb *sandbox) fromGo(v any) (goja.Value, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return sb.parse(goja.Undefined(), sb.vm.ToValue(string(raw)))
}

// parseBody 是 JSON 就解析，否则给原文。
func (sb *sandbox) parseBody(body []byte) goja.Value {
	text := sb.vm.ToValue(string(body))
	if json.Valid(body) {
		if v, err := sb.parse(goja.Undefined(), text); err == nil {
			return v
		}
	}
	return text
}

// editBody 把正文交给挂载点修改。没改动时返回原始字节，避免重排格式或损失大整数精度。
func (sb *sandbox) editBody(arg *goja.Object, body []byte, hook Hook) ([]byte, error) {
	value := sb.parseBody(body)
	before, err := sb.toJSON(value)
	if err != nil {
		return nil, err
	}
	_ = arg.Set("body", value)
	if _, err := sb.call("hooks", string(hook), arg); err != nil {
		return nil, err
	}
	next := arg.Get("body")
	if isNil(next) {
		return nil, errors.New("body 不能为空")
	}
	after, err := sb.toJSON(next)
	if err != nil {
		return nil, err
	}
	if after == before {
		return body, nil
	}
	if text, ok := next.Export().(string); ok {
		return []byte(text), nil
	}
	return []byte(after), nil
}

func (sb *sandbox) toEvent(v goja.Value) (Event, error) {
	obj, ok := v.(*goja.Object)
	if !ok || isNil(obj.Get("data")) {
		return Event{}, errors.New("事件应为 { name, data }")
	}
	var ev Event
	data := obj.Get("data")
	if text, ok := data.Export().(string); ok {
		ev.Data = text
	} else {
		raw, err := sb.toJSON(data)
		if err != nil {
			return Event{}, err
		}
		ev.Data = raw
	}
	if name := obj.Get("name"); !isNil(name) {
		ev.Name = name.String()
	} else if o, ok := data.(*goja.Object); ok { // 省略 name 时按协议惯例取 data.type
		if t := o.Get("type"); !isNil(t) {
			ev.Name = t.String()
		}
	}
	if strings.ContainsAny(ev.Name, "\r\n") {
		return Event{}, errors.New("事件的 name 不能换行")
	}
	return ev, nil
}

func isNil(v goja.Value) bool { return v == nil || goja.IsUndefined(v) || goja.IsNull(v) }

// install 注入插件可用的全局对象。
func (sb *sandbox) install() error {
	vm := sb.vm
	throw := func(err error) { panic(vm.NewGoError(err)) }
	config := sb.host.Config
	if config == nil {
		config = map[string]any{}
	}
	cfg, err := sb.fromGo(config)
	if err != nil {
		return err
	}
	log := func(call goja.FunctionCall) goja.Value {
		parts := make([]string, len(call.Arguments))
		for i, arg := range call.Arguments {
			if _, ok := arg.(*goja.Object); ok {
				if text, err := sb.toJSON(arg); err == nil && arg.ToObject(vm).ClassName() != "Error" {
					parts[i] = text
					continue
				}
			}
			parts[i] = arg.String()
		}
		sb.host.Log(clip(strings.Join(parts, " "), 1000))
		return goja.Undefined()
	}
	seconds := func(v goja.Value) time.Duration {
		return time.Duration(min(max(v.ToInteger(), 0), int64(kvMaxTTL/time.Second))) * time.Second
	}
	encode := func(sum []byte, how goja.Value) goja.Value {
		if how.String() == "base64" {
			return vm.ToValue(base64.StdEncoding.EncodeToString(sum))
		}
		return vm.ToValue(hex.EncodeToString(sum))
	}
	type fns = map[string]func(goja.FunctionCall) goja.Value
	for name, value := range map[string]any{
		"config":  cfg,
		"log":     log,
		"console": fns{"log": log, "info": log, "warn": log, "error": log},
		"kv": fns{
			"get": func(call goja.FunctionCall) goja.Value {
				v, ok, err := sb.host.KV.Get(sb.ctx, call.Argument(0).String())
				if err != nil {
					throw(err)
				}
				if !ok {
					return goja.Null()
				}
				return sb.parseBody([]byte(v))
			},
			"set": func(call goja.FunctionCall) goja.Value {
				raw, err := sb.toJSON(call.Argument(1))
				if err == nil {
					err = sb.host.KV.Set(sb.ctx, call.Argument(0).String(), raw, seconds(call.Argument(2)))
				}
				if err != nil {
					throw(err)
				}
				return goja.Undefined()
			},
			"del": func(call goja.FunctionCall) goja.Value {
				if err := sb.host.KV.Del(sb.ctx, call.Argument(0).String()); err != nil {
					throw(err)
				}
				return goja.Undefined()
			},
			"incr": func(call goja.FunctionCall) goja.Value {
				n, err := sb.host.KV.Incr(sb.ctx, call.Argument(0).String(), seconds(call.Argument(1)))
				if err != nil {
					throw(err)
				}
				return vm.ToValue(n)
			},
		},
		"fetch": func(call goja.FunctionCall) goja.Value {
			resp, err := sb.fetch(call.Argument(0), call.Argument(1))
			if err != nil {
				throw(err)
			}
			return resp
		},
		"crypto": fns{
			"sha256": func(call goja.FunctionCall) goja.Value {
				sum := sha256.Sum256([]byte(call.Argument(0).String()))
				return encode(sum[:], call.Argument(1))
			},
			"hmacSHA256": func(call goja.FunctionCall) goja.Value {
				mac := hmac.New(sha256.New, []byte(call.Argument(0).String()))
				mac.Write([]byte(call.Argument(1).String()))
				return encode(mac.Sum(nil), call.Argument(2))
			},
		},
		"base64": fns{
			"encode": func(call goja.FunctionCall) goja.Value {
				return vm.ToValue(base64.StdEncoding.EncodeToString([]byte(call.Argument(0).String())))
			},
			"decode": func(call goja.FunctionCall) goja.Value {
				raw, err := base64.StdEncoding.DecodeString(call.Argument(0).String())
				if err != nil {
					throw(err)
				}
				return vm.ToValue(string(raw))
			},
		},
	} {
		if err := vm.Set(name, value); err != nil {
			return err
		}
	}
	return nil
}

func (sb *sandbox) fetch(url, options goja.Value) (goja.Value, error) {
	in := FetchRequest{}
	if o, ok := options.(*goja.Object); ok {
		var opts struct {
			Method  string            `json:"method"`
			Headers map[string]string `json:"headers"`
		}
		if err := sb.toGo(o, &opts); err != nil {
			return nil, fmt.Errorf("fetch 的参数不对：%w", err)
		}
		in.Method, in.Headers = opts.Method, map[string]string{}
		for k, v := range opts.Headers {
			in.Headers[strings.ToLower(k)] = v
		}
		if body := o.Get("body"); !isNil(body) {
			if text, ok := body.Export().(string); ok {
				in.Body = text
			} else {
				raw, err := sb.toJSON(body)
				if err != nil {
					return nil, err
				}
				in.Body = raw
				if in.Headers["content-type"] == "" {
					in.Headers["content-type"] = "application/json"
				}
			}
		}
	}
	in.URL = url.String()
	resp, err := sb.host.Fetch(sb.ctx, in)
	if err != nil {
		return nil, err
	}
	vm := sb.vm
	out := vm.NewObject()
	_ = out.Set("status", resp.Status)
	_ = out.Set("ok", resp.Status >= 200 && resp.Status < 300)
	headers, err := sb.fromGo(resp.Headers)
	if err != nil {
		return nil, err
	}
	_ = out.Set("headers", headers)
	_ = out.Set("text", func(goja.FunctionCall) goja.Value { return vm.ToValue(resp.Body) })
	_ = out.Set("json", func(goja.FunctionCall) goja.Value {
		v, err := sb.parse(goja.Undefined(), vm.ToValue(resp.Body))
		if err != nil {
			panic(vm.NewGoError(errors.New("响应不是 JSON：" + clip(resp.Body, 200))))
		}
		return v
	})
	return out, nil
}

// offlineHost 加载和测试时用的宿主：没有外部副作用。
func offlineHost(reason string) Host {
	return Host{
		KV: noKV{reason},
		Fetch: func(context.Context, FetchRequest) (*FetchResponse, error) {
			return nil, errors.New("fetch：" + reason)
		},
		Log: func(string) {},
	}
}

type noKV struct{ reason string }

func (k noKV) Get(context.Context, string) (string, bool, error) {
	return "", false, errors.New("kv：" + k.reason)
}
func (k noKV) Set(context.Context, string, string, time.Duration) error {
	return errors.New("kv：" + k.reason)
}
func (k noKV) Del(context.Context, string) error { return errors.New("kv：" + k.reason) }
func (k noKV) Incr(context.Context, string, time.Duration) (int64, error) {
	return 0, errors.New("kv：" + k.reason)
}

// memoryKV 单个测试用的临时存储，不处理过期。
type memoryKV map[string]string

func (k memoryKV) Get(_ context.Context, key string) (string, bool, error) {
	v, ok := k[key]
	return v, ok, nil
}
func (k memoryKV) Set(_ context.Context, key, value string, _ time.Duration) error {
	k[key] = value
	return nil
}
func (k memoryKV) Del(_ context.Context, key string) error { delete(k, key); return nil }
func (k memoryKV) Incr(_ context.Context, key string, _ time.Duration) (int64, error) {
	var n int64
	_ = json.NewDecoder(bytes.NewReader([]byte(k[key]))).Decode(&n)
	n++
	k[key] = fmt.Sprint(n)
	return n, nil
}
