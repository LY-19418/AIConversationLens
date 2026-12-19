package job_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/orchestrator"
	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/db"
	"github.com/ai-conversation-lens/backend/internal/migrate"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

// 集成用例（含 A2 / N-D01-3）在 3307 上建一次性库 ai_lens_followup_a2，跑完迁移后整体删除，
// 不与开发库 ai_lens_dev 的数据互相干扰。
var (
	testGDB    *gorm.DB
	testSkip   string
	testDBName = "ai_lens_followup_a2"
)

func TestMain(m *testing.M) {
	os.Exit(runWithTempDB(m))
}

func runWithTempDB(m *testing.M) int {
	cfg := config.Default()
	admin, err := gorm.Open(mysql.Open(cfg.DB.DSNNoDatabase()), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		testSkip = fmt.Sprintf("3307 不可用: %v", err)
		return m.Run()
	}
	if err := admin.Exec("DROP DATABASE IF EXISTS " + testDBName).Error; err != nil {
		testSkip = fmt.Sprintf("删除旧测试库失败: %v", err)
		return m.Run()
	}
	if err := admin.Exec("CREATE DATABASE " + testDBName +
		" CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci").Error; err != nil {
		testSkip = fmt.Sprintf("创建测试库失败: %v", err)
		return m.Run()
	}
	defer admin.Exec("DROP DATABASE IF EXISTS " + testDBName)

	migrationsDir, err := filepath.Abs(filepath.Join("..", "..", "..", "migrations"))
	if err != nil {
		testSkip = fmt.Sprintf("迁移目录不可解析: %v", err)
		return m.Run()
	}
	cfg.DB.Name = testDBName
	testGDB, err = db.Open(cfg.DB)
	if err != nil {
		testSkip = fmt.Sprintf("连接测试库失败: %v", err)
		return m.Run()
	}
	if _, err := migrate.Run(testGDB, migrationsDir); err != nil {
		testSkip = fmt.Sprintf("迁移失败: %v", err)
		return m.Run()
	}
	code := m.Run()
	if sqlDB, err := testGDB.DB(); err == nil {
		sqlDB.Close()
	}
	return code
}

// 这套用例用 3307 上的一次性库；不可用时 skip。
func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	if testSkip != "" {
		t.Skipf("测试库不可用（127.0.0.1:3307/%s）: %s", testDBName, testSkip)
	}
	if testGDB == nil {
		t.Skip("测试库未初始化")
	}
	return testGDB
}

type seedMessage struct {
	role    model.Role
	content string
}

