package job_test

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
)

// segSpec 描述假 Pipeline 的一个片段与其 enrich 结果。
type segSpec struct {
	start, end               int
	title, summary, keywords string
	catIDs                   []int64
}

// fakePipeline 是可控的 ai.Pipeline：Split/Enrich 返回预置结果，Match 由 matchFn 决定。
type fakePipeline struct {
	segments   []ai.Segment
	items      []ai.SegmentedQuestion
	splitMeta  ai.Meta
	enrichMeta ai.Meta
	matchFn    func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error)

	mu            sync.Mutex
	matchCalls    int
	matchRequests []ai.MatchRequest
}

func newFakePipeline(specs ...segSpec) *fakePipeline {
	p := &fakePipeline{
		splitMeta: ai.Meta{
			Provider: "fake-provider", Model: "fake-model",
			PromptVersion: "seg-test-1.0.0", SkillVersion: "1.2.0", Stage: "split",
		},
		enrichMeta: ai.Meta{
			Provider: "fake-provider", Model: "fake-model",
			PromptVersion: "enrich-test-1.0.0", SkillVersion: "1.2.0", Stage: "enrich",
		},
	}
	for i, s := range specs {
		seg := ai.Segment{
			StartSeqNo: s.start, EndSeqNo: s.end,
			AnchorUserSeqNo: s.start, AnswerSeqNo: s.end,
			Confidence: 0.9, TopicKey: "topic-test", Intent: ai.IntentCompare,
			TitleHint: s.title,
		}
		p.segments = append(p.segments, seg)
		item := ai.SegmentedQuestion{
			Segment:     seg,
			Title:       s.title,
			Summary:     s.summary,
			Keywords:    strings.Fields(s.keywords),
			CategoryIDs: s.catIDs,
			Confidence:  0.9,
		}
		_ = i
		p.items = append(p.items, item)
	}
	return p
}

func (p *fakePipeline) Split(_ context.Context, req ai.SplitRequest) (ai.SplitResult, error) {
	segs := append([]ai.Segment(nil), p.segments...)
	return ai.SplitResult{
		StartSeqNo: req.Messages[0].SeqNo,
		EndSeqNo:   req.Messages[len(req.Messages)-1].SeqNo,
		Segments:   segs,
		Meta:       p.splitMeta,
	}, nil
}

func (p *fakePipeline) Enrich(_ context.Context, _ ai.PipelineRequest) (ai.PipelineResult, error) {
	items := append([]ai.SegmentedQuestion(nil), p.items...)
	return ai.PipelineResult{Segments: items, Meta: p.enrichMeta}, nil
}

func (p *fakePipeline) Match(ctx context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
	p.mu.Lock()
	p.matchCalls++
	p.matchRequests = append(p.matchRequests, req)
	fn := p.matchFn
	p.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return ai.MatchVerdict{Verdict: ai.VerdictDifferent, Score: 0.1, Reason: "测试默认 different"}, nil
}

func (p *fakePipeline) calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.matchCalls
}

func (p *fakePipeline) lastRequest() ai.MatchRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.matchRequests) == 0 {
		return ai.MatchRequest{}
	}
	return p.matchRequests[len(p.matchRequests)-1]
}

func b302Pair(user, assistant string) []seedMessage {
	return []seedMessage{
		{role: model.RoleUser, content: user},
		{role: model.RoleAssistant, content: assistant},
	}
}

func b302Categories(t *testing.T, gdb *gorm.DB) (model.Category, model.Category) {
	t.Helper()
	var cats []model.Category
	if err := gdb.Where("user_id = ? AND is_system = 0", 1).Order("id ASC").Limit(2).Find(&cats).Error; err != nil {
		t.Fatalf("查目录种子: %v", err)
	}
	if len(cats) < 2 {
		t.Skipf("非系统目录种子不足: %d", len(cats))
	}
	return cats[0], cats[1]
}

