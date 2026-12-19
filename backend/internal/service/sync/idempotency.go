package sync

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// beginBatch 处理 Idempotency-Key：
//   - 同键同体、24h 内已完成 → 原样重放（idempotent_replay=true）
//   - 同键异体 → 30010
//   - 同键仍在处理中 → 30015
//   - 记录过期 → 视为新请求，重置该行后继续
//
// 返回 (batch, replayData, err)。replayData 非空时直接返回给调用方。
func (s *Service) beginBatch(ctx context.Context, userID uint64, key, requestHash string) (*model.SyncBatch, *dto.SyncData, error) {
	now := time.Now().UTC()

	for attempt := 0; attempt < 2; attempt++ {
		b, err := s.batches.GetByKey(ctx, userID, key)
		switch {
		case err == nil:
			if now.After(b.ExpiresAt) {
				// 超过 24h：视为新请求，允许复用同键并写入新内容。
				if err := s.batches.Reset(ctx, b.ID, requestHash); err != nil {
					return nil, nil, apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				b.Status = model.BatchProcessing
				b.ExpiresAt = now.Add(24 * time.Hour)
				return b, nil, nil
			}
			if b.RequestHash != requestHash {
				return nil, nil, apperr.New(apperr.CodeIdempotencyReuse)
			}
			switch b.Status {
			case model.BatchCompleted:
				data, err := decodeReplay(b)
				if err != nil {
					return nil, nil, err
				}
				return b, data, nil
			case model.BatchProcessing:
				return nil, nil, apperr.New(apperr.CodeSyncInProgress)
			case model.BatchFailed:
				if err := s.batches.Reset(ctx, b.ID, requestHash); err != nil {
					return nil, nil, apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				b.Status = model.BatchProcessing
				return b, nil, nil
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
			b = &model.SyncBatch{
				UserID:          userID,
				ClientRequestID: key,
				RequestHash:     requestHash,
				Status:          model.BatchProcessing,
			}
			if err := s.batches.CreateProcessing(ctx, b); err != nil {
				if isDuplicateKey(err) {
					continue // 并发同键，回到循环重新读取状态
				}
				return nil, nil, apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			return b, nil, nil
		default:
			return nil, nil, apperr.New(apperr.CodeDatabase).WithCause(err)
		}
	}
	return nil, nil, apperr.New(apperr.CodeSyncInProgress)
}

func decodeReplay(b *model.SyncBatch) (*dto.SyncData, error) {
	if b.ResponseBody == nil || *b.ResponseBody == "" {
		return nil, apperr.New(apperr.CodeInternal).WithMessage("幂等记录缺少响应体")
	}
	var data dto.SyncData
	if err := json.Unmarshal([]byte(*b.ResponseBody), &data); err != nil {
		return nil, apperr.New(apperr.CodeInternal).WithCause(err)
	}
	data.IdempotentReplay = true
	return &data, nil
}
