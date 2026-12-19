package job_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/orchestrator"
	"github.com/ai-conversation-lens/backend/internal/ai/prompt"
	"github.com/ai-conversation-lens/backend/internal/model"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

// TestB302CrossPlatformMergeNoPlatformFilter 构造 doubao 候选与 deepseek 片段，
// 验证候选召回/判定不按平台过滤，归并后同一问题含两个平台的片段（R-17 / AC-37）。
func TestB302CrossPlatformMergeNoPlatformFilter(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	var doubao model.Platform
	if err := gdb.Where("code = ?", "doubao").Take(&doubao).Error; err != nil {
		t.Fatalf("doubao 平台种子缺失: %v", err)
	}
	targetConv := seedConversation(t, gdb, "豆包目标会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别", "Next 在处理器前执行，Abort 终止后续链。"))
	if err := gdb.Model(&model.Conversation{}).Where("id = ?", targetConv.ID).
		Update("platform_id", doubao.ID).Error; err != nil {
		t.Fatalf("设置目标会话平台 doubao: %v", err)
	}
	targetQ := b302SeedReadyQuestion(t, gdb, targetConv,
		"Gin 中间件 Next 与 Abort 对比", "Next 与 Abort 控制方式不同", "gin 中间件 next abort", cat.ID)
	sourceConv := seedConversation(t, gdb, "DeepSeek 来源会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别是什么", "新片段回答：Next 进入下一个处理器，Abort 跳过剩余处理器。"))
	fake := newFakePipeline(segSpec{
		start: 0, end: 1, title: "Gin 中间件 Next 与 Abort 区别", summary: "新片段摘要",
		keywords: "gin 中间件 next abort", catIDs: []int64{int64(cat.ID)},
	})
	fake.matchFn = func(_ context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
		found := false
		for _, c := range req.Candidates {
			if c.QuestionID == int64(targetQ.ID) {
				found = true
			}
		}
		if !found {
			t.Errorf("doubao 平台的目标问题 %d 不应被平台过滤掉: %+v", targetQ.ID, req.Candidates)
		}
		return ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: int64(targetQ.ID), Score: 0.850}, nil
	}
	job := b302RunJob(t, gdb, fake, sourceConv)
	if job.Status != model.JobSucceeded {
		t.Fatalf("job status=%s，期望 succeeded", job.Status)
	}
	occ := b302Occ(t, gdb, sourceConv.ID, 0)
	if occ.QuestionID != targetQ.ID || occ.MergedAt == nil {
		t.Fatalf("跨平台同题应归并: %+v", occ)
	}
	rows, err := qrepo.New(gdb).PlatformsFor(context.Background(), []uint64{targetQ.ID})
	if err != nil {
		t.Fatalf("PlatformsFor: %v", err)
	}
	codes := map[string]bool{}
	for _, r := range rows {
		codes[r.Code] = true
	}
	if len(rows) != 2 || !codes["doubao"] || !codes["deepseek"] {
		t.Fatalf("归并后问题应含 doubao+deepseek 两平台: %+v", rows)
	}
	if got := b302Question(t, gdb, targetQ.ID).OccurrenceCount; got != 2 {
		t.Fatalf("目标计数=%d，期望 2", got)
	}
	b302AssertCategoryCounts(t, gdb)
}

