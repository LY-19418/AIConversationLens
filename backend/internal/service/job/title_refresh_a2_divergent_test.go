package job_test

// A2 / N-D01-3：多片段分歧（related / different / same 低于阈值 / Degraded / Match 错误）保留旧标题。

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
)

func TestA2TitleRefreshMultiOccurrenceDivergentKeepsTitle(t *testing.T) {
	cases := []struct {
		name          string
		verdict       string
		score         float64
		degraded      bool
		matchErr      error
		wantDegraded  bool
		wantTargetSet bool
	}{
		{name: "related 高分仍视为分歧", verdict: ai.VerdictRelated, score: 0.900, wantTargetSet: true},
		{name: "different 视为分歧", verdict: ai.VerdictDifferent, score: 0.200},
		{name: "same 低于阈值 0.799 视为分歧", verdict: ai.VerdictSame, score: 0.799, wantTargetSet: true},
		{name: "same 0.950 但标记 Degraded 视为判定不可用", verdict: ai.VerdictSame, score: 0.950, degraded: true, wantDegraded: true, wantTargetSet: true},
		{name: "Match 返回错误视为判定不可用", matchErr: errors.New("match unavailable"), wantDegraded: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gdb := testDB(t)
			cat, _ := b302Categories(t, gdb)
			conv := seedConversation(t, gdb, "A2 分歧会话 "+tc.name, []seedMessage{
				{role: model.RoleUser, content: "原问题一：Go 泛型 comparable 类型约束怎么用"},
				{role: model.RoleAssistant, content: "原回答一：comparable 允许 == 与 !=。"},
				{role: model.RoleUser, content: "原问题二：Go 泛型约束在哪些场景下使用"},
				{role: model.RoleAssistant, content: "原回答二：用于约束类型参数可用的操作集合。"},
			})
			q, _, occ2 := a2SeedTwoOccurrenceQuestion(t, gdb, conv, "分歧前的旧统一标题", "旧摘要保持", "go 泛型 约束", cat.ID)
			beforeQ := b302Question(t, gdb, q.ID)
			beforeOcc1 := b302Occ(t, gdb, conv.ID, 0)
			beforeOcc2 := b302Occ(t, gdb, conv.ID, 2)

			editedQ := "编辑后的提问（" + tc.name + "）：Go 泛型约束与运行时类型断言的区别"
			if err := gdb.Model(&model.Message{}).Where("id = ?", occ2.StartMessageID).Update("content", editedQ).Error; err != nil {
				t.Fatalf("模拟编辑 seq2: %v", err)
			}
			job := d01EnqueueTitleJob(t, gdb, conv, 2, 3)

			pipe := &a2Pipeline{}
			var gotMatchReq ai.MatchRequest
			pipe.matchFn = func(_ context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
				gotMatchReq = req
				if tc.matchErr != nil {
					return ai.MatchVerdict{}, tc.matchErr
				}
				v := ai.MatchVerdict{Verdict: tc.verdict, Score: tc.score, Degraded: tc.degraded, Reason: "fake divergent"}
				if tc.wantTargetSet && len(req.Candidates) == 1 {
					v.TargetQuestionID = req.Candidates[0].QuestionID
				}
				return v, nil
			}
			newWorker(gdb, pipe, 1).RunOnce(context.Background())

			stored := d01ReadJob(t, gdb, job.ID)
			if stored.Status != model.JobSkipped {
				t.Fatalf("分歧场景 task status=%s error=%v，期望 skipped", stored.Status, stored.ErrorCode)
			}
			if pipe.splitCalls != 0 || pipe.matchCalls != 1 || pipe.enrichCalls != 0 {
				t.Fatalf("分歧场景调用次数 split=%d match=%d enrich=%d，期望 0/1/0（不得调用 Enrich）", pipe.splitCalls, pipe.matchCalls, pipe.enrichCalls)
			}
			a2AssertRefreshStats(t, &stored, 1, 0, 0, 0, 1, 1, tc.wantDegraded)

			// 判定请求仍是当前所属问题唯一候选，问题文本取编辑后的当前 user 正文。
			if len(gotMatchReq.Candidates) != 1 || gotMatchReq.Candidates[0].QuestionID != int64(q.ID) {
				t.Fatalf("Match 候选应只含当前问题 %d: %+v", q.ID, gotMatchReq.Candidates)
			}
			if gotMatchReq.QuestionText != editedQ {
				t.Fatalf("Match 应读取编辑后的当前提问: got=%q want=%q", gotMatchReq.QuestionText, editedQ)
			}

			// 旧标题、旧摘要、状态、updated_at 整行不变。
			afterQ := b302Question(t, gdb, q.ID)
			if !reflect.DeepEqual(beforeQ, afterQ) {
				t.Fatalf("分歧时问题行应完全不变:\nbefore=%+v\nafter =%+v", beforeQ, afterQ)
			}
			if afterQ.Title != "分歧前的旧统一标题" || afterQ.TitleSource != model.SourceAI {
				t.Fatalf("分歧时旧标题被覆盖: %q / %s", afterQ.Title, afterQ.TitleSource)
			}

			// 两个片段无任何变动，片段数与问题数不变，无归并痕迹。
			if !reflect.DeepEqual(beforeOcc1, b302Occ(t, gdb, conv.ID, 0)) ||
				!reflect.DeepEqual(beforeOcc2, b302Occ(t, gdb, conv.ID, 2)) {
				t.Fatalf("分歧时片段不得变动")
			}
			if got := b302Count(t, gdb, "question_occurrences", "conversation_id = ?", conv.ID); got != 2 {
				t.Fatalf("分歧时不得增删片段，实际 %d", got)
			}
			if got := b302Count(t, gdb, "questions", "user_id = 1"); got != 1 {
				t.Fatalf("分歧时不得新建问题或写兜底片段，实际问题数 %d", got)
			}
			a2AssertNoMergeArtifacts(t, gdb, q.ID, beforeOcc1, beforeOcc2)
			b302AssertCategoryCounts(t, gdb)
		})
	}
}
