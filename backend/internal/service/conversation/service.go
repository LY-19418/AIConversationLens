// Package conversation 实现 A-04/A-05/A-06 只读用例。
package conversation

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"github.com/ai-conversation-lens/backend/internal/pkg/pagination"
	convrepo "github.com/ai-conversation-lens/backend/internal/repository/conversation"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
	msgrepo "github.com/ai-conversation-lens/backend/internal/repository/message"
)

// ListQuery 是 A-04 的已校验查询参数。
type ListQuery struct {
	Query        string
	PlatformCode string
	From         *time.Time
	To           *time.Time
	SyncState    string
	HasQuestions *bool
	Cursor       string
	PageSize     int
}

// Service 是会话只读服务。
type Service struct {
	conv *convrepo.Repo
	msg  *msgrepo.Repo
	jobs *jobrepo.Repo
}

// NewService 用数据库句柄构造服务。
func NewService(db *gorm.DB) *Service {
	return &Service{
		conv: convrepo.New(db),
		msg:  msgrepo.New(db),
		jobs: jobrepo.New(db),
	}
}

// List 返回会话列表、筛选统计与下一页游标。
func (s *Service) List(ctx context.Context, userID uint64, q ListQuery) ([]dto.ConversationItem, convrepo.Summary, *string, bool, error) {
	items := []dto.ConversationItem{}
	var summary convrepo.Summary

	filter := convrepo.Filter{
		UserID:       userID,
		Query:        q.Query,
		From:         q.From,
		To:           q.To,
		SyncState:    q.SyncState,
		HasQuestions: q.HasQuestions,
		PageSize:     q.PageSize,
	}
	if q.PlatformCode != "" {
		platform, err := s.conv.PlatformByCode(ctx, q.PlatformCode)
		if err != nil {
			if convrepo.ErrNotFound(err) {
				return nil, summary, nil, false, apperr.NewDetail(apperr.CodeUnsupported, "platform", "平台不存在")
			}
			return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if !platform.Enabled {
			return nil, summary, nil, false, apperr.NewDetail(apperr.CodeUnsupported, "platform", "该平台适配器尚未启用")
		}
		filter.PlatformID = &platform.ID
	}
	if q.Cursor != "" {
		cur, err := pagination.Decode(q.Cursor)
		if err != nil {
			return nil, summary, nil, false, apperr.New(apperr.CodeBadPagination)
		}
		t := cur.Time()
		filter.CursorTime = &t
		filter.CursorID = cur.ID
	}

	rows, err := s.conv.List(ctx, filter)
	if err != nil {
		return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	hasMore := len(rows) > q.PageSize
	if hasMore {
		rows = rows[:q.PageSize]
	}

	var next *string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		at := last.CreatedAt
		if last.LastMessageAt != nil {
			at = *last.LastMessageAt
		}
		c := pagination.Encode(at, int64(last.ID))
		next = &c
	}

	summary, err = s.conv.Stats(ctx, filter)
	if err != nil {
		return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	for _, r := range rows {
		title := r.Title
		if title == "" {
			title = "未命名会话"
		}
		items = append(items, dto.ConversationItem{
			ID:                r.ID,
			Platform:          r.PlatformCode,
			Title:             title,
			URL:               r.URL,
			MessageCount:      int64(r.MessageCount),
			QuestionCount:     r.QuestionCount,
			LastMessageAt:     r.LastMessageAt,
			LastSyncedAt:      r.LastSyncedAt,
			SyncState:         string(r.SyncState),
			SyncErrorCode:     r.SyncErrorCode,
			SplitState:        string(r.SplitState),
			IsPlatformDeleted: r.IsPlatformDeleted,
			CreatedAt:         r.CreatedAt,
		})
	}
	return items, summary, next, hasMore, nil
}

// Detail 返回会话详情、最近任务与问题 id。
func (s *Service) Detail(ctx context.Context, userID, id uint64) (*dto.ConversationDetail, error) {
	conv, err := s.conv.GetByID(ctx, userID, id)
	if err != nil {
		if convrepo.ErrNotFound(err) {
			return nil, apperr.New(apperr.CodeConversationGone)
		}
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	return s.detail(ctx, conv)
}

func (s *Service) detail(ctx context.Context, conv *model.Conversation) (*dto.ConversationDetail, error) {
	title := conv.Title
	if title == "" {
		title = "未命名会话"
	}
	platformCode := ""
	if p, err := s.conv.PlatformByID(ctx, conv.PlatformID); err == nil {
		platformCode = p.Code
	}
	qCount, err := s.conv.QuestionCount(ctx, conv.ID)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	out := &dto.ConversationDetail{
		ConversationItem: dto.ConversationItem{
			ID:                conv.ID,
			Platform:          platformCode,
			Title:             title,
			URL:               conv.URL,
			MessageCount:      int64(conv.MessageCount),
			QuestionCount:     qCount,
			LastMessageAt:     conv.LastMessageAt,
			LastSyncedAt:      conv.LastSyncedAt,
			SyncState:         string(conv.SyncState),
			SyncErrorCode:     conv.SyncErrorCode,
			SplitState:        string(conv.SplitState),
			IsPlatformDeleted: conv.IsPlatformDeleted,
			CreatedAt:         conv.CreatedAt,
		},
	}

	if conv.SyncErrorCode != nil {
		msg := ""
		if conv.SyncErrorMessage != nil {
			msg = *conv.SyncErrorMessage
		}
		out.SyncError = &dto.SyncError{Code: *conv.SyncErrorCode, Message: msg}
	}

	if j, err := s.jobs.LatestByConversation(ctx, conv.ID); err == nil {
		out.LatestJob = &dto.JobBrief{
			ID:           j.ID,
			JobType:      string(j.JobType),
			Status:       string(j.Status),
			Attempt:      int(j.Attempt),
			ErrorCode:    j.ErrorCode,
			ErrorMessage: j.ErrorMessage,
			CreatedAt:    j.CreatedAt,
			FinishedAt:   j.FinishedAt,
		}
	} else if !jobrepo.ErrNotFound(err) {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	ids, err := s.conv.QuestionIDs(ctx, conv.ID)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if ids == nil {
		ids = []uint64{}
	}
	out.QuestionIDs = ids
	return out, nil
}

// Messages 返回消息流；after_seq 与 before_seq 最多生效一个，before 优先。
func (s *Service) Messages(ctx context.Context, userID, conversationID uint64, afterSeq, beforeSeq *int, pageSize int) ([]dto.MessageItem, bool, error) {
	conv, err := s.conv.GetByID(ctx, userID, conversationID)
	if err != nil {
		if convrepo.ErrNotFound(err) {
			return nil, false, apperr.New(apperr.CodeConversationGone)
		}
		return nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	rows, hasMore, err := s.msg.ListPage(ctx, conv.ID, afterSeq, beforeSeq, pageSize)
	if err != nil {
		return nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	items := make([]dto.MessageItem, 0, len(rows))
	for _, m := range rows {
		items = append(items, dto.MessageItem{
			ID:            m.ID,
			SeqNo:         m.SeqNo,
			Role:          string(m.Role),
			Content:       m.Content,
			ContentFormat: string(m.ContentFormat),
			CharCount:     int(m.CharCount),
			MessageTime:   m.MessageTime,
			CollectedAt:   m.CollectedAt,
			IsIncomplete:  m.IsIncomplete,
			IsEdited:      m.EditedAt != nil,
		})
	}
	return items, hasMore, nil
}
