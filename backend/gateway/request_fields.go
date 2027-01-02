// 请求体只完整校验一次，之后按顶层字段的位置取用和改写。
//
// Codex 一次请求平均约 650KB，绝大部分是对话历史。逐个功能各自 json.Unmarshal 整个请求体，
// 会占掉网关一半以上的 CPU。
package gateway

import (
	"bytes"
	"encoding/json"
)

// jsonMember 对象里的一个成员：键，以及值在原文中的范围。
type jsonMember struct {
	key              string
	valStart, valEnd int
}

func (m jsonMember) value(body []byte) []byte { return body[m.valStart:m.valEnd] }

// requestFields 一份请求体的顶层字段。body 不是合法 JSON 对象时 ok 为 false。
type requestFields struct {
	body    []byte
	members []jsonMember
	ok      bool
}

func parseRequestFields(body []byte) requestFields {
	f := requestFields{body: body}
	if json.Valid(body) {
		f.members, f.ok = objectMembers(body)
	}
	return f
}

// pick 拼出一个只含指定顶层字段的小对象，供按字段解析的函数使用；字段顺序与原文一致。
// 键名不区分大小写，与 encoding/json 解到结构体时的规则相同。请求体不合法时原样返回，由调用方照旧判错。
func (f requestFields) pick(names ...string) []byte {
	if !f.ok {
		return f.body
	}
	out := []byte{'{'}
	for _, m := range f.members {
		for _, name := range names {
			if bytes.EqualFold([]byte(m.key), []byte(name)) {
				out = appendMember(out, m.key, m.value(f.body))
				break
			}
		}
	}
	return append(out, '}')
}

// meta 模型、流式、服务档位、推理档位这些小字段。
func (f requestFields) meta() []byte {
	return f.pick("model", "stream", "service_tier", "reasoning_effort", "reasoning", "output_config", "thinking")
}

// billing 计费要看的字段。对话历史只保留声明工具的条目，它们决定是否按图片计费。
func (f requestFields) billing() []byte {
	if !f.ok {
		return f.body
	}
	out := f.pick("n", "size", "resolution", "duration", "tools")
	out = out[:len(out)-1]
	for _, m := range f.members {
		if m.key != "input" {
			continue
		}
		kept := []byte{'['}
		for _, item := range arrayItems(m.value(f.body)) {
			members, ok := objectMembers(item)
			if !ok {
				continue
			}
			for _, field := range members {
				var typ string
				if field.key == "type" && json.Unmarshal(field.value(item), &typ) == nil && jsonString(typ) == "additional_tools" {
					if len(kept) > 1 {
						kept = append(kept, ',')
					}
					kept = append(kept, item...)
					break
				}
			}
		}
		out = appendMember(out, "input", append(kept, ']'))
	}
	return append(out, '}')
}

func appendMember(out []byte, key string, value []byte) []byte {
	if len(out) > 1 {
		out = append(out, ',')
	}
	name, _ := json.Marshal(key)
	out = append(append(out, name...), ':')
	return append(out, value...)
}

// setField 改写顶层字段，其余内容一个字节不动；没有该字段时加在最前。值没变则返回原切片。
func setField(body []byte, key string, value []byte) ([]byte, bool) {
	members, ok := objectMembers(body)
	if !ok {
		return body, false
	}
	found, changed := false, false
	for _, m := range members {
		if m.key == key {
			found = true
			changed = changed || !bytes.Equal(m.value(body), value)
		}
	}
	if found && !changed {
		return body, true
	}
	out := make([]byte, 0, len(body)+len(key)+len(value)+4)
	if found {
		at := 0
		for _, m := range members {
			if m.key == key {
				out = append(append(out, body[at:m.valStart]...), value...)
				at = m.valEnd
			}
		}
		return append(out, body[at:]...), true
	}
	out = appendMember(append(out, '{'), key, value)
	if len(members) > 0 {
		out = append(out, ',')
	}
	return append(out, body[bytes.IndexByte(body, '{')+1:]...), true
}

