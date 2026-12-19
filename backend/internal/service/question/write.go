package question

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catrepo "github.com/ai-conversation-lens/backend/internal/repository/category"
	convrepo "github.com/ai-conversation-lens/backend/internal/repository/conversation"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
	occrepo "github.com/ai-conversation-lens/backend/internal/repository/occurrence"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

// 人工标题与自动标题是两套规则（docs/03 R-09）。
const (
	ManualTitleMinRunes = 1
	ManualTitleMaxRunes = 40
	MaxCategories       = 2
	ResplitPriority     = 3
)

// Update 实现 A-10：改标题和/或改分类，单事务。
// 返回的 details 用于“标题与已有问题重名”的非阻断提示。
func (s *Service) Update(ctx context.Context, userID, id uint64, in dto.QuestionUpdateRequest) (*dto.QuestionUpdateData, []apperr.Detail, error) {
	if in.Title == nil && in.CategoryIDs == nil {
		return nil, nil, apperr.NewDetail(apperr.CodeInvalidParam, "body", "至少提供 title 或 category_ids 之一")
	}

	var title string
	if in.Title != nil {
		validated, err := validateManualTitle(*in.Title)
		if err != nil {
			return nil, nil, err
		}
		title = validated
	}

	var categoryIDs []uint64
	if in.CategoryIDs != nil {
		if len(*in.CategoryIDs) > MaxCategories {
			return nil, nil, apperr.NewDetail(apperr.CodeTooManyCategories, "category_ids", "最多 2 个目录")
		}
		categoryIDs = dedupeIDs(*in.CategoryIDs)
	}

	var expected time.Time
	if in.ExpectedUpdatedAt != nil && strings.TrimSpace(*in.ExpectedUpdatedAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*in.ExpectedUpdatedAt))
		if err != nil {
			return nil, nil, apperr.NewDetail(apperr.CodeInvalidParam, "expected_updated_at", "必须是 RFC3339 时间")
		}
		expected = parsed
	}

	var data *dto.QuestionUpdateData
	var details []apperr.Detail

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		qRepoTx := qrepo.New(tx)
		catRepoTx := catrepo.New(tx)

		current, err := qRepoTx.LockByID(ctx, userID, id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeNotFound).WithMessage("问题不存在或已被删除")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if !expected.IsZero() && current.UpdatedAt.UnixMilli() != expected.UTC().UnixMilli() {
			return apperr.New(apperr.CodeConflict)
		}

		now := time.Now().UTC()
		fields := map[string]any{"updated_at": now}

		if in.Title != nil {
			norm := strings.ToLower(title)
			dup, err := qRepoTx.ExistsTitleNorm(ctx, userID, norm, current.ID)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if dup {
				details = append(details, apperr.Detail{Field: "title", Reason: "已存在同名问题标题"})
			}
			fields["title"] = title
			fields["title_norm"] = norm
			fields["title_source"] = model.SourceManual
		}

		if in.CategoryIDs != nil {
			resolved, err := resolveCategories(ctx, catRepoTx, userID, categoryIDs)
			if err != nil {
				return err
			}
			if len(categoryIDs) == 0 {
				uncat, err := catRepoTx.Uncategorized(ctx, userID)
				if err != nil {
					if errors.Is(err, gorm.ErrRecordNotFound) {
						return apperr.New(apperr.CodeInternal).WithMessage("系统目录「未分类」缺失")
					}
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				resolved = []model.Category{*uncat}
			}
			if _, err := catRepoTx.DeleteLinksByQuestions(ctx, []uint64{current.ID}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			for i := range resolved {
				link := &model.QuestionCategory{
					QuestionID: current.ID, CategoryID: resolved[i].ID, UserID: userID,
					Source: model.CategoryManual, SortOrder: uint8(i + 1), CreatedAt: now,
				}
				if err := catRepoTx.AddToQuestion(ctx, link); err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
			}
			primary := resolved[0].ID
			fields["primary_category_id"] = primary
			fields["category_source"] = model.CategoryManual
		}

		if err := qRepoTx.UpdateFields(ctx, current.ID, fields); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if err := catRepoTx.RecountQuestionCounts(ctx, userID); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		updated, err := qRepoTx.GetByID(ctx, userID, current.ID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		linkRows, err := qRepoTx.CategoriesFor(ctx, userID, []uint64{current.ID})
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		data = &dto.QuestionUpdateData{
			ID:             updated.ID,
			Title:          updated.Title,
			TitleSource:    string(updated.TitleSource),
			Categories:     []dto.QuestionCategoryItem{},
			CategorySource: string(updated.CategorySource),
			UpdatedAt:      updated.UpdatedAt,
		}
		for _, row := range linkRows {
			data.Categories = append(data.Categories, dto.QuestionCategoryItem{
				ID:        row.CategoryID,
				Name:      row.Name,
				Path:      row.Path,
				Level:     row.Level,
				IsPrimary: updated.PrimaryCategoryID != nil && *updated.PrimaryCategoryID == row.CategoryID,
				Source:    row.Source,
			})
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return data, details, nil
}

// Delete 实现 A-11：只删派生索引，不动 messages 与 conversations。
func (s *Service) Delete(ctx context.Context, userID, id uint64) (*dto.QuestionDeleteData, error) {
	out := &dto.QuestionDeleteData{}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := qrepo.New(tx).LockByID(ctx, userID, id); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeNotFound).WithMessage("问题不存在或已被删除")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		catRepoTx := catrepo.New(tx)
		if _, err := catRepoTx.DeleteLinksByQuestions(ctx, []uint64{id}); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		deleted, err := occrepo.New(tx).DeleteByQuestions(ctx, []uint64{id})
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		// 只删“两端都是该问题”的自环日志；另一端仍存在的日志按 A-11 保留作审计。
		if err := tx.WithContext(ctx).
			Where("from_question_id = ? AND to_question_id = ?", id, id).
			Delete(&model.QuestionMergeLog{}).Error; err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if err := tx.WithContext(ctx).
			Where("user_id = ? AND id = ?", userID, id).
			Delete(&model.Question{}).Error; err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if err := catRepoTx.RecountQuestionCounts(ctx, userID); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		out.DeletedOccurrences = deleted
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Resplit 实现 A-12：重建该会话的派生问题，保留人工值问题。
func (s *Service) Resplit(ctx context.Context, userID, id uint64) (*dto.QuestionResplitData, error) {
	item, err := s.q.GetByID(ctx, userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.New(apperr.CodeNotFound).WithMessage("问题不存在或已被删除")
		}
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	convIDs, err := s.occ.ConversationIDsByQuestion(ctx, item.ID)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if len(convIDs) == 0 {
		return nil, apperr.New(apperr.CodeJobNotRetryable).WithMessage("该问题没有可重新整理的讨论记录")
	}
	// M1 一个问题只来自一个会话；多会话属于 M2，这里取最早的会话。
	convID := convIDs[0]

	active, err := s.jobs.ActiveByConversation(ctx, convID)
	if err == nil {
		return &dto.QuestionResplitData{Job: jobRef(active), Idempotent: true}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	out := &dto.QuestionResplitData{}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		conv, err := convrepo.New(tx).GetForUpdate(ctx, convID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeConversationGone)
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if conv.MaxSeqNo < 0 {
			return apperr.New(apperr.CodeJobNotRetryable).WithMessage("该会话没有可整理的消息")
		}

		qRepoTx := qrepo.New(tx)
		occRepoTx := occrepo.New(tx)
		catRepoTx := catrepo.New(tx)

		candidates, err := occRepoTx.QuestionIDsByConversation(ctx, conv.ID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		rows, err := qRepoTx.ListByIDs(ctx, userID, candidates)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		remove := make([]uint64, 0, len(rows))
		kept := int64(0)
		for i := range rows {
			// BR-4.7 / 03 5.3.3：人工标题或人工分类的问题整套保留。
			if rows[i].TitleSource == model.SourceManual || rows[i].CategorySource == model.CategoryManual {
				kept++
				continue
			}
			remove = append(remove, rows[i].ID)
		}

		if len(remove) > 0 {
			if _, err := catRepoTx.DeleteLinksByQuestions(ctx, remove); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if _, err := occRepoTx.DeleteByQuestions(ctx, remove); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if err := tx.WithContext(ctx).
				Where("user_id = ? AND id IN ?", userID, remove).
				Delete(&model.Question{}).Error; err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if err := catRepoTx.RecountQuestionCounts(ctx, userID); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		}

		jobRepoTx := jobrepo.New(tx)
		job, idempotent, err := jobRepoTx.EnqueueResplit(ctx, &model.SplitJob{
			UserID: userID, ConversationID: conv.ID, JobType: model.JobResplit,
			Status: model.JobQueued, Priority: ResplitPriority,
			FromSeqNo: 0, ToSeqNo: conv.MaxSeqNo, MaxAttempts: 3,
		})
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if err := jobRepoTx.UpdateSplitState(ctx, conv.ID, model.SplitQueued); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		out.Job = jobRef(job)
		out.Idempotent = idempotent
		out.RemovedQuestions = int64(len(remove))
		out.KeptQuestions = kept
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// validateManualTitle 是 A-10 的人工标题规则（1~40 rune，与自动标题的 4~40 分开）。
func validateManualTitle(raw string) (string, *apperr.Error) {
	if strings.ContainsAny(raw, "\r\n") {
		return "", apperr.NewDetail(apperr.CodeInvalidParam, "title", "标题不能包含换行")
	}
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", apperr.NewDetail(apperr.CodeInvalidParam, "title", "标题不能为空")
	}
	n := utf8.RuneCountInString(title)
	if n < ManualTitleMinRunes {
		return "", apperr.NewDetail(apperr.CodeInvalidParam, "title", "标题不能为空")
	}
	if n > ManualTitleMaxRunes {
		return "", apperr.NewDetail(apperr.CodeInvalidParam, "title", "标题最多 40 个字符")
	}
	if digitsOnly(title) {
		return "", apperr.NewDetail(apperr.CodeInvalidParam, "title", "标题不能是纯数字")
	}
	return title, nil
}

func digitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func dedupeIDs(ids []uint64) []uint64 {
	out := make([]uint64, 0, len(ids))
	seen := map[uint64]struct{}{}
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// resolveCategories 校验目录归属并按传入顺序返回；任一不存在即 30001。
func resolveCategories(ctx context.Context, repo *catrepo.Repo, userID uint64, ids []uint64) ([]model.Category, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := repo.ListByIDs(ctx, userID, ids)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	byID := make(map[uint64]model.Category, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	out := make([]model.Category, 0, len(ids))
	for _, id := range ids {
		row, ok := byID[id]
		if !ok {
			return nil, apperr.NewDetail(apperr.CodeNotFound, "category_ids", "目录不存在或不属于当前用户")
		}
		out = append(out, row)
	}
	return out, nil
}

func jobRef(j *model.SplitJob) dto.JobRef {
	return dto.JobRef{
		ID:             j.ID,
		ConversationID: j.ConversationID,
		JobType:        string(j.JobType),
		Status:         string(j.Status),
		FromSeqNo:      j.FromSeqNo,
		ToSeqNo:        j.ToSeqNo,
		Attempt:        int(j.Attempt),
		MaxAttempts:    int(j.MaxAttempts),
		CreatedAt:      j.CreatedAt,
	}
}
