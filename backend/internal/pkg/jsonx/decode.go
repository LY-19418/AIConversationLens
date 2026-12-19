// Package jsonx 提供容错 JSON 解析与规范化序列化。
//
// 容错解析用于 AI 输出（可能被 ```json 包裹、带尾逗号）；规范化序列化用于
// Idempotency-Key 的 request_hash（键排序、无空白、数组保序）。
package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ErrNoObject 表示文本中找不到平衡的 JSON 对象或数组。
var ErrNoObject = errors.New("jsonx: no balanced json value found")

// DecodeTolerant 先按标准 JSON 解析；失败时依次做：
// 去掉 BOM 与 ``` 代码块围栏、取首个平衡的 {} 或 []、去尾逗号，再解析。
func DecodeTolerant(data []byte, out any) error {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if len(trimmed) > 0 && json.Valid(trimmed) {
		return json.Unmarshal(trimmed, out)
	}

	candidate, err := extractValue(trimmed)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(candidate, out); err == nil {
		return nil
	}
	cleaned := removeTrailingCommas(candidate)
	if err := json.Unmarshal(cleaned, out); err != nil {
		return fmt.Errorf("jsonx: decode failed: %w", err)
	}
	return nil
}

// extractValue 去掉代码块围栏并截取首个平衡的 JSON 值。
func extractValue(data []byte) ([]byte, error) {
	s := string(data)
	if idx := strings.Index(s, "```"); idx >= 0 {
		rest := s[idx+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			// 跳过 ```json 这类语言标注行
			head := strings.TrimSpace(rest[:nl])
			if !strings.ContainsAny(head, "{}[]\"") {
				rest = rest[nl+1:]
			}
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			rest = rest[:end]
		}
		s = rest
	}

	start := -1
	var open byte
	for i := 0; i < len(s); i++ {
		if s[i] == '{' || s[i] == '[' {
			start = i
			open = s[i]
			break
		}
	}
	if start < 0 || open == 0 {
		return nil, ErrNoObject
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
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return []byte(strings.TrimSpace(s[start : i+1])), nil
			}
		}
	}
	return nil, ErrNoObject
}

// removeTrailingCommas 删除对象/数组末尾的多余逗号（字符串内不动）。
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
			j := i + 1
			for j < len(data) && (data[j] == ' ' || data[j] == '\t' || data[j] == '\n' || data[j] == '\r') {
				j++
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue // 丢弃尾逗号
			}
		}
		out = append(out, c)
	}
	return out
}

// Canonical 把 JSON 文本规范化为键排序、无空白的紧凑形式。
// 数组顺序保持不变；数字保留原始写法。
func Canonical(data []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := writeCanonical(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MarshalCanonical 把值序列化为规范化 JSON。
func MarshalCanonical(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return Canonical(raw)
}

func writeCanonical(buf *bytes.Buffer, v any) error {
	switch t := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if t {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case string:
		b, err := json.Marshal(t)
		if err != nil {
			return err
		}
		buf.Write(b)
	case json.Number:
		buf.WriteString(t.String())
	case float64:
		buf.WriteString(strconv.FormatFloat(t, 'f', -1, 64))
	case []any:
		buf.WriteByte('[')
		for i, item := range t {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, err := json.Marshal(k)
			if err != nil {
				return err
			}
			buf.Write(kb)
			buf.WriteByte(':')
			if err := writeCanonical(buf, t[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		raw, err := json.Marshal(t)
		if err != nil {
			return err
		}
		buf.Write(raw)
	}
	return nil
}
