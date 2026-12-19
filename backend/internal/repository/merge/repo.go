// Package merge 提供归并审计日志的只追加写入与查询。
package merge

import (
	"context"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是归并日志仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// WithDB 返回绑定到事务的副本。
func (r *Repo) WithDB(db *gorm.DB) *Repo { return &Repo{db: db} }

// Append 追加一条归并/移出/重新关联日志。
func (r *Repo) Append(ctx context.Context, log *model.QuestionMergeLog) error {
	return r.db.WithContext(ctx).Create(log).Error
}

// ListByOccurrence 返回片段的归并历史（最新在前）。
func (r *Repo) ListByOccurrence(ctx context.Context, occurrenceID uint64, limit int) ([]model.QuestionMergeLog, error) {
	var rows []model.QuestionMergeLog
	err := r.db.WithContext(ctx).
		Where("occurrence_id = ?", occurrenceID).
		Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// ListByQuestion 返回涉及某问题（任一端）的日志。
func (r *Repo) ListByQuestion(ctx context.Context, questionID uint64, limit int) ([]model.QuestionMergeLog, error) {
	var rows []model.QuestionMergeLog
	err := r.db.WithContext(ctx).
		Where("from_question_id = ? OR to_question_id = ?", questionID, questionID).
		Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// ExistsActionFrom 报告片段是否存在从指定问题出发、动作在 actions 内的日志。
// A-22 用它判重复移出；A-23 用它判「原归属问题已删」（30019 而非 30001）。
func (r *Repo) ExistsActionFrom(ctx context.Context, userID, occurrenceID, fromQuestionID uint64, actions ...model.MergeAction) (bool, error) {
	if len(actions) == 0 {
		return false, nil
	}
	var n int64
	err := r.db.WithContext(ctx).Model(&model.QuestionMergeLog{}).
		Where("user_id = ? AND occurrence_id = ? AND from_question_id = ? AND action IN ?",
			userID, occurrenceID, fromQuestionID, actions).
		Count(&n).Error
	return n > 0, err
}

// DeleteSelfLoops 清理两端都指向同一问题的日志（A-11 规则，A-23 删空壳时沿用）。
func (r *Repo) DeleteSelfLoops(ctx context.Context, userID, questionID uint64) error {
	return r.db.WithContext(ctx).
		Where("user_id = ? AND from_question_id = ? AND to_question_id = ?", userID, questionID, questionID).
		Delete(&model.QuestionMergeLog{}).Error
}
