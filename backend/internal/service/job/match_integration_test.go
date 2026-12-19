package job_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
)

// TestB302SameMergeRetainsTargetAndAudits 覆盖 same>=0.800 自动归并：
// 片段并入目标（merged_at/merge_score）、保留目标标题/摘要/目录、重算两侧计数与时间、
// 写 merge 日志、删除源空壳、目录计数一致、无 related 关联。
func TestB302SameMergeRetainsTargetAndAudits(t *testing.T) {
	gdb := testDB(t)
	catA, catB := b302Categories(t, gdb)

	targetConv := seedConversation(t, gdb, "目标会话", b302Pair(
		"Go 的 defer 执行顺序是什么", "defer 按后进先出执行。"))
	targetQ := b302SeedReadyQuestion(t, gdb, targetConv,
		"Go defer 执行顺序解析", "目标原摘要", "go defer 执行顺序", catA.ID)
	// 目标为人工标题/分类：仍可归并，且必须原样保留（BR-11.6）。
	if err := gdb.Model(&model.Question{}).Where("id = ?", targetQ.ID).Updates(map[string]any{
		"title_source": model.SourceManual, "category_source": model.CategoryManual,
	}).Error; err != nil {
		t.Fatalf("设置目标人工值: %v", err)
	}
	if err := gdb.Model(&model.QuestionCategory{}).Where("question_id = ?", targetQ.ID).
		Update("source", model.CategoryManual).Error; err != nil {
		t.Fatalf("设置目标目录人工来源: %v", err)
	}

	sourceConv := seedConversation(t, gdb, "来源会话", b302Pair(
		"Go 的 defer 执行顺序是什么", "新片段回答：defer 在函数返回时按栈顺序执行。"))
	if err := gdb.Model(&model.Message{}).
		Where("conversation_id = ? AND seq_no = 1", sourceConv.ID).
		Update("is_incomplete", true).Error; err != nil {
		t.Fatalf("标记来源回答不完整: %v", err)
	}
	sourceMsgs := []model.Message{}
	if err := gdb.Where("conversation_id = ?", sourceConv.ID).Order("seq_no ASC").Find(&sourceMsgs).Error; err != nil {
		t.Fatalf("查来源消息: %v", err)
	}
	targetMsgs := []model.Message{}
	if err := gdb.Where("conversation_id = ?", targetConv.ID).Order("seq_no ASC").Find(&targetMsgs).Error; err != nil {
		t.Fatalf("查目标消息: %v", err)
	}

	fake := newFakePipeline(segSpec{
		start: 0, end: 1,
		title:    "来源新标题不应保留",
		summary:  "新片段摘要",
		keywords: "go defer 执行顺序",
		catIDs:   []int64{int64(catB.ID)},
	})
	fake.matchFn = func(_ context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
		if req.UserID != 1 {
			t.Errorf("MatchRequest.UserID=%d，期望 1", req.UserID)
		}
		found := false
		for _, c := range req.Candidates {
			if c.QuestionID == int64(targetQ.ID) {
				found = true
			}
		}
		if !found {
			t.Errorf("候选未包含目标问题 %d: %+v", targetQ.ID, req.Candidates)
		}
		if len([]rune(req.AnswerDigest)) > 500 {
			t.Errorf("AnswerDigest 超过 500 rune: %d", len([]rune(req.AnswerDigest)))
		}
		return ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: int64(targetQ.ID), Score: 0.870, Reason: "同题"}, nil
	}

	job := b302RunJob(t, gdb, fake, sourceConv)
	if job.Status != model.JobSucceeded {
		t.Fatalf("job status=%s，期望 succeeded（error=%v）", job.Status, job.ErrorCode)
	}
	stats := b302Stats(t, job)
	if b302Num(t, stats, "match_same") != 1 || b302Num(t, stats, "match_related") != 0 ||
		b302Num(t, stats, "match_different") != 0 || b302Num(t, stats, "match_degraded") != 0 {
		t.Fatalf("归并统计不符: %v", stats)
	}
	if b302Num(t, stats, "occurrences_created") != 1 || b302Num(t, stats, "occurrences_reused") != 0 {
		t.Fatalf("片段统计不符: %v", stats)
	}
	if b302Num(t, stats, "match_candidates") < 1 {
		t.Fatalf("match_candidates 应 >=1: %v", stats)
	}

	// 片段并入目标，vendored 字段不变。
	occ := b302Occ(t, gdb, sourceConv.ID, 0)
	if occ.QuestionID != targetQ.ID {
		t.Fatalf("片段 question_id=%d，期望目标 %d", occ.QuestionID, targetQ.ID)
	}
	if occ.MergedAt == nil || occ.MergeScore == nil {
		t.Fatalf("merged_at/merge_score 应写入: %+v", occ)
	}
	b302Approx(t, "merge_score", *occ.MergeScore, 0.870)
	if occ.ConversationID != sourceConv.ID || occ.StartSeqNo != 0 || occ.EndSeqNo != 1 {
		t.Fatalf("归并不应改会话/seq 区间: %+v", occ)
	}
	if occ.QuestionContent != sourceMsgs[0].Content {
		t.Fatalf("归并不应改 question_content")
	}
	if occ.AnswerStatus != model.AnswerIncomplete {
		t.Fatalf("answer_status=%s，期望 incomplete", occ.AnswerStatus)
	}

	// 目标保留人工标题/原摘要/原目录，计数与时间/不完整标记更新。
	target := b302Question(t, gdb, targetQ.ID)
	if target.Title != targetQ.Title || target.TitleSource != model.SourceManual {
		t.Fatalf("目标标题/来源被改动: %q / %s", target.Title, target.TitleSource)
	}
	if target.Summary == nil || *target.Summary != "目标原摘要" {
		t.Fatalf("目标已有摘要不应被重算/覆盖: %v", target.Summary)
	}
	if target.PrimaryCategoryID == nil || *target.PrimaryCategoryID != catA.ID || target.CategorySource != model.CategoryManual {
		t.Fatalf("目标目录/来源被改动: %v / %s", target.PrimaryCategoryID, target.CategorySource)
	}
	if target.OccurrenceCount != 2 {
		t.Fatalf("目标 occurrence_count=%d，期望 2", target.OccurrenceCount)
	}
	if target.HasIncompleteOccurrence != true {
		t.Fatalf("目标 has_incomplete_occurrence 应为 true（重算后包含不完整片段）")
	}
	if target.FirstDiscussedAt == nil || !target.FirstDiscussedAt.UTC().Equal(targetMsgs[0].CollectedAt.UTC()) {
		t.Fatalf("目标 first_discussed_at=%v，期望 %v", target.FirstDiscussedAt, targetMsgs[0].CollectedAt.UTC())
	}
	if target.LastDiscussedAt == nil || !target.LastDiscussedAt.UTC().Equal(sourceMsgs[1].CollectedAt.UTC()) {
		t.Fatalf("目标 last_discussed_at=%v，期望来源末条时间 %v", target.LastDiscussedAt, sourceMsgs[1].CollectedAt.UTC())
	}
	var links []model.QuestionCategory
	if err := gdb.Where("question_id = ?", targetQ.ID).Find(&links).Error; err != nil {
		t.Fatalf("查目标目录关联: %v", err)
	}
	if len(links) != 1 || links[0].CategoryID != catA.ID {
		t.Fatalf("目标目录关联应保持仅 catA: %+v", links)
	}
	if b302Count(t, gdb, "question_categories", "category_id = ?", catB.ID) != 0 {
		t.Fatalf("归并不得把源片段目录追加到目标")
	}
	b302AssertCategoryCounts(t, gdb)

	// merge 日志：from=源新问题（空壳已删）→ to=目标，actor=auto，score=0.870。
	var logs []model.QuestionMergeLog
	if err := gdb.Where("occurrence_id = ?", occ.ID).Find(&logs).Error; err != nil {
		t.Fatalf("查归并日志: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("merge 日志数=%d，期望 1", len(logs))
	}
	ml := logs[0]
	if ml.Action != model.ActionMerge || ml.Actor != model.ActorAuto || ml.ToQuestionID != targetQ.ID || ml.FromQuestionID == targetQ.ID || ml.FromQuestionID == 0 {
		t.Fatalf("merge 日志字段不符: %+v", ml)
	}
	if ml.Score == nil {
		t.Fatalf("merge 日志 score 为空")
	}
	b302Approx(t, "merge log score", *ml.Score, 0.870)
	var shell model.Question
	if err := gdb.Where("id = ?", ml.FromQuestionID).Take(&shell).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("源问题空壳应已删除: err=%v", err)
	}
	if b302Count(t, gdb, "questions", "title = ?", "来源新标题不应保留") != 0 {
		t.Fatalf("归并后不应保来源新问题")
	}
	// related 关联不应写入；目标原有片段保持不变。
	if b302Count(t, gdb, "question_relations", "user_id = 1") != 0 {
		t.Fatalf("same 归并不应写 question_relations")
	}
	var targetOccs []model.QuestionOccurrence
	if err := gdb.Where("question_id = ?", targetQ.ID).Order("conversation_id ASC").Find(&targetOccs).Error; err != nil {
		t.Fatalf("查目标片段: %v", err)
	}
	if len(targetOccs) != 2 {
		t.Fatalf("目标片段数=%d，期望 2", len(targetOccs))
	}
	for _, o := range targetOccs {
		if o.ConversationID == targetConv.ID && (o.MergedAt != nil || o.MergeScore != nil) {
			t.Fatalf("目标原有片段不应被标记 merged: %+v", o)
		}
	}
	b302AssertCategoryCounts(t, gdb)
}

