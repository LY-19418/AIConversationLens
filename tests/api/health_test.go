package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/ai-conversation-lens/tests/api"
)

// newClient 读取配置并在服务不可用时 skip（写明启动方式）。
func newClient(t *testing.T) *api.Client {
	t.Helper()
	c := api.NewClient(api.LoadConfig())
	api.SkipIfUnavailable(t, c)
	return c
}

// TestA01_Health 对应 A-01 / TC-101 / TC-102。
// P0：200、不查库、无需鉴权、包裹完整、request_id 一致。
func TestA01_Health(t *testing.T) {
	c := newClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	resp, err := c.GetAnon(ctx, "/health")
	if err != nil {
		t.Fatalf("GET /health：%v", err)
	}
	api.RequireStatus(t, resp, http.StatusOK)
	api.RequireCode(t, resp, api.CodeOK)
	api.RequireRequestID(t, resp)
	if resp.Envelope.Message != "ok" {
		t.Fatalf("message = %q，期望 ok", resp.Envelope.Message)
	}

	var data struct {
		Status  string `json:"status"`
		Version string `json:"version"`
		Commit  string `json:"commit"`
		Now     string `json:"now"`
	}
	resp.DecodeData(t, &data)
	if data.Status != "ok" {
		t.Fatalf("data.status = %q，期望 ok（A-01 规定恒为 ok，不查库）", data.Status)
	}
	if data.Version == "" {
		t.Fatalf("data.version 为空")
	}
	if _, err := time.Parse(time.RFC3339, data.Now); err != nil {
		t.Fatalf("data.now=%q 不是 RFC3339：%v", data.Now, err)
	}
}

// TestA02_Ready 对应 A-02。
// P0：ready → 200 + code 0；not_ready → 503 + 50003；message 不得泄露内部细节。
// 本用例接受两种合法结果，因为"库是否就绪"由环境决定，不由测试决定。
func TestA02_Ready(t *testing.T) {
	c := newClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	resp, err := c.GetAnon(ctx, "/health/ready")
	if err != nil {
		t.Fatalf("GET /health/ready：%v", err)
	}
	api.RequireRequestID(t, resp)
	api.RequireNoInternalLeak(t, resp)

	switch resp.Status {
	case http.StatusOK:
		api.RequireCode(t, resp, api.CodeOK)
		var data struct {
			Status       string `json:"status"`
			DB           string `json:"db"`
			Migration    string `json:"migration"`
			AIConfigured bool   `json:"ai_configured"`
			Worker       string `json:"worker"`
		}
		resp.DecodeData(t, &data)
		if data.Status != "ready" && data.Status != "degraded" {
			t.Fatalf("200 时 data.status=%q，只允许 ready 或 degraded", data.Status)
		}
		if data.DB != "up" {
			t.Fatalf("200 时 data.db=%q，期望 up", data.DB)
		}
		if data.Migration == "" {
			t.Fatalf("200 时 data.migration 为空，应返回已应用版本")
		}
		switch data.Worker {
		case "running", "paused", "disabled":
		default:
			t.Fatalf("data.worker=%q 不在 running/paused/disabled 内", data.Worker)
		}
	case http.StatusServiceUnavailable:
		api.RequireCode(t, resp, api.CodeNotReady)
		if string(resp.Envelope.Data) != "null" {
			t.Fatalf("not_ready 时 data 应为 null，实际 %s", resp.Envelope.Data)
		}
	default:
		t.Fatalf("HTTP 状态 = %d，A-02 只允许 200 或 503；body=%s", resp.Status, resp.Body)
	}
}

// TestAuthMatrix 对应 TC-101 的鉴权矩阵。
// 用只读接口避免副作用；A-03 的鉴权在同一中间件下，由 sync 用例覆盖正确 token 分支。
func TestAuthMatrix(t *testing.T) {
	cfg := api.LoadConfig()
	c := newClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const path = "/api/v1/conversations?page_size=1"

	t.Run("无 token → 401 + 20001", func(t *testing.T) {
		resp, err := c.GetAnon(ctx, path)
		if err != nil {
			t.Fatalf("请求失败：%v", err)
		}
		api.RequireStatus(t, resp, http.StatusUnauthorized)
		api.RequireCode(t, resp, api.CodeMissingToken)
		api.RequireRequestID(t, resp)
	})

	t.Run("错 token → 401 + 20002", func(t *testing.T) {
		wrong := api.NewClient(api.Config{BaseURL: cfg.BaseURL, Token: cfg.Token + "-definitely-wrong", Timeout: cfg.Timeout})
		resp, err := wrong.Get(ctx, path)
		if err != nil {
			t.Fatalf("请求失败：%v", err)
		}
		api.RequireStatus(t, resp, http.StatusUnauthorized)
		api.RequireCode(t, resp, api.CodeInvalidToken)
	})

	t.Run("正确 token → 非 401", func(t *testing.T) {
		resp, err := c.Get(ctx, path)
		if err != nil {
			t.Fatalf("请求失败：%v", err)
		}
		if resp.Status == http.StatusUnauthorized {
			t.Fatalf("正确 token 仍返回 401：%s", resp.Body)
		}
		api.RequireCode(t, resp, api.CodeOK)
	})

	t.Run("health 不需要 token", func(t *testing.T) {
		for _, p := range []string{"/health", "/health/ready"} {
			resp, err := c.GetAnon(ctx, p)
			if err != nil {
				t.Fatalf("GET %s：%v", p, err)
			}
			if resp.Status == http.StatusUnauthorized {
				t.Fatalf("%s 不应要求鉴权", p)
			}
		}
	})
}
