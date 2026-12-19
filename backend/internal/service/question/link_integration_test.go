package question_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	qsvc "github.com/ai-conversation-lens/backend/internal/service/question"
)

func occurrencesOf(t *testing.T, gdb *gorm.DB, questionID uint64) []model.QuestionOccurrence {
	t.Helper()
	var rows []model.QuestionOccurrence
	if err := gdb.Where("question_id = ?", questionID).Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("查片段: %v", err)
	}
	return rows
}

func mergeLogsOf(t *testing.T, gdb *gorm.DB, occurrenceID uint64) []model.QuestionMergeLog {
	t.Helper()
	var rows []model.QuestionMergeLog
	if err := gdb.Where("occurrence_id = ?", occurrenceID).Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("查归并日志: %v", err)
	}
	return rows
}

func tableCounts(t *testing.T, gdb *gorm.DB) (messages, conversations int64) {
	t.Helper()
	if err := gdb.Model(&model.Message{}).Count(&messages).Error; err != nil {
		t.Fatalf("统计 messages: %v", err)
	}
	if err := gdb.Model(&model.Conversation{}).Count(&conversations).Error; err != nil {
		t.Fatalf("统计 conversations: %v", err)
	}
	return
}

func categoryLinks(t *testing.T, gdb *gorm.DB, questionID uint64) []model.QuestionCategory {
	t.Helper()
	var rows []model.QuestionCategory
	if err := gdb.Where("question_id = ?", questionID).Order("sort_order ASC, category_id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("查目录关联: %v", err)
	}
	return rows
}

