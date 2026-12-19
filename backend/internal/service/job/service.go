package job

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"github.com/ai-conversation-lens/backend/internal/pkg/pagination"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
)

// Service 实现 A-17 任务状态、A-18 任务列表与 A-19 人工重试。
type Service struct {
	db   *gorm.DB
	repo *jobrepo.Repo
}

// NewService 用数据库句柄构造任务服务。
func NewService(db *gorm.DB) *Service {
	return &Service{db: db, repo: jobrepo.New(db)}
}

// ListQuery 是 A-18 的查询参数（handler 解析原始值，service 做语义校验）。
type ListQuery struct {
	ConversationID *uint64
	Statuses       []string
	Cursor         string
	PageSize       int
}

// Detail 实现 A-17：查单个任务，不存在返回 30012。
func (s *Service) Detail(ctx context.Context, userID, id uint64) (*dto.JobDetail, error) {
	j, err := s.repo.GetByID(ctx, userID, id)
	if err != nil {
		if jobrepo.ErrNotFound(err) {
			return nil, apperr.New(apperr.CodeJobNotFound).WithMessage("任务不存在")
		}
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	out := JobToDetail(j)
	return &out, nil
}

// List 实现 A-18：按 conversation_id / status 过滤，created_at DESC, id DESC 游标分页。
// 返回 items、满足过滤的总数（仅第一页由 handler 输出）、下一页游标、has_more。
func (s *Service) List(ctx context.Context, userID uint64, q ListQuery) ([]dto.JobDetail, int64, *string, bool, error) {
	items := []dto.JobDetail{}
	if q.PageSize == 0 {
		q.PageSize = pagination.DefaultPageSize
	}
	if q.PageSize < 1 || q.PageSize > pagination.MaxPageSize {
		return nil, 0, nil, false, apperr.New(apperr.CodeBadPagination)
	}

	statuses := make([]model.JobStatus, 0, len(q.Statuses))
	seen := map[model.JobStatus]bool{}
	for _, raw := range q.Statuses {
		st := model.JobStatus(strings.TrimSpace(raw))
		if !validJobStatus(st) {
			return nil, 0, nil, false, apperr.NewDetail(apperr.CodeInvalidParam, "status",
				"仅支持 queued / running / succeeded / partial / failed / skipped / canceled")
		}
		if !seen[st] {
			seen[st] = true
			statuses = append(statuses, st)
		}
	}

	filter := jobrepo.ListFilter{
		UserID:         userID,
		ConversationID: q.ConversationID,
		Statuses:       statuses,
		PageSize:       q.PageSize,
	}
	if q.Cursor != "" {
		cur, err := pagination.Decode(q.Cursor)
		if err != nil {
			return nil, 0, nil, false, apperr.New(apperr.CodeBadPagination)
		}
		at := cur.Time()
		filter.CursorTime = &at
		filter.CursorID = cur.ID
	}

	rows, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, 0, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	hasMore := len(rows) > q.PageSize
	if hasMore {
		rows = rows[:q.PageSize]
	}
	var next *string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		c := pagination.Encode(last.CreatedAt.UTC(), int64(last.ID))
		next = &c
	}
	for i := range rows {
		items = append(items, JobToDetail(&rows[i]))
	}

	var total int64
	if q.Cursor == "" {
		total, err = s.repo.Count(ctx, filter)
		if err != nil {
			return nil, 0, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
		}
	}
	return items, total, next, hasMore, nil
}

// Retry 实现 A-19：仅 failed|partial 可重置为 queued；queued|running 幂等返回当前 job。
// 同一事务内行锁串行化，重复调用不重复入队、不修改计数。
func (s *Service) Retry(ctx context.Context, userID, id uint64) (*dto.JobRetryData, error) {
	var out dto.JobRetryData
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := jobrepo.New(tx)
		j, err := repo.LockByID(ctx, userID, id)
		if err != nil {
			if jobrepo.ErrNotFound(err) {
				return apperr.New(apperr.CodeJobNotFound).WithMessage("任务不存在")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		if j.Status == model.JobQueued || j.Status == model.JobRunning {
			out = dto.JobRetryData{Idempotent: true, Job: JobToDetail(j)}
			return nil
		}
		if j.Status != model.JobFailed && j.Status != model.JobPartial {
			return apperr.New(apperr.CodeJobNotRetryable)
		}

		now := time.Now().UTC()
		if err := repo.ResetForRetry(ctx, j.ID, now); err != nil {
			if errors.Is(err, jobrepo.ErrNotRetryable) {
				return apperr.New(apperr.CodeJobNotRetryable)
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if err := repo.UpdateSplitState(ctx, j.ConversationID, model.SplitQueued); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		fresh, err := repo.GetByID(ctx, userID, j.ID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		out = dto.JobRetryData{Idempotent: false, Job: JobToDetail(fresh)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// JobToDetail 把任务行映射为 A-17 的 job 对象（A-17/A-18/A-19 共用同一口径）。
func JobToDetail(j *model.SplitJob) dto.JobDetail {
	return dto.JobDetail{
		ID:             j.ID,
		ConversationID: j.ConversationID,
		JobType:        string(j.JobType),
		Status:         string(j.Status),
		Attempt:        int(j.Attempt),
		MaxAttempts:    int(j.MaxAttempts),
		FromSeqNo:      j.FromSeqNo,
		ToSeqNo:        j.ToSeqNo,
		ErrorCode:      j.ErrorCode,
		ErrorMessage:   j.ErrorMessage,
		Provider:       j.Provider,
		Model:          j.Model,
		PromptVersion:  j.PromptVersion,
		SkillVersion:   j.SkillVersion,
		Stats:          statsJSON(j.Stats),
		CreatedAt:      j.CreatedAt.UTC(),
		StartedAt:      j.StartedAt,
		FinishedAt:     j.FinishedAt,
		DurationMS:     j.DurationMS,
		CanRetry:       CanRetry(j.Status),
	}
}

// CanRetry 按 docs/03 A-17：status IN ('failed','partial')。
func CanRetry(status model.JobStatus) bool {
	return status == model.JobFailed || status == model.JobPartial
}

func validJobStatus(st model.JobStatus) bool {
	switch st {
	case model.JobQueued, model.JobRunning, model.JobSucceeded,
		model.JobPartial, model.JobFailed, model.JobSkipped, model.JobCanceled:
		return true
	}
	return false
}

func statsJSON(raw []byte) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return nil
	}
	return append(json.RawMessage(nil), trimmed...)
}
