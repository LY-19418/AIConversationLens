package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// errEmptyBody 表示请求体为空；调用方决定是 10001 还是允许（如 A-12 的可选 body）。
var errEmptyBody = errors.New("handler: empty body")

// decodeOptionalJSON 读取并解析 JSON 请求体。空体返回 errEmptyBody，语法错误返回 10002。
func decodeOptionalJSON(c *gin.Context, out any) error {
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return apperr.New(apperr.CodeBodyTooLarge)
		}
		return apperr.New(apperr.CodeMalformedJSON).WithCause(err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return errEmptyBody
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return apperr.New(apperr.CodeMalformedJSON).WithCause(err)
	}
	return nil
}
