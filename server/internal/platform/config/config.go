// Package config 提供 SkillHub 服务运行配置的加载与校验。
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPAddr          = ":8080"
	defaultRequestTimeout    = 15 * time.Second
	defaultReadHeaderTimeout = 5 * time.Second
	defaultIdleTimeout       = 60 * time.Second
	defaultShutdownTimeout   = 10 * time.Second
	defaultSessionTTL        = 12 * time.Hour
)

// Config 描述 Go 服务启动和 HTTP 运行所需的基础配置。
type Config struct {
	HTTPAddr           string
	DatabaseURL        string
	StoragePath        string
	RequestTimeout     time.Duration
	ReadHeaderTimeout  time.Duration
	IdleTimeout        time.Duration
	ShutdownTimeout    time.Duration
	SessionTTL         time.Duration
	CORSAllowedOrigins []string
	SecureCookies      bool
	ProfileFieldPolicy ProfileFieldPolicy
	// MCPRegistryBaseURL 为上游 MCP Registry 基址，留空时使用官方地址。
	MCPRegistryBaseURL string
}

// ProfileFieldPolicy 描述用户资料各字段的编辑与审核策略。
type ProfileFieldPolicy struct {
	// HumanReviewEnabled 为人工审核总开关，关闭时所有可编辑字段立即生效。
	HumanReviewEnabled bool
	// Fields 为字段名到策略的映射，顺序由 ProfileFieldOrder 固定。
	Fields map[string]ProfileFieldRule
}

// ProfileFieldRule 描述单个资料字段是否可编辑、是否需要人工审核。
type ProfileFieldRule struct {
	Editable       bool `json:"editable"`
	RequiresReview bool `json:"requiresReview"`
}

// ProfileFieldOrder 固定资料字段的下发顺序，保证前端渲染顺序稳定。
var ProfileFieldOrder = []string{"displayName", "email"}

// Load 从环境变量加载并校验运行配置。
func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:           envOrDefault("SKILLHUB_HTTP_ADDR", defaultHTTPAddr),
		DatabaseURL:        strings.TrimSpace(os.Getenv("SKILLHUB_DATABASE_URL")),
		StoragePath:        envOrDefault("SKILLHUB_STORAGE_PATH", "./data/objects"),
		CORSAllowedOrigins: splitCSV(os.Getenv("SKILLHUB_CORS_ALLOWED_ORIGINS")),
		MCPRegistryBaseURL: strings.TrimSpace(os.Getenv("SKILLHUB_MCP_REGISTRY_BASE_URL")),
	}

	var err error
	if cfg.RequestTimeout, err = durationEnv("SKILLHUB_REQUEST_TIMEOUT", defaultRequestTimeout); err != nil {
		return Config{}, err
	}
	if cfg.ReadHeaderTimeout, err = durationEnv("SKILLHUB_READ_HEADER_TIMEOUT", defaultReadHeaderTimeout); err != nil {
		return Config{}, err
	}
	if cfg.IdleTimeout, err = durationEnv("SKILLHUB_IDLE_TIMEOUT", defaultIdleTimeout); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = durationEnv("SKILLHUB_SHUTDOWN_TIMEOUT", defaultShutdownTimeout); err != nil {
		return Config{}, err
	}
	if cfg.SessionTTL, err = durationEnv("SKILLHUB_SESSION_TTL", defaultSessionTTL); err != nil {
		return Config{}, err
	}
	if cfg.SecureCookies, err = boolEnv("SKILLHUB_SECURE_COOKIES", false); err != nil {
		return Config{}, err
	}
	humanReview, err := boolEnv("SKILLHUB_PROFILE_HUMAN_REVIEW_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	// TIPS: displayName 的 requiresReview 绑定总开关；email 恒为只读，不随开关变化。
	// 默认关闭人工审核，与源 Java 项目默认值相反，升级对齐时必须显式设置该环境变量。
	cfg.ProfileFieldPolicy = ProfileFieldPolicy{
		HumanReviewEnabled: humanReview,
		Fields: map[string]ProfileFieldRule{
			"displayName": {Editable: true, RequiresReview: humanReview},
			"email":       {Editable: false, RequiresReview: false},
		},
	}

	if strings.TrimSpace(cfg.HTTPAddr) == "" {
		return Config{}, fmt.Errorf("SKILLHUB_HTTP_ADDR 不能为空")
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("SKILLHUB_DATABASE_URL 不能为空")
	}
	if strings.TrimSpace(cfg.StoragePath) == "" {
		return Config{}, fmt.Errorf("SKILLHUB_STORAGE_PATH 不能为空")
	}
	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func durationEnv(key string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("%s 必须是正数 duration", key)
	}
	return duration, nil
}

func boolEnv(key string, fallback bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s 必须是布尔值", key)
	}
	return parsed, nil
}

func splitCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			result = append(result, item)
		}
	}
	return result
}
