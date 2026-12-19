package sync_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/db"
	"github.com/ai-conversation-lens/backend/internal/migrate"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/hashx"
	"github.com/ai-conversation-lens/backend/internal/pkg/textnorm"
	syncsvc "github.com/ai-conversation-lens/backend/internal/service/sync"
)

// 同步编辑集成测试（D-01 与 N-D01-1）只使用 3307 上的一次性库 ai_lens_followup_a1，跑完整体 DROP，
// 不触碰 ai_lens_dev 或其他库。
var (
	d01GDB    *gorm.DB
	d01Skip   string
	d01DBName = "ai_lens_followup_a1"
)

func TestMain(m *testing.M) {
	os.Exit(runD01WithTempDB(m))
}

func runD01WithTempDB(m *testing.M) int {
	cfg := config.Default()
	admin, err := gorm.Open(mysql.Open(cfg.DB.DSNNoDatabase()), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		d01Skip = fmt.Sprintf("3307 不可用: %v", err)
		return m.Run()
	}
	if err := admin.Exec("DROP DATABASE IF EXISTS " + d01DBName).Error; err != nil {
		d01Skip = fmt.Sprintf("删除旧临时库失败: %v", err)
		return m.Run()
	}
	if err := admin.Exec("CREATE DATABASE " + d01DBName +
		" CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci").Error; err != nil {
		d01Skip = fmt.Sprintf("创建临时库失败: %v", err)
		return m.Run()
	}
	defer admin.Exec("DROP DATABASE IF EXISTS " + d01DBName)

	migrationsDir, err := filepath.Abs(filepath.Join("..", "..", "..", "migrations"))
	if err != nil {
		d01Skip = fmt.Sprintf("迁移目录不可解析: %v", err)
		return m.Run()
	}
	cfg.DB.Name = d01DBName
	d01GDB, err = db.Open(cfg.DB)
	if err != nil {
		d01Skip = fmt.Sprintf("连接临时库失败: %v", err)
		return m.Run()
	}
	if _, err := migrate.Run(d01GDB, migrationsDir); err != nil {
		d01Skip = fmt.Sprintf("迁移失败: %v", err)
		return m.Run()
	}
	code := m.Run()
	if sqlDB, err := d01GDB.DB(); err == nil {
		sqlDB.Close()
	}
	return code
}

func d01DB(t *testing.T) *gorm.DB {
	t.Helper()
	if d01Skip != "" {
		t.Skipf("临时库不可用（127.0.0.1:3307/%s）: %s", d01DBName, d01Skip)
	}
	if d01GDB == nil {
		t.Skip("临时库未初始化")
	}
	return d01GDB
}

type d01Msg struct {
	role    model.Role
	content string
}

