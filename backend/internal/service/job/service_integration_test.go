package job_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

func insertJob(t *testing.T, gdb *gorm.DB, convID uint64, jobType model.JobType, from, to int, status model.JobStatus, created time.Time) *model.SplitJob {
	t.Helper()
	now := created
	j := &model.SplitJob{
		UserID: 1, ConversationID: convID, JobType: jobType, Status: status,
		Priority: 5, FromSeqNo: from, ToSeqNo: to, MaxAttempts: 3,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(j).Error; err != nil {
		t.Fatalf("建任务: %v", err)
	}
	return j
}

func u64p(v uint64) *uint64 { return &v }

func TestJobDetailSuccessAndNotFound(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "B3-01 A-17 详情", []seedMessage{
		{model.RoleUser, "Gin 中间件是什么？"}, {model.RoleAssistant, "中间件是请求处理链。"},
	})
	created := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	started := created.Add(time.Second)
	finished := created.Add(4211 * time.Millisecond)
	duration := uint32(4210)
	job := insertJob(t, gdb, conv.ID, model.JobSplit, 0, 1, model.JobFailed, created)
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"attempt": 3, "max_attempts": 3,
		"error_code": "40003", "error_message": "问题整理失败，已按整段收录",
		"provider": "deepseek", "model": "deepseek-chat",
		"prompt_version": "seg-1.0", "skill_version": "1.0.0",
		"stats":      []byte(`{"segments":1,"degraded":true}`),
		"started_at": started, "finished_at": finished, "duration_ms": duration,
	}).Error; err != nil {
		t.Fatalf("补任务字段: %v", err)
	}

	svc := jobsvc.NewService(gdb)
	got, err := svc.Detail(context.Background(), 1, job.ID)
	if err != nil {
		t.Fatalf("A-17 Detail: %v", err)
	}
	if got.ID != job.ID || got.ConversationID != conv.ID || got.JobType != "split" ||
		got.Status != "failed" || got.Attempt != 3 || got.MaxAttempts != 3 ||
		got.FromSeqNo != 0 || got.ToSeqNo != 1 {
		t.Fatalf("A-17 基础字段不符: %+v", got)
	}
	if got.ErrorCode == nil || *got.ErrorCode != "40003" || got.ErrorMessage == nil ||
		*got.ErrorMessage != "问题整理失败，已按整段收录" {
		t.Fatalf("A-17 错误字段不符: %+v", got)
	}
	if got.Provider == nil || *got.Provider != "deepseek" || got.Model == nil || *got.Model != "deepseek-chat" ||
		got.PromptVersion == nil || *got.PromptVersion != "seg-1.0" ||
		got.SkillVersion == nil || *got.SkillVersion != "1.0.0" {
		t.Fatalf("A-17 追溯字段不符: %+v", got)
	}
	var stats map[string]any
	if err := json.Unmarshal(got.Stats, &stats); err != nil || stats["segments"] != float64(1) || stats["degraded"] != true {
		t.Fatalf("A-17 stats 不符: %s err=%v", got.Stats, err)
	}
	if got.StartedAt == nil || got.FinishedAt == nil || got.DurationMS == nil || *got.DurationMS != 4210 {
		t.Fatalf("A-17 时长字段不符: %+v", got)
	}
	if !got.CanRetry {
		t.Fatal("failed 任务 can_retry 应为 true")
	}

	// 404：不存在与其他用户均按 30012。
	for _, c := range []struct {
		name string
		uid  uint64
		id   uint64
	}{
		{"不存在", 1, 99999999},
		{"其他用户", 2, job.ID},
	} {
		if _, err := svc.Detail(context.Background(), c.uid, c.id); !apperr.Is(err, apperr.CodeJobNotFound) {
			t.Fatalf("%s 应返回 30012，实际 %v", c.name, err)
		}
	}
}