func TestDetachCreatesQuestionAndLogs(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	ctx := context.Background()
	q3 := f.questions["q3"]
	occs := occurrencesOf(t, gdb, q3.ID)
	if len(occs) != 2 {
		t.Fatalf("q3 片段数=%d，期望 2", len(occs))
	}
	var merged model.QuestionOccurrence
	for _, o := range occs {
		if o.MergedAt != nil {
			merged = o
		}
	}
	if merged.ID == 0 {
		t.Fatal("fixture q3 缺少已归并片段")
	}
	msgBefore, convBefore := tableCounts(t, gdb)
	qBefore := len(questionIDs(t, gdb))
	origTitle, origSummary, origKeywords := q3.Title, *q3.Summary, q3.Keywords

	out, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{})
	if err != nil {
		t.Fatalf("A-22 Detach: %v", err)
	}
	if out.AlreadyDetached || out.FromQuestionDeleted || out.FromQuestionID != q3.ID ||
		out.OccurrenceID != merged.ID || out.NewQuestionID == 0 || out.NewQuestionID == q3.ID ||
		out.FromQuestionOccurrenceCount != 1 {
		t.Fatalf("A-22 响应不符: %+v", out)
	}
	if !out.Inherited.Title || !out.Inherited.Summary || out.Inherited.Categories != 1 {
		t.Fatalf("A-22 inherited 不符: %+v", out.Inherited)
	}
	if len(questionIDs(t, gdb)) != qBefore+1 {
		t.Fatal("A-22 应新建恰好 1 个问题")
	}

	// 新问题：严格继承标题/摘要/关键词/目录/来源标记，status=ready，计数=1，时间取片段首末消息。
	var newQ model.Question
	if err := gdb.Where("id = ?", out.NewQuestionID).Take(&newQ).Error; err != nil {
		t.Fatalf("读新问题: %v", err)
	}
	if newQ.Title != origTitle || newQ.TitleNorm != strings.ToLower(origTitle) || newQ.TitleSource != q3.TitleSource {
		t.Fatalf("新问题标题/来源未继承: %+v", newQ)
	}
	if newQ.Summary == nil || *newQ.Summary != origSummary || newQ.Keywords != origKeywords {
		t.Fatalf("新问题摘要/关键词未继承: %+v", newQ)
	}
	if newQ.Status != model.QuestionReady || newQ.OccurrenceCount != 1 || newQ.CategorySource != q3.CategorySource ||
		newQ.HasIncompleteOccurrence || newQ.PrimaryCategoryID == nil || *newQ.PrimaryCategoryID != f.catGrand {
		t.Fatalf("新问题状态/计数/主目录不符: %+v", newQ)
	}
	wantStart := time.Date(2026, 12, 1, 9, 2, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 12, 1, 9, 3, 0, 0, time.UTC)
	if newQ.FirstDiscussedAt == nil || !newQ.FirstDiscussedAt.Equal(wantStart) ||
		newQ.LastDiscussedAt == nil || !newQ.LastDiscussedAt.Equal(wantEnd) {
		t.Fatalf("新问题讨论时间不符: first=%v last=%v", newQ.FirstDiscussedAt, newQ.LastDiscussedAt)
	}
	links := categoryLinks(t, gdb, newQ.ID)
	if len(links) != 1 || links[0].CategoryID != f.catGrand || links[0].SortOrder != 1 || links[0].Source != model.CategoryManual {
		t.Fatalf("新问题目录关联未按原样复制: %+v", links)
	}

	// 片段：只改归属，merged_at=NULL，merge_score 保留，会话/seq/起止消息不变。
	var moved model.QuestionOccurrence
	if err := gdb.Where("id = ?", merged.ID).Take(&moved).Error; err != nil {
		t.Fatalf("读回片段: %v", err)
	}
	if moved.QuestionID != newQ.ID || moved.MergedAt != nil || moved.MergeScore == nil || *moved.MergeScore != 0.873 {
		t.Fatalf("片段归属/归并标记不符: %+v", moved)
	}
	if moved.ConversationID != merged.ConversationID || moved.StartSeqNo != merged.StartSeqNo ||
		moved.EndSeqNo != merged.EndSeqNo || moved.StartMessageID != merged.StartMessageID ||
		moved.EndMessageID != merged.EndMessageID || moved.AnswerMessageID == nil ||
		merged.AnswerMessageID == nil || *moved.AnswerMessageID != *merged.AnswerMessageID {
		t.Fatalf("片段 seq/消息归属被改动: before=%+v after=%+v", merged, moved)
	}

	// 原问题：计数-1，last_discussed_at 取剩余片段最大值，merged_occurrence_count 实时归零。
	var origAfter model.Question
	if err := gdb.Where("id = ?", q3.ID).Take(&origAfter).Error; err != nil {
		t.Fatalf("读回原问题: %v", err)
	}
	wantOrigLast := time.Date(2026, 12, 1, 9, 5, 0, 0, time.UTC)
	if origAfter.OccurrenceCount != 1 || origAfter.LastDiscussedAt == nil ||
		!origAfter.LastDiscussedAt.Equal(wantOrigLast) || origAfter.HasIncompleteOccurrence {
		t.Fatalf("原问题重算不符: %+v", origAfter)
	}
	detail, err := svc.Detail(ctx, 1, q3.ID)
	if err != nil {
		t.Fatalf("A-09 原问题详情: %v", err)
	}
	if detail.OccurrenceCount != 1 || detail.MergedOccurrenceCount != 0 || len(detail.Occurrences) != 1 {
		t.Fatalf("A-09 原问题计数未随移出更新: %+v", detail)
	}

	// 日志：1 条 detach、manual、from/to 正确、score=原归并分。
	logs := mergeLogsOf(t, gdb, merged.ID)
	if len(logs) != 1 || logs[0].Action != model.ActionDetach || logs[0].Actor != model.ActorManual ||
		logs[0].FromQuestionID != q3.ID || logs[0].ToQuestionID != newQ.ID ||
		logs[0].Score == nil || *logs[0].Score != 0.873 || logs[0].UserID != 1 {
		t.Fatalf("detach 日志不符: %+v", logs)
	}

	// 消息与会话零变更。
	msgAfter, convAfter := tableCounts(t, gdb)
	if msgAfter != msgBefore || convAfter != convBefore {
		t.Fatalf("原始数据被改动: messages %d→%d conversations %d→%d", msgBefore, msgAfter, convBefore, convAfter)
	}

	// 重复移出：200 + already_detached=true，不新建问题、不写第二条日志。
	qAfter := len(questionIDs(t, gdb))
	repeat, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{})
	if err != nil {
		t.Fatalf("A-22 重复移出: %v", err)
	}
	if !repeat.AlreadyDetached || repeat.NewQuestionID != newQ.ID || repeat.FromQuestionID != q3.ID ||
		repeat.OccurrenceID != merged.ID || repeat.FromQuestionOccurrenceCount != 1 ||
		repeat.Inherited.Title || repeat.Inherited.Summary || repeat.Inherited.Categories != 0 {
		t.Fatalf("A-22 幂等响应不符: %+v", repeat)
	}
	if len(questionIDs(t, gdb)) != qAfter {
		t.Fatal("重复移出不应新建问题")
	}
	if len(mergeLogsOf(t, gdb, merged.ID)) != 1 {
		t.Fatal("重复移出不应写第二条 detach 日志")
	}

	// 30016：片段从不是该问题的一部分（配错问题 id）。
	if _, err := svc.Detach(ctx, 1, f.questions["q1"].ID, merged.ID, dto.QuestionDetachRequest{}); !apperr.Is(err, apperr.CodeOccurrenceMismatch) {
		t.Fatalf("配错问题应返回 30016，实际 %v", err)
	}
	// 30001：问题不存在 / 片段不存在。
	if _, err := svc.Detach(ctx, 1, 99999999, merged.ID, dto.QuestionDetachRequest{}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("问题不存在应返回 30001，实际 %v", err)
	}
	if _, err := svc.Detach(ctx, 1, q3.ID, 99999999, dto.QuestionDetachRequest{}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("片段不存在应返回 30001，实际 %v", err)
	}
}

