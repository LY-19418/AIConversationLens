package question_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catsvc "github.com/ai-conversation-lens/backend/internal/service/category"
	qsvc "github.com/ai-conversation-lens/backend/internal/service/question"
)

func strp(s string) *string { return &s }

func u64p(v uint64) *uint64 { return &v }

func iptr(v int) *int { return &v }

func TestUpdateQuestionTitleAndCategories(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	ctx := context.Background()
	q1 := f.questions["q1"]

	// 人工标题 1~40 rune，写入 manual。
	data, details, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{Title: strp("  锁  ")})
	if err != nil {
		t.Fatalf("改标题失败: %v", err)
	}
	if len(details) != 0 {
		t.Fatalf("不重名不应有提示: %+v", details)
	}
	if data.Title != "锁" || data.TitleSource != "manual" {
		t.Fatalf("标题结果不符: %+v", data)
	}
	detail, err := svc.Detail(ctx, 1, q1.ID)
	if err != nil {
		t.Fatalf("详情失败: %v", err)
	}
	if detail.Title != "锁" || detail.TitleSource != "manual" {
		t.Fatalf("A-09 未反映人工标题: %+v", detail)
	}
	if !strings.EqualFold(detail.Title, "锁") {
		t.Fatalf("title 不一致: %q", detail.Title)
	}

	// 40 rune 通过，41 rune、纯数字、换行、空白拒绝。
	forty := strings.Repeat("长", 40)
	if _, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{Title: &forty}); err != nil {
		t.Fatalf("40 rune 应通过: %v", err)
	}
	fortyOne := strings.Repeat("长", 41)
	for _, bad := range []string{fortyOne, "12345", "a\nb", "   "} {
		raw := bad
		if _, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{Title: &raw}); !apperr.Is(err, apperr.CodeInvalidParam) {
			t.Fatalf("非法标题 %q 错误码不符: %v", bad, err)
		}
	}

	// 分类：两个目录，第 1 个为主目录，sort_order=1/2。
	two := []uint64{f.catChild, f.catGrand}
	upd, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{CategoryIDs: &two})
	if err != nil {
		t.Fatalf("改分类失败: %v", err)
	}
	if upd.CategorySource != "manual" || len(upd.Categories) != 2 {
		t.Fatalf("分类结果不符: %+v", upd)
	}
	if upd.Categories[0].ID != f.catChild || !upd.Categories[0].IsPrimary ||
		upd.Categories[1].ID != f.catGrand || upd.Categories[1].IsPrimary {
		t.Fatalf("主目录/顺序不符: %+v", upd.Categories)
	}
	var links []model.QuestionCategory
	if err := gdb.Where("question_id = ?", q1.ID).Order("sort_order ASC").Find(&links).Error; err != nil {
		t.Fatalf("读关联: %v", err)
	}
	if len(links) != 2 || links[0].SortOrder != 1 || links[1].SortOrder != 2 || links[0].Source != model.CategoryManual {
		t.Fatalf("关联行不符: %+v", links)
	}
	// 同值重复 PATCH 幂等：仍是 2 条关联，不产生重复。
	if _, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{CategoryIDs: &two}); err != nil {
		t.Fatalf("同值重复改分类失败: %v", err)
	}
	if n := countLinks(t, gdb, q1.ID); n != 2 {
		t.Fatalf("同值重复后关联数=%d，期望 2", n)
	}

	// 3 个目录 → 30005，关联不变。
	three := []uint64{1, 2, 3}
	if _, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{CategoryIDs: &three}); !apperr.Is(err, apperr.CodeTooManyCategories) {
		t.Fatalf("3 个目录错误码不符: %v", err)
	}
	if n := countLinks(t, gdb, q1.ID); n != 2 {
		t.Fatalf("30005 后关联被改动: %d", n)
	}

	// 不存在的目录 → 30001。
	missing := []uint64{999999}
	if _, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{CategoryIDs: &missing}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("缺失目录错误码不符: %v", err)
	}

	// 清空 → 未分类，仍标记人工。
	empty := []uint64{}
	cleared, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{CategoryIDs: &empty})
	if err != nil {
		t.Fatalf("清空分类失败: %v", err)
	}
	if cleared.CategorySource != "manual" || len(cleared.Categories) != 1 || cleared.Categories[0].ID != f.uncat {
		t.Fatalf("清空后应挂未分类: %+v", cleared)
	}

	// 乐观锁：过期时间 → 30002；最新时间 → 通过。
	stale := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	if _, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{
		Title: strp("另一个标题"), ExpectedUpdatedAt: &stale,
	}); !apperr.Is(err, apperr.CodeConflict) {
		t.Fatalf("乐观锁错误码不符: %v", err)
	}
	cur, err := svc.Detail(ctx, 1, q1.ID)
	if err != nil {
		t.Fatalf("详情失败: %v", err)
	}
	okAt := cur.UpdatedAt.UTC().Format(time.RFC3339Nano)
	if _, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{
		Title: strp("乐观锁通过"), ExpectedUpdatedAt: &okAt,
	}); err != nil {
		t.Fatalf("乐观锁通过失败: %v", err)
	}

	// 两字段都不传 → 10001；跨用户/不存在 → 30001。
	if _, _, err := svc.Update(ctx, 1, q1.ID, dto.QuestionUpdateRequest{}); !apperr.Is(err, apperr.CodeInvalidParam) {
		t.Fatalf("空更新错误码不符: %v", err)
	}
	if _, _, err := svc.Update(ctx, 2, q1.ID, dto.QuestionUpdateRequest{Title: strp("越权")}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("跨用户错误码不符: %v", err)
	}
	if _, _, err := svc.Update(ctx, 1, 999999, dto.QuestionUpdateRequest{Title: strp("不存在")}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("缺失问题错误码不符: %v", err)
	}

	// 重名不报错，只在 details 提示。
	q2 := f.questions["q2"]
	if _, _, err := svc.Update(ctx, 1, q2.ID, dto.QuestionUpdateRequest{Title: strp("编程开发")}); err != nil {
		t.Fatalf("重名标题应成功: %v", err)
	}
	cur, _ = svc.Detail(ctx, 1, q1.ID)
	same := cur.Title
	_, hint, err := svc.Update(ctx, 1, q2.ID, dto.QuestionUpdateRequest{Title: &same})
	if err != nil {
		t.Fatalf("重名标题应成功: %v", err)
	}
	if len(hint) != 1 || hint[0].Field != "title" {
		t.Fatalf("重名提示缺失: %+v", hint)
	}
}