func TestJobListFilterAndCursor(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "B3-01 A-18 列表", []seedMessage{
		{model.RoleUser, "A-18 问题"}, {model.RoleAssistant, "A-18 回答"},
	})
	base := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	j1 := insertJob(t, gdb, conv.ID, model.JobSplit, 0, 1, model.JobFailed, base.Add(5*time.Minute))
	j2 := insertJob(t, gdb, conv.ID, model.JobSplit, 2, 3, model.JobPartial, base.Add(4*time.Minute))
	j3 := insertJob(t, gdb, conv.ID, model.JobResplit, 0, 1, model.JobSucceeded, base.Add(3*time.Minute))
	j4 := insertJob(t, gdb, conv.ID, model.JobTitleRefresh, 0, 1, model.JobFailed, base.Add(2*time.Minute))
	_ = insertJob(t, gdb, conv.ID, model.JobClassifyRefresh, 0, 1, model.JobQueued, base.Add(time.Minute))

	svc := jobsvc.NewService(gdb)
	ctx := context.Background()

	// 过滤：conversation_id + 重复 status。
	items, total, next, hasMore, err := svc.List(ctx, 1, jobsvc.ListQuery{
		ConversationID: u64p(conv.ID), Statuses: []string{"failed", "partial", "failed"}, PageSize: 50,
	})
	if err != nil {
		t.Fatalf("A-18 List 过滤: %v", err)
	}
	if total != 3 || hasMore || next != nil || len(items) != 3 {
		t.Fatalf("A-18 过滤结果不符: total=%d len=%d hasMore=%v next=%v", total, len(items), hasMore, next)
	}
	if items[0].ID != j1.ID || items[1].ID != j2.ID || items[2].ID != j4.ID {
		t.Fatalf("A-18 排序或过滤不符: %d,%d,%d", items[0].ID, items[1].ID, items[2].ID)
	}
	if !items[0].CanRetry || !items[1].CanRetry || !items[2].CanRetry {
		t.Fatal("failed/partial 的 can_retry 应为 true")
	}

	// 单状态过滤。
	items, total, _, _, err = svc.List(ctx, 1, jobsvc.ListQuery{
		ConversationID: u64p(conv.ID), Statuses: []string{"succeeded"}, PageSize: 50,
	})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != j3.ID || items[0].CanRetry {
		t.Fatalf("A-18 succeeded 过滤不符: err=%v total=%d items=%+v", err, total, items)
	}

	// 游标分页：page_size=2 翻三页，不重不漏，第一页带 total，后续页 total=0 由 handler 省略。
	var seen []uint64
	cursor := ""
	for page := 0; page < 3; page++ {
		items, total, next, hasMore, err := svc.List(ctx, 1, jobsvc.ListQuery{
			ConversationID: u64p(conv.ID), Cursor: cursor, PageSize: 2,
		})
		if err != nil {
			t.Fatalf("A-18 第 %d 页: %v", page+1, err)
		}
		for _, it := range items {
			seen = append(seen, it.ID)
		}
		if page == 0 {
			if total != 5 {
				t.Fatalf("第一页 total=%d，期望 5", total)
			}
		} else if total != 0 {
			t.Fatalf("非第一页 service 不应 count，得到 total=%d", total)
		}
		if page < 2 {
			if !hasMore || next == nil {
				t.Fatalf("第 %d 页应有下一页: hasMore=%v next=%v", page+1, hasMore, next)
			}
			cursor = *next
		} else if hasMore || next != nil {
			t.Fatalf("最后一页不应有下一页: hasMore=%v next=%v", hasMore, next)
		}
	}
	wantOrder := []uint64{j1.ID, j2.ID, j3.ID, j4.ID}
	if len(seen) != 5 || seen[0] != wantOrder[0] || seen[1] != wantOrder[1] || seen[2] != wantOrder[2] || seen[3] != wantOrder[3] {
		t.Fatalf("游标翻页顺序不符: %v", seen)
	}
	uniq := map[uint64]bool{}
	for _, id := range seen {
		if uniq[id] {
			t.Fatalf("游标翻页出现重复 id %d", id)
		}
		uniq[id] = true
	}

	// 不存在的会话过滤：返回空数组而不是 nil，total=0。
	items, total, next, hasMore, err = svc.List(ctx, 1, jobsvc.ListQuery{ConversationID: u64p(99999999), PageSize: 50})
	if err != nil || items == nil || len(items) != 0 || total != 0 || hasMore || next != nil {
		t.Fatalf("空过滤结果不符: err=%v items=%v total=%d hasMore=%v", err, items, total, hasMore)
	}

	// 参数错误。
	if _, _, _, _, err := svc.List(ctx, 1, jobsvc.ListQuery{Statuses: []string{"weird"}, PageSize: 50}); !apperr.Is(err, apperr.CodeInvalidParam) {
		t.Fatalf("未知 status 应返回 10001，实际 %v", err)
	}
	if _, _, _, _, err := svc.List(ctx, 1, jobsvc.ListQuery{Cursor: "%%%", PageSize: 50}); !apperr.Is(err, apperr.CodeBadPagination) {
		t.Fatalf("坏游标应返回 10005，实际 %v", err)
	}
}

