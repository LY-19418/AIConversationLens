// Package api 是 A-01/A-02/A-03 的黑盒测试骨架。
//
// 设计约束（docs/11 Q1-02）：
//   - 独立 Go module，只用标准库 net/http，不 import 后端代码；
//   - 基址 AILENS_BASE_URL 默认 http://127.0.0.1:8080；
//   - token AILENS_TOKEN 默认 dev-token；
//   - 服务不可用时 t.Skip 并写明原因，不把"没跑"伪装成"通过"。
//
// 所有写操作用独立的构造会话（platform_conversation_id 带运行期随机后缀），
// 不依赖库内已有数据，也不在断言里假设空库。
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// 默认值与 AGENTS.md / docs/11 / docs/03 4.1 保持一致。
const (
	DefaultBaseURL = "http://127.0.0.1:8080"
	DefaultToken   = "dev-token"
)

// CodeNoToken / CodeBadToken / CodeTooManyMessages 等常量只用于断言，
// 事实来源是 docs/03 4.6，这里不复制整张表。
const (
	CodeOK               = 0
	CodeInvalidParam     = 10001
	CodeMalformedJSON    = 10002
	CodeUnsupported      = 10003
	CodeTooLong          = 10004
	CodeBodyTooLarge     = 10006
	CodeMissingToken     = 20001
	CodeInvalidToken     = 20002
	CodeTooManyMessages  = 30009
	CodeIdempotencyReuse = 30010
	CodeNotReady         = 50003
)

// Config 是黑盒测试的运行配置。
type Config struct {
	BaseURL string
	Token   string
	Timeout time.Duration
}

// LoadConfig 从环境变量读取配置，缺省值与任务书一致。
func LoadConfig() Config {
	base := strings.TrimSpace(os.Getenv("AILENS_BASE_URL"))
	if base == "" {
		base = DefaultBaseURL
	}
	token := os.Getenv("AILENS_TOKEN")
	if strings.TrimSpace(token) == "" {
		token = DefaultToken
	}
	return Config{
		BaseURL: strings.TrimRight(base, "/"),
		Token:   token,
		Timeout: 10 * time.Second,
	}
}

// Client 是极简的 HTTP 客户端。
type Client struct {
	cfg  Config
	http *http.Client
}

// NewClient 构造客户端。
func NewClient(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: timeout}}
}

// Config 返回客户端配置。
func (c *Client) Config() Config { return c.cfg }

// Envelope 是 docs/03 4.1.1 的统一响应包裹。Data 保留原始 JSON，
// 便于按用例断言字段是否存在（例如 rejected 的 message_id 必须显式为 null）。
type Envelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data"`
	RequestID string          `json:"request_id"`
	Details   []Detail        `json:"details"`
}

// Detail 是字段级错误原因。
type Detail struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// Response 是一次调用的结果。
type Response struct {
	Status   int
	Header   http.Header
	Body     []byte
	Envelope Envelope
}

// HasHeader 报告响应头是否存在。
func (r Response) HasHeader(name string) bool { return r.Header.Get(name) != "" }

// Do 发送请求。path 必须是以 / 开头的完整路径（含或不含 /api/v1 前缀）。
// body 为 nil 时不发送请求体；headers 中的键值会覆盖默认头。
func (c *Client) Do(ctx context.Context, method, path string, body []byte, headers map[string]string) (Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, reader)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return Response{}, err
	}

	out := Response{Status: resp.StatusCode, Header: resp.Header, Body: raw}
	// 4xx/5xx 也可能带完整包裹；解析失败不在这里判失败，由用例断言。
	_ = json.Unmarshal(raw, &out.Envelope)
	return out, nil
}

// Get 发送带鉴权的 GET。
func (c *Client) Get(ctx context.Context, path string) (Response, error) {
	return c.Do(ctx, http.MethodGet, path, nil, AuthHeader(c.cfg.Token))
}

// GetAnon 发送不带鉴权的 GET。
func (c *Client) GetAnon(ctx context.Context, path string) (Response, error) {
	return c.Do(ctx, http.MethodGet, path, nil, nil)
}