func TestDeleteQuestion(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	ctx := context.Background()

	beforeMessages := countRows(t, gdb, "messages")
	beforeConvs := countRows(t, gdb, "conversations")
	q3 := f.questions["q3"]
	// 先把 q3 挂到根目录，便于核对计数回算。
	one := []uint64{f.catRoot}
	if _, _, err := svc.Update(ctx, 1, q3.ID, dto.QuestionUpdateRequest{CategoryIDs: &one}); err != nil {
		t.Fatalf("准备分类失败: %v", err)
	}

	data, err := svc.Delete(ctx, 1, q3.ID)
	if err != nil {
		t.Fatalf("删除问题失败: %v", err)
	}
	if data.DeletedOccurrences != 2 {
		t.Fatalf("deleted_occurrences=%d，期望 2", data.DeletedOccurrences)
	}
	if countLinks(t, gdb, q3.ID) != 0 || countOccurrences(t, gdb, q3.ID) != 0 {
		t.Fatal("问题关联或片段未清零")
	}
	var n int64
	gdb.Model(&model.Question{}).Where("id = ?", q3.ID).Count(&n)
	if n != 0 {
		t.Fatal("问题行未删除")
	}
	if countRows(t, gdb, "messages") != beforeMessages || countRows(t, gdb, "conversations") != beforeConvs {
		t.Fatal("删除问题不应影响 messages/conversations")
	}
	if _, err := svc.Delete(ctx, 1, q3.ID); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("重复删除错误码不符: %v", err)
	}
	if _, err := svc.Delete(ctx, 1, f.questions["q1"].ID); err != nil {
		t.Fatalf("删除另一个问题失败: %v", err)
	}
	if countOccurrences(t, gdb, f.questions["q2"].ID) != 1 {
		t.Fatal("其他问题片段被误删")
	}
	// 目录计数与关联表同源。
	var cat model.Category
	gdb.Where("id = ?", f.catRoot).Take(&cat)
	var direct int64
	gdb.Table("question_categories").Where("category_id = ?", f.catRoot).Distinct("question_id").Count(&direct)
	if int64(cat.QuestionCount) != direct {
		t.Fatalf("目录计数漂移: 列=%d 实算=%d", cat.QuestionCount, direct)
	}
}

