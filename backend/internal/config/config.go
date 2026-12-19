// Package config 负责加载后端配置：yaml 文件 + 环境变量覆盖 + 启动期校验。
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// AI 配置默认值（B2-04）。api_key 没有默认值，为空即走 Mock。
const (
	DefaultAIProvider = "openai_compat"
	DefaultAIBaseURL  = "https://api.deepseek.com"
	DefaultAIModel    = "deepseek-chat"
	DefaultAITimeout  = "60s"
)

// Config 是后端全部配置。字段名与 configs/config.example.yaml 对应。
type Config struct {
	Server  ServerConfig  `yaml:"server"`
	DB      DBConfig      `yaml:"db"`
	Auth    AuthConfig    `yaml:"auth"`
	AI      AIConfig      `yaml:"ai"`
	CORS    CORSConfig    `yaml:"cors"`
	Queue   QueueConfig   `yaml:"queue"`
	Migrate MigrateConfig `yaml:"migrate"`
	Log     LogConfig     `yaml:"log"`
}

// ServerConfig 是 HTTP 监听配置。
type ServerConfig struct {
	Host         string `yaml:"host"`
	Port         int    `yaml:"port"`
	Mode         string `yaml:"mode"`
	ReadTimeout  string `yaml:"read_timeout"`
	WriteTimeout string `yaml:"write_timeout"`
}

// Addr 返回 host:port。
func (s ServerConfig) Addr() string {
	return net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
}

// DBConfig 是 MySQL 连接配置。开发默认 127.0.0.1:3307/ai_lens_dev。
type DBConfig struct {
	Host            string `yaml:"host"`
	Port            int    `yaml:"port"`
	User            string `yaml:"user"`
	Password        string `yaml:"password"`
	Name            string `yaml:"name"`
	Params          string `yaml:"params"`
	MaxOpenConns    int    `yaml:"max_open_conns"`
	MaxIdleConns    int    `yaml:"max_idle_conns"`
	ConnMaxLifetime string `yaml:"conn_max_lifetime"`
}

// DSN 返回带库名的 GORM DSN。时间统一按 UTC 解析与写入。
func (d DBConfig) DSN() string {
	return d.dsn(d.Name)
}

// DSNNoDatabase 返回不指定库名的 DSN，供迁移前建库使用。
func (d DBConfig) DSNNoDatabase() string {
	return d.dsn("")
}

func (d DBConfig) dsn(name string) string {
	params := d.Params
	if params == "" {
		params = "charset=utf8mb4&parseTime=True&loc=UTC&collation=utf8mb4_0900_ai_ci"
	}
	return fmt.Sprintf("%s:%s@tcp(%s)/%s?%s", d.User, d.Password, net.JoinHostPort(d.Host, strconv.Itoa(d.Port)), name, params)
}

// AuthConfig 保存唯一的扩展令牌。启动时只保留其 sha256。
type AuthConfig struct {
	ExtensionToken string `yaml:"extension_token"`
}

// AIConfig 是真实模型调用配置（OpenAI 兼容服务）。
//
// APIKey 只从运行时配置或环境变量（优先 DEEPSEEK_API_KEY）读取，
// 不打印、不写日志、不落库；是否启用真实模型只由 APIKey 是否非空决定。
type AIConfig struct {
	Provider string `yaml:"provider"`
	BaseURL  string `yaml:"base_url"`
	APIKey   string `yaml:"api_key"`
	Model    string `yaml:"model"`
	Timeout  string `yaml:"timeout"`
}

// Configured 表示是否配置了模型密钥（健康检查用，不实际调用）。
func (a AIConfig) Configured() bool {
	return strings.TrimSpace(a.APIKey) != ""
}

// EffectiveProvider 返回生效的 provider 名称，空则用默认值。
func (a AIConfig) EffectiveProvider() string {
	if v := strings.TrimSpace(a.Provider); v != "" {
		return v
	}
	return DefaultAIProvider
}

// EffectiveBaseURL 返回生效的服务地址，空则用默认值。
func (a AIConfig) EffectiveBaseURL() string {
	if v := strings.TrimSpace(a.BaseURL); v != "" {
		return v
	}
	return DefaultAIBaseURL
}

// EffectiveModel 返回生效的模型名，空则用默认值。
func (a AIConfig) EffectiveModel() string {
	if v := strings.TrimSpace(a.Model); v != "" {
		return v
	}
	return DefaultAIModel
}

