package handler

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"github.com/ai-conversation-lens/backend/internal/pkg/pagination"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
)

// Job 实现 A-17/A-18/A-19。
type Job struct {
	svc    *jobsvc.Service
	UserID uint64
}

// NewJob 构造任务 handler。
func NewJob(svc *jobsvc.Service, userID uint64) *Job {
	return &Job{svc: svc, UserID: userID}
}

// Detail 实现 A-17：GET /jobs/{id}。
func (h *Job) Detail(c *gin.Context) {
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

// List 实现 A-18：GET /jobs?conversation_id=&status=&status=&cursor=&page_size=。
func (h *Job) List(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	pageSize, err := pagination.ParsePageSize(c.Query("page_size"))
	if err != nil {
		response.Fail(c, apperr.New(apperr.CodeBadPagination))
		return
	}
	q := jobsvc.ListQuery{
		Statuses: c.QueryArray("status"),
		Cursor:   strings.TrimSpace(c.Query("cursor")),
		PageSize: pageSize,
	}
	if raw := strings.TrimSpace(c.Query("conversation_id")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "conversation_id", "必须是正整数"))
			return
		}
		q.ConversationID = &id
	}

	items, total, next, hasMore, err := h.svc.List(c.Request.Context(), h.UserID, q)
	if err != nil {
		response.Fail(c, err)
		return
	}
	page := response.Page{PageSize: pageSize, NextCursor: next, HasMore: hasMore}
	if q.Cursor == "" {
		t := total
		page.Total = &t
	}
	response.PageOK(c, items, page)
}

// Retry 实现 A-19：POST /jobs/{id}/retry。
func (h *Job) Retry(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	data, err := h.svc.Retry(c.Request.Context(), h.UserID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}
