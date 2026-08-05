package httpserver

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/auth"
)

const sessionCookieName = "SKILLHUB_SESSION"

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type registerRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

type authUserResponse struct {
	UserID            string   `json:"userId"`
	DisplayName       string   `json:"displayName"`
	Email             string   `json:"email"`
	AvatarURL         string   `json:"avatarUrl"`
	OAuthProvider     string   `json:"oauthProvider"`
	CanChangePassword bool     `json:"canChangePassword"`
	PlatformRoles     []string `json:"platformRoles"`
}

func registerAuthRoutes(router chi.Router, service *auth.Service, secureCookies bool) {
	if service == nil {
		return
	}
	handler := authHandler{service: service, secureCookies: secureCookies}
	router.Post("/api/v1/auth/local/register", handler.register)
	router.Post("/api/v1/auth/local/login", handler.login)
	router.Get("/api/v1/auth/me", handler.me)
	router.Post("/api/v1/auth/logout", handler.logout)
	router.Post("/api/v1/auth/local/change-password", handler.changePassword)
}

type authHandler struct {
	service       *auth.Service
	secureCookies bool
}

func (h authHandler) register(w http.ResponseWriter, r *http.Request) {
	var request registerRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	session, err := h.service.Register(r.Context(), request.Username, request.Email, request.Password)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	h.setSessionCookies(w, session)
	WriteSuccess(w, r, http.StatusOK, "auth.registered", toAuthUserResponse(session.User))
}

func (h authHandler) login(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	session, err := h.service.Login(r.Context(), request.Username, request.Password)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	h.setSessionCookies(w, session)
	WriteSuccess(w, r, http.StatusOK, "auth.logged_in", toAuthUserResponse(session.User))
}

func (h authHandler) me(w http.ResponseWriter, r *http.Request) {
	sessionCookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
		return
	}
	user, err := h.service.CurrentUser(r.Context(), sessionCookie.Value)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "auth.me", toAuthUserResponse(user))
}

func (h authHandler) logout(w http.ResponseWriter, r *http.Request) {
	sessionCookie, _ := r.Cookie(sessionCookieName)
	csrfCookie, _ := r.Cookie("XSRF-TOKEN")
	if sessionCookie != nil {
		if csrfCookie == nil || h.service.ValidateCSRF(r.Context(), sessionCookie.Value, csrfCookie.Value) != nil {
			WriteError(w, r, http.StatusForbidden, "csrf.invalid")
			return
		}
		if err := h.service.Logout(r.Context(), sessionCookie.Value); err != nil {
			writeAuthError(w, r, err)
			return
		}
	}
	h.clearSessionCookies(w)
	WriteSuccess(w, r, http.StatusOK, "auth.logged_out", nil)
}

func (h authHandler) changePassword(w http.ResponseWriter, r *http.Request) {
	var request changePasswordRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	sessionCookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
		return
	}
	csrfCookie, err := r.Cookie("XSRF-TOKEN")
	if err != nil || h.service.ValidateCSRF(r.Context(), sessionCookie.Value, csrfCookie.Value) != nil {
		WriteError(w, r, http.StatusForbidden, "csrf.invalid")
		return
	}
	if err := h.service.ChangePassword(r.Context(), sessionCookie.Value, request.CurrentPassword, request.NewPassword); err != nil {
		writeAuthError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "auth.password_changed", nil)
}

func (h authHandler) setSessionCookies(w http.ResponseWriter, session auth.Session) {
	maxAge := max(1, int(time.Until(session.ExpiresAt).Seconds()))
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    session.Token,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   h.secureCookies,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "XSRF-TOKEN",
		Value:    session.CSRFToken,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   h.secureCookies,
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h authHandler) clearSessionCookies(w http.ResponseWriter) {
	for _, cookie := range []*http.Cookie{
		{Name: sessionCookieName, Path: "/", MaxAge: -1, Secure: h.secureCookies, HttpOnly: true, SameSite: http.SameSiteLaxMode},
		{Name: "XSRF-TOKEN", Path: "/", MaxAge: -1, Secure: h.secureCookies, HttpOnly: false, SameSite: http.SameSiteLaxMode},
	} {
		http.SetCookie(w, cookie)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		WriteError(w, r, http.StatusBadRequest, "auth.invalid_input")
		return false
	}
	return true
}

func toAuthUserResponse(user auth.User) authUserResponse {
	roles := user.PlatformRoles
	if roles == nil {
		roles = []string{}
	}
	return authUserResponse{
		UserID:            user.ID,
		DisplayName:       user.DisplayName,
		Email:             user.Email,
		AvatarURL:         user.AvatarURL,
		OAuthProvider:     "local",
		CanChangePassword: true,
		PlatformRoles:     roles,
	}
}

func writeAuthError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidInput):
		WriteError(w, r, http.StatusBadRequest, "auth.invalid_input")
	case errors.Is(err, auth.ErrIdentityConflict):
		WriteError(w, r, http.StatusConflict, "auth.conflict")
	case errors.Is(err, auth.ErrInvalidCredentials):
		WriteError(w, r, http.StatusUnauthorized, "auth.credentials")
	case errors.Is(err, auth.ErrUnauthorized):
		WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
	case errors.Is(err, auth.ErrUserDisabled):
		WriteError(w, r, http.StatusForbidden, "auth.disabled")
	case errors.Is(err, auth.ErrCSRF):
		WriteError(w, r, http.StatusForbidden, "csrf.invalid")
	default:
		WriteError(w, r, http.StatusInternalServerError, "internal_error")
	}
}
