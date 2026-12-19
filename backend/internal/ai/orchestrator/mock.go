package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/prompt"
	"github.com/ai-conversation-lens/backend/internal/ai/schema"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// MockPipeline 是不访问模型的确定性 ai.Pipeline 实现。
//
// 同一份输入永远得到同一份输出，用于后端并行开发、Gate 1 纵向链路与回归夹具。
// 拆分结果会再经 schema.ParseAndValidate 自检，保证与真实链路的校验口径一致。
type MockPipeline struct {
	SkillVersion   string
	MatcherVersion string
}

// NewMockPipeline 返回带版本号的 Mock 编排。
func NewMockPipeline() *MockPipeline {
	return &MockPipeline{
		SkillVersion:   "1.0.0",
		MatcherVersion: "1.2.0",
	}
}

// Compile-time assertions.
var (
	_ ai.Pipeline = (*MockPipeline)(nil)
	_ ai.Matcher  = (*MockPipeline)(nil)
)

// Split 按 user 消息边界产生确定性片段。
//
// 规则：每条 user 消息开启新片段；指代/追问类的 user 消息并入当前片段。
// 片段连续、不重叠、覆盖窗口首尾；片段数严格小于消息数（V12）。
func (m *MockPipeline) Split(ctx context.Context, req ai.SplitRequest) (ai.SplitResult, error) {
	if err := ctx.Err(); err != nil {
		return ai.SplitResult{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
	}
	if len(req.Messages) == 0 {
		return ai.SplitResult{}, apperr.NewDetail(apperr.CodeSplitInvalid, "messages", "窗口为空")
	}

	starts := make([]int, 0, len(req.Messages))
	for i, msg := range req.Messages {
		if !msg.IsUser() {
			continue
		}
		if len(starts) == 0 || !isFollowUp(msg.Content) {
			starts = append(starts, i)
		}
	}
	if len(starts) == 0 {
		return ai.SplitResult{}, apperr.NewDetail(apperr.CodeSplitInvalid, "messages", "窗口内没有 user 消息")
	}

	startSeq := req.Messages[0].SeqNo
	endSeq := req.Messages[len(req.Messages)-1].SeqNo

	segments := make([]mockSegment, 0, len(starts))
	for n, startIdx := range starts {
		endIdx := len(req.Messages) - 1
		if n+1 < len(starts) {
			endIdx = starts[n+1] - 1
		}
		if endIdx < startIdx {
			endIdx = startIdx
		}

		seg := mockSegment{
			SegmentIndex:       n,
			StartSeqNo:         req.Messages[startIdx].SeqNo,
			EndSeqNo:           req.Messages[endIdx].SeqNo,
			AnchorUserSeqNo:    req.Messages[startIdx].SeqNo,
			AnswerSeqNo:        lastAssistantSeq(req.Messages[startIdx : endIdx+1]),
			ExtendsPrevious:    false,
			TopicKey:           fmt.Sprintf("topic-%d", n+1),
			Intent:             detectIntent(req.Messages[startIdx].Content),
			TitleHint:          titleHint(req.Messages[startIdx].Content),
			Confidence:         confidenceFor(n, startIdx),
			IsIncompleteAnswer: false,
		}
		segments = append(segments, seg)
	}

	doc := mockSplitDoc{
		SchemaVersion: ai.SchemaVersion10,
		Range:         mockRange{StartSeqNo: startSeq, EndSeqNo: endSeq},
		Segments:      segments,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return ai.SplitResult{}, apperr.New(apperr.CodeInternal).WithCause(err)
	}

	win := schema.Window{StartSeqNo: startSeq, EndSeqNo: endSeq, Messages: req.Messages}
	result, err := schema.ParseAndValidate(string(raw), win, req.MaxSegments)
	if err != nil {
		return ai.SplitResult{}, err
	}
	result.Meta = ai.Meta{
		Provider:      "mock",
		Model:         "mock-deterministic",
		PromptVersion: prompt.SegmentationVersion,
		SkillVersion:  m.SkillVersion,
		Normalized:    result.Normalized,
		Stage:         "split",
	}
	return result, nil
}

// Match 用固定规则给出确定性判定，不访问模型、不看平台。
func (m *MockPipeline) Match(ctx context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
	if err := ctx.Err(); err != nil {
		return ai.MatchVerdict{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
	}
	if len(req.Candidates) == 0 {
		return ai.MatchVerdict{Verdict: ai.VerdictDifferent, Score: 0, Reason: "候选为空"}, nil
	}

	question := normalizeText(req.QuestionText)
	best := ai.MatchVerdict{Verdict: ai.VerdictDifferent, Score: 0.1, Reason: "没有足够的重合信号"}
	for _, cand := range req.Candidates {
		score, verdict, reason := scoreCandidate(question, cand)
		if score > best.Score {
			best = ai.MatchVerdict{
				Verdict:          verdict,
				TargetQuestionID: cand.QuestionID,
				Score:            score,
				Reason:           reason,
			}
		}
	}
	if best.Verdict == ai.VerdictDifferent {
		best.TargetQuestionID = 0
	}
	return best, nil
}

// Enrich 生成确定性标题、摘要、关键词与目录建议；目录未命中时返回空数组，
// 由 service 统一挂「未分类」。结果会再经 schema.ParseEnrichAndValidate 自检。
func (m *MockPipeline) Enrich(ctx context.Context, req ai.PipelineRequest) (ai.PipelineResult, error) {
	if err := ctx.Err(); err != nil {
		return ai.PipelineResult{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
	}

	items := make([]mockEnrichItem, 0, len(req.Segments))
	for i, view := range req.Segments {
		cats := matchCategoryNames(req.CategoryTree, view.QuestionText+" "+view.Segment.TitleHint, 2)
		var fallback *string
		if len(cats) == 0 {
			value := "uncategorized"
			fallback = &value
		}
		items = append(items, mockEnrichItem{
			SegmentIndex: i,
			Title:        strings.TrimSpace(view.Segment.TitleHint),
			Keywords:     keywordsFrom(view.QuestionText),
			Summary:      mockSummary(view),
			Intent:       detectIntent(view.QuestionText),
			CategoryIDs:  cats,
			Confidence:   0.82,
			Fallback:     fallback,
		})
	}

	doc := mockEnrichDoc{SchemaVersion: ai.SchemaVersion10, Items: items}
	raw, err := json.Marshal(doc)
	if err != nil {
		return ai.PipelineResult{}, apperr.New(apperr.CodeInternal).WithCause(err)
	}

	segments, normalized, err := schema.ParseEnrichAndValidate(string(raw), req)
	if err != nil {
		return ai.PipelineResult{}, err
	}
	return ai.PipelineResult{
		Segments: segments,
		Meta: ai.Meta{
			Provider:      "mock",
			Model:         "mock-deterministic",
			PromptVersion: prompt.EnrichVersion,
			SkillVersion:  m.SkillVersion,
			Normalized:    normalized,
			Stage:         "enrich",
		},
	}, nil
}

type mockSplitDoc struct {
	SchemaVersion string        `json:"schema_version"`
	Range         mockRange     `json:"range"`
	Segments      []mockSegment `json:"segments"`
	Notes         *string       `json:"notes"`
}

type mockEnrichDoc struct {
	SchemaVersion string           `json:"schema_version"`
	Items         []mockEnrichItem `json:"items"`
}

type mockEnrichItem struct {
	SegmentIndex int      `json:"segment_index"`
	Title        string   `json:"title"`
	Keywords     []string `json:"keywords"`
	Summary      string   `json:"summary"`
	Intent       string   `json:"intent"`
	CategoryIDs  []int64  `json:"category_ids"`
	Confidence   float64  `json:"confidence"`
	Fallback     *string  `json:"fallback"`
}

type mockRange struct {
	StartSeqNo int `json:"start_seq_no"`
	EndSeqNo   int `json:"end_seq_no"`
}

type mockSegment struct {
	SegmentIndex       int     `json:"segment_index"`
	StartSeqNo         int     `json:"start_seq_no"`
	EndSeqNo           int     `json:"end_seq_no"`
	AnchorUserSeqNo    int     `json:"anchor_user_seq_no"`
	AnswerSeqNo        int     `json:"answer_seq_no"`
	ExtendsPrevious    bool    `json:"extends_previous_segment"`
	TopicKey           string  `json:"topic_key"`
	Intent             string  `json:"intent"`
	TitleHint          string  `json:"title_hint"`
	Confidence         float64 `json:"confidence"`
	IsIncompleteAnswer bool    `json:"is_incomplete_answer"`
}

var followUpPrefixes = []string{
	"那", "这个", "它", "为什么", "举个例子", "再", "还有", "上面", "这段",
	"接着", "继续", "能再", "能否", "那如果", "还是", "另外", "顺便", "然后",
}

func isFollowUp(content string) bool {
	text := strings.TrimSpace(content)
	if text == "" {
		return false
	}
	for _, prefix := range followUpPrefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func lastAssistantSeq(messages []ai.Msg) int {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].IsAssistant() {
			return messages[i].SeqNo
		}
	}
	return -1
}

func detectIntent(content string) string {
	text := strings.ToLower(content)
	switch {
	case strings.Contains(text, "区别") || strings.Contains(text, "对比") || strings.Contains(text, " vs ") || strings.Contains(text, "差异"):
		return ai.IntentCompare
	case strings.Contains(text, "为什么") || strings.Contains(text, "原因") || strings.Contains(text, "原理"):
		return ai.IntentWhy
	case strings.Contains(text, "怎么") || strings.Contains(text, "如何") || strings.Contains(text, "步骤") || strings.Contains(text, "配置"):
		return ai.IntentHowto
	case strings.Contains(text, "报错") || strings.Contains(text, "错误") || strings.Contains(text, "异常") || strings.Contains(text, "失败"):
		return ai.IntentDebug
	case strings.Contains(text, "是什么") || strings.Contains(text, "什么是") || strings.Contains(text, "概念"):
		return ai.IntentConcept
	default:
		return ai.IntentOther
	}
}

// titleHint 截取首句前 30 rune；不足 4 rune 时补成合法长度。
func titleHint(content string) string {
	text := strings.TrimSpace(content)
	if idx := strings.IndexAny(text, "\n。？！?!"); idx >= 0 {
		text = text[:idx]
	}
	text = strings.Join(strings.Fields(text), " ")
	text = truncateRunes(text, 30)
	if utf8.RuneCountInString(text) < 4 {
		text = "问题片段"
	}
	return text
}

func confidenceFor(segmentIndex, startIndex int) float64 {
	if segmentIndex == 0 && startIndex > 0 {
		return 0.72
	}
	return 0.9
}

func scoreCandidate(question string, cand ai.MatchCandidate) (float64, string, string) {
	title := normalizeText(cand.Title)
	if title == "" {
		return 0, ai.VerdictDifferent, "候选标题为空"
	}
	if question != "" && (question == title || strings.Contains(question, title) || strings.Contains(title, question)) {
		return 0.92, ai.VerdictSame, "问题文本与候选标题指向同一对象"
	}

	if len(cand.Keywords) > 0 {
		hit := 0
		for _, kw := range cand.Keywords {
			kw = normalizeText(kw)
			if kw == "" {
				continue
			}
			if strings.Contains(question, kw) {
				hit++
			}
		}
		coverage := float64(hit) / float64(len(cand.Keywords))
		if hit > 0 && coverage >= 0.5 {
			return 0.86, ai.VerdictSame, "关键词与问题对象高度重合"
		}
		if hit > 0 {
			return 0.66, ai.VerdictRelated, "同属一个主题，但对象或目标不同"
		}
	}

	summary := normalizeText(cand.Summary)
	if summary != "" && sharedBigrams(question, summary) >= 3 {
		return 0.64, ai.VerdictRelated, "摘要与问题有少量重合"
	}
	return 0.2, ai.VerdictDifferent, "对象与领域都不同"
}

func sharedBigrams(a, b string) int {
	ar := []rune(a)
	count := 0
	seen := make(map[string]bool, len(ar))
	for i := 0; i+1 < len(ar); i++ {
		pair := string(ar[i : i+2])
		if strings.ContainsRune(pair, ' ') {
			continue
		}
		if seen[pair] {
			continue
		}
		seen[pair] = true
		if strings.Contains(b, pair) {
			count++
		}
	}
	return count
}

func normalizeText(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func mockSummary(view ai.SegmentView) string {
	text := strings.Join(strings.Fields(strings.TrimSpace(view.AnswerText)), " ")
	if text == "" {
		text = strings.Join(strings.Fields(strings.TrimSpace(view.QuestionText)), " ")
	}
	return text
}

// matchCategoryNames 只按目录名的字面出现做匹配，不引入领域词表。
// 没有命中时返回空数组，由 service 归「未分类」。
func matchCategoryNames(tree []ai.CategoryNode, text string, limit int) []int64 {
	if limit <= 0 {
		return nil
	}
	lower := strings.ToLower(text)
	out := make([]int64, 0, limit)
	for _, node := range tree {
		if node.IsSystem || node.Level < 1 || node.Level > 3 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(node.Name))
		if name == "" || !strings.Contains(lower, name) {
			continue
		}
		out = append(out, node.ID)
		if len(out) == limit {
			break
		}
	}
	return out
}

func keywordsFrom(question string) []string {
	fields := strings.FieldsFunc(question, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '，', '。', '？', '！', '、', ',', '.', '?', '!', '：', ':', '；', ';', '（', '）', '(', ')', '“', '”', '"', '\'':
			return true
		}
		return false
	})
	seen := make(map[string]bool, len(fields))
	out := make([]string, 0, 8)
	for _, f := range fields {
		kw := strings.ToLower(strings.TrimSpace(f))
		if kw == "" || utf8.RuneCountInString(kw) > 32 || seen[kw] {
			continue
		}
		seen[kw] = true
		out = append(out, kw)
		if len(out) == 8 {
			break
		}
	}
	for _, filler := range []string{"question", "topic", "general"} {
		if len(out) >= 3 {
			break
		}
		if !seen[filler] {
			seen[filler] = true
			out = append(out, filler)
		}
	}
	return out
}

func truncateRunes(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	return string(runes[:limit])
}