func TestDetachGuardsOverrideAndTitleDedupe(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	ctx := context.Background()
	q3 := f.questions["q3"]
	occs := occurrencesOf(t, gdb, q3.ID)
	var merged, unmerged model.QuestionOccurrence
	for _, o := range occs {
		if o.MergedAt != nil {
			merged = o
		} else {
			unmerged = o
		}
	}

	// 30017：merged_at IS NULL（原问题仍有 2 片段）。
	if _, err := svc.Detach(ctx, 1, q3.ID, unmerged.ID, dto.QuestionDetachRequest{}); !apperr.Is(err, apperr.CodeDetachNotNeeded) {
		t.Fatalf("未归并片段应返回 30017，实际 %v", err)
	}
	// 30017：唯一片段（即使已归并）不允许移出。
	var platform model.Platform
	if err := gdb.Where("code = ?", "deepseek").Take(&platform).Error; err != nil {
		t.Fatalf("取平台: %v", err)
	}
	convC := seedConversation(t, gdb, platform.ID, "b301-detach-single", "移出唯一片段", 2)
	single := seedQuestion(t, gdb, seedQ{
		title: "只含一个已归并片段的问题", keywords: "single", status: model.QuestionReady,
		lastAt: t2, createdAt: t1, categoryID: f.catRoot, source: model.CategoryAuto,
		occurrences: []seedOcc{{conv: convC, startSeq: 0, endSeq: 1, merged: true, mergeScore: 0.9}},
	})
	singleOccs := occurrencesOf(t, gdb, single.ID)
	if len(singleOccs) != 1 {
		t.Fatalf("单片段问题构造失败: %d", len(singleOccs))
	}
	if _, err := svc.Detach(ctx, 1, single.ID, singleOccs[0].ID, dto.QuestionDetachRequest{}); !apperr.Is(err, apperr.CodeDetachNotNeeded) {
		t.Fatalf("唯一片段应返回 30017，实际 %v", err)
	}

	// 自定义校验：>2 目录 30005；非法标题 10001；不存在的目录 30001；均不产生副作用。
	three := []uint64{f.catRoot, f.catChild, f.catGrand}
	if _, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{CategoryIDs: &three}); !apperr.Is(err, apperr.CodeTooManyCategories) {
		t.Fatalf("3 个目录应返回 30005，实际 %v", err)
	}
	emptyTitle := "   "
	if _, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{Title: &emptyTitle}); !apperr.Is(err, apperr.CodeInvalidParam) {
		t.Fatalf("空标题应返回 10001，实际 %v", err)
	}
	tooLong := strings.Repeat("长", 41)
	if _, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{Title: &tooLong}); !apperr.Is(err, apperr.CodeInvalidParam) {
		t.Fatalf("41 rune 标题应返回 10001，实际 %v", err)
	}
	missingCat := []uint64{99999999}
	if _, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{CategoryIDs: &missingCat}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("目录不存在应返回 30001，实际 %v", err)
	}
	if len(questionIDs(t, gdb)) != 6 {
		t.Fatal("校验失败不应新建问题")
	}
	if len(mergeLogsOf(t, gdb, merged.ID)) != 0 {
		t.Fatal("校验失败不应写日志")
	}

	// 重名处理：存在另一个同名问题时按 BR-5.6 追加限定词（不是“（移出）”）。
	dupTitle := q3.Title
	dupQ := &model.Question{
		UserID: 1, Title: dupTitle, TitleNorm: strings.ToLower(dupTitle), TitleSource: model.SourceAI,
		Summary: strPtr("另一个同名问题"), Keywords: "", Status: model.QuestionReady,
		CategorySource: model.CategoryNone, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := gdb.Create(dupQ).Error; err != nil {
		t.Fatalf("建同名校验问题: %v", err)
	}

	// 自定义标题 + 2 个目录覆盖生效。
	customTitle := "  自定义移出标题  "
	two := []uint64{f.catRoot, f.catChild}
	out, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{Title: &customTitle, CategoryIDs: &two})
	if err != nil {
		t.Fatalf("A-22 自定义覆盖: %v", err)
	}
	if out.Inherited.Title || !out.Inherited.Summary || out.Inherited.Categories != 0 {
		t.Fatalf("自定义覆盖 inherited 不符: %+v", out.Inherited)
	}
	var newQ model.Question
	if err := gdb.Where("id = ?", out.NewQuestionID).Take(&newQ).Error; err != nil {
		t.Fatalf("读新问题: %v", err)
	}
	if newQ.Title != "自定义移出标题" || newQ.TitleNorm != "自定义移出标题" || newQ.TitleSource != q3.TitleSource {
		t.Fatalf("自定义标题未生效或来源不符: %+v", newQ)
	}
	if newQ.Summary == nil || *newQ.Summary != *q3.Summary || newQ.Keywords != q3.Keywords {
		t.Fatalf("自定义标题时摘要/关键词仍应继承: %+v", newQ)
	}
	if newQ.PrimaryCategoryID == nil || *newQ.PrimaryCategoryID != f.catRoot || newQ.CategorySource != q3.CategorySource {
		t.Fatalf("自定义目录主目录/来源不符: %+v", newQ)
	}
	links := categoryLinks(t, gdb, newQ.ID)
	if len(links) != 2 || links[0].CategoryID != f.catRoot || links[0].SortOrder != 1 || links[0].Source != model.CategoryManual ||
		links[1].CategoryID != f.catChild || links[1].SortOrder != 2 || links[1].Source != model.CategoryManual {
		t.Fatalf("自定义目录关联不符: %+v", links)
	}
	// 原问题目录保持不变。
	origLinks := categoryLinks(t, gdb, q3.ID)
	if len(origLinks) != 1 || origLinks[0].CategoryID != f.catGrand {
		t.Fatalf("移出不应改动原问题目录: %+v", origLinks)
	}
}

