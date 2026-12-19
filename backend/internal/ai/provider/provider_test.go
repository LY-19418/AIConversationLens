package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func TestOpenAICompatDisabledDoesNotCallNetwork(t *testing.T) {
	p := NewOpenAICompat(OpenAICompatConfig{
		BaseURL: "http://127.0.0.1:1",
		APIKey:  "test-key",
		Model:   "deepseek-chat",
	})
	started := time.Now()
	_, err := p.Complete(context.Background(), ChatRequest{
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	if !apperr.Is(err, apperr.CodeModelUnavailable) {
		t.Fatalf("未启用网络期望 40001，实际 %v", err)
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("禁用网络时不应发起请求，耗时 %v", elapsed)
	}
	if p.Name() != "openai_compat" || p.Model() != "deepseek-chat" {
		t.Fatalf("Name/Model 不符: %s/%s", p.Name(), p.Model())
	}
}

func TestOpenAICompatBuildPayload(t *testing.T) {
	p := NewOpenAICompat(OpenAICompatConfig{
		BaseURL:     "https://api.example.com/v1",
		APIKey:      "secret",
		Model:       "deepseek-chat",
		Temperature: 0.1,
		MaxTokens:   2000,
	})
	raw, err := p.buildPayload(ChatRequest{
		Messages: []Message{
			{Role: "system", Content: "sys"},
			{Role: "user", Content: "hello"},
		},
	}, "deepseek-chat")
	if err != nil {
		t.Fatalf("buildPayload: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("payload 不是 JSON: %v", err)
	}
	if payload["model"] != "deepseek-chat" {
		t.Fatalf("model = %v", payload["model"])
	}
	if payload["temperature"] != 0.1 {
		t.Fatalf("temperature = %v", payload["temperature"])
	}
	if payload["max_tokens"] != float64(2000) {
		t.Fatalf("max_tokens = %v", payload["max_tokens"])
	}
	if payload["stream"] != false {
		t.Fatalf("stream 应为 false")
	}
	format, ok := payload["response_format"].(map[string]any)
	if !ok || format["type"] != "json_object" {
		t.Fatalf("response_format 不符: %v", payload["response_format"])
	}
	messages, ok := payload["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages 不符: %v", payload["messages"])
	}
}

func TestMockDeterministic(t *testing.T) {
	build := func() *Mock {
		m := NewMock()
		m.Script(KindSplit, `{"one":1}`, `{"two":2}`)
		return m
	}
	req := ChatRequest{Kind: KindSplit, Messages: []Message{{Role: "user", Content: "abc"}}}

	first, err := build().Complete(context.Background(), req)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := build().Complete(context.Background(), req)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first.Content != second.Content || first.TokensIn != second.TokensIn || first.TokensOut != second.TokensOut {
		t.Fatalf("同输入输出不一致: %+v vs %+v", first, second)
	}
	if first.Content != `{"one":1}` {
		t.Fatalf("脚本未按顺序消费: %q", first.Content)
	}
}

func TestMockQueueAndCalls(t *testing.T) {
	m := NewMock()
	m.Script(KindSplit, "a", "b")
	ctx := context.Background()

	if _, err := m.Complete(ctx, ChatRequest{Kind: KindSplit}); err != nil {
		t.Fatalf("call 1: %v", err)
	}
	if _, err := m.Complete(ctx, ChatRequest{Kind: KindSplit}); err != nil {
		t.Fatalf("call 2: %v", err)
	}
	third, err := m.Complete(ctx, ChatRequest{Kind: KindSplit})
	if err != nil {
		t.Fatalf("call 3: %v", err)
	}
	if third.Content != m.fallback {
		t.Fatalf("脚本耗尽应回退，实际 %q", third.Content)
	}
	if m.CallCount() != 3 || len(m.Calls()) != 3 {
		t.Fatalf("调用记录不符: %d/%d", m.CallCount(), len(m.Calls()))
	}

	m.FailWith(errors.New("boom"))
	if _, err := m.Complete(ctx, ChatRequest{Kind: KindSplit}); err == nil {
		t.Fatalf("FailWith 后应返回错误")
	}
}

func TestMockRespectsContext(t *testing.T) {
	m := NewMock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Complete(ctx, ChatRequest{}); !apperr.Is(err, apperr.CodeModelTimeout) {
		t.Fatalf("取消的 context 期望 40002，实际 %v", err)
	}
}

func TestOpenAICompatDefaults(t *testing.T) {
	p := NewOpenAICompat(OpenAICompatConfig{})
	if p.cfg.Timeout != 60*time.Second || p.cfg.MaxRetries != 2 || p.cfg.MaxTokens != 2000 {
		t.Fatalf("默认值不符: timeout=%v retries=%d maxTokens=%d", p.cfg.Timeout, p.cfg.MaxRetries, p.cfg.MaxTokens)
	}
	if p.cfg.Provider != "openai_compat" {
		t.Fatalf("默认 provider = %q", p.cfg.Provider)
	}
	if p.Configured() {
		t.Fatalf("空配置不应视为已配置")
	}
	if off := NewOpenAICompat(OpenAICompatConfig{MaxRetries: -1}); off.cfg.MaxRetries != 0 {
		t.Fatalf("负 MaxRetries 应关闭重试，实际 %d", off.cfg.MaxRetries)
	}
}

func TestOpenAICompat429RetryAfterSuccess(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer sk-provider-secret" {
			t.Errorf("Authorization 请求头不符")
		}
		if r.URL.Path != "/chat/completions" {
			t.Errorf("请求路径不符: %s", r.URL.Path)
		}
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"UPSTREAM_BODY_SECRET"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":12,"completion_tokens":7}}`))
	}))
	defer srv.Close()

	p := NewOpenAICompat(OpenAICompatConfig{
		BaseURL: srv.URL, APIKey: "sk-provider-secret", Model: "deepseek-chat",
		AllowNetwork: true, RetryDelays: []time.Duration{10 * time.Second, 10 * time.Second},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	started := time.Now()
	resp, err := p.Complete(ctx, ChatRequest{Messages: []Message{{Role: "user", Content: "hello"}}})
	if err != nil {
		t.Fatalf("429 后重试应成功: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("应先 429 再成功，共 2 次调用，实际 %d", calls.Load())
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("应遵循 Retry-After: 0 立即重试，耗时 %v", elapsed)
	}
	if resp.Content != `{"ok":true}` || resp.TokensIn != 12 || resp.TokensOut != 7 {
		t.Fatalf("响应不符: %+v", resp)
	}
	if resp.Provider != "openai_compat" || resp.Model != "deepseek-chat" || resp.Latency <= 0 {
		t.Fatalf("元数据不符: %+v", resp)
	}
}

func TestOpenAICompatFailureMapping(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		want      apperr.Code
		wantCalls int32
	}{
		{"5xx 重试 2 次后 40001", http.StatusServiceUnavailable, `{"error":"UPSTREAM_BODY_SECRET"}`, apperr.CodeModelUnavailable, 3},
		{"500 重试 2 次后 40001", http.StatusInternalServerError, `{"error":"UPSTREAM_BODY_SECRET"}`, apperr.CodeModelUnavailable, 3},
		{"429 无 Retry-After 重试 2 次后 40006", http.StatusTooManyRequests, `{"error":"UPSTREAM_BODY_SECRET"}`, apperr.CodeModelRateLimited, 3},
		{"401 不重试直接 40001", http.StatusUnauthorized, `{"error":"UPSTREAM_BODY_SECRET"}`, apperr.CodeModelUnavailable, 1},
		{"400 不重试直接 40001", http.StatusBadRequest, `{"error":"UPSTREAM_BODY_SECRET"}`, apperr.CodeModelUnavailable, 1},
		{"200 但响应不是 JSON 不重试", http.StatusOK, `<html>UPSTREAM_BODY_SECRET</html>`, apperr.CodeModelUnavailable, 1},
		{"200 但缺少 choices 不重试", http.StatusOK, `{"choices":[],"usage":{}}`, apperr.CodeModelUnavailable, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			p := NewOpenAICompat(OpenAICompatConfig{
				BaseURL: srv.URL, APIKey: "sk-provider-secret", Model: "deepseek-chat",
				AllowNetwork: true, RetryDelays: []time.Duration{time.Millisecond, time.Millisecond},
			})
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, err := p.Complete(ctx, ChatRequest{Messages: []Message{{Role: "user", Content: "SECRET_PROMPT_BODY"}}})
			if !apperr.Is(err, tc.want) {
				t.Fatalf("期望 %d，实际 %v", tc.want, err)
			}
			if calls.Load() != tc.wantCalls {
				t.Fatalf("调用次数期望 %d，实际 %d", tc.wantCalls, calls.Load())
			}
			for _, secret := range []string{"sk-provider-secret", "UPSTREAM_BODY_SECRET", "SECRET_PROMPT_BODY"} {
				if strings.Contains(fmt.Sprintf("%+v", err), secret) {
					t.Fatalf("错误泄漏敏感内容 %q", secret)
				}
			}
		})
	}
}

