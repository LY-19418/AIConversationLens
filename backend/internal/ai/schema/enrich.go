package schema

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
)

// enrichWire 是 enrich-1.0 的解析视图。指针用于区分“字段缺失”和“零值”。
type enrichWire struct {
	SchemaVersion *string           `json:"schema_version"`
	Items         *[]enrichItemWire `json:"items"`
}

type enrichItemWire struct {
	SegmentIndex  *int               `json:"segment_index"`
	Title         *string            `json:"title"`
	Keywords      *[]string          `json:"keywords"`
	Summary       *string            `json:"summary"`
	Intent        *string            `json:"intent"`
	CategoryIDs   *[]int64           `json:"category_ids"`
	NewCategories *[]newCategoryWire `json:"new_categories"`
	Confidence    *float64           `json:"confidence"`
	Fallback      *string            `json:"fallback"`
}

type newCategoryWire struct {
	Name     *string `json:"name"`
	ParentID *int64  `json:"parent_id"`
	Reason   *string `json:"reason"`
}

// ParseEnrichAndValidate 解析并校验 enrich-1.0，返回与请求片段一一对应的结果。
//
// 能安全修正的偏差直接修正并计数（标题截断、摘要截断、关键词清理、目录去重/截断、
// 父目录降级、uncategorized 清空）；无法安全修正的返回 40004，不静默写入非法值。
func ParseEnrichAndValidate(raw string, req ai.PipelineRequest) ([]ai.SegmentedQuestion, int, error) {
	cleaned, err := RepairJSON(raw)
	if err != nil {
		return nil, 0, unparsable(err)
	}

	var wire enrichWire
	if err := json.Unmarshal(cleaned, &wire); err != nil {
		return nil, 0, unparsable(err)
	}
	if wire.SchemaVersion == nil || *wire.SchemaVersion != ai.SchemaVersion10 {
		return nil, 0, unparsable(nil)
	}
	if wire.Items == nil {
		return nil, 0, invalid("items", "缺失")
	}
	if len(*wire.Items) != len(req.Segments) {
		return nil, 0, invalid("items", "必须与请求片段一一对应")
	}

	tree := make(map[int64]ai.CategoryNode, len(req.CategoryTree))
	for _, node := range req.CategoryTree {
		tree[node.ID] = node
	}

	remainingNew := req.Budget.MaxNewCategories - req.Budget.UsedToday
	if remainingNew < 0 {
		remainingNew = 0
	}

	out := make([]ai.SegmentedQuestion, len(req.Segments))
	seen := make(map[int]bool, len(req.Segments))
	totalNew := 0
	normalized := 0

	for i, wi := range *wire.Items {
		if err := requireEnrichFields(wi, i); err != nil {
			return nil, 0, err
		}
		idx := *wi.SegmentIndex
		if idx < 0 || idx >= len(req.Segments) {
			return nil, 0, invalid("items["+itoa(i)+"].segment_index", "超出片段范围")
		}
		if seen[idx] {
			return nil, 0, invalid("items["+itoa(i)+"].segment_index", "重复的片段序号")
		}
		seen[idx] = true

		view := req.Segments[idx]

		title, titleFallback, n, err := normalizeEnrichTitle(*wi.Title, view, idx)
		if err != nil {
			return nil, 0, err
		}
		normalized += n

		summary, n := normalizeEnrichSummary(*wi.Summary, view)
		normalized += n

		keywords, n, err := normalizeEnrichKeywords(*wi.Keywords)
		if err != nil {
			return nil, 0, invalid("items["+itoa(i)+"].keywords", err.Error())
		}
		normalized += n

		if !validIntents[*wi.Intent] {
			return nil, 0, invalid("items["+itoa(i)+"].intent", "不在允许的枚举内")
		}
		if *wi.Confidence < 0 || *wi.Confidence > 1 {
			return nil, 0, invalid("items["+itoa(i)+"].confidence", "必须在 0~1 之间")
		}

		categoryIDs, n, err := normalizeCategoryIDs(*wi.CategoryIDs, tree)
		if err != nil {
			return nil, 0, invalid("items["+itoa(i)+"].category_ids", err.Error())
		}
		normalized += n

		newCats, n, err := normalizeNewCategories(wi.NewCategories, tree)
		if err != nil {
			return nil, 0, invalid("items["+itoa(i)+"].new_categories", err.Error())
		}
		normalized += n

		fallback := ""
		if wi.Fallback != nil {
			fallback = strings.TrimSpace(*wi.Fallback)
		}
		switch fallback {
		case "", "uncategorized":
		default:
			return nil, 0, invalid("items["+itoa(i)+"].fallback", "只允许 uncategorized 或省略")
		}
		if fallback == "uncategorized" {
			if len(categoryIDs) > 0 {
				normalized++
			}
			if len(newCats) > 0 {
				normalized++
			}
			categoryIDs = nil
			newCats = nil
		}

		// 5.4 硬规则 1：category_ids 与 new_categories 合计映射后最多 2 个。
		if len(categoryIDs)+len(newCats) > 2 {
			keep := 2 - len(categoryIDs)
			if keep < 0 {
				keep = 0
			}
			if keep < len(newCats) {
				newCats = newCats[:keep]
			}
			normalized++
		}

		totalNew += len(newCats)
		if totalNew > remainingNew {
			return nil, 0, invalid("items["+itoa(i)+"].new_categories", "超出 new_categories 预算")
		}

		out[idx] = ai.SegmentedQuestion{
			Segment:       view.Segment,
			Title:         title,
			Summary:       summary,
			Keywords:      keywords,
			CategoryIDs:   categoryIDs,
			NewCategories: newCats,
			TitleFallback: titleFallback,
			Confidence:    *wi.Confidence,
		}
	}

	if len(seen) != len(req.Segments) {
		return nil, 0, invalid("items", "片段序号不完整")
	}
	return out, normalized, nil
}

