package plugin

import (
	"context"
	"encoding/json"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
)

// SSEDedupeID 重复 SSE 事件修补插件。
const SSEDedupeID = "builtin.sse-dedupe"

// sseDedupe 修补「每个 SSE 事件都连发两遍」的 Anthropic 上游（最早见于河图）。
type sseDedupe struct{}

func (sseDedupe) Manifest() Manifest {
	return Manifest{
		ID:          SSEDedupeID,
		Name:        "重复 SSE 事件去重",
		Version:     "1.0.0",
		Description: "上游把每个流式事件连发两遍时，只留一份。只处理开头就重复的流，正常的流原样放行。",
		Protocols:   []protocol.Kind{protocol.KindAnthropic},
	}
}

func (sseDedupe) Open(Host) (Hooks, error) {
	return Hooks{Stream: func(context.Context, *Info) (StreamFilter, error) { return &sseDedupeFilter{}, nil }}, nil
}

// sseDedupeFilter 先认病、再去重：
//
//   - 一条消息只能有一个 message_start，紧接着又来一个就说明整条流在重复；否则判为正常，不再插手。
//     这样模型真的连续输出两段相同文字时，正常的流不会被误删。
//   - 确认重复后按「成对」去重：每发出一个事件，只丢掉紧跟着的一个相同事件。模型真输出两个
//     相同片段时上游会发四遍，留下两遍。落单的事件（没有第二份）照常保留。
//
// 事件到了就发，不等第二份，所以不增加延迟。
type sseDedupeFilter struct {
	verdict Verdict
	started bool
	twin    *Event // 刚发出、还没等到第二份的事件
}

func (f *sseDedupeFilter) Filter(ev Event) ([]Event, Verdict, error) {
	drop, verdict := f.judge(ev)
	if drop {
		return nil, verdict, nil
	}
	return []Event{ev}, verdict, nil
}

func (f *sseDedupeFilter) judge(ev Event) (drop bool, verdict Verdict) {
	typ := eventType(ev)
	// ping 可能插在一对事件中间，也不影响内容
	if typ == "ping" {
		return false, f.verdict
	}
	if f.verdict == Pending {
		switch {
		case !f.started && typ == "message_start":
			f.started = true
			return false, Pending
		case f.started && typ == "message_start":
			// 不比较内容：两份的消息 ID 即使不同，第二个也不合法
			f.verdict = Affected
			return true, Affected
		case f.started:
			return false, Clean
		default: // 没有 message_start，多半是直接报错
			return false, Skipped
		}
	}
	if f.twin != nil && *f.twin == ev {
		f.twin = nil
		return true, Affected
	}
	f.twin = &ev
	return false, Affected
}

func eventType(ev Event) string {
	if ev.Name != "" {
		return ev.Name
	}
	var payload struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal([]byte(ev.Data), &payload)
	return payload.Type
}
