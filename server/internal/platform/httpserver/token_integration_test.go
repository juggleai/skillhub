package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/internal/access"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/platform/config"
	"github.com/juggle/skillhub/server/internal/token"
	"github.com/juggle/skillhub/server/migrations"
)

func TestTokenAndIdentityFlowAgainstPostgreSQL(t *testing.T) {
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

	authRepository := auth.NewRepository(pool)
	authService := auth.NewService(authRepository, time.Hour)
	tokenService := token.NewService(token.NewRepository(pool))
	handler := NewHandler(
		config.Config{RequestTimeout: 5 * time.Second},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		Services{Auth: authService, Token: tokenService},
	)

	csrfCookie := getCSRFCookie(t, handler)
	registerResponse := performJSON(t, handler, http.MethodPost, "/api/v1/auth/local/register", map[string]string{
		"username": "token-user", "email": "token-user@example.com", "password": "secure-password",
	}, []*http.Cookie{csrfCookie}, csrfCookie.Value)
	if registerResponse.Code != http.StatusOK {
		t.Fatalf("register status = %d, body=%s", registerResponse.Code, registerResponse.Body.String())
	}
	sessionCookie := findCookie(t, registerResponse.Result().Cookies(), sessionCookieName)
	csrfCookie = findCookie(t, registerResponse.Result().Cookies(), "XSRF-TOKEN")
	user, err := authService.CurrentUser(ctx, sessionCookie.Value)
	if err != nil {
		t.Fatalf("CurrentUser() error = %v", err)
	}

	binding, err := authRepository.BindIdentity(ctx, auth.IdentityBinding{
		UserID: user.ID, ProviderCode: "github", Subject: "subject-1", LoginName: "token-user",
	})
	if err != nil {
		t.Fatalf("BindIdentity() error = %v", err)
	}
	resolved, err := authRepository.FindIdentityBinding(ctx, "github", "subject-1")
	if err != nil || resolved.ID != binding.ID || resolved.UserID != user.ID {
		t.Fatalf("FindIdentityBinding() = %#v, %v", resolved, err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO user_account(id, username, display_name, email, status)
		VALUES ('usr_other', 'other-user', 'Other User', 'other-user@example.com', 'ACTIVE')`); err != nil {
		t.Fatalf("create other user: %v", err)
	}
	if _, err := authRepository.BindIdentity(ctx, auth.IdentityBinding{
		UserID: "usr_other", ProviderCode: "github", Subject: "subject-1", LoginName: "other-user",
	}); !errors.Is(err, auth.ErrIdentityConflict) {
		t.Fatalf("identity takeover error = %v, want ErrIdentityConflict", err)
	}

	var globalNamespaceID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM namespace WHERE slug = 'global'").Scan(&globalNamespaceID); err != nil {
		t.Fatalf("query global namespace: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO namespace_member(namespace_id, user_id, role) VALUES ($1, $2, 'MEMBER')`, globalNamespaceID, user.ID); err != nil {
		t.Fatalf("create namespace member: %v", err)
	}
	authorizer := access.NewAuthorizer(pool)
	principal := access.Principal{UserID: user.ID, PlatformRoles: user.PlatformRoles}
	if err := authorizer.RequireNamespaceRole(ctx, principal, globalNamespaceID, access.NamespaceMember); err != nil {
		t.Fatalf("member authorization error = %v", err)
	}
	if err := authorizer.RequireNamespaceRole(ctx, principal, globalNamespaceID, access.NamespaceAdmin); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("admin authorization error = %v, want ErrForbidden", err)
	}

	createResponse := performJSON(t, handler, http.MethodPost, "/api/v1/tokens", map[string]any{
		"name": "CLI", "scopes": []string{"skill:read", "skill:publish"},
	}, []*http.Cookie{sessionCookie, csrfCookie}, csrfCookie.Value)
	if createResponse.Code != http.StatusOK {
		t.Fatalf("create token status = %d, body=%s", createResponse.Code, createResponse.Body.String())
	}
	created := decodeCreatedToken(t, createResponse)
	if created.Data.Token == "" || created.Data.TokenPrefix == "" {
		t.Fatalf("created token missing secret or prefix: %#v", created.Data)
	}

	bearerRequest := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	bearerRequest.Header.Set("Authorization", "Bearer "+created.Data.Token)
	bearerResponse := httptest.NewRecorder()
	handler.ServeHTTP(bearerResponse, bearerRequest)
	if bearerResponse.Code != http.StatusOK {
		t.Fatalf("bearer status = %d, body=%s", bearerResponse.Code, bearerResponse.Body.String())
	}

	rotateResponse := performJSON(t, handler, http.MethodPost, "/api/v1/tokens", map[string]any{
		"name": "cli", "scopes": []string{"skill:read"},
	}, []*http.Cookie{sessionCookie, csrfCookie}, csrfCookie.Value)
	if rotateResponse.Code != http.StatusOK {
		t.Fatalf("rotate token status = %d, body=%s", rotateResponse.Code, rotateResponse.Body.String())
	}
	rotated := decodeCreatedToken(t, rotateResponse)
	oldBearerResponse := httptest.NewRecorder()
	handler.ServeHTTP(oldBearerResponse, bearerRequest)
	if oldBearerResponse.Code != http.StatusUnauthorized {
		t.Fatalf("rotated old bearer status = %d, want 401", oldBearerResponse.Code)
	}

	expiration := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	updateResponse := performJSON(t, handler, http.MethodPut, "/api/v1/tokens/"+strconv.FormatInt(rotated.Data.ID, 10)+"/expiration", map[string]string{
		"expiresAt": expiration,
	}, []*http.Cookie{sessionCookie, csrfCookie}, csrfCookie.Value)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("update expiration status = %d, body=%s", updateResponse.Code, updateResponse.Body.String())
	}

	listRequest := httptest.NewRequest(http.MethodGet, "/api/v1/tokens?page=0&size=10", nil)
	listRequest.AddCookie(sessionCookie)
	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusOK {
		t.Fatalf("list token status = %d, body=%s", listResponse.Code, listResponse.Body.String())
	}

	revokeResponse := performJSON(t, handler, http.MethodDelete, "/api/v1/tokens/"+strconv.FormatInt(rotated.Data.ID, 10), nil, []*http.Cookie{sessionCookie, csrfCookie}, csrfCookie.Value)
	if revokeResponse.Code != http.StatusNoContent {
		t.Fatalf("revoke token status = %d, body=%s", revokeResponse.Code, revokeResponse.Body.String())
	}
	bearerResponse = httptest.NewRecorder()
	rotatedBearerRequest := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rotatedBearerRequest.Header.Set("Authorization", "Bearer "+rotated.Data.Token)
	handler.ServeHTTP(bearerResponse, rotatedBearerRequest)
	if bearerResponse.Code != http.StatusUnauthorized {
		t.Fatalf("revoked bearer status = %d, want 401", bearerResponse.Code)
	}

	if _, err := tokenService.Authenticate(ctx, rotated.Data.Token); !errors.Is(err, token.ErrUnauthorized) {
		t.Fatalf("Authenticate(revoked) error = %v, want ErrUnauthorized", err)
	}
}

func decodeCreatedToken(t *testing.T, response *httptest.ResponseRecorder) struct {
	Data struct {
		Token       string `json:"token"`
		ID          int64  `json:"id"`
		TokenPrefix string `json:"tokenPrefix"`
	} `json:"data"`
} {
	t.Helper()
	var result struct {
		Data struct {
			Token       string `json:"token"`
			ID          int64  `json:"id"`
			TokenPrefix string `json:"tokenPrefix"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatalf("decode token response: %v", err)
	}
	return result
}