func requireEnrichFields(wi enrichItemWire, index int) error {
	prefix := "items[" + itoa(index) + "]"
	switch {
	case wi.SegmentIndex == nil:
		return invalid(prefix+".segment_index", "缺失")
	case wi.Title == nil:
		return invalid(prefix+".title", "缺失")
	case wi.Keywords == nil:
		return invalid(prefix+".keywords", "缺失")
	case wi.Summary == nil:
		return invalid(prefix+".summary", "缺失")
	case wi.Intent == nil:
		return invalid(prefix+".intent", "缺失")
	case wi.CategoryIDs == nil:
		return invalid(prefix+".category_ids", "缺失")
	case wi.Confidence == nil:
		return invalid(prefix+".confidence", "缺失")
	}
	return nil
}

func normalizeEnrichTitle(raw string, view ai.SegmentView, index int) (string, bool, int, error) {
	title := cleanTitle(raw)
	normalized := 0
	if title != strings.TrimSpace(raw) {
		normalized++
	}

	if utf8.RuneCountInString(title) > 40 {
		title = truncateTitle(title, 40)
		normalized++
	}
	if titleUsable(title) {
		return title, false, normalized, nil
	}

	title = fallbackTitle(view, index)
	return title, true, normalized + 1, nil
}

func cleanTitle(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

var bannedTitlePrefixes = []string{"如何", "怎么", "请问", "帮我", "我想"}

func titleUsable(title string) bool {
	n := utf8.RuneCountInString(title)
	if n < 4 || n > 40 {
		return false
	}
	if strings.ContainsAny(title, "?？") {
		return false
	}
	for _, prefix := range bannedTitlePrefixes {
		if strings.HasPrefix(title, prefix) {
			return false
		}
	}
	if isPureDigits(title) {
		return false
	}
	han := countHan(title)
	if han > 0 {
		return han >= 4
	}
	return len(strings.Fields(title)) >= 2
}

func isPureDigits(s string) bool {
	has := false
	for _, r := range s {
		if unicode.IsDigit(r) {
			has = true
			continue
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		return false
	}
	return has
}

func countHan(s string) int {
	n := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			n++
		}
	}
	return n
}

// fallbackTitle 按 5.4/BR-5.7 的口径从问题或回答首句生成标题。
func fallbackTitle(view ai.SegmentView, index int) string {
	for _, source := range []string{view.QuestionText, view.AnswerText} {
		candidate := firstSentence(source, 40)
		candidate = strings.TrimSpace(candidate)
		candidate = strings.Trim(candidate, " \t\r\n\"'“”‘’`-:：,，;；。")
		for _, prefix := range bannedTitlePrefixes {
			if strings.HasPrefix(candidate, prefix) {
				candidate = strings.TrimSpace(strings.TrimPrefix(candidate, prefix))
				break
			}
		}
		candidate = strings.Trim(candidate, " \t\r\n\"'“”‘’`-:：,，;；。")
		if utf8.RuneCountInString(candidate) > 40 {
			candidate = truncateTitle(candidate, 40)
		}
		if titleUsable(candidate) {
			return candidate
		}
	}
	return "未命名问题 · 片段" + itoa(index+1)
}

func normalizeEnrichSummary(raw string, view ai.SegmentView) (string, int) {
	normalized := 0
	summary := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if summary != strings.TrimSpace(raw) {
		normalized++
	}

	answerText := strings.Join(strings.Fields(strings.TrimSpace(view.AnswerText)), " ")
	answerPrefix := truncateRunes(answerText, 120)
	if answerPrefix != "" && (summary == answerPrefix ||
		(utf8.RuneCountInString(summary) >= 120 && strings.HasPrefix(summary, answerPrefix))) {
		summary = firstSentence(view.QuestionText, 60)
		normalized++
	}
	if summary == "" {
		summary = firstSentence(view.QuestionText, 60)
		normalized++
	}
	if utf8.RuneCountInString(summary) > 200 {
		summary = truncateAtSentence(summary, 200)
		normalized++
	}
	return summary, normalized
}