// PostJSON 发送带鉴权的 POST。
func (c *Client) PostJSON(ctx context.Context, path string, body []byte, headers map[string]string) (Response, error) {
	all := AuthHeader(c.cfg.Token)
	for k, v := range headers {
		all[k] = v
	}
	return c.Do(ctx, http.MethodPost, path, body, all)
}

// AuthHeader 构造 Bearer 头；token 为空时返回空 map（用于"无 token"用例）。
func AuthHeader(token string) map[string]string {
	if strings.TrimSpace(token) == "" {
		return map[string]string{}
	}
	return map[string]string{"Authorization": "Bearer " + token}
}

// SkipIfUnavailable 在服务不可用时 skip，并说明期望的启动方式。
// 只探测 A-01，不消耗写权限，也不依赖数据库就绪。
func SkipIfUnavailable(t *testing.T, c *Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	probe := NewClient(Config{BaseURL: c.cfg.BaseURL, Token: c.cfg.Token, Timeout: 3 * time.Second})
	resp, err := probe.GetAnon(ctx, "/health")
	if err != nil {
		t.Skipf("服务不可用，跳过：%s 未响应（%v）。启动方式：cd backend && go run ./cmd/server（默认 127.0.0.1:8080）", c.cfg.BaseURL, err)
		return
	}
	if resp.Status != http.StatusOK {
		t.Skipf("服务不可用，跳过：GET /health 返回 %d，期望 200。检查后端是否完成启动与迁移", resp.Status)
	}
}

// UniqueSuffix 返回本次进程内唯一的短后缀，用于隔离构造数据。
func UniqueSuffix() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

// RequireStatus 断言 HTTP 状态码。
func RequireStatus(t *testing.T, r Response, want int) {
	t.Helper()
	if r.Status != want {
		t.Fatalf("HTTP 状态 = %d，期望 %d；body=%s", r.Status, want, truncate(r.Body, 600))
	}
}

// RequireCode 断言业务码。
func RequireCode(t *testing.T, r Response, want int) {
	t.Helper()
	if r.Envelope.Code != want {
		t.Fatalf("code = %d，期望 %d；message=%q body=%s",
			r.Envelope.Code, want, r.Envelope.Message, truncate(r.Body, 600))
	}
}

// DecodeData 把 data 反序列化到目标结构。
func (r Response) DecodeData(t *testing.T, target any) {
	t.Helper()
	if len(r.Envelope.Data) == 0 || string(r.Envelope.Data) == "null" {
		t.Fatalf("data 为空，无法解析；body=%s", truncate(r.Body, 600))
	}
	if err := json.Unmarshal(r.Envelope.Data, target); err != nil {
		t.Fatalf("解析 data 失败：%v；data=%s", err, truncate(r.Envelope.Data, 600))
	}
}

// RawObject 把 data 解析成通用 map，用于"字段是否存在"这类断言。
func (r Response) RawObject(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	r.DecodeData(t, &m)
	return m
}

// RequireRequestID 断言包裹里有非空 request_id，并尽量与响应头一致（TC-102）。
func RequireRequestID(t *testing.T, r Response) {
	t.Helper()
	if strings.TrimSpace(r.Envelope.RequestID) == "" {
		t.Fatalf("request_id 为空；body=%s", truncate(r.Body, 400))
	}
	if header := r.Header.Get("X-Request-Id"); header != "" && header != r.Envelope.RequestID {
		t.Fatalf("X-Request-Id=%q 与体内 request_id=%q 不一致", header, r.Envelope.RequestID)
	}
}

// RequireNoInternalLeak 断言 message 不含堆栈、SQL、表名或状态码（TC-104）。
func RequireNoInternalLeak(t *testing.T, r Response) {
	t.Helper()
	msg := strings.ToLower(r.Envelope.Message)
	for _, bad := range []string{"sql:", "gorm:", "panic", "goroutine", "stack", ".go:", "http 5"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("message 出现内部细节 %q：%q", bad, r.Envelope.Message)
		}
	}
}

func truncate(b []byte, n int) string {
	s := string(b)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
