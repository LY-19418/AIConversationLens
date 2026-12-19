// Package handler 承载 HTTP 入口，只做解析、校验与调用 service。
package handler

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/response"
	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/db"
	"github.com/ai-conversation-lens/backend/internal/migrate"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"gorm.io/gorm"
)

// Health 实现 A-01/A-02。
type Health struct {
	DB         *gorm.DB
	Cfg        config.Config
	MigrateDir string
	Version    string
	Commit     string
	// WorkerStatus 由装配层注入；返回 running / paused / disabled。
	// 为 nil 时退回配置推断（worker 未启用 = disabled）。
	WorkerStatus func() string
	// AIConfigured 由装配层注入：报告实际生效的 AI 管线是否可用。
	// 为 nil 时退回 Cfg.AI.Configured()；真实管线构造失败回退 Mock 时返回 false，
	// 从而按 A-02 返回 degraded。
	AIConfigured func() bool
}

// Live 返回进程存活状态，不查库。
func (h *Health) Live(c *gin.Context) {
	response.OK(c, gin.H{
		"status":  "ok",
		"version": h.Version,
		"commit":  h.Commit,
		"now":     time.Now().Format(time.RFC3339),
	})
}

// Ready 检查 DB、迁移版本与 AI 配置；不实际调用模型。
// 与 docs/03 A-02 表一致：DB 与迁移就绪，但 AI 未配置或 worker 未运行
// （paused/disabled）时为 degraded，HTTP 仍 200、code=0。
func (h *Health) Ready(c *gin.Context) {
	worker := h.workerState()
	aiConfigured := h.aiConfigured()
	data := gin.H{
		"status":        readyStatus(aiConfigured, worker),
		"db":            "up",
		"migration":     "",
		"ai_configured": aiConfigured,
		"worker":        worker,
	}

	if h.DB == nil {
		data["status"] = "not_ready"
		data["db"] = "down"
		response.Abort(c, apperr.New(apperr.CodeNotReady))
		return
	}
	current, expected, upToDate, err := migrate.Status(h.DB, h.MigrateDir)
	if err != nil || db.Ping(h.DB) != nil {
		data["status"] = "not_ready"
		data["db"] = "down"
		response.Abort(c, apperr.New(apperr.CodeNotReady))
		return
	}
	data["migration"] = current
	if expected != "" && !upToDate {
		data["status"] = "not_ready"
		data["expected_migration"] = expected
		response.Abort(c, apperr.New(apperr.CodeNotReady))
		return
	}
	response.OK(c, data)
}

func (h *Health) aiConfigured() bool {
	if h.AIConfigured != nil {
		return h.AIConfigured()
	}
	return h.Cfg.AI.Configured()
}

func (h *Health) workerState() string {
	if h.WorkerStatus != nil {
		return h.WorkerStatus()
	}
	if h.Cfg.Queue.WorkerEnabled {
		return "running"
	}
	return "disabled"
}

// readyStatus 计算 DB 与迁移之外的就绪状态，对齐 docs/03 A-02：
// AI 未配置或 worker 未运行（paused/disabled）都只降级为 degraded，HTTP 仍 200、code=0。
func readyStatus(aiConfigured bool, worker string) string {
	if !aiConfigured || worker != "running" {
		return "degraded"
	}
	return "ready"
}
