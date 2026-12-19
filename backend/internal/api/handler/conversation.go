package handler

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"github.com/ai-conversation-lens/backend/internal/pkg/pagination"
	"github.com/ai-conversation-lens/backend/internal/pkg/textnorm"
	convsvc "github.com/ai-conversation-lens/backend/internal/service/conversation"
)

// Conversation 实现 A-04/A-05/A-06。
type Conversation struct {
	svc    *convsvc.Service
	UserID uint64
}

// NewConversation 构造会话 handler。
func NewConversation(svc *convsvc.Service, userID uint64) *Conversation {
	return &Conversation{svc: svc, UserID: userID}
}

// List 实现 A-04。
func (h *Conversation) List(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	pageSize, err := pagination.ParsePageSize(c.Query("page_size"))
	if err != nil {
		response.Fail(c, apperr.New(apperr.CodeBadPagination))
		return
	}

	q := convsvc.ListQuery{
		Query:        strings.TrimSpace(c.Query("q")),
		PlatformCode: strings.TrimSpace(c.Query("platform")),
		SyncState:    strings.TrimSpace(c.Query("sync_state")),
		Cursor:       strings.TrimSpace(c.Query("cursor")),
		PageSize:     pageSize,
	}
	if textnorm.RuneCount(q.Query) > 100 {
		response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "q", "不能超过 100 个字符"))
		return
	}

	if raw := strings.TrimSpace(c.Query("from")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "from", "必须是 RFC3339 时间"))
			return
		}
		q.From = &t
	}
	if raw := strings.TrimSpace(c.Query("to")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "to", "必须是 RFC3339 时间"))
			return
		}
		q.To = &t
	}
	if q.SyncState != "" && !validSyncState(q.SyncState) {
		response.Fail(c, apperr.NewDetail(apperr.CodeUnsupported, "sync_state", "不支持的同步状态"))
		return
	}
	if raw := strings.TrimSpace(c.Query("has_questions")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "has_questions", "必须是布尔值"))
			return
		}
		q.HasQuestions = &b
	}

	items, summary, next, hasMore, err := h.svc.List(c.Request.Context(), h.UserID, q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	page := response.Page{PageSize: pageSize, NextCursor: next, HasMore: hasMore}
	if q.Cursor == "" {
		total := summary.Total
		page.Total = &total
	}
	response.PageOKWithSummary(c, items, summary, page)
}

// Detail 实现 A-05。
func (h *Conversation) Detail(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	data, err := h.svc.Detail(c.Request.Context(), h.UserID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

// Messages 实现 A-06。
func (h *Conversation) Messages(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	pageSize, err := pagination.ParsePageSize(c.Query("page_size"))
	if err != nil {
		response.Fail(c, apperr.New(apperr.CodeBadPagination))
		return
	}

	var afterSeq, beforeSeq *int
	if raw := strings.TrimSpace(c.Query("after_seq")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < -1 {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "after_seq", "必须是不小于 -1 的整数"))
			return
		}
		afterSeq = &n
	}
	if raw := strings.TrimSpace(c.Query("before_seq")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "before_seq", "必须是非负整数"))
			return
		}
		beforeSeq = &n
	}

	items, hasMore, err := h.svc.Messages(c.Request.Context(), h.UserID, id, afterSeq, beforeSeq, pageSize)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.PageOK(c, items, response.Page{PageSize: pageSize, HasMore: hasMore})
}

var _ = dto.ConversationItem{}

func validSyncState(v string) bool {
	switch v {
	case "pending", "syncing", "synced", "partial", "failed":
		return true
	}
	return false
}
