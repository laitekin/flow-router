package protocol

import "strings"

// Chat 上游没有独立的思考条目，历史思考只能写在 assistant 消息的 reasoning_content 上。
// DeepSeek / Kimi / GLM 等在思考模式下要求把它原样带回：丢了之后，模型拿到工具结果时
// 看不到自己为什么调用工具，会反复乱调，官方端点则直接返回 400。

// RequiresReasoningPassback 判断该模型是否要求在历史里带回 reasoning_content，
// 对齐 sub2api ResolveThinkingProtocol == PassbackRequired。
// 只对这些模型写该字段：其他 Chat 上游（OpenAI、Gemini 等）不认识它，可能直接拒绝请求。
func RequiresReasoningPassback(model string) bool {
	id := ModelIDBase(model)
	for _, prefix := range []string{"deepseek-", "kimi-", "moonshot-", "glm-", "minimax-m"} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	// Qwen 只有 -thinking 变体需要
	if strings.Contains(id, "-thinking") {
		for _, prefix := range []string{"qwen-", "qwen2-", "qwen3-", "qwen4-"} {
			if strings.HasPrefix(id, prefix) {
				return true
			}
		}
	}
	return false
}

// ModelIDBase 取 provider/model 的最后一段并转小写。
func ModelIDBase(model string) string {
	id := strings.TrimSpace(model)
	return strings.ToLower(strings.TrimSpace(id[strings.LastIndex(id, "/")+1:]))
}

// finishReasoningPassback 收尾转换好的 chat messages：
// 不需要回传的模型去掉 reasoning_content；需要的，把本轮思考补到后续没有思考的工具调用上
// （模型常常一轮只思考一次再连续调用多个工具，而上游要求每条工具调用消息都带）。
func finishReasoningPassback(messages []any, model string) {
	passback := RequiresReasoningPassback(model)
	turn := ""
	for _, raw := range messages {
		msg, _ := raw.(map[string]any)
		if msg == nil {
			continue
		}
		if !passback {
			delete(msg, "reasoning_content")
			continue
		}
		switch msg["role"] {
		case "user":
			turn = ""
		case "assistant":
			if own, _ := msg["reasoning_content"].(string); own != "" {
				turn = own
			} else if calls, _ := msg["tool_calls"].([]any); len(calls) > 0 && turn != "" {
				msg["reasoning_content"] = turn
			}
		}
	}
}

// responsesReasoningText 取 reasoning 条目的明文：优先 summary，没有再看 content。
// 只有 encrypted_content 时返回空。
func responsesReasoningText(item map[string]any) string {
	for _, key := range []string{"summary", "content"} {
		parts, _ := item[key].([]any)
		var texts []string
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			if t, _ := part["text"].(string); t != "" {
				texts = append(texts, t)
			}
		}
		if len(texts) > 0 {
			return strings.Join(texts, "\n")
		}
	}
	return ""
}

// anthropicThinkingText 取 assistant content 里的思考明文；redacted_thinking 没有明文，忽略。
func anthropicThinkingText(content any) string {
	blocks, _ := content.([]any)
	var texts []string
	for _, raw := range blocks {
		block, _ := raw.(map[string]any)
		if block["type"] != "thinking" {
			continue
		}
		if t, _ := block["thinking"].(string); t != "" {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "\n")
}

// appendAssistantChatMessage 追加一条 assistant 消息。
// Responses 把同一步的文本和工具调用拆成多个条目，chat 里它们是同一条消息：
// 拆开的话，思考会落在文本那条上，工具调用那条就没有了。两条纯文本不合并。
func appendAssistantChatMessage(messages []any, msg map[string]any) []any {
	if len(messages) == 0 {
		return append(messages, msg)
	}
	prev, _ := messages[len(messages)-1].(map[string]any)
	if prev == nil || prev["role"] != "assistant" {
		return append(messages, msg)
	}
	prevCalls, _ := prev["tool_calls"].([]any)
	calls, _ := msg["tool_calls"].([]any)
	if len(prevCalls) == 0 && len(calls) == 0 {
		return append(messages, msg)
	}
	content, ok := joinAssistantContent(prev["content"], msg["content"])
	if !ok {
		return append(messages, msg)
	}
	prev["content"] = content
	if len(calls) > 0 {
		prev["tool_calls"] = append(prevCalls, calls...)
	}
	prevReasoning, _ := prev["reasoning_content"].(string)
	if reasoning, _ := msg["reasoning_content"].(string); reasoning != "" {
		prev["reasoning_content"] = joinNonEmpty(prevReasoning, reasoning, "\n")
	}
	return messages
}

// joinAssistantContent 合并两段 assistant content；带图片等多段内容时不合并。
func joinAssistantContent(a, b any) (any, bool) {
	if a == nil || a == "" {
		return b, true
	}
	if b == nil || b == "" {
		return a, true
	}
	as, aok := a.(string)
	bs, bok := b.(string)
	if !aok || !bok {
		return nil, false
	}
	return as + "\n\n" + bs, true
}

func joinNonEmpty(a, b, sep string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + sep + b
}

// reasoningSummaryPart 是 response.reasoning_summary_part.added / done 的载荷。
func reasoningSummaryPart(outputIndex int, itemID, text string) map[string]any {
	return map[string]any{
		"output_index":  outputIndex,
		"summary_index": 0,
		"item_id":       itemID,
		"part":          map[string]any{"type": "summary_text", "text": text},
	}
}
