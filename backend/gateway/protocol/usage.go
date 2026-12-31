package protocol

import "maps"

// chatUsageToResponses 把 Chat Completions 的 usage 换成 Responses 的写法，流式和非流式共用。
//
// 下游按这份 usage 计费：缓存命中的数量丢了，用户就会按原价付缓存的钱。
// 各家的缓存字段不同（OpenAI 放在 prompt_tokens_details，DeepSeek 用 prompt_cache_hit_tokens），
// 统一写到 input_tokens_details.cached_tokens；input_tokens 仍是含缓存的总数。
func chatUsageToResponses(u map[string]any) map[string]any {
	usage := map[string]any{}
	if len(u) == 0 {
		return usage
	}
	input, hasInput := asInt(u["prompt_tokens"])
	if hasInput {
		usage["input_tokens"] = input
	}
	output, hasOutput := asInt(u["completion_tokens"])
	if hasOutput {
		usage["output_tokens"] = output
	}
	if hasInput || hasOutput {
		usage["total_tokens"] = input + output
	}

	details, _ := u["prompt_tokens_details"].(map[string]any)
	details = maps.Clone(details)
	if _, ok := details["cached_tokens"]; !ok {
		for _, key := range []string{"cache_read_input_tokens", "cache_read_tokens", "cached_tokens", "prompt_cache_hit_tokens", "cache_hit_tokens"} {
			if v, ok := asInt(u[key]); ok && v > 0 {
				if details == nil {
					details = map[string]any{}
				}
				details["cached_tokens"] = v
				break
			}
		}
	}
	if details != nil {
		usage["input_tokens_details"] = details
	}
	if d, ok := u["completion_tokens_details"].(map[string]any); ok {
		usage["output_tokens_details"] = d
	}
	if v, ok := asInt(u["cache_creation_input_tokens"]); ok && v > 0 {
		usage["cache_creation_input_tokens"] = v
	}
	return usage
}

// chatUsageToAnthropic 把 Chat Completions 的 usage 换成 Messages 的写法，流式和非流式共用。
//
// 下游同样按它计费。Messages 的 input_tokens 不含缓存，要从 Chat 的总数里减掉。
func chatUsageToAnthropic(u map[string]any) map[string]any {
	r := chatUsageToResponses(u)
	input, _ := asInt(r["input_tokens"])
	output, _ := asInt(r["output_tokens"])
	created, _ := asInt(r["cache_creation_input_tokens"])
	details, _ := r["input_tokens_details"].(map[string]any)
	cached, _ := asInt(details["cached_tokens"])
	return map[string]any{
		"input_tokens":                max(0, input-cached-created),
		"output_tokens":               output,
		"cache_read_input_tokens":     cached,
		"cache_creation_input_tokens": created,
	}
}

// responsesUsageToChat 是 chatUsageToResponses 的反向；两边的输入总数都含缓存。
func responsesUsageToChat(u map[string]any) map[string]any {
	usage := map[string]any{}
	input, hasInput := asInt(u["input_tokens"])
	if hasInput {
		usage["prompt_tokens"] = input
	}
	output, hasOutput := asInt(u["output_tokens"])
	if hasOutput {
		usage["completion_tokens"] = output
	}
	if hasInput || hasOutput {
		usage["total_tokens"] = input + output
	}
	if d, ok := u["input_tokens_details"].(map[string]any); ok {
		usage["prompt_tokens_details"] = d
	}
	if d, ok := u["output_tokens_details"].(map[string]any); ok {
		usage["completion_tokens_details"] = d
	}
	if v, ok := asInt(u["cache_creation_input_tokens"]); ok && v > 0 {
		usage["cache_creation_input_tokens"] = v
	}
	return usage
}

// anthropicUsageToChat 是 chatUsageToAnthropic 的反向：把缓存读写加回输入总数。
func anthropicUsageToChat(u map[string]any) map[string]any {
	input, _ := asInt(u["input_tokens"])
	output, _ := asInt(u["output_tokens"])
	cached, _ := asInt(u["cache_read_input_tokens"])
	created, _ := asInt(u["cache_creation_input_tokens"])
	input += cached + created
	usage := map[string]any{
		"prompt_tokens":         input,
		"completion_tokens":     output,
		"total_tokens":          input + output,
		"prompt_tokens_details": map[string]any{"cached_tokens": cached},
	}
	if created > 0 {
		usage["cache_creation_input_tokens"] = created
	}
	return usage
}
