package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// unsetAIEnv 临时移除 AI 相关环境变量，避免开发机上的 DEEPSEEK_API_KEY 干扰用例。
func unsetAIEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"DEEPSEEK_API_KEY", "AILENS_AI_API_KEY", "AILENS_AI_PROVIDER",
		"AILENS_AI_BASE_URL", "AILENS_AI_MODEL", "AILENS_AI_TIMEOUT",
	} {
		old, ok := os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
		key := key
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func TestLoadDefaultsWhenFileMissing(t *testing.T) {
	unsetAIEnv(t)
	t.Setenv("AILENS_CONFIG", filepath.Join(t.TempDir(), "nope.yaml"))
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Addr() != "127.0.0.1:8080" {
		t.Fatalf("addr = %s", cfg.Server.Addr())
	}
	if cfg.DB.Port != 3307 || cfg.DB.Name != "ai_lens_dev" {
		t.Fatalf("db = %+v", cfg.DB)
	}
	if cfg.Auth.ExtensionToken != "dev-token" {
		t.Fatalf("token = %q", cfg.Auth.ExtensionToken)
	}
	if len(cfg.CORS.AllowedOrigins) == 0 {
		t.Fatal("CORS 白名单为空")
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("AILENS_CONFIG", filepath.Join(t.TempDir(), "nope.yaml"))
	t.Setenv("AILENS_SERVER_PORT", "9090")
	t.Setenv("AILENS_DB_PORT", "3308")
	t.Setenv("AILENS_AUTH_EXTENSION_TOKEN", "secret")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Port != 9090 || cfg.DB.Port != 3308 || cfg.Auth.ExtensionToken != "secret" {
		t.Fatalf("env 未生效: %+v", cfg)
	}
}

func TestYAMLFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	body := "server:\n  port: 8181\nauth:\n  extension_token: yaml-token\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Port != 8181 || cfg.Auth.ExtensionToken != "yaml-token" {
		t.Fatalf("yaml 未生效: %+v", cfg)
	}
	// 未在 yaml 出现的字段应保留默认值。
	if cfg.Server.Host != "127.0.0.1" {
		t.Fatalf("host = %s", cfg.Server.Host)
	}
}

func TestValidateRejectsEmptyToken(t *testing.T) {
	cfg := Default()
	cfg.Auth.ExtensionToken = "  "
	if err := cfg.Validate(); err == nil {
		t.Fatal("空 token 应校验失败")
	}
}

func TestAIDefaults(t *testing.T) {
	unsetAIEnv(t)
	t.Setenv("AILENS_CONFIG", filepath.Join(t.TempDir(), "nope.yaml"))
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ai := cfg.AI
	if ai.Provider != "openai_compat" || ai.BaseURL != "https://api.deepseek.com" ||
		ai.Model != "deepseek-chat" || ai.Timeout != "60s" {
		t.Fatalf("AI 默认值不符: %s", ai)
	}
	if ai.Configured() {
		t.Fatal("无 key 时 Configured 应为 false")
	}
	timeout, err := ai.TimeoutDuration()
	if err != nil || timeout != 60*time.Second {
		t.Fatalf("timeout = %v, err = %v", timeout, err)
	}
	if err := ai.Validate(); err != nil {
		t.Fatalf("默认 AI 配置应通过格式校验: %v", err)
	}
}

// TestConfiguredOnlyDependsOnAPIKey 对齐 B2-04：是否启用真实模型只看 api_key 是否非空。
func TestConfiguredOnlyDependsOnAPIKey(t *testing.T) {
	cases := []struct {
		name string
		cfg  AIConfig
		want bool
	}{
		{"仅 key", AIConfig{APIKey: "sk-test-only-key"}, true},
		{"空白 key", AIConfig{APIKey: "   \t"}, false},
		{"有 base_url/model 无 key", AIConfig{BaseURL: "https://api.deepseek.com", Model: "deepseek-chat", Timeout: "60s"}, false},
		{"带首尾空白的 key", AIConfig{APIKey: "  sk-test  "}, true},
		{"空结构", AIConfig{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.Configured(); got != c.want {
				t.Fatalf("Configured() = %v，期望 %v", got, c.want)
			}
		})
	}
}

func TestAIDeepSeekEnvKeyEnablesConfigured(t *testing.T) {
	unsetAIEnv(t)
	t.Setenv("AILENS_CONFIG", filepath.Join(t.TempDir(), "nope.yaml"))
	t.Setenv("DEEPSEEK_API_KEY", "sk-test-from-deepseek-env")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AI.Configured() {
		t.Fatal("设置 DEEPSEEK_API_KEY 后 Configured 应为 true")
	}
	if cfg.AI.APIKey != "sk-test-from-deepseek-env" {
		t.Fatal("未读取 DEEPSEEK_API_KEY")
	}
	if cfg.AI.BaseURL != "https://api.deepseek.com" || cfg.AI.Model != "deepseek-chat" {
		t.Fatalf("设置 key 不应改动 base_url/model 默认值: %s", cfg.AI)
	}
}