func TestResplit(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := qsvc.NewService(gdb)
	ctx := context.Background()

	// q1 人工标题、q3 人工分类，二者都应保留；q5 完全是自动值，应被删除。
	if _, _, err := svc.Update(ctx, 1, f.questions["q1"].ID, dto.QuestionUpdateRequest{Title: strp("人工保留标题")}); err != nil {
		t.Fatalf("准备人工标题失败: %v", err)
	}
	q3 := f.questions["q3"]
	data, err := svc.Resplit(ctx, 1, q3.ID)
	if err != nil {
		t.Fatalf("重新拆分失败: %v", err)
	}
	if data.Job.JobType != "resplit" || data.Job.Status != "queued" ||
		data.Job.FromSeqNo != 0 || data.Job.ToSeqNo != f.convA.MaxSeqNo {
		t.Fatalf("任务字段不符: %+v", data.Job)
	}
	if data.Idempotent {
		t.Fatal("首次调用不应标记 idempotent")
	}
	if data.RemovedQuestions != 1 || data.KeptQuestions != 2 {
		t.Fatalf("removed/kept=%d/%d，期望 1/2", data.RemovedQuestions, data.KeptQuestions)
	}
	if _, err := svc.Detail(ctx, 1, f.questions["q5"].ID); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatal("自动值问题应被删除")
	}
	if _, err := svc.Detail(ctx, 1, f.questions["q1"].ID); err != nil {
		t.Fatalf("人工标题问题应保留: %v", err)
	}
	if _, err := svc.Detail(ctx, 1, q3.ID); err != nil {
		t.Fatalf("人工分类问题应保留: %v", err)
	}
	var conv model.Conversation
	gdb.Where("id = ?", f.convA.ID).Take(&conv)
	if conv.SplitState != model.SplitQueued {
		t.Fatalf("会话 split_state=%s，期望 queued", conv.SplitState)
	}

	// 第二次：同 job，idempotent=true，不新增任务行。
	var jobsBefore int64
	gdb.Model(&model.SplitJob{}).Where("conversation_id = ? AND job_type = ?", f.convA.ID, model.JobResplit).Count(&jobsBefore)
	again, err := svc.Resplit(ctx, 1, f.questions["q1"].ID)
	if err != nil {
		t.Fatalf("幂等调用失败: %v", err)
	}
	if !again.Idempotent || again.Job.ID != data.Job.ID {
		t.Fatalf("幂等调用不符: idempotent=%v job=%d/%d", again.Idempotent, again.Job.ID, data.Job.ID)
	}
	var jobsAfter int64
	gdb.Model(&model.SplitJob{}).Where("conversation_id = ? AND job_type = ?", f.convA.ID, model.JobResplit).Count(&jobsAfter)
	if jobsBefore != jobsAfter {
		t.Fatalf("任务行数变化: %d -> %d", jobsBefore, jobsAfter)
	}

	// 终态后再次调用：复用同一行重置为 queued，仍不新增任务。
	if err := gdb.Model(&model.SplitJob{}).Where("id = ?", data.Job.ID).Updates(map[string]any{
		"status": model.JobSucceeded, "attempt": 2,
	}).Error; err != nil {
		t.Fatalf("模拟终态失败: %v", err)
	}
	third, err := svc.Resplit(ctx, 1, f.questions["q1"].ID)
	if err != nil {
		t.Fatalf("终态后重拆失败: %v", err)
	}
	if third.Idempotent || third.Job.ID != data.Job.ID || third.Job.Status != "queued" || third.Job.Attempt != 0 {
		t.Fatalf("终态后重置不符: %+v", third.Job)
	}
	var jobsFinal int64
	gdb.Model(&model.SplitJob{}).Where("conversation_id = ? AND job_type = ?", f.convA.ID, model.JobResplit).Count(&jobsFinal)
	if jobsFinal != jobsBefore {
		t.Fatalf("重置路径新增了任务行: %d -> %d", jobsBefore, jobsFinal)
	}

	// 会话已删 → 30008；无片段 → 30013；不存在/跨用户 → 30001。
	convGone := seedConversation(t, gdb, platformID(t, gdb), "b203-gone", "将被删除", 2)
	goneQ := seedQuestionIn(t, gdb, convGone, "会话将删除的问题", []uint64{f.catRoot}, 0)
	if err := gdb.Exec("DELETE FROM conversations WHERE id = ?", convGone.ID).Error; err != nil {
		t.Fatalf("删除会话失败: %v", err)
	}
	if _, err := svc.Resplit(ctx, 1, goneQ.ID); !apperr.Is(err, apperr.CodeConversationGone) {
		t.Fatalf("会话已删错误码不符: %v", err)
	}

	emptyQ := seedQuestionIn(t, gdb, nil, "没有片段的问题", []uint64{f.catRoot}, 0)
	if _, err := svc.Resplit(ctx, 1, emptyQ.ID); !apperr.Is(err, apperr.CodeJobNotRetryable) {
		t.Fatalf("无片段错误码不符: %v", err)
	}
	if _, err := svc.Resplit(ctx, 1, 999999); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("缺失问题错误码不符: %v", err)
	}
	if _, err := svc.Resplit(ctx, 2, f.questions["q1"].ID); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("跨用户错误码不符: %v", err)
	}
}

