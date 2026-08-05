package httpserver

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/auth"
	ns "github.com/juggle/skillhub/server/internal/namespace"
)

type namespaceHandler struct {
	authService *auth.Service
	service     *ns.Service
}

func registerNamespaceRoutes(router chi.Router, authService *auth.Service, service *ns.Service) {
	if authService == nil || service == nil {
		return
	}
	h := namespaceHandler{authService: authService, service: service}
	for _, prefix := range []string{"/api/v1", "/api/web"} {
		router.Get(prefix+"/namespaces", h.list)
		router.Get(prefix+"/namespaces/{slug}", h.get)
		router.Get(prefix+"/me/namespaces", h.listMine)
		router.Post(prefix+"/namespaces", h.create)
		router.Put(prefix+"/namespaces/{slug}", h.update)
		router.Delete(prefix+"/namespaces/{slug}", h.delete)
		router.Post(prefix+"/namespaces/{slug}/freeze", h.lifecycle("freeze"))
		router.Post(prefix+"/namespaces/{slug}/unfreeze", h.lifecycle("unfreeze"))
		router.Post(prefix+"/namespaces/{slug}/archive", h.lifecycle("archive"))
		router.Post(prefix+"/namespaces/{slug}/restore", h.lifecycle("restore"))
		router.Get(prefix+"/namespaces/{slug}/members", h.listMembers)
		router.Get(prefix+"/namespaces/{slug}/member-candidates", h.searchCandidates)
		router.Post(prefix+"/namespaces/{slug}/members", h.addMember)
		router.Post(prefix+"/namespaces/{slug}/members/batch", h.batchAddMembers)
		router.Put(prefix+"/namespaces/{slug}/members/{userID}/role", h.updateMemberRole)
		router.Delete(prefix+"/namespaces/{slug}/members/{userID}", h.removeMember)
		router.Post(prefix+"/namespaces/{slug}/transfer-ownership", h.transferOwnership)
	}
}

func (h namespaceHandler) list(w http.ResponseWriter, r *http.Request) {
	page, size := pageParams(r, 20)
	result, err := h.service.List(r.Context(), page, size)
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.read", result)
}
func (h namespaceHandler) get(w http.ResponseWriter, r *http.Request) {
	value, err := h.service.Get(r.Context(), chi.URLParam(r, "slug"))
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.read", value)
}
func (h namespaceHandler) listMine(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, false)
	if !ok {
		return
	}
	values, err := h.service.ListMine(r.Context(), user.ID)
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.read", values)
}
func (h namespaceHandler) create(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var request struct {
		Slug        string `json:"slug"`
		DisplayName string `json:"displayName"`
		Description string `json:"description"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	value, err := h.service.Create(r.Context(), user.ID, request.Slug, request.DisplayName, request.Description, RequestID(r.Context()))
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.created", value)
}
func (h namespaceHandler) update(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var request struct {
		DisplayName string `json:"displayName"`
		Description string `json:"description"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	value, err := h.service.Update(r.Context(), user.ID, chi.URLParam(r, "slug"), request.DisplayName, request.Description, RequestID(r.Context()), user.PlatformRoles)
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.updated", value)
}
func (h namespaceHandler) delete(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	if err := h.service.Delete(r.Context(), user.ID, chi.URLParam(r, "slug"), RequestID(r.Context()), user.PlatformRoles); err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.deleted", nil)
}
func (h namespaceHandler) lifecycle(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := currentSessionUser(w, r, h.authService, true)
		if !ok {
			return
		}
		value, err := h.service.ChangeStatus(r.Context(), user.ID, chi.URLParam(r, "slug"), action, RequestID(r.Context()), user.PlatformRoles)
		if err != nil {
			writeNamespaceError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "namespace.updated", value)
	}
}
func (h namespaceHandler) listMembers(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, false)
	if !ok {
		return
	}
	page, size := pageParams(r, 20)
	value, err := h.service.ListMembers(r.Context(), user.ID, chi.URLParam(r, "slug"), page, size, user.PlatformRoles)
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.read", value)
}
func (h namespaceHandler) searchCandidates(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, false)
	if !ok {
		return
	}
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	if size == 0 {
		size = 10
	}
	value, err := h.service.SearchCandidates(r.Context(), user.ID, chi.URLParam(r, "slug"), r.URL.Query().Get("search"), size, user.PlatformRoles)
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.read", value)
}
func (h namespaceHandler) addMember(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var input ns.MemberInput
	if !decodeJSON(w, r, &input) {
		return
	}
	value, err := h.service.AddMember(r.Context(), user.ID, chi.URLParam(r, "slug"), input, RequestID(r.Context()), user.PlatformRoles)
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.member_added", value)
}
func (h namespaceHandler) batchAddMembers(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var request struct {
		Members []ns.MemberInput `json:"members"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	value := h.service.BatchAddMembers(r.Context(), user.ID, chi.URLParam(r, "slug"), request.Members, RequestID(r.Context()), user.PlatformRoles)
	WriteSuccess(w, r, http.StatusOK, "namespace.member_added", value)
}
func (h namespaceHandler) updateMemberRole(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var request struct {
		Role string `json:"role"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	value, err := h.service.UpdateMemberRole(r.Context(), user.ID, chi.URLParam(r, "slug"), chi.URLParam(r, "userID"), request.Role, RequestID(r.Context()), user.PlatformRoles)
	if err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.updated", value)
}
func (h namespaceHandler) removeMember(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	if err := h.service.RemoveMember(r.Context(), user.ID, chi.URLParam(r, "slug"), chi.URLParam(r, "userID"), RequestID(r.Context()), user.PlatformRoles); err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.deleted", nil)
}
func (h namespaceHandler) transferOwnership(w http.ResponseWriter, r *http.Request) {
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return
	}
	var request struct {
		NewOwnerID string `json:"newOwnerId"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.service.TransferOwnership(r.Context(), user.ID, chi.URLParam(r, "slug"), request.NewOwnerID, RequestID(r.Context())); err != nil {
		writeNamespaceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "namespace.updated", map[string]string{"message": "Ownership transferred"})
}
func pageParams(r *http.Request, defaultSize int) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	if size == 0 {
		size = defaultSize
	}
	return page, size
}
func writeNamespaceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ns.ErrInvalidInput):
		WriteError(w, r, http.StatusBadRequest, "namespace.invalid")
	case errors.Is(err, ns.ErrNotFound):
		WriteError(w, r, http.StatusNotFound, "namespace.not_found")
	case errors.Is(err, ns.ErrForbidden):
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
	case errors.Is(err, ns.ErrConflict):
		WriteError(w, r, http.StatusConflict, "namespace.conflict")
	default:
		WriteError(w, r, http.StatusInternalServerError, "internal_error")
	}
}
