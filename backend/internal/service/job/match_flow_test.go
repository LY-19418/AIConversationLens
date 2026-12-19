package job_test

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

// b302MatchingPair 构造一个可被来源片段召回的 ready 目标问题与来源会话/假 Pipeline。
func b302MatchingPair(t *testing.T, gdb *gorm.DB) (targetQ *model.Question, sourceConv *model.Conversation, fake *fakePipeline) {
	t.Helper()
	cat, _ := b302Categories(t, gdb)
	targetConv := seedConversation(t, gdb, "目标会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别", "Next 在处理器前执行，Abort 终止后续链。"))
	targetQ = b302SeedReadyQuestion(t, gdb, targetConv,
		"Gin 中间件 Next 与 Abort 对比", "Next 与 Abort 控制方式不同", "gin 中间件 next abort", cat.ID)
	sourceConv = seedConversation(t, gdb, "来源会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别是什么", "新片段回答：Next 进入下一个处理器，Abort 跳过剩余处理器。"))
	fake = newFakePipeline(segSpec{
		start: 0, end: 1,
		title:    "Gin 中间件 Next 与 Abort 区别",
		summary:  "新片段摘要",
		keywords: "gin 中间件 next abort",
		catIDs:   []int64{int64(cat.ID)},
	})
	return targetQ, sourceConv, fake
}

// TestB302EmptyCandidatesSkipsMatch 覆盖候选为空：不调用 Match，直接 different 新建问题。
func TestB302EmptyCandidatesSkipsMatch(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	targetConv := seedConversation(t, gdb, "无关目标", b302Pair(
		"Docker Compose 网络桥接怎么排障", "检查 bridge 驱动与容器网段配置。"))
	targetQ := b302SeedReadyQuestion(t, gdb, targetConv,
		"Docker Compose 网络桥接排障", "容器网络桥接配置", "docker compose network bridge", cat.ID)
	sourceConv := seedConversation(t, gdb, "来源会话", b302Pair(
		"Go 泛型 comparable 怎么用", "comparable 约束允许使用 == 与 != 比较。"))
	fake := newFakePipeline(segSpec{
		start: 0, end: 1,
		title:    "Go 泛型 comparable 类型约束",
		summary:  "类型约束用法",
		keywords: "go 泛型 comparable",
		catIDs:   []int64{int64(cat.ID)},
	})
	fake.matchFn = func(_ context.Context, _ ai.MatchRequest) (ai.MatchVerdict, error) {
		t.Errorf("候选为空时不应调用 Match")
		return ai.MatchVerdict{}, nil
	}

	job := b302RunJob(t, gdb, fake, sourceConv)
	if job.Status != model.JobSucceeded {
		t.Fatalf("job status=%s，期望 succeeded", job.Status)
	}
	if fake.calls() != 0 {
		t.Fatalf("Match 调用次数=%d，期望 0", fake.calls())
	}
	stats := b302Stats(t, job)
	if b302Num(t, stats, "match_skipped") != 1 || b302Num(t, stats, "match_different") != 1 ||
		b302Num(t, stats, "match_candidates") != 0 || b302Num(t, stats, "match_degraded") != 0 ||
		b302Num(t, stats, "match_same") != 0 || b302Num(t, stats, "match_related") != 0 {
		t.Fatalf("候选为空统计不符: %v", stats)
	}

	occ := b302Occ(t, gdb, sourceConv.ID, 0)
	if occ.QuestionID == targetQ.ID || occ.MergedAt != nil || occ.MergeScore != nil {
		t.Fatalf("候选为空应新建独立问题: %+v", occ)
	}
	sourceQ := b302Question(t, gdb, occ.QuestionID)
	if sourceQ.Title != "Go 泛型 comparable 类型约束" || sourceQ.OccurrenceCount != 1 {
		t.Fatalf("新建问题不符: %+v", sourceQ)
	}
	if target := b302Question(t, gdb, targetQ.ID); target.OccurrenceCount != 1 {
		t.Fatalf("无关目标计数被改动: %d", target.OccurrenceCount)
	}
	if b302Count(t, gdb, "question_merge_logs", "user_id = 1") != 0 ||
		b302Count(t, gdb, "question_relations", "user_id = 1") != 0 {
		t.Fatalf("候选为空不应写 merge 日志或 relation")
	}
	b302AssertCategoryCounts(t, gdb)
}

