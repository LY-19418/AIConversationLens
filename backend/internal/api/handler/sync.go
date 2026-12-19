package handler

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	syncsvc "github.com/ai-conversation-lens/backend/internal/service/sync"
)

// Sync 实现 A-03。
type Sync struct {
	svc    *syncsvc.Service
	UserID uint64
}

// NewSync 构造同步 handler。
func NewSync(svc *syncsvc.Service, userID uint64) *Sync {
	return &Sync{svc: svc, UserID: userID}
}

// Handle 读取原始请求体（用于 canonical JSON 哈希）并交给 service。
func (h *Sync) Handle(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, apperr.New(apperr.CodeDatabase).WithMessage("数据库尚未就绪"))
		return
	}
	key := c.GetHeader("Idempotency-Key")

	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			response.Fail(c, apperr.New(apperr.CodeBodyTooLarge))
			return
		}
		response.Fail(c, apperr.New(apperr.CodeInvalidParam).WithCause(err))
		return
	}
	if len(raw) == 0 {
		response.Fail(c, apperr.New(apperr.CodeMalformedJSON))
		return
	}

	data, err := h.svc.Sync(c.Request.Context(), h.UserID, key, raw)
	if err != nil {
		e := apperr.From(err)
		if e.Code == apperr.CodeSyncInProgress {
			c.Header("Retry-After", "2")
		}
		response.Fail(c, e)
		return
	}
	response.OK(c, data)
}

// parseIDParam 解析路径中的无符号整数 id。
func parseIDParam(c *gin.Context, name string) (uint64, bool) {
	raw := c.Param(name)
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		response.Fail(c, apperr.NewDetail(apperr.CodeInvalidParam, name, "必须为正整数"))
		return 0, false
	}
	return id, true
}
