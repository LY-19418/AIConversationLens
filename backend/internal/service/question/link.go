package question

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catrepo "github.com/ai-conversation-lens/backend/internal/repository/category"
	convrepo "github.com/ai-conversation-lens/backend/internal/repository/conversation"
	mergerepo "github.com/ai-conversation-lens/backend/internal/repository/merge"
	occrepo "github.com/ai-conversation-lens/backend/internal/repository/occurrence"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

// 标题长度上限（人工标题与自动标题共用 40 rune 的存储展示边界）。
const detachTitleMaxRunes = 40

// Detach 实现 A-22：把归并片段移出当前问题并新建独立问题，单事务。
//
// 锁顺序固定为 occurrence → questions（与 A-23 一致，避免死锁）。
// 幂等：同一 (occurrence_id, from_question_id) 已有 detach 日志时返回 200 + already_detached=true，
// 不建问题、不写第二条日志。唯一片段或未归并片段返回 30017。
func (s *Service) Detach(ctx context.Context, userID, questionID, occurrenceID uint64, in dto.QuestionDetachRequest) (*dto.QuestionDetachData, error) {
	var overrideTitle *string
	if in.Title != nil {
		title, err := validateManualTitle(*in.Title)
		if err != nil {
			return nil, err
		}
		overrideTitle = &title
	}
	customProvided := in.CategoryIDs != nil
	var customCats []uint64
	if customProvided {
		if len(*in.CategoryIDs) > MaxCategories {
			return nil, apperr.NewDetail(apperr.CodeTooManyCategories, "category_ids", "最多 2 个目录")
		}
		customCats = dedupeIDs(*in.CategoryIDs)
	}

	var out *dto.QuestionDetachData
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		occRepoTx := occrepo.New(tx)
		qRepoTx := qrepo.New(tx)
		mergeRepoTx := mergerepo.New(tx)
		catRepoTx := catrepo.New(tx)

		// 1. 锁片段。
		occ, err := occRepoTx.LockByID(ctx, userID, occurrenceID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeNotFound).WithMessage("片段不存在")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 锁原问题（顺序固定在 occurrence 之后；问题不存在按 30001）。
		orig, err := qRepoTx.LockByID(ctx, userID, questionID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeNotFound).WithMessage("问题不存在或已被删除")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 2. 先判幂等：片段已不归当前问题，且有“从该问题 detach”的日志 → 200。
		if occ.QuestionID != questionID {
			detached, err := mergeRepoTx.ExistsActionFrom(ctx, userID, occ.ID, questionID, model.ActionDetach)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if !detached {
				return apperr.New(apperr.CodeOccurrenceMismatch)
			}
			cnt, err := occRepoTx.CountByQuestion(ctx, questionID)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			out = &dto.QuestionDetachData{
				NewQuestionID:               occ.QuestionID,
				OccurrenceID:                occ.ID,
				FromQuestionID:              questionID,
				AlreadyDetached:             true,
				FromQuestionOccurrenceCount: int(cnt),
			}
			return nil
		}

		// 3. 只有归并来的片段才可移出。
		if occ.MergedAt == nil {
			return apperr.New(apperr.CodeDetachNotNeeded)
		}

		// 4. 唯一片段不允许移出（按实时 COUNT，不信任冗余列）。
		preStats, err := occRepoTx.StatsForQuestion(ctx, questionID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if preStats.Total <= 1 {
			return apperr.New(apperr.CodeDetachNotNeeded)
		}

		// 片段首末消息时间（新问题的 first/last_discussed_at）。
		startAt, endAt, err := occRepoTx.OccurrenceTimes(ctx, occ.StartMessageID, occ.EndMessageID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 5a. 标题：请求覆盖优先；否则严格继承原标题，仅在与其他问题重名时按 BR-5.6 追加限定词。
		inheritedTitle := overrideTitle == nil
		title := ""
		if overrideTitle != nil {
			title = *overrideTitle
		} else {
			title, err = inheritedTitleForDetach(ctx, tx, qRepoTx, userID, orig, occ)
			if err != nil {
				return err
			}
		}

		// 5b/7. 目录：自定义覆盖或继承原问题全部分录。
		type pendingLink struct {
			categoryID uint64
			source     model.CategorySource
			sortOrder  uint8
		}
		links := make([]pendingLink, 0, MaxCategories)
		var primary *uint64
		inheritedCategories := 0
		if customProvided {
			resolved, err := resolveCategories(ctx, catRepoTx, userID, customCats)
			if err != nil {
				return err
			}
			if len(customCats) == 0 {
				uncat, err := catRepoTx.Uncategorized(ctx, userID)
				if err != nil {
					if errors.Is(err, gorm.ErrRecordNotFound) {
						return apperr.New(apperr.CodeInternal).WithMessage("系统目录「未分类」缺失")
					}
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				resolved = []model.Category{*uncat}
			}
			for i := range resolved {
				links = append(links, pendingLink{
					categoryID: resolved[i].ID,
					source:     model.CategoryManual,
					sortOrder:  uint8(i + 1),
				})
			}
			if len(resolved) > 0 {
				id := resolved[0].ID
				primary = &id
			}
		} else {
			rows, err := qRepoTx.CategoriesFor(ctx, userID, []uint64{orig.ID})
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			for _, row := range rows {
				src := model.CategorySource(row.Source)
				if src != model.CategoryManual {
					src = model.CategoryAuto
				}
				links = append(links, pendingLink{
					categoryID: row.CategoryID,
					source:     src,
					sortOrder:  row.SortOrder,
				})
			}
			inheritedCategories = len(links)
			if len(links) > 0 {
				chosen := links[0].categoryID
				if orig.PrimaryCategoryID != nil {
					for _, l := range links {
						if l.categoryID == *orig.PrimaryCategoryID {
							chosen = l.categoryID
							break
						}
					}
				}
				primary = &chosen
			}
		}

		titleSource := orig.TitleSource
		if titleSource == "" {
			titleSource = model.SourceAI
		}
		categorySource := orig.CategorySource
		if categorySource == "" {
			categorySource = model.CategoryNone
		}
		summary := cloneStringPtr(orig.Summary)

		// 5. 新建问题。
		newQ := &model.Question{
			UserID:                  userID,
			Title:                   title,
			TitleNorm:               strings.ToLower(strings.TrimSpace(title)),
			TitleSource:             titleSource,
			Summary:                 summary,
			Keywords:                orig.Keywords,
			Status:                  model.QuestionReady,
			OccurrenceCount:         1,
			FirstDiscussedAt:        &startAt,
			LastDiscussedAt:         &endAt,
			PrimaryCategoryID:       primary,
			CategorySource:          categorySource,
			HasIncompleteOccurrence: occ.AnswerStatus == model.AnswerIncomplete,
			CreatedAt:               now,
			UpdatedAt:               now,
		}
		if err := qRepoTx.Create(ctx, newQ); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 7. 复制/写入目录关联。
		for _, l := range links {
			link := &model.QuestionCategory{
				QuestionID: newQ.ID, CategoryID: l.categoryID, UserID: userID,
				Source: l.source, SortOrder: l.sortOrder, CreatedAt: now,
			}
			if err := catRepoTx.AddToQuestion(ctx, link); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		}

		// 6. 只改归属：merged_at=NULL，merge_score 保留原值。
		if err := occRepoTx.MoveToQuestionDetach(ctx, occ.ID, newQ.ID, now); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 8. 重算原问题计数、最近讨论时间、不完整标记；片段归零仅为防御分支。
		postStats, err := occRepoTx.StatsForQuestion(ctx, questionID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		deleted := false
		if postStats.Total == 0 {
			if _, err := catRepoTx.DeleteLinksByQuestions(ctx, []uint64{questionID}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if err := mergeRepoTx.DeleteSelfLoops(ctx, userID, questionID); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if err := qRepoTx.Delete(ctx, userID, questionID); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			deleted = true
		} else {
			if err := qRepoTx.UpdateFields(ctx, questionID, map[string]any{
				"occurrence_count":          postStats.Total,
				"last_discussed_at":         postStats.LastDiscussedAt,
				"has_incomplete_occurrence": postStats.Incomplete > 0,
				"updated_at":                now,
			}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		}
		if err := catRepoTx.RecountQuestionCounts(ctx, userID); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 9. 写 detach 审计日志，score 保留原归并分。
		if err := mergeRepoTx.Append(ctx, &model.QuestionMergeLog{
			UserID: userID, OccurrenceID: occ.ID,
			FromQuestionID: questionID, ToQuestionID: newQ.ID,
			Action: model.ActionDetach, Actor: model.ActorManual,
			Score: occ.MergeScore, CreatedAt: now,
		}); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		out = &dto.QuestionDetachData{
			NewQuestionID:   newQ.ID,
			OccurrenceID:    occ.ID,
			FromQuestionID:  questionID,
			AlreadyDetached: false,
			Inherited: dto.DetachInherited{
				Title:      inheritedTitle,
				Summary:    summary != nil,
				Categories: inheritedCategories,
			},
			FromQuestionOccurrenceCount: int(postStats.Total),
			FromQuestionDeleted:         deleted,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Relink 实现 A-23：把当前属于 {id} 的片段并入已存在目标问题，单事务。
//
// 步骤顺序严格按 docs/03 A-23：锁片段 → 一次锁定源与目标（id 升序）→ 目标判定（有历史归属日志 30019 / 否则 30001）
// → 源缺失 30019（优先于幂等）→ 已在目标 200 already_linked（不写日志、不改计数）
// → 归属不符 30016 → 改归属并置 merged_at/清 merge_score → 重算两侧计数/最近时间/不完整标记
// → 源移空删空壳及目录关联（保留 relink 日志）→ 写 relink 日志。
func (s *Service) Relink(ctx context.Context, userID, questionID, occurrenceID uint64, in dto.QuestionRelinkRequest) (*dto.QuestionRelinkData, error) {
	if in.TargetQuestionID == nil || *in.TargetQuestionID <= 0 {
		return nil, apperr.NewDetail(apperr.CodeInvalidParam, "target_question_id", "必须为正整数")
	}
	targetID := uint64(*in.TargetQuestionID)

	var out *dto.QuestionRelinkData
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		occRepoTx := occrepo.New(tx)
		qRepoTx := qrepo.New(tx)
		mergeRepoTx := mergerepo.New(tx)
		catRepoTx := catrepo.New(tx)

		// 2. 锁片段。
		occ, err := occRepoTx.LockByID(ctx, userID, occurrenceID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeNotFound).WithMessage("片段不存在")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 3. 一次锁定源与目标（id 升序，避免锁顺序死锁）。
		ids := []uint64{questionID}
		if targetID != questionID {
			ids = append(ids, targetID)
		}
		rows, err := qRepoTx.LockByIDs(ctx, userID, ids)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		byID := make(map[uint64]model.Question, len(rows))
		for i := range rows {
			byID[rows[i].ID] = rows[i]
		}
		target, targetOK := byID[targetID]
		_, sourceOK := byID[questionID]

		// 4. 目标缺失：有 detach/relink 历史归属证据 → 30019，否则 30001。
		if !targetOK {
			history, err := mergeRepoTx.ExistsActionFrom(ctx, userID, occ.ID, targetID,
				model.ActionDetach, model.ActionRelink)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if history {
				return apperr.New(apperr.CodeSourceQuestionGone)
			}
			return apperr.New(apperr.CodeNotFound).WithMessage("目标问题不存在")
		}

		// 5. 源问题缺失 → 30019，优先于幂等判定。
		if !sourceOK {
			return apperr.New(apperr.CodeSourceQuestionGone)
		}

		// 6. 幂等：片段已在目标 → 200 already_linked=true，不写日志、不改计数。
		if occ.QuestionID == targetID {
			cnt, err := occRepoTx.CountByQuestion(ctx, targetID)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			out = &dto.QuestionRelinkData{
				OccurrenceID:          occ.ID,
				FromQuestionID:        questionID,
				ToQuestionID:          targetID,
				AlreadyLinked:         true,
				SourceQuestionDeleted: false,
				TargetOccurrenceCount: int(cnt),
			}
			return nil
		}

		// 7. 归属校验。
		if occ.QuestionID != questionID {
			return apperr.New(apperr.CodeOccurrenceMismatch)
		}

		// 8. 改归属并标记归并：merged_at=now、merge_score=NULL。
		_, occEndAt, err := occRepoTx.OccurrenceTimes(ctx, occ.StartMessageID, occ.EndMessageID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if err := occRepoTx.MoveToQuestionRelink(ctx, occ.ID, targetID, now); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 9. 两侧按实时 COUNT 复核并重算 last_discussed_at / has_incomplete_occurrence。
		srcStats, err := occRepoTx.StatsForQuestion(ctx, questionID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		tgtStats, err := occRepoTx.StatsForQuestion(ctx, targetID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		targetLast := occEndAt
		if target.LastDiscussedAt != nil && target.LastDiscussedAt.UTC().After(targetLast) {
			targetLast = target.LastDiscussedAt.UTC()
		}
		if err := qRepoTx.UpdateFields(ctx, targetID, map[string]any{
			"occurrence_count":          tgtStats.Total,
			"last_discussed_at":         targetLast,
			"has_incomplete_occurrence": tgtStats.Incomplete > 0,
			"updated_at":                now,
		}); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		// 10. 源问题移空：删空壳与 question_categories，清理自环日志；仅改归属，不动消息与会话。
		deleted := false
		if srcStats.Total == 0 {
			if _, err := catRepoTx.DeleteLinksByQuestions(ctx, []uint64{questionID}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if err := mergeRepoTx.DeleteSelfLoops(ctx, userID, questionID); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if err := qRepoTx.Delete(ctx, userID, questionID); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			deleted = true
			if err := catRepoTx.RecountQuestionCounts(ctx, userID); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		} else {
			if err := qRepoTx.UpdateFields(ctx, questionID, map[string]any{
				"occurrence_count":          srcStats.Total,
				"last_discussed_at":         srcStats.LastDiscussedAt,
				"has_incomplete_occurrence": srcStats.Incomplete > 0,
				"updated_at":                now,
			}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		}

		// 11. 写 relink 日志（源问题已删也保留：from=已删源、to=目标，score=NULL）。
		if err := mergeRepoTx.Append(ctx, &model.QuestionMergeLog{
			UserID: userID, OccurrenceID: occ.ID,
			FromQuestionID: questionID, ToQuestionID: targetID,
			Action: model.ActionRelink, Actor: model.ActorManual,
			Score: nil, CreatedAt: now,
		}); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		out = &dto.QuestionRelinkData{
			OccurrenceID:          occ.ID,
			FromQuestionID:        questionID,
			ToQuestionID:          targetID,
			AlreadyLinked:         false,
			SourceQuestionDeleted: deleted,
			TargetOccurrenceCount: int(tgtStats.Total),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// inheritedTitleForDetach 严格继承原标题；仅当与其他问题重名（排除原问题自身）时按 BR-5.6
// 追加“（会话标题简称）”限定词，必要时带序号，仍不超过 40 rune；不使用“（移出）”等无信息后缀。
func inheritedTitleForDetach(ctx context.Context, tx *gorm.DB, qRepoTx *qrepo.Repo, userID uint64, orig *model.Question, occ *model.QuestionOccurrence) (string, error) {
	base := strings.TrimSpace(orig.Title)
	if base == "" {
		base = "未命名问题"
	}
	dup, err := qRepoTx.ExistsTitleNormExcept(ctx, userID, strings.ToLower(base), []uint64{orig.ID})
	if err != nil {
		return "", apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if !dup {
		return base, nil
	}

	convTitle := ""
	if conv, err := convrepo.New(tx).GetByID(ctx, userID, occ.ConversationID); err == nil {
		convTitle = strings.Join(strings.Fields(conv.Title), " ")
	}
	if convTitle == "" {
		convTitle = "未命名会话"
	}
	short := truncateTitleRunes(convTitle, 8)
	for attempt := 1; attempt <= 99; attempt++ {
		qualifier := short
		if attempt > 1 {
			qualifier = fmt.Sprintf("%s %d", short, attempt)
		}
		candidate := fitTitleWithSuffix(base, "（"+qualifier+"）")
		exists, err := qRepoTx.ExistsTitleNormExcept(ctx, userID, strings.ToLower(candidate), []uint64{orig.ID})
		if err != nil {
			return "", apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if !exists {
			return candidate, nil
		}
	}
	return fitTitleWithSuffix(base, "（原会话）"), nil
}

func fitTitleWithSuffix(base, suffix string) string {
	suffixRunes := utf8.RuneCountInString(suffix)
	budget := detachTitleMaxRunes - suffixRunes
	if budget < 1 {
		budget = 1
	}
	trimmed := truncateTitleRunes(base, budget)
	if trimmed == "" {
		trimmed = "问题"
	}
	return trimmed + suffix
}

func truncateTitleRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(string(runes[:limit]))
}

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
