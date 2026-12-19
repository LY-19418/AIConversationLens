package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// Auth 校验 Authorization: Bearer <token>。
// Token 只保存 sha256，比较使用 constant-time，避免时序侧信道。
func Auth(token string) gin.HandlerFunc {
	sum := sha256.Sum256([]byte(token))
	expected := hex.EncodeToString(sum[:])

	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader("Authorization"))
		if raw == "" {
			response.Abort(c, apperr.New(apperr.CodeMissingToken))
			return
		}
		parts := strings.SplitN(raw, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			response.Abort(c, apperr.New(apperr.CodeInvalidToken))
			return
		}
		got := sha256.Sum256([]byte(strings.TrimSpace(parts[1])))
		gotHex := hex.EncodeToString(got[:])
		if subtle.ConstantTimeCompare([]byte(gotHex), []byte(expected)) != 1 {
			response.Abort(c, apperr.New(apperr.CodeInvalidToken))
			return
		}
		c.Next()
	}
}

func abortForbidden(c *gin.Context) {
	response.Abort(c, apperr.New(apperr.CodeOriginForbidden))
}