func TestJobRetryResetAndIdempotent(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "B3-01 A-19 重试", []seedMessage{
		{model.RoleUser, "A-19 问题"}, {model.RoleAssistant, "A-19 回答"},
	})
	created := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	job := insertJob(t, gdb, conv.ID, model.JobSplit, 0, 1, model.JobFailed, created)
	oldLease := created.Add(2 * time.Minute)
	oldTime := created.Add(time.Second)
	duration := uint32(4210)
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"attempt": 3, "error_code": "40003", "error_message": "失败",
		"provider": "deepseek", "model": "deepseek-chat",
		"prompt_version": "seg-1.0", "skill_version": "1.0.0",
		"lease_owner": "host:1", "lease_expires_at": oldLease,
		"started_at": oldTime, "finished_at": oldTime, "duration_ms": duration,
		"stats": []byte(`{"segments":1,"degraded":true}`),
	}).Error; err != nil {
		t.Fatalf("补任务字段: %v", err)
	}
	if err := gdb.Model(&model.Conversation{}).Where("id = ?", conv.ID).Update("split_state", model.SplitFailed).Error; err != nil {
		t.Fatalf("置会话 split_state: %v", err)
	}

	svc := jobsvc.NewService(gdb)
	ctx := context.Background()

	// 1) failed → queued：attempt=0、error_* / lease_* / 执行痕迹清空，追溯字段保留。
	res, err := svc.Retry(ctx, 1, job.ID)
	if err != nil {
		t.Fatalf("A-19 首次重试: %v", err)
	}
	if res.Idempotent {
		t.Fatal("首次重试 idempotent 应为 false")
	}
	if res.Job.ID != job.ID || res.Job.Status != "queued" || res.Job.Attempt != 0 ||
		res.Job.MaxAttempts != 3 || res.Job.CanRetry || res.Job.ErrorCode != nil ||
		res.Job.ErrorMessage != nil || res.Job.StartedAt != nil || res.Job.FinishedAt != nil ||
		res.Job.DurationMS != nil || res.Job.Stats != nil {
		t.Fatalf("A-19 首次重试返回不符: %+v", res.Job)
	}
	if res.Job.Provider == nil || *res.Job.Provider != "deepseek" || res.Job.Model == nil || *res.Job.Model != "deepseek-chat" ||
		res.Job.PromptVersion == nil || *res.Job.PromptVersion != "seg-1.0" || res.Job.SkillVersion == nil || *res.Job.SkillVersion != "1.0.0" {
		t.Fatalf("A-19 应保留 provider/model/prompt/skill 追溯字段: %+v", res.Job)
	}
	var row model.SplitJob
	if err := gdb.Where("id = ?", job.ID).Take(&row).Error; err != nil {
		t.Fatalf("读回任务: %v", err)
	}
	if row.Status != model.JobQueued || row.Attempt != 0 || row.NextRetryAt == nil ||
		row.ErrorCode != nil || row.ErrorMessage != nil || row.LeaseOwner != nil ||
		row.LeaseExpiresAt != nil || row.StartedAt != nil || row.FinishedAt != nil ||
		row.DurationMS != nil || len(row.Stats) != 0 {
		t.Fatalf("A-19 数据库重置不符: %+v", row)
	}
	var convRow model.Conversation
	if err := gdb.Where("id = ?", conv.ID).Take(&convRow).Error; err != nil {
		t.Fatalf("读回会话: %v", err)
	}
	if convRow.SplitState != model.SplitQueued {
		t.Fatalf("A-19 后会话 split_state=%s，期望 queued", convRow.SplitState)
	}
	var count int64
	if err := gdb.Model(&model.SplitJob{}).Where("conversation_id = ?", conv.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("A-19 不应新增任务行: count=%d err=%v", count, err)
	}

	// 2) 再调：状态已 queued → 同一 job，idempotent=true，不做写入。
	res2, err := svc.Retry(ctx, 1, job.ID)
	if err != nil {
		t.Fatalf("A-19 幂等重试: %v", err)
	}
	if !res2.Idempotent || res2.Job.ID != job.ID || res2.Job.Status != "queued" || res2.Job.Attempt != 0 {
		t.Fatalf("A-19 幂等命中不符: %+v", res2)
	}
	if err := gdb.Model(&model.SplitJob{}).Where("conversation_id = ?", conv.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("A-19 幂等后任务数=%d，期望 1（err=%v）", count, err)
	}

	// 3) running → idempotent=true，返回当前状态不做重置。
	running := insertJob(t, gdb, conv.ID, model.JobResplit, 0, 1, model.JobRunning, created.Add(2*time.Minute))
	started := created.Add(2*time.Minute + time.Second)
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", running.ID).Updates(map[string]any{
		"attempt": 1, "started_at": started, "lease_owner": "host:2", "lease_expires_at": started.Add(time.Minute),
	}).Error; err != nil {
		t.Fatalf("补 running 字段: %v", err)
	}
	res3, err := svc.Retry(ctx, 1, running.ID)
	if err != nil || !res3.Idempotent || res3.Job.Status != "running" || res3.Job.Attempt != 1 {
		t.Fatalf("A-19 running 幂等命中不符: err=%v res=%+v", err, res3)
	}
	row = model.SplitJob{}
	if err := gdb.Where("id = ?", running.ID).Take(&row).Error; err != nil {
		t.Fatalf("读回 running: %v", err)
	}
	if row.Status != model.JobRunning || row.Attempt != 1 || row.StartedAt == nil || row.LeaseOwner == nil {
		t.Fatalf("A-19 running 幂等不应改动任务: %+v", row)
	}

	// 4) partial 也可重试（同区间唯一，使用新 job_type 避免与 failed 行撞唯一键）。
	partial := insertJob(t, gdb, conv.ID, model.JobTitleRefresh, 0, 1, model.JobPartial, created.Add(3*time.Minute))
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", partial.ID).Updates(map[string]any{
		"attempt": 1, "error_code": "40004", "error_message": "部分标题已使用兜底值",
	}).Error; err != nil {
		t.Fatalf("补 partial 字段: %v", err)
	}
	res4, err := svc.Retry(ctx, 1, partial.ID)
	if err != nil || res4.Idempotent || res4.Job.Status != "queued" || res4.Job.Attempt != 0 || res4.Job.ErrorCode != nil {
		t.Fatalf("A-19 partial 重试不符: err=%v res=%+v", err, res4)
	}

	// 5) succeeded / skipped / canceled 不可重试 → 30013，状态不变。
	for i, st := range []model.JobStatus{model.JobSucceeded, model.JobSkipped, model.JobCanceled} {
		j := insertJob(t, gdb, conv.ID, model.JobType([]string{"split", "resplit", "title_refresh"}[i]), 10+i, 11+i, st, created.Add(time.Duration(4+i)*time.Minute))
		if _, err := svc.Retry(ctx, 1, j.ID); !apperr.Is(err, apperr.CodeJobNotRetryable) {
			t.Fatalf("%s 重试应返回 30013，实际 %v", st, err)
		}
		row = model.SplitJob{}
		if err := gdb.Where("id = ?", j.ID).Take(&row).Error; err != nil || row.Status != st {
			t.Fatalf("%s 状态被改动: status=%s err=%v", st, row.Status, err)
		}
	}

	// 6) 不存在 / 其他用户 → 30012。
	if _, err := svc.Retry(ctx, 1, 99999999); !apperr.Is(err, apperr.CodeJobNotFound) {
		t.Fatalf("不存在 job 应返回 30012，实际 %v", err)
	}
	if _, err := svc.Retry(ctx, 2, job.ID); !apperr.Is(err, apperr.CodeJobNotFound) {
		t.Fatalf("其他用户 job 应返回 30012，实际 %v", err)
	}
}

