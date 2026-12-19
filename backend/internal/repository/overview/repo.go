// Package overview 提供 A-20 总览计数的只读聚合查询。
package overview

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// Repo 是总览仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// Row 是一条聚合查询的结果，字段口径与 docs/03 A-20 一一对应。
type Row struct {
	ConversationCount  int64      `gorm:"column:conversation_count"`
	QuestionCount      int64      `gorm:"column:question_count"`
	ProcessingCount    int64      `gorm:"column:processing_count"`
	NeedsRetryCount    int64      `gorm:"column:needs_retry_count"`
	SyncPendingCount   int64      `gorm:"column:sync_pending_count"`
	SyncSyncingCount   int64      `gorm:"column:sync_syncing_count"`
	SyncFailedCount    int64      `gorm:"column:sync_failed_count"`
	SyncPartialCount   int64      `gorm:"column:sync_partial_count"`
	IncompleteCount    int64      `gorm:"column:incomplete_count"`
	UncategorizedCount int64      `gorm:"column:uncategorized_count"`
	LastSyncedAt       *time.Time `gorm:"column:last_synced_at"`
}

// Overview 用单条 SELECT 取当前用户的全局计数与最近成功同步时间。
// processing_count 按 conversations.split_state 统计去重会话数（docs/03 A-20）。
// uncategorized_count 按 primary_category_id = 该用户「未分类」目录 id 统计。
func (r *Repo) Overview(ctx context.Context, userID uint64) (Row, error) {
	const query = `
SELECT
  (SELECT COUNT(*) FROM conversations WHERE user_id = ?) AS conversation_count,
  (SELECT COUNT(*) FROM questions WHERE user_id = ?) AS question_count,
  (SELECT COUNT(*) FROM conversations WHERE user_id = ? AND split_state IN ('queued','running')) AS processing_count,
  (SELECT COUNT(*) FROM questions WHERE user_id = ? AND status = 'needs_retry') AS needs_retry_count,
  (SELECT COUNT(*) FROM conversations WHERE user_id = ? AND sync_state = 'pending') AS sync_pending_count,
  (SELECT COUNT(*) FROM conversations WHERE user_id = ? AND sync_state = 'syncing') AS sync_syncing_count,
  (SELECT COUNT(*) FROM conversations WHERE user_id = ? AND sync_state = 'failed') AS sync_failed_count,
  (SELECT COUNT(*) FROM conversations WHERE user_id = ? AND sync_state = 'partial') AS sync_partial_count,
  (SELECT COUNT(*) FROM questions WHERE user_id = ? AND has_incomplete_occurrence = 1) AS incomplete_count,
  (SELECT COUNT(*) FROM questions
     WHERE user_id = ?
       AND primary_category_id = (
         SELECT id FROM categories WHERE user_id = ? AND is_system = 1 ORDER BY id ASC LIMIT 1
       )) AS uncategorized_count,
  (SELECT MAX(last_synced_at) FROM conversations WHERE user_id = ?) AS last_synced_at`

	var row Row
	err := r.db.WithContext(ctx).Raw(query,
		userID, userID, userID, userID, userID, userID, userID, userID, userID, userID, userID, userID,
	).Scan(&row).Error
	return row, err
}
