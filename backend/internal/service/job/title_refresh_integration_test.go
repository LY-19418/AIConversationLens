package job_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/orchestrator"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

// d01TitlePipeline 是只允许 Enrich 的假管线：Split/Match 被调用即报错。
type d01TitlePipeline struct {
	enrichCalls int
	splitCalls  int
	matchCalls  int
	lastReq     ai.PipelineRequest
	fn          func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error)
}

func (p *d01TitlePipeline) Split(context.Context, ai.SplitRequest) (ai.SplitResult, error) {
	p.splitCalls++
	return ai.SplitResult{}, errors.New("title_refresh 不得调用 Split")
}

func (p *d01TitlePipeline) Match(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
	p.matchCalls++
	return ai.MatchVerdict{}, errors.New("title_refresh 不得调用 Match")
}

func (p *d01TitlePipeline) Enrich(ctx context.Context, req ai.PipelineRequest) (ai.PipelineResult, error) {
	p.enrichCalls++
	p.lastReq = req
	if p.fn != nil {
		return p.fn(ctx, req)
	}
	return ai.PipelineResult{
		Segments: []ai.SegmentedQuestion{{Title: "自动刷新后的新标题"}},
		Meta: ai.Meta{
			Provider: "fake-title", Model: "fake-title-model",
			PromptVersion: "enrich-test-1.0", SkillVersion: "1.0.0", Stage: "enrich",
		},
	}, nil
}

func d01EnqueueTitleJob(t *testing.T, gdb *gorm.DB, conv *model.Conversation, from, to int) *model.SplitJob {
	t.Helper()
	j, created, err := jobrepo.New(gdb).Enqueue(context.Background(), &model.SplitJob{
		UserID: 1, ConversationID: conv.ID, JobType: model.JobTitleRefresh,
		Status: model.JobQueued, Priority: 5, FromSeqNo: from, ToSeqNo: to, MaxAttempts: 3,
	})
	if err != nil {
		t.Fatalf("入队 title_refresh: %v", err)
	}
	if !created {
		t.Fatalf("title_refresh 任务未新建: %+v", j)
	}
	return j
}

func d01ReadJob(t *testing.T, gdb *gorm.DB, id uint64) model.SplitJob {
	t.Helper()
	var j model.SplitJob
	if err := gdb.Where("id = ?", id).Take(&j).Error; err != nil {
		t.Fatalf("读任务 %d: %v", id, err)
	}
	return j
}

