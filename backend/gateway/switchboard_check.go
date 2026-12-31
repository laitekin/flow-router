package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
)

const switchCheckTimeout = 60 * time.Second

// SwitchCheckInput 测一条线路：用户用 Inbound 协议请求 Model，线路按 Protocol 发给上游。
type SwitchCheckInput struct {
	GroupID  uint   `json:"group_id"`
	Line     string `json:"line"`
	Protocol string `json:"protocol"`
	Inbound  string `json:"inbound"`
	Model    string `json:"model"`
}

const (
	SwitchTestOK   = "ok"
	SwitchTestWarn = "warn"
	SwitchTestFail = "fail"
	SwitchTestSkip = "skip"
)

type SwitchTest struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type SwitchCheckResult struct {
	Upstream string                   `json:"upstream"` // 实际发给上游用的协议
	Tests    []SwitchTest             `json:"tests"`
	Fact     *storage.GatewayLineFact `json:"fact,omitempty"` // 这次测出来的结论
}

// CheckSwitchLine 用真实请求测一条线路，测之前不改任何接线。
func (a *AdminService) CheckSwitchLine(ctx context.Context, in SwitchCheckInput) (*SwitchCheckResult, error) {
	in.Model = strings.TrimSpace(in.Model)
	if in.Model == "" {
		return nil, errors.New("缺少要测试的模型")
	}
	group, err := a.Groups.FindByID(in.GroupID)
	if err != nil {
		return nil, err
	}
	all, err := a.Routes.ListAll()
	if err != nil {
		return nil, err
	}
	inGroup, err := a.Routes.ListByGroupID(in.GroupID)
	if err != nil {
		return nil, err
	}
	route, err := a.findSwitchRoute(SwitchRoute{Line: in.Line}, inGroup, all)
	if err != nil {
		return nil, err
	}
	if route.NormalizeSourceKind() != storage.GatewayRouteSourceProvider && strings.TrimSpace(route.SourceAPIKeyCipher) == "" {
		key, err := a.provisionSourceKey(ctx, route)
		if err != nil {
			return &SwitchCheckResult{Tests: []SwitchTest{{Name: "连通", Status: SwitchTestFail, Detail: "拿不到上游密钥：" + err.Error()}}}, nil
		}
		route.SourceAPIKeyCipher = key.Cipher
	}
	target, err := a.resolveUpstreamTarget(route)
	if err != nil {
		return &SwitchCheckResult{Tests: []SwitchTest{{Name: "连通", Status: SwitchTestFail, Detail: err.Error()}}}, nil
	}
	a.runtime().applyRouteUserAgentForAdmin(target, group, route)
	model, _ := ResolveModel(in.Model, ParseModelMapping(route.ModelMappingJSON), ParseModelMapping(group.ModelMappingJSON))
	if model == "" {
		model = in.Model
	}
	inbound := protocol.NormalizeKind(protocol.Kind(in.Inbound))
	proto := a.normalizeUpstreamProtocol(in.Protocol)
	if target.Provider != nil && proto == storage.GatewayUpstreamProtocolAuto {
		proto = a.normalizeProviderProtocol(target.Provider.UpstreamProtocol)
	}
	kind := protocol.ResolveUpstream(proto, inbound, model)
	result := &SwitchCheckResult{Upstream: string(kind), Tests: []SwitchTest{}}
	if isImageGenerationModel(model) {
		result.Tests = append(result.Tests, SwitchTest{Name: "连通", Status: SwitchTestSkip, Detail: "生图模型每次都收费，不自动测试"})
		return result, nil
	}
	target.Plugin = withUpstream(plugin.Info{
		Test: true, Protocol: inbound, Model: in.Model, Stream: true, Group: plugin.Ref{ID: group.ID, Name: group.Name},
	}, target, kind, model, 1)

	run := &switchLineTest{a: a, target: target, inbound: inbound, kind: kind, model: model}
	run.client = a.httpClientForTarget(target.Channel, target.Provider)
	defer run.client.CloseIdleConnections()
	tests, kept := run.all(ctx)
	result.Tests = tests
	if kept != nil {
		fact := &storage.GatewayLineFact{Line: in.Line, Protocol: string(kind), ReasoningKept: *kept, Model: model, TestedAt: time.Now()}
		if err := a.Routes.SaveLineFact(fact); err != nil {
			return nil, err
		}
		result.Fact = fact
	}
	return result, nil
}

type switchLineTest struct {
	a             *AdminService
	client        *http.Client
	target        *upstreamTarget
	inbound, kind protocolKind
	model         string
}