// TimeoutDuration 解析 ai.timeout；空则 60s，非法或非正数返回错误（错误信息不含敏感值）。
func (a AIConfig) TimeoutDuration() (time.Duration, error) {
	raw := strings.TrimSpace(a.Timeout)
	if raw == "" {
		return 60 * time.Second, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("config: ai.timeout 不合法（需为正时长，如 60s）")
	}
	return d, nil
}

// Validate 校验 AI 配置的格式；不检查密钥是否正确（那需要真实调用）。
// 错误信息只描述字段，不回显密钥或原始地址。
func (a AIConfig) Validate() error {
	if _, err := a.TimeoutDuration(); err != nil {
		return err
	}
	raw := a.EffectiveBaseURL()
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("config: ai.base_url 不合法（需为 http/https 地址）")
	}
	return nil
}

// String 保证直接格式化 AIConfig 时不会输出 APIKey。
func (a AIConfig) String() string {
	key := "未配置"
	if a.Configured() {
		key = "[REDACTED]"
	}
	return fmt.Sprintf("{provider=%s base_url=%s api_key=%s model=%s timeout=%s}",
		a.EffectiveProvider(), a.EffectiveBaseURL(), key, a.EffectiveModel(), strings.TrimSpace(a.Timeout))
}

// CORSConfig 是允许的来源白名单。支持 "chrome-extension://*" 前缀匹配。
type CORSConfig struct {
	AllowedOrigins []string `yaml:"allowed_origins"`
}

// QueueConfig 是 worker 占位配置；第一批不启动 worker。
type QueueConfig struct {
	Concurrency   int  `yaml:"concurrency"`
	WorkerEnabled bool `yaml:"worker_enabled"`
}

// MigrateConfig 指定迁移目录与是否在启动时自动执行。
type MigrateConfig struct {
	Dir         string `yaml:"dir"`
	AutoRun     bool   `yaml:"auto_run"`
	RequireUpTo string `yaml:"require_up_to"`
}

// LogConfig 控制访问日志。
type LogConfig struct {
	Level string `yaml:"level"`
}

// Default 返回与 docs/11、AGENTS.md 一致的开发默认值。
func Default() Config {
	return Config{
		Server: ServerConfig{
			Host:         "127.0.0.1",
			Port:         8080,
			Mode:         "debug",
			ReadTimeout:  "15s",
			WriteTimeout: "30s",
		},
		DB: DBConfig{
			Host:            "127.0.0.1",
			Port:            3307,
			User:            "root",
			Password:        "",
			Name:            "ai_lens_dev",
			Params:          "charset=utf8mb4&parseTime=True&loc=UTC&collation=utf8mb4_0900_ai_ci",
			MaxOpenConns:    20,
			MaxIdleConns:    5,
			ConnMaxLifetime: "30m",
		},
		Auth: AuthConfig{ExtensionToken: "dev-token"},
		AI: AIConfig{
			Provider: DefaultAIProvider,
			BaseURL:  DefaultAIBaseURL,
			APIKey:   "",
			Model:    DefaultAIModel,
			Timeout:  DefaultAITimeout,
		},
		CORS:    CORSConfig{AllowedOrigins: []string{"chrome-extension://*", "http://127.0.0.1:5173", "http://localhost:5173"}},
		Queue:   QueueConfig{Concurrency: 2, WorkerEnabled: false},
		Migrate: MigrateConfig{Dir: "migrations", AutoRun: false, RequireUpTo: "0004"},
		Log:     LogConfig{Level: "info"},
	}
}

// Load 读取配置：先用默认值，再叠加 yaml（若存在），最后用环境变量覆盖。
// 配置文件路径优先级：显式 path > AILENS_CONFIG > ./configs/config.yaml。
func Load(path string) (Config, error) {
	cfg := Default()

	if path == "" {
		path = os.Getenv("AILENS_CONFIG")
	}
	if path == "" {
		path = filepath.Join("configs", "config.yaml")
	}
	if data, err := os.ReadFile(path); err == nil {
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return cfg, fmt.Errorf("config: parse %s: %w", path, err)
		}
	} else if !os.IsNotExist(err) {
		return cfg, fmt.Errorf("config: read %s: %w", path, err)
	}

	applyEnv(&cfg)
	applyAIDefaults(&cfg.AI)

	if cfg.Migrate.Dir == "" {
		cfg.Migrate.Dir = "migrations"
	}
	return cfg, cfg.Validate()
}