// TestB302MatchFailureDegradesToNew 覆盖 Match 返回错误 / Degraded / 非法 target 时降级新建，不阻断落库。
func TestB302MatchFailureDegradesToNew(t *testing.T) {
	cases := []struct {
		name string
		fn   func(targetID uint64) func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error)
	}{
		{"Match 返回错误", func(uint64) func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
			return func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
				return ai.MatchVerdict{}, apperr.New(apperr.CodeModelTimeout)
			}
		}},
		{"Matcher 标记 Degraded", func(uint64) func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
			return func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
				return ai.MatchVerdict{Verdict: ai.VerdictDifferent, Degraded: true, Reason: "安全降级"}, nil
			}
		}},
		{"target 不在候选集", func(uint64) func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
			return func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
				return ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 999999, Score: 0.95}, nil
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gdb := testDB(t)
			targetQ, sourceConv, fake := b302MatchingPair(t, gdb)
			fake.matchFn = tc.fn(targetQ.ID)

			job := b302RunJob(t, gdb, fake, sourceConv)
			if job.Status != model.JobSucceeded {
				t.Fatalf("归并判定失败不应阻断落库或改失败状态: status=%s error=%v", job.Status, job.ErrorCode)
			}
			stats := b302Stats(t, job)
			if b302Num(t, stats, "match_different") != 1 || b302Num(t, stats, "match_degraded") != 1 ||
				b302Num(t, stats, "match_same") != 0 || b302Num(t, stats, "match_related") != 0 ||
				b302Num(t, stats, "occurrences_created") != 1 {
				t.Fatalf("降级统计不符: %v", stats)
			}
			occ := b302Occ(t, gdb, sourceConv.ID, 0)
			if occ.QuestionID == targetQ.ID || occ.MergedAt != nil || occ.MergeScore != nil {
				t.Fatalf("降级后应新建独立问题: %+v", occ)
			}
			if got := b302Question(t, gdb, targetQ.ID).OccurrenceCount; got != 1 {
				t.Fatalf("目标计数=%d，期望 1", got)
			}
			if b302Count(t, gdb, "question_merge_logs", "user_id = 1") != 0 ||
				b302Count(t, gdb, "question_relations", "user_id = 1") != 0 {
				t.Fatalf("降级新建不应写 merge 日志或 relation")
			}
			b302AssertCategoryCounts(t, gdb)
		})
	}
}

