package provider

import (
	"context"
	"fmt"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// Mock 是确定性的模型传输 Mock：同一输入序列永远产出同一输出序列。
//
// 它按 Kind 维护脚本队列，先进先出；队列为空时返回 Fallback（默认是一个
// 合法的空 JSON 对象）。记录每次调用，便于断言"没有真实出网"。
type Mock struct {
	mu        sync.Mutex
	name      string
	model     string
	queue     map[string][]string
	fallback  string
	calls     []ChatRequest
	latency   time.Duration
	failWith  error
	callCount int
}

// NewMock 构造一个不访问网络的确定性 Mock。
func NewMock() *Mock {
	return &Mock{
		name:     "mock",
		model:    "mock-deterministic",
		queue:    make(map[string][]string),
		fallback: `{"schema_version":"1.0"}`,
		latency:  time.Millisecond,
	}
}

// NewMockWithName 便于测试不同 provider 名称的日志。
func NewMockWithName(name, model string) *Mock {
	m := NewMock()
	if name != "" {
		m.name = name
	}
	if model != "" {
		m.model = model
	}
	return m
}

// Name 返回 provider 名称。
func (m *Mock) Name() string { return m.name }

// Model 返回模型名。
func (m *Mock) Model() string { return m.model }

// Script 为某类调用追加脚本响应，按调用顺序消费。
func (m *Mock) Script(kind string, responses ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queue[kind] = append(m.queue[kind], responses...)
}

// SetFallback 设置脚本耗尽后的固定响应。
func (m *Mock) SetFallback(content string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fallback = content
}

// FailWith 让后续调用返回指定错误，用于测试降级路径。
func (m *Mock) FailWith(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failWith = err
}

// Calls 返回已发生的调用副本。
func (m *Mock) Calls() []ChatRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ChatRequest, len(m.calls))
	copy(out, m.calls)
	return out
}

// CallCount 返回调用次数。
func (m *Mock) CallCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.callCount
}

// Complete 返回脚本队列中的下一条响应；不访问网络。
func (m *Mock) Complete(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	if err := ctx.Err(); err != nil {
		return ChatResponse{}, apperr.New(apperr.CodeModelTimeout).WithCause(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	m.callCount++
	m.calls = append(m.calls, req)

	if m.failWith != nil {
		return ChatResponse{}, m.failWith
	}

	content := m.fallback
	if q := m.queue[req.Kind]; len(q) > 0 {
		content = q[0]
		m.queue[req.Kind] = q[1:]
	}

	model := req.Model
	if model == "" {
		model = m.model
	}
	return ChatResponse{
		Content:   content,
		Model:     model,
		Provider:  m.name,
		TokensIn:  countChars(req),
		TokensOut: utf8.RuneCountInString(content),
		Latency:   m.latency,
	}, nil
}

func countChars(req ChatRequest) int {
	n := 0
	for _, msg := range req.Messages {
		n += utf8.RuneCountInString(msg.Content)
	}
	return n
}

// Compile-time assertion.
var _ Provider = (*Mock)(nil)

// Describe 返回便于日志的简短描述（不含任何消息正文）。
func (m *Mock) Describe() string {
	return fmt.Sprintf("provider=%s model=%s calls=%d", m.name, m.model, m.CallCount())
}