func TestDetachInheritedTitleDedupesAgainstOtherQuestion(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	q3 := f.questions["q3"]
	occs := occurrencesOf(t, gdb, q3.ID)
	var merged model.QuestionOccurrence
	for _, o := range occs {
		if o.MergedAt != nil {
			merged = o
		}
	}
	now := time.Now().UTC()
	if err := gdb.Create(&model.Question{
		UserID: 1, Title: q3.Title, TitleNorm: strings.ToLower(q3.Title), TitleSource: model.SourceAI,
		Summary: strPtr("占位同名"), Keywords: "", Status: model.QuestionReady,
		CategorySource: model.CategoryNone, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("建同名问题: %v", err)
	}
	out, err := svc.Detach(context.Background(), 1, q3.ID, merged.ID, dto.QuestionDetachRequest{})
	if err != nil {
		t.Fatalf("A-22 重名移出: %v", err)
	}
	if !out.Inherited.Title {
		t.Fatal("未传 title 仍属继承，inherited.title 应为 true")
	}
	var newQ model.Question
	if err := gdb.Where("id = ?", out.NewQuestionID).Take(&newQ).Error; err != nil {
		t.Fatalf("读新问题: %v", err)
	}
	if newQ.Title == q3.Title {
		t.Fatalf("与同用户其他问题重名时仍原样写入重复标题: %q", newQ.Title)
	}
	if !strings.HasPrefix(newQ.Title, q3.Title) || !strings.Contains(newQ.Title, "（Gin 学习）") {
		t.Fatalf("重名限定词不符合 BR-5.6（应含会话标题简称）: %q", newQ.Title)
	}
	if strings.Contains(newQ.Title, "移出") {
		t.Fatalf("标题不应含“移出”无信息后缀: %q", newQ.Title)
	}
	if utf8.RuneCountInString(newQ.Title) > 40 {
		t.Fatalf("去重后标题超过 40 rune: %d", utf8.RuneCountInString(newQ.Title))
	}
	var sameNorm int64
	if err := gdb.Model(&model.Question{}).Where("user_id = 1 AND title_norm = ?", strings.ToLower(newQ.Title)).Count(&sameNorm).Error; err != nil || sameNorm != 1 {
		t.Fatalf("去重后标题应唯一: count=%d err=%v", sameNorm, err)
	}
}

func TestRelinkUndoDetachAndEmptyShell(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	ctx := context.Background()
	q3 := f.questions["q3"]
	origTitle, origSummary, origKeywords := q3.Title, *q3.Summary, q3.Keywords
	var merged model.QuestionOccurrence
	for _, o := range occurrencesOf(t, gdb, q3.ID) {
		if o.MergedAt != nil {
			merged = o
		}
	}

	detached, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{})
	if err != nil {
		t.Fatalf("A-22 移出: %v", err)
	}
	newID := detached.NewQuestionID
	// 把 detach 日志时间改到 10 分钟前：后端无 5 秒窗口，仍应可撤销。
	if err := gdb.Model(&model.QuestionMergeLog{}).
		Where("occurrence_id = ? AND action = ?", merged.ID, model.ActionDetach).
		UpdateColumn("created_at", time.Now().UTC().Add(-10*time.Minute)).Error; err != nil {
		t.Fatalf("回拨 detach 日志时间: %v", err)
	}
	msgBefore, convBefore := tableCounts(t, gdb)

	out, err := svc.Relink(ctx, 1, newID, merged.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q3.ID))})
	if err != nil {
		t.Fatalf("A-23 撤销移出: %v", err)
	}
	if out.AlreadyLinked || !out.SourceQuestionDeleted || out.OccurrenceID != merged.ID ||
		out.FromQuestionID != newID || out.ToQuestionID != q3.ID || out.TargetOccurrenceCount != 2 {
		t.Fatalf("A-23 撤销响应不符: %+v", out)
	}

	var moved model.QuestionOccurrence
	if err := gdb.Where("id = ?", merged.ID).Take(&moved).Error; err != nil {
		t.Fatalf("读回片段: %v", err)
	}
	if moved.QuestionID != q3.ID || moved.MergedAt == nil || moved.MergeScore != nil {
		t.Fatalf("relink 后片段应回原问题、merged_at 非空、merge_score=NULL: %+v", moved)
	}
	if moved.ConversationID != merged.ConversationID || moved.StartSeqNo != merged.StartSeqNo ||
		moved.EndSeqNo != merged.EndSeqNo || moved.StartMessageID != merged.StartMessageID ||
		moved.EndMessageID != merged.EndMessageID {
		t.Fatalf("relink 改动了 seq/消息/会话: before=%+v after=%+v", merged, moved)
	}

	// 空壳 N 已删；N 的目录关联已删。
	var nCount int64
	if err := gdb.Model(&model.Question{}).Where("id = ?", newID).Count(&nCount).Error; err != nil || nCount != 0 {
		t.Fatalf("空壳问题应删除: count=%d err=%v", nCount, err)
	}
	if links := categoryLinks(t, gdb, newID); len(links) != 0 {
		t.Fatalf("空壳的 question_categories 应删除: %+v", links)
	}

	// 原问题恢复 2 片段，标题/摘要/关键词/目录不变，最近讨论时间取两片段最大值。
	var orig model.Question
	if err := gdb.Where("id = ?", q3.ID).Take(&orig).Error; err != nil {
		t.Fatalf("读原问题: %v", err)
	}
	wantLast := time.Date(2026, 12, 1, 9, 5, 0, 0, time.UTC)
	if orig.OccurrenceCount != 2 || orig.LastDiscussedAt == nil || !orig.LastDiscussedAt.Equal(wantLast) {
		t.Fatalf("原问题计数/最近时间不符: %+v", orig)
	}
	if orig.Title != origTitle || orig.Summary == nil || *orig.Summary != origSummary || orig.Keywords != origKeywords ||
		orig.PrimaryCategoryID == nil || *orig.PrimaryCategoryID != f.catGrand || orig.CategorySource != model.CategoryManual {
		t.Fatalf("relink 不应改目标标题/摘要/目录: %+v", orig)
	}
	origLinks := categoryLinks(t, gdb, q3.ID)
	if len(origLinks) != 1 || origLinks[0].CategoryID != f.catGrand {
		t.Fatalf("目标目录关联不应变化: %+v", origLinks)
	}

	// 审计日志：detach 1 条 + relink 1 条（from=已删 N，to=q3，actor=manual，score=NULL）。
	logs := mergeLogsOf(t, gdb, merged.ID)
	if len(logs) != 2 {
		t.Fatalf("撤销后日志应恰有 2 条（detach+relink），实际 %d: %+v", len(logs), logs)
	}
	var relinkLog *model.QuestionMergeLog
	for i := range logs {
		if logs[i].Action == model.ActionRelink {
			relinkLog = &logs[i]
		}
	}
	if relinkLog == nil || relinkLog.Actor != model.ActorManual || relinkLog.FromQuestionID != newID ||
		relinkLog.ToQuestionID != q3.ID || relinkLog.Score != nil || relinkLog.UserID != 1 {
		t.Fatalf("relink 日志不符: %+v", relinkLog)
	}

	msgAfter, convAfter := tableCounts(t, gdb)
	if msgAfter != msgBefore || convAfter != convBefore {
		t.Fatalf("relink 改动了消息或会话: messages %d→%d conversations %d→%d", msgBefore, msgAfter, convBefore, convAfter)
	}

	// 再以已删 N 为源调用：30019 优先于幂等，不写新日志。
	if _, err := svc.Relink(ctx, 1, newID, merged.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q3.ID))}); !apperr.Is(err, apperr.CodeSourceQuestionGone) {
		t.Fatalf("源问题已删应返回 30019，实际 %v", err)
	}
	if len(mergeLogsOf(t, gdb, merged.ID)) != 2 {
		t.Fatal("30019 不应写新日志")
	}
}

