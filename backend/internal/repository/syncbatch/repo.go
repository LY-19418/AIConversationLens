// Package syncbatch 提供 Idempotency-Key 幂等记录的读写。
package syncbatch

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是幂等记录仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// WithDB 返回绑定到事务的副本。
func (r *Repo) WithDB(db *gorm.DB) *Repo { return &Repo{db: db} }

// GetByKey 读取用户的幂等记录；不存在返回 gorm.ErrRecordNotFound。
func (r *Repo) GetByKey(ctx context.Context, userID uint64, key string) (*model.SyncBatch, error) {
	var b model.SyncBatch
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND client_request_id = ?", userID, key).
		Take(&b).Error
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// CreateProcessing 插入处理中记录。同键并发时唯一键冲突返回错误。
func (r *Repo) CreateProcessing(ctx context.Context, b *model.SyncBatch) error {
	now := time.Now().UTC()
	b.CreatedAt = now
	b.ExpiresAt = now.Add(24 * time.Hour)
	b.Status = model.BatchProcessing
	return r.db.WithContext(ctx).Create(b).Error
}

// Reset 把过期或失败的记录重置为处理中，用于 24h 后重放与失败重试。
func (r *Repo) Reset(ctx context.Context, id uint64, requestHash string) error {
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Model(&model.SyncBatch{}).Where("id = ?", id).Updates(map[string]any{
		"status":        model.BatchProcessing,
		"request_hash":  requestHash,
		"response_code": 0,
		"response_body": nil,
		"created_at":    now,
		"expires_at":    now.Add(24 * time.Hour),
	}).Error
}

// Complete 写入最终结果，供 24h 内原样重放。
func (r *Repo) Complete(ctx context.Context, id uint64, conversationID uint64, code int32, body string,
	received, inserted, updated, unchanged, rejected uint32) error {
	return r.db.WithContext(ctx).Model(&model.SyncBatch{}).Where("id = ?", id).Updates(map[string]any{
		"status":          model.BatchCompleted,
		"conversation_id": conversationID,
		"response_code":   code,
		"response_body":   body,
		"received_count":  received,
		"inserted_count":  inserted,
		"updated_count":   updated,
		"unchanged_count": unchanged,
		"rejected_count":  rejected,
	}).Error
}

// Fail 把记录标记为失败并保留业务码。
func (r *Repo) Fail(ctx context.Context, id uint64, code int32) error {
	return r.db.WithContext(ctx).Model(&model.SyncBatch{}).Where("id = ?", id).Updates(map[string]any{
		"status":        model.BatchFailed,
		"response_code": code,
	}).Error
}

// DeleteExpired 清理 24h 前的记录（可由定时任务调用）。
func (r *Repo) DeleteExpired(ctx context.Context, before time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Where("expires_at < ?", before.UTC()).Delete(&model.SyncBatch{})
	return res.RowsAffected, res.Error
}