func TestOpenAICompatTimeoutMapping(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
	}))
	defer srv.Close()

	p := NewOpenAICompat(OpenAICompatConfig{
		BaseURL: srv.URL, APIKey: "sk-provider-secret", Model: "deepseek-chat",
		Timeout: 60 * time.Millisecond, AllowNetwork: true,
		RetryDelays: []time.Duration{time.Millisecond, time.Millisecond},
	})
	started := time.Now()
	_, err := p.Complete(context.Background(), ChatRequest{Messages: []Message{{Role: "user", Content: "SECRET_PROMPT_BODY"}}})
	if !apperr.Is(err, apperr.CodeModelTimeout) {
		t.Fatalf("超时期望 40002，实际 %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("超时不应重试，实际调用 %d 次", calls.Load())
	}
	if elapsed := time.Since(started); elapsed > 400*time.Millisecond {
		t.Fatalf("超时未及时返回: %v", elapsed)
	}
}

func TestOpenAICompatDoesNotReadEnvOrLeakKey(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	defer srv.Close()

	t.Setenv("DEEPSEEK_API_KEY", "sk-env-secret")
	t.Setenv("OPENAI_API_KEY", "sk-env-secret")
	p := NewOpenAICompat(OpenAICompatConfig{BaseURL: srv.URL, APIKey: "", Model: "deepseek-chat", AllowNetwork: true})
	_, err := p.Complete(context.Background(), ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}})
	if !apperr.Is(err, apperr.CodeModelUnavailable) {
		t.Fatalf("缺少显式 APIKey 期望 40001，实际 %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("不应出网，实际 %d 次", calls.Load())
	}
	if strings.Contains(fmt.Sprintf("%+v", err), "sk-env-secret") {
		t.Fatalf("错误不应包含环境变量密钥")
	}
}

func TestParseRetryAfter(t *testing.T) {
	if d, ok := parseRetryAfter("3"); !ok || d != 3*time.Second {
		t.Fatalf("秒数解析不符: %v %v", d, ok)
	}
	if d, ok := parseRetryAfter("0"); !ok || d != 0 {
		t.Fatalf("0 应识别为立即重试: %v %v", d, ok)
	}
	if _, ok := parseRetryAfter(""); ok {
		t.Fatalf("空值不应识别为 Retry-After")
	}
	if _, ok := parseRetryAfter("nonsense"); ok {
		t.Fatalf("非法值不应识别为 Retry-After")
	}
	past := time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat)
	if d, ok := parseRetryAfter(past); !ok || d != 0 {
		t.Fatalf("过期 HTTP 日期应立即重试: %v %v", d, ok)
	}
}

var _ Provider = (*OpenAICompat)(nil)
