package job_test

// A2 / N-D01-3：单片段最新提问刷新 + 多片段同题刷新。

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

// TestA2TitleRefreshSingleOccurrenceUsesCurrentQuestion 覆盖单片段：
// 标题输入取被编辑区间内当前首条 user 正文，回答取当前 answer_preview；摘要/关键词/目录/片段/状态不变。
func TestA2TitleRefreshSingleOccurrenceUsesCurrentQuestion(t *testing.T) {
	t.Run("同步编辑后标题基于最新提问", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		oldQ := "旧提问：Go 泛型 comparable 类型约束怎么用"
		oldA := "旧回答：comparable 允许 == 与 !=，any 允许任意类型。"
		conv := seedConversation(t, gdb, "A2 单片段编辑会话", b302Pair(oldQ, oldA))
		q := b302SeedReadyQuestion(t, gdb, conv, "旧的占位标题文字", "原摘要保持不动", "旧关键词", cat.ID)
		beforeQ := b302Question(t, gdb, q.ID)
		beforeOcc := b302Occ(t, gdb, conv.ID, 0)
		if beforeOcc.QuestionContent != oldQ {
			t.Fatalf("种子片段 question_content 应为旧快照")
		}

		// 真实同步：user 编辑 seq0，既有 D-01 逻辑应入队 title_refresh [0,1]。
		newQ := "新提问：Go 泛型约束 comparable 与 cmp.Ordered 怎么选"
		data := a2SyncUserEdit(t, gdb, conv, 0, newQ)
		if data.Batch.Updated != 1 || data.Batch.Inserted != 0 {
			t.Fatalf("user 编辑同步响应不符: %+v", data.Batch)
		}
		jobs := a2TitleJobs(t, gdb, conv.ID)
		if len(jobs) != 1 || jobs[0].Status != model.JobQueued || jobs[0].FromSeqNo != 0 || jobs[0].ToSeqNo != 1 || jobs[0].Attempt != 0 {
			t.Fatalf("user 编辑应入队 1 条 queued title_refresh [0,1]: %+v", jobs)
		}
		if n := b302Count(t, gdb, "split_jobs", "conversation_id = ? AND job_type = ?", conv.ID, model.JobSplit); n != 0 {
			t.Fatalf("user 编辑不应产生 split 任务，实际 %d", n)
		}
		occAfterSync := b302Occ(t, gdb, conv.ID, 0)
		if occAfterSync.QuestionContent != oldQ {
			t.Fatalf("编辑后片段 question_content 快照应保持旧值（不被刷新）")
		}

		pipe := &a2Pipeline{}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		stored := d01ReadJob(t, gdb, jobs[0].ID)
		if stored.Status != model.JobSucceeded {
			t.Fatalf("单片段标题刷新 status=%s error=%v，期望 succeeded", stored.Status, stored.ErrorCode)
		}
		if pipe.splitCalls != 0 || pipe.matchCalls != 0 || pipe.enrichCalls != 1 {
			t.Fatalf("单片段调用次数 split=%d match=%d enrich=%d，期望 0/0/1", pipe.splitCalls, pipe.matchCalls, pipe.enrichCalls)
		}
		a2AssertRefreshStats(t, &stored, 1, 1, 0, 0, 0, 0, false)

		if len(pipe.lastEnrich.Segments) != 1 {
			t.Fatalf("Enrich 片段数=%d，期望 1", len(pipe.lastEnrich.Segments))
		}
		view := pipe.lastEnrich.Segments[0]
		if view.QuestionText != newQ {
			t.Fatalf("Enrich 问题输入应取区间内当前 user 正文: got=%q want=%q", view.QuestionText, newQ)
		}
		if view.AnswerText != oldA {
			t.Fatalf("Enrich 回答输入应取当前 answer_preview: got=%q want=%q", view.AnswerText, oldA)
		}
		if view.Segment.StartSeqNo != 0 || view.Segment.EndSeqNo != 1 {
			t.Fatalf("Enrich 片段区间不符: %+v", view.Segment)
		}
		if pipe.lastEnrich.Budget.MaxNewCategories != 0 || len(pipe.lastEnrich.CategoryTree) == 0 {
			t.Fatalf("Enrich 预算/目录树不符: budget=%d tree=%d", pipe.lastEnrich.Budget.MaxNewCategories, len(pipe.lastEnrich.CategoryTree))
		}

		afterQ := b302Question(t, gdb, q.ID)
		if afterQ.Title != a2DefaultTitle {
			t.Fatalf("标题未刷新为 Enrich 结果: %q", afterQ.Title)
		}
		if afterQ.TitleNorm != strings.ToLower(a2DefaultTitle) || afterQ.TitleSource != model.SourceAI {
			t.Fatalf("title_norm/title_source 不符: %q / %s", afterQ.TitleNorm, afterQ.TitleSource)
		}
		if afterQ.Summary == nil || *afterQ.Summary != "原摘要保持不动" || afterQ.Keywords != "旧关键词" {
			t.Fatalf("摘要/关键词不应被改动: %q / %q", deref(afterQ.Summary), afterQ.Keywords)
		}
		if afterQ.PrimaryCategoryID == nil || *afterQ.PrimaryCategoryID != cat.ID || afterQ.CategorySource != beforeQ.CategorySource {
			t.Fatalf("目录归属不应被改动: primary=%v source=%s", afterQ.PrimaryCategoryID, afterQ.CategorySource)
		}
		if afterQ.Status != beforeQ.Status || afterQ.OccurrenceCount != beforeQ.OccurrenceCount ||
			afterQ.HasIncompleteOccurrence != beforeQ.HasIncompleteOccurrence {
			t.Fatalf("状态/片段计数不应被改动: status=%s count=%d incomplete=%v", afterQ.Status, afterQ.OccurrenceCount, afterQ.HasIncompleteOccurrence)
		}
		if !a2Equal(afterQ.FirstDiscussedAt, beforeQ.FirstDiscussedAt) || !a2Equal(afterQ.LastDiscussedAt, beforeQ.LastDiscussedAt) {
			t.Fatalf("讨论时间不应被改动")
		}
		if !afterQ.CreatedAt.Equal(beforeQ.CreatedAt) {
			t.Fatalf("created_at 不应被改动")
		}

		// 片段整行不变：区间、归属、预览、状态、question_content 快照、updated_at 均不动。
		occAfterWorker := b302Occ(t, gdb, conv.ID, 0)
		if !reflect.DeepEqual(occAfterSync, occAfterWorker) {
			t.Fatalf("title_refresh 不应修改片段:\nbefore=%+v\nafter =%+v", occAfterSync, occAfterWorker)
		}
		if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 1 {
			t.Fatalf("片段数变化: %d", got)
		}
		if got := b302Count(t, gdb, "questions", "user_id = 1"); got != 1 {
			t.Fatalf("问题数变化: %d", got)
		}
		b302AssertCategoryCounts(t, gdb)
	})

	t.Run("超长提问与回答按 SegmentMaxRunes 截断", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "A2 超长输入会话", b302Pair("旧提问", "旧回答"))
		q := b302SeedReadyQuestion(t, gdb, conv, "超长输入前的旧标题", "原摘要", "旧关键词", cat.ID)
		occ := b302Occ(t, gdb, conv.ID, 0)

		longQ := strings.Repeat("问", jobsvc.SegmentMaxRunes+1)
		longA := strings.Repeat("答", jobsvc.SegmentMaxRunes+1)
		if err := gdb.Model(&model.Message{}).Where("id = ?", occ.StartMessageID).Update("content", longQ).Error; err != nil {
			t.Fatalf("写入超长提问: %v", err)
		}
		if err := gdb.Model(&model.QuestionOccurrence{}).Where("id = ?", occ.ID).Update("answer_preview", longA).Error; err != nil {
			t.Fatalf("写入超长预览: %v", err)
		}
		job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
		pipe := &a2Pipeline{}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		stored := d01ReadJob(t, gdb, job.ID)
		if stored.Status != model.JobSucceeded {
			t.Fatalf("超长输入刷新 status=%s，期望 succeeded", stored.Status)
		}
		view := pipe.lastEnrich.Segments[0]
		if view.QuestionText != strings.Repeat("问", jobsvc.SegmentMaxRunes) || len([]rune(view.QuestionText)) != jobsvc.SegmentMaxRunes {
			t.Fatalf("提问应截断到 %d rune，实际 %d", jobsvc.SegmentMaxRunes, len([]rune(view.QuestionText)))
		}
		if view.AnswerText != strings.Repeat("答", jobsvc.SegmentMaxRunes) || len([]rune(view.AnswerText)) != jobsvc.SegmentMaxRunes {
			t.Fatalf("回答应截断到 %d rune，实际 %d", jobsvc.SegmentMaxRunes, len([]rune(view.AnswerText)))
		}
		if pipe.matchCalls != 0 {
			t.Fatalf("单片段不应调用 Match，实际 %d", pipe.matchCalls)
		}
		a2AssertRefreshStats(t, &stored, 1, 1, 0, 0, 0, 0, false)
		if got := b302Question(t, gdb, q.ID).Title; got != a2DefaultTitle {
			t.Fatalf("超长输入标题未刷新: %q", got)
		}
	})

	t.Run("区间内无 user 消息回退片段问题快照", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "A2 无 user 消息回退会话", []seedMessage{
			{role: model.RoleAssistant, content: "回退用的问题快照文本"},
			{role: model.RoleAssistant, content: "片段末条回答文本"},
		})
		q := b302SeedReadyQuestion(t, gdb, conv, "回退前的旧标题文字", "原摘要", "旧关键词", cat.ID)
		occ := b302Occ(t, gdb, conv.ID, 0)
		job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
		pipe := &a2Pipeline{}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		stored := d01ReadJob(t, gdb, job.ID)
		if stored.Status != model.JobSucceeded {
			t.Fatalf("回退场景 status=%s，期望 succeeded", stored.Status)
		}
		if got := pipe.lastEnrich.Segments[0].QuestionText; got != occ.QuestionContent {
			t.Fatalf("无 user 消息时应回退 occurrence.question_content: got=%q want=%q", got, occ.QuestionContent)
		}
		if got := b302Question(t, gdb, q.ID).Title; got != a2DefaultTitle {
			t.Fatalf("回退场景标题未刷新: %q", got)
		}
	})
}