// TestB302IdempotentRerun 覆盖同一 job 在租约过期回收与 A-19 重试后重跑：
// 不重复建问题、不重复写合并日志、不重复计数，也不再调用 Match。
func TestB302IdempotentRerun(t *testing.T) {
	gdb := testDB(t)
	targetQ, sourceConv, fake := b302MatchingPair(t, gdb)
	fake.matchFn = func(_ context.Context, _ ai.MatchRequest) (ai.MatchVerdict, error) {
		return ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: int64(targetQ.ID), Score: 0.900}, nil
	}
	job := b302RunJob(t, gdb, fake, sourceConv)
	if job.Status != model.JobSucceeded || fake.calls() != 1 {
		t.Fatalf("首跑不符: status=%s calls=%d", job.Status, fake.calls())
	}
	snapshot := func() (occN, logN, qN int64, target model.Question) {
		return b302Count(t, gdb, "question_occurrences", "user_id = 1"),
			b302Count(t, gdb, "question_merge_logs", "user_id = 1"),
			b302Count(t, gdb, "questions", "user_id = 1"),
			b302Question(t, gdb, targetQ.ID)
	}
	occN0, logN0, qN0, target0 := snapshot()
	if occN0 != 2 || logN0 != 1 || qN0 != 1 || target0.OccurrenceCount != 2 {
		t.Fatalf("首跑落库不符: occ=%d log=%d q=%d target.count=%d", occN0, logN0, qN0, target0.OccurrenceCount)
	}

	// 场景 A：租约过期 → 回收回 queued → worker 再次领取并重跑。
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"status":           model.JobRunning,
		"attempt":          1,
		"lease_owner":      "dead-worker",
		"lease_expires_at": time.Now().UTC().Add(-time.Minute),
		"finished_at":      nil,
		"duration_ms":      nil,
	}).Error; err != nil {
		t.Fatalf("制造过期租约: %v", err)
	}
	leaseWorker := newWorker(gdb, fake, 1)
	leaseWorker.RunOnce(context.Background()) // 回收过期租约：running → queued
	leaseWorker.RunOnce(context.Background()) // 下一个 tick 再领取并重跑
	var again model.SplitJob
	if err := gdb.Where("id = ?", job.ID).Take(&again).Error; err != nil {
		t.Fatalf("读重跑任务: %v", err)
	}
	if again.Status != model.JobSucceeded || again.Attempt != 2 {
		t.Fatalf("租约回收重跑后 status=%s attempt=%d，期望 succeeded/2", again.Status, again.Attempt)
	}
	stats := b302Stats(t, &again)
	if b302Num(t, stats, "occurrences_created") != 0 || b302Num(t, stats, "occurrences_reused") != 1 ||
		b302Num(t, stats, "match_same") != 0 || b302Num(t, stats, "match_skipped") != 1 {
		t.Fatalf("重跑统计不符: %v", stats)
	}
	if fake.calls() != 1 {
		t.Fatalf("重跑不应再次调用 Match，calls=%d", fake.calls())
	}
	occN, logN, qN, target := snapshot()
	if occN != occN0 || logN != logN0 || qN != qN0 || target.OccurrenceCount != target0.OccurrenceCount {
		t.Fatalf("重跑后数据变化: occ %d→%d log %d→%d q %d→%d count %d→%d",
			occN0, occN, logN0, logN, qN0, qN, target0.OccurrenceCount, target.OccurrenceCount)
	}
	if target.Summary == nil || target0.Summary == nil || *target.Summary != *target0.Summary ||
		!target.LastDiscussedAt.Equal(*target0.LastDiscussedAt) {
		t.Fatalf("重跑不应改动目标摘要/最近讨论时间")
	}

	// 场景 B：任务置 partial → A-19 重试重置同一行 queued → worker 再领取 → 幂等终态。
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", job.ID).
		Update("status", model.JobPartial).Error; err != nil {
		t.Fatalf("置 partial: %v", err)
	}
	retry, err := jobsvc.NewService(gdb).Retry(context.Background(), 1, job.ID)
	if err != nil {
		t.Fatalf("A-19 Retry: %v", err)
	}
	if retry.Idempotent || retry.Job.Status != string(model.JobQueued) || retry.Job.ID != job.ID {
		t.Fatalf("A-19 重试响应不符: %+v", retry)
	}
	newWorker(gdb, fake, 1).RunOnce(context.Background())
	if err := gdb.Where("id = ?", job.ID).Take(&again).Error; err != nil {
		t.Fatalf("读 A-19 重跑任务: %v", err)
	}
	if again.Status != model.JobSucceeded || again.Attempt != 1 {
		t.Fatalf("A-19 重跑后 status=%s attempt=%d，期望 succeeded/1", again.Status, again.Attempt)
	}
	if fake.calls() != 1 {
		t.Fatalf("A-19 重跑不应再次调用 Match，calls=%d", fake.calls())
	}
	occN2, logN2, qN2, target2 := snapshot()
	if occN2 != occN0 || logN2 != logN0 || qN2 != qN0 || target2.OccurrenceCount != target0.OccurrenceCount {
		t.Fatalf("A-19 重跑后数据变化: occ=%d log=%d q=%d count=%d", occN2, logN2, qN2, target2.OccurrenceCount)
	}
	b302AssertCategoryCounts(t, gdb)
}
