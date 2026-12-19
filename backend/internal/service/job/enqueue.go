// Package job 提供任务入队与聚合态维护的用例封装。
package job

import (
	"context"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/model"
	repo "github.com/ai-conversation-lens/backend/internal/repository/job"
)

// Enqueuer 负责按区间幂等入队 split 任务。
type Enqueuer struct{ repo *repo.Repo }

// NewEnqueuer 构造入队器。
func NewEnqueuer(db *gorm.DB) *Enqueuer {
	return &Enqueuer{repo: repo.New(db)}
}

// EnqueueSplit 入队一个 split 任务。同会话同区间已存在时返回已有任务。
// 返回值 created 表示本次是否真的新建，用于决定是否把会话 split_state 置为 queued。
func (e *Enqueuer) EnqueueSplit(ctx context.Context, userID, conversationID uint64, fromSeq, toSeq int) (*model.SplitJob, bool, error) {
	return e.repo.Enqueue(ctx, &model.SplitJob{
		UserID:         userID,
		ConversationID: conversationID,
		JobType:        model.JobSplit,
		Status:         model.JobQueued,
		Priority:       5,
		FromSeqNo:      fromSeq,
		ToSeqNo:        toSeq,
	})
}

// EnqueueTitleRefresh 幂等入队一个标题刷新任务（消息编辑触发，docs/03 4.4.8）。
// 同会话同区间同 job_type 进行中复用；终态则重置为 queued（attempt=0，清 error/lease/时间/stats）。
func (e *Enqueuer) EnqueueTitleRefresh(ctx context.Context, userID, conversationID uint64, fromSeq, toSeq int) (*model.SplitJob, bool, error) {
	return e.repo.EnqueueTitleRefresh(ctx, &model.SplitJob{
		UserID:         userID,
		ConversationID: conversationID,
		JobType:        model.JobTitleRefresh,
		Status:         model.JobQueued,
		Priority:       5,
		FromSeqNo:      fromSeq,
		ToSeqNo:        toSeq,
		MaxAttempts:    3,
	})
}

// MarkQueued 把会话的拆分聚合态置为 queued。
func (e *Enqueuer) MarkQueued(ctx context.Context, conversationID uint64) error {
	return e.repo.UpdateSplitState(ctx, conversationID, model.SplitQueued)
}