func TestRelinkToOtherIdempotentAndErrors(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	ctx := context.Background()
	q3, q1, q2 := f.questions["q3"], f.questions["q1"], f.questions["q2"]
	var merged model.QuestionOccurrence
	var remaining model.QuestionOccurrence
	for _, o := range occurrencesOf(t, gdb, q3.ID) {
		if o.MergedAt != nil {
			merged = o
		} else {
			remaining = o
		}
	}

	// 目标元数据快照。
	q1Title, q1Summary, q1Primary, q1CatSource := q1.Title, *q1.Summary, *q1.PrimaryCategoryID, q1.CategorySource
	q1LinksBefore := categoryLinks(t, gdb, q1.ID)

	out, err := svc.Relink(ctx, 1, q3.ID, merged.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q1.ID))})
	if err != nil {
		t.Fatalf("A-23 并入其他问题: %v", err)
	}
	if out.AlreadyLinked || out.SourceQuestionDeleted || out.FromQuestionID != q3.ID ||
		out.ToQuestionID != q1.ID || out.TargetOccurrenceCount != 2 || out.OccurrenceID != merged.ID {
		t.Fatalf("A-23 正常响应不符: %+v", out)
	}
	var moved model.QuestionOccurrence
	if err := gdb.Where("id = ?", merged.ID).Take(&moved).Error; err != nil {
		t.Fatalf("读片段: %v", err)
	}
	if moved.QuestionID != q1.ID || moved.MergedAt == nil || moved.MergeScore != nil {
		t.Fatalf("relink 归属/标记不符: %+v", moved)
	}
	var src, tgt model.Question
	if err := gdb.Where("id = ?", q3.ID).Take(&src).Error; err != nil {
		t.Fatalf("读源问题: %v", err)
	}
	if err := gdb.Where("id = ?", q1.ID).Take(&tgt).Error; err != nil {
		t.Fatalf("读目标问题: %v", err)
	}
	if src.OccurrenceCount != 1 || src.LastDiscussedAt == nil ||
		!src.LastDiscussedAt.Equal(time.Date(2026, 12, 1, 9, 5, 0, 0, time.UTC)) {
		t.Fatalf("源问题计数/最近时间不符: %+v", src)
	}
	if tgt.OccurrenceCount != 2 || tgt.LastDiscussedAt == nil || !tgt.LastDiscussedAt.Equal(t5) {
		t.Fatalf("目标问题计数或 GREATEST 最近时间不符: %+v", tgt)
	}
	if tgt.Title != q1Title || tgt.Summary == nil || *tgt.Summary != q1Summary ||
		tgt.PrimaryCategoryID == nil || *tgt.PrimaryCategoryID != q1Primary || tgt.CategorySource != q1CatSource {
		t.Fatalf("目标标题/摘要/目录/来源被改动: %+v", tgt)
	}
	if tgt.HasIncompleteOccurrence {
		t.Fatal("目标 has_incomplete_occurrence 应重算为 false")
	}
	tgtLinks := categoryLinks(t, gdb, q1.ID)
	if len(tgtLinks) != len(q1LinksBefore) || tgtLinks[0].CategoryID != q1LinksBefore[0].CategoryID || tgtLinks[0].Source != q1LinksBefore[0].Source {
		t.Fatalf("目标 question_categories 不应变化或追加源目录: before=%+v after=%+v", q1LinksBefore, tgtLinks)
	}
	logs := mergeLogsOf(t, gdb, merged.ID)
	if len(logs) != 1 || logs[0].Action != model.ActionRelink || logs[0].Actor != model.ActorManual ||
		logs[0].FromQuestionID != q3.ID || logs[0].ToQuestionID != q1.ID || logs[0].Score != nil {
		t.Fatalf("relink 日志不符: %+v", logs)
	}

	// 重复同一请求：200 already_linked=true，不写第二条日志、计数不变。
	dup, err := svc.Relink(ctx, 1, q3.ID, merged.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q1.ID))})
	if err != nil {
		t.Fatalf("A-23 幂等重试: %v", err)
	}
	if !dup.AlreadyLinked || dup.SourceQuestionDeleted || dup.TargetOccurrenceCount != 2 ||
		dup.FromQuestionID != q3.ID || dup.ToQuestionID != q1.ID {
		t.Fatalf("A-23 幂等响应不符: %+v", dup)
	}
	if len(mergeLogsOf(t, gdb, merged.ID)) != 1 {
		t.Fatal("幂等命中不应写第二条 relink 日志")
	}
	if err := gdb.Where("id = ?", q1.ID).Take(&tgt).Error; err != nil || tgt.OccurrenceCount != 2 {
		t.Fatalf("幂等命中后目标计数被改动: count=%d err=%v", tgt.OccurrenceCount, err)
	}

	// target == 当前归属（片段本就在 q3）：200 already_linked=true，不写日志、不改计数。
	same, err := svc.Relink(ctx, 1, q3.ID, remaining.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q3.ID))})
	if err != nil {
		t.Fatalf("A-23 target==当前归属: %v", err)
	}
	if !same.AlreadyLinked || same.SourceQuestionDeleted || same.TargetOccurrenceCount != 1 ||
		same.FromQuestionID != q3.ID || same.ToQuestionID != q3.ID {
		t.Fatalf("A-23 target==当前归属响应不符: %+v", same)
	}
	if len(mergeLogsOf(t, gdb, remaining.ID)) != 0 {
		t.Fatal("already_linked 不应写日志")
	}

	// 30016：片段不属于路径源问题（且不在目标）。
	if _, err := svc.Relink(ctx, 1, q1.ID, remaining.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q2.ID))}); !apperr.Is(err, apperr.CodeOccurrenceMismatch) {
		t.Fatalf("片段不属于源问题应返回 30016，实际 %v", err)
	}
	// 30001：目标不存在且无历史归属。
	if _, err := svc.Relink(ctx, 1, q3.ID, remaining.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(99999999)}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("目标不存在应返回 30001，实际 %v", err)
	}
	// 10001：target_question_id 缺失/非正整数。
	for _, req := range []dto.QuestionRelinkRequest{{}, {TargetQuestionID: i64ptr(0)}, {TargetQuestionID: i64ptr(-5)}} {
		if _, err := svc.Relink(ctx, 1, q3.ID, remaining.ID, req); !apperr.Is(err, apperr.CodeInvalidParam) {
			t.Fatalf("非法 target_question_id 应返回 10001，实际 %v", err)
		}
	}
	// 30001：片段不存在。
	if _, err := svc.Relink(ctx, 1, q3.ID, 99999999, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q1.ID))}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("片段不存在应返回 30001，实际 %v", err)
	}
	// 以上失败均不应改动归属与日志。
	var afterFail model.QuestionOccurrence
	if err := gdb.Where("id = ?", remaining.ID).Take(&afterFail).Error; err != nil || afterFail.QuestionID != q3.ID {
		t.Fatalf("失败请求改动了片段归属: %+v err=%v", afterFail, err)
	}
}