func TestJobRetryConcurrentSameJob(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "B3-01 A-19 并发", []seedMessage{
		{model.RoleUser, "并发问题"}, {model.RoleAssistant, "并发回答"},
	})
	job := insertJob(t, gdb, conv.ID, model.JobSplit, 0, 1, model.JobFailed, time.Now().UTC().Add(-time.Minute))
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"attempt": 3, "error_code": "40001", "error_message": "模型服务暂时不可用",
	}).Error; err != nil {
		t.Fatalf("补 failed 字段: %v", err)
	}
	svc := jobsvc.NewService(gdb)

	type result struct {
		res *dto.JobRetryData
		err error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := svc.Retry(context.Background(), 1, job.ID)
			results <- result{r, err}
		}()
	}
	wg.Wait()
	close(results)

	var first, second int
	for r := range results {
		if r.err != nil {
			t.Fatalf("并发重试失败: %v", r.err)
		}
		if r.res.Job.ID != job.ID {
			t.Fatalf("并发重试返回不同 job: %+v", r.res)
		}
		if r.res.Idempotent {
			second++
		} else {
			first++
		}
	}
	if first != 1 || second != 1 {
		t.Fatalf("并发重试应恰有一次 false、一次 true，实际 false=%d true=%d", first, second)
	}
	var count int64
	if err := gdb.Model(&model.SplitJob{}).Where("conversation_id = ?", conv.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("并发重试后任务数=%d，期望 1（err=%v）", count, err)
	}
	var row model.SplitJob
	if err := gdb.Where("id = ?", job.ID).Take(&row).Error; err != nil {
		t.Fatalf("读回任务: %v", err)
	}
	if row.Status != model.JobQueued || row.Attempt != 0 {
		t.Fatalf("并发重试后任务状态不符: %+v", row)
	}
}
