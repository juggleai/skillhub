package httpserver

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/account"
	"github.com/juggle/skillhub/server/internal/auth"
)

type accountHandler struct {
	authService    *auth.Service
	accountService *account.Service
}

func registerAccountRoutes(router chi.Router, authService *auth.Service, accountService *account.Service) {
	if authService == nil || accountService == nil {
		return
	}
	h := accountHandler{authService: authService, accountService: accountService}
	router.Post("/api/v1/auth/local/password-reset/request", h.requestPasswordReset)
	router.Post("/api/v1/auth/local/password-reset/confirm", h.confirmPasswordReset)
	router.Post("/api/v1/account/merge/initiate", h.initiateMerge)
	router.Post("/api/v1/account/merge/verify", h.verifyMerge)
	router.Post("/api/v1/account/merge/confirm", h.confirmMerge)
	router.Get("/api/v1/admin/users", h.listUsers)
	router.Put("/api/v1/admin/users/{userID}/role", h.updateRole)
	router.Put("/api/v1/admin/users/{userID}/status", h.updateStatus)
	router.Post("/api/v1/admin/users/{userID}/approve", h.statusAction("ACTIVE"))
	router.Post("/api/v1/admin/users/{userID}/disable", h.statusAction("DISABLED"))
	router.Post("/api/v1/admin/users/{userID}/enable", h.statusAction("ACTIVE"))
	router.Post("/api/v1/admin/users/{userID}/password-reset", h.adminPasswordReset)
}

func (h accountHandler) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.accountService.RequestPasswordReset(r.Context(), request.Email); err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.password_reset_requested", nil)
}

func (h accountHandler) confirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email       string `json:"email"`
		Code        string `json:"code"`
		NewPassword string `json:"newPassword"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.accountService.ConfirmPasswordReset(r.Context(), request.Email, request.Code, request.NewPassword); err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.password_reset", nil)
}

func (h accountHandler) initiateMerge(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var request struct {
		SecondaryIdentifier string `json:"secondaryIdentifier"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	result, err := h.accountService.InitiateMerge(r.Context(), user.ID, request.SecondaryIdentifier)
	if err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.merge_initiated", result)
}

func (h accountHandler) verifyMerge(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var request struct {
		MergeRequestID    int64  `json:"mergeRequestId"`
		VerificationToken string `json:"verificationToken"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.accountService.VerifyMerge(r.Context(), user.ID, request.MergeRequestID, request.VerificationToken); err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.merge_verified", nil)
}

func (h accountHandler) confirmMerge(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var request struct {
		MergeRequestID int64 `json:"mergeRequestId"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.accountService.ConfirmMerge(r.Context(), user.ID, request.MergeRequestID); err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.merge_completed", nil)
}

func (h accountHandler) listUsers(w http.ResponseWriter, r *http.Request) {
	_, ok := h.adminUser(w, r, false)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	if size == 0 {
		size = 20
	}
	result, err := h.accountService.ListUsers(r.Context(), r.URL.Query().Get("search"), r.URL.Query().Get("status"), page, size)
	if err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.users", result)
}

func (h accountHandler) updateRole(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminUser(w, r, true)
	if !ok {
		return
	}
	var request struct {
		Role string `json:"role"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	err := h.accountService.UpdateRole(r.Context(), actor.ID, chi.URLParam(r, "userID"), request.Role, RequestID(r.Context()), slices.Contains(actor.PlatformRoles, "SUPER_ADMIN"))
	if err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.user_updated", nil)
}

func (h accountHandler) updateStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminUser(w, r, true)
	if !ok {
		return
	}
	var request struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.accountService.UpdateStatus(r.Context(), actor.ID, chi.URLParam(r, "userID"), request.Status, RequestID(r.Context())); err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.user_updated", nil)
}

func (h accountHandler) statusAction(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.adminUser(w, r, true)
		if !ok {
			return
		}
		if err := h.accountService.UpdateStatus(r.Context(), actor.ID, chi.URLParam(r, "userID"), status, RequestID(r.Context())); err != nil {
			writeAccountError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "account.user_updated", nil)
	}
}

func (h accountHandler) adminPasswordReset(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminUser(w, r, true)
	if !ok {
		return
	}
	if err := h.accountService.AdminTriggerPasswordReset(r.Context(), actor.ID, chi.URLParam(r, "userID"), RequestID(r.Context())); err != nil {
		writeAccountError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "account.password_reset_requested", nil)
}

func (h accountHandler) adminUser(w http.ResponseWriter, r *http.Request, csrf bool) (auth.User, bool) {
	user, ok := currentSessionUser(w, r, h.authService, csrf)
	if !ok {
		return auth.User{}, false
	}
	if !slices.Contains(user.PlatformRoles, "USER_ADMIN") && !slices.Contains(user.PlatformRoles, "SUPER_ADMIN") {
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
		return auth.User{}, false
	}
	return user, true
}

func currentSessionUser(w http.ResponseWriter, r *http.Request, service *auth.Service, requireCSRF bool) (auth.User, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
		return auth.User{}, false
	}
	if requireCSRF {
		csrf, csrfErr := r.Cookie("XSRF-TOKEN")
		if csrfErr != nil || service.ValidateCSRF(r.Context(), cookie.Value, csrf.Value) != nil {
			WriteError(w, r, http.StatusForbidden, "csrf.invalid")
			return auth.User{}, false
		}
	}
	user, err := service.CurrentUser(r.Context(), cookie.Value)
	if err != nil {
		writeAuthError(w, r, err)
		return auth.User{}, false
	}
	return user, true
}

func writeAccountError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, account.ErrInvalidInput), errors.Is(err, account.ErrInvalidCode):
		WriteError(w, r, http.StatusBadRequest, "account.invalid")
	case errors.Is(err, account.ErrNotFound):
		WriteError(w, r, http.StatusNotFound, "account.not_found")
	case errors.Is(err, account.ErrForbidden):
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
	case errors.Is(err, account.ErrConflict):
		WriteError(w, r, http.StatusConflict, "account.conflict")
	default:
		WriteError(w, r, http.StatusInternalServerError, "internal_error")
	}
}