// all 返回各项结果；第二个值是这条线路在这种协议下保不保留思考，测不出来就是 nil。
func (t *switchLineTest) all(ctx context.Context) ([]SwitchTest, *bool) {
	thinks := protocol.RequiresReasoningPassback(t.model)
	history := ""
	if thinks {
		history = switchTestReasoning(time.Now().UnixNano())
	}
	var (
		wg          sync.WaitGroup
		full, plain ModelProbeSample
		fullErr     error
		errorTest   SwitchTest
	)
	wg.Add(2)
	go func() { defer wg.Done(); full, fullErr = t.send(ctx, history) }()
	go func() { defer wg.Done(); errorTest = t.badModel(ctx) }()
	if thinks {
		wg.Add(1)
		go func() { defer wg.Done(); plain, _ = t.send(ctx, "") }()
	}
	wg.Wait()

	if fullErr != nil {
		return []SwitchTest{{Name: "连通", Status: SwitchTestFail, Detail: "请求转换失败：" + fullErr.Error()}}, nil
	}
	// 只有思考、没有正文说明字数被思考用完了，线路本身是通的
	answered := full.OK || (full.ReasoningChars > 0 && full.OutputTokens != nil)
	if !answered {
		return []SwitchTest{{Name: "连通", Status: SwitchTestFail, Detail: full.Error}, errorTest}, nil
	}
	tests := []SwitchTest{
		{Name: "连通", Status: SwitchTestOK, Detail: fmt.Sprintf("%.1f 秒答完", float64(full.DurationMS)/1000)},
		{Name: "多轮工具调用", Status: SwitchTestOK},
	}
	if full.InputTokens != nil && *full.InputTokens > 0 && full.OutputTokens != nil && *full.OutputTokens > 0 {
		tests = append(tests, SwitchTest{Name: "用量返回", Status: SwitchTestOK})
	} else {
		tests = append(tests, SwitchTest{Name: "用量返回", Status: SwitchTestWarn, Detail: "上游没有返回用量，会算不准费用"})
	}
	kept := reasoningKept(full, plain)
	switch {
	case !thinks:
		tests = append(tests, SwitchTest{Name: "思考保留", Status: SwitchTestSkip, Detail: "这个模型不需要回传思考"})
	case kept == nil:
		tests = append(tests, SwitchTest{Name: "思考保留", Status: SwitchTestWarn, Detail: "上游没有返回用量，测不出来"})
	case *kept:
		tests = append(tests, SwitchTest{Name: "思考保留", Status: SwitchTestOK})
	default:
		tests = append(tests, SwitchTest{Name: "思考保留", Status: SwitchTestWarn, Detail: "历史思考传到上游后被丢掉了，多轮效果会变差"})
	}
	// 转换本身就会丢思考时，结果不能算到上游头上
	if kept != nil && !*kept && t.kind != protocol.KindOpenAIChat && protocol.NeedsBodyConvert(t.inbound, t.kind) {
		kept = nil
	}
	return append(tests, errorTest), kept
}

// reasoningKept 同一段对话带不带历史思考各发一次：上游真的读了，输入 token 就会明显变多。
func reasoningKept(full, plain ModelProbeSample) *bool {
	kept := false
	if plain.StatusCode == http.StatusBadRequest {
		// 不带思考直接被拒绝，说明上游要求回传思考
		kept = true
		return &kept
	}
	if full.InputTokens == nil || plain.InputTokens == nil || *full.InputTokens == 0 || *plain.InputTokens == 0 {
		return nil
	}
	kept = *full.InputTokens-*plain.InputTokens >= switchTestReasoningWords/2
	return &kept
}

const switchTestReasoningWords = 120

// switchTestReasoning 每次都不一样，免得命中缓存。
func switchTestReasoning(seed int64) string {
	words := []string{"river", "copper", "window", "seven", "garden", "signal", "paper", "winter", "north", "candle", "market", "silver"}
	var b strings.Builder
	for i := range switchTestReasoningWords {
		seed = seed*6364136223846793005 + 1442695040888963407
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(words[uint64(seed)>>33%uint64(len(words))])
	}
	return b.String()
}

