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

// matchMaxTokens 是 match-1.0 输出预算：判定对象很小，600 token 足够。
const matchMaxTokens = 600

// MatchPipeline 是 match-1.0 归并判定的编排：组提示词、调用 Provider、
// 解析并按 5.9.2 校验。它只给判定，不写库、不改片段归属。
type MatchPipeline struct {
	provider provider.Provider
	skill    *skill.Skill
}

// NewMatchPipeline 构造 match 编排；provider/skill 为空时 Match 返回 40007。
func NewMatchPipeline(p provider.Provider, s *skill.Skill) *MatchPipeline {
	return &MatchPipeline{provider: p, skill: s}
}

var _ ai.Matcher = (*MatchPipeline)(nil)

// Match 执行一次归并判定。候选为空时直接返回 different，不调用模型。
// 解析/校验失败时追加一次修复提示（总调用 ≤2）；仍失败返回 40003/40004，
// 由 RealPipeline 统一降级为 different。
func (m *MatchPipeline) Match(ctx context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
	if m == nil || m.provider == nil || m.skill == nil {
		return ai.MatchVerdict{}, apperr.NewDetail(apperr.CodeSkillMissing, "skill", "match 编排缺少 Provider 或技能配置")
	}
	if err := ctx.Err(); err != nil {
		return ai.MatchVerdict{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
	}
	if len(req.Candidates) == 0 {
		return ai.MatchVerdict{
			Verdict:          ai.VerdictDifferent,
			TargetQuestionID: 0,
			Score:            0,
			Reason:           "候选为空",
		}, nil
	}

	built, err := prompt.BuildMatch(m.skill.Body, m.skill.Schema, req)
	if err != nil {
		return ai.MatchVerdict{}, err
	}
	resp, err := m.complete(ctx, provider.KindMatch, built)
	if err != nil {
		return ai.MatchVerdict{}, err
	}

	verdict, _, parseErr := schema.ParseMatchAndValidate(resp.Content, req)
	if parseErr == nil {
		return verdict, nil
	}
	if !schema.IsRetryable(parseErr) {
		return ai.MatchVerdict{}, parseErr
	}

	// 03 5.9.4：非法 JSON / 校验失败重试 1 次，仍失败由上层降级为 different。
	repair := prompt.BuildMatchRepair(resp.Content, repairReason(parseErr))
	repaired, callErr := m.complete(ctx, provider.KindMatch, repair)
	if callErr != nil {
		return ai.MatchVerdict{}, callErr
	}
	verdict, _, err = schema.ParseMatchAndValidate(repaired.Content, req)
	if err != nil {
		return ai.MatchVerdict{}, err
	}
	return verdict, nil
}

func (m *MatchPipeline) complete(ctx context.Context, kind string, built prompt.Built) (provider.ChatResponse, error) {
	return m.provider.Complete(ctx, provider.ChatRequest{
		Kind: kind,
		Messages: []provider.Message{
			{Role: "system", Content: built.System},
			{Role: "user", Content: built.User},
		},
		Temperature: defaultTemperature,
		MaxTokens:   matchMaxTokens,
	})
}