func TestCreateCategory(t *testing.T) {
	seedFixture(t)
	gdb := testDB(t)
	svc := catsvc.NewService(gdb)
	ctx := context.Background()

	root, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "测试目录"})
	if err != nil {
		t.Fatalf("建根目录失败: %v", err)
	}
	if root.Level != 1 || root.Path != fmt.Sprintf("/%d/", root.ID) || root.Source != "manual" || root.IsSystem {
		t.Fatalf("根目录字段不符: %+v", root)
	}
	child, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "子目录", ParentID: u64p(root.ID)})
	if err != nil {
		t.Fatalf("建 2 级失败: %v", err)
	}
	if child.Level != 2 || child.Path != fmt.Sprintf("/%d/%d/", root.ID, child.ID) {
		t.Fatalf("2 级目录字段不符: %+v", child)
	}
	grand, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "三级目录", ParentID: u64p(child.ID)})
	if err != nil {
		t.Fatalf("建 3 级失败: %v", err)
	}
	if grand.Level != 3 {
		t.Fatalf("3 级目录 level=%d", grand.Level)
	}
	if _, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "四级目录", ParentID: u64p(grand.ID)}); !apperr.Is(err, apperr.CodeCategoryDepth) {
		t.Fatalf("4 级错误码不符: %v", err)
	}

	// 同级重名 30006；不同父可同名。
	if _, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "子目录", ParentID: u64p(root.ID)}); !apperr.Is(err, apperr.CodeDuplicateCategory) {
		t.Fatalf("同级重名错误码不符: %v", err)
	}
	if _, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "子目录"}); err != nil {
		t.Fatalf("不同父同名应允许: %v", err)
	}
	// 系统目录名全局保留。
	if _, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "未分类"}); !apperr.Is(err, apperr.CodeDuplicateCategory) {
		t.Fatalf("未分类重名错误码不符: %v", err)
	}

	// 命名规则：1、13 字符、含斜杠、含标点。
	for _, bad := range []string{"A", strings.Repeat("长", 13), "a/b", "a，b", "a.b"} {
		if _, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: bad}); !apperr.Is(err, apperr.CodeInvalidParam) {
			t.Fatalf("非法目录名 %q 错误码不符: %v", bad, err)
		}
	}

	// 父目录不存在 / 跨用户 → 30001。
	if _, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "孤儿目录", ParentID: u64p(999999)}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("父目录不存在错误码不符: %v", err)
	}
	if _, err := svc.Create(ctx, 2, dto.CategoryCreateRequest{Name: "越权目录", ParentID: u64p(root.ID)}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("跨用户父目录错误码不符: %v", err)
	}

	// 追加到同级末尾：新根目录 sort_order 大于种子 7。
	other, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "另一个目录"})
	if err != nil {
		t.Fatalf("建第二个根目录失败: %v", err)
	}
	if other.SortOrder <= 7 {
		t.Fatalf("新目录未追加到末尾: sort_order=%d", other.SortOrder)
	}
}

