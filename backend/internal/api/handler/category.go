package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catsvc "github.com/ai-conversation-lens/backend/internal/service/category"
)

// Category 实现 A-13。
type Category struct {
	svc    *catsvc.Service
	UserID uint64
}

// NewCategory 构造目录 handler。
func NewCategory(svc *catsvc.Service, userID uint64) *Category {
	return &Category{svc: svc, UserID: userID}
}

// Tree 实现 A-13。
func (h *Category) Tree(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	withImpact := false
	if raw := strings.TrimSpace(c.Query("with_impact")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "with_impact", "必须是布尔值"))
			return
		}
		withImpact = b
	}
	data, err := h.svc.Tree(c.Request.Context(), h.UserID, withImpact)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

// Create 实现 A-14。
func (h *Category) Create(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	var in dto.CategoryCreateRequest
	if err := decodeOptionalJSON(c, &in); err != nil {
		if errors.Is(err, errEmptyBody) {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "name", "目录名不能为空"))
			return
		}
		response.Fail(c, err)
		return
	}
	data, err := h.svc.Create(c.Request.Context(), h.UserID, in)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OKWithStatus(c, http.StatusCreated, data)
}

// Update 实现 A-15。
func (h *Category) Update(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var in dto.CategoryUpdateRequest
	if err := decodeOptionalJSON(c, &in); err != nil {
		if errors.Is(err, errEmptyBody) {
			response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "body", "至少提供一个要修改的字段"))
			return
		}
		response.Fail(c, err)
		return
	}
	data, err := h.svc.Update(c.Request.Context(), h.UserID, id, in)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}

// Delete 实现 A-16（级联删除，问题零删除）。
func (h *Category) Delete(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	if raw := strings.TrimSpace(c.Query("mode")); raw != "" {
		response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, "mode", "M1 只支持级联删除，不接受 mode 参数"))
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
