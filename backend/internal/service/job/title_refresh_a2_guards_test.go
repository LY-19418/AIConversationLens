package job_test

// A2 / N-D01-3：人工标题保护（同步入口拦截、worker 资格检查、锁行二次确认）与 Enrich 软失败保留旧标题。

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func TestA2TitleRefreshManualTitleNeverOverwritten(t *testing.T) {
	t.Run("同步入口拦截人工标题不入队", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "A2 人工标题同步入口会话", b302Pair(
			"旧问题正文：Go 泛型 comparable 怎么用", "旧回答正文：comparable 允许比较。"))
		q := b302SeedReadyQuestion(t, gdb, conv, "人工固定的旧标题", "原摘要", "旧关键词", cat.ID)
		if err := gdb.Model(&model.Question{}).Where("id = ?", q.ID).Updates(map[string]any{
			"title_source": model.SourceManual, "title_norm": "人工固定的旧标题",
		}).Error; err != nil {
			t.Fatalf("设人工标题: %v", err)
		}
		beforeQ := b302Question(t, gdb, q.ID)
		beforeOcc := b302Occ(t, gdb, conv.ID, 0)

		data := a2SyncUserEdit(t, gdb, conv, 0, "编辑后的新提问：不应该触发标题刷新任务")
		if data.Batch.Updated != 1 {
			t.Fatalf("人工标题问题 user 编辑 updated=%d，期望 1", data.Batch.Updated)
		}
		if jobs := a2TitleJobs(t, gdb, conv.ID); len(jobs) != 0 {
			t.Fatalf("同步入口应拦截人工标题，不入队 title_refresh: %+v", jobs)
		}
		if n := b302Count(t, gdb, "split_jobs", "conversation_id = ?", conv.ID); n != 0 {
			t.Fatalf("人工标题编辑不应产生任何任务，实际 %d", n)
		}
		afterQ := b302Question(t, gdb, q.ID)
		if !reflect.DeepEqual(beforeQ, afterQ) {
			t.Fatalf("人工标题问题行不应被同步改动:\nbefore=%+v\nafter =%+v", beforeQ, afterQ)
		}
		// D-01 既有行为：content_changed_at 已写；A1 content_hash 重算属既有行为；仅比较判定字段不变。
		afterOcc := b302Occ(t, gdb, conv.ID, 0)
		if afterOcc.QuestionID != beforeOcc.QuestionID || afterOcc.StartSeqNo != 0 || afterOcc.EndSeqNo != 1 ||
			afterOcc.AnswerPreview == nil || *afterOcc.AnswerPreview != *beforeOcc.AnswerPreview {
			t.Fatalf("人工标题编辑不应改片段归属/区间/预览")
		}
	})

	t.Run("worker 资格检查跳过人工标题且不调用 Match/Enrich", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "A2 人工标题多片段会话", []seedMessage{
			{role: model.RoleUser, content: "Go 泛型 comparable 类型约束怎么用"},
			{role: model.RoleAssistant, content: "回答一：comparable 允许 == 与 !=。"},
			{role: model.RoleUser, content: "追问二：comparable 和 cmp.Ordered 怎么选"},
			{role: model.RoleAssistant, content: "回答二：Ordered 额外要求有序。"},
		})
		q, _, _ := a2SeedTwoOccurrenceQuestion(t, gdb, conv, "人工统一标题", "原摘要", "旧关键词", cat.ID)
		if err := gdb.Model(&model.Question{}).Where("id = ?", q.ID).Updates(map[string]any{
			"title_source": model.SourceManual, "title_norm": "人工统一标题",
		}).Error; err != nil {
			t.Fatalf("设人工标题: %v", err)
		}
		beforeQ := b302Question(t, gdb, q.ID)
		beforeOcc1, beforeOcc2 := b302Occ(t, gdb, conv.ID, 0), b302Occ(t, gdb, conv.ID, 2)
		job := d01EnqueueTitleJob(t, gdb, conv, 2, 3)
		pipe := &a2Pipeline{}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		stored := d01ReadJob(t, gdb, job.ID)
		if stored.Status != model.JobSkipped {
			t.Fatalf("人工标题任务 status=%s，期望 skipped", stored.Status)
		}
		if pipe.splitCalls != 0 || pipe.matchCalls != 0 || pipe.enrichCalls != 0 {
			t.Fatalf("人工标题不应调用 Split/Match/Enrich: %d/%d/%d", pipe.splitCalls, pipe.matchCalls, pipe.enrichCalls)
		}
		a2AssertRefreshStats(t, &stored, 1, 0, 1, 0, 0, 0, false)
		afterQ := b302Question(t, gdb, q.ID)
		if !reflect.DeepEqual(beforeQ, afterQ) || afterQ.Title != "人工统一标题" || afterQ.TitleSource != model.SourceManual {
			t.Fatalf("人工标题被改动: %q / %s", afterQ.Title, afterQ.TitleSource)
		}
		if !reflect.DeepEqual(beforeOcc1, b302Occ(t, gdb, conv.ID, 0)) || !reflect.DeepEqual(beforeOcc2, b302Occ(t, gdb, conv.ID, 2)) {
			t.Fatalf("人工标题跳过时片段不得变动")
		}
		a2AssertNoMergeArtifacts(t, gdb, q.ID, beforeOcc1, beforeOcc2)
	})

	t.Run("worker 锁行二次确认：判定与生成后变人工仍跳过", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "A2 锁行二次确认会话", []seedMessage{
			{role: model.RoleUser, content: "Go 泛型 comparable 类型约束怎么用"},
			{role: model.RoleAssistant, content: "回答一：comparable 允许 == 与 !=。"},
			{role: model.RoleUser, content: "追问二：comparable 和 cmp.Ordered 怎么选"},
			{role: model.RoleAssistant, content: "回答二：Ordered 额外要求有序。"},
		})
		q, _, _ := a2SeedTwoOccurrenceQuestion(t, gdb, conv, "AI 自动旧标题文字", "原摘要", "旧关键词", cat.ID)
		beforeQ := b302Question(t, gdb, q.ID)
		beforeOcc1, beforeOcc2 := b302Occ(t, gdb, conv.ID, 0), b302Occ(t, gdb, conv.ID, 2)
		job := d01EnqueueTitleJob(t, gdb, conv, 2, 3)

		humanTitle := "人工紧急修改后的标题"
		humanAt := time.Now().UTC().Add(time.Second).Truncate(time.Millisecond)
		var humanErr error
		pipe := &a2Pipeline{}
		pipe.enrichFn = func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
			// 模拟：资格检查通过、同题判定通过，在 Enrich 期间人工把标题改成 manual。
			humanErr = gdb.Exec("UPDATE questions SET title = ?, title_norm = ?, title_source = 'manual', updated_at = ? WHERE id = ?",
				humanTitle, strings.ToLower(humanTitle), humanAt, q.ID).Error
			return a2OKResult("AI 想写入的新标题文字"), nil
		}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		if humanErr != nil {
			t.Fatalf("模拟人工改标题失败: %v", humanErr)
		}
		stored := d01ReadJob(t, gdb, job.ID)
		if stored.Status != model.JobSkipped {
			t.Fatalf("锁行发现人工标题后任务 status=%s，期望 skipped", stored.Status)
		}
		if pipe.matchCalls != 1 || pipe.enrichCalls != 1 || pipe.splitCalls != 0 {
			t.Fatalf("锁行二次确认用例调用次数不符: split=%d match=%d enrich=%d", pipe.splitCalls, pipe.matchCalls, pipe.enrichCalls)
		}
		a2AssertRefreshStats(t, &stored, 1, 0, 1, 0, 0, 1, false)

		afterQ := b302Question(t, gdb, q.ID)
		wantQ := beforeQ
		wantQ.Title = humanTitle
		wantQ.TitleNorm = strings.ToLower(humanTitle)
		wantQ.TitleSource = model.SourceManual
		wantQ.UpdatedAt = humanAt.UTC()
		if !reflect.DeepEqual(wantQ, afterQ) {
			t.Fatalf("锁行二次确认后问题行应保持人工修改结果:\nwant=%+v\ngot =%+v", wantQ, afterQ)
		}
		if afterQ.Title != humanTitle || afterQ.TitleSource != model.SourceManual {
			t.Fatalf("锁行二次确认失败，人工标题被 AI 覆盖: %q / %s", afterQ.Title, afterQ.TitleSource)
		}
		if afterQ.Summary == nil || *afterQ.Summary != "原摘要" || afterQ.Keywords != "旧关键词" {
			t.Fatalf("锁行跳过不应改摘要/关键词")
		}
		if !reflect.DeepEqual(beforeOcc1, b302Occ(t, gdb, conv.ID, 0)) || !reflect.DeepEqual(beforeOcc2, b302Occ(t, gdb, conv.ID, 2)) {
			t.Fatalf("锁行跳过时片段不得变动")
		}
		if got := b302Count(t, gdb, "question_occurrences", "question_id = ?", q.ID); got != 2 {
			t.Fatalf("锁行跳过不应增删片段，实际 %d", got)
		}
		a2AssertNoMergeArtifacts(t, gdb, q.ID, beforeOcc1, beforeOcc2)
	})
}

