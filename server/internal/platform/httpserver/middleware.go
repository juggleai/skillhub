package httpserver

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/juggle/skillhub/server/internal/token"
)

type requestIDContextKey struct{}
type callerContextKey struct{}

// AuthenticatedCaller 描述由 Bearer Token 认证的非浏览器调用方。
type AuthenticatedCaller struct {
	UserID        string
	Scopes        []string
	PlatformRoles []string
}

// CurrentCaller 返回请求上下文中的 Bearer 调用方；浏览器 Session 请求返回 false。
func CurrentCaller(ctx context.Context) (AuthenticatedCaller, bool) {
	caller, ok := ctx.Value(callerContextKey{}).(AuthenticatedCaller)
	return caller, ok
}

// RequestID 返回请求上下文中的链路标识。
func RequestID(ctx context.Context) string {
	requestID, _ := ctx.Value(requestIDContextKey{}).(string)
	return requestID
}

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if requestID == "" {
			requestID = newOpaqueToken(16)
		}
		w.Header().Set("X-Request-ID", requestID)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDContextKey{}, requestID)))
	})
}

func withRecovery(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Error("HTTP 请求发生 panic", "requestId", RequestID(r.Context()), "panic", recovered, "stack", string(debug.Stack()))
				WriteError(w, r, http.StatusInternalServerError, "internal_error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func withAccessLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		next.ServeHTTP(w, r)
		logger.Info("HTTP 请求完成",
			"requestId", RequestID(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"durationMs", time.Since(startedAt).Milliseconds(),
		)
	})
}

func withTimeout(timeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func withCORS(allowedOrigins []string, next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[origin] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if _, ok := allowed[origin]; ok {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-XSRF-TOKEN, X-Request-ID")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		if _, authenticated := CurrentCaller(r.Context()); authenticated {
			// TIPS: Bearer 凭据不会由浏览器自动附带，因此通过认证后不适用 Cookie CSRF 防护。
			next.ServeHTTP(w, r)
			return
		}
		cookie, err := r.Cookie("XSRF-TOKEN")
		header := r.Header.Get("X-XSRF-TOKEN")
		if err != nil || cookie.Value == "" || header == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(header)) != 1 {
			WriteError(w, r, http.StatusForbidden, "csrf.invalid")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withBearerAuthentication(service *token.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization := strings.TrimSpace(r.Header.Get("Authorization"))
		if authorization == "" {
			next.ServeHTTP(w, r)
			return
		}
		parts := strings.Fields(authorization)
		if service == nil || len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
			return
		}
		credential, err := service.Authenticate(r.Context(), parts[1])
		if err != nil {
			WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
			return
		}
		caller := AuthenticatedCaller{
			UserID: credential.UserID, Scopes: credential.Scopes, PlatformRoles: credential.PlatformRoles,
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerContextKey{}, caller)))
	})
}

func newOpaqueToken(size int) string {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return hex.EncodeToString([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(buffer)
}
