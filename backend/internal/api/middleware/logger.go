package middleware

import (
	"log"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/response"
)

// Logger 输出访问日志：方法、路径、状态、耗时、请求 ID。
// 不打印请求体、Token 与消息正文。
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		elapsed := time.Since(start)

		path := c.Request.URL.Path
		if raw := c.Request.URL.RawQuery; raw != "" {
			path += "?" + raw
		}
		log.Printf("access method=%s path=%s status=%d ms=%d request_id=%s",
			c.Request.Method, path, c.Writer.Status(), elapsed.Milliseconds(), response.RequestID(c))
	}
}