// Validate 校验启动必需项。错误信息不含敏感值。
func (c Config) Validate() error {
	if strings.TrimSpace(c.Server.Host) == "" {
		return fmt.Errorf("config: server.host 不能为空")
	}
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("config: server.port 不合法")
	}
	if strings.TrimSpace(c.DB.Host) == "" || c.DB.Port < 1 {
		return fmt.Errorf("config: db.host/db.port 不合法")
	}
	if strings.TrimSpace(c.DB.Name) == "" {
		return fmt.Errorf("config: db.name 不能为空")
	}
	if strings.TrimSpace(c.Auth.ExtensionToken) == "" {
		return fmt.Errorf("config: auth.extension_token 不能为空")
	}
	if _, err := c.ReadTimeout(); err != nil {
		return err
	}
	if _, err := c.WriteTimeout(); err != nil {
		return err
	}
	return nil
}

// ReadTimeout 解析 server.read_timeout。
func (c Config) ReadTimeout() (time.Duration, error) {
	return parseDuration(c.Server.ReadTimeout, 15*time.Second)
}

// WriteTimeout 解析 server.write_timeout。
func (c Config) WriteTimeout() (time.Duration, error) {
	return parseDuration(c.Server.WriteTimeout, 30*time.Second)
}

func parseDuration(raw string, fallback time.Duration) (time.Duration, error) {
	if strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("config: 时长格式不合法: %q", raw)
	}
	return d, nil
}

func applyEnv(cfg *Config) {
	setString(&cfg.Server.Host, "AILENS_SERVER_HOST")
	setInt(&cfg.Server.Port, "AILENS_SERVER_PORT")
	setString(&cfg.Server.Mode, "AILENS_SERVER_MODE")

	setString(&cfg.DB.Host, "AILENS_DB_HOST")
	setInt(&cfg.DB.Port, "AILENS_DB_PORT")
	setString(&cfg.DB.User, "AILENS_DB_USER")
	setString(&cfg.DB.Password, "AILENS_DB_PASSWORD")
	setString(&cfg.DB.Name, "AILENS_DB_NAME")

	setString(&cfg.Auth.ExtensionToken, "AILENS_AUTH_EXTENSION_TOKEN")
	setString(&cfg.AI.Provider, "AILENS_AI_PROVIDER")
	setString(&cfg.AI.BaseURL, "AILENS_AI_BASE_URL")
	setString(&cfg.AI.APIKey, "AILENS_AI_API_KEY")
	setString(&cfg.AI.Model, "AILENS_AI_MODEL")
	setString(&cfg.AI.Timeout, "AILENS_AI_TIMEOUT")
	// DeepSeek 标准环境变量：非空时优先于 AILENS_AI_API_KEY 与 yaml。
	// 只读入内存配置，不打印、不写日志、不落盘。
	if v, ok := os.LookupEnv("DEEPSEEK_API_KEY"); ok && strings.TrimSpace(v) != "" {
		cfg.AI.APIKey = v
	}
	setBool(&cfg.Queue.WorkerEnabled, "AILENS_QUEUE_WORKER_ENABLED")
	setInt(&cfg.Queue.Concurrency, "AILENS_QUEUE_CONCURRENCY")
	setString(&cfg.Migrate.Dir, "AILENS_MIGRATE_DIR")
	setBool(&cfg.Migrate.AutoRun, "AILENS_MIGRATE_AUTORUN")
}

// applyAIDefaults 把空白的 AI 字段补成默认值（yaml 显式写空或环境变量为空时也生效）。
// AI 配置格式错误不在这里报错，由装配层在已配置密钥时校验并回退 Mock，避免启动崩溃。
func applyAIDefaults(ai *AIConfig) {
	if strings.TrimSpace(ai.Provider) == "" {
		ai.Provider = DefaultAIProvider
	}
	if strings.TrimSpace(ai.BaseURL) == "" {
		ai.BaseURL = DefaultAIBaseURL
	}
	if strings.TrimSpace(ai.Model) == "" {
		ai.Model = DefaultAIModel
	}
	if strings.TrimSpace(ai.Timeout) == "" {
		ai.Timeout = DefaultAITimeout
	}
}

func setString(dst *string, key string) {
	if v, ok := os.LookupEnv(key); ok {
		*dst = v
	}
}

func setInt(dst *int, key string) {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			*dst = n
		}
	}
}

func setBool(dst *bool, key string) {
	if v, ok := os.LookupEnv(key); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			*dst = b
		}
	}
}
