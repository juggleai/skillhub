package httpserver

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/token"
)

type tokenCreateRequest struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	ExpiresAt string   `json:"expiresAt"`
}

type tokenExpirationRequest struct {
	ExpiresAt string `json:"expiresAt"`
}

type tokenSummaryResponse struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	TokenPrefix string `json:"tokenPrefix"`
	CreatedAt   string `json:"createdAt"`
	ExpiresAt   string `json:"expiresAt"`
	LastUsedAt  string `json:"lastUsedAt"`
}

type tokenCreateResponse struct {
	Token string `json:"token"`
	tokenSummaryResponse
}

type tokenPageResponse struct {
	Items []tokenSummaryResponse `json:"items"`
	Total int64                  `json:"total"`
	Page  int                    `json:"page"`
	Size  int                    `json:"size"`
}

type tokenHandler struct {
	authService  *auth.Service
	tokenService *token.Service
}

func registerTokenRoutes(router chi.Router, authService *auth.Service, tokenService *token.Service) {
	if authService == nil || tokenService == nil {
		return
	}
	handler := tokenHandler{authService: authService, tokenService: tokenService}
	router.Get("/api/v1/tokens", handler.list)
	router.Post("/api/v1/tokens", handler.create)
	router.Put("/api/v1/tokens/{id}/expiration", handler.updateExpiration)
	router.Delete("/api/v1/tokens/{id}", handler.revoke)
}

func (h tokenHandler) list(w http.ResponseWriter, r *http.Request) {
	user, ok := h.currentUser(w, r, false)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	if r.URL.Query().Get("size") == "" {
		size = 10
	}
	values, total, page, size, err := h.tokenService.List(r.Context(), user.ID, page, size)
	if err != nil {
		writeTokenError(w, r, err)
		return
	}
	items := make([]tokenSummaryResponse, 0, len(values))
	for _, value := range values {
		items = append(items, toTokenSummary(value))
	}
	WriteSuccess(w, r, http.StatusOK, "token.listed", tokenPageResponse{Items: items, Total: total, Page: page, Size: size})
}

func (h tokenHandler) create(w http.ResponseWriter, r *http.Request) {
	user, ok := h.currentUser(w, r, true)
	if !ok {
		return
	}
	var request tokenCreateRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	created, err := h.tokenService.Create(r.Context(), user.ID, request.Name, request.Scopes, request.ExpiresAt)
	if err != nil {
		writeTokenError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "token.created", tokenCreateResponse{Token: created.RawToken, tokenSummaryResponse: toTokenSummary(created.Token)})
}

func (h tokenHandler) updateExpiration(w http.ResponseWriter, r *http.Request) {
	user, ok := h.currentUser(w, r, true)
	if !ok {
		return
	}
	id, ok := tokenID(w, r)
	if !ok {
		return
	}
	var request tokenExpirationRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	value, err := h.tokenService.UpdateExpiration(r.Context(), id, user.ID, request.ExpiresAt)
	if err != nil {
		writeTokenError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "token.updated", toTokenSummary(value))
}

func (h tokenHandler) revoke(w http.ResponseWriter, r *http.Request) {
	user, ok := h.currentUser(w, r, true)
	if !ok {
		return
	}
	id, ok := tokenID(w, r)
	if !ok {
		return
	}
	if err := h.tokenService.Revoke(r.Context(), id, user.ID); err != nil {
		writeTokenError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h tokenHandler) currentUser(w http.ResponseWriter, r *http.Request, requireCSRF bool) (auth.User, bool) {
	return currentSessionUser(w, r, h.authService, requireCSRF)
}

func tokenID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, r, http.StatusBadRequest, "token.invalid")
		return 0, false
	}
	return id, true
}

func toTokenSummary(value token.Token) tokenSummaryResponse {
	return tokenSummaryResponse{
		ID: value.ID, Name: value.Name, TokenPrefix: value.Prefix, CreatedAt: value.CreatedAt.UTC().Format(time.RFC3339),
		ExpiresAt: formatOptionalTime(value.ExpiresAt), LastUsedAt: formatOptionalTime(value.LastUsedAt),
	}
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func writeTokenError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, token.ErrInvalidInput):
		WriteError(w, r, http.StatusBadRequest, "token.invalid")
	case errors.Is(err, token.ErrConflict):
		WriteError(w, r, http.StatusConflict, "token.conflict")
	case errors.Is(err, token.ErrNotFound):
		WriteError(w, r, http.StatusNotFound, "token.not_found")
	case errors.Is(err, token.ErrUnauthorized):
		WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
	default:
		WriteError(w, r, http.StatusInternalServerError, "internal_error")
	}
}