func TestUpdateCategory(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := catsvc.NewService(gdb)
	ctx := context.Background()

	rootA, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "甲目录"})
	if err != nil {
		t.Fatalf("建甲失败: %v", err)
	}
	childA, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "甲子目录", ParentID: u64p(rootA.ID)})
	if err != nil {
		t.Fatalf("建甲子失败: %v", err)
	}
	grandA, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "甲三级", ParentID: u64p(childA.ID)})
	if err != nil {
		t.Fatalf("建甲三级失败: %v", err)
	}
	rootB, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "乙目录"})
	if err != nil {
		t.Fatalf("建乙失败: %v", err)
	}

	// 改名：name_norm 更新，path 不变。
	renamed, err := svc.Update(ctx, 1, childA.ID, dto.CategoryUpdateRequest{Name: strp("甲子改名")})
	if err != nil {
		t.Fatalf("改名失败: %v", err)
	}
	if renamed.Name != "甲子改名" || renamed.Path != childA.Path {
		t.Fatalf("改名结果不符: %+v", renamed)
	}
	var row model.Category
	gdb.Where("id = ?", childA.ID).Take(&row)
	if row.NameNorm != "甲子改名" {
		t.Fatalf("name_norm 未更新: %q", row.NameNorm)
	}

	// 深度超限：把含 1 层子树的 2 级目录挂到另一个 2 级目录下（3+1>3）。
	childB, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "乙子目录", ParentID: u64p(rootB.ID)})
	if err != nil {
		t.Fatalf("建乙子失败: %v", err)
	}
	if _, err := svc.Update(ctx, 1, childA.ID, dto.CategoryUpdateRequest{ParentID: u64p(childB.ID)}); !apperr.Is(err, apperr.CodeCategoryDepth) {
		t.Fatalf("深度超限错误码不符: %v", err)
	}

	// 移动 2 级子树到另一个根：子树 path/level 全部重算。
	moved, err := svc.Update(ctx, 1, childA.ID, dto.CategoryUpdateRequest{ParentID: u64p(rootB.ID)})
	if err != nil {
		t.Fatalf("移动失败: %v", err)
	}
	if moved.Level != 2 || moved.Path != fmt.Sprintf("/%d/%d/", rootB.ID, childA.ID) {
		t.Fatalf("移动后字段不符: %+v", moved)
	}
	var movedGrand model.Category
	gdb.Where("id = ?", grandA.ID).Take(&movedGrand)
	if movedGrand.Level != 3 || movedGrand.Path != fmt.Sprintf("/%d/%d/%d/", rootB.ID, childA.ID, grandA.ID) {
		t.Fatalf("子树未重算: level=%d path=%s", movedGrand.Level, movedGrand.Path)
	}

	// 移回根：level 1，子节点 level 2。
	if _, err := svc.Update(ctx, 1, childA.ID, dto.CategoryUpdateRequest{ParentID: u64p(0)}); err != nil {
		t.Fatalf("移到根失败: %v", err)
	}
	gdb.Where("id = ?", childA.ID).Take(&row)
	if row.Level != 1 || row.Path != fmt.Sprintf("/%d/", childA.ID) {
		t.Fatalf("移到根后不符: level=%d path=%s", row.Level, row.Path)
	}
	gdb.Where("id = ?", grandA.ID).Take(&movedGrand)
	if movedGrand.Level != 2 {
		t.Fatalf("移到根后子级 level=%d", movedGrand.Level)
	}

	// 移到自身或后代 → 30004。
	if _, err := svc.Update(ctx, 1, childA.ID, dto.CategoryUpdateRequest{ParentID: u64p(childA.ID)}); !apperr.Is(err, apperr.CodeCategoryDepth) {
		t.Fatalf("移到自身错误码不符: %v", err)
	}
	if _, err := svc.Update(ctx, 1, childA.ID, dto.CategoryUpdateRequest{ParentID: u64p(grandA.ID)}); !apperr.Is(err, apperr.CodeCategoryDepth) {
		t.Fatalf("移到后代错误码不符: %v", err)
	}

	// 系统目录：只允许改名。
	uncat := findCategoryID(t, gdb, "未分类")
	if _, err := svc.Update(ctx, 1, uncat, dto.CategoryUpdateRequest{Name: strp("待整理")}); err != nil {
		t.Fatalf("系统目录改名应允许: %v", err)
	}
	if _, err := svc.Update(ctx, 1, uncat, dto.CategoryUpdateRequest{ParentID: u64p(f.catRoot)}); !apperr.Is(err, apperr.CodeSystemCategory) {
		t.Fatalf("系统目录移动错误码不符: %v", err)
	}
	if _, err := svc.Update(ctx, 1, uncat, dto.CategoryUpdateRequest{SortOrder: iptr(0)}); !apperr.Is(err, apperr.CodeSystemCategory) {
		t.Fatalf("系统目录排序错误码不符: %v", err)
	}
	// 还原名称，后续用例按“未分类”查找。
	if _, err := svc.Update(ctx, 1, uncat, dto.CategoryUpdateRequest{Name: strp("未分类")}); err != nil {
		t.Fatalf("还原系统目录名失败: %v", err)
	}

	// 同名/不存在/排序越界。
	if _, err := svc.Update(ctx, 1, rootB.ID, dto.CategoryUpdateRequest{Name: strp("甲目录")}); !apperr.Is(err, apperr.CodeDuplicateCategory) {
		t.Fatalf("改名重名错误码不符: %v", err)
	}
	if _, err := svc.Update(ctx, 1, 999999, dto.CategoryUpdateRequest{Name: strp("不存在")}); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("缺失目录错误码不符: %v", err)
	}
	if _, err := svc.Update(ctx, 1, rootB.ID, dto.CategoryUpdateRequest{SortOrder: iptr(-1)}); !apperr.Is(err, apperr.CodeInvalidParam) {
		t.Fatalf("排序越界错误码不符: %v", err)
	}
	if _, err := svc.Update(ctx, 1, rootB.ID, dto.CategoryUpdateRequest{SortOrder: iptr(100)}); err != nil {
		t.Fatalf("改排序失败: %v", err)
	}
}

