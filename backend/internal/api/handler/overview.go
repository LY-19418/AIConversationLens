package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	ovsvc "github.com/ai-conversation-lens/backend/internal/service/overview"
)

// Overview 实现 A-20。
type Overview struct {
	svc    *ovsvc.Service
	UserID uint64
}

// NewOverview 构造总览 handler。
func NewOverview(svc *ovsvc.Service, userID uint64) *Overview {
	return &Overview{svc: svc, UserID: userID}
}

// Get 实现 A-20：GET /overview，只读、不改变任何状态。
func (h *Overview) Get(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	data, err := h.svc.Get(c.Request.Context(), h.UserID)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, data)
}
