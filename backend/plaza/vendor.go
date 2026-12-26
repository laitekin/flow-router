package plaza

import (
	"regexp"
	"strings"
)

const otherVendor = "other"

type vendorRule struct {
	key, label string
	pattern    *regexp.Regexp
}

// vendorRules 按模型名归类厂商，从上到下先命中为准；门户用同一套 key 找图标。
var vendorRules = []vendorRule{
	{"anthropic", "Anthropic", regexp.MustCompile(`(?i)^claude`)},
	{"openai", "OpenAI", regexp.MustCompile(`(?i)^(gpt|codex|chatgpt|o[134][-.]|o[134]$|dall-e|sora|whisper|tts|text-embedding)`)},
	{"google", "Google", regexp.MustCompile(`(?i)^(gemini|banana|imagen|veo|gemma)`)},
	{"deepseek", "DeepSeek", regexp.MustCompile(`(?i)^deepseek`)},
	{"moonshot", "Moonshot", regexp.MustCompile(`(?i)^(kimi|moonshot)`)},
	{"zhipu", "智谱", regexp.MustCompile(`(?i)^(glm|cogview|cogvideo|chatglm)`)},
	{"qwen", "通义千问", regexp.MustCompile(`(?i)^(qwen|qwq|qvq)`)},
	{"xai", "xAI", regexp.MustCompile(`(?i)^grok`)},
	{"mistral", "Mistral", regexp.MustCompile(`(?i)^(mistral|codestral|devstral|magistral)`)},
	{"meta", "Meta", regexp.MustCompile(`(?i)^llama`)},
	{"minimax", "MiniMax", regexp.MustCompile(`(?i)^(minimax|abab)`)},
	{"doubao", "豆包", regexp.MustCompile(`(?i)^doubao`)},
	{"xiaomi", "小米 MiMo", regexp.MustCompile(`(?i)^mimo`)},
	{"hunyuan", "腾讯混元", regexp.MustCompile(`(?i)^(hunyuan|hy\d)`)},
	{"stepfun", "阶跃星辰", regexp.MustCompile(`(?i)^step`)},
}

func vendorOf(model string) string {
	model = strings.TrimSpace(model)
	for _, rule := range vendorRules {
		if rule.pattern.MatchString(model) {
			return rule.key
		}
	}
	return otherVendor
}

func defaultVendorLabel(key string) string {
	for _, rule := range vendorRules {
		if rule.key == key {
			return rule.label
		}
	}
	return "其他"
}

func knownVendor(key string) bool {
	if key == otherVendor {
		return true
	}
	for _, rule := range vendorRules {
		if rule.key == key {
			return true
		}
	}
	return false
}