// seedConversation 建会话与消息，并注册清理。
func seedConversation(t *testing.T, gdb *gorm.DB, title string, messages []seedMessage) *model.Conversation {
	t.Helper()
	now := time.Now().UTC()
	pcid := fmt.Sprintf("b201-%d-%d", now.UnixNano(), len(messages))

	var platform model.Platform
	if err := gdb.Where("code = ?", "deepseek").Take(&platform).Error; err != nil {
		t.Skipf("平台种子缺失: %v", err)
	}
	conv := &model.Conversation{
		UserID: 1, PlatformID: platform.ID, PlatformConversationID: pcid,
		Title: title, URL: "https://chat.deepseek.com/a/chat/s/" + pcid,
		MessageCount: uint32(len(messages)), MaxSeqNo: len(messages) - 1,
		SyncState: model.SyncSynced, SplitState: model.SplitNone,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(conv).Error; err != nil {
		t.Fatalf("创建会话: %v", err)
	}
	t.Cleanup(func() { cleanupConversation(t, gdb, conv.ID) })

	rows := make([]model.Message, 0, len(messages))
	for i, m := range messages {
		sum := sha256.Sum256([]byte(m.content))
		collected := now.Add(time.Duration(i) * time.Second)
		rows = append(rows, model.Message{
			ConversationID: conv.ID, UserID: 1, SeqNo: i,
			DedupeKey: fmt.Sprintf("pm:%s-%d", pcid, i), Role: m.role,
			Content: m.content, ContentFormat: model.FormatMarkdown,
			ContentHash: hex.EncodeToString(sum[:]), CharCount: uint32(len([]rune(m.content))),
			CollectedAt: collected, CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := gdb.Create(&rows).Error; err != nil {
		t.Fatalf("创建消息: %v", err)
	}
	return conv
}

// cleanupConversation 删除本用例构造的问题、片段、归并关联/日志、消息、任务与会话，并重算目录计数。
func cleanupConversation(t *testing.T, gdb *gorm.DB, convID uint64) {
	t.Helper()
	var qids []uint64
	gdb.Model(&model.QuestionOccurrence{}).Where("conversation_id = ?", convID).Pluck("question_id", &qids)
	// 归并/移出日志与 related 关联可能引用本会话片段或它归并到的问题。
	gdb.Exec("DELETE FROM question_merge_logs WHERE occurrence_id IN (SELECT id FROM question_occurrences WHERE conversation_id = ?)", convID)
	if len(qids) > 0 {
		gdb.Exec("DELETE FROM question_merge_logs WHERE from_question_id IN ? OR to_question_id IN ?", qids, qids)
		gdb.Exec("DELETE FROM question_relations WHERE source_question_id IN ? OR target_question_id IN ?", qids, qids)
		gdb.Exec("DELETE FROM question_categories WHERE question_id IN ?", qids)
		gdb.Exec("DELETE FROM question_occurrences WHERE question_id IN ? OR conversation_id = ?", qids, convID)
		gdb.Exec("DELETE FROM questions WHERE id IN ?", qids)
	}
	gdb.Exec("DELETE FROM question_occurrences WHERE conversation_id = ?", convID)
	gdb.Exec("DELETE FROM messages WHERE conversation_id = ?", convID)
	gdb.Exec("DELETE FROM split_jobs WHERE conversation_id = ?", convID)
	gdb.Exec("DELETE FROM conversations WHERE id = ?", convID)
	gdb.Exec(`UPDATE categories SET question_count =
		(SELECT COUNT(*) FROM question_categories qc WHERE qc.category_id = categories.id)
		WHERE user_id = 1`)
}

func sixTopicMessages() []seedMessage {
	users := []string{
		"Go 泛型里的类型约束，comparable 和 any 到底差在哪？",
		"map 的 key 为什么不能是 slice？",
		"comparable 和 cmp.Ordered 应该怎么选？",
		"自定义结构体怎样满足 comparable 约束？",
		"泛型函数里的类型推断有哪些限制？",
		"~int 和 int 在类型约束里有什么区别？",
	}
	out := make([]seedMessage, 0, len(users)*2)
	for i, u := range users {
		out = append(out, seedMessage{role: model.RoleUser, content: u})
		out = append(out, seedMessage{role: model.RoleAssistant,
			content: fmt.Sprintf("这是第 %d 个回答，说明对应约束的用法与限制。", i+1)})
	}
	return out
}

func enqueue(t *testing.T, gdb *gorm.DB, conv *model.Conversation, from, to int, maxAttempts uint8) *model.SplitJob {
	t.Helper()
	job, created, err := jobrepo.New(gdb).Enqueue(context.Background(), &model.SplitJob{
		UserID: 1, ConversationID: conv.ID, JobType: model.JobSplit, Status: model.JobQueued,
		Priority: 5, FromSeqNo: from, ToSeqNo: to, MaxAttempts: maxAttempts,
	})
	if err != nil {
		t.Fatalf("入队: %v", err)
	}
	if !created {
		t.Fatalf("任务未新建：%+v", job)
	}
	return job
}

func claimOne(t *testing.T, gdb *gorm.DB, owner string) *model.SplitJob {
	t.Helper()
	jobs, err := jobrepo.New(gdb).Claim(context.Background(), owner, 1, time.Now().UTC())
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("Claim 返回 %d 个任务，期望 1", len(jobs))
	}
	return &jobs[0]
}

func newWorker(gdb *gorm.DB, pipeline ai.Pipeline, concurrency int) *jobsvc.Worker {
	cfg := jobsvc.DefaultWorkerConfig(true, concurrency)
	cfg.MaxJobDuration = 10 * time.Second
	return jobsvc.NewWorker(gdb, pipeline, cfg)
}

// TestProcessorPersistsQuestions 验证 12 条消息落成问题与片段，边界、标题、摘要、目录均合规。
func TestProcessorPersistsQuestions(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "Go 泛型类型约束（构造会话）", sixTopicMessages())
	enqueue(t, gdb, conv, 0, 11, 3)
	claimed := claimOne(t, gdb, "b201-processor")

	processor := jobsvc.NewProcessor(gdb, orchestrator.NewMockPipeline())
	out, err := processor.Process(context.Background(), claimed)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if out.Status != model.JobSucceeded {
		t.Fatalf("job status=%s，期望 succeeded（stats=%v）", out.Status, out.Stats)
	}

	var occurrences []model.QuestionOccurrence
	if err := gdb.Where("conversation_id = ?", conv.ID).Order("start_seq_no ASC").Find(&occurrences).Error; err != nil {
		t.Fatalf("查片段: %v", err)
	}
	if len(occurrences) != 6 {
		t.Fatalf("片段数=%d，期望 6（Mock 每个新 user 一段）", len(occurrences))
	}
	for i, occ := range occurrences {
		wantStart := i * 2
		if occ.StartSeqNo != wantStart || occ.EndSeqNo != wantStart+1 {
			t.Fatalf("片段 %d 区间 [%d,%d]，期望 [%d,%d]", i, occ.StartSeqNo, occ.EndSeqNo, wantStart, wantStart+1)
		}
		if occ.MergedAt != nil || occ.MergeScore != nil {
			t.Fatalf("片段 %d 的 merged_at/merge_score 应为 NULL", i)
		}
		if occ.Source != model.SourceAI {
			t.Fatalf("片段 %d source=%s，期望 ai", i, occ.Source)
		}
		if occ.AnswerStatus != model.AnswerComplete || occ.AnswerMessageID == nil {
			t.Fatalf("片段 %d answer_status=%s answer_id=%v，期望 complete 且有回答", i, occ.AnswerStatus, occ.AnswerMessageID)
		}
	}

	var questions []model.Question
	if err := gdb.Where("user_id = 1 AND id IN (?)",
		gdb.Model(&model.QuestionOccurrence{}).Select("question_id").Where("conversation_id = ?", conv.ID)).
		Find(&questions).Error; err != nil {
		t.Fatalf("查问题: %v", err)
	}
	if len(questions) != len(occurrences) {
		t.Fatalf("问题数=%d，片段数=%d", len(questions), len(occurrences))
	}
	var uncat model.Category
	if err := gdb.Where("user_id = 1 AND is_system = 1").Take(&uncat).Error; err != nil {
		t.Fatalf("未分类目录缺失: %v", err)
	}
	for _, q := range questions {
		n := len([]rune(q.Title))
		if n < 4 || n > 40 {
			t.Fatalf("标题 %q 长度 %d，期望 4~40", q.Title, n)
		}
		if q.Summary == nil || *q.Summary == "" || len([]rune(*q.Summary)) > 200 {
			t.Fatalf("摘要不合规: %v", q.Summary)
		}
		if q.Status != model.QuestionReady {
			t.Fatalf("问题 %d status=%s，期望 ready", q.ID, q.Status)
		}
		if q.PrimaryCategoryID == nil || *q.PrimaryCategoryID != uncat.ID {
			t.Fatalf("问题 %d primary_category=%v，期望未分类 %d", q.ID, q.PrimaryCategoryID, uncat.ID)
		}
		if q.CategorySource != model.CategoryAuto {
			t.Fatalf("问题 %d category_source=%s，期望 auto", q.ID, q.CategorySource)
		}
		var links int64
		gdb.Model(&model.QuestionCategory{}).Where("question_id = ?", q.ID).Count(&links)
		if links != 1 {
			t.Fatalf("问题 %d 目录数=%d，期望 1", q.ID, links)
		}
	}
	if out.Stats["segments"] != 6 {
		t.Fatalf("stats.segments=%v，期望 6", out.Stats["segments"])
	}
}

// TestProcessorIdempotent 验证同一 job 重复执行不新增问题与片段。
func TestProcessorIdempotent(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "幂等重跑（构造）", sixTopicMessages())
	enqueue(t, gdb, conv, 0, 11, 3)
	claimed := claimOne(t, gdb, "b201-idempotent")
	processor := jobsvc.NewProcessor(gdb, orchestrator.NewMockPipeline())

	if _, err := processor.Process(context.Background(), claimed); err != nil {
		t.Fatalf("第一次 Process: %v", err)
	}
	var firstOcc, firstQ int64
	gdb.Model(&model.QuestionOccurrence{}).Where("conversation_id = ?", conv.ID).Count(&firstOcc)
	gdb.Model(&model.Question{}).Where("id IN (?)",
		gdb.Model(&model.QuestionOccurrence{}).Select("question_id").Where("conversation_id = ?", conv.ID)).Count(&firstQ)

	out, err := processor.Process(context.Background(), claimed)
	if err != nil {
		t.Fatalf("第二次 Process: %v", err)
	}
	var secondOcc, secondQ int64
	gdb.Model(&model.QuestionOccurrence{}).Where("conversation_id = ?", conv.ID).Count(&secondOcc)
	gdb.Model(&model.Question{}).Where("id IN (?)",
		gdb.Model(&model.QuestionOccurrence{}).Select("question_id").Where("conversation_id = ?", conv.ID)).Count(&secondQ)
	if firstOcc != secondOcc || firstQ != secondQ {
		t.Fatalf("重跑后数量变化：片段 %d→%d，问题 %d→%d", firstOcc, secondOcc, firstQ, secondQ)
	}
	if out.Stats["occurrences_created"] != 0 {
		t.Fatalf("重跑 created=%v，期望 0", out.Stats["occurrences_created"])
	}
}

// TestWorkerSplitsAndAggregates 验证 worker 全链路、job 终态与会话聚合态。
func TestWorkerSplitsAndAggregates(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "worker 全链路（构造）", sixTopicMessages())
	job := enqueue(t, gdb, conv, 0, 11, 3)

	worker := newWorker(gdb, orchestrator.NewMockPipeline(), 1)
	worker.RunOnce(context.Background())

	var stored model.SplitJob
	if err := gdb.Where("id = ?", job.ID).Take(&stored).Error; err != nil {
		t.Fatalf("读任务: %v", err)
	}
	if stored.Status != model.JobSucceeded {
		t.Fatalf("job status=%s，期望 succeeded（error=%v）", stored.Status, stored.ErrorCode)
	}
	if stored.Stats == nil {
		t.Fatalf("job stats 为空")
	}
	var convStored model.Conversation
	gdb.Where("id = ?", conv.ID).Take(&convStored)
	if convStored.SplitState != model.SplitDone {
		t.Fatalf("split_state=%s，期望 done", convStored.SplitState)
	}
}

