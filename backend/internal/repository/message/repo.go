// Package message 提供消息表的数据访问，负责批量查重、插入与覆盖。
package message

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是消息仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// WithDB 返回绑定到指定事务的副本。
func (r *Repo) WithDB(db *gorm.DB) *Repo { return &Repo{db: db} }

// ByDedupeKeys 返回 dedupe_key → 已有消息。
func (r *Repo) ByDedupeKeys(ctx context.Context, conversationID uint64, keys []string) (map[string]model.Message, error) {
	out := make(map[string]model.Message, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	var rows []model.Message
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND dedupe_key IN ?", conversationID, keys).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, m := range rows {
		out[m.DedupeKey] = m
	}
	return out, nil
}

// InsertBatch 批量插入；任一唯一键冲突返回错误，由 service 决定重试。
func (r *Repo) InsertBatch(ctx context.Context, rows []model.Message) error {
	if len(rows) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Create(&rows).Error
}

// UpdateContent 覆盖正文相关列，保留 seq_no 不变。
func (r *Repo) UpdateContent(ctx context.Context, id uint64, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	fields["updated_at"] = time.Now().UTC()
	return r.db.WithContext(ctx).Model(&model.Message{}).Where("id = ?", id).Updates(fields).Error
}

// ListRange 返回 [fromSeq, toSeq] 内的消息，按 seq 升序（含两端）。
func (r *Repo) ListRange(ctx context.Context, conversationID uint64, fromSeq, toSeq int) ([]model.Message, error) {
	var rows []model.Message
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND seq_no >= ? AND seq_no <= ?", conversationID, fromSeq, toSeq).
		Order("seq_no ASC").Find(&rows).Error
	return rows, err
}

// ListBefore 返回 seqNo 之前最近 limit 条消息，按 seq 升序（用于重叠上下文）。
func (r *Repo) ListBefore(ctx context.Context, conversationID uint64, seqNo, limit int) ([]model.Message, error) {
	var rows []model.Message
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND seq_no < ?", conversationID, seqNo).
		Order("seq_no DESC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, nil
}

// ListPage 按 seq 游标读取消息。
// afterSeq >= 0 时取 seq_no > afterSeq 升序；beforeSeq >= 0 时取 seq_no < beforeSeq 降序后再翻转。
func (r *Repo) ListPage(ctx context.Context, conversationID uint64, afterSeq, beforeSeq *int, limit int) ([]model.Message, bool, error) {
	q := r.db.WithContext(ctx).Where("conversation_id = ?", conversationID)

	descending := false
	if beforeSeq != nil && *beforeSeq >= 0 {
		q = q.Where("seq_no < ?", *beforeSeq).Order("seq_no DESC").Limit(limit + 1)
		descending = true
	} else {
		after := -1
		if afterSeq != nil {
			after = *afterSeq
		}
		q = q.Where("seq_no > ?", after).Order("seq_no ASC").Limit(limit + 1)
	}

	var rows []model.Message
	if err := q.Find(&rows).Error; err != nil {
		return nil, false, err
	}

	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	if descending {
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	return rows, hasMore, nil
}