func TestAIEnvOverridesAndPrecedence(t *testing.T) {
	unsetAIEnv(t)
	t.Setenv("AILENS_CONFIG", filepath.Join(t.TempDir(), "nope.yaml"))
	t.Setenv("AILENS_AI_PROVIDER", "deepseek")
	t.Setenv("AILENS_AI_BASE_URL", "http://127.0.0.1:18089/v1")
	t.Setenv("AILENS_AI_MODEL", "deepseek-reasoner")
	t.Setenv("AILENS_AI_TIMEOUT", "15s")
	t.Setenv("AILENS_AI_API_KEY", "sk-test-app-env")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AI.Provider != "deepseek" || cfg.AI.BaseURL != "http://127.0.0.1:18089/v1" ||
		cfg.AI.Model != "deepseek-reasoner" || cfg.AI.Timeout != "15s" || cfg.AI.APIKey != "sk-test-app-env" {
		t.Fatalf("AI 环境变量覆盖未生效: %s", cfg.AI)
	}
	if d, err := cfg.AI.TimeoutDuration(); err != nil || d != 15*time.Second {
		t.Fatalf("timeout = %v, err = %v", d, err)
	}

	// DEEPSEEK_API_KEY 非空时优先于 AILENS_AI_API_KEY。
	t.Setenv("DEEPSEEK_API_KEY", "sk-test-deepseek-wins")
	cfg, err = Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AI.APIKey != "sk-test-deepseek-wins" {
		t.Fatal("DEEPSEEK_API_KEY 应优先于 AILENS_AI_API_KEY")
	}
}

func TestAIYAMLOverriddenByEnvAndEmptyFallsBackToDefaults(t *testing.T) {
	unsetAIEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	body := "ai:\n  provider: deepseek\n  base_url: http://127.0.0.1:19999\n  model: deepseek-reasoner\n  timeout: 30s\n  api_key: \"\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AI.Provider != "deepseek" || cfg.AI.BaseURL != "http://127.0.0.1:19999" ||
		cfg.AI.Model != "deepseek-reasoner" || cfg.AI.Timeout != "30s" {
		t.Fatalf("yaml AI 配置未生效: %s", cfg.AI)
	}
	if cfg.AI.Configured() {
		t.Fatal("yaml api_key 为空且无环境变量时不应配置")
	}

	// 显式空值回到默认值（60s / deepseek-chat / api.deepseek.com）。
	emptyPath := filepath.Join(dir, "empty.yaml")
	emptyBody := "ai:\n  provider: \"\"\n  base_url: \"\"\n  model: \"\"\n  timeout: \"\"\n"
	if err := os.WriteFile(emptyPath, []byte(emptyBody), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(emptyPath)
	if err != nil {
		t.Fatalf("Load(empty): %v", err)
	}
	if cfg.AI.Provider != DefaultAIProvider || cfg.AI.BaseURL != DefaultAIBaseURL ||
		cfg.AI.Model != DefaultAIModel || cfg.AI.Timeout != DefaultAITimeout {
		t.Fatalf("空值应回到默认: %s", cfg.AI)
	}
}

func TestInvalidAIDoesNotFailLoadAndErrorsDoNotLeakKey(t *testing.T) {
	const secret = "sk-test-must-not-leak-in-errors"
	cases := []struct {
		name string
		key  string
		val  string
	}{
		{"timeout 非时长", "AILENS_AI_TIMEOUT", "not-a-duration"},
		{"timeout 零值", "AILENS_AI_TIMEOUT", "0s"},
		{"timeout 负值", "AILENS_AI_TIMEOUT", "-5s"},
		{"base_url 无 scheme", "AILENS_AI_BASE_URL", "api.deepseek.com"},
		{"base_url 非 http", "AILENS_AI_BASE_URL", "ftp://example.com"},
		{"base_url 无 host", "AILENS_AI_BASE_URL", "https://"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			unsetAIEnv(t)
			t.Setenv("AILENS_CONFIG", filepath.Join(t.TempDir(), "nope.yaml"))
			t.Setenv("DEEPSEEK_API_KEY", secret)
			t.Setenv(c.key, c.val)
			cfg, err := Load("")
			if err != nil {
				t.Fatalf("AI 配置格式错误不应让 Load 失败（启动期应由装配层回退）: %v", err)
			}
			if !cfg.AI.Configured() {
				t.Fatal("有 key 时 Configured 应为 true")
			}
			verr := cfg.AI.Validate()
			if verr == nil {
				t.Fatal("非法 AI 配置应校验失败")
			}
			if strings.Contains(verr.Error(), secret) {
				t.Fatalf("校验错误泄漏了 key: %v", verr)
			}
		})
	}

	// timeout 非法但未配置 key：保持 Mock 路径即可，不应阻止启动。
	unsetAIEnv(t)
	t.Setenv("AILENS_CONFIG", filepath.Join(t.TempDir(), "nope.yaml"))
	t.Setenv("AILENS_AI_TIMEOUT", "bad")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("无 key 时非法 timeout 不应让 Load 失败: %v", err)
	}
	if cfg.AI.Configured() {
		t.Fatal("无 key 应保持未配置")
	}
}

func TestAIConfigFormattingRedactsKey(t *testing.T) {
	const secret = "sk-test-redaction-secret"
	cfg := Default().AI
	cfg.APIKey = secret
	for _, text := range []string{cfg.String(), fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg)} {
		if strings.Contains(text, secret) {
			t.Fatalf("格式化输出泄漏 key: %s", text)
		}
	}
	if !strings.Contains(cfg.String(), "[REDACTED]") {
		t.Fatalf("已配置时 String 应标记已隐藏: %s", cfg.String())
	}
}
