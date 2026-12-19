package job

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 标题与摘要的服务端兜底规则（docs/03 5.4、docs/10 2.7、BR-5.7/BR-12）。
const (
	TitleMinRunes   = 4
	TitleMaxRunes   = 40
	SummaryMaxRunes = 200
	SummaryFallback = 60
	PreviewFoldRun  = 600
)

var bannedTitlePrefixes = []string{"如何", "怎么", "请问", "帮我", "我想"}

// cleanTitle 去空白、换行与首尾问号，压成单行并截到 40 rune。
func cleanTitle(raw string) string {
	text := strings.TrimSpace(raw)
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.ReplaceAll(text, "\t", " ")
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Trim(text, " .,，。;；:：!！?？\"'“”‘’")
	text = truncateRunes(text, TitleMaxRunes)
	return strings.TrimSpace(text)
}

// titleUsable 校验自动标题：4~40 rune、非纯数字、不以问句套话开头。
func titleUsable(title string) bool {
	n := utf8.RuneCountInString(title)
	if n < TitleMinRunes || n > TitleMaxRunes {
		return false
	}
	allDigits := true
	for _, r := range title {
		if !unicode.IsDigit(r) {
			allDigits = false
			break
		}
	}
	if allDigits {
		return false
	}
	for _, prefix := range bannedTitlePrefixes {
		if strings.HasPrefix(title, prefix) {
			return false
		}
	}
	return true
}

// fallbackTitle 按三级兜底生成合法标题：title_hint → 片段首条 user 首句 → 会话标题 + 片段序号。
// 保证返回非空且 4~40 rune，绝不写入空标题或超长标题。
func fallbackTitle(hint, question, conversationTitle string, index int) string {
	for _, candidate := range []string{hint, firstSentence(question, TitleMaxRunes), question} {
		if title := cleanTitle(candidate); titleUsable(title) {
			return title
		}
	}
	base := cleanTitle(conversationTitle)
	if !titleUsable(base) {
		base = "未命名问题"
	}
	if index > 0 {
		base = cleanTitle(fmt.Sprintf("%s · 片段%d", base, index+1))
	}
	if utf8.RuneCountInString(base) < TitleMinRunes {
		base = cleanTitle(base + " 问题")
	}
	if utf8.RuneCountInString(base) < TitleMinRunes {
		base = "未命名问题"
	}
	return truncateRunes(base, TitleMaxRunes)
}

// normalizeSummary 保证摘要 1~200 rune：空取问题首句，超长按句末截断，整段搬运回答时改取首句。
func normalizeSummary(raw, question, answer string) string {
	summary := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if summary == "" {
		return firstSentence(question, SummaryFallback)
	}
	summary = truncateSummary(summary, SummaryMaxRunes)
	if utf8.RuneCountInString(summary) >= 120 && answer != "" && firstRunes(answer, 120) == summary {
		return firstSentence(question, SummaryFallback)
	}
	return summary
}

// truncateSummary 在 200 rune 内优先按句末截断，避免切断代码或句子。
func truncateSummary(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	window := runes[:limit]
	cut := 0
	for i, r := range window {
		switch r {
		case '。', '！', '？', '.', '!', '?':
			cut = i + 1
		}
	}
	if cut >= 60 {
		return strings.TrimSpace(string(window[:cut]))
	}
	return strings.TrimSpace(string(window))
}

// firstSentence 取首句（中文句号/问号/叹号或换行），再按 limit 截断。
func firstSentence(text string, limit int) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if idx := strings.IndexAny(trimmed, "。！？!?\n"); idx > 0 {
		trimmed = strings.TrimSpace(trimmed[:idx])
	}
	return truncateRunes(trimmed, limit)
}

// normalizeKeywords 小写、去空、去重、最多 8 个，空格拼接。
func normalizeKeywords(words []string) string {
	seen := make(map[string]bool, len(words))
	out := make([]string, 0, 8)
	for _, word := range words {
		kw := strings.ToLower(strings.TrimSpace(word))
		if kw == "" || seen[kw] || utf8.RuneCountInString(kw) > 32 {
			continue
		}
		seen[kw] = true
		out = append(out, kw)
		if len(out) == 8 {
			break
		}
	}
	return strings.Join(out, " ")
}

func truncateRunes(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

func firstRunes(s string, limit int) string {
	return truncateRunes(strings.TrimSpace(s), limit)
}
