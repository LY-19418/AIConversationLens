package handler

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"github.com/ai-conversation-lens/backend/internal/pkg/pagination"
	"github.com/ai-conversation-lens/backend/internal/pkg/textnorm"
	qsvc "github.com/ai-conversation-lens/backend/internal/service/question"
)

// Question 实现 A-08/A-09。
type Question struct {
	svc    *qsvc.Service
	UserID uint64
}

// NewQuestion 构造问题 handler。
func NewQuestion(svc *qsvc.Service, userID uint64) *Question {
	return &Question{svc: svc, UserID: userID}
}

// List 实现 A-08。
func (h *Question) List(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	pageSize, err := pagination.ParsePageSize(c.Query("page_size"))
	if err != nil {
		response.Fail(c, apperr.New(apperr.CodeBadPagination))
		return
	}

	q := qsvc.ListQuery{
		Query:    strings.TrimSpace(c.Query("q")),
		Cursor:   strings.TrimSpace(c.Query("cursor")),
		PageSize: pageSize,
		Sort:     strings.TrimSpace(c.Query("sort")),
	}
	if q.Sort == "" {
		q.Sort = "last_discussed_at"
	}
	if q.Sort != "last_discussed_at" && q.Sort != "created_at" {
		response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "sort", "仅支持 last_discussed_at 或 created_at"))
		return
	}
	if textnorm.RuneCount(q.Query) > 100 {
		response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "q", "不能超过 100 个字符"))
		return
	}

	if raw := strings.TrimSpace(c.Query("category_id")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "category_id", "必须是非负整数"))
			return
		}
		q.CategoryID = id
	}
	q.IncludeChildren = true
	if raw := strings.TrimSpace(c.Query("include_children")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "include_children", "必须是布尔值"))
			return
		}
		q.IncludeChildren = b
	}
	if raw := strings.TrimSpace(c.Query("uncategorized")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "uncategorized", "必须是布尔值"))
			return
		}
		q.Uncategorized = b
	}
	if raw := strings.TrimSpace(c.Query("display_status")); raw != "" {
		if !validDisplayStatus(raw) {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "display_status",
				"仅支持 processing / ready / needs_retry / incomplete"))
			return
		}
		q.DisplayStatus = raw
	}
	if raw := strings.TrimSpace(c.Query("conversation_id")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "conversation_id", "必须是正整数"))
			return
		}
		q.ConversationID = &id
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

// Detail 实现 A-09。
func (h *Question) Detail(c *gin.Context) {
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

// Update 实现 A-10（改标题 / 改分类）。
func (h *Question) Update(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var in dto.QuestionUpdateRequest
	if err := decodeOptionalJSON(c, &in); err != nil {
		if errors.Is(err, errEmptyBody) {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "body", "至少提供 title 或 category_ids 之一"))
			return
		}
		response.Fail(c, err)
		return
	}
	data, details, err := h.svc.Update(c.Request.Context(), h.UserID, id, in)
	if err != nil {
		response.Fail(c, err)
		return
	}
	if len(details) > 0 {
		response.OKWithDetails(c, data, details)
		return
	}
	response.OK(c, data)
}

// Delete 实现 A-11（删除索引，不动原始数据）。
func (h *Question) Delete(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	data, err := h.svc.Delete(c.Request.Context(), h.UserID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

// Resplit 实现 A-12（重新拆分该问题所在会话）。
func (h *Question) Resplit(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var in dto.QuestionResplitRequest
	if err := decodeOptionalJSON(c, &in); err != nil && !errors.Is(err, errEmptyBody) {
		response.Fail(c, err)
		return
	}
	data, err := h.svc.Resplit(c.Request.Context(), h.UserID, id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

// Detach 实现 A-22：把归并片段移出当前问题并新建独立问题。
func (h *Question) Detach(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	occurrenceID, ok := parseIDParam(c, "occurrence_id")
	if !ok {
		return
	}
	var in dto.QuestionDetachRequest
	if err := decodeOptionalJSON(c, &in); err != nil && !errors.Is(err, errEmptyBody) {
		response.Fail(c, err)
		return
	}
	data, err := h.svc.Detach(c.Request.Context(), h.UserID, id, occurrenceID, in)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

// Relink 实现 A-23：把片段并入另一个已存在问题（撤销移出或人工重新关联）。
func (h *Question) Relink(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	occurrenceID, ok := parseIDParam(c, "occurrence_id")
	if !ok {
		return
	}
	var in dto.QuestionRelinkRequest
	if err := decodeOptionalJSON(c, &in); err != nil {
		if errors.Is(err, errEmptyBody) {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "target_question_id", "必须为正整数"))
			return
		}
		// 字段类型不符属于参数错误（10001），语法错误仍是 10002。
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "target_question_id", "必须为正整数"))
			return
		}
		response.Fail(c, err)
		return
	}
	data, err := h.svc.Relink(c.Request.Context(), h.UserID, id, occurrenceID, in)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

func validDisplayStatus(v string) bool {
	switch v {
	case "processing", "ready", "needs_retry", "incomplete":
		return true
	}
	return false
}
