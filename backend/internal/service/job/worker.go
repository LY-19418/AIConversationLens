package job

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
)

// WorkerConfig 是 worker 的运行参数（docs/03 2.7、docs/12 B2-01）。
type WorkerConfig struct {
	Enabled          bool
	Concurrency      int
	Tick             time.Duration
	MaxJobDuration   time.Duration
	RenewInterval    time.Duration
	PauseDuration    time.Duration
	CircuitThreshold int
}

// DefaultWorkerConfig 返回与 03 2.7.2 一致的默认值：并发 2、单 job 120s、租约 30s 续、熔断 3 次停 5min。
func DefaultWorkerConfig(enabled bool, concurrency int) WorkerConfig {
	if concurrency <= 0 {
		concurrency = 2
	}
	if concurrency > jobrepo.MaxConcurrency {
		concurrency = jobrepo.MaxConcurrency
	}
	return WorkerConfig{
		Enabled:          enabled,
		Concurrency:      concurrency,
		Tick:             time.Second,
		MaxJobDuration:   120 * time.Second,
		RenewInterval:    30 * time.Second,
		PauseDuration:    5 * time.Minute,
		CircuitThreshold: 3,
	}
}

// Worker 轮询 split_jobs，领取任务并执行拆分流水线。
type Worker struct {
	repo      *jobrepo.Repo
	processor *Processor
	cfg       WorkerConfig
	owner     string

	mu                  sync.Mutex
	running             bool
	consecutiveFailures int
	pausedUntil         time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

// NewWorker 构造 worker；pipeline 由装配层注入（本批为 orchestrator Mock）。
func NewWorker(db *gorm.DB, pipeline ai.Pipeline, cfg WorkerConfig) *Worker {
	host, _ := os.Hostname()
	return &Worker{
		repo:      jobrepo.New(db),
		processor: NewProcessor(db, pipeline),
		cfg:       cfg,
		owner:     fmt.Sprintf("%s:%d", host, os.Getpid()),
		done:      make(chan struct{}),
	}
}

// Start 启动 1s tick 的循环；Enabled=false 时为空操作。
func (w *Worker) Start(ctx context.Context) {
	if !w.cfg.Enabled {
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel

	w.mu.Lock()
	w.running = true
	w.mu.Unlock()

	go func() {
		defer close(w.done)
		ticker := time.NewTicker(w.cfg.Tick)
		defer ticker.Stop()
		w.RunOnce(workerCtx)
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				w.RunOnce(workerCtx)
			}
		}
	}()
}

// Stop 停止循环并等待当前批次结束。
func (w *Worker) Stop() {
	if w.cancel != nil {
		w.cancel()
		if w.cfg.Enabled {
			<-w.done
		}
		w.cancel = nil
	}
	w.mu.Lock()
	w.running = false
	w.mu.Unlock()
}

// Status 返回 A-02 的 worker 值：running / paused / disabled。
func (w *Worker) Status() string {
	if !w.cfg.Enabled {
		return "disabled"
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pausedUntil.After(time.Now().UTC()) || !w.running {
		return "paused"
	}
	return "running"
}

// Paused 报告熔断是否生效。
func (w *Worker) Paused() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pausedUntil.After(time.Now().UTC())
}

// RunOnce 执行一次回收 + 领取 + 处理；供 tick 与集成测试调用。
func (w *Worker) RunOnce(ctx context.Context) {
	if !w.cfg.Enabled {
		return
	}
	now := time.Now().UTC()

	expired, err := w.repo.ReclaimExpired(ctx, now)
	if err != nil {
		log.Printf("worker: 回收过期租约失败: %v", err)
	}
	for i := range expired {
		job := &expired[i]
		// title_refresh 不写 D-05′ 降级片段，避免给标题任务制造片段。
		var stats map[string]any
		if job.JobType == model.JobTitleRefresh {
			stats = map[string]any{"title_refresh_failed": 1, "segments": 0, "degraded": false}
		} else {
			var ferr error
			stats, ferr = w.processor.WriteFallback(ctx, job)
			if ferr != nil {
				log.Printf("worker: 租约过期任务 %d 写降级片段失败: %v", job.ID, ferr)
			}
		}
		// 该任务在回收时已置 failed，Finish 的 running 条件不再成立，这里直接补 stats。
		if err := w.repo.SetStats(ctx, job.ID, stats); err != nil {
			log.Printf("worker: 租约过期任务 %d 写 stats 失败: %v", job.ID, err)
		}
		w.recordFailure(now)
		w.recountState(ctx, job.ConversationID)
	}

	if w.Paused() {
		return
	}

	jobs, err := w.repo.Claim(ctx, w.owner, w.cfg.Concurrency, now)
	if err != nil {
		log.Printf("worker: 领取任务失败: %v", err)
		return
	}
	if len(jobs) == 0 {
		return
	}

	var wg sync.WaitGroup
	for i := range jobs {
		job := jobs[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.runJob(ctx, &job)
		}()
	}
	wg.Wait()
}