func normalizeEnrichKeywords(raw []string) ([]string, int, error) {
	normalized := 0
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, 8)
	for _, item := range raw {
		original := strings.TrimSpace(item)
		kw := strings.ToLower(original)
		if kw != original {
			normalized++
		}
		kw = strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, kw)
		if kw == "" {
			normalized++
			continue
		}
		if utf8.RuneCountInString(kw) > 32 {
			kw = truncateRunes(kw, 32)
			normalized++
		}
		if seen[kw] {
			normalized++
			continue
		}
		seen[kw] = true
		out = append(out, kw)
	}
	if len(out) > 8 {
		out = out[:8]
		normalized++
	}
	if len(out) < 3 {
		return nil, 0, errText("至少需要 3 个关键词")
	}
	return out, normalized, nil
}

func normalizeCategoryIDs(ids []int64, tree map[int64]ai.CategoryNode) ([]int64, int, error) {
	normalized := 0
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, 2)
	for _, id := range ids {
		node, ok := tree[id]
		if !ok {
			return nil, 0, errText("目录 " + itoa64(id) + " 不在 CategoryTree 内")
		}
		if node.Level < 1 || node.Level > 3 {
			return nil, 0, errText("目录 " + itoa64(id) + " 层级超出 1~3")
		}
		if seen[id] {
			normalized++
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) > 2 {
		out = out[:2]
		normalized++
	}
	return out, normalized, nil
}

func normalizeNewCategories(raw *[]newCategoryWire, tree map[int64]ai.CategoryNode) ([]ai.NewCategory, int, error) {
	if raw == nil {
		return nil, 0, nil
	}
	if len(*raw) > 3 {
		return nil, 0, errText("单批最多 3 个新目录")
	}

	normalized := 0
	out := make([]ai.NewCategory, 0, len(*raw))
	for i, item := range *raw {
		prefix := "new_categories[" + itoa(i) + "]"
		if item.Name == nil {
			return nil, 0, errText(prefix + ".name 缺失")
		}
		if item.ParentID == nil {
			return nil, 0, errText(prefix + ".parent_id 缺失")
		}

		name := strings.TrimSpace(*item.Name)
		if n := utf8.RuneCountInString(name); n < 2 || n > 12 {
			return nil, 0, errText(prefix + ".name 必须为 2~12 rune")
		}
		for _, r := range name {
			if unicode.IsPunct(r) || unicode.IsSymbol(r) {
				return nil, 0, errText(prefix + ".name 不能含标点或符号")
			}
		}

		parentID := *item.ParentID
		if parentID != 0 {
			parent, ok := tree[parentID]
			if !ok {
				return nil, 0, errText(prefix + ".parent_id 不在 CategoryTree 内")
			}
			if parent.Level >= 3 {
				parentID = parent.ParentID
				normalized++
			}
		}

		reason := ""
		if item.Reason != nil {
			reason = strings.TrimSpace(*item.Reason)
			if utf8.RuneCountInString(reason) > 200 {
				reason = truncateRunes(reason, 200)
				normalized++
			}
		}
		out = append(out, ai.NewCategory{Name: name, ParentID: parentID, Reason: reason})
	}
	return out, normalized, nil
}

// firstSentence 取首句并截到 limit rune；句末标点不进入结果。
func firstSentence(s string, limit int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	cut := len(s)
	for i, r := range s {
		switch r {
		case '\n', '。', '！', '？', '!', '?':
			cut = i
		}
		if cut < len(s) {
			break
		}
	}
	s = strings.TrimSpace(s[:cut])
	s = strings.TrimSpace(strings.TrimRight(s, "。！？!?，,；;：:"))
	if utf8.RuneCountInString(s) > limit {
		s = truncateRunes(s, limit)
	}
	return s
}

// truncateAtSentence 截到 limit 内最近的句末；没有句末时硬截断。
func truncateAtSentence(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	for i := limit - 1; i >= 20; i-- {
		switch runes[i] {
		case '。', '！', '？', '.', '!', '?':
			return strings.TrimSpace(string(runes[:i+1]))
		}
	}
	return strings.TrimSpace(string(runes[:limit]))
}

func truncateTitle(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return strings.TrimSpace(s)
	}
	cut := limit
	for i := limit - 1; i >= limit/2; i-- {
		if unicode.IsSpace(runes[i]) || unicode.IsPunct(runes[i]) {
			cut = i
			break
		}
	}
	return strings.TrimSpace(string(runes[:cut]))
}

func itoa64(n int64) string {
	return itoa(int(n))
}

// errText 让字段级错误文案可读，同时不引入额外错误类型。
type errText string

func (e errText) Error() string { return string(e) }
