package job

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

// 候选召回与判定输入上限（docs/03 5.7、5.9.1、docs/10 3.2/3.3）。
const (
	MaxMatchCandidates    = 10
	MatchQuestionMaxRunes = 2000
	MatchAnswerMaxRunes   = 500
	MatchTitleMaxRunes    = 60
	MatchSummaryMaxRunes  = 120
)

// recallSource 是源片段侧用于召回重叠打分的文本。
type recallSource struct {
	Question string
	Title    string
	Summary  string
	Keywords string
}

// recallHit 是一条带重叠分的候选。
type recallHit struct {
	score int
	row   model.Question
}

// recallCandidates 按 docs/03 5.9.1 / BR-3 召回候选：
//   - 同一用户、status=ready、物理存在（M1 无软删除）；
//   - 排除当前片段所属问题（excludeQuestionID，防自环，候选列表不送当前问题）；
//   - 不按平台过滤（R-17：questions 无 platform_id，候选查询不带平台条件）；
//   - 召回信号：标题/摘要/关键词的子串命中（与 LIKE '%kw%' 等价，utf8mb4_0900_ai_ci
//     大小写不敏感）+ 关键词交集 + 字符/词元重叠；
//   - 排序：重叠分降序，同分按 last_discussed_at 降序（再按 id 降序稳定），取 Top 10。
func (p *Processor) recallCandidates(ctx context.Context, userID, excludeQuestionID uint64, plan *segmentPlan) ([]ai.MatchCandidate, error) {
	repo := qrepo.New(p.db)
	rows, err := repo.ListReadyForRecall(ctx, userID, excludeQuestionID)
	if err != nil {
		return nil, err
	}
	src := recallSource{
		Question: plan.question,
		Title:    plan.title,
		Summary:  plan.summary,
		Keywords: plan.keywords,
	}
	top := rankRecallCandidates(src, rows, MaxMatchCandidates)
	if len(top) == 0 {
		return nil, nil
	}

	ids := make([]uint64, 0, len(top))
	for _, hit := range top {
		ids = append(ids, hit.row.ID)
	}
	// 契约里的候选视图含 CategoryIDs；提示词不送目录，读取失败不阻断召回。
	catByQuestion := map[uint64][]int64{}
	if catRows, cerr := repo.CategoriesFor(ctx, userID, ids); cerr == nil {
		for _, row := range catRows {
			catByQuestion[row.QuestionID] = append(catByQuestion[row.QuestionID], int64(row.CategoryID))
		}
	}

	out := make([]ai.MatchCandidate, 0, len(top))
	for _, hit := range top {
		row := hit.row
		summary := ""
		if row.Summary != nil {
			summary = *row.Summary
		}
		out = append(out, ai.MatchCandidate{
			QuestionID:      int64(row.ID),
			Title:           truncateRunes(strings.TrimSpace(row.Title), MatchTitleMaxRunes),
			TitleSource:     string(row.TitleSource),
			Keywords:        splitRecallKeywords(row.Keywords),
			Summary:         truncateRunes(strings.TrimSpace(summary), MatchSummaryMaxRunes),
			CategoryIDs:     catByQuestion[row.ID],
			LastDiscussedAt: derefRecallTime(row.LastDiscussedAt),
		})
	}
	return out, nil
}

// rankRecallCandidates 对候选池打分、过滤零重叠项并截断到 limit。
// 拆成纯函数便于单测锁定召回顺序（TC-045）。
func rankRecallCandidates(src recallSource, rows []model.Question, limit int) []recallHit {
	hits := make([]recallHit, 0, len(rows))
	for i := range rows {
		score := overlapScore(src, rows[i])
		if score <= 0 {
			continue
		}
		hits = append(hits, recallHit{score: score, row: rows[i]})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		a, b := hits[i].row.LastDiscussedAt, hits[j].row.LastDiscussedAt
		switch {
		case a != nil && b != nil && !a.Equal(*b):
			return a.After(*b)
		case (a != nil) != (b != nil):
			return a != nil
		default:
			return hits[i].row.ID > hits[j].row.ID
		}
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// overlapScore 计算源片段与候选问题的字符/关键词重叠分；0 表示不召回。
func overlapScore(src recallSource, cand model.Question) int {
	title := normalizeOverlapText(cand.Title)
	summary := ""
	if cand.Summary != nil {
		summary = normalizeOverlapText(*cand.Summary)
	}
	candKeywordsText := normalizeOverlapText(cand.Keywords)
	srcQuestion := normalizeOverlapText(src.Question)
	srcTitle := normalizeOverlapText(src.Title)
	srcSummary := normalizeOverlapText(src.Summary)
	srcKeywordsText := normalizeOverlapText(src.Keywords)
	srcAll := strings.Join([]string{srcTitle, srcQuestion, srcSummary, srcKeywordsText}, " ")
	candAll := strings.Join([]string{title, summary, candKeywordsText}, " ")

	score := 0
	keywordHit := false
	seenSrc := map[string]bool{}
	for _, raw := range splitRecallKeywords(src.Keywords) {
		kw := normalizeOverlapText(raw)
		if !usableRecallKeyword(kw) || seenSrc[kw] {
			continue
		}
		seenSrc[kw] = true
		switch {
		case strings.Contains(title, kw):
			score += 6
			keywordHit = true
		case strings.Contains(candKeywordsText, kw):
			score += 4
			keywordHit = true
		case strings.Contains(summary, kw):
			score += 3
			keywordHit = true
		}
	}
	seenCand := map[string]bool{}
	for _, raw := range splitRecallKeywords(cand.Keywords) {
		kw := normalizeOverlapText(raw)
		if !usableRecallKeyword(kw) || seenSrc[kw] || seenCand[kw] {
			continue
		}
		seenCand[kw] = true
		if strings.Contains(srcAll, kw) {
			score += 3
			keywordHit = true
		}
	}

	shared := sharedOverlapTokens(srcAll, candAll)
	score += shared
	// 只有叠词/虚词级别的单个重叠不算召回；至少一个关键词命中或两个重叠词元。
	if !keywordHit && shared < 2 {
		return 0
	}
	return score
}

// normalizeOverlapText 小写并把非字母/数字折成空格。
func normalizeOverlapText(s string) string {
	var b strings.Builder
	pendingSpace := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if pendingSpace && b.Len() > 0 {
				b.WriteByte(' ')
			}
			pendingSpace = false
			b.WriteRune(r)
		} else {
			pendingSpace = true
		}
	}
	return b.String()
}