// TestB302ThresholdBoundaries 覆盖 0.800 归并、0.799 降 related、related 0.900 仍不合并、
// different 0.950 新建的边界与落库差异。
func TestB302ThresholdBoundaries(t *testing.T) {
	cases := []struct {
		name            string
		verdict         string
		score           float64
		wantMerge       bool
		wantRelated     bool
		wantStatSame    float64
		wantStatRelated float64
		wantStatDiff    float64
	}{
		{"same 0.800 归并", ai.VerdictSame, 0.800, true, false, 1, 0, 0},
		{"same 0.799 降 related 不合并", ai.VerdictSame, 0.799, false, true, 0, 1, 0},
		{"related 0.900 仍只关联不合并", ai.VerdictRelated, 0.900, false, true, 0, 1, 0},
		{"different 0.950 新建", ai.VerdictDifferent, 0.950, false, false, 0, 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gdb := testDB(t)
			cat, _ := b302Categories(t, gdb)
			targetConv := seedConversation(t, gdb, fmt.Sprintf("目标-%s-%.3f", tc.verdict, tc.score), b302Pair(
				"Gin 中间件 Next 与 Abort 的区别", "Next 在处理器前执行，Abort 终止后续链。"))
			targetQ := b302SeedReadyQuestion(t, gdb, targetConv,
				"Gin 中间件 Next 与 Abort 对比", "Next 与 Abort 控制方式不同", "gin 中间件 next abort", cat.ID)
			sourceConv := seedConversation(t, gdb, fmt.Sprintf("来源-%s-%.3f", tc.verdict, tc.score), b302Pair(
				"Gin 中间件 Next 与 Abort 的区别是什么", "新片段回答：Next 进入下一个处理器，Abort 跳过剩余处理器。"))
			fake := newFakePipeline(segSpec{
				start: 0, end: 1,
				title:    "Gin 中间件 Next 与 Abort 区别",
				summary:  "新片段摘要",
				keywords: "gin 中间件 next abort",
				catIDs:   []int64{int64(cat.ID)},
			})
			fake.matchFn = func(_ context.Context, _ ai.MatchRequest) (ai.MatchVerdict, error) {
				return ai.MatchVerdict{Verdict: tc.verdict, TargetQuestionID: int64(targetQ.ID), Score: tc.score, Reason: "边界"}, nil
			}

			job := b302RunJob(t, gdb, fake, sourceConv)
			if job.Status != model.JobSucceeded {
				t.Fatalf("job status=%s，期望 succeeded", job.Status)
			}
			stats := b302Stats(t, job)
			if got := b302Num(t, stats, "match_same"); got != tc.wantStatSame {
				t.Fatalf("match_same=%v，期望 %v", got, tc.wantStatSame)
			}
			if got := b302Num(t, stats, "match_related"); got != tc.wantStatRelated {
				t.Fatalf("match_related=%v，期望 %v", got, tc.wantStatRelated)
			}
			if got := b302Num(t, stats, "match_different"); got != tc.wantStatDiff {
				t.Fatalf("match_different=%v，期望 %v", got, tc.wantStatDiff)
			}
			if got := b302Num(t, stats, "match_degraded"); got != 0 {
				t.Fatalf("match_degraded=%v，期望 0", got)
			}

			occ := b302Occ(t, gdb, sourceConv.ID, 0)
			target := b302Question(t, gdb, targetQ.ID)
			logs := b302Count(t, gdb, "question_merge_logs", "occurrence_id = ? AND action = 'merge'", occ.ID)
			rels := b302Count(t, gdb, "question_relations", "source_question_id = ? AND target_question_id = ?", occ.QuestionID, targetQ.ID)

			if tc.wantMerge {
				if occ.QuestionID != targetQ.ID || occ.MergedAt == nil || occ.MergeScore == nil {
					t.Fatalf("same 0.800 应归并: %+v", occ)
				}
				b302Approx(t, "merge_score", *occ.MergeScore, tc.score)
				if target.OccurrenceCount != 2 {
					t.Fatalf("目标 occurrence_count=%d，期望 2", target.OccurrenceCount)
				}
				if logs != 1 || rels != 0 {
					t.Fatalf("归并日志=%d 关联=%d，期望 1/0", logs, rels)
				}
			} else if tc.wantRelated {
				if occ.QuestionID == targetQ.ID || occ.MergedAt != nil || occ.MergeScore != nil {
					t.Fatalf("related 不得合并: %+v", occ)
				}
				if target.OccurrenceCount != 1 || logs != 0 {
					t.Fatalf("related 后目标计数=%d merge日志=%d，期望 1/0", target.OccurrenceCount, logs)
				}
				if rels != 1 {
					t.Fatalf("related 关联数=%d，期望 1", rels)
				}
				var rel model.QuestionRelation
				if err := gdb.Where("source_question_id = ? AND target_question_id = ?", occ.QuestionID, targetQ.ID).Take(&rel).Error; err != nil {
					t.Fatalf("读 related 关联: %v", err)
				}
				if rel.RelationType != model.RelationRelated || rel.Source != "auto" || rel.Confidence == nil {
					t.Fatalf("related 关联字段不符: %+v", rel)
				}
				b302Approx(t, "relation confidence", *rel.Confidence, tc.score)
				sourceQ := b302Question(t, gdb, occ.QuestionID)
				if sourceQ.OccurrenceCount != 1 || sourceQ.Status != model.QuestionReady {
					t.Fatalf("related 保留源问题独立: %+v", sourceQ)
				}
			} else {
				if occ.QuestionID == targetQ.ID || occ.MergedAt != nil || occ.MergeScore != nil {
					t.Fatalf("different 应新建独立问题: %+v", occ)
				}
				if target.OccurrenceCount != 1 || logs != 0 || rels != 0 {
					t.Fatalf("different 不应改目标: count=%d logs=%d rels=%d", target.OccurrenceCount, logs, rels)
				}
				sourceQ := b302Question(t, gdb, occ.QuestionID)
				if sourceQ.ID == targetQ.ID || sourceQ.Title != "Gin 中间件 Next 与 Abort 区别" || sourceQ.OccurrenceCount != 1 {
					t.Fatalf("different 新建问题不符: %+v", sourceQ)
				}
			}
			b302AssertCategoryCounts(t, gdb)
		})
	}
}

