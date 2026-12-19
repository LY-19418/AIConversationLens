package job

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	mergerepo "github.com/ai-conversation-lens/backend/internal/repository/merge"
	occrepo "github.com/ai-conversation-lens/backend/internal/repository/occurrence"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
	relrepo "github.com/ai-conversation-lens/backend/internal/repository/relation"
)

// mergeOutcome 是事务内应用自动归并的结果。
type mergeOutcome int

const (
	// mergeDone：片段已并入目标，源空壳已删除，merge 日志已写。
	mergeDone mergeOutcome = iota
	// mergeAlreadyMerged：片段已被归并/移出，跳过（用户操作优先，不写日志不改计数）。
	mergeAlreadyMerged
	// mergeFallbackDifferent：目标已删除/不可用，保留源问题独立成问题（different）。
	mergeFallbackDifferent
	// mergeFallbackRelated：源问题有人工值，不合并，降级为 related。
	mergeFallbackRelated
)

// tryMergePlan 在事务内应用 same && score>=0.800 的自动归并（docs/03 5.9.3）：
//  1. 锁 occurrence 行并重读 merged_at（已归并/移出则跳过）；
//  2. 按 id 升序锁源问题与目标问题行（与 A-22/A-23 的 occurrence→questions 顺序一致）；
//  3. 目标缺失/非 ready → 保留源问题独立成问题；
//  4. 只改 occurrence.question_id / merged_at / merge_score；不动会话、seq、消息；
//  5. 目标 occurrence_count += 1、first/last_discussed_at 重算、has_incomplete_occurrence 重算；
//     标题、摘要（仅空时补空，R-06）、目录均保留目标值；
//  6. 源问题（本事务新建、仅含当前片段）归零后删除空壳；
//  7. 追加 question_merge_logs(action=merge, actor=auto, score=?)。
//
// 目标行的 occurrence_count 等取值来自 SELECT ... FOR UPDATE 当前读，
// 并发两个片段命中同一目标时由目标行锁串行化，避免重复计数或丢失更新。
func tryMergePlan(ctx context.Context, tx *gorm.DB, job *model.SplitJob, plan *segmentPlan, source *model.Question, occurrence *model.QuestionOccurrence, now time.Time) (mergeOutcome, error) {
	occRepo := occrepo.New(tx)
	qRepo := qrepo.New(tx)
	mergeRepo := mergerepo.New(tx)

	lockedOcc, err := occRepo.LockByID(ctx, job.UserID, occurrence.ID)
	if err != nil {
		return mergeFallbackDifferent, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if lockedOcc.MergedAt != nil {
		return mergeAlreadyMerged, nil
	}

	targetID := plan.match.TargetQuestionID
	if targetID == 0 || targetID == source.ID {
		plan.match.Degraded = true
		return mergeFallbackDifferent, nil
	}
	ids := []uint64{source.ID}
	if targetID != source.ID {
		ids = append(ids, targetID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	// 按主键等值逐行 FOR UPDATE（升序），避免 IN 扫描 user_id 索引时连带锁住
	// 其他事务刚插入的邻近问题行，造成并发归并互相等待。
	byID := make(map[uint64]model.Question, len(ids))
	for _, id := range ids {
		row, lerr := qRepo.LockByID(ctx, job.UserID, id)
		if lerr != nil {
			if errors.Is(lerr, gorm.ErrRecordNotFound) {
				continue
			}
			return mergeFallbackDifferent, apperr.New(apperr.CodeDatabase).WithCause(lerr)
		}
		byID[id] = *row
	}
	srcRow, srcOK := byID[source.ID]
	tgtRow, tgtOK := byID[targetID]
	if !srcOK {
		return mergeFallbackDifferent, apperr.New(apperr.CodeDatabase).WithMessage("源问题在事务内不可见")
	}
	if !tgtOK || tgtRow.Status != model.QuestionReady {
		// 目标问题在事务中被删除/不再 ready：跳过归并，独立成问题（03 5.9.4）。
		plan.match.Degraded = true
		return mergeFallbackDifferent, nil
	}
	// BR-11.6 源问题人工值不自动归并，降 related。新片段生成的问题不会命中；
	// 这里保留防御（新源问题此时尚未写 question_categories）。
	if srcRow.TitleSource == model.SourceManual || srcRow.CategorySource == model.CategoryManual {
		return mergeFallbackRelated, nil
	}

	changed, err := occRepo.MergeToQuestion(ctx, occurrence.ID, targetID, plan.match.Score, now)
	if err != nil {
		return mergeFallbackDifferent, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if !changed {
		return mergeAlreadyMerged, nil
	}

	// 目标问题：计数 +1；首末讨论时间取两侧较小/较大值（等价于重算 MIN/MAX）；
	// 不完整标记重算为“原值 OR 新片段是否含不完整回答”。
	targetFirst := plan.firstAt
	if tgtRow.FirstDiscussedAt != nil && tgtRow.FirstDiscussedAt.UTC().Before(targetFirst) {
		targetFirst = tgtRow.FirstDiscussedAt.UTC()
	}
	targetLast := plan.lastAt
	if tgtRow.LastDiscussedAt != nil && tgtRow.LastDiscussedAt.UTC().After(targetLast) {
		targetLast = tgtRow.LastDiscussedAt.UTC()
	}
	fields := map[string]any{
		"occurrence_count":          tgtRow.OccurrenceCount + 1,
		"first_discussed_at":        targetFirst,
		"last_discussed_at":         targetLast,
		"has_incomplete_occurrence": tgtRow.HasIncompleteOccurrence || plan.incomplete,
		"updated_at":                now,
	}
	// 摘要规则（R-06 / docs/03 5.9.3）：目标已有摘要不重算、不覆盖；仅空时用新片段摘要补空。
	if (tgtRow.Summary == nil || strings.TrimSpace(*tgtRow.Summary) == "") && strings.TrimSpace(plan.summary) != "" {
		fields["summary"] = plan.summary
	}
	if err := qRepo.UpdateFields(ctx, targetID, fields); err != nil {
		return mergeFallbackDifferent, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	// 源问题是本事务新建且仅含当前片段：移走后 occurrence_count 归零，删除空壳。
	// 因为合并路径尚未创建 question_categories 关联，目录计数无需增删（保持目标目录原样）。
	if err := mergeRepo.DeleteSelfLoops(ctx, job.UserID, source.ID); err != nil {
		return mergeFallbackDifferent, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if err := qRepo.Delete(ctx, job.UserID, source.ID); err != nil {
		return mergeFallbackDifferent, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	score := plan.match.Score
	if err := mergeRepo.Append(ctx, &model.QuestionMergeLog{
		UserID:         job.UserID,
		OccurrenceID:   occurrence.ID,
		FromQuestionID: source.ID,
		ToQuestionID:   targetID,
		Action:         model.ActionMerge,
		Actor:          model.ActorAuto,
		Score:          &score,
		CreatedAt:      now,
	}); err != nil {
		return mergeFallbackDifferent, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	return mergeDone, nil
}

// applyRelated 在事务内写 related 关联（不合并、不改双方计数/标题/摘要/目录）。
// 目标在事务内被删除或非 ready 时返回 false，由调用方降级为 different。
func applyRelated(ctx context.Context, tx *gorm.DB, job *model.SplitJob, plan *segmentPlan, source *model.Question, now time.Time) (bool, error) {
	targetID := plan.match.TargetQuestionID
	if targetID == 0 || targetID == source.ID {
		plan.match.Degraded = true
		return false, nil
	}
	target, err := qrepo.New(tx).LockByID(ctx, job.UserID, targetID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			plan.match.Degraded = true
			return false, nil
		}
		return false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if target.Status != model.QuestionReady {
		plan.match.Degraded = true
		return false, nil
	}
	if err := relrepo.New(tx).UpsertRelated(ctx, job.UserID, source.ID, targetID, plan.match.Score, now); err != nil {
		return false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	return true, nil
}
