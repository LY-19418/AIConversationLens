package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/orchestrator"
	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func testAIKey() string { return "sk-test-b204-wrong-key-0001" }

// TestSelectAIPipelineWithoutKeyUsesMock：无 key 时固定 Mock，不允许出网，不读 AI 格式。
func TestSelectAIPipelineWithoutKeyUsesMock(t *testing.T) {
	cfg := config.Default().AI
	cfg.APIKey = ""
	if cfg.Configured() {
		t.Fatal("无 key 时 Configured 应为 false")
	}
	sel := selectAIPipeline(cfg)
	if sel.real || sel.allowNetwork || sel.kind != "mock" {
		t.Fatalf("无 key 应选 Mock 且禁止出网: %+v", sel)
	}
	if _, ok := sel.pipeline.(*orchestrator.MockPipeline); !ok {
		t.Fatalf("无 key 应注入 MockPipeline，实际 %T", sel.pipeline)
	}
	if sel.fallbackReason != "" {
		t.Fatalf("未配置不是错误回退，fallbackReason 应为空: %q", sel.fallbackReason)
	}
	if sel.provider != "mock" {
		t.Fatalf("provider = %q", sel.provider)
	}
}

// TestSelectAIPipelineWithKeyUsesReal：有 key 时注入 A2-02 真实 Pipeline，AllowNetwork=true。
func TestSelectAIPipelineWithKeyUsesReal(t *testing.T) {
	cfg := config.Default().AI
	cfg.APIKey = testAIKey()
	if !cfg.Configured() {
		t.Fatal("有 key 时 Configured 应为 true")
	}
	sel := selectAIPipeline(cfg)
	if !sel.real || !sel.allowNetwork || sel.kind != "real" {
		t.Fatalf("有 key 应选真实 Pipeline 且允许出网: %+v", sel)
	}
	if _, ok := sel.pipeline.(*orchestrator.RealPipeline); !ok {
		t.Fatalf("有 key 应注入 RealPipeline，实际 %T", sel.pipeline)
	}
	if sel.provider != "openai_compat" || sel.model != "deepseek-chat" {
		t.Fatalf("provider/model 默认值不符: %q/%q", sel.provider, sel.model)
	}
	if sel.baseURL != "https://api.deepseek.com" {
		t.Fatalf("base_url 默认值不符: %q", sel.baseURL)
	}
	if sel.timeout != 60*time.Second {
		t.Fatalf("timeout 默认值不符: %v", sel.timeout)
	}
	if sel.fallbackReason != "" {
		t.Fatalf("真实 Pipeline 就绪不应有回退原因: %q", sel.fallbackReason)
	}
}

// TestSelectAIPipelineDefaultsWhenConfigOnlyHasKey：只给 key（其余字段空白）也能用默认值组装。
func TestSelectAIPipelineDefaultsWhenConfigOnlyHasKey(t *testing.T) {
	sel := selectAIPipeline(config.AIConfig{APIKey: testAIKey()})
	if !sel.real || !sel.allowNetwork {
		t.Fatalf("仅 key 应走真实 Pipeline: %+v", sel)
	}
	if sel.baseURL != "https://api.deepseek.com" || sel.model != "deepseek-chat" ||
		sel.provider != "openai_compat" || sel.timeout != 60*time.Second {
		t.Fatalf("默认值未生效: %+v", sel)
	}
}

// TestSelectAIPipelineConfigErrorFallsBackToMock：配置格式错误不崩溃，回退 Mock 且禁止出网。
func TestSelectAIPipelineConfigErrorFallsBackToMock(t *testing.T) {
	cases := []struct {
		name string
		edit func(*config.AIConfig)
	}{
		{"timeout 非时长", func(c *config.AIConfig) { c.Timeout = "oops" }},
		{"timeout 零值", func(c *config.AIConfig) { c.Timeout = "0s" }},
		{"timeout 负值", func(c *config.AIConfig) { c.Timeout = "-1s" }},
		{"base_url 无 scheme", func(c *config.AIConfig) { c.BaseURL = "api.deepseek.com" }},
		{"base_url 非 http", func(c *config.AIConfig) { c.BaseURL = "ftp://127.0.0.1" }},
		{"base_url 无 host", func(c *config.AIConfig) { c.BaseURL = "https://" }},
		{"base_url 含非法字符", func(c *config.AIConfig) { c.BaseURL = "http://[::1" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := config.Default().AI
			cfg.APIKey = testAIKey()
			c.edit(&cfg)
			sel := selectAIPipeline(cfg)
			if sel.real || sel.allowNetwork || sel.kind != "mock" {
				t.Fatalf("配置错误应回退 Mock 且禁止出网: %+v", sel)
			}
			if _, ok := sel.pipeline.(*orchestrator.MockPipeline); !ok {
				t.Fatalf("回退后应是 MockPipeline，实际 %T", sel.pipeline)
			}
			if sel.fallbackReason == "" {
				t.Fatal("回退应有可记录的原因")
			}
			if strings.Contains(sel.fallbackReason, cfg.APIKey) {
				t.Fatalf("回退原因泄漏 key: %s", sel.fallbackReason)
			}
		})
	}
}

