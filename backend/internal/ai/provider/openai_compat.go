package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// OpenAICompatConfig 是 OpenAI 兼容服务（DeepSeek 等）的配置。
//
// AllowNetwork 默认 false：任何调用都直接返回 40001，不发起网络请求。
// 只有显式设置 AllowNetwork=true 且 BaseURL/APIKey 非空时才会出网。
// 本包不读取环境变量，不记录、不打印 APIKey 与消息正文。
type OpenAICompatConfig struct {
	Provider     string          // 记录到 split_jobs.provider，默认 "openai_compat"
	BaseURL      string          // 如 https://api.deepseek.com 或 https://api.deepseek.com/v1
	APIKey       string          // 只放请求头，不写日志、不进错误
	Model        string          // 如 deepseek-chat
	Timeout      time.Duration   // 默认 60s；matcher 可由调用方用更短的 context
	MaxRetries   int             // 0 = 默认重试 2 次；负数 = 不重试
	Temperature  float64         // 0~0.2，结构化任务
	MaxTokens    int             // 默认 2000
	AllowNetwork bool            // 默认 false，禁止出网
	RetryDelays  []time.Duration // 可选：覆盖默认退避 2s/8s，主要供测试使用
}

// OpenAICompat 是 OpenAI 兼容协议（/chat/completions）的模型客户端。
type OpenAICompat struct {
	cfg    OpenAICompatConfig
	client *http.Client
}

// NewOpenAICompat 构造客户端，不发起任何请求。
func NewOpenAICompat(cfg OpenAICompatConfig) *OpenAICompat {
	if cfg.Provider == "" {
		cfg.Provider = "openai_compat"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 2
	}
	if cfg.MaxRetries < 0 {
		cfg.MaxRetries = 0
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 2000
	}
	if cfg.Temperature < 0 {
		cfg.Temperature = 0
	}
	return &OpenAICompat{
		cfg:    cfg,
		client: &http.Client{Timeout: cfg.Timeout},
	}
}

// Name 返回 provider 名称。
func (o *OpenAICompat) Name() string {
	if o == nil {
		return ""
	}
	return o.cfg.Provider
}

// Model 返回默认模型名。
func (o *OpenAICompat) Model() string {
	if o == nil {
		return ""
	}
	return o.cfg.Model
}

// Configured 报告配置是否足够发起真实调用（不验证网络）。
func (o *OpenAICompat) Configured() bool {
	return o != nil && strings.TrimSpace(o.cfg.BaseURL) != "" && strings.TrimSpace(o.cfg.APIKey) != ""
}

// Complete 发送一次对话请求。
//
// AllowNetwork=false 时直接返回 40001，不发起任何网络请求。
// 开启后：单次调用默认 60s 超时；网络错误、429 与 5xx 最多重试 2 次
// （默认退避 2s/8s；429 带 Retry-After 时按该值等待）。
// 错误映射遵循 docs/03 4.6：超时 40002、网络失败/上游 4xx/5xx 40001、
// 429 重试耗尽 40006；错误只含业务码，不含 APIKey 与正文。
func (o *OpenAICompat) Complete(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	if o == nil {
		return ChatResponse{}, apperr.New(apperr.CodeModelUnavailable)
	}
	if !o.cfg.AllowNetwork {
		return ChatResponse{}, apperr.New(apperr.CodeModelUnavailable).
			WithCause(errors.New("openai_compat: 真实模型调用未启用（AllowNetwork=false）"))
	}
	if !o.Configured() {
		return ChatResponse{}, apperr.New(apperr.CodeModelUnavailable).
			WithCause(errors.New("openai_compat: base_url 或 api_key 未配置"))
	}
	if err := ctx.Err(); err != nil {
		return ChatResponse{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
	}
	if len(req.Messages) == 0 {
		return ChatResponse{}, apperr.New(apperr.CodeInvalidParam).
			WithDetails(apperr.Detail{Field: "messages", Reason: "不能为空"})
	}

	model := req.Model
	if model == "" {
		model = o.cfg.Model
	}
	body, err := o.buildPayload(req, model)
	if err != nil {
		return ChatResponse{}, apperr.New(apperr.CodeInternal).WithCause(err)
	}

	started := time.Now()
	var lastErr error
	for attempt := 0; attempt <= o.cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			if delay := o.retryDelay(attempt, lastErr); delay > 0 {
				if err := sleepContext(ctx, delay); err != nil {
					return ChatResponse{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
				}
			}
			if err := ctx.Err(); err != nil {
				return ChatResponse{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
			}
		}
		resp, err := o.doOnce(ctx, body)
		if err == nil {
			resp.Provider = o.cfg.Provider
			resp.Model = model
			resp.Latency = time.Since(started)
			return resp, nil
		}
		lastErr = err
		if !retryable(ctx, err) {
			break
		}
	}
	return ChatResponse{}, mapTransportError(lastErr)
}

// retryDelay 计算下一轮重试前的等待：429 优先用 Retry-After，否则用配置的
// 退避表（默认 2s/8s）。
func (o *OpenAICompat) retryDelay(attempt int, lastErr error) time.Duration {
	var se *statusError
	if errors.As(lastErr, &se) && se.Code == http.StatusTooManyRequests && se.HasRetryAfter {
		return se.RetryAfter
	}
	if len(o.cfg.RetryDelays) > 0 {
		idx := attempt - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(o.cfg.RetryDelays) {
			idx = len(o.cfg.RetryDelays) - 1
		}
		return o.cfg.RetryDelays[idx]
	}
	return backoff(attempt)
}

// buildPayload 组装 OpenAI 兼容请求体，便于单测核对字段。
func (o *OpenAICompat) buildPayload(req ChatRequest, model string) ([]byte, error) {
	temp := req.Temperature
	if temp == 0 {
		temp = o.cfg.Temperature
	}
	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = o.cfg.MaxTokens
	}
	payload := map[string]any{
		"model":       model,
		"messages":    req.Messages,
		"temperature": temp,
		"max_tokens":  maxTokens,
		"stream":      false,
		"response_format": map[string]string{
			"type": "json_object",
		},
	}
	return json.Marshal(payload)
}

type openAIResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (o *OpenAICompat) doOnce(ctx context.Context, body []byte) (ChatResponse, error) {
	url := strings.TrimRight(o.cfg.BaseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, &permanentError{message: "openai_compat: 请求地址不合法", cause: err}
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+o.cfg.APIKey)

	httpResp, err := o.client.Do(httpReq)
	if err != nil {
		return ChatResponse{}, err
	}
	defer httpResp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, 4<<20))
	if err != nil {
		return ChatResponse{}, err
	}
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		retryAfter, ok := parseRetryAfter(httpResp.Header.Get("Retry-After"))
		return ChatResponse{}, &statusError{
			Code:          httpResp.StatusCode,
			RetryAfter:    retryAfter,
			HasRetryAfter: ok,
		}
	}

	var parsed openAIResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		// 不携带原始响应体，避免上游把敏感内容回显进错误链。
		return ChatResponse{}, &permanentError{message: "openai_compat: 响应不是合法 JSON", cause: err}
	}
	if len(parsed.Choices) == 0 {
		return ChatResponse{}, &permanentError{message: "openai_compat: 响应没有 choices"}
	}
	return ChatResponse{
		Content:   parsed.Choices[0].Message.Content,
		TokensIn:  parsed.Usage.PromptTokens,
		TokensOut: parsed.Usage.CompletionTokens,
	}, nil
}

type statusError struct {
	Code          int
	RetryAfter    time.Duration
	HasRetryAfter bool
}

func (e *statusError) Error() string {
	return fmt.Sprintf("openai_compat: HTTP %d", e.Code)
}

// permanentError 表示重试也不会变好的响应（非法 JSON 信封、缺少 choices 等）。
type permanentError struct {
	message string
	cause   error
}

func (e *permanentError) Error() string {
	if e.cause != nil {
		return e.message + ": " + e.cause.Error()
	}
	return e.message
}

func (e *permanentError) Unwrap() error { return e.cause }

// retryable 判断失败后是否值得重试：仅网络层错误、429 与 5xx 重试；
// 超时、context 结束、非法响应信封、其余 4xx 不重试。
func retryable(ctx context.Context, err error) bool {
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	if isTimeout(err) {
		return false
	}
	var pe *permanentError
	if errors.As(err, &pe) {
		return false
	}
	var se *statusError
	if errors.As(err, &se) {
		return se.Code == http.StatusTooManyRequests || se.Code >= 500
	}
	return true // 其余按网络层错误处理
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func mapTransportError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || isTimeout(err) {
		return apperr.New(apperr.CodeModelTimeout).WithCause(err)
	}
	var se *statusError
	if errors.As(err, &se) {
		if se.Code == http.StatusTooManyRequests {
			return apperr.New(apperr.CodeModelRateLimited).WithCause(err)
		}
		return apperr.New(apperr.CodeModelUnavailable).WithCause(err)
	}
	return apperr.New(apperr.CodeModelUnavailable).WithCause(err)
}

// parseRetryAfter 解析秒数或 HTTP 日期；第二个返回值表示响应是否带了可识别的
// Retry-After（包括 0，表示可立即重试）。
func parseRetryAfter(raw string) (time.Duration, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(raw); err == nil {
		if secs < 0 {
			return 0, true
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(raw); err == nil {
		if d := time.Until(t); d > 0 {
			return d, true
		}
		return 0, true
	}
	return 0, false
}

// backoff 是默认退避：第 1 次重试前 2s，第 2 次前 8s（docs/03 5.6）。
func backoff(attempt int) time.Duration {
	switch attempt {
	case 1:
		return 2 * time.Second
	default:
		return 8 * time.Second
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