// dropField 删除顶层字段。
func dropField(body []byte, key string) ([]byte, bool) {
	members, ok := objectMembers(body)
	if !ok {
		return body, false
	}
	out := append(make([]byte, 0, len(body)), '{')
	for _, m := range members {
		if m.key != key {
			out = appendMember(out, m.key, m.value(body))
		}
	}
	return append(out, '}'), true
}

// objectMembers 列出对象的成员。只在结构上认得 JSON，不做完整校验；看不懂时返回 false，不会越界。
func objectMembers(b []byte) ([]jsonMember, bool) {
	i := skipSpace(b, 0)
	if i >= len(b) || b[i] != '{' {
		return nil, false
	}
	var out []jsonMember
	i = skipSpace(b, i+1)
	if i < len(b) && b[i] == '}' {
		return out, skipSpace(b, i+1) == len(b)
	}
	for {
		end := skipString(b, i)
		if end < 0 {
			return nil, false
		}
		key, ok := decodeString(b[i:end])
		if !ok {
			return nil, false
		}
		i = skipSpace(b, end)
		if i >= len(b) || b[i] != ':' {
			return nil, false
		}
		val := skipSpace(b, i+1)
		end = skipValue(b, val)
		if end < 0 {
			return nil, false
		}
		out = append(out, jsonMember{key: key, valStart: val, valEnd: end})
		i = skipSpace(b, end)
		if i >= len(b) {
			return nil, false
		}
		switch b[i] {
		case ',':
			i = skipSpace(b, i+1)
		case '}':
			return out, skipSpace(b, i+1) == len(b)
		default:
			return nil, false
		}
	}
}

// arrayItems 列出数组的元素；不是数组时为空。
func arrayItems(b []byte) [][]byte {
	i := skipSpace(b, 0)
	if i >= len(b) || b[i] != '[' {
		return nil
	}
	var out [][]byte
	for i = skipSpace(b, i+1); i < len(b) && b[i] != ']'; {
		end := skipValue(b, i)
		if end < 0 {
			return out
		}
		out = append(out, b[i:end])
		i = skipSpace(b, end)
		if i < len(b) && b[i] == ',' {
			i = skipSpace(b, i+1)
		}
	}
	return out
}

func skipSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\n' || b[i] == '\t' || b[i] == '\r') {
		i++
	}
	return i
}

// skipString 从开引号跳到闭引号之后；不是字符串或没有结束时返回 -1。
// 用 IndexByte 找引号，几 MB 的图片内容也很快。
func skipString(b []byte, i int) int {
	if i >= len(b) || b[i] != '"' {
		return -1
	}
	for i++; ; {
		n := bytes.IndexByte(b[i:], '"')
		if n < 0 {
			return -1
		}
		i += n
		slashes := 0
		for b[i-1-slashes] == '\\' {
			slashes++
		}
		i++
		if slashes%2 == 0 {
			return i
		}
	}
}

// skipValue 跳过一个值，返回其后的位置；看不懂时返回 -1。
func skipValue(b []byte, i int) int {
	if i >= len(b) {
		return -1
	}
	switch b[i] {
	case '"':
		return skipString(b, i)
	case '{', '[':
		depth := 0
		for i < len(b) {
			switch b[i] {
			case '"':
				if i = skipString(b, i); i < 0 {
					return -1
				}
				continue
			case '{', '[':
				depth++
			case '}', ']':
				if depth--; depth == 0 {
					return i + 1
				}
			}
			i++
		}
		return -1
	default:
		start := i
		for i < len(b) && b[i] != ',' && b[i] != '}' && b[i] != ']' && b[i] != ' ' && b[i] != '\n' && b[i] != '\t' && b[i] != '\r' {
			i++
		}
		if i == start {
			return -1
		}
		return i
	}
}

// decodeString 取出带引号的 JSON 字符串；只有含转义或非 ASCII 时才走完整解码。
func decodeString(quoted []byte) (string, bool) {
	inner := quoted[1 : len(quoted)-1]
	for _, c := range inner {
		if c == '\\' || c >= 0x80 {
			var s string
			err := json.Unmarshal(quoted, &s)
			return s, err == nil
		}
	}
	return string(inner), true
}