// d01SeedConversation 建会话 + 消息（含双唯一键字段），返回会话与消息行。
func d01SeedConversation(t *testing.T, gdb *gorm.DB, title string, msgs []d01Msg) (*model.Conversation, []model.Message) {
	t.Helper()
	now := time.Now().UTC()
	pcid := fmt.Sprintf("d01-%d-%d", now.UnixNano(), len(msgs))
	var platform model.Platform
	if err := gdb.Where("code = ?", "deepseek").Take(&platform).Error; err != nil {
		t.Skipf("平台种子缺失: %v", err)
	}
	conv := &model.Conversation{
		UserID: 1, PlatformID: platform.ID, PlatformConversationID: pcid,
		Title: title, URL: "https://chat.deepseek.com/a/chat/s/" + pcid,
		MessageCount: uint32(len(msgs)), MaxSeqNo: len(msgs) - 1,
		SyncState: model.SyncSynced, SplitState: model.SplitDone,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(conv).Error; err != nil {
		t.Fatalf("建会话: %v", err)
	}
	rows := make([]model.Message, 0, len(msgs))
	for i, m := range msgs {
		content := m.content
		sum := hashx.SHA256Hex(textnorm.Normalize(content))
		mid := fmt.Sprintf("%s-m%d", pcid, i)
		at := now.Add(time.Duration(i) * time.Second)
		rows = append(rows, model.Message{
			ConversationID: conv.ID, UserID: 1, SeqNo: i,
			PlatformMessageID: &mid, DedupeKey: "pm:" + mid, Role: m.role,
			Content: content, ContentFormat: model.FormatMarkdown,
			ContentHash: sum, CharCount: uint32(len([]rune(content))),
			CollectedAt: at, CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := gdb.Create(&rows).Error; err != nil {
		t.Fatalf("建消息: %v", err)
	}
	return conv, rows
}

// d01SeedQuestionOccurrence 在会话上建一个问题与一个片段（代表回答为 answerIdx 指向的消息）。
func d01SeedQuestionOccurrence(t *testing.T, gdb *gorm.DB, conv *model.Conversation, msgs []model.Message, qTitle string, answerIdx int) (*model.Question, *model.QuestionOccurrence) {
	t.Helper()
	now := time.Now().UTC()
	summary := "原摘要"
	q := &model.Question{
		UserID: 1, Title: qTitle, TitleNorm: strings.ToLower(strings.TrimSpace(qTitle)),
		TitleSource: model.SourceAI, Summary: &summary, Keywords: "旧关键词",
		Status: model.QuestionReady, OccurrenceCount: 1,
		FirstDiscussedAt: &msgs[0].CollectedAt, LastDiscussedAt: &msgs[len(msgs)-1].CollectedAt,
		CategorySource: model.CategoryNone, HasIncompleteOccurrence: false,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(q).Error; err != nil {
		t.Fatalf("建问题: %v", err)
	}
	answer := msgs[answerIdx]
	preview := answer.Content
	occ := &model.QuestionOccurrence{
		QuestionID: q.ID, ConversationID: conv.ID, UserID: 1,
		StartMessageID: msgs[0].ID, EndMessageID: msgs[len(msgs)-1].ID, AnswerMessageID: &answer.ID,
		StartSeqNo: msgs[0].SeqNo, EndSeqNo: msgs[len(msgs)-1].SeqNo,
		QuestionContent: msgs[0].Content, AnswerPreview: &preview,
		AnswerPreviewCharCount: uint32(len([]rune(preview))), AnswerPreviewTruncated: len([]rune(preview)) > 600,
		AnswerStatus: model.AnswerComplete, ContentHash: strings.Repeat("a", 64),
		Source: model.SourceAI, CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(occ).Error; err != nil {
		t.Fatalf("建片段: %v", err)
	}
	return q, occ
}

func d01SyncMsg(index int, role, content string, incomplete bool, msgID string, at time.Time) dto.SyncMessage {
	pm := msgID
	return dto.SyncMessage{
		ClientIndex:       index,
		Role:              role,
		Content:           content,
		ContentFormat:     "markdown",
		PlatformMessageID: &pm,
		CollectedAt:       at.UTC().Format(time.RFC3339),
		IsIncomplete:      incomplete,
	}
}

func d01CallSync(t *testing.T, svc *syncsvc.Service, key string, conv *model.Conversation, messages []dto.SyncMessage) *dto.SyncData {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	req := dto.SyncRequest{
		ClientVersion:  "0.1.0",
		AdapterVersion: "ds-1.0.0",
		CollectedAt:    now,
		Conversation: dto.SyncConversation{
			Platform:               "deepseek",
			PlatformConversationID: conv.PlatformConversationID,
			Title:                  conv.Title,
			URL:                    conv.URL,
		},
		Messages: messages,
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("序列化同步请求: %v", err)
	}
	data, err := svc.Sync(context.Background(), 1, key, raw)
	if err != nil {
		t.Fatalf("Sync(%s): %v", key, err)
	}
	return data
}

func d01Jobs(t *testing.T, gdb *gorm.DB, convID uint64, jobType model.JobType) []model.SplitJob {
	t.Helper()
	var rows []model.SplitJob
	if err := gdb.Where("conversation_id = ? AND job_type = ?", convID, jobType).
		Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("查任务: %v", err)
	}
	return rows
}

func d01Key(prefix string) string {
	return fmt.Sprintf("d01-%s-%d", prefix, time.Now().UnixNano())
}

func d01StrPtr(s string) *string { return &s }

func d01Deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// TestD01AssistantEditRefreshesPreviewAndIncomplete 覆盖 TC-126：
// assistant 同 dedupe_key 覆盖后 answer_preview/char_count/truncated/answer_status 刷新，
// 并重算 question.has_incomplete_occurrence；seq 不变。
func TestD01AssistantEditRefreshesPreviewAndIncomplete(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)
	conv, msgs := d01SeedConversation(t, gdb, "D-01 assistant 编辑", []d01Msg{
		{model.RoleUser, "Go 泛型 comparable 怎么用"},
		{model.RoleAssistant, "旧回答正文"},
	})
	q, occ := d01SeedQuestionOccurrence(t, gdb, conv, msgs, "旧标题保持不动", 1)
	oldQUpdated := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	if err := gdb.Model(&model.Question{}).Where("id = ?", q.ID).
		UpdateColumn("updated_at", oldQUpdated).Error; err != nil {
		t.Fatalf("设置旧 updated_at: %v", err)
	}

	msgID := fmt.Sprintf("%s-m1", conv.PlatformConversationID)
	now := time.Now().UTC()
	longContent := strings.Repeat("长", 601)
	data := d01CallSync(t, svc, d01Key("asst-long"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", longContent, true, msgID, now),
	})
	if data.Batch.Updated != 1 || data.Batch.Inserted != 0 || len(data.Results) != 1 || data.Results[0].Status != "updated" {
		t.Fatalf("assistant 编辑响应不符: batch=%+v results=%+v", data.Batch, data.Results)
	}
	if data.Results[0].SeqNo == nil || *data.Results[0].SeqNo != 1 {
		t.Fatalf("assistant 编辑后 seq 应保持 1: %+v", data.Results[0])
	}
	var msg model.Message
	if err := gdb.Where("id = ?", msgs[1].ID).Take(&msg).Error; err != nil {
		t.Fatalf("读消息: %v", err)
	}
	if msg.Content != longContent || msg.SeqNo != 1 || msg.EditedAt == nil {
		t.Fatalf("消息未覆盖正文/edited_at: seq=%d edited=%v len=%d", msg.SeqNo, msg.EditedAt, len([]rune(msg.Content)))
	}
	var gotOcc model.QuestionOccurrence
	if err := gdb.Where("id = ?", occ.ID).Take(&gotOcc).Error; err != nil {
		t.Fatalf("读片段: %v", err)
	}
	if gotOcc.AnswerPreview == nil || *gotOcc.AnswerPreview != longContent {
		t.Fatalf("answer_preview 未刷新为新正文全文")
	}
	if gotOcc.AnswerPreviewCharCount != 601 || !gotOcc.AnswerPreviewTruncated {
		t.Fatalf("char_count=%d truncated=%v，期望 601/true", gotOcc.AnswerPreviewCharCount, gotOcc.AnswerPreviewTruncated)
	}
	if gotOcc.AnswerStatus != model.AnswerIncomplete || gotOcc.ContentChangedAt == nil {
		t.Fatalf("answer_status=%s content_changed_at=%v，期望 incomplete/非空", gotOcc.AnswerStatus, gotOcc.ContentChangedAt)
	}
	if gotOcc.ConversationID != conv.ID || gotOcc.StartSeqNo != 0 || gotOcc.EndSeqNo != 1 || gotOcc.QuestionID != q.ID {
		t.Fatalf("编辑不应改片段归属/区间: %+v", gotOcc)
	}
	gotQ := d01Question(t, gdb, q.ID)
	if !gotQ.HasIncompleteOccurrence {
		t.Fatalf("question.has_incomplete_occurrence 应重算为 true")
	}
	if !gotQ.UpdatedAt.After(oldQUpdated) {
		t.Fatalf("question.updated_at 未刷新: %v <= %v", gotQ.UpdatedAt, oldQUpdated)
	}
	if gotQ.Title != "旧标题保持不动" || gotQ.Summary == nil || *gotQ.Summary != "原摘要" {
		t.Fatalf("assistant 编辑不应改标题/摘要: %q / %v", gotQ.Title, gotQ.Summary)
	}

	// 回答由不完整变完整（且 600 rune 恰好不截断）：has_incomplete 回到 false。
	exact600 := strings.Repeat("甲", 600)
	data = d01CallSync(t, svc, d01Key("asst-complete"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", exact600, false, msgID, now.Add(time.Second)),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("第二次 assistant 编辑 updated=%d，期望 1", data.Batch.Updated)
	}
	if err := gdb.Where("id = ?", occ.ID).Take(&gotOcc).Error; err != nil {
		t.Fatalf("读片段: %v", err)
	}
	if gotOcc.AnswerPreview == nil || *gotOcc.AnswerPreview != exact600 ||
		gotOcc.AnswerPreviewCharCount != 600 || gotOcc.AnswerPreviewTruncated {
		t.Fatalf("600 rune 边界刷新不符: count=%d truncated=%v", gotOcc.AnswerPreviewCharCount, gotOcc.AnswerPreviewTruncated)
	}
	if gotOcc.AnswerStatus != model.AnswerComplete {
		t.Fatalf("answer_status=%s，期望 complete", gotOcc.AnswerStatus)
	}
	gotQ = d01Question(t, gdb, q.ID)
	if gotQ.HasIncompleteOccurrence {
		t.Fatalf("回答完整后 has_incomplete_occurrence 应重算为 false")
	}
}

func d01Question(t *testing.T, gdb *gorm.DB, id uint64) model.Question {
	t.Helper()
	var q model.Question
	if err := gdb.Where("id = ?", id).Take(&q).Error; err != nil {
		t.Fatalf("读问题 %d: %v", id, err)
	}
	return q
}

// TestD01AssistantEditNonAnswerKeepsPreview 验证片段区间内但非 answer_message_id 的 assistant 编辑
// 只保留现有 content_changed_at 行为，不误刷新 answer_preview/answer_status。
func TestD01AssistantEditNonAnswerKeepsPreview(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)
	conv, msgs := d01SeedConversation(t, gdb, "D-01 非代表回答编辑", []d01Msg{
		{model.RoleUser, "问题一：Go 泛型约束"},
		{model.RoleAssistant, "中间过程回答旧内容"},
		{model.RoleUser, "追问二：comparable 细节"},
		{model.RoleAssistant, "最终代表回答旧内容"},
	})
	q, occ := d01SeedQuestionOccurrence(t, gdb, conv, msgs, "与原问题同名标题", 3)
	oldQUpdated := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	gdb.Model(&model.Question{}).Where("id = ?", q.ID).UpdateColumn("updated_at", oldQUpdated)

	msgID := fmt.Sprintf("%s-m1", conv.PlatformConversationID)
	data := d01CallSync(t, svc, d01Key("asst-mid"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", "中间过程回答新内容（非代表回答）", true, msgID, time.Now().UTC()),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("中间 assistant 编辑 updated=%d，期望 1", data.Batch.Updated)
	}
	var gotOcc model.QuestionOccurrence
	gdb.Where("id = ?", occ.ID).Take(&gotOcc)
	if gotOcc.ContentChangedAt == nil {
		t.Fatalf("区间内非代表回答编辑仍应写 content_changed_at")
	}
	if gotOcc.AnswerPreview == nil || *gotOcc.AnswerPreview != "最终代表回答旧内容" {
		t.Fatalf("非 answer_message_id 编辑误刷新了 answer_preview: %q", d01Deref(gotOcc.AnswerPreview))
	}
	if gotOcc.AnswerPreviewCharCount != occ.AnswerPreviewCharCount || gotOcc.AnswerPreviewTruncated {
		t.Fatalf("非 answer_message_id 编辑误改了 char_count/truncated")
	}
	if gotOcc.AnswerStatus != model.AnswerComplete {
		t.Fatalf("非 answer_message_id 编辑误改了 answer_status: %s", gotOcc.AnswerStatus)
	}
	gotQ := d01Question(t, gdb, q.ID)
	if gotQ.HasIncompleteOccurrence {
		t.Fatalf("非 answer_message_id 编辑不应影响 question.has_incomplete_occurrence")
	}
}

// TestD01UserEditEnqueuesTitleRefreshIdempotently 覆盖 TC-125：
// user 编辑命中片段区间 → content_changed_at 与 title_refresh 入队；人工标题跳过；
// 重复同步不重复建任务；终态任务再次编辑重置为 queued；普通插入/未变不入队。
func TestD01UserEditEnqueuesTitleRefreshIdempotently(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)

	// 1. 非人工标题问题：user 编辑 → title_refresh 入队（区间=片段 start/end）。
	conv, msgs := d01SeedConversation(t, gdb, "D-01 user 编辑", []d01Msg{
		{model.RoleUser, "旧问题正文内容"},
		{model.RoleAssistant, "回答正文"},
	})
	q, occ := d01SeedQuestionOccurrence(t, gdb, conv, msgs, "自动标题待刷新", 1)
	msgID := fmt.Sprintf("%s-m0", conv.PlatformConversationID)
	now := time.Now().UTC()

	data := d01CallSync(t, svc, d01Key("user-edit-1"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "用户编辑后的新问题正文", false, msgID, now),
	})
	if data.Batch.Updated != 1 || data.Batch.Inserted != 0 {
		t.Fatalf("user 编辑响应不符: %+v", data.Batch)
	}
	var gotOcc model.QuestionOccurrence
	gdb.Where("id = ?", occ.ID).Take(&gotOcc)
	if gotOcc.ContentChangedAt == nil {
		t.Fatalf("user 编辑应写片段 content_changed_at")
	}
	if gotOcc.StartSeqNo != 0 || gotOcc.EndSeqNo != 1 || gotOcc.QuestionID != q.ID {
		t.Fatalf("user 编辑不应改片段归属/区间: %+v", gotOcc)
	}
	jobs := d01Jobs(t, gdb, conv.ID, model.JobTitleRefresh)
	if len(jobs) != 1 {
		t.Fatalf("user 编辑后 title_refresh 任务数=%d，期望 1", len(jobs))
	}
	job := jobs[0]
	if job.Status != model.JobQueued || job.Attempt != 0 || job.FromSeqNo != 0 || job.ToSeqNo != 1 || job.Priority != 5 {
		t.Fatalf("title_refresh 任务字段不符: %+v", job)
	}
	if split := d01Jobs(t, gdb, conv.ID, model.JobSplit); len(split) != 0 {
		t.Fatalf("编辑不应生成 split 任务，实际 %d", len(split))
	}

	// 2. 重复同步同内容（新幂等键）→ unchanged，不重复建任务。
	data = d01CallSync(t, svc, d01Key("user-unchanged"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "用户编辑后的新问题正文", false, msgID, now),
	})
	if data.Batch.Updated != 0 || data.Batch.Unchanged != 1 {
		t.Fatalf("重复同步同内容应 unchanged: %+v", data.Batch)
	}
	if jobs = d01Jobs(t, gdb, conv.ID, model.JobTitleRefresh); len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Fatalf("重复同步不应新建 title_refresh: %+v", jobs)
	}

	// 3. 进行中（queued）再次编辑 → 复用同一行，不新建。
	data = d01CallSync(t, svc, d01Key("user-edit-2"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "第二次编辑的新问题正文", false, msgID, now.Add(time.Second)),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("第二次 user 编辑 updated=%d", data.Batch.Updated)
	}
	if jobs = d01Jobs(t, gdb, conv.ID, model.JobTitleRefresh); len(jobs) != 1 || jobs[0].ID != job.ID ||
		jobs[0].Status != model.JobQueued || jobs[0].Attempt != 0 {
		t.Fatalf("进行中 title_refresh 应复用: %+v", jobs)
	}

	// 4. 终态任务再次编辑 → 同一行重置为 queued，清 error/lease/next_retry/时间/stats。
	now2 := time.Now().UTC()
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"status": model.JobSucceeded, "attempt": 2, "error_code": "40004", "error_message": "旧错误",
		"lease_owner": "old-worker", "lease_expires_at": now2, "next_retry_at": now2,
		"started_at": now2, "finished_at": now2, "duration_ms": 321, "stats": []byte(`{"x":1}`),
		"provider": "old-provider", "model": "old-model",
	}).Error; err != nil {
		t.Fatalf("模拟终态任务: %v", err)
	}
	data = d01CallSync(t, svc, d01Key("user-edit-3"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "第三次编辑的新问题正文", false, msgID, now.Add(2*time.Second)),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("第三次 user 编辑 updated=%d", data.Batch.Updated)
	}
	jobs = d01Jobs(t, gdb, conv.ID, model.JobTitleRefresh)
	if len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Fatalf("终态 title_refresh 应复用同一行: %+v", jobs)
	}
	reset := jobs[0]
	if reset.Status != model.JobQueued || reset.Attempt != 0 || reset.ErrorCode != nil || reset.ErrorMessage != nil ||
		reset.LeaseOwner != nil || reset.LeaseExpiresAt != nil || reset.NextRetryAt != nil ||
		reset.StartedAt != nil || reset.FinishedAt != nil || reset.DurationMS != nil || len(reset.Stats) != 0 {
		t.Fatalf("title_refresh 终态重置不完整: %+v", reset)
	}
	if reset.MaxAttempts != 3 || reset.Priority != 5 {
		t.Fatalf("title_refresh 重置后 max_attempts/priority 不符: %+v", reset)
	}

	// 5. 人工标题问题：user 编辑只写 content_changed_at，不入队 title_refresh。
	manualConv, manualMsgs := d01SeedConversation(t, gdb, "D-01 人工标题 user 编辑", []d01Msg{
		{model.RoleUser, "人工标题问题的旧正文"},
		{model.RoleAssistant, "回答正文"},
	})
	mq, mocc := d01SeedQuestionOccurrence(t, gdb, manualConv, manualMsgs, "人工固定标题", 1)
	gdb.Model(&model.Question{}).Where("id = ?", mq.ID).Update("title_source", model.SourceManual)
	mmsgID := fmt.Sprintf("%s-m0", manualConv.PlatformConversationID)
	d01CallSync(t, svc, d01Key("manual-user-edit"), manualConv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "人工标题问题的新正文", false, mmsgID, time.Now().UTC()),
	})
	gdb.Where("id = ?", mocc.ID).Take(&gotOcc)
	if gotOcc.ContentChangedAt == nil {
		t.Fatalf("人工标题问题 user 编辑仍应写 content_changed_at")
	}
	if jobs := d01Jobs(t, gdb, manualConv.ID, model.JobTitleRefresh); len(jobs) != 0 {
		t.Fatalf("人工标题问题不应入队 title_refresh: %+v", jobs)
	}
	if got := d01Question(t, gdb, mq.ID); got.Title != "人工固定标题" || got.TitleSource != model.SourceManual {
		t.Fatalf("人工标题不应被同步修改: %q / %s", got.Title, got.TitleSource)
	}

	// 6. 普通插入与未变同步不生成 title_refresh。
	freshPCID := fmt.Sprintf("d01-fresh-%d", time.Now().UnixNano())
	freshConv := &model.Conversation{
		UserID: 1, PlatformID: conv.PlatformID, PlatformConversationID: freshPCID,
		Title: "D-01 新会话", URL: "https://chat.deepseek.com/a/chat/s/" + freshPCID,
		MessageCount: 0, MaxSeqNo: -1, SyncState: model.SyncPending, SplitState: model.SplitNone,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	insertMsgs := []dto.SyncMessage{
		d01SyncMsg(0, "user", "全新的问题一", false, freshPCID+"-m0", time.Now().UTC()),
		d01SyncMsg(1, "assistant", "全新的回答一", false, freshPCID+"-m1", time.Now().UTC()),
	}
	data = d01CallSync(t, svc, d01Key("fresh-insert"), freshConv, insertMsgs)
	if data.Batch.Inserted != 2 || data.Batch.Updated != 0 {
		t.Fatalf("首次普通插入响应不符: %+v", data.Batch)
	}
	if jobs := d01Jobs(t, gdb, data.ConversationID, model.JobSplit); len(jobs) != 1 {
		t.Fatalf("首次插入应只生成 1 个 split 任务，实际 %d", len(jobs))
	}
	if jobs := d01Jobs(t, gdb, data.ConversationID, model.JobTitleRefresh); len(jobs) != 0 {
		t.Fatalf("首次插入不应生成 title_refresh: %+v", jobs)
	}
	// 同内容再同步（新幂等键）→ unchanged，仍无 title_refresh。
	data = d01CallSync(t, svc, d01Key("fresh-unchanged"), freshConv, insertMsgs)
	if data.Batch.Unchanged != 2 || data.Batch.Inserted != 0 || data.Batch.Updated != 0 {
		t.Fatalf("未变同步响应不符: %+v", data.Batch)
	}
	if jobs := d01Jobs(t, gdb, data.ConversationID, model.JobTitleRefresh); len(jobs) != 0 {
		t.Fatalf("未变同步不应生成 title_refresh: %+v", jobs)
	}
}