func TestDeleteCategoryCascade(t *testing.T) {
	f := seedFixture(t)
	gdb := testDB(t)
	svc := catsvc.NewService(gdb)
	ctx := context.Background()

	root, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "待删父目录"})
	if err != nil {
		t.Fatalf("建父目录失败: %v", err)
	}
	child, err := svc.Create(ctx, 1, dto.CategoryCreateRequest{Name: "待删子目录", ParentID: u64p(root.ID)})
	if err != nil {
		t.Fatalf("建子目录失败: %v", err)
	}

	conv := seedConversation(t, gdb, platformID(t, gdb), "b203-cat", "级联删除会话", 6)
	q1 := seedQuestionIn(t, gdb, conv, "只属父目录的问题", []uint64{root.ID}, 0)
	q2 := seedQuestionIn(t, gdb, conv, "父目录加公共目录的问题", []uint64{root.ID, f.catRoot}, 2)
	q3 := seedQuestionIn(t, gdb, conv, "只属子目录的问题", []uint64{child.ID}, 4)

	beforeQuestions := countRows(t, gdb, "questions")
	beforeOcc := countRows(t, gdb, "question_occurrences")
	beforeMessages := countRows(t, gdb, "messages")

	out, err := svc.Delete(ctx, 1, root.ID)
	if err != nil {
		t.Fatalf("删除目录失败: %v", err)
	}
	if out.DeletedCategories != 2 {
		t.Fatalf("deleted_categories=%d，期望 2", out.DeletedCategories)
	}
	if out.AffectedQuestions != 3 {
		t.Fatalf("affected_questions=%d，期望 3", out.AffectedQuestions)
	}
	if out.MovedToUncategorized != 2 {
		t.Fatalf("moved_to_uncategorized=%d，期望 2", out.MovedToUncategorized)
	}
	if countRows(t, gdb, "questions") != beforeQuestions ||
		countRows(t, gdb, "question_occurrences") != beforeOcc ||
		countRows(t, gdb, "messages") != beforeMessages {
		t.Fatal("级联删除目录不应改动问题/片段/消息")
	}
	if n := countLinks(t, gdb, q1.ID); n != 1 {
		t.Fatalf("q1 关联数=%d，期望只挂未分类", n)
	}
	var q1row model.Question
	gdb.Where("id = ?", q1.ID).Take(&q1row)
	if q1row.PrimaryCategoryID == nil || *q1row.PrimaryCategoryID != f.uncat {
		t.Fatalf("q1 主目录未归未分类: %+v", q1row.PrimaryCategoryID)
	}
	var q2row model.Question
	gdb.Where("id = ?", q2.ID).Take(&q2row)
	if q2row.PrimaryCategoryID == nil || *q2row.PrimaryCategoryID != f.catRoot {
		t.Fatalf("q2 应保留剩余目录为主目录: %+v", q2row.PrimaryCategoryID)
	}
	if q2row.CategorySource != model.CategoryAuto {
		t.Fatalf("category_source 不应变化: %s", q2row.CategorySource)
	}
	var q3row model.Question
	gdb.Where("id = ?", q3.ID).Take(&q3row)
	if q3row.PrimaryCategoryID == nil || *q3row.PrimaryCategoryID != f.uncat {
		t.Fatalf("q3 主目录未归未分类: %+v", q3row.PrimaryCategoryID)
	}
	for _, id := range []uint64{root.ID, child.ID} {
		var n int64
		gdb.Model(&model.Category{}).Where("id = ?", id).Count(&n)
		if n != 0 {
			t.Fatalf("目录 %d 未删除", id)
		}
	}

	// A-13 口径：未分类计数与问题总数一致。
	tree, err := svc.Tree(ctx, 1, true)
	if err != nil {
		t.Fatalf("目录树失败: %v", err)
	}
	total, uncatCount := int64(0), int64(0)
	var stack []dto.CategoryNode
	stack = append(stack, tree.Tree...)
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.ParentID == 0 {
			total += n.QuestionCountWithChildren
		}
		if n.IsSystem {
			uncatCount = n.QuestionCount
		}
		stack = append(stack, n.Children...)
	}
	if total != beforeQuestions {
		t.Fatalf("目录计数与问题总数不一致: %d vs %d", total, beforeQuestions)
	}
	// 原未分类里有 q5，加 q1/q3。
	if uncatCount < 3 {
		t.Fatalf("未分类计数=%d，至少应为 3", uncatCount)
	}

	// 系统目录与不存在目录。
	var uncat model.Category
	gdb.Where("user_id = 1 AND is_system = 1").Take(&uncat)
	if _, err := svc.Delete(ctx, 1, uncat.ID); !apperr.Is(err, apperr.CodeSystemCategory) {
		t.Fatalf("删系统目录错误码不符: %v", err)
	}
	if _, err := svc.Delete(ctx, 1, 999999); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("删不存在目录错误码不符: %v", err)
	}
	if _, err := svc.Delete(ctx, 1, root.ID); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("重复删除错误码不符: %v", err)
	}
}