func TestRelinkTargetHistoryAndSourceEmptyShell(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	ctx := context.Background()
	q3, q1, q2 := f.questions["q3"], f.questions["q1"], f.questions["q2"]

	// 场景 1：撤销目标（原问题 A）已删 + 有 detach 日志 → 30019，而非 30001。
	var merged model.QuestionOccurrence
	for _, o := range occurrencesOf(t, gdb, q3.ID) {
		if o.MergedAt != nil {
			merged = o
		}
	}
	detached, err := svc.Detach(ctx, 1, q3.ID, merged.ID, dto.QuestionDetachRequest{})
	if err != nil {
		t.Fatalf("A-22 移出: %v", err)
	}
	newID := detached.NewQuestionID
	if _, err := svc.Delete(ctx, 1, q3.ID); err != nil {
		t.Fatalf("A-11 删除原问题: %v", err)
	}
	// A-11 只删自环日志，from=q3/to=N 的 detach 日志保留作审计。
	if _, err := svc.Relink(ctx, 1, newID, merged.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q3.ID))}); !apperr.Is(err, apperr.CodeSourceQuestionGone) {
		t.Fatalf("撤销目标已删且有历史日志应返回 30019，实际 %v", err)
	}
	var stayed model.QuestionOccurrence
	if err := gdb.Where("id = ?", merged.ID).Take(&stayed).Error; err != nil || stayed.QuestionID != newID {
		t.Fatalf("30019 不应改动片段归属: %+v err=%v", stayed, err)
	}
	if got := mergeLogsOf(t, gdb, merged.ID); len(got) != 1 || got[0].Action != model.ActionDetach {
		t.Fatalf("30019 不应写新日志: %+v", got)
	}

	// 场景 2：源问题只有 1 个片段，relink 到 q1 → 删空壳及 question_categories，保留 relink 日志。
	var q2Occ model.QuestionOccurrence
	if err := gdb.Where("question_id = ?", q2.ID).Take(&q2Occ).Error; err != nil {
		t.Fatalf("取 q2 片段: %v", err)
	}
	if links := categoryLinks(t, gdb, q2.ID); len(links) != 1 {
		t.Fatalf("q2 初始目录关联应 1 条: %+v", links)
	}
	out, err := svc.Relink(ctx, 1, q2.ID, q2Occ.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q1.ID))})
	if err != nil {
		t.Fatalf("A-23 源移空: %v", err)
	}
	if out.AlreadyLinked || !out.SourceQuestionDeleted || out.FromQuestionID != q2.ID ||
		out.ToQuestionID != q1.ID || out.TargetOccurrenceCount != 2 {
		t.Fatalf("A-23 源移空响应不符: %+v", out)
	}
	var q2Count, q2Links int64
	if err := gdb.Model(&model.Question{}).Where("id = ?", q2.ID).Count(&q2Count).Error; err != nil || q2Count != 0 {
		t.Fatalf("源问题空壳应删除: count=%d err=%v", q2Count, err)
	}
	if err := gdb.Model(&model.QuestionCategory{}).Where("question_id = ?", q2.ID).Count(&q2Links).Error; err != nil || q2Links != 0 {
		t.Fatalf("源问题 question_categories 应删除: count=%d err=%v", q2Links, err)
	}
	logs := mergeLogsOf(t, gdb, q2Occ.ID)
	if len(logs) != 1 || logs[0].Action != model.ActionRelink || logs[0].Actor != model.ActorManual ||
		logs[0].FromQuestionID != q2.ID || logs[0].ToQuestionID != q1.ID || logs[0].Score != nil {
		t.Fatalf("空壳删除后 relink 日志应保留: %+v", logs)
	}

	// 对已删源 q2 再调用一次，即使片段现在已在 q1，也优先 30019（不返回 already_linked）。
	if _, err := svc.Relink(ctx, 1, q2.ID, q2Occ.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q1.ID))}); !apperr.Is(err, apperr.CodeSourceQuestionGone) {
		t.Fatalf("已删源再次调用应返回 30019，实际 %v", err)
	}
	if got := mergeLogsOf(t, gdb, q2Occ.ID); len(got) != 1 {
		t.Fatalf("已删源 30019 不应写新日志: %+v", got)
	}
	var q1After model.Question
	if err := gdb.Where("id = ?", q1.ID).Take(&q1After).Error; err != nil || q1After.OccurrenceCount != 2 {
		t.Fatalf("目标计数不符: %+v err=%v", q1After, err)
	}
}

