// Package schema 负责 AI 输出的容错解析与结构校验。
//
// 解析层只做"让文本变成 JSON"：去 BOM、去代码块围栏、取首个平衡对象、去尾逗号。
// 结构层按 docs/03 5.5 的 V1~V12 校验；V9/V10/V11 只修正、不重试。
package schema

import "errors"

// ErrNoJSONObject 表示文本中找不到 JSON 对象。
var ErrNoJSONObject = errors.New("schema: 找不到 JSON 对象")

// ErrUnbalancedJSON 表示对象的括号不配对（通常是被截断）。
var ErrUnbalancedJSON = errors.New("schema: JSON 对象括号不配对")

// RepairJSON 把模型输出整理成一个可解析的 JSON 对象。
//
// 顺序与 docs/03 5.1 一致：去代码块围栏 → 取首个平衡 {} → 去尾逗号。
// 返回值是对象本身，前后的解释性文字会被丢弃。
func RepairJSON(raw string) ([]byte, error) {
	s := stripBOM(raw)
	s = stripCodeFence(s)

	object, err := firstBalancedObject(s)
	if err != nil {
		return nil, err
	}
	return removeTrailingCommas(object), nil
}

func stripBOM(s string) string {
	if len(s) >= 3 && s[0] == 0xEF && s[1] == 0xBB && s[2] == 0xBF {
		return s[3:]
	}
	return s
}

// stripCodeFence 处理 ```json ... ``` 或 ``` ... ```。
func stripCodeFence(s string) string {
	idx := indexOf(s, "```")
	if idx < 0 {
		return s
	}
	rest := s[idx+3:]

	// 跳过语言标注行（```json / ```JSON），但不要把对象本身当标注。
	if nl := indexByte(rest, '\n'); nl >= 0 {
		head := trimSpace(rest[:nl])
		if head != "" && !containsAny(head, "{}[]\"") {
			rest = rest[nl+1:]
		}
	}
	if end := indexOf(rest, "```"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// firstBalancedObject 从第一个 '{' 开始，按字符串与转义规则找到配对的 '}'。
func firstBalancedObject(s string) ([]byte, error) {
	start := indexByte(s, '{')
	if start < 0 {
		return nil, ErrNoJSONObject
	}

	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return []byte(s[start : i+1]), nil
			}
		}
	}
	return nil, ErrUnbalancedJSON
}

// removeTrailingCommas 删除对象/数组最后一个元素后的逗号（字符串内不处理）。
func removeTrailingCommas(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString := false
	escaped := false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out = append(out, c)
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			// 向后看第一个非空白字符，若为 } 或 ] 则丢弃逗号。
			j := i + 1
			for j < len(data) && isSpace(data[j]) {
				j++
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// 下面几个小工具避免在热路径上引入额外依赖；行为与 strings 一致。
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && isSpace(s[start]) {
		start++
	}
	for end > start && isSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func containsAny(s, chars string) bool {
	for i := 0; i < len(s); i++ {
		for j := 0; j < len(chars); j++ {
			if s[i] == chars[j] {
				return true
			}
		}
	}
	return false
}