// TestB302ObservabilityKeepsSplitVersions 验证 split_jobs 列保留分段 prompt/skill 版本，
// enrich 版本与分阶段 token/归并统计写入 stats，不被覆盖。
func TestB302ObservabilityKeepsSplitVersions(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	conv := seedConversation(t, gdb, "可观测性会话", b302Pair(
		"Go 泛型 comparable 怎么用", "comparable 约束允许 == 与 != 比较。"))
	fake := newFakePipeline(segSpec{
		start: 0, end: 1, title: "Go 泛型 comparable 类型约束", summary: "类型约束用法",
		keywords: "go 泛型 comparable", catIDs: []int64{int64(cat.ID)},
	})
	fake.splitMeta = ai.Meta{
		Provider: "fake-split-provider", Model: "fake-split-model",
		PromptVersion: "seg-test-9.9.9", SkillVersion: "split-skill-1.2",
		TokensIn: 120, TokensOut: 30, Stage: "split",
	}
	fake.enrichMeta = ai.Meta{
		Provider: "fake-enrich-provider", Model: "fake-enrich-model",
		PromptVersion: "enrich-test-1.0.0", SkillVersion: "enrich-skill-1.0.0",
		TokensIn: 40, TokensOut: 10, Stage: "enrich",
	}
	fake.matchFn = func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
		t.Errorf("无候选时不应调用 Match")
		return ai.MatchVerdict{}, nil
	}

	job := b302RunJob(t, gdb, fake, conv)
	if job.Status != model.JobSucceeded {
		t.Fatalf("job status=%s，期望 succeeded", job.Status)
	}
	if fake.calls() != 0 {
		t.Fatalf("空候选不应调用 Match，calls=%d", fake.calls())
	}
	if job.Provider == nil || *job.Provider != "fake-split-provider" {
		t.Fatalf("provider=%v，期望保留分段 provider", job.Provider)
	}
	if job.Model == nil || *job.Model != "fake-split-model" {
		t.Fatalf("model=%v，期望保留分段 model", job.Model)
	}
	if job.PromptVersion == nil || *job.PromptVersion != "seg-test-9.9.9" {
		t.Fatalf("prompt_version=%v，期望分段版本 seg-test-9.9.9（不被 enrich 覆盖）", job.PromptVersion)
	}
	if job.SkillVersion == nil || *job.SkillVersion != "split-skill-1.2" {
		t.Fatalf("skill_version=%v，期望分段 skill 版本", job.SkillVersion)
	}
	stats := b302Stats(t, job)
	strWant := map[string]string{
		"split_prompt_version":  "seg-test-9.9.9",
		"split_skill_version":   "split-skill-1.2",
		"enrich_prompt_version": "enrich-test-1.0.0",
		"enrich_skill_version":  "enrich-skill-1.0.0",
		"matcher_version":       "match-1.0",
	}
	for k, want := range strWant {
		if got, _ := stats[k].(string); got != want {
			t.Fatalf("stats[%s]=%v，期望 %s", k, stats[k], want)
		}
	}
	if v, _ := stats["match_prompt_version"].(string); v == "" {
		t.Fatalf("stats 缺少 match_prompt_version: %v", stats)
	}
	if b302Num(t, stats, "tokens_in") != 160 || b302Num(t, stats, "tokens_out") != 40 {
		t.Fatalf("tokens 汇总不符（split+enrich）: %v", stats)
	}
	if b302Num(t, stats, "split_tokens_in") != 120 || b302Num(t, stats, "enrich_tokens_in") != 40 {
		t.Fatalf("分阶段 tokens 不符: %v", stats)
	}
	if b302Num(t, stats, "match_candidates") != 0 || b302Num(t, stats, "match_skipped") != 1 ||
		b302Num(t, stats, "match_different") != 1 {
		t.Fatalf("空候选统计不符: %v", stats)
	}
}

