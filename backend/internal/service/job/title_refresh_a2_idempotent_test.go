package job_test

// A2 / N-D01-3：重复编辑复用同一 job、终态重置、每次刷新都使用最新提问。

import (
	"context"
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/model"
)

func TestA2TitleRefreshIdempotentReuseResetAndLatestInput(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	conv := seedConversation(t, gdb, "A2 幂等复用与会话", b302Pair(
		"最初的问题：Go 泛型 comparable 类型约束怎么用", "最初回答：comparable 允许 == 与 !=。"))
	q := b302SeedReadyQuestion(t, gdb, conv, "多次编辑前的旧标题文字", "原摘要保持", "旧关键词", cat.ID)
	beforeQ := b302Question(t, gdb, q.ID)

	// 第一次编辑：新建 title_refresh [0,1] queued。
	edit1 := "第一次编辑的新提问：Go 泛型 comparable 类型约束怎么用"
	if data := a2SyncUserEdit(t, gdb, conv, 0, edit1); data.Batch.Updated != 1 {
		t.Fatalf("第一次编辑 updated=%d", data.Batch.Updated)
	}
	jobs := a2TitleJobs(t, gdb, conv.ID)
	if len(jobs) != 1 || jobs[0].Status != model.JobQueued || jobs[0].Attempt != 0 || jobs[0].FromSeqNo != 0 || jobs[0].ToSeqNo != 1 {
		t.Fatalf("第一次编辑应新建 queued title_refresh [0,1]: %+v", jobs)
	}
	jobID := jobs[0].ID

	// 第二次编辑（任务仍 queued）：复用同一行，不新建、不重置 attempt。
	edit2 := "第二次编辑的最新提问：Go 泛型 comparable 与 any 的区别"
	if data := a2SyncUserEdit(t, gdb, conv, 0, edit2); data.Batch.Updated != 1 {
		t.Fatalf("第二次编辑 updated=%d", data.Batch.Updated)
	}
	jobs = a2TitleJobs(t, gdb, conv.ID)
	if len(jobs) != 1 || jobs[0].ID != jobID || jobs[0].Status != model.JobQueued || jobs[0].Attempt != 0 {
		t.Fatalf("queued 时再次编辑应复用同一 title_refresh: %+v", jobs)
	}
	if n := b302Count(t, gdb, "split_jobs", "conversation_id = ? AND job_type = ?", conv.ID, model.JobSplit); n != 0 {
		t.Fatalf("编辑不应新建 split 任务，实际 %d", n)
	}

	// worker 第一次执行：标题输入取第二次（最新）编辑后的当前提问。
	pipe1 := &a2Pipeline{}
	newWorker(gdb, pipe1, 1).RunOnce(context.Background())
	stored1 := d01ReadJob(t, gdb, jobID)
	if stored1.Status != model.JobSucceeded {
		t.Fatalf("第一次执行 title_refresh status=%s error=%v，期望 succeeded", stored1.Status, stored1.ErrorCode)
	}
	if pipe1.enrichCalls != 1 || pipe1.matchCalls != 0 || pipe1.splitCalls != 0 {
		t.Fatalf("第一次执行调用次数不符: split=%d match=%d enrich=%d", pipe1.splitCalls, pipe1.matchCalls, pipe1.enrichCalls)
	}
	if got := pipe1.lastEnrich.Segments[0].QuestionText; got != edit2 {
		t.Fatalf("第一次执行应使用最新（第二次）编辑的提问: got=%q want=%q", got, edit2)
	}
	a2AssertRefreshStats(t, &stored1, 1, 1, 0, 0, 0, 0, false)
	if got := b302Question(t, gdb, q.ID).Title; got != a2DefaultTitle {
		t.Fatalf("第一次执行后标题=%q，期望 %q", got, a2DefaultTitle)
	}

	// 第三次编辑（任务已终态 succeeded）：同一行重置为 queued，清 error/lease/重试/时间/stats。
	edit3 := "第三次编辑的最新提问：Go 泛型 comparable 究竟限制了什么操作"
	if data := a2SyncUserEdit(t, gdb, conv, 0, edit3); data.Batch.Updated != 1 {
		t.Fatalf("第三次编辑 updated=%d", data.Batch.Updated)
	}
	jobs = a2TitleJobs(t, gdb, conv.ID)
	if len(jobs) != 1 || jobs[0].ID != jobID {
		t.Fatalf("终态后再次编辑应复用同一 title_refresh 行: %+v", jobs)
	}
	reset := jobs[0]
	if reset.Status != model.JobQueued || reset.Attempt != 0 || reset.ErrorCode != nil || reset.ErrorMessage != nil ||
		reset.LeaseOwner != nil || reset.LeaseExpiresAt != nil || reset.NextRetryAt != nil ||
		reset.StartedAt != nil || reset.FinishedAt != nil || reset.DurationMS != nil || len(reset.Stats) != 0 {
		t.Fatalf("终态重置不完整: %+v", reset)
	}
	if reset.MaxAttempts != 3 || reset.Priority != 5 {
		t.Fatalf("重置后 max_attempts/priority 不符: %d/%d", reset.MaxAttempts, reset.Priority)
	}

	// worker 第二次执行：标题依据第三次最新编辑的提问刷新，摘要/关键词/目录仍不变。
	pipe2 := &a2Pipeline{}
	newWorker(gdb, pipe2, 1).RunOnce(context.Background())
	stored2 := d01ReadJob(t, gdb, jobID)
	if stored2.Status != model.JobSucceeded || stored2.Attempt != 1 {
		t.Fatalf("重置后执行 title_refresh status=%s attempt=%d，期望 succeeded/1", stored2.Status, stored2.Attempt)
	}
	if pipe2.enrichCalls != 1 || pipe2.matchCalls != 0 || pipe2.splitCalls != 0 {
		t.Fatalf("重置后执行调用次数不符: split=%d match=%d enrich=%d", pipe2.splitCalls, pipe2.matchCalls, pipe2.enrichCalls)
	}
	if got := pipe2.lastEnrich.Segments[0].QuestionText; got != edit3 {
		t.Fatalf("重置后执行应使用最新（第三次）编辑的提问: got=%q want=%q", got, edit3)
	}
	a2AssertRefreshStats(t, &stored2, 1, 1, 0, 0, 0, 0, false)

	afterQ := b302Question(t, gdb, q.ID)
	if afterQ.Title != a2DefaultTitle || afterQ.TitleNorm != strings.ToLower(a2DefaultTitle) || afterQ.TitleSource != model.SourceAI {
		t.Fatalf("重置后执行标题字段不符: %q / %q / %s", afterQ.Title, afterQ.TitleNorm, afterQ.TitleSource)
	}
	if afterQ.Summary == nil || *afterQ.Summary != "原摘要保持" || afterQ.Keywords != "旧关键词" ||
		afterQ.PrimaryCategoryID == nil || *afterQ.PrimaryCategoryID != cat.ID ||
		afterQ.Status != beforeQ.Status || afterQ.OccurrenceCount != 1 {
		t.Fatalf("多次刷新不应改摘要/关键词/目录/状态/计数")
	}

	if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 1 {
		t.Fatalf("多次编辑与刷新不得增删片段，实际 %d", got)
	}
	if got := len(a2TitleJobs(t, gdb, conv.ID)); got != 1 {
		t.Fatalf("多次编辑只应有 1 条 title_refresh，实际 %d", got)
	}
	if got := b302Count(t, gdb, "split_jobs", "conversation_id = ? AND job_type = ?", conv.ID, model.JobSplit); got != 0 {
		t.Fatalf("多次编辑不应新建 split 任务，实际 %d", got)
	}
	b302AssertCategoryCounts(t, gdb)
}
