package overview_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/db"
	"github.com/ai-conversation-lens/backend/internal/migrate"
	"github.com/ai-conversation-lens/backend/internal/model"
	ovsvc "github.com/ai-conversation-lens/backend/internal/service/overview"
)

// A-20 集成用例使用 3307 上的一次性库 ai_lens_b301_overview_test，结束后整体 DROP。
var (
	testGDB    *gorm.DB
	testSkip   string
	testDBName = "ai_lens_b301_overview_test"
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

func resetData(t *testing.T, gdb *gorm.DB) {
	t.Helper()
	for _, table := range []string{
		"question_merge_logs", "question_relations", "question_categories", "question_occurrences",
		"questions", "messages", "conversations", "split_jobs",
	} {
		if err := gdb.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatalf("清理 %s: %v", table, err)
		}
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
func ptrU64(v uint64) *uint64        { return &v }

var convSeq int

func insertConversation(t *testing.T, gdb *gorm.DB, userID uint64, platformID uint16, syncState model.SyncState, splitState model.SplitState, lastSynced *time.Time) {
	t.Helper()
	convSeq++
	now := time.Now().UTC()
	conv := &model.Conversation{
		UserID: userID, PlatformID: platformID,
		PlatformConversationID: fmt.Sprintf("b301-overview-%d", convSeq),
		Title:                  "A-20 概览构造会话", URL: "https://chat.deepseek.com/a/chat/s/b301-overview",
		SyncState: syncState, SplitState: splitState, LastSyncedAt: lastSynced,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(conv).Error; err != nil {
		t.Fatalf("建会话: %v", err)
	}
}

func insertQuestion(t *testing.T, gdb *gorm.DB, userID uint64, title string, status model.QuestionStatus, incomplete bool, primaryCat uint64) {
	t.Helper()
	now := time.Now().UTC()
	q := &model.Question{
		UserID: userID, Title: title, TitleNorm: title, TitleSource: model.SourceAI,
		Keywords: "", Status: status, OccurrenceCount: 1,
		PrimaryCategoryID: ptrU64(primaryCat), CategorySource: model.CategoryAuto,
		HasIncompleteOccurrence: incomplete, CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(q).Error; err != nil {
		t.Fatalf("建问题: %v", err)
	}
}

func TestOverviewEmptyAndFieldSet(t *testing.T) {
	gdb := testDB(t)
	resetData(t, gdb)
	svc := ovsvc.NewService(gdb)

	got, err := svc.Get(context.Background(), 1)
	if err != nil {
		t.Fatalf("A-20 空库: %v", err)
	}
	if got.ConversationCount != 0 || got.QuestionCount != 0 || got.ProcessingCount != 0 ||
		got.NeedsRetryCount != 0 || got.SyncPendingCount != 0 || got.SyncSyncingCount != 0 ||
		got.SyncFailedCount != 0 || got.SyncPartialCount != 0 || got.IncompleteCount != 0 ||
		got.UncategorizedCount != 0 || got.LastSyncedAt != nil {
		t.Fatalf("空库应全部为 0 且 last_synced_at=null: %+v", got)
	}

	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	wantKeys := []string{
		"conversation_count", "question_count", "processing_count", "needs_retry_count",
		"sync_pending_count", "sync_syncing_count", "sync_failed_count", "sync_partial_count",
		"incomplete_count", "uncategorized_count", "last_synced_at",
	}
	if len(obj) != len(wantKeys) {
		t.Fatalf("A-20 字段数=%d，期望 %d（不自行加字段）: %s", len(obj), len(wantKeys), raw)
	}
	for _, k := range wantKeys {
		if _, ok := obj[k]; !ok {
			t.Fatalf("A-20 缺少字段 %q: %s", k, raw)
		}
	}
	if string(obj["last_synced_at"]) != "null" {
		t.Fatalf("空库 last_synced_at = %s，期望 null", obj["last_synced_at"])
	}
}

func TestOverviewCountsAndMutualExclusion(t *testing.T) {
	gdb := testDB(t)
	resetData(t, gdb)
	var platform model.Platform
	if err := gdb.Where("code = ?", "deepseek").Take(&platform).Error; err != nil {
		t.Fatalf("平台种子缺失: %v", err)
	}
	var uncat model.Category
	if err := gdb.Where("user_id = ? AND is_system = 1", 1).Take(&uncat).Error; err != nil {
		t.Fatalf("未分类种子缺失: %v", err)
	}
	tA := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	tB := time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)
	tOld := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)

	// 6 个会话：synced 1 / pending 1 / syncing 1 / failed 1 / partial 2；处理中 2（queued + running）。
	insertConversation(t, gdb, 1, platform.ID, model.SyncSynced, model.SplitDone, ptrTime(tA))
	insertConversation(t, gdb, 1, platform.ID, model.SyncPartial, model.SplitQueued, ptrTime(tB))
	insertConversation(t, gdb, 1, platform.ID, model.SyncFailed, model.SplitRunning, nil)
	insertConversation(t, gdb, 1, platform.ID, model.SyncPending, model.SplitNone, ptrTime(tOld))
	insertConversation(t, gdb, 1, platform.ID, model.SyncSyncing, model.SplitNone, ptrTime(tOld))
	insertConversation(t, gdb, 1, platform.ID, model.SyncPartial, model.SplitDone, nil)

	// 4 个问题：needs_retry 2 / incomplete 2 / uncategorized 2。
	insertQuestion(t, gdb, 1, "待重试且未分类的问题", model.QuestionNeedsRetry, true, uncat.ID)
	insertQuestion(t, gdb, 1, "待重试已分类的问题", model.QuestionNeedsRetry, false, 1)
	insertQuestion(t, gdb, 1, "回答不完整的未分类问题", model.QuestionReady, true, uncat.ID)
	insertQuestion(t, gdb, 1, "处理中的已分类问题", model.QuestionProcessing, false, 2)

	// 其他用户的数据不得混入 user 1 的计数。
	insertConversation(t, gdb, 2, platform.ID, model.SyncFailed, model.SplitRunning, ptrTime(tB.Add(time.Hour)))
	insertQuestion(t, gdb, 2, "其他用户的问题不应计入", model.QuestionNeedsRetry, true, uncat.ID)

	svc := ovsvc.NewService(gdb)
	got, err := svc.Get(context.Background(), 1)
	if err != nil {
		t.Fatalf("A-20 Get: %v", err)
	}
	if got.ConversationCount != 6 || got.QuestionCount != 4 || got.ProcessingCount != 2 ||
		got.NeedsRetryCount != 2 || got.SyncPendingCount != 1 || got.SyncSyncingCount != 1 ||
		got.SyncFailedCount != 1 || got.SyncPartialCount != 2 || got.IncompleteCount != 2 ||
		got.UncategorizedCount != 2 {
		t.Fatalf("A-20 计数与 SQL 对账不一致: %+v", got)
	}
	if got.LastSyncedAt == nil || !got.LastSyncedAt.Equal(tB) {
		t.Fatalf("last_synced_at = %v，期望 %v（用户级 MAX）", got.LastSyncedAt, tB)
	}
	// 互斥与正交：四个 sync_* + synced = conversation_count；processing 不参与求和。
	if got.SyncPendingCount+got.SyncSyncingCount+got.SyncFailedCount+got.SyncPartialCount+1 != got.ConversationCount {
		t.Fatalf("sync_* 互斥口径不符: %+v", got)
	}

	// 只读：再取一次结果不变。
	again, err := svc.Get(context.Background(), 1)
	if err != nil {
		t.Fatalf("A-20 二次 Get: %v", err)
	}
	if *again.LastSyncedAt != *got.LastSyncedAt || again.ConversationCount != got.ConversationCount ||
		again.QuestionCount != got.QuestionCount || again.ProcessingCount != got.ProcessingCount {
		t.Fatalf("A-20 应只读且稳定: first=%+v second=%+v", got, again)
	}
}
