// Command server 启动 AI Conversation Lens 后端。
package main

import (
	"context"
	"flag"
	"log"
	"os"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/handler"
	"github.com/ai-conversation-lens/backend/internal/api/router"
	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/db"
	"github.com/ai-conversation-lens/backend/internal/migrate"
	"github.com/ai-conversation-lens/backend/internal/server"
	catsvc "github.com/ai-conversation-lens/backend/internal/service/category"
	convsvc "github.com/ai-conversation-lens/backend/internal/service/conversation"
	jobsvc "github.com/ai-conversation-lens/backend/internal/service/job"
	ovsvc "github.com/ai-conversation-lens/backend/internal/service/overview"
	qsvc "github.com/ai-conversation-lens/backend/internal/service/question"
	syncsvc "github.com/ai-conversation-lens/backend/internal/service/sync"
)

// 构建信息，可由 -ldflags 覆盖。
var (
	version = "0.1.0"
	commit  = "dev"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径（默认 configs/config.yaml，缺失时使用内置默认值）")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("配置加载失败: %v", err)
	}

	var gdb *gorm.DB
	gdb, err = db.Open(cfg.DB)
	if err != nil {
		// 数据库不可用时仍启动，由 /health/ready 返回 503；便于前端与扩展先联调。
		log.Printf("警告: 数据库连接失败，服务以未就绪状态启动: %v", err)
		gdb = nil
	}

	if gdb != nil && cfg.Migrate.AutoRun {
		plan, err := migrate.Run(gdb, cfg.Migrate.Dir)
		if err != nil {
			log.Printf("警告: 自动迁移失败: %v", err)
		} else {
			log.Printf("迁移完成: applied=%d skipped=%d", len(plan.Applied), len(plan.Skipped))
		}
	}

	// M1 单用户固定 id=1（docs/03 2.4.1）。
	const localUserID uint64 = 1

	// B2-04：按配置选择 AI 管线。有模型密钥时注入 A2-02 真实 Pipeline（AllowNetwork=true）；
	// 未配置、配置格式错误或构造失败时回退 Mock（AllowNetwork=false），不崩溃且保持 degraded。
	selection := selectAIPipeline(cfg.AI)
	switch {
	case selection.real:
		log.Printf("AI 管线已启用：pipeline=%s provider=%s model=%s timeout=%s",
			selection.kind, selection.provider, selection.model, selection.timeout)
	case selection.fallbackReason != "":
		log.Printf("警告：AI 配置不可用，已回退 Mock 并保持未就绪（%s）", selection.fallbackReason)
	default:
		log.Printf("AI 管线：pipeline=mock（未配置模型密钥，AllowNetwork=false）")
	}

	healthHandler := &handler.Health{
		DB:           gdb,
		Cfg:          cfg,
		MigrateDir:   cfg.Migrate.Dir,
		Version:      version,
		Commit:       commit,
		AIConfigured: func() bool { return selection.real },
	}

	var syncHandler *handler.Sync
	var convHandler *handler.Conversation
	var questionHandler *handler.Question
	var categoryHandler *handler.Category
	var jobHandler *handler.Job
	var overviewHandler *handler.Overview
	if gdb != nil {
		syncHandler = handler.NewSync(syncsvc.New(gdb), localUserID)
		convHandler = handler.NewConversation(convsvc.NewService(gdb), localUserID)
		questionHandler = handler.NewQuestion(qsvc.NewService(gdb), localUserID)
		categoryHandler = handler.NewCategory(catsvc.NewService(gdb), localUserID)
		jobHandler = handler.NewJob(jobsvc.NewService(gdb), localUserID)
		overviewHandler = handler.NewOverview(ovsvc.NewService(gdb), localUserID)
	} else {
		// 未连接数据库时仍注册路由，调用会得到 50002，而不是 404。
		syncHandler = handler.NewSync(nil, localUserID)
		convHandler = handler.NewConversation(nil, localUserID)
		questionHandler = handler.NewQuestion(nil, localUserID)
		categoryHandler = handler.NewCategory(nil, localUserID)
		jobHandler = handler.NewJob(nil, localUserID)
		overviewHandler = handler.NewOverview(nil, localUserID)
	}

	engine := router.New(router.Deps{
		Config:       cfg,
		Health:       healthHandler,
		Sync:         syncHandler,
		Conversation: convHandler,
		Question:     questionHandler,
		Category:     categoryHandler,
		Job:          jobHandler,
		Overview:     overviewHandler,
	})

	// worker 默认关闭；开启后注入上面选定的 Pipeline（B2-04）。
	var worker *jobsvc.Worker
	if gdb != nil && cfg.Queue.WorkerEnabled {
		worker = jobsvc.NewWorker(gdb, selection.pipeline,
			jobsvc.DefaultWorkerConfig(true, cfg.Queue.Concurrency))
		healthHandler.WorkerStatus = worker.Status
		worker.Start(context.Background())
		defer worker.Stop()
		log.Printf("worker 已启动：concurrency=%d pipeline=%s allow_network=%t",
			cfg.Queue.Concurrency, selection.kind, selection.allowNetwork)
	}

	if err := server.Run(cfg, engine); err != nil {
		log.Printf("服务退出: %v", err)
		os.Exit(1)
	}
}
