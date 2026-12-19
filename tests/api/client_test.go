package api_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ai-conversation-lens/tests/api"
)

// TestConfigDefaults 校验 Q1-02 约定的默认基址与 token。
func TestConfigDefaults(t *testing.T) {
	t.Setenv("AILENS_BASE_URL", "")
	t.Setenv("AILENS_TOKEN", "")

	cfg := api.LoadConfig()
	if cfg.BaseURL != api.DefaultBaseURL {
		t.Fatalf("BaseURL=%q，期望 %q", cfg.BaseURL, api.DefaultBaseURL)
	}
	if cfg.Token != api.DefaultToken {
		t.Fatalf("Token=%q，期望 %q", cfg.Token, api.DefaultToken)
	}
}

// TestConfigFromEnv 校验环境变量覆盖与末尾斜杠处理。
func TestConfigFromEnv(t *testing.T) {
	t.Setenv("AILENS_BASE_URL", "http://example.test:9090/")
	t.Setenv("AILENS_TOKEN", "unit-token")

	cfg := api.LoadConfig()
	if cfg.BaseURL != "http://example.test:9090" {
		t.Fatalf("BaseURL=%q，末尾斜杠应被去掉", cfg.BaseURL)
	}
	if cfg.Token != "unit-token" {
		t.Fatalf("Token=%q", cfg.Token)
	}
}

// TestAuthHeader 校验「无 token 不发 Authorization」这一条（鉴权矩阵的前提）。
func TestAuthHeader(t *testing.T) {
	if got := api.AuthHeader(""); len(got) != 0 {
		t.Fatalf("空 token 不应产生 Authorization，实际 %v", got)
	}
	got := api.AuthHeader("dev-token")
	if got["Authorization"] != "Bearer dev-token" {
		t.Fatalf("Authorization=%q", got["Authorization"])
	}
}

// TestEnvelopeDecode 校验包裹字段与 details 的解析。
func TestEnvelopeDecode(t *testing.T) {
	raw := []byte(`{"code":30010,"message":"幂等键已被用于不同内容","data":null,"request_id":"r-1","details":[{"field":"title","reason":"长度必须为 4-40 个字符"}]}`)
	var env api.Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if env.Code != api.CodeIdempotencyReuse {
		t.Fatalf("code=%d", env.Code)
	}
	if strings.Contains(env.Message, "sql:") {
		t.Fatalf("message 不应含内部细节")
	}
	if len(env.Details) != 1 || env.Details[0].Field != "title" {
		t.Fatalf("details=%+v", env.Details)
	}
	if string(env.Data) != "null" {
		t.Fatalf("data=%s，期望 null", env.Data)
	}
}