func TestA2TitleRefreshEnrichSoftFailureKeepsTitle(t *testing.T) {
	titles := []struct {
		name string
		val  string
	}{
		{name: "空标题", val: "   "},
		{name: "非法标题：纯数字", val: "123456"},
		{name: "非法标题：问句套话开头", val: "如何配置 Go 环境变量"},
		{name: "非法标题：过短", val: "abc"},
	}
	for _, tc := range titles {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			gdb := testDB(t)
			cat, _ := b302Categories(t, gdb)
			conv := seedConversation(t, gdb, "A2 Enrich 软失败 "+tc.name, b302Pair(
				"Go 泛型 comparable 类型约束怎么用", "comparable 允许 == 与 !=。"))
			q := b302SeedReadyQuestion(t, gdb, conv, "失败前保留的旧标题文字", "原摘要", "旧关键词", cat.ID)
			beforeQ := b302Question(t, gdb, q.ID)
			beforeOcc := b302Occ(t, gdb, conv.ID, 0)
			job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
			pipe := &a2Pipeline{enrichFn: func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
				return ai.PipelineResult{Segments: []ai.SegmentedQuestion{{Title: tc.val}}}, nil
			}}
			newWorker(gdb, pipe, 1).RunOnce(context.Background())
			a2AssertEnrichFailure(t, gdb, conv, q.ID, job.ID, beforeQ, beforeOcc, pipe)
		})
	}

	t.Run("Enrich 返回错误", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "A2 Enrich 返回错误", b302Pair(
			"Go 泛型 comparable 类型约束怎么用", "comparable 允许 == 与 !=。"))
		q := b302SeedReadyQuestion(t, gdb, conv, "失败前保留的旧标题文字", "原摘要", "旧关键词", cat.ID)
		beforeQ := b302Question(t, gdb, q.ID)
		beforeOcc := b302Occ(t, gdb, conv.ID, 0)
		job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
		pipe := &a2Pipeline{enrichFn: func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
			return ai.PipelineResult{}, apperr.New(apperr.CodeModelTimeout)
		}}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())
		a2AssertEnrichFailure(t, gdb, conv, q.ID, job.ID, beforeQ, beforeOcc, pipe)
	})

	t.Run("返回片段数不为 1", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "A2 Enrich 多片段结果", b302Pair(
			"Go 泛型 comparable 类型约束怎么用", "comparable 允许 == 与 !=。"))
		q := b302SeedReadyQuestion(t, gdb, conv, "失败前保留的旧标题文字", "原摘要", "旧关键词", cat.ID)
		beforeQ := b302Question(t, gdb, q.ID)
		beforeOcc := b302Occ(t, gdb, conv.ID, 0)
		job := d01EnqueueTitleJob(t, gdb, conv, 0, 1)
		pipe := &a2Pipeline{enrichFn: func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
			return ai.PipelineResult{Segments: []ai.SegmentedQuestion{{Title: "合法标题文字"}, {Title: "另一个合法标题"}}}, nil
		}}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())
		a2AssertEnrichFailure(t, gdb, conv, q.ID, job.ID, beforeQ, beforeOcc, pipe)
	})

	t.Run("多片段同题通过后 Enrich 失败", func(t *testing.T) {
		gdb := testDB(t)
		cat, _ := b302Categories(t, gdb)
		conv := seedConversation(t, gdb, "A2 同题后 Enrich 失败", []seedMessage{
			{role: model.RoleUser, content: "Go 泛型 comparable 类型约束怎么用"},
			{role: model.RoleAssistant, content: "回答一：comparable 允许 == 与 !=。"},
			{role: model.RoleUser, content: "追问二：comparable 和 cmp.Ordered 怎么选"},
			{role: model.RoleAssistant, content: "回答二：Ordered 额外要求有序。"},
		})
		q, _, _ := a2SeedTwoOccurrenceQuestion(t, gdb, conv, "失败前保留的旧统一标题", "原摘要", "旧关键词", cat.ID)
		beforeQ := b302Question(t, gdb, q.ID)
		beforeOcc1, beforeOcc2 := b302Occ(t, gdb, conv.ID, 0), b302Occ(t, gdb, conv.ID, 2)
		job := d01EnqueueTitleJob(t, gdb, conv, 2, 3)
		pipe := &a2Pipeline{enrichFn: func(context.Context, ai.PipelineRequest) (ai.PipelineResult, error) {
			return ai.PipelineResult{}, errors.New("enrich unavailable")
		}}
		newWorker(gdb, pipe, 1).RunOnce(context.Background())

		stored := d01ReadJob(t, gdb, job.ID)
		if stored.Status != model.JobSkipped {
			t.Fatalf("同题后 Enrich 失败 status=%s，期望 skipped", stored.Status)
		}
		if pipe.splitCalls != 0 || pipe.matchCalls != 1 || pipe.enrichCalls != 1 {
			t.Fatalf("调用次数不符: split=%d match=%d enrich=%d", pipe.splitCalls, pipe.matchCalls, pipe.enrichCalls)
		}
		a2AssertRefreshStats(t, &stored, 1, 0, 0, 1, 0, 1, false)
		if afterQ := b302Question(t, gdb, q.ID); !reflect.DeepEqual(beforeQ, afterQ) {
			t.Fatalf("同题后 Enrich 失败应保留旧问题行:\nbefore=%+v\nafter =%+v", beforeQ, afterQ)
		}
		if !reflect.DeepEqual(beforeOcc1, b302Occ(t, gdb, conv.ID, 0)) || !reflect.DeepEqual(beforeOcc2, b302Occ(t, gdb, conv.ID, 2)) {
			t.Fatalf("同题后 Enrich 失败不应改片段:\nocc1 before=%+v after=%+v\nocc2 before=%+v after=%+v",
				beforeOcc1, b302Occ(t, gdb, conv.ID, 0), beforeOcc2, b302Occ(t, gdb, conv.ID, 2))
		}
		if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 2 {
			t.Fatalf("不得写 D-05′ 兜底片段，实际片段数 %d", got)
		}
		if got := b302Count(t, gdb, "questions", "user_id = 1"); got != 1 {
			t.Fatalf("不得新建问题，实际 %d", got)
		}
		a2AssertNoMergeArtifacts(t, gdb, q.ID, beforeOcc1, beforeOcc2)
	})
}

