// Package provider 定义模型服务的传输层接口。
//
// 本包只负责"把一组消息发给模型、取回文本"，不解析业务 schema、不判定阈值、
// 不写库。OpenAICompat 仅在显式 AllowNetwork=true 时出网（第二批 A2-02）；
// Mock 始终不发请求。两者都不读取环境变量，也不打印 APIKey 与正文。
package provider

import (
	"context"
	"time"
)

// 调用种类，用于日志、Mock 脚本与提示词路由；不会发送给真实模型。
const (
	KindSplit  = "split"
	KindEnrich = "enrich"
	KindMatch  = "match"
)

// Message 是 OpenAI 兼容格式的一条消息。
type Message struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

// ChatRequest 是一次模型调用的最小输入。
type ChatRequest struct {
	Kind        string // split | enrich | match，仅内部使用
	Model       string // 空则用 provider 默认模型
	Messages    []Message
	Temperature float64
	MaxTokens   int
	Metadata    map[string]string // 仅日志/调试，不发送给模型
}

// ChatResponse 是一次模型调用的文本结果。
type ChatResponse struct {
	Content   string
	Model     string
	Provider  string
	TokensIn  int
	TokensOut int
	Latency   time.Duration
}

// Provider 是唯一允许出网的模型接口。真实实现必须设置超时并尊重 context。
//
// 超时与重试约定（03 5.6）：单次 60s（matcher 30s），网络错误/429/5xx 重试 2 次，
// 默认退避 2s/8s，429 带 Retry-After 时按该值等待。
type Provider interface {
	Name() string
	Model() string
	Complete(ctx context.Context, req ChatRequest) (ChatResponse, error)
}