// b302SeedReadyQuestion 直接在构造会话上落一个 ready 问题 + 1 条片段 + 目录关联。
func b302SeedReadyQuestion(t *testing.T, gdb *gorm.DB, conv *model.Conversation, title, summary, keywords string, catID uint64) *model.Question {
	t.Helper()
	var msgs []model.Message
	if err := gdb.Where("conversation_id = ?", conv.ID).Order("seq_no ASC").Limit(2).Find(&msgs).Error; err != nil {
		t.Fatalf("查会话消息: %v", err)
	}
	if len(msgs) < 2 {
		t.Fatalf("会话 %d 消息不足", conv.ID)
	}
	now := time.Now().UTC()
	sum := summary
	firstAt := msgs[0].CollectedAt.UTC()
	lastAt := msgs[1].CollectedAt.UTC()
	q := &model.Question{
		UserID: 1, Title: title, TitleNorm: strings.ToLower(strings.TrimSpace(title)),
		TitleSource: model.SourceAI, Summary: &sum, Keywords: keywords,
		Status: model.QuestionReady, OccurrenceCount: 1,
		FirstDiscussedAt: &firstAt, LastDiscussedAt: &lastAt,
		CategorySource: model.CategoryNone, HasIncompleteOccurrence: false,
		CreatedAt: now, UpdatedAt: now,
	}
	if catID != 0 {
		primary := catID
		q.PrimaryCategoryID = &primary
		q.CategorySource = model.CategoryAuto
	}
	if err := gdb.Create(q).Error; err != nil {
		t.Fatalf("建问题: %v", err)
	}
	preview := msgs[1].Content
	answerID := msgs[1].ID
	occ := &model.QuestionOccurrence{
		QuestionID: q.ID, ConversationID: conv.ID, UserID: 1,
		StartMessageID: msgs[0].ID, EndMessageID: msgs[1].ID, AnswerMessageID: &answerID,
		StartSeqNo: msgs[0].SeqNo, EndSeqNo: msgs[1].SeqNo,
		QuestionContent: msgs[0].Content, AnswerPreview: &preview,
		AnswerPreviewCharCount: uint32(len([]rune(preview))),
		AnswerStatus:           model.AnswerComplete, ContentHash: strings.Repeat("c", 64),
		Source: model.SourceAI, CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(occ).Error; err != nil {
		t.Fatalf("建片段: %v", err)
	}
	if catID != 0 {
		link := &model.QuestionCategory{
			QuestionID: q.ID, CategoryID: catID, UserID: 1,
			Source: model.CategoryAuto, SortOrder: 1, CreatedAt: now,
		}
		if err := gdb.Create(link).Error; err != nil {
			t.Fatalf("建问题目录关联: %v", err)
		}
		if err := gdb.Model(&model.Category{}).Where("id = ?", catID).
			Update("question_count", gorm.Expr("question_count + 1")).Error; err != nil {
			t.Fatalf("更新目录计数: %v", err)
		}
	}
	return q
}

// b302RunJob 入队一个区间并通过 worker 领取执行，返回终态任务行。
func b302RunJob(t *testing.T, gdb *gorm.DB, pipeline ai.Pipeline, conv *model.Conversation) *model.SplitJob {
	t.Helper()
	job := enqueue(t, gdb, conv, 0, int(conv.MaxSeqNo), 3)
	w := newWorker(gdb, pipeline, 1)
	w.RunOnce(context.Background())
	var stored model.SplitJob
	if err := gdb.Where("id = ?", job.ID).Take(&stored).Error; err != nil {
		t.Fatalf("读任务 %d: %v", job.ID, err)
	}
	return &stored
}

func b302Stats(t *testing.T, j *model.SplitJob) map[string]any {
	t.Helper()
	if len(j.Stats) == 0 {
		t.Fatalf("任务 %d stats 为空", j.ID)
	}
	var m map[string]any
	if err := json.Unmarshal(j.Stats, &m); err != nil {
		t.Fatalf("解析 stats 失败: %v (%s)", err, string(j.Stats))
	}
	return m
}

func b302Num(t *testing.T, stats map[string]any, key string) float64 {
	t.Helper()
	v, ok := stats[key]
	if !ok {
		t.Fatalf("stats 缺少 %s: %v", key, stats)
	}
	f, ok := v.(float64)
	if !ok {
		t.Fatalf("stats[%s]=%T，期望数字", key, v)
	}
	return f
}

func b302Occ(t *testing.T, gdb *gorm.DB, convID uint64, start int) model.QuestionOccurrence {
	t.Helper()
	var occ model.QuestionOccurrence
	if err := gdb.Where("conversation_id = ? AND start_seq_no = ?", convID, start).Take(&occ).Error; err != nil {
		t.Fatalf("查片段 (%d,%d): %v", convID, start, err)
	}
	return occ
}

func b302Question(t *testing.T, gdb *gorm.DB, id uint64) model.Question {
	t.Helper()
	var q model.Question
	if err := gdb.Where("id = ?", id).Take(&q).Error; err != nil {
		t.Fatalf("查问题 %d: %v", id, err)
	}
	return q
}

func b302Count(t *testing.T, gdb *gorm.DB, table, where string, args ...any) int64 {
	t.Helper()
	var n int64
	q := gdb.Table(table)
	if where != "" {
		q = q.Where(where, args...)
	}
	if err := q.Count(&n).Error; err != nil {
		t.Fatalf("统计 %s: %v", table, err)
	}
	return n
}

func b302AssertCategoryCounts(t *testing.T, gdb *gorm.DB) {
	t.Helper()
	var rows []struct {
		ID            uint64 `gorm:"column:id"`
		QuestionCount uint32 `gorm:"column:question_count"`
		Actual        int64  `gorm:"column:actual"`
	}
	if err := gdb.Raw(`SELECT c.id, c.question_count,
		(SELECT COUNT(DISTINCT qc.question_id) FROM question_categories qc WHERE qc.category_id = c.id) AS actual
		FROM categories c WHERE c.user_id = 1`).Scan(&rows).Error; err != nil {
		t.Fatalf("核对目录计数: %v", err)
	}
	for _, r := range rows {
		if int64(r.QuestionCount) != r.Actual {
			t.Fatalf("目录 %d question_count=%d，实际关联=%d", r.ID, r.QuestionCount, r.Actual)
		}
	}
}

func b302Approx(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.0005 {
		t.Fatalf("%s=%.4f，期望 %.3f", label, got, want)
	}
}