// TestSelectAIPipelineMissingSkillsFallsBackToMock：NewRealPipeline 构造失败（40007）不崩溃，回退 Mock。
func TestSelectAIPipelineMissingSkillsFallsBackToMock(t *testing.T) {
	cfg := config.Default().AI
	cfg.APIKey = testAIKey()
	sel := selectAIPipelineWithSkills(cfg, t.TempDir())
	if sel.real || sel.allowNetwork || sel.kind != "mock" {
		t.Fatalf("技能缺失应回退 Mock 且禁止出网: %+v", sel)
	}
	if _, ok := sel.pipeline.(*orchestrator.MockPipeline); !ok {
		t.Fatalf("回退后应是 MockPipeline，实际 %T", sel.pipeline)
	}
	if !strings.Contains(sel.fallbackReason, "40007") {
		t.Fatalf("回退原因应含业务码 40007: %q", sel.fallbackReason)
	}
	if strings.Contains(sel.fallbackReason, cfg.APIKey) {
		t.Fatalf("回退原因泄漏 key: %s", sel.fallbackReason)
	}
}

// TestWrongKeyDoesNotBlockStartupOrPanic：错误 key 不影响启动选型；真实调用失败只返回 40001，不崩溃、不泄漏 key。
func TestWrongKeyDoesNotBlockStartupOrPanic(t *testing.T) {
	const secret = "sk-test-b204-wrong-key-0002"
	var calls int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("Authorization 头未带测试 key")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Authentication Fails","type":"authentication_error"}}`))
	}))
	defer fake.Close()

	cfg := config.Default().AI
	cfg.APIKey = secret
	cfg.BaseURL = fake.URL
	cfg.Timeout = "5s"

	sel := selectAIPipeline(cfg)
	if !sel.real || !sel.allowNetwork {
		t.Fatalf("key 非空时启动应选真实 Pipeline（不验证 key）: %+v", sel)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := sel.pipeline.Split(ctx, ai.SplitRequest{
		ConversationID:    1,
		ConversationTitle: "构造会话",
		FromSeqNo:         0,
		Messages: []ai.Msg{
			{SeqNo: 0, Role: ai.RoleUser, Content: "请解释一下 Go 的接口有什么特点？"},
			{SeqNo: 1, Role: ai.RoleAssistant, Content: "Go 接口是隐式实现的。"},
		},
		MaxSegments: ai.DefaultMaxSegments,
	})
	if err == nil {
		t.Fatal("错误 key 的调用应返回错误而不是静默成功")
	}
	if !apperr.Is(err, apperr.CodeModelUnavailable) {
		t.Fatalf("401 应映射为 40001，实际: %v（code=%d）", err, apperr.From(err).Code)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("401 不应重试，假服务调用次数 = %d", got)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("错误文本泄漏 key: %v", err)
	}
	// 调用失败后选型仍是真实 Pipeline，不崩溃；失败由 worker 按 03 重试/降级。
	if sel.pipeline == nil || !sel.real || !sel.allowNetwork {
		t.Fatal("一次调用失败不应改变启动选型")
	}
}

// TestSafeAIErrorHidesUnderlyingCause：日志文案只含业务码与安全文案，不含底层 cause。
func TestSafeAIErrorHidesUnderlyingCause(t *testing.T) {
	const secret = "sk-test-b204-cause-secret"
	err := apperr.New(apperr.CodeSkillMissing).WithCause(context.Canceled)
	// 用带 key 的普通错误验证：非业务错误归一为 50001，不输出原文。
	if got := safeAIError(secretErr(secret)); strings.Contains(got, secret) {
		t.Fatalf("safeAIError 泄漏底层文本: %s", got)
	}
	if got := safeAIError(err); strings.Contains(got, secret) || !strings.Contains(got, "40007") {
		t.Fatalf("safeAIError 输出不符: %s", got)
	}
}

type secretError string

func (e secretError) Error() string { return "cause " + string(e) }

func secretErr(s string) error { return secretError(s) }