// TestB302RecallTop10OrderingAndFields 验证候选: 同用户 ready、排除指定当前问题、
// Top10 上限、重叠分降序 + 同分 last_discussed_at 降序、候选输入裁剪字段填充。
func TestB302RecallTop10OrderingAndFields(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	base := time.Now().UTC().Truncate(time.Second).Add(-24 * time.Hour)
	qs := make([]*model.Question, 0, 12)
	for i := 1; i <= 12; i++ {
		conv := seedConversation(t, gdb, fmt.Sprintf("召回排序 %d", i), b302Pair(
			"Gin 中间件 Next 与 Abort 的区别", "Next 与 Abort 的差异说明。"))
		q := b302SeedReadyQuestion(t, gdb, conv,
			"Gin 中间件 Next 与 Abort 对比分析", "对比 Next 与 Abort 的差异",
			"gin 中间件 next abort", cat.ID)
		last := base.Add(time.Duration(i) * time.Hour)
		if err := gdb.Model(&model.Question{}).Where("id = ?", q.ID).
			Update("last_discussed_at", last).Error; err != nil {
			t.Fatalf("设置 last_discussed_at: %v", err)
		}
		q.LastDiscussedAt = &last
		qs = append(qs, q)
	}
	sourceConv := seedConversation(t, gdb, "召回来源", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别是什么", "新片段回答：Next 与 Abort 控制后续链。"))
	fake := newFakePipeline(segSpec{
		start: 0, end: 1, title: "Gin 中间件 Next 与 Abort 的区别", summary: "Next 与 Abort 对比",
		keywords: "gin 中间件 next abort", catIDs: []int64{int64(cat.ID)},
	})
	fake.matchFn = func(_ context.Context, _ ai.MatchRequest) (ai.MatchVerdict, error) {
		return ai.MatchVerdict{Verdict: ai.VerdictDifferent, Score: 0.2}, nil
	}
	job := b302RunJob(t, gdb, fake, sourceConv)
	if job.Status != model.JobSucceeded || fake.calls() != 1 {
		t.Fatalf("job status=%s calls=%d", job.Status, fake.calls())
	}
	req := fake.lastRequest()
	if len(req.Candidates) != 10 {
		t.Fatalf("候选数=%d，期望截断为 10", len(req.Candidates))
	}
	if req.UserID != 1 || len([]rune(req.QuestionText)) > 2000 || len([]rune(req.AnswerDigest)) > 500 {
		t.Fatalf("MatchRequest 裁剪/用户不符: %+v", req)
	}
	for k := 0; k < 10; k++ {
		wantQ := qs[11-k] // 最新 last_discussed_at 在前：12..3，排除 1、2
		cand := req.Candidates[k]
		if cand.QuestionID != int64(wantQ.ID) {
			t.Fatalf("候选[%d]=%d，期望 %d（同分按 last_discussed_at 降序取 Top10）", k, cand.QuestionID, wantQ.ID)
		}
		if cand.LastDiscussedAt.IsZero() || !cand.LastDiscussedAt.Equal(wantQ.LastDiscussedAt.UTC()) {
			t.Fatalf("候选[%d] last_discussed_at=%v，期望 %v", k, cand.LastDiscussedAt, wantQ.LastDiscussedAt)
		}
		if cand.TitleSource != string(model.SourceAI) || len([]rune(cand.Title)) > 60 ||
			len([]rune(cand.Summary)) > 120 || len(cand.Keywords) == 0 {
			t.Fatalf("候选[%d] 字段裁剪/填充不符: %+v", k, cand)
		}
		hasCat := false
		for _, id := range cand.CategoryIDs {
			if id == int64(cat.ID) {
				hasCat = true
			}
		}
		if !hasCat {
			t.Fatalf("候选[%d] 缺少目录 id %d: %+v", k, cat.ID, cand.CategoryIDs)
		}
	}
	// 仓库层范围：排除当前所属问题（防自环）、限制同用户。
	rows, err := qrepo.New(gdb).ListReadyForRecall(context.Background(), 1, qs[11].ID)
	if err != nil {
		t.Fatalf("ListReadyForRecall: %v", err)
	}
	// 12 个构造目标 + 本次新建的来源问题 = 13 个 ready；排除指定当前问题后剩 12。
	if len(rows) != 12 {
		t.Fatalf("排除当前问题后候选池=%d，期望 12", len(rows))
	}
	for _, r := range rows {
		if r.ID == qs[11].ID {
			t.Fatalf("候选池不应包含被排除的当前问题 %d", qs[11].ID)
		}
	}
	other, err := qrepo.New(gdb).ListReadyForRecall(context.Background(), 999, 0)
	if err != nil || len(other) != 0 {
		t.Fatalf("其他用户不应召回本用户问题: n=%d err=%v", len(other), err)
	}
}

// TestB302MockPipelineEndToEndMerge 用真实 ai/orchestrator.MockPipeline 跑通
// 两次同步管线（Split→Enrich→召回→Mock Match）并验证自动归并与分段版本保留。
func TestB302MockPipelineEndToEndMerge(t *testing.T) {
	gdb := testDB(t)
	conv1 := seedConversation(t, gdb, "Mock 目标会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别是什么？", "Next 按注册顺序执行后续中间件，Abort 会终止后续中间件执行。"))
	job1 := b302RunJob(t, gdb, orchestrator.NewMockPipeline(), conv1)
	if job1.Status != model.JobSucceeded {
		t.Fatalf("首跑 job status=%s", job1.Status)
	}
	occ1 := b302Occ(t, gdb, conv1.ID, 0)
	targetID := occ1.QuestionID
	if occ1.MergedAt != nil {
		t.Fatalf("首跑片段不应被标记 merged: %+v", occ1)
	}

	conv2 := seedConversation(t, gdb, "Mock 来源会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别是什么？", "Next 按注册顺序执行后续中间件，Abort 会终止后续中间件执行。"))
	job2 := b302RunJob(t, gdb, orchestrator.NewMockPipeline(), conv2)
	if job2.Status != model.JobSucceeded {
		t.Fatalf("次跑 job status=%s error=%v", job2.Status, job2.ErrorCode)
	}
	stats := b302Stats(t, job2)
	if b302Num(t, stats, "match_same") != 1 || b302Num(t, stats, "match_candidates") < 1 {
		t.Fatalf("Mock 归并统计不符: %v", stats)
	}
	if job2.PromptVersion == nil || *job2.PromptVersion != prompt.SegmentationVersion {
		t.Fatalf("prompt_version=%v，期望分段版本 %s（而非 enrich 版本）", job2.PromptVersion, prompt.SegmentationVersion)
	}
	if v, _ := stats["enrich_prompt_version"].(string); v != prompt.EnrichVersion {
		t.Fatalf("stats.enrich_prompt_version=%v，期望 %s", stats["enrich_prompt_version"], prompt.EnrichVersion)
	}
	occ2 := b302Occ(t, gdb, conv2.ID, 0)
	if occ2.QuestionID != targetID || occ2.MergedAt == nil || occ2.MergeScore == nil {
		t.Fatalf("Mock 同题片段应归并到目标问题 %d: %+v", targetID, occ2)
	}
	b302Approx(t, "Mock merge_score", *occ2.MergeScore, 0.920)
	target := b302Question(t, gdb, targetID)
	if target.OccurrenceCount != 2 {
		t.Fatalf("目标 occurrence_count=%d，期望 2", target.OccurrenceCount)
	}
	if logs := b302Count(t, gdb, "question_merge_logs", "to_question_id = ? AND action = 'merge'", targetID); logs != 1 {
		t.Fatalf("Mock 归并日志=%d，期望 1", logs)
	}
	b302AssertCategoryCounts(t, gdb)
}