// TestD01TitleRefreshWorkerUpdatesTitleOnly 验证 title_refresh 只刷新标题，
// 不调用 Split/Match、不新增片段、不改归属/摘要/关键词/目录。
func TestD01TitleRefreshWorkerUpdatesTitleOnly(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	conv := seedConversation(t, gdb, "标题刷新会话", b302Pair(
		"Go 泛型 comparable 类型约束怎么用", "comparable 允许 == 与 !=，any 允许任意类型。"))
	q := b302SeedReadyQuestion(t, gdb, conv, "旧的构造标题文字", "原摘要保持不动", "旧关键词", cat.ID)
	beforeOcc := b302Occ(t, gdb, conv.ID, 0)
	beforeQCount := b302Count(t, gdb, "questions", "user_id = 1")
	beforeCatCount := b302Question(t, gdb, q.ID).OccurrenceCount

	job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
	pipe := &d01TitlePipeline{}
	newWorker(gdb, pipe, 1).RunOnce(context.Background())

	stored := d01ReadJob(t, gdb, job.ID)
	if stored.Status != model.JobSucceeded {
		t.Fatalf("title_refresh job status=%s error=%v，期望 succeeded", stored.Status, stored.ErrorCode)
	}
	if pipe.splitCalls != 0 || pipe.matchCalls != 0 || pipe.enrichCalls != 1 {
		t.Fatalf("title_refresh 调用次数 split=%d match=%d enrich=%d，期望 0/0/1",
			pipe.splitCalls, pipe.matchCalls, pipe.enrichCalls)
	}
	stats := b302Stats(t, &stored)
	if b302Num(t, stats, "title_refresh_candidates") != 1 ||
		b302Num(t, stats, "title_refresh_updated") != 1 ||
		b302Num(t, stats, "title_refresh_skipped") != 0 ||
		b302Num(t, stats, "title_refresh_failed") != 0 {
		t.Fatalf("title_refresh 统计不符: %v", stats)
	}
	if len(pipe.lastReq.Segments) != 1 {
		t.Fatalf("Enrich 请求片段数=%d，期望 1", len(pipe.lastReq.Segments))
	}
	if pipe.lastReq.Segments[0].QuestionText != beforeOcc.QuestionContent ||
		beforeOcc.AnswerPreview == nil || pipe.lastReq.Segments[0].AnswerText != *beforeOcc.AnswerPreview {
		t.Fatalf("Enrich 输入应使用 occurrence.QuestionContent / AnswerPreview: %+v", pipe.lastReq.Segments[0])
	}
	if pipe.lastReq.Budget.MaxNewCategories != 0 || len(pipe.lastReq.CategoryTree) == 0 {
		t.Fatalf("title_refresh Enrich 预算/目录树不符: budget=%d tree=%d",
			pipe.lastReq.Budget.MaxNewCategories, len(pipe.lastReq.CategoryTree))
	}

	after := b302Question(t, gdb, q.ID)
	if after.Title != "自动刷新后的新标题" {
		t.Fatalf("标题未刷新: %q", after.Title)
	}
	if after.TitleNorm != strings.ToLower("自动刷新后的新标题") || after.TitleSource != model.SourceAI {
		t.Fatalf("title_norm/title_source 不符: %q / %s", after.TitleNorm, after.TitleSource)
	}
	if after.Summary == nil || *after.Summary != "原摘要保持不动" ||
		after.Keywords != "旧关键词" || after.PrimaryCategoryID == nil || *after.PrimaryCategoryID != cat.ID {
		t.Fatalf("title_refresh 不应改摘要/关键词/目录: %+v", after)
	}
	if after.OccurrenceCount != beforeCatCount {
		t.Fatalf("occurrence_count 被改动: %d -> %d", beforeCatCount, after.OccurrenceCount)
	}
	if got := b302Count(t, gdb, "questions", "user_id = 1"); got != beforeQCount {
		t.Fatalf("问题数变化: %d -> %d", beforeQCount, got)
	}
	var occs []model.QuestionOccurrence
	if err := gdb.Where("conversation_id = ?", conv.ID).Find(&occs).Error; err != nil {
		t.Fatalf("查片段: %v", err)
	}
	if len(occs) != 1 || occs[0].ID != beforeOcc.ID || occs[0].QuestionID != q.ID ||
		occs[0].StartSeqNo != beforeOcc.StartSeqNo || occs[0].EndSeqNo != beforeOcc.EndSeqNo ||
		occs[0].MergedAt != nil {
		t.Fatalf("title_refresh 不应新增/修改片段归属: %+v", occs)
	}
	b302AssertCategoryCounts(t, gdb)
}