// sharedOverlapTokens 返回两侧共享的不同重叠词元数：
// 中文连续片段取相邻二元组（过滤常见虚词/问句套话），英文/数字取完整词。
// M1 不引入中文分词器（docs/03 4.5.2、docs/10 3.2）。
func sharedOverlapTokens(a, b string) int {
	setB := make(map[string]bool, 64)
	for _, tok := range overlapTokens(b) {
		setB[tok] = true
	}
	seen := map[string]bool{}
	shared := 0
	for _, tok := range overlapTokens(a) {
		if seen[tok] || !setB[tok] {
			continue
		}
		seen[tok] = true
		shared++
	}
	return shared
}

func overlapTokens(s string) []string {
	var out []string
	var cjk []rune
	var word []rune
	flushCJK := func() {
		for i := 0; i+1 < len(cjk); i++ {
			pair := string(cjk[i : i+2])
			if recallStopBigrams[pair] {
				continue
			}
			out = append(out, "c:"+pair)
		}
		cjk = cjk[:0]
	}
	flushWord := func() {
		if len(word) < 2 {
			word = word[:0]
			return
		}
		tok := string(word)
		if !recallStopWords[tok] {
			out = append(out, "w:"+tok)
		}
		word = word[:0]
	}
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.Is(unicode.Han, r):
			flushWord()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			word = append(word, r)
		default:
			flushCJK()
			flushWord()
		}
	}
	flushCJK()
	flushWord()
	return out
}

func usableRecallKeyword(kw string) bool {
	if kw == "" || len([]rune(kw)) < 2 {
		return false
	}
	return !recallStopKeywords[kw]
}

func splitRecallKeywords(raw string) []string {
	fields := strings.Fields(raw)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func derefRecallTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}

// recallStopWords 是召回打分时忽略的高频英文词（Mock 的填位词 question/topic/general 也在内）。
var recallStopWords = map[string]bool{
	"question": true, "topic": true, "general": true,
	"the": true, "and": true, "for": true, "with": true, "what": true, "how": true,
	"why": true, "this": true, "that": true, "from": true, "into": true, "your": true,
	"you": true, "are": true, "is": true, "to": true, "of": true, "in": true, "on": true,
	"it": true, "as": true, "by": true, "or": true, "an": true, "be": true, "can": true,
	"do": true, "does": true, "vs": true,
}

// recallStopKeywords 是召回关键词交集里忽略的泛化词，避免“区别/怎么”把无关问题全召回。
var recallStopKeywords = map[string]bool{
	"question": true, "topic": true, "general": true,
	"区别": true, "的区别": true, "差异": true, "对比": true, "比较": true,
	"怎么": true, "如何": true, "什么": true, "为什么": true, "是什么": true,
	"哪些": true, "有哪些": true, "哪个": true, "方法": true, "教程": true,
	"问题": true, "使用": true, "原理": true, "the": true, "and": true, "with": true,
	"how": true, "what": true, "why": true,
}

// recallStopBigrams 过滤不携带主题信息的常见二元组。
var recallStopBigrams = map[string]bool{
	"如何": true, "怎么": true, "什么": true, "为什": true, "可以": true,
	"一个": true, "这个": true, "那个": true, "哪些": true, "哪个": true,
	"是否": true, "以及": true, "还有": true, "我们": true, "你们": true,
	"他们": true, "它们": true, "问题": true, "需要": true, "应该": true,
	"时候": true, "区别": true, "差异": true, "使用": true, "进行": true,
	"通过": true, "如果": true, "因为": true, "所以": true, "但是": true,
	"然后": true, "或者": true, "并且": true, "不是": true, "没有": true,
	"就是": true, "这样": true, "那样": true, "为啥": true, "到底": true,
}