type failingSplit struct{ ai.Pipeline }

func (failingSplit) Split(context.Context, ai.SplitRequest) (ai.SplitResult, error) {
	return ai.SplitResult{}, apperr.New(apperr.CodeModelUnavailable)
}

type failingEnrich struct{ ai.Pipeline }

func (failingEnrich) Enrich(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
	return ai.PipelineResult{}, apperr.New(apperr.CodeSplitUnparsable)
}

// TestWorkerFallbackOnSplitFailure 强制拆分失败：1 条 fallback 片段 + needs_retry。
func TestWorkerFallbackOnSplitFailure(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "拆分失败降级（构造）", sixTopicMessages())
	job := enqueue(t, gdb, conv, 0, 11, 1)

	worker := newWorker(gdb, failingSplit{}, 1)
	worker.RunOnce(context.Background())

	var stored model.SplitJob
	gdb.Where("id = ?", job.ID).Take(&stored)
	if stored.Status != model.JobFailed {
		t.Fatalf("job status=%s，期望 failed", stored.Status)
	}
	var occurrences []model.QuestionOccurrence
	gdb.Where("conversation_id = ?", conv.ID).Find(&occurrences)
	if len(occurrences) != 1 {
		t.Fatalf("fallback 片段数=%d，期望 1", len(occurrences))
	}
	if occurrences[0].Source != model.SourceFallback {
		t.Fatalf("片段 source=%s，期望 fallback", occurrences[0].Source)
	}
	var question model.Question
	if err := gdb.Where("id = ?", occurrences[0].QuestionID).Take(&question).Error; err != nil {
		t.Fatalf("读问题: %v", err)
	}
	if question.Status != model.QuestionNeedsRetry {
		t.Fatalf("问题 status=%s，期望 needs_retry", question.Status)
	}
	if question.TitleSource != model.SourceFallback || question.Title == "" {
		t.Fatalf("兜底标题不合规: %q / %s", question.Title, question.TitleSource)
	}
}