// TestB302MergeEmptySummaryFillAndOlderFirstTime 覆盖 R-06 摘要“仅补空”，
// 以及目标 first/last_discussed_at 在归并较早片段后的 MIN/MAX 口径。
func TestB302MergeEmptySummaryFillAndOlderFirstTime(t *testing.T) {
	gdb := testDB(t)
	cat, _ := b302Categories(t, gdb)
	targetConv := seedConversation(t, gdb, "补空目标会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别", "Next 在处理器前执行，Abort 终止后续链。"))
	targetQ := b302SeedReadyQuestion(t, gdb, targetConv,
		"Gin 中间件 Next 与 Abort 对比", "", "gin 中间件 next abort", cat.ID)

	sourceConv := seedConversation(t, gdb, "更早来源会话", b302Pair(
		"Gin 中间件 Next 与 Abort 的区别是什么", "新片段回答：Next 与 Abort 控制后续链。"))
	older := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	if err := gdb.Model(&model.Message{}).Where("conversation_id = ? AND seq_no = 0", sourceConv.ID).
		Update("collected_at", older).Error; err != nil {
		t.Fatalf("改来源首条时间: %v", err)
	}
	if err := gdb.Model(&model.Message{}).Where("conversation_id = ? AND seq_no = 1", sourceConv.ID).
		Update("collected_at", older.Add(time.Second)).Error; err != nil {
		t.Fatalf("改来源末条时间: %v", err)
	}
	targetOriginal := b302Question(t, gdb, targetQ.ID)

	fake := newFakePipeline(segSpec{
		start: 0, end: 1, title: "Gin 中间件 Next 与 Abort 区别", summary: "新片段补空摘要",
		keywords: "gin 中间件 next abort", catIDs: []int64{int64(cat.ID)},
	})
	fake.matchFn = func(context.Context, ai.MatchRequest) (ai.MatchVerdict, error) {
		return ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: int64(targetQ.ID), Score: 0.860}, nil
	}
	job := b302RunJob(t, gdb, fake, sourceConv)
	if job.Status != model.JobSucceeded {
		t.Fatalf("job status=%s", job.Status)
	}
	target := b302Question(t, gdb, targetQ.ID)
	if target.Summary == nil || *target.Summary != "新片段补空摘要" {
		t.Fatalf("目标摘要为空时应由新片段摘要补空，实际=%v", target.Summary)
	}
	if target.Title != targetOriginal.Title || target.PrimaryCategoryID == nil || *target.PrimaryCategoryID != cat.ID {
		t.Fatalf("补空摘要不应改标题/目录: title=%q cat=%v", target.Title, target.PrimaryCategoryID)
	}
	if target.FirstDiscussedAt == nil || !target.FirstDiscussedAt.UTC().Equal(older) {
		t.Fatalf("first_discussed_at=%v，期望取更早来源 %v", target.FirstDiscussedAt, older)
	}
	if target.LastDiscussedAt == nil || !target.LastDiscussedAt.UTC().Equal(targetOriginal.LastDiscussedAt.UTC()) {
		t.Fatalf("last_discussed_at=%v，期望保持较晚目标时间 %v", target.LastDiscussedAt, targetOriginal.LastDiscussedAt)
	}
	if target.OccurrenceCount != 2 {
		t.Fatalf("occurrence_count=%d，期望 2", target.OccurrenceCount)
	}
	b302AssertCategoryCounts(t, gdb)
}
