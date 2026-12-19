package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/prompt"
	"github.com/ai-conversation-lens/backend/internal/ai/provider"
	"github.com/ai-conversation-lens/backend/internal/ai/schema"
	"github.com/ai-conversation-lens/backend/internal/ai/skill"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// 真实 Pipeline 的默认值与技能目录名（docs/03 5.6/5.7）。
const (
	defaultProviderName = "openai_compat"
	defaultModelName    = "deepseek-chat"
	defaultCallTimeout  = 60 * time.Second
	defaultMaxTokens    = 2000
	defaultTemperature  = 0.1
	// segmentationTemperature 让拆分阶段的输出更稳定（A3-02）：边界判定对温度敏感，
	// 固定为 0 可减少同一输入两次跑出不同段数的抖动。Enrich/Match 仍显式使用
	// defaultTemperature，不受影响；公共接口与 provider 语义均未改动。
	segmentationTemperature = 0.0
	segmentationSkillDir    = "conversation-segmentation"
	enrichmentSkillDir      = "conversation-enrichment"
	matchSkillDir           = "duplicate-detection"
)

// Config 是组装真实 Pipeline 的显式配置，不从环境变量读取任何值（A2-02）。
//
// AllowNetwork=false 时 Provider 拒绝一切出网请求：Split/Enrich 直接返回 40001，
// Match 捕获失败后安全返回 different。只有 AllowNetwork=true 且 BaseURL/APIKey 非空时
// 才会连接 BaseURL。APIKey 只放 Authorization 请求头，不打印、不进错误。
type Config struct {
	BaseURL      string        // OpenAI 兼容服务地址，如 https://api.deepseek.com
	APIKey       string        // 模型服务密钥
	Model        string        // 模型名，空则默认 deepseek-chat
	AllowNetwork bool          // 必须显式为 true 才允许出网
	Provider     string        // 可选的 provider 名称，默认 openai_compat
	Timeout      time.Duration // 可选：单次调用超时，默认 60s
	MaxRetries   int           // 可选：0 用默认重试 2 次，负数表示不重试
	SkillsDir    string        // 可选：skills 根目录，空则从当前目录向上查找

	// retryDelays 仅供包内测试覆盖默认退避（2s/8s），生产调用不设置。
	retryDelays []time.Duration
}

// RealPipeline 是面向真实 OpenAI 兼容模型服务的 ai.Pipeline 实现。
//
//   - Split：segmentation 提示词 + Provider + split-1.0 校验；解析或校验失败时
//     按 03 5.6 追加一次修复提示重试（总计最多 2 次调用）。
//   - Enrich：直接复用 EnrichPipeline（enrich 提示词 + Provider + enrich-1.0 校验）。
//   - Match：复用 MatchPipeline（match-1.0 提示词 + Provider + 6 条校验）；
//     任何调用/解析失败都安全降为 different，不阻断片段落库。
type RealPipeline struct {
	provider     provider.Provider
	providerName string
	model        string
	segSkill     *skill.Skill
	enrich       *EnrichPipeline
	matchSkill   *skill.Skill
	matcher      *MatchPipeline
}

// Compile-time assertions.
var (
	_ ai.Pipeline = (*RealPipeline)(nil)
	_ ai.Matcher  = (*RealPipeline)(nil)
)

