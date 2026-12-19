// Package router 注册路由与中间件。中间件顺序：请求 ID → 恢复 → 日志 → CORS → 请求体限制。
package router

import (
	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/handler"
	"github.com/ai-conversation-lens/backend/internal/api/middleware"
	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// Deps 是路由需要的 handler 集合。
type Deps struct {
	Config       config.Config
	Health       *handler.Health
	Sync         *handler.Sync
	Conversation *handler.Conversation
	Question     *handler.Question
	Category     *handler.Category
	Job          *handler.Job
	Overview     *handler.Overview
}

// New 构造 gin.Engine。
func New(d Deps) *gin.Engine {
	if d.Config.Server.Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	e := gin.New()
	e.Use(
		middleware.RequestID(),
		middleware.Recover(),
		middleware.Logger(),
		middleware.CORS(d.Config.CORS.AllowedOrigins),
		middleware.BodyLimit(8<<20),
	)

	e.GET("/health", d.Health.Live)
	e.GET("/health/ready", d.Health.Ready)

	v1 := e.Group("/api/v1")
	v1.Use(middleware.Auth(d.Config.Auth.ExtensionToken))
	{
		v1.POST("/conversations/sync", d.Sync.Handle)
		v1.GET("/conversations", d.Conversation.List)
		v1.GET("/conversations/:id", d.Conversation.Detail)
		v1.GET("/conversations/:id/messages", d.Conversation.Messages)
		v1.GET("/questions", d.Question.List)
		v1.GET("/questions/:id", d.Question.Detail)
		v1.PATCH("/questions/:id", d.Question.Update)
		v1.DELETE("/questions/:id", d.Question.Delete)
		v1.POST("/questions/:id/resplit", d.Question.Resplit)
		v1.POST("/questions/:id/occurrences/:occurrence_id/detach", d.Question.Detach)
		v1.POST("/questions/:id/occurrences/:occurrence_id/relink", d.Question.Relink)
		v1.GET("/categories", d.Category.Tree)
		v1.POST("/categories", d.Category.Create)
		v1.PATCH("/categories/:id", d.Category.Update)
		v1.DELETE("/categories/:id", d.Category.Delete)
		v1.GET("/jobs", d.Job.List)
		v1.GET("/jobs/:id", d.Job.Detail)
		v1.POST("/jobs/:id/retry", d.Job.Retry)
		v1.GET("/overview", d.Overview.Get)
	}

	e.NoRoute(func(c *gin.Context) {
		response.Fail(c, apperr.New(apperr.CodeNotFound))
	})
	return e
}
