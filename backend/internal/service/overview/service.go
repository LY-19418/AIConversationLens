// Package overview 实现 A-20 全局总览的只读用例。
package overview

import (
	"context"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	ovrepo "github.com/ai-conversation-lens/backend/internal/repository/overview"
)

// Service 是总览只读服务。
type Service struct {
	repo *ovrepo.Repo
}

// NewService 用数据库句柄构造服务。
func NewService(db *gorm.DB) *Service {
	return &Service{repo: ovrepo.New(db)}
}

// Get 返回 A-20 的 data：只读、不改变任何状态，字段不增不减。
func (s *Service) Get(ctx context.Context, userID uint64) (*dto.OverviewData, error) {
	row, err := s.repo.Overview(ctx, userID)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	return &dto.OverviewData{
		ConversationCount:  row.ConversationCount,
		QuestionCount:      row.QuestionCount,
		ProcessingCount:    row.ProcessingCount,
		NeedsRetryCount:    row.NeedsRetryCount,
		SyncPendingCount:   row.SyncPendingCount,
		SyncSyncingCount:   row.SyncSyncingCount,
		SyncFailedCount:    row.SyncFailedCount,
		SyncPartialCount:   row.SyncPartialCount,
		IncompleteCount:    row.IncompleteCount,
		UncategorizedCount: row.UncategorizedCount,
		LastSyncedAt:       row.LastSyncedAt,
	}, nil
}
