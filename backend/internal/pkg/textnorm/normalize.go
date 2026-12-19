// Package textnorm 提供与 docs/03 2.8.2 一致的文本规范化。
//
// 归一化结果用于计算 content_hash 与 dedupe_key；不改变入库原文。
package textnorm

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Normalize 按冻结口径规范化文本：
//  1. Unicode NFKC
//  2. 换行统一为 \n
//  3. 去掉首尾空白
//  4. 去掉每行行尾空白
//  5. 连续 3 个以上空行压缩为 2 个
//  6. 不做大小写转换（代码大小写有意义）
func Normalize(s string) string {
	if s == "" {
		return ""
	}

	s = norm.NFKC.String(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		line = strings.TrimRight(line, " \t\v\f")
		if line == "" {
			blank++
			if blank > 2 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, line)
	}

	return strings.TrimSpace(strings.Join(out, "\n"))
}

// RuneCount 返回字符（rune）数。中文按 1 个字符计。
func RuneCount(s string) int {
	return len([]rune(s))
}

// TruncateRunes 按字符截断，不切断多字节字符；未截断时 truncated=false。
func TruncateRunes(s string, limit int) (string, bool) {
	if limit < 0 {
		return s, false
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s, false
	}
	return string(runes[:limit]), true
}

// SqueezeSpaces 把连续空白合并为一个空格并去首尾，用于关键词比较。
func SqueezeSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