// send 按用户的协议组一段带工具调用的多轮对话，走和正式请求一样的转换。
func (t *switchLineTest) send(ctx context.Context, reasoning string) (ModelProbeSample, error) {
	raw, path := switchTestBody(t.inbound, t.model, reasoning)
	body, err := json.Marshal(raw)
	if err != nil {
		return ModelProbeSample{}, err
	}
	fwd, upstreamPath, _, _, err := t.a.prepareUpstreamRequestWithToolBridge(body, t.inbound, t.kind, t.model, true, path)
	if err != nil {
		return ModelProbeSample{}, err
	}
	return t.a.probeRequest(ctx, t.client, t.target, fwd, upstreamPath, t.kind, switchCheckTimeout), nil
}

func switchTestBody(inbound protocolKind, model, reasoning string) (map[string]any, string) {
	const (
		question  = "What is the weather in Paris? Use the tool."
		answer    = `{"temperature_c": 18, "sky": "clear"}`
		arguments = `{"city":"Paris"}`
		about     = "Get the current weather of a city"
		callID    = "call_switchboard_1"
	)
	schema := map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}, "required": []string{"city"}}
	switch inbound {
	case protocol.KindAnthropic:
		assistant := []any{map[string]any{"type": "tool_use", "id": callID, "name": "get_weather", "input": map[string]any{"city": "Paris"}}}
		if reasoning != "" {
			assistant = append([]any{map[string]any{"type": "thinking", "thinking": reasoning, "signature": ""}}, assistant...)
		}
		return map[string]any{"model": model, "stream": true, "max_tokens": 2000,
			"tools": []any{map[string]any{"name": "get_weather", "description": about, "input_schema": schema}},
			"messages": []any{
				map[string]any{"role": "user", "content": question},
				map[string]any{"role": "assistant", "content": assistant},
				map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": callID, "content": answer}}},
			}}, "/v1/messages"
	case protocol.KindOpenAIResponses:
		input := []any{map[string]any{"role": "user", "content": question}}
		if reasoning != "" {
			input = append(input, map[string]any{"type": "reasoning", "id": "rs_switchboard_1",
				"summary": []any{}, "content": []any{map[string]any{"type": "reasoning_text", "text": reasoning}}})
		}
		input = append(input,
			map[string]any{"type": "function_call", "call_id": callID, "name": "get_weather", "arguments": arguments},
			map[string]any{"type": "function_call_output", "call_id": callID, "output": answer})
		return map[string]any{"model": model, "stream": true, "store": false, "max_output_tokens": 2000, "input": input,
			"tools": []any{map[string]any{"type": "function", "name": "get_weather", "description": about, "parameters": schema}}}, "/v1/responses"
	default:
		assistant := map[string]any{"role": "assistant", "content": "",
			"tool_calls": []any{map[string]any{"id": callID, "type": "function", "function": map[string]any{"name": "get_weather", "arguments": arguments}}}}
		if reasoning != "" {
			assistant["reasoning_content"] = reasoning
		}
		return map[string]any{"model": model, "stream": true, "max_tokens": 2000,
			"tools": []any{map[string]any{"type": "function", "function": map[string]any{"name": "get_weather", "description": about, "parameters": schema}}},
			"messages": []any{
				map[string]any{"role": "user", "content": question}, assistant,
				map[string]any{"role": "tool", "tool_call_id": callID, "content": answer},
			}}, "/v1/chat/completions"
	}
}

// badModel 故意请求不存在的模型，看上游报错是不是正常的接口格式。不产生费用。
func (t *switchLineTest) badModel(ctx context.Context) SwitchTest {
	test := SwitchTest{Name: "报错格式", Status: SwitchTestWarn}
	ctx, cancel := context.WithTimeout(ctx, switchCheckTimeout)
	defer cancel()
	const missing = "switchboard-no-such-model"
	raw, path := switchTestBody(t.kind, missing, "")
	raw["stream"] = false
	body, err := json.Marshal(raw)
	if err != nil {
		test.Detail = err.Error()
		return test
	}
	req, err := t.a.buildUpstreamHTTPRequest(ctx, t.target, protocol.PathFor(t.kind, path), http.MethodPost, http.Header{}, body, t.kind, false)
	if err != nil {
		test.Detail = err.Error()
		return test
	}
	resp, err := t.client.Do(req)
	if err != nil {
		test.Detail = "请求没有得到回应"
		return test
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var parsed map[string]any
	switch {
	case bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")):
		test.Detail = "返回的是网页，用户会看到一堆 HTML"
	case resp.StatusCode < 400:
		test.Detail = "不存在的模型也返回成功，模型可能被换掉"
	case json.Unmarshal(data, &parsed) != nil:
		test.Detail = "报错不是 JSON"
	default:
		test.Status = SwitchTestOK
	}
	return test
}