// TestEnrichFailureUsesFallback 拆分成功但 enrich 失败：任务 partial，标题全部兜底且合规。
func TestEnrichFailureUsesFallback(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "enrich 失败兜底（构造）", sixTopicMessages())
	job := enqueue(t, gdb, conv, 0, 11, 1)

	worker := newWorker(gdb, failingEnrich{orchestrator.NewMockPipeline()}, 1)
	worker.RunOnce(context.Background())

	var stored model.SplitJob
	gdb.Where("id = ?", job.ID).Take(&stored)
	if stored.Status != model.JobPartial {
		t.Fatalf("job status=%s，期望 partial", stored.Status)
	}
	var questions []model.Question
	gdb.Where("id IN (?)",
		gdb.Model(&model.QuestionOccurrence{}).Select("question_id").Where("conversation_id = ?", conv.ID)).
		Find(&questions)
	if len(questions) != 6 {
		t.Fatalf("问题数=%d，期望 6", len(questions))
	}
	for _, q := range questions {
		n := len([]rune(q.Title))
		if n < 4 || n > 40 {
			t.Fatalf("兜底标题 %q 长度 %d", q.Title, n)
		}
		if q.TitleSource != model.SourceFallback {
			t.Fatalf("问题 %d title_source=%s，期望 fallback", q.ID, q.TitleSource)
		}
		if q.Summary == nil || *q.Summary == "" {
			t.Fatalf("问题 %d 摘要为空", q.ID)
		}
	}
}