// runJob 执行单个任务：120s 超时、30s 续租、失败退避或降级。
func (w *Worker) runJob(ctx context.Context, job *model.SplitJob) {
	jobCtx, cancel := context.WithTimeout(ctx, w.cfg.MaxJobDuration)
	defer cancel()

	renewCtx, stopRenew := context.WithCancel(jobCtx)
	go w.renewLease(renewCtx, job.ID, cancel)

	out, err := w.processor.Process(jobCtx, job)
	stopRenew()
	now := time.Now().UTC()

	if err == nil {
		if ferr := w.repo.Finish(ctx, job, w.owner, out, now); ferr != nil {
			log.Printf("worker: 任务 %d 写终态失败: %v", job.ID, ferr)
		}
		if out.Status == model.JobSucceeded || out.Status == model.JobPartial || out.Status == model.JobSkipped {
			w.recordSuccess()
		}
		w.recountState(ctx, job.ConversationID)
		return
	}

	code := apperr.From(err)
	codeText := fmt.Sprintf("%d", code.Code)

	if code.Code == apperr.CodeConversationGone {
		w.finish(ctx, job, jobrepo.Outcome{
			Status: model.JobCanceled, ErrorCode: "30008", ErrorMessage: "会话已删除",
		})
		w.recountState(ctx, job.ConversationID)
		return
	}

	if job.Attempt < uint16(job.MaxAttempts) && code.Code != apperr.CodeModelCircuitOpen {
		next := now.Add(backoffFor(job.Attempt))
		w.finish(ctx, job, jobrepo.Outcome{
			Status: model.JobQueued, ErrorCode: codeText, ErrorMessage: code.Message,
			NextRetryAt: &next, Stats: map[string]any{"degraded": false},
		})
		w.recountState(ctx, job.ConversationID)
		return
	}

	// 达到 max_attempts：split/resplit 写 D-05′ 兜底片段后再置 failed；
	// title_refresh 跳过 WriteFallback（绝不写兜底片段）。
	var stats map[string]any
	if job.JobType == model.JobTitleRefresh {
		stats = map[string]any{"title_refresh_failed": 1, "segments": 0, "degraded": false}
	} else {
		var ferr error
		stats, ferr = w.processor.WriteFallback(ctx, job)
		if ferr != nil {
			log.Printf("worker: 任务 %d 写降级片段失败: %v", job.ID, ferr)
		}
	}
	w.finish(ctx, job, jobrepo.Outcome{
		Status: model.JobFailed, ErrorCode: codeText, ErrorMessage: code.Message, Stats: stats,
	})
	w.recordFailure(now)
	w.recountState(ctx, job.ConversationID)
}

// renewLease 每 30s 续租；租约不再属于本 worker 时取消任务上下文。
func (w *Worker) renewLease(ctx context.Context, jobID uint64, lost func()) {
	ticker := time.NewTicker(w.cfg.RenewInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ok, err := w.repo.RenewLease(context.Background(), jobID, w.owner, time.Now().UTC())
			if err != nil {
				log.Printf("worker: 任务 %d 续租失败: %v", jobID, err)
				continue
			}
			if !ok {
				log.Printf("worker: 任务 %d 租约已丢失，取消本次处理", jobID)
				lost()
				return
			}
		}
	}
}

func (w *Worker) finish(ctx context.Context, job *model.SplitJob, out jobrepo.Outcome) {
	if err := w.repo.Finish(ctx, job, w.owner, out, time.Now().UTC()); err != nil {
		log.Printf("worker: 任务 %d 写终态 %s 失败: %v", job.ID, out.Status, err)
	}
}

func (w *Worker) recountState(ctx context.Context, conversationID uint64) {
	state, err := w.repo.RecountState(ctx, conversationID)
	if err != nil {
		log.Printf("worker: 会话 %d 聚合态重算失败: %v", conversationID, err)
		return
	}
	if err := w.repo.UpdateSplitState(ctx, conversationID, state); err != nil {
		log.Printf("worker: 会话 %d 聚合态写回失败: %v", conversationID, err)
	}
}

func (w *Worker) recordFailure(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.consecutiveFailures++
	if w.consecutiveFailures >= w.cfg.CircuitThreshold {
		w.pausedUntil = now.Add(w.cfg.PauseDuration)
		w.consecutiveFailures = 0
		log.Printf("worker: 连续 %d 个任务失败，暂停到 %s", w.cfg.CircuitThreshold, w.pausedUntil.Format(time.RFC3339))
	}
}

func (w *Worker) recordSuccess() {
	w.mu.Lock()
	w.consecutiveFailures = 0
	w.mu.Unlock()
}

// backoffFor 返回 attempt 对应的退避：2s / 8s / 30s。
func backoffFor(attempt uint16) time.Duration {
	switch {
	case attempt <= 1:
		return 2 * time.Second
	case attempt == 2:
		return 8 * time.Second
	default:
		return 30 * time.Second
	}
}
