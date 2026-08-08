// Package httpserver 提供 SkillHub HTTP 路由、统一响应和基础中间件。
package httpserver

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/account"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/governance"
	"github.com/juggle/skillhub/server/internal/mcp"
	namespaceService "github.com/juggle/skillhub/server/internal/namespace"
	"github.com/juggle/skillhub/server/internal/platform/config"
	"github.com/juggle/skillhub/server/internal/skill"
	"github.com/juggle/skillhub/server/internal/token"
)

// Health 描述服务健康与就绪状态。
type Health struct {
	Status string `json:"status"`
}

// AuthProvider 描述 Web 可展示的 OAuth 认证提供方。
type AuthProvider struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	AuthorizationURL string `json:"authorizationUrl"`
}

// AuthMethod 描述 Web 登录页可使用的一种认证方式。
type AuthMethod struct {
	ID          string `json:"id"`
	MethodType  string `json:"methodType"`
	Provider    string `json:"provider"`
	DisplayName string `json:"displayName"`
	ActionURL   string `json:"actionUrl"`
}

// RuntimeConfig 描述 Web 启动时可公开读取的服务能力开关。
type RuntimeConfig struct {
	APIBaseURL                  string `json:"apiBaseUrl"`
	AuthDirectEnabled           bool   `json:"authDirectEnabled"`
	AuthSessionBootstrapEnabled bool   `json:"authSessionBootstrapEnabled"`
}

// ReadinessCheck 定义服务就绪时必须通过的外部依赖检查。
type ReadinessCheck func(context.Context) error

// Services 汇总 HTTP 层需要的应用服务，避免路由构造函数随模块增加而膨胀。
type Services struct {
	Auth       *auth.Service
	Token      *token.Service
	Account    *account.Service
	Namespace  *namespaceService.Service
	Skill      *skill.Service
	Governance *governance.Service
	MCP        *mcp.Service
}

// NewHandler 创建包含基础兼容端点与通用中间件的 HTTP Handler。
func NewHandler(cfg config.Config, logger *slog.Logger, services Services, checks ...ReadinessCheck) http.Handler {
	router := chi.NewRouter()
	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, http.StatusNotFound, "not_found")
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed")
	})

	router.Get("/api/v1/health", healthHandler)
	router.Get("/health", healthHandler)
	router.Get("/ready", readyHandler(checks))
	router.Get("/api/v1/runtime-config", runtimeConfigHandler)
	router.Get("/api/v1/auth/providers", authProvidersHandler(cfg.SecureCookies))
	router.Get("/api/v1/auth/methods", authMethodsHandler(cfg.SecureCookies))
	registerAuthRoutes(router, services.Auth, cfg.SecureCookies)
	registerTokenRoutes(router, services.Auth, services.Token)
	registerAccountRoutes(router, services.Auth, services.Account, account.ProfilePolicy{
		Fields: profileFieldRules(cfg.ProfileFieldPolicy),
		Order:  config.ProfileFieldOrder,
	})
	registerNamespaceRoutes(router, services.Auth, services.Namespace)
	registerSkillRoutes(router, services.Auth, services.Skill)
	registerGovernanceRoutes(router, services.Auth, services.Governance, services.Skill)
	registerMCPRoutes(router, services.Auth, services.MCP)
	registerCLIRoutes(router, services.Auth, services.Skill)
	router.Get("/api/v1/skills/{skillID}/versions/{versionID}/security-audit", securityAuditsHandler)

	return withRequestID(
		withAccessLog(logger,
			withRecovery(logger,
				withCORS(cfg.CORSAllowedOrigins,
					withBearerAuthentication(services.Token,
						withCSRF(withTimeout(cfg.RequestTimeout, router)),
					),
				),
			),
		),
	)
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	WriteSuccess(w, r, http.StatusOK, "health.up", Health{Status: "UP"})
}

func readyHandler(checks []ReadinessCheck) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for _, check := range checks {
			if check != nil && check(r.Context()) != nil {
				WriteError(w, r, http.StatusServiceUnavailable, "not_ready")
				return
			}
		}
		WriteSuccess(w, r, http.StatusOK, "ready", Health{Status: "READY"})
	}
}

func runtimeConfigHandler(w http.ResponseWriter, r *http.Request) {
	WriteSuccess(w, r, http.StatusOK, "runtime.config", RuntimeConfig{
		APIBaseURL:                  "",
		AuthDirectEnabled:           false,
		AuthSessionBootstrapEnabled: false,
	})
}

func authProvidersHandler(secureCookies bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ensureCSRFCookie(w, r, secureCookies)
		WriteSuccess(w, r, http.StatusOK, "auth.providers", []AuthProvider{})
	}
}

func authMethodsHandler(secureCookies bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ensureCSRFCookie(w, r, secureCookies)
		WriteSuccess(w, r, http.StatusOK, "auth.methods", []AuthMethod{{
			ID:          "local-password",
			MethodType:  "PASSWORD",
			Provider:    "local",
			DisplayName: "Local Account",
			ActionURL:   "/api/v1/auth/local/login",
		}})
	}
}

func securityAuditsHandler(w http.ResponseWriter, r *http.Request) {
	// TIPS: 目标系统未执行 scanner，空集合用于保持 Web 契约，不能伪造 SAFE 审计结果。
	WriteSuccess(w, r, http.StatusOK, "security.audits", []any{})
}

// profileFieldRules 把配置层的资料字段策略转换为 account 领域使用的形态，
// 避免领域包反向依赖 config 包。
func profileFieldRules(policy config.ProfileFieldPolicy) map[string]account.ProfileFieldRule {
	rules := make(map[string]account.ProfileFieldRule, len(policy.Fields))
	for field, rule := range policy.Fields {
		rules[field] = account.ProfileFieldRule{Editable: rule.Editable, RequiresReview: rule.RequiresReview}
	}
	return rules
}

func ensureCSRFCookie(w http.ResponseWriter, r *http.Request, secure bool) {
	if _, err := r.Cookie("XSRF-TOKEN"); err == nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "XSRF-TOKEN",
		Value:    newOpaqueToken(24),
		Path:     "/",
		MaxAge:   int((12 * time.Hour).Seconds()),
		Secure:   secure,
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
	})
}
