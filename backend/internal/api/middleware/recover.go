package middleware

import (
	"log"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// Recover 把 panic 转成 50001，堆栈只进服务端日志，绝不进响应体。
func Recover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("panic recovered: request_id=%s method=%s path=%s err=%v\n%s",
					response.RequestID(c), c.Request.Method, c.Request.URL.Path, r, debug.Stack())
				if !c.Writer.Written() {
					response.Abort(c, apperr.New(apperr.CodeInternal))
					return
				}
				c.Abort()
			}
		}()
		c.Next()
	}
}

// BodyLimit 限制请求体大小（默认 8MB）。超限返回 10006。
func BodyLimit(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.ContentLength > limit {
			response.Abort(c, apperr.New(apperr.CodeBodyTooLarge))
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}
