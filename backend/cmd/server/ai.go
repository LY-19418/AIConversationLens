package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/orchestrator"
	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// pipelineSelection 是启动期 AI 管线选择结果（B2-04）。
//
//   - real=true：pipeline 为 A2-02 的真实 Pipeline，AllowNetwork=true；
//   - real=false：pipeline 为 Mock，AllowNetwork=false（未配置密钥、配置格式错误
//     或真实 Pipeline 构造失败时均回退到此路径，不崩溃且不发起外部请求）。
type pipelineSelection struct {
	pipeline       ai.Pipeline
	kind           string
	provider       string
	model          string
	baseURL        string
	timeout        time.Duration
	allowNetwork   bool
	real           bool
	fallbackReason string
}

// selectAIPipeline 按配置选择真实或 Mock 管线；skills 目录由 A2-02 按当前目录向上查找。
func selectAIPipeline(cfg config.AIConfig) pipelineSelection {
	return selectAIPipelineWithSkills(cfg, "")
}

// selectAIPipelineWithSkills 与 selectAIPipeline 相同，但允许显式指定 skills 根目录（测试用）。
func selectAIPipelineWithSkills(cfg config.AIConfig, skillsDir string) pipelineSelection {
	if !cfg.Configured() {
		return mockSelection("")
	}
	if err := cfg.Validate(); err != nil {
		return mockSelection(err.Error())
	}
	timeout, err := cfg.TimeoutDuration()
	if err != nil {
		return mockSelection(err.Error())
	}

	provider := cfg.EffectiveProvider()
	model := cfg.EffectiveModel()
	baseURL := cfg.EffectiveBaseURL()
	pipeline, err := orchestrator.NewRealPipeline(orchestrator.Config{
		Provider:     provider,
		BaseURL:      baseURL,
		APIKey:       strings.TrimSpace(cfg.APIKey),
		Model:        model,
		Timeout:      timeout,
		AllowNetwork: true,
		SkillsDir:    skillsDir,
	})
	if err != nil {
		// 只记录业务码与安全文案，不打印 Config / APIKey。
		return mockSelection(safeAIError(err))
	}
	return pipelineSelection{
		pipeline:     pipeline,
		kind:         "real",
		provider:     provider,
		model:        model,
		baseURL:      baseURL,
		timeout:      timeout,
		allowNetwork: true,
		real:         true,
	}
}

func mockSelection(reason string) pipelineSelection {
	return pipelineSelection{
		pipeline:       orchestrator.NewMockPipeline(),
		kind:           "mock",
		provider:       "mock",
		allowNetwork:   false,
		real:           false,
		fallbackReason: reason,
	}
}

// safeAIError 只保留业务错误码、可展示文案与字段原因，确保日志不含密钥或底层细节。
func safeAIError(err error) string {
	e := apperr.From(err)
	if e == nil {
		return ""
	}
	msg := fmt.Sprintf("%d: %s", e.Code, e.Message)
	if len(e.Details) > 0 {
		d := e.Details[0]
		switch {
		case d.Field != "" && d.Reason != "":
			msg += " (" + d.Field + ": " + d.Reason + ")"
		case d.Field != "":
			msg += " (" + d.Field + ")"
		case d.Reason != "":
			msg += " (" + d.Reason + ")"
		}
	}
	return msg
}