// TestClaimSingleRunningPerConversationAndLease 验证单会话单 running、退避回收与租约。
func TestClaimSingleRunningPerConversationAndLease(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "领取与租约（构造）", sixTopicMessages())
	first := enqueue(t, gdb, conv, 0, 5, 3)
	second := enqueue(t, gdb, conv, 6, 11, 3)

	claimed := claimOne(t, gdb, "b201-claim")
	if claimed.ID != first.ID {
		t.Fatalf("先领到 job %d，期望 %d", claimed.ID, first.ID)
	}
	extra, err := jobrepo.New(gdb).Claim(context.Background(), "b201-claim-2", 2, time.Now().UTC())
	if err != nil {
		t.Fatalf("第二次 Claim: %v", err)
	}
	if len(extra) != 0 {
		t.Fatalf("同会话仍有 running 时又领到 %d 个任务", len(extra))
	}

	// 回收过期租约后应可再次领取，attempt+1。
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", claimed.ID).
		Update("lease_expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("制造过期租约: %v", err)
	}
	if _, err := jobrepo.New(gdb).ReclaimExpired(context.Background(), time.Now().UTC()); err != nil {
		t.Fatalf("ReclaimExpired: %v", err)
	}
	again := claimOne(t, gdb, "b201-claim-3")
	if again.ID != claimed.ID || again.Attempt != 2 {
		t.Fatalf("回收后领到 job %d attempt=%d，期望 %d attempt=2", again.ID, again.Attempt, claimed.ID)
	}

	// 完成第一单后，第二个任务才可被领取。
	out := jobrepo.Outcome{Status: model.JobSucceeded, Stats: map[string]any{"segments": 3}}
	if err := jobrepo.New(gdb).Finish(context.Background(), again, "b201-claim-3", out, time.Now().UTC()); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	next := claimOne(t, gdb, "b201-claim-4")
	if next.ID != second.ID {
		t.Fatalf("完成后领到 job %d，期望 %d", next.ID, second.ID)
	}
}

// TestLeaseExpiryFallback 验证租约过期且 attempt 用尽的任务：置 failed、写 1 条 fallback 与 needs_retry。
func TestLeaseExpiryFallback(t *testing.T) {
	gdb := testDB(t)
	conv := seedConversation(t, gdb, "租约过期降级（构造）", sixTopicMessages())
	job := enqueue(t, gdb, conv, 0, 11, 1)
	claimed := claimOne(t, gdb, "b201-lease-expired")
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", claimed.ID).
		Update("lease_expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("制造过期租约: %v", err)
	}

	worker := newWorker(gdb, orchestrator.NewMockPipeline(), 1)
	worker.RunOnce(context.Background())

	var stored model.SplitJob
	gdb.Where("id = ?", job.ID).Take(&stored)
	if stored.Status != model.JobFailed || stored.ErrorCode == nil || *stored.ErrorCode != "50001" {
		t.Fatalf("job status=%s error=%v，期望 failed/50001", stored.Status, stored.ErrorCode)
	}
	if stored.Stats == nil {
		t.Fatalf("租约过期任务未写 stats")
	}
	var occurrences []model.QuestionOccurrence
	gdb.Where("conversation_id = ?", conv.ID).Find(&occurrences)
	if len(occurrences) != 1 || occurrences[0].Source != model.SourceFallback {
		t.Fatalf("fallback 片段=%d source=%v", len(occurrences), occurrences)
	}
}

// TestCircuitBreakerPausesWorker 验证连续 3 个失败任务后 worker 暂停，新任务留 queued。
func TestCircuitBreakerPausesWorker(t *testing.T) {
	gdb := testDB(t)
	worker := newWorker(gdb, failingSplit{}, 1)

	for i := 0; i < 3; i++ {
		conv := seedConversation(t, gdb, fmt.Sprintf("熔断构造 %d", i), sixTopicMessages())
		enqueue(t, gdb, conv, 0, 11, 1)
		worker.RunOnce(context.Background())
	}
	if worker.Status() != "paused" {
		t.Fatalf("Status=%s，期望 paused", worker.Status())
	}

	conv := seedConversation(t, gdb, "熔断后排队（构造）", sixTopicMessages())
	queued := enqueue(t, gdb, conv, 0, 11, 1)
	worker.RunOnce(context.Background())
	var stored model.SplitJob
	gdb.Where("id = ?", queued.ID).Take(&stored)
	if stored.Status != model.JobQueued {
		t.Fatalf("熔断期间任务 status=%s，期望 queued", stored.Status)
	}
}
