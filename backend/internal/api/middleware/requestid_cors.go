// Package middleware 提供鉴权、CORS、请求 ID、panic 恢复、访问日志与请求体限制。
package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/pkg/reqid"
)

// RequestID 生成或沿用 X-Request-Id，写入响应头与上下文。
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := strings.TrimSpace(c.GetHeader(reqid.Header))
		if id == "" || len(id) > 128 {
			id = reqid.New()
		}
		c.Set(reqid.GinKey(), id)
		c.Writer.Header().Set(reqid.Header, id)
		c.Next()
	}
}

// CORS 校验来源白名单。allowed 中的 "chrome-extension://*" 表示任意扩展来源。
func CORS(allowed []string) gin.HandlerFunc {
	exact := make(map[string]struct{}, len(allowed))
	allowExtensions := false
	for _, o := range allowed {
		o = strings.TrimSpace(o)
		if o == "chrome-extension://*" {
			allowExtensions = true
			continue
		}
		if o != "" {
			exact[o] = struct{}{}
		}
	}

	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin == "" {
			c.Next()
			return
		}

		ok := false
		if _, found := exact[origin]; found {
			ok = true
		}
		if !ok && allowExtensions && strings.HasPrefix(origin, "chrome-extension://") {
			ok = true
		}
		if !ok {
			abortForbidden(c)
			return
		}

		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Add("Vary", "Origin")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Request-Id")
		h.Set("Access-Control-Expose-Headers", "X-Request-Id")
		h.Set("Access-Control-Max-Age", "600")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