func TestDetachConcurrentSameOccurrence(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	q3 := f.questions["q3"]
	var merged model.QuestionOccurrence
	for _, o := range occurrencesOf(t, gdb, q3.ID) {
		if o.MergedAt != nil {
			merged = o
		}
	}

	type result struct {
		data *dto.QuestionDetachData
		err  error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := svc.Detach(context.Background(), 1, q3.ID, merged.ID, dto.QuestionDetachRequest{})
			results <- result{d, err}
		}()
	}
	wg.Wait()
	close(results)

	var created, idempotent int
	var newID uint64
	for r := range results {
		if r.err != nil {
			t.Fatalf("并发 detach 失败: %v", r.err)
		}
		if r.data.OccurrenceID != merged.ID || r.data.FromQuestionID != q3.ID || r.data.FromQuestionOccurrenceCount != 1 {
			t.Fatalf("并发 detach 响应不符: %+v", r.data)
		}
		if r.data.AlreadyDetached {
			idempotent++
		} else {
			created++
			newID = r.data.NewQuestionID
		}
	}
	if created != 1 || idempotent != 1 || newID == 0 {
		t.Fatalf("并发 detach 应恰有一次建新问题、一次幂等命中，实际 created=%d idempotent=%d", created, idempotent)
	}
	var newCount int64
	if err := gdb.Model(&model.Question{}).Where("user_id = ?", 1).Count(&newCount).Error; err != nil || newCount != 6 {
		t.Fatalf("并发 detach 后问题总数=%d，期望 6（err=%v）", newCount, err)
	}
	logs := mergeLogsOf(t, gdb, merged.ID)
	if len(logs) != 1 || logs[0].Action != model.ActionDetach || logs[0].ToQuestionID != newID {
		t.Fatalf("并发 detach 应恰有 1 条 detach 日志: %+v", logs)
	}
	var orig model.Question
	if err := gdb.Where("id = ?", q3.ID).Take(&orig).Error; err != nil || orig.OccurrenceCount != 1 {
		t.Fatalf("并发 detach 后原问题计数=%d，期望 1（err=%v）", orig.OccurrenceCount, err)
	}
}

