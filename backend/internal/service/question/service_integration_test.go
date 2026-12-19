package question_test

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

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/db"
	"github.com/ai-conversation-lens/backend/internal/migrate"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catsvc "github.com/ai-conversation-lens/backend/internal/service/category"
	qsvc "github.com/ai-conversation-lens/backend/internal/service/question"
)

// 集成用例在 3307 上建一次性库 ai_lens_b202_test，跑完迁移后整体删除，
// 不碰开发库 ai_lens_dev。
var (
	testGDB    *gorm.DB
	testSkip   string
	testDBName = "ai_lens_b202_test"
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

// fixture 是 B2-02 构造数据：2 个会话、5 个问题、6 条片段。
type fixture struct {
	convA     *model.Conversation
	convB     *model.Conversation
	questions map[string]*model.Question
	catRoot   uint64 // 编程开发（种子 id=1）
	catChild  uint64 // 编程开发 / Go 开发
	catGrand  uint64 // 编程开发 / Go 开发 / Gin
	uncat     uint64 // 未分类（种子 id=9）
}

var (
	t1 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	t2 = time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	t3 = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	t4 = time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	t5 = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
)

func seedFixture(t *testing.T) *fixture {
	t.Helper()
	gdb := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	resetFixture(t, gdb)

	var platform model.Platform
	if err := gdb.Where("code = ?", "deepseek").Take(&platform).Error; err != nil {
		t.Skipf("平台种子缺失: %v", err)
	}

	f := &fixture{questions: map[string]*model.Question{}, catRoot: 1}

	// 目录：种子顶层 1 下补一个 2 级、一个 3 级，验证 include_children 与层级。
	if err := gdb.Create(&model.Category{
		ID: 100, UserID: 1, ParentID: 1, Name: "Go 开发", NameNorm: "go 开发",
		Path: "/1/100/", Level: 2, SortOrder: 0, Source: "manual",
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("建 2 级目录: %v", err)
	}
	if err := gdb.Create(&model.Category{
		ID: 101, UserID: 1, ParentID: 100, Name: "Gin", NameNorm: "gin",
		Path: "/1/100/101/", Level: 3, SortOrder: 0, Source: "manual",
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("建 3 级目录: %v", err)
	}
	f.catChild = 100
	f.catGrand = 101

	var uncat model.Category
	if err := gdb.Where("user_id = ? AND is_system = 1", 1).Take(&uncat).Error; err != nil {
		t.Fatalf("未分类种子缺失: %v", err)
	}
	f.uncat = uncat.ID

	f.convA = seedConversation(t, gdb, platform.ID, "b202-a", "Gin 学习", 6)
	f.convB = seedConversation(t, gdb, platform.ID, "b202-b", "数据库随手记", 6)

	// 1) 最新讨论、根目录、ready。
	f.questions["q1"] = seedQuestion(t, gdb, seedQ{
		title: "Gin 中间件 Next 与 Abort 的执行差异", keywords: "gin 中间件 next abort",
		status: model.QuestionReady, lastAt: t5, createdAt: t1,
		categoryID: f.catRoot, source: model.CategoryAuto,
		occurrences: []seedOcc{{conv: f.convA, startSeq: 0, endSeq: 1}},
	})
	// 2) 二级目录、ready。
	f.questions["q2"] = seedQuestion(t, gdb, seedQ{
		title: "MySQL 索引失效的常见场景", keywords: "mysql 索引 explain",
		status: model.QuestionReady, lastAt: t4, createdAt: t2,
		categoryID: f.catChild, source: model.CategoryAuto,
		occurrences: []seedOcc{{conv: f.convB, startSeq: 0, endSeq: 1}},
	})
	// 3) 三级目录、needs_retry、跨会话两条片段（一条已归并）。
	f.questions["q3"] = seedQuestion(t, gdb, seedQ{
		title: "GORM 预加载与 N+1 的取舍", keywords: "gorm 预加载 n+1",
		status: model.QuestionNeedsRetry, lastAt: t3, createdAt: t3,
		categoryID: f.catGrand, source: model.CategoryManual,
		occurrences: []seedOcc{
			{conv: f.convA, startSeq: 2, endSeq: 3, merged: true, mergeScore: 0.873},
			{conv: f.convB, startSeq: 4, endSeq: 5},
		},
	})
	// 4) processing、根目录。
	f.questions["q4"] = seedQuestion(t, gdb, seedQ{
		title: "Docker 镜像瘦身的可复用做法", keywords: "docker 镜像 层",
		status: model.QuestionProcessing, lastAt: t2, createdAt: t4,
		categoryID: f.catRoot, source: model.CategoryAuto,
		occurrences: []seedOcc{{conv: f.convB, startSeq: 2, endSeq: 3}},
	})
	// 5) 未分类、ready 但含回答不完整片段。
	f.questions["q5"] = seedQuestion(t, gdb, seedQ{
		title: "Redis 过期策略与内存淘汰", keywords: "redis 过期 淘汰",
		status: model.QuestionReady, incomplete: true, lastAt: t1, createdAt: t5,
		categoryID: f.uncat, source: model.CategoryAuto,
		occurrences: []seedOcc{{conv: f.convA, startSeq: 4, endSeq: 5, incompleteAnswer: true}},
	})

	// 临时库整体 DROP 已覆盖清理；这里再显式清一次自建目录，便于失败时排查。
	t.Cleanup(func() {
		gdb.Exec("DELETE FROM question_categories WHERE user_id = 1 AND category_id IN (100,101)")
		gdb.Exec("DELETE FROM categories WHERE id IN (100,101)")
	})
	return f
}

type seedOcc struct {
	conv             *model.Conversation
	startSeq         int
	endSeq           int
	merged           bool
	mergeScore       float64
	incompleteAnswer bool
}

type seedQ struct {
	title       string
	keywords    string
	status      model.QuestionStatus
	incomplete  bool
	lastAt      time.Time
	createdAt   time.Time
	categoryID  uint64
	source      model.CategorySource
	occurrences []seedOcc
}

func seedConversation(t *testing.T, gdb *gorm.DB, platformID uint16, suffix, title string, messageCount int) *model.Conversation {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	pcid := fmt.Sprintf("b202-%s-%d", suffix, nextSeq())

	conv := &model.Conversation{
		UserID: 1, PlatformID: platformID, PlatformConversationID: pcid,
		Title: title, URL: "https://chat.deepseek.com/a/chat/s/" + pcid,
		MessageCount: uint32(messageCount), MaxSeqNo: messageCount - 1,
		SyncState: model.SyncSynced, SplitState: model.SplitDone,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(conv).Error; err != nil {
		t.Fatalf("建会话: %v", err)
	}
	for i := 0; i < messageCount; i++ {
		role := model.RoleUser
		if i%2 == 1 {
			role = model.RoleAssistant
		}
		content := fmt.Sprintf("消息 %d：构造内容用于 B2-02 用例。", i)
		sum := sha256.Sum256([]byte(content))
		msgTime := time.Date(2026, 12, 1, 9, i, 0, 0, time.UTC)
		msg := &model.Message{
			ConversationID: conv.ID, UserID: 1, SeqNo: i,
			DedupeKey: fmt.Sprintf("b202-%d-%d", conv.ID, i),
			Role:      role, Content: content, ContentFormat: model.FormatMarkdown,
			ContentHash: hex.EncodeToString(sum[:]), CharCount: uint32(len([]rune(content))),
			MessageTime: &msgTime, CollectedAt: msgTime,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := gdb.Create(msg).Error; err != nil {
			t.Fatalf("建消息: %v", err)
		}
	}
	return conv
}

func seedQuestion(t *testing.T, gdb *gorm.DB, in seedQ) *model.Question {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	q := &model.Question{
		UserID: 1, Title: in.title, TitleNorm: in.title, TitleSource: model.SourceAI,
		Summary: strPtr("构造摘要：" + in.title), Keywords: in.keywords,
		Status: in.status, HasIncompleteOccurrence: in.incomplete,
		FirstDiscussedAt: &in.createdAt, LastDiscussedAt: &in.lastAt,
		PrimaryCategoryID: &in.categoryID, CategorySource: in.source,
		CreatedAt: in.createdAt, UpdatedAt: in.createdAt,
	}
	if err := gdb.Create(q).Error; err != nil {
		t.Fatalf("建问题: %v", err)
	}
	if err := gdb.Create(&model.QuestionCategory{
		QuestionID: q.ID, CategoryID: in.categoryID, UserID: 1,
		Source: in.source, SortOrder: 1, CreatedAt: now,
	}).Error; err != nil {
		t.Fatalf("建问题目录关联: %v", err)
	}
	for _, occ := range in.occurrences {
		var msgs []model.Message
		if err := gdb.Where("conversation_id = ? AND seq_no BETWEEN ? AND ?", occ.conv.ID, occ.startSeq, occ.endSeq).
			Order("seq_no ASC").Find(&msgs).Error; err != nil {
			t.Fatalf("读消息: %v", err)
		}
		if len(msgs) == 0 {
			t.Fatalf("片段区间无消息: conv=%d [%d,%d]", occ.conv.ID, occ.startSeq, occ.endSeq)
		}
		answerStatus := model.AnswerComplete
		var answerID *uint64
		var preview *string
		for i := range msgs {
			if msgs[i].Role == model.RoleAssistant {
				id := msgs[i].ID
				answerID = &id
				text := msgs[i].Content
				preview = &text
			}
		}
		if occ.incompleteAnswer {
			answerStatus = model.AnswerIncomplete
		}
		if answerID == nil {
			answerStatus = model.AnswerMissing
		}
		rec := &model.QuestionOccurrence{
			QuestionID: q.ID, ConversationID: occ.conv.ID, UserID: 1,
			StartMessageID: msgs[0].ID, EndMessageID: msgs[len(msgs)-1].ID, AnswerMessageID: answerID,
			StartSeqNo: occ.startSeq, EndSeqNo: occ.endSeq,
			QuestionContent: msgs[0].Content, AnswerPreview: preview,
			AnswerPreviewCharCount: uint32(len([]rune(deref(preview)))),
			AnswerStatus:           answerStatus,
			ContentHash:            hex.EncodeToString(sha256.New().Sum(nil)),
			Source:                 model.SourceAI, CreatedAt: now, UpdatedAt: now,
		}
		if occ.merged {
			mergedAt := in.lastAt
			score := occ.mergeScore
			rec.MergedAt = &mergedAt
			rec.MergeScore = &score
		}
		if err := gdb.Create(rec).Error; err != nil {
			t.Fatalf("建片段: %v", err)
		}
	}
	return q
}

func strPtr(s string) *string { return &s }

var seedSeq int64

func nextSeq() int64 {
	seedSeq++
	return seedSeq
}

// resetFixture 清空业务数据但保留迁移种子（目录 1~9、平台、用户），
// 让同包多个用例互不影响；临时库在 TestMain 结束时整体 DROP。
func resetFixture(t *testing.T, gdb *gorm.DB) {
	t.Helper()
	stmts := []string{
		"DELETE FROM question_merge_logs",
		"DELETE FROM question_relations",
		"DELETE FROM question_categories",
		"DELETE FROM question_occurrences",
		"DELETE FROM questions",
		"DELETE FROM messages",
		"DELETE FROM conversations",
		"DELETE FROM split_jobs",
		"DELETE FROM categories WHERE id > 9",
	}
	for _, stmt := range stmts {
		if err := gdb.Exec(stmt).Error; err != nil {
			t.Fatalf("清理测试数据失败（%s）: %v", stmt, err)
		}
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// listAll 翻完所有页并返回 id 顺序。
func listAll(t *testing.T, svc *qsvc.Service, query qsvc.ListQuery) []uint64 {
	t.Helper()
	var ids []uint64
	cursor := ""
	for i := 0; i < 20; i++ {
		q := query
		q.Cursor = cursor
		items, _, next, hasMore, err := svc.List(context.Background(), 1, q)
		if err != nil {
			t.Fatalf("列表失败: %v", err)
		}
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		if !hasMore {
			return ids
		}
		if next == nil || *next == "" {
			t.Fatal("has_more=true 但 next_cursor 为空")
		}
		cursor = *next
	}
	t.Fatal("超过 20 页，疑似游标未前进")
	return nil
}

func TestListPaginationAndFilters(t *testing.T) {
	f := seedFixture(t)
	svc := qsvc.NewService(testDB(t))
	ctx := context.Background()

	// 默认排序：last_discussed_at DESC, id DESC。
	want := []uint64{f.questions["q1"].ID, f.questions["q2"].ID, f.questions["q3"].ID,
		f.questions["q4"].ID, f.questions["q5"].ID}
	got := listAll(t, svc, qsvc.ListQuery{Sort: "last_discussed_at", PageSize: 2})
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("分页顺序/无重复无遗漏失败: got=%v want=%v", got, want)
	}

	items, summary, next, hasMore, err := svc.List(ctx, 1, qsvc.ListQuery{Sort: "last_discussed_at", PageSize: 2})
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	if len(items) != 2 || !hasMore || next == nil {
		t.Fatalf("第一页形状不对: len=%d hasMore=%v next=%v", len(items), hasMore, next)
	}
	if summary.Total != 5 || summary.Ready != 2 || summary.NeedsRetry != 1 ||
		summary.Processing != 1 || summary.Incomplete != 1 {
		t.Fatalf("summary 不符: %+v", summary)
	}
	if items[0].DisplayStatus != "ready" || items[0].Title != "Gin 中间件 Next 与 Abort 的执行差异" {
		t.Fatalf("首项字段不符: %+v", items[0])
	}
	if items[0].PrimaryCategory == nil || items[0].PrimaryCategory.ID != f.catRoot {
		t.Fatalf("主目录不符: %+v", items[0].PrimaryCategory)
	}
	if len(items[0].Keywords) != 4 || items[0].Keywords[0] != "gin" {
		t.Fatalf("关键词拆分不符: %v", items[0].Keywords)
	}
	if len(items[0].SourcePlatforms) != 1 || items[0].SourcePlatforms[0] != "deepseek" {
		t.Fatalf("来源平台不符: %v", items[0].SourcePlatforms)
	}
	if items[0].TitleIsManual || items[0].CategoryIsManual {
		t.Fatal("人工标记应为 false")
	}

	// 列表的 occurrence_count / merged_occurrence_count 与详情同源。
	allItems, _, _, _, err := svc.List(ctx, 1, qsvc.ListQuery{Sort: "last_discussed_at", PageSize: 10})
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	for _, item := range allItems {
		switch item.ID {
		case f.questions["q3"].ID:
			if item.OccurrenceCount != 2 || item.MergedOccurrenceCount != 1 {
				t.Fatalf("q3 列表片段计数不符: %+v", item)
			}
		case f.questions["q1"].ID:
			if item.OccurrenceCount != 1 || item.MergedOccurrenceCount != 0 {
				t.Fatalf("q1 列表片段计数不符: %+v", item)
			}
		}
	}

	// 目录含子目录：根 1 覆盖 1/100/101。
	byRoot := listAll(t, svc, qsvc.ListQuery{
		CategoryID: f.catRoot, IncludeChildren: true, Sort: "last_discussed_at", PageSize: 3,
	})
	if len(byRoot) != 4 {
		t.Fatalf("含子目录结果数=%d，期望 4", len(byRoot))
	}
	byRootOnly := listAll(t, svc, qsvc.ListQuery{
		CategoryID: f.catRoot, IncludeChildren: false, Sort: "last_discussed_at", PageSize: 3,
	})
	if len(byRootOnly) != 2 {
		t.Fatalf("不含子目录结果=%v", byRootOnly)
	}

	// 未分类、关键词、状态、会话、排序。
	if got := listAll(t, svc, qsvc.ListQuery{Uncategorized: true, PageSize: 10}); len(got) != 1 || got[0] != f.questions["q5"].ID {
		t.Fatalf("未分类过滤=%v", got)
	}
	if got := listAll(t, svc, qsvc.ListQuery{Query: "索引", PageSize: 10}); len(got) != 1 || got[0] != f.questions["q2"].ID {
		t.Fatalf("关键词过滤=%v", got)
	}
	if got := listAll(t, svc, qsvc.ListQuery{Query: "gorm 预加载", PageSize: 10}); len(got) != 1 || got[0] != f.questions["q3"].ID {
		t.Fatalf("keywords 命中失败=%v", got)
	}
	if got := listAll(t, svc, qsvc.ListQuery{DisplayStatus: "ready", PageSize: 10}); len(got) != 2 {
		t.Fatalf("ready 过滤=%v", got)
	}
	if got := listAll(t, svc, qsvc.ListQuery{DisplayStatus: "incomplete", PageSize: 10}); len(got) != 1 || got[0] != f.questions["q5"].ID {
		t.Fatalf("incomplete 过滤=%v", got)
	}
	convA := f.convA.ID
	if got := listAll(t, svc, qsvc.ListQuery{ConversationID: &convA, PageSize: 10}); len(got) != 3 {
		t.Fatalf("conversation_id 过滤=%v", got)
	}

	// sort=created_at：q5 最新（createdAt 最大）。
	byCreated := listAll(t, svc, qsvc.ListQuery{Sort: "created_at", PageSize: 2})
	if len(byCreated) != 5 || byCreated[0] != f.questions["q5"].ID {
		t.Fatalf("created_at 排序=%v", byCreated)
	}

	// 非法游标 10005。
	if _, _, _, _, err := svc.List(ctx, 1, qsvc.ListQuery{Cursor: "not-a-cursor", PageSize: 2}); !apperr.Is(err, apperr.CodeBadPagination) {
		t.Fatalf("非法游标错误码不符: %v", err)
	}

	// 目录不存在 30001。
	if _, _, _, _, err := svc.List(ctx, 1, qsvc.ListQuery{CategoryID: 999999, PageSize: 2}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("目录不存在错误码不符: %v", err)
	}
}

func TestDetail(t *testing.T) {
	f := seedFixture(t)
	svc := qsvc.NewService(testDB(t))
	ctx := context.Background()

	// 两条片段、一条已归并：讨论记录按 discussed_at DESC，can_detach 生效。
	q3 := f.questions["q3"]
	detail, err := svc.Detail(ctx, 1, q3.ID)
	if err != nil {
		t.Fatalf("详情失败: %v", err)
	}
	if detail.OccurrenceCount != 2 || detail.MergedOccurrenceCount != 1 {
		t.Fatalf("片段计数不符: total=%d merged=%d", detail.OccurrenceCount, detail.MergedOccurrenceCount)
	}
	if len(detail.Occurrences) != 2 || detail.OccurrencesHasMore {
		t.Fatalf("讨论记录条数不符: %d", len(detail.Occurrences))
	}
	if !detail.Occurrences[0].DiscussedAt.After(detail.Occurrences[1].DiscussedAt) {
		t.Fatalf("讨论记录未按时间倒序: %v", detail.Occurrences)
	}
	merged := detail.Occurrences[1]
	if merged.MergedAt == nil || merged.MergeScore == nil || *merged.MergeScore != 0.873 {
		t.Fatalf("merged_at/merge_score 缺失: %+v", merged)
	}
	if !merged.CanDetach {
		t.Fatal("merged 且总数>1 时 can_detach 应为 true")
	}
	if detail.Occurrences[0].CanDetach {
		t.Fatal("未归并片段 can_detach 应为 false")
	}
	if detail.Occurrences[0].Platform != "deepseek" || detail.Occurrences[0].ConversationTitle == "" ||
		detail.Occurrences[0].ConversationURL == "" {
		t.Fatalf("片段会话字段缺失: %+v", detail.Occurrences[0])
	}
	if detail.DisplayStatus != "needs_retry" || detail.TitleSource != "ai" {
		t.Fatalf("详情状态不符: %s/%s", detail.DisplayStatus, detail.TitleSource)
	}
	if len(detail.Categories) != 1 || detail.Categories[0].ID != f.catGrand ||
		!detail.Categories[0].IsPrimary || detail.Categories[0].Level != 3 ||
		detail.Categories[0].Source != "manual" {
		t.Fatalf("详情目录不符: %+v", detail.Categories)
	}
	if detail.Summary == nil || detail.Keywords[0] != "gorm" {
		t.Fatalf("摘要/关键词不符: %+v / %v", detail.Summary, detail.Keywords)
	}

	// 单片段问题：can_detach 必须为 false（唯一片段不给入口）。
	q1 := f.questions["q1"]
	d1, err := svc.Detail(ctx, 1, q1.ID)
	if err != nil {
		t.Fatalf("详情失败: %v", err)
	}
	if d1.OccurrenceCount != 1 || d1.Occurrences[0].CanDetach {
		t.Fatalf("唯一片段不应可移出: %+v", d1.Occurrences[0])
	}

	// 缺失问题 30001；跨用户同样 30001（用户隔离）。
	if _, err := svc.Detail(ctx, 1, 999999); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("缺失问题错误码不符: %v", err)
	}
	if _, err := svc.Detail(ctx, 2, q1.ID); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("跨用户读取错误码不符: %v", err)
	}
}

func TestCategoryTree(t *testing.T) {
	f := seedFixture(t)
	svc := catsvc.NewService(testDB(t))

	data, err := svc.Tree(context.Background(), 1, true)
	if err != nil {
		t.Fatalf("目录树失败: %v", err)
	}
	if len(data.Tree) != 9 {
		t.Fatalf("顶层目录数=%d，期望 8 业务 + 未分类", len(data.Tree))
	}
	last := data.Tree[len(data.Tree)-1]
	if !last.IsSystem || last.ID != f.uncat || data.UncategorizedID != f.uncat {
		t.Fatalf("未分类未固定末位: %+v uncat_id=%d", last, data.UncategorizedID)
	}
	for _, node := range data.Tree[:len(data.Tree)-1] {
		if node.IsSystem {
			t.Fatalf("系统目录出现在非末位: %+v", node)
		}
	}
	if last.QuestionCount != 1 || last.QuestionCountWithChildren != 1 {
		t.Fatalf("未分类计数不符: direct=%d withChildren=%d", last.QuestionCount, last.QuestionCountWithChildren)
	}

	root := findNode(t, data.Tree, f.catRoot)
	if root.QuestionCount != 2 || root.QuestionCountWithChildren != 4 {
		t.Fatalf("根 1 计数不符: direct=%d withChildren=%d", root.QuestionCount, root.QuestionCountWithChildren)
	}
	if root.DeleteImpact == nil || root.DeleteImpact.SubtreeCount != 2 || root.DeleteImpact.AffectedQuestionCount != 4 {
		t.Fatalf("删除影响不符: %+v", root.DeleteImpact)
	}
	child := findNode(t, root.Children, f.catChild)
	if child.QuestionCount != 1 || child.QuestionCountWithChildren != 2 || child.Level != 2 {
		t.Fatalf("2 级目录计数不符: %+v", child)
	}
	grand := findNode(t, child.Children, f.catGrand)
	if grand.QuestionCount != 1 || grand.Level != 3 || len(grand.Children) != 0 {
		t.Fatalf("3 级目录不符: %+v", grand)
	}

	// 层级 ≤3，整树去重问题数 = 问题总数 5。
	maxLevel := uint8(0)
	total := int64(0)
	var stack []dto.CategoryNode
	stack = append(stack, data.Tree...)
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.Level > maxLevel {
			maxLevel = n.Level
		}
		if n.ParentID == 0 {
			// 每个问题只挂 1 个目录，顶层 with_children 之和即问题总数。
			total += n.QuestionCountWithChildren
		}
		stack = append(stack, n.Children...)
	}
	if maxLevel > 3 {
		t.Fatalf("层级超过 3: %d", maxLevel)
	}
	if total != 5 {
		t.Fatalf("整树去重问题数=%d，期望 5", total)
	}

	// with_impact=false 不返回 delete_impact。
	plain, err := svc.Tree(context.Background(), 1, false)
	if err != nil {
		t.Fatalf("目录树失败: %v", err)
	}
	if findNode(t, plain.Tree, f.catRoot).DeleteImpact != nil {
		t.Fatal("with_impact=false 不应返回 delete_impact")
	}
}

func findNode(t *testing.T, nodes []dto.CategoryNode, id uint64) dto.CategoryNode {
	t.Helper()
	for _, node := range nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("目录 %d 不存在", id)
	return dto.CategoryNode{}
}