// TestD01TitleRefreshMockEnrichSuccess 使用真实 MockPipeline.Enrich 成功刷新标题。
func TestD01TitleRefreshMockEnrichSuccess(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	conv := seedConversation(t, gdb, "Mock 标题刷新会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的执行差异", "Next 继续执行后续处理器，Abort 立即终止后续处理器。"))
	q := b302SeedReadyQuestion(t, gdb, conv, "旧的占位标题文本", "原摘要", "gin 中间件 next abort", cat.ID)
	job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
	newWorker(gdb, orchestrator.NewMockPipeline(), 1).RunOnce(context.Background())

	stored := d01ReadJob(t, gdb, job.ID)
	if stored.Status != model.JobSucceeded {
		t.Fatalf("Mock title_refresh status=%s error=%v，期望 succeeded", stored.Status, stored.ErrorCode)
	}
	stats := b302Stats(t, &stored)
	if b302Num(t, stats, "title_refresh_updated") != 1 || b302Num(t, stats, "title_refresh_candidates") != 1 {
		t.Fatalf("Mock title_refresh 统计不符: %v", stats)
	}
	after := b302Question(t, gdb, q.ID)
	if after.Title == q.Title {
		t.Fatalf("Mock Enrich 后标题未变化: %q", after.Title)
	}
	if n := len([]rune(after.Title)); n < 4 || n > 40 {
		t.Fatalf("刷新后的标题长度=%d，期望 4~40: %q", n, after.Title)
	}
	if after.Summary == nil || *after.Summary != "原摘要" || after.Keywords != "gin 中间件 next abort" {
		t.Fatalf("Mock title_refresh 不应覆盖摘要/关键词: %q / %q", deref(after.Summary), after.Keywords)
	}
	if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 1 {
		t.Fatalf("Mock title_refresh 不应新增片段，实际 %d", got)
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// TestD01TitleRefreshSkipsManualAndFailure 验证人工标题跳过、AI 失败/空标题 skipped 且不写兜底片段。
func TestD01TitleRefreshSkipsManualAndFailure(t *testing.T) {
	t.Run("人工标题跳过且不调用模型", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "人工标题会话", b302Pair(
			"Go 泛型 comparable 类型约束怎么用", "comparable 允许 == 与 !=。"))
		q := b302SeedReadyQuestion(t, gdb, conv, "人工命名的标题", "原摘要", "旧关键词", cat.ID)
		if err := gdb.Model(&model.Question{}).Where("id = ?", q.ID).
			Update("title_source", model.SourceManual).Error; err != nil {
			t.Fatalf("置人工标题: %v", err)
		}
		job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
		pipe := &d01TitlePipeline{}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		stored := d01ReadJob(t, gdb, job.ID)
		if stored.Status != model.JobSkipped {
			t.Fatalf("人工标题任务 status=%s，期望 skipped", stored.Status)
		}
		stats := b302Stats(t, &stored)
		if b302Num(t, stats, "title_refresh_candidates") != 1 ||
			b302Num(t, stats, "title_refresh_updated") != 0 ||
			b302Num(t, stats, "title_refresh_skipped") != 1 ||
			b302Num(t, stats, "title_refresh_failed") != 0 {
			t.Fatalf("人工标题统计不符: %v", stats)
		}
		if pipe.enrichCalls != 0 || pipe.splitCalls != 0 {
			t.Fatalf("人工标题不应调用 Enrich/Split: enrich=%d split=%d", pipe.enrichCalls, pipe.splitCalls)
		}
		after := b302Question(t, gdb, q.ID)
		if after.Title != "人工命名的标题" || after.TitleSource != model.SourceManual {
			t.Fatalf("人工标题被改动: %q / %s", after.Title, after.TitleSource)
		}
		if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 1 {
			t.Fatalf("人工标题跳过不应写片段，实际 %d", got)
		}
	})

	t.Run("AI 失败 skipped 不写兜底片段", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "AI 失败标题会话", b302Pair(
			"Go 泛型 comparable 类型约束怎么用", "comparable 允许 == 与 !=。"))
		q := b302SeedReadyQuestion(t, gdb, conv, "失败前的旧标题", "原摘要", "旧关键词", cat.ID)
		job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
		pipe := &d01TitlePipeline{fn: func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
			return ai.PipelineResult{}, apperr.New(apperr.CodeModelTimeout)
		}}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		stored := d01ReadJob(t, gdb, job.ID)
		if stored.Status != model.JobSkipped {
			t.Fatalf("AI 失败任务 status=%s，期望 skipped（不是 failed/partial）", stored.Status)
		}
		stats := b302Stats(t, &stored)
		if b302Num(t, stats, "title_refresh_failed") != 1 || b302Num(t, stats, "title_refresh_updated") != 0 {
			t.Fatalf("AI 失败统计不符: %v", stats)
		}
		after := b302Question(t, gdb, q.ID)
		if after.Title != "失败前的旧标题" || after.TitleSource != model.SourceAI {
			t.Fatalf("AI 失败不应改标题: %q / %s", after.Title, after.TitleSource)
		}
		if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 1 {
			t.Fatalf("AI 失败不应写 D-05′ 兜底片段，实际片段数 %d", got)
		}
		if got := b302Count(t, gdb, "questions", "user_id = 1"); got != 1 {
			t.Fatalf("AI 失败不应新建问题，实际问题数 %d", got)
		}
	})

	t.Run("AI 返回空标题 skipped", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "空标题会话", b302Pair(
			"Go 泛型 comparable 类型约束怎么用", "comparable 允许 == 与 !=。"))
		q := b302SeedReadyQuestion(t, gdb, conv, "空标题前的旧标题", "原摘要", "旧关键词", cat.ID)
		job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
		pipe := &d01TitlePipeline{fn: func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
			return ai.PipelineResult{Segments: []ai.SegmentedQuestion{{Title: "   "}}}, nil
		}}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		stored := d01ReadJob(t, gdb, job.ID)
		if stored.Status != model.JobSkipped {
			t.Fatalf("空标题任务 status=%s，期望 skipped", stored.Status)
		}
		stats := b302Stats(t, &stored)
		if b302Num(t, stats, "title_refresh_failed") != 1 || b302Num(t, stats, "title_refresh_updated") != 0 {
			t.Fatalf("空标题统计不符: %v", stats)
		}
		if after := b302Question(t, gdb, q.ID); after.Title != "空标题前的旧标题" {
			t.Fatalf("空标题不应覆盖原标题: %q", after.Title)
		}
		if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 1 {
			t.Fatalf("空标题不应新增片段，实际 %d", got)
		}
	})
}