// TestA2TitleRefreshMultiOccurrenceSameTopic 覆盖多片段同题判定：
// 候选只含当前所属问题；same 且 score 恰为 0.800 允许刷新；其他片段、归属、计数、摘要/关键词/目录不变；
// 不写归并日志或关联，不调用 Split。
func TestA2TitleRefreshMultiOccurrenceSameTopic(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	answer2 := "回答二：comparable 适合可比较的类型，cmp.Ordered 额外要求有序。"
	conv := seedConversation(t, gdb, "A2 多片段同题会话", []seedMessage{
		{role: model.RoleUser, content: "Go 泛型 comparable 类型约束怎么用"},
		{role: model.RoleAssistant, content: "回答一：comparable 允许 == 与 !=。"},
		{role: model.RoleUser, content: "追问：comparable 和 cmp.Ordered 有什么区别"},
		{role: model.RoleAssistant, content: answer2},
	})
	q, occ1, occ2 := a2SeedTwoOccurrenceQuestion(t, gdb, conv, "Go 泛型 comparable 约束", "原摘要保持不动", "go 泛型 comparable 约束", cat.ID)
	beforeQ := b302Question(t, gdb, q.ID)
	beforeOcc1 := b302Occ(t, gdb, conv.ID, 0)
	if occ1.ID != beforeOcc1.ID || occ2.QuestionID != q.ID {
		t.Fatalf("种子片段不符合预期")
	}

	// 真实同步：编辑第二个片段的 user 提问（seq2），触发 title_refresh [2,3]。
	newQ := "更新后的提问：Go 泛型 comparable 与 cmp.Ordered 怎么选"
	data := a2SyncUserEdit(t, gdb, conv, 2, newQ)
	if data.Batch.Updated != 1 {
		t.Fatalf("第二次 user 编辑 updated=%d，期望 1", data.Batch.Updated)
	}
	jobs := a2TitleJobs(t, gdb, conv.ID)
	if len(jobs) != 1 || jobs[0].FromSeqNo != 2 || jobs[0].ToSeqNo != 3 || jobs[0].Status != model.JobQueued {
		t.Fatalf("应入队 1 条 queued title_refresh [2,3]: %+v", jobs)
	}
	occ1PostSync := b302Occ(t, gdb, conv.ID, 0)
	occ2PostSync := b302Occ(t, gdb, conv.ID, 2)

	pipe := &a2Pipeline{matchFn: func(_ context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
		// 0.800 是闭区间下界，必须放行。
		return ai.MatchVerdict{Verdict: ai.VerdictSame, Score: 0.800, TargetQuestionID: int64(q.ID), Reason: "边界同题"}, nil
	}}
	newWorker(gdb, pipe, 1).RunOnce(context.Background())

	stored := d01ReadJob(t, gdb, jobs[0].ID)
	if stored.Status != model.JobSucceeded {
		t.Fatalf("多片段同题刷新 status=%s error=%v，期望 succeeded", stored.Status, stored.ErrorCode)
	}
	if pipe.splitCalls != 0 || pipe.matchCalls != 1 || pipe.enrichCalls != 1 {
		t.Fatalf("多片段同题调用次数 split=%d match=%d enrich=%d，期望 0/1/1", pipe.splitCalls, pipe.matchCalls, pipe.enrichCalls)
	}
	a2AssertRefreshStats(t, &stored, 1, 1, 0, 0, 0, 1, false)

	// Match 请求：仅一个候选且为当前所属问题，文本用被编辑片段当前首条 user 正文与当前预览。
	mr := pipe.lastMatch
	if mr.UserID != 1 || mr.SegmentID != int64(occ2.ID) {
		t.Fatalf("Match 请求 UserID/SegmentID 不符: %+v", mr)
	}
	if len(mr.Candidates) != 1 {
		t.Fatalf("Match Candidates 应只有 1 个，实际 %d", len(mr.Candidates))
	}
	cand := mr.Candidates[0]
	if cand.QuestionID != int64(q.ID) || cand.Title != beforeQ.Title || cand.TitleSource != string(model.SourceAI) {
		t.Fatalf("Match 候选身份字段不符: %+v", cand)
	}
	if !reflect.DeepEqual(cand.Keywords, []string{"go", "泛型", "comparable", "约束"}) {
		t.Fatalf("Match 候选 Keywords 解析不符: %v", cand.Keywords)
	}
	if cand.Summary != "原摘要保持不动" {
		t.Fatalf("Match 候选 Summary 不符: %q", cand.Summary)
	}
	if beforeQ.LastDiscussedAt == nil || !cand.LastDiscussedAt.Equal(beforeQ.LastDiscussedAt.UTC()) {
		t.Fatalf("Match 候选 LastDiscussedAt 不符: %v vs %v", cand.LastDiscussedAt, beforeQ.LastDiscussedAt)
	}
	if len(cand.CategoryIDs) != 0 {
		t.Fatalf("Match 候选 CategoryIDs 预期为空，实际 %v", cand.CategoryIDs)
	}
	if mr.QuestionText != newQ {
		t.Fatalf("Match QuestionText 应取被编辑片段当前首条 user 正文: got=%q want=%q", mr.QuestionText, newQ)
	}
	if mr.AnswerDigest != answer2 {
		t.Fatalf("Match AnswerDigest 应取当前 answer_preview: got=%q want=%q", mr.AnswerDigest, answer2)
	}

	// Enrich 请求：提问为编辑后片段的最新提问（不聚合另一片段），回答为该片段当前预览。
	ev := pipe.lastEnrich.Segments[0]
	if ev.QuestionText != newQ || ev.AnswerText != answer2 {
		t.Fatalf("Enrich 输入未使用被编辑片段最新提问/当前预览: question=%q answer=%q", ev.QuestionText, ev.AnswerText)
	}
	if ev.QuestionText == beforeOcc1.QuestionContent {
		t.Fatalf("Enrich 不应使用编辑前的旧快照")
	}

	afterQ := b302Question(t, gdb, q.ID)
	if afterQ.Title != a2DefaultTitle || afterQ.TitleNorm != strings.ToLower(a2DefaultTitle) || afterQ.TitleSource != model.SourceAI {
		t.Fatalf("多片段同题标题未刷新: %q / %q / %s", afterQ.Title, afterQ.TitleNorm, afterQ.TitleSource)
	}
	if afterQ.Summary == nil || *afterQ.Summary != "原摘要保持不动" || afterQ.Keywords != "go 泛型 comparable 约束" {
		t.Fatalf("摘要/关键词不应被改动")
	}
	if afterQ.PrimaryCategoryID == nil || *afterQ.PrimaryCategoryID != cat.ID || afterQ.CategorySource != beforeQ.CategorySource {
		t.Fatalf("目录归属不应被改动")
	}
	if afterQ.Status != beforeQ.Status || afterQ.OccurrenceCount != 2 || afterQ.HasIncompleteOccurrence != beforeQ.HasIncompleteOccurrence {
		t.Fatalf("状态/计数不应被改动: status=%s count=%d", afterQ.Status, afterQ.OccurrenceCount)
	}
	if !a2Equal(afterQ.FirstDiscussedAt, beforeQ.FirstDiscussedAt) || !a2Equal(afterQ.LastDiscussedAt, beforeQ.LastDiscussedAt) {
		t.Fatalf("讨论时间不应被改动")
	}

	// 两个片段（包括未编辑的第一段与已编辑的第二段）在 worker 前后逐字段一致。
	occ1After := b302Occ(t, gdb, conv.ID, 0)
	occ2After := b302Occ(t, gdb, conv.ID, 2)
	if !reflect.DeepEqual(occ1PostSync, occ1After) {
		t.Fatalf("未编辑片段 occ1 被改动:\nbefore=%+v\nafter =%+v", occ1PostSync, occ1After)
	}
	if !reflect.DeepEqual(occ2PostSync, occ2After) {
		t.Fatalf("编辑片段 occ2 被 worker 改动:\nbefore=%+v\nafter =%+v", occ2PostSync, occ2After)
	}
	if got := b302Count(t, gdb, "question_occurrences", "question_id = ?", q.ID); got != 2 {
		t.Fatalf("问题片段数应仍为 2，实际 %d", got)
	}
	if got := b302Count(t, gdb, "questions", "user_id = 1"); got != 1 {
		t.Fatalf("不得新建问题，实际 %d", got)
	}
	a2AssertNoMergeArtifacts(t, gdb, q.ID, beforeOcc1, occ2PostSync)
	b302AssertCategoryCounts(t, gdb)
}
