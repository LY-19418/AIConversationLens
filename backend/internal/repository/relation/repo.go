// Package relation 提供 question_relations 的写入（M1 只写 related，不开放查询接口）。
package relation

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是问题关联仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// UpsertRelated 幂等写入一条有向 related 关联（uk_rel 冲突时不重复写、不改原行）。
// source != target 由调用方保证；confidence 写判定分数（DECIMAL(4,3)）。
func (r *Repo) UpsertRelated(ctx context.Context, userID, sourceID, targetID uint64, score float64, now time.Time) error {
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO question_relations
			(user_id, source_question_id, target_question_id, relation_type, confidence, source, created_at)
		VALUES (?, ?, ?, ?, ?, 'auto', ?)
		ON DUPLICATE KEY UPDATE id = id`,
		userID, sourceID, targetID, model.RelationRelated, score, now).Error
}