// countLinks 返回问题的目录关联数。
func countLinks(t *testing.T, gdb *gorm.DB, questionID uint64) int64 {
	t.Helper()
	var n int64
	if err := gdb.Model(&model.QuestionCategory{}).Where("question_id = ?", questionID).Count(&n).Error; err != nil {
		t.Fatalf("统计关联: %v", err)
	}
	return n
}

// countOccurrences 返回问题的片段数。
func countOccurrences(t *testing.T, gdb *gorm.DB, questionID uint64) int64 {
	t.Helper()
	var n int64
	if err := gdb.Model(&model.QuestionOccurrence{}).Where("question_id = ?", questionID).Count(&n).Error; err != nil {
		t.Fatalf("统计片段: %v", err)
	}
	return n
}

// countRows 统计整表行数，用于验证“派生数据删除不影响原始数据”。
func countRows(t *testing.T, gdb *gorm.DB, table string) int64 {
	t.Helper()
	var n int64
	if err := gdb.Table(table).Count(&n).Error; err != nil {
		t.Fatalf("统计 %s: %v", table, err)
	}
	return n
}

func platformID(t *testing.T, gdb *gorm.DB) uint16 {
	t.Helper()
	var p model.Platform
	if err := gdb.Where("code = ?", "deepseek").Take(&p).Error; err != nil {
		t.Skipf("平台种子缺失: %v", err)
	}
	return p.ID
}