// a2AssertEnrichFailure 核对单片段 Enrich 软失败：旧标题保留、skipped、不写兜底、不调用 Split/Match。
func a2AssertEnrichFailure(t *testing.T, gdb *gorm.DB, conv *model.Conversation, qID, jobID uint64, beforeQ model.Question, beforeOcc model.QuestionOccurrence, pipe *a2Pipeline) {
	t.Helper()
	stored := d01ReadJob(t, gdb, jobID)
	if stored.Status != model.JobSkipped {
		t.Fatalf("Enrich 软失败 status=%s error=%v，期望 skipped", stored.Status, stored.ErrorCode)
	}
	if pipe.splitCalls != 0 || pipe.matchCalls != 0 || pipe.enrichCalls != 1 {
		t.Fatalf("单片段 Enrich 软失败调用次数 split=%d match=%d enrich=%d，期望 0/0/1", pipe.splitCalls, pipe.matchCalls, pipe.enrichCalls)
	}
	a2AssertRefreshStats(t, &stored, 1, 0, 0, 1, 0, 0, false)
	if afterQ := b302Question(t, gdb, qID); !reflect.DeepEqual(beforeQ, afterQ) {
		t.Fatalf("Enrich 软失败应保留旧标题与整行不变:\nbefore=%+v\nafter =%+v", beforeQ, afterQ)
	}
	if afterOcc := b302Occ(t, gdb, conv.ID, 0); !reflect.DeepEqual(beforeOcc, afterOcc) {
		t.Fatalf("Enrich 软失败不应改片段")
	}
	if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 1 {
		t.Fatalf("不得写 D-05′ 兜底片段，实际片段数 %d", got)
	}
	if got := b302Count(t, gdb, "questions", "user_id = 1"); got != 1 {
		t.Fatalf("不得新建问题，实际 %d", got)
	}
	a2AssertNoMergeArtifacts(t, gdb, qID, beforeOcc)
	b302AssertCategoryCounts(t, gdb)
}