func TestRelinkConcurrentSameTarget(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	q3, q1 := f.questions["q3"], f.questions["q1"]
	var merged model.QuestionOccurrence
	for _, o := range occurrencesOf(t, gdb, q3.ID) {
		if o.MergedAt != nil {
			merged = o
		}
	}

	type result struct {
		data *dto.QuestionRelinkData
		err  error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := svc.Relink(context.Background(), 1, q3.ID, merged.ID, dto.QuestionRelinkRequest{TargetQuestionID: i64ptr(int64(q1.ID))})
			results <- result{d, err}
		}()
	}
	wg.Wait()
	close(results)

	var first, second int
	for r := range results {
		if r.err != nil {
			t.Fatalf("并发 relink 失败: %v", r.err)
		}
		if r.data.OccurrenceID != merged.ID || r.data.FromQuestionID != q3.ID || r.data.ToQuestionID != q1.ID ||
			r.data.TargetOccurrenceCount != 2 || r.data.SourceQuestionDeleted {
			t.Fatalf("并发 relink 响应不符: %+v", r.data)
		}
		if r.data.AlreadyLinked {
			second++
		} else {
			first++
		}
	}
	if first != 1 || second != 1 {
		t.Fatalf("并发 relink 应恰有一次 false、一次 true，实际 false=%d true=%d", first, second)
	}
	var tgt model.Question
	if err := gdb.Where("id = ?", q1.ID).Take(&tgt).Error; err != nil || tgt.OccurrenceCount != 2 {
		t.Fatalf("并发 relink 后目标计数=%d，期望 2（err=%v）", tgt.OccurrenceCount, err)
	}
	logs := mergeLogsOf(t, gdb, merged.ID)
	if len(logs) != 1 || logs[0].Action != model.ActionRelink {
		t.Fatalf("并发 relink 应恰有 1 条 relink 日志: %+v", logs)
	}
	var occ model.QuestionOccurrence
	if err := gdb.Where("id = ?", merged.ID).Take(&occ).Error; err != nil || occ.QuestionID != q1.ID {
		t.Fatalf("并发 relink 后片段归属不符: %+v err=%v", occ, err)
	}
}

func questionIDs(t *testing.T, gdb *gorm.DB) []uint64 {
	t.Helper()
	var ids []uint64
	if err := gdb.Model(&model.Question{}).Where("user_id = ?", 1).Order("id ASC").Pluck("id", &ids).Error; err != nil {
		t.Fatalf("查问题 id: %v", err)
	}
	return ids
}

func i64ptr(v int64) *int64 { return &v }