// NewRealPipeline 按显式 Config 组装真实 Pipeline；构造过程不发起网络请求。
//
// 会加载 conversation-segmentation、conversation-enrichment 与 duplicate-detection
// 三个技能，缺失时返回 40007。AllowNetwork=false 时仍允许构造，便于“未配置即禁用”
// 的启动方式，但所有模型调用都会立即失败且不出网。
func NewRealPipeline(cfg Config) (*RealPipeline, error) {
	root, err := resolveSkillsRoot(cfg.SkillsDir)
	if err != nil {
		return nil, err
	}
	segSkill, err := skill.Load(filepath.Join(root, segmentationSkillDir))
	if err != nil {
		return nil, err
	}
	enrichSkill, err := skill.Load(filepath.Join(root, enrichmentSkillDir))
	if err != nil {
		return nil, err
	}
	matchSkill, err := skill.Load(filepath.Join(root, matchSkillDir))
	if err != nil {
		return nil, err
	}

	providerName := strings.TrimSpace(cfg.Provider)
	if providerName == "" {
		providerName = defaultProviderName
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = defaultModelName
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	retries := cfg.MaxRetries
	if retries == 0 {
		retries = 2
	}
	if retries < 0 {
		retries = 0
	}

	p := provider.NewOpenAICompat(provider.OpenAICompatConfig{
		Provider:     providerName,
		BaseURL:      strings.TrimSpace(cfg.BaseURL),
		APIKey:       strings.TrimSpace(cfg.APIKey),
		Model:        model,
		Timeout:      timeout,
		MaxRetries:   retries,
		Temperature:  segmentationTemperature,
		MaxTokens:    defaultMaxTokens,
		AllowNetwork: cfg.AllowNetwork,
		RetryDelays:  cfg.retryDelays,
	})
	return &RealPipeline{
		provider:     p,
		providerName: providerName,
		model:        model,
		segSkill:     segSkill,
		enrich:       NewEnrichPipeline(p, enrichSkill),
		matchSkill:   matchSkill,
		matcher:      NewMatchPipeline(p, matchSkill),
	}, nil
}

// resolveSkillsRoot 定位 skills 根目录；只接受显式路径或从当前目录向上查找，
// 不读取环境变量。
func resolveSkillsRoot(explicit string) (string, error) {
	if dir := strings.TrimSpace(explicit); dir != "" {
		return dir, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", apperr.New(apperr.CodeSkillMissing).WithCause(err)
	}
	root, ok := skill.FindRoot(cwd)
	if !ok {
		return "", apperr.NewDetail(apperr.CodeSkillMissing, "skills_root",
			"从 "+cwd+" 向上未找到 skills/"+segmentationSkillDir+"/SKILL.md")
	}
	return root, nil
}

// Split 用真实模型拆分窗口：segmentation 提示词 → Provider → V1~V12 校验。
// 解析/校验失败时追加修复提示重试一次（总调用 ≤2）；仍失败返回 40003/40004。
func (p *RealPipeline) Split(ctx context.Context, req ai.SplitRequest) (ai.SplitResult, error) {
	if p == nil || p.provider == nil || p.segSkill == nil {
		return ai.SplitResult{}, apperr.NewDetail(apperr.CodeSkillMissing, "skill", "split 编排缺少 Provider 或技能配置")
	}
	if err := ctx.Err(); err != nil {
		return ai.SplitResult{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
	}
	if len(req.Messages) == 0 {
		return ai.SplitResult{}, apperr.NewDetail(apperr.CodeSplitInvalid, "messages", "窗口为空")
	}

	built, err := prompt.BuildSegmentation(p.segSkill.Body, p.segSkill.Schema, req)
	if err != nil {
		return ai.SplitResult{}, err
	}
	win := schema.Window{
		StartSeqNo: req.Messages[0].SeqNo,
		EndSeqNo:   req.Messages[len(req.Messages)-1].SeqNo,
		Messages:   req.Messages,
	}

	var totalIn, totalOut int
	var latencyMS int64
	current := built
	currentResp, err := p.complete(ctx, provider.KindSplit, current)
	if err != nil {
		return ai.SplitResult{}, err
	}
	totalIn += currentResp.TokensIn
	totalOut += currentResp.TokensOut
	latencyMS += currentResp.Latency.Milliseconds()

	result, parseErr := schema.ParseAndValidate(currentResp.Content, win, req.MaxSegments)
	if parseErr != nil {
		if !schema.IsRetryable(parseErr) {
			return ai.SplitResult{}, parseErr
		}
		// 03 5.6：失败后换“修复提示 + 上次错误原因”重试 1 次（总计 ≤2 次调用）。
		repair := prompt.BuildRepair(currentResp.Content, repairReason(parseErr))
		repairedResp, callErr := p.complete(ctx, provider.KindSplit, repair)
		if callErr != nil {
			return ai.SplitResult{}, callErr
		}
		totalIn += repairedResp.TokensIn
		totalOut += repairedResp.TokensOut
		latencyMS += repairedResp.Latency.Milliseconds()
		result, err = schema.ParseAndValidate(repairedResp.Content, win, req.MaxSegments)
		if err != nil {
			return ai.SplitResult{}, err
		}
		current = repair
		currentResp = repairedResp
	}

	providerName := currentResp.Provider
	if providerName == "" {
		providerName = p.provider.Name()
	}
	model := currentResp.Model
	if model == "" {
		model = p.provider.Model()
	}
	result.Meta = ai.Meta{
		Provider:      providerName,
		Model:         model,
		PromptVersion: current.Version,
		SkillVersion:  p.segSkill.Version,
		TokensIn:      totalIn,
		TokensOut:     totalOut,
		LatencyMS:     latencyMS,
		Normalized:    result.Normalized,
		Stage:         "split",
	}
	return result, nil
}

// Enrich 复用 EnrichPipeline：enrich 提示词 → Provider → enrich-1.0 校验。
func (p *RealPipeline) Enrich(ctx context.Context, req ai.PipelineRequest) (ai.PipelineResult, error) {
	if p == nil || p.enrich == nil {
		return ai.PipelineResult{}, apperr.NewDetail(apperr.CodeSkillMissing, "skill", "enrich 编排缺少 Provider 或技能配置")
	}
	return p.enrich.Enrich(ctx, req)
}

// Match 接入 match-1.0；任何失败都安全降为 different，不向调用方返回错误，
// 保证归并失败不会阻断片段落库（docs/03 5.9.4、AC-31）。
func (p *RealPipeline) Match(ctx context.Context, req ai.MatchRequest) (ai.MatchVerdict, error) {
	if p == nil || p.matcher == nil {
		return safeDifferent("归并判定未配置"), nil
	}
	verdict, err := p.matcher.Match(ctx, req)
	if err != nil {
		reason := "归并判定失败，按 different 处理"
		if code := apperr.From(err).Code; code != 0 {
			reason = fmt.Sprintf("归并判定失败（%d），按 different 处理", code)
		}
		return safeDifferent(reason), nil
	}
	return verdict, nil
}

func safeDifferent(reason string) ai.MatchVerdict {
	return ai.MatchVerdict{
		Verdict:          ai.VerdictDifferent,
		TargetQuestionID: 0,
		Score:            0,
		Reason:           reason,
		Degraded:         true,
	}
}

func (p *RealPipeline) complete(ctx context.Context, kind string, built prompt.Built) (provider.ChatResponse, error) {
	return p.provider.Complete(ctx, provider.ChatRequest{
		Kind: kind,
		Messages: []provider.Message{
			{Role: "system", Content: built.System},
			{Role: "user", Content: built.User},
		},
		Temperature: segmentationTemperature,
		MaxTokens:   defaultMaxTokens,
	})
}

// repairReason 只取业务错误码的字段与原因，不回显模型输出正文。
func repairReason(err error) string {
	e := apperr.From(err)
	if e != nil && len(e.Details) > 0 {
		d := e.Details[0]
		if d.Field != "" {
			return d.Field + ": " + d.Reason
		}
		return d.Reason
	}
	if e != nil && e.Message != "" {
		return e.Message
	}
	return "输出不符合 schema"
}
