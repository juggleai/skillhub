package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/platform/config"
	"github.com/juggle/skillhub/server/internal/token"
	"github.com/juggle/skillhub/server/migrations"
)

func TestLocalAuthFlowAgainstPostgreSQL(t *testing.T) {
	databaseURL := os.Getenv("SKILLHUB_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SKILLHUB_TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("pgxpool.New() error = %v", err)
	}
	defer pool.Close()
	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("migrations.Run() error = %v", err)
	}

	authService := auth.NewService(auth.NewRepository(pool), time.Hour)
	tokenService := token.NewService(token.NewRepository(pool))
	handler := NewHandler(config.Config{RequestTimeout: 5 * time.Second}, slog.New(slog.NewTextHandler(io.Discard, nil)), Services{Auth: authService, Token: tokenService})

	csrfCookie := getCSRFCookie(t, handler)
	registerResponse := performJSON(t, handler, http.MethodPost, "/api/v1/auth/local/register", map[string]string{
		"username": "alice",
		"email":    "alice@example.com",
		"password": "secure-password",
	}, []*http.Cookie{csrfCookie}, csrfCookie.Value)
	if registerResponse.Code != http.StatusOK {
		t.Fatalf("register status = %d, body=%s", registerResponse.Code, registerResponse.Body.String())
	}
	sessionCookie := findCookie(t, registerResponse.Result().Cookies(), sessionCookieName)
	csrfCookie = findCookie(t, registerResponse.Result().Cookies(), "XSRF-TOKEN")

	meRequest := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meRequest.AddCookie(sessionCookie)
	meRequest.AddCookie(csrfCookie)
	meResponse := httptest.NewRecorder()
	handler.ServeHTTP(meResponse, meRequest)
	if meResponse.Code != http.StatusOK || !bytes.Contains(meResponse.Body.Bytes(), []byte(`"displayName":"alice"`)) {
		t.Fatalf("me status = %d, body=%s", meResponse.Code, meResponse.Body.String())
	}

	changeResponse := performJSON(t, handler, http.MethodPost, "/api/v1/auth/local/change-password", map[string]string{
		"currentPassword": "secure-password",
		"newPassword":     "new-secure-password",
	}, []*http.Cookie{sessionCookie, csrfCookie}, csrfCookie.Value)
	if changeResponse.Code != http.StatusOK {
		t.Fatalf("change password status = %d, body=%s", changeResponse.Code, changeResponse.Body.String())
	}

	logoutResponse := performJSON(t, handler, http.MethodPost, "/api/v1/auth/logout", nil, []*http.Cookie{sessionCookie, csrfCookie}, csrfCookie.Value)
	if logoutResponse.Code != http.StatusOK {
		t.Fatalf("logout status = %d, body=%s", logoutResponse.Code, logoutResponse.Body.String())
	}

	afterLogoutRequest := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	afterLogoutRequest.AddCookie(sessionCookie)
	afterLogoutResponse := httptest.NewRecorder()
	handler.ServeHTTP(afterLogoutResponse, afterLogoutRequest)
	if afterLogoutResponse.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout status = %d, want 401", afterLogoutResponse.Code)
	}

	loginCSRF := getCSRFCookie(t, handler)
	loginResponse := performJSON(t, handler, http.MethodPost, "/api/v1/auth/local/login", map[string]string{
		"username": "alice",
		"password": "new-secure-password",
	}, []*http.Cookie{loginCSRF}, loginCSRF.Value)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status = %d, body=%s", loginResponse.Code, loginResponse.Body.String())
	}
}

func getCSRFCookie(t *testing.T, handler http.Handler) *http.Cookie {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/methods", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return findCookie(t, response.Result().Cookies(), "XSRF-TOKEN")
}

func performJSON(t *testing.T, handler http.Handler, method, path string, body any, cookies []*http.Cookie, csrfToken string) *httptest.ResponseRecorder {
	t.Helper()
	content, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(content))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-XSRF-TOKEN", csrfToken)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func findCookie(t *testing.T, cookies []*http.Cookie, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range cookies {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("cookie %s not found in %#v", name, cookies)
	return nil
}
