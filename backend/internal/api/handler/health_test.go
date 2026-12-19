package handler

import (
	"testing"

	"github.com/ai-conversation-lens/backend/internal/config"
)

// TestReadyStatus 覆盖 docs/03 A-02 的 200 分支：AI 未配置或 worker 未运行即 degraded。
func TestReadyStatus(t *testing.T) {
	cases := []struct {
		name     string
		ai       bool
		worker   string
		expected string
	}{
		{"全部就绪", true, "running", "ready"},
		{"worker disabled", true, "disabled", "degraded"},
		{"worker paused", true, "paused", "degraded"},
		{"AI 未配置", false, "running", "degraded"},
		{"AI 未配置且 worker 停", false, "disabled", "degraded"},
		{"AI 未配置且 worker 熔断", false, "paused", "degraded"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := readyStatus(c.ai, c.worker); got != c.expected {
				t.Fatalf("readyStatus(ai=%v, worker=%q) = %q，期望 %q", c.ai, c.worker, got, c.expected)
			}
		})
	}
}

// TestHealthAIConfigured：装配层未注入时取 Cfg.AI.Configured()（只看 key 非空）；
// 注入后以实际生效的管线为准，真实管线构造失败回退 Mock 时返回 false。
func TestHealthAIConfigured(t *testing.T) {
	cfg := config.Default()
	h := &Health{Cfg: cfg}
	if h.aiConfigured() {
		t.Fatal("默认无 key 时 aiConfigured 应为 false")
	}

	cfg.AI.APIKey = "sk-test-health-key"
	h = &Health{Cfg: cfg}
	if !h.aiConfigured() {
		t.Fatal("配置 key 且未注入覆盖时 aiConfigured 应为 true")
	}
	if got := readyStatus(h.aiConfigured(), "running"); got != "ready" {
		t.Fatalf("已配置且 worker=running 应为 ready，实际 %q", got)
	}
	if h.workerState() != "disabled" {
		t.Fatalf("默认未启用 worker 应为 disabled，实际 %q", h.workerState())
	}

	// 真实 Pipeline 构造失败回退 Mock：装配层注入 false，即使 key 非空也保持 degraded。
	h.AIConfigured = func() bool { return false }
	if h.aiConfigured() {
		t.Fatal("覆盖函数返回 false 时 aiConfigured 应为 false")
	}
	if got := readyStatus(h.aiConfigured(), "running"); got != "degraded" {
		t.Fatalf("回退 Mock 后即使 worker=running 也应为 degraded，实际 %q", got)
	}

	// 装配层可注入 true；worker 状态仍由 WorkerStatus 决定。
	h.AIConfigured = func() bool { return true }
	h.WorkerStatus = func() string { return "running" }
	if !h.aiConfigured() || readyStatus(h.aiConfigured(), h.workerState()) != "ready" {
		t.Fatal("注入 true 且 worker=running 时应为 ready")
	}
	h.WorkerStatus = func() string { return "paused" }
	if got := readyStatus(h.aiConfigured(), h.workerState()); got != "degraded" {
		t.Fatalf("worker=paused 应为 degraded，实际 %q", got)
	}
}