// seedQuestionIn 在指定会话建问题 + 多目录关联 + 一个片段；conv=nil 时只建问题与关联。
func seedQuestionIn(t *testing.T, gdb *gorm.DB, conv *model.Conversation, title string, categoryIDs []uint64, startSeq int) *model.Question {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	last := now
	q := &model.Question{
		UserID: 1, Title: title, TitleNorm: strings.ToLower(title), TitleSource: model.SourceAI,
		Keywords: "构造 测试", Status: model.QuestionReady,
		FirstDiscussedAt: &last, LastDiscussedAt: &last,
		PrimaryCategoryID: &categoryIDs[0], CategorySource: model.CategoryAuto,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(q).Error; err != nil {
		t.Fatalf("建问题: %v", err)
	}
	for i, catID := range categoryIDs {
		link := &model.QuestionCategory{
			QuestionID: q.ID, CategoryID: catID, UserID: 1,
			Source: model.CategoryAuto, SortOrder: uint8(i + 1), CreatedAt: now,
		}
		if err := gdb.Create(link).Error; err != nil {
			t.Fatalf("建关联: %v", err)
		}
	}
	if conv == nil {
		return q
	}
	var msgs []model.Message
	if err := gdb.Where("conversation_id = ? AND seq_no BETWEEN ? AND ?", conv.ID, startSeq, startSeq+1).
		Order("seq_no ASC").Find(&msgs).Error; err != nil || len(msgs) == 0 {
		t.Fatalf("读片段消息: %v", err)
	}
	occ := &model.QuestionOccurrence{
		QuestionID: q.ID, ConversationID: conv.ID, UserID: 1,
		StartMessageID: msgs[0].ID, EndMessageID: msgs[len(msgs)-1].ID,
		StartSeqNo: startSeq, EndSeqNo: startSeq + 1,
		QuestionContent: msgs[0].Content, AnswerStatus: model.AnswerComplete,
		ContentHash: strings.Repeat("b", 64), Source: model.SourceAI,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := gdb.Create(occ).Error; err != nil {
		t.Fatalf("建片段: %v", err)
	}
	return q
}

func findCategoryID(t *testing.T, gdb *gorm.DB, name string) uint64 {
	t.Helper()
	var c model.Category
	if err := gdb.Where("user_id = 1 AND name = ?", name).Take(&c).Error; err != nil {
		t.Fatalf("目录 %q 不存在: %v", name, err)
	}
	return c.ID
}
