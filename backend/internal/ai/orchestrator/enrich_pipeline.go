package orchestrator

import (
	"context"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/prompt"
	"github.com/ai-conversation-lens/backend/internal/ai/provider"
	"github.com/ai-conversation-lens/backend/internal/ai/schema"
	"github.com/ai-conversation-lens/backend/internal/ai/skill"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// EnrichPipeline 是接 Provider 的 enrich 编排：组提示词、调用一次模型、
// 解析并按 enrich-1.0 校验。第一批/第二批均可用 provider.Mock 驱动，不访问网络。
//
// Split 与 Match 暂时复用确定性 Mock；真实拆分与 Matcher 在后续批次接入。
type EnrichPipeline struct {
	base     *MockPipeline
	provider provider.Provider
	skill    *skill.Skill
}

// NewEnrichPipeline 构造 enrich 编排。provider/skill 为空时 Enrich 返回 40007。
func NewEnrichPipeline(p provider.Provider, s *skill.Skill) *EnrichPipeline {
	return &EnrichPipeline{
		base:     NewMockPipeline(),
		provider: p,
		skill:    s,
	}
}

var _ ai.Pipeline = (*EnrichPipeline)(nil)

// Split 复用 Mock 的确定性拆分。
func (e *EnrichPipeline) Split(ctx context.Context, req ai.SplitRequest) (ai.SplitResult, error) {
	return e.base.Split(ctx, req)
}

// Match 复用 Mock 的确定性判定；本批不实现 same 合并。
func (e *EnrichPipeline) Match(ctx context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
	return e.base.Match(ctx, req)
}

// Enrich 组装提示词并调用一次 Provider，再按 enrich-1.0 校验。
func (e *EnrichPipeline) Enrich(ctx context.Context, req ai.PipelineRequest) (ai.PipelineResult, error) {
	if e == nil || e.provider == nil || e.skill == nil {
		return ai.PipelineResult{}, apperr.NewDetail(apperr.CodeSkillMissing, "skill", "enrich 编排缺少 Provider 或技能配置")
	}
	built, err := prompt.BuildEnrich(e.skill.Body, e.skill.Schema, req)
	if err != nil {
		return ai.PipelineResult{}, err
	}

	resp, err := e.provider.Complete(ctx, provider.ChatRequest{
		Kind: provider.KindEnrich,
		Messages: []provider.Message{
			{Role: "system", Content: built.System},
			{Role: "user", Content: built.User},
		},
		Temperature: 0.1,
		MaxTokens:   2000,
	})
	if err != nil {
		return ai.PipelineResult{}, err
	}

	segments, normalized, err := schema.ParseEnrichAndValidate(resp.Content, req)
	if err != nil {
		return ai.PipelineResult{}, err
	}

	providerName := resp.Provider
	if providerName == "" {
		providerName = e.provider.Name()
	}
	model := resp.Model
	if model == "" {
		model = e.provider.Model()
	}
	return ai.PipelineResult{
		Segments: segments,
		Meta: ai.Meta{
			Provider:      providerName,
			Model:         model,
			PromptVersion: built.Version,
			SkillVersion:  e.skill.Version,
			TokensIn:      resp.TokensIn,
			TokensOut:     resp.TokensOut,
			LatencyMS:     resp.Latency.Milliseconds(),
			Normalized:    normalized,
			Stage:         "enrich",
		},
	}, nil
}