// TestD01TitleRefreshOnlyIntersectingSegment 验证只刷新与 job 区间相交的片段所属问题。
func TestD01TitleRefreshOnlyIntersectingSegment(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	conv := seedConversation(t, gdb, "多片段标题刷新会话", []seedMessage{
		{role: model.RoleUser, content: "Go 泛型 comparable 类型约束怎么用"},
		{role: model.RoleAssistant, content: "comparable 允许 == 与 !=。"},
		{role: model.RoleUser, content: "Docker Compose 网络桥接怎么排障"},
		{role: model.RoleAssistant, content: "检查 bridge 驱动与容器网段配置。"},
	})
	q1 := b302SeedReadyQuestion(t, gdb, conv, "第一段旧标题文字", "第一段摘要", "go 泛型 comparable", cat.ID)
	var msgs []model.Message
	gdb.Where("conversation_id = ?", conv.ID).Order("seq_no ASC").Find(&msgs)
	now := time.Now().UTC()
	answerID := msgs[3].ID
	preview := msgs[3].Content
	q2 := &model.Question{
		UserID: 1, Title: "第二段旧标题文字", TitleNorm: "第二段旧标题文字",
		TitleSource: model.SourceAI, Summary: strPtr("第二段摘要"), Keywords: "docker compose network",
		Status: model.QuestionReady, OccurrenceCount: 1,
		FirstDiscussedAt: &msgs[2].CollectedAt, LastDiscussedAt: &msgs[3].CollectedAt,
		PrimaryCategoryID: &cat.ID, CategorySource: model.CategoryAuto,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(q2).Error; err != nil {
		t.Fatalf("建第二问题: %v", err)
	}
	occ2 := &model.QuestionOccurrence{
		QuestionID: q2.ID, ConversationID: conv.ID, UserID: 1,
		StartMessageID: msgs[2].ID, EndMessageID: msgs[3].ID, AnswerMessageID: &answerID,
		StartSeqNo: 2, EndSeqNo: 3, QuestionContent: msgs[2].Content, AnswerPreview: &preview,
		AnswerPreviewCharCount: uint32(len([]rune(preview))), AnswerStatus: model.AnswerComplete,
		ContentHash: strings.Repeat("d", 64), Source: model.SourceAI, CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(occ2).Error; err != nil {
		t.Fatalf("建第二片段: %v", err)
	}
	link := &model.QuestionCategory{QuestionID: q2.ID, CategoryID: cat.ID, UserID: 1, Source: model.CategoryAuto, SortOrder: 1, CreatedAt: now}
	if err := gdb.Create(link).Error; err != nil {
		t.Fatalf("建第二问题目录: %v", err)
	}
	gdb.Model(&model.Category{}).Where("id = ?", cat.ID).Update("question_count", gorm.Expr("question_count + 1"))

	job := d01EnqueueTitleJob(t, gdb, conv, 2, 3)
	pipe := &d01TitlePipeline{}
	newWorker(gdb, pipe, 1).RunOnce(context.Background())

	stored := d01ReadJob(t, gdb, job.ID)
	if stored.Status != model.JobSucceeded {
		t.Fatalf("第二段标题刷新 status=%s", stored.Status)
	}
	if pipe.enrichCalls != 1 || len(pipe.lastReq.Segments) != 1 ||
		pipe.lastReq.Segments[0].QuestionText != msgs[2].Content {
		t.Fatalf("应只对区间 [2,3] 的片段调用一次 Enrich: calls=%d req=%+v", pipe.enrichCalls, pipe.lastReq.Segments)
	}
	if got := b302Question(t, gdb, q1.ID).Title; got != "第一段旧标题文字" {
		t.Fatalf("区间外第一段标题被改动: %q", got)
	}
	if got := b302Question(t, gdb, q2.ID).Title; got != "自动刷新后的新标题" {
		t.Fatalf("相交片段标题未刷新: %q", got)
	}
	if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 2 {
		t.Fatalf("title_refresh 不应增删片段，期望 2 实际 %d", got)
	}
	b302AssertCategoryCounts(t, gdb)
}

// TestD01TitleRefreshLeaseExpiryNeverWritesFallback 验证 title_refresh 的
// max_attempts/租约过期兜底路径绝不调用 WriteFallback 写片段。
func TestD01TitleRefreshLeaseExpiryNeverWritesFallback(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "标题任务租约过期会话", b302Pair(
		"Go 泛型 comparable 类型约束怎么用", "comparable 允许 == 与 !=。"))
	job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
	// 模拟 running 且租约过期、attempt 已达 max_attempts=1。
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"status": model.JobRunning, "attempt": 1, "max_attempts": 1, "lease_owner": "dead-title-worker",
		"lease_expires_at": time.Now().UTC().Add(-time.Minute),
	}).Error; err != nil {
		t.Fatalf("制造过期租约: %v", err)
	}
	pipe := &d01TitlePipeline{fn: func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
		return ai.PipelineResult{}, errors.New("should not call enrich in reclaim")
	}}
	newWorker(gdb, pipe, 1).RunOnce(context.Background())

	stored := d01ReadJob(t, gdb, job.ID)
	if stored.Status != model.JobFailed {
		t.Fatalf("租约过期 title_refresh status=%s，期望 failed", stored.Status)
	}
	if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 0 {
		t.Fatalf("title_refresh 租约过期兜底不得写片段，实际 %d", got)
	}
	if got := b302Count(t, gdb, "questions", "user_id = 1"); got != 0 {
		t.Fatalf("title_refresh 租约过期兜底不得建问题，实际 %d", got)
	}

	// 直接调用 WriteFallback 也必须对 title_refresh 安全空操作。
	stats, err := jobsvc.NewProcessor(gdb, pipe).WriteFallback(context.Background(), &model.SplitJob{
		ID: job.ID, UserID: 1, ConversationID: conv.ID, JobType: model.JobTitleRefresh, FromSeqNo: 0, ToSeqNo: 1,
	})
	if err != nil {
		t.Fatalf("WriteFallback(title_refresh): %v", err)
	}
	if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 0 {
		t.Fatalf("WriteFallback(title_refresh) 不得写片段，实际 %d", got)
	}
	if stats == nil {
		t.Fatalf("WriteFallback(title_refresh) 应返回说明统计")
	}
}

func strPtr(s string) *string { return &s }
