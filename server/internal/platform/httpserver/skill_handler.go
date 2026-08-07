package httpserver

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/skill"
)

type requestActor struct {
	UserID string
	Roles  []string
	Scopes []string
	Bearer bool
}
type skillHandler struct {
	authService *auth.Service
	service     *skill.Service
}

func registerSkillRoutes(router chi.Router, authService *auth.Service, service *skill.Service) {
	if authService == nil || service == nil {
		return
	}
	h := skillHandler{authService: authService, service: service}
	router.Get("/api/v1/admin/labels", h.adminLabels)
	router.Post("/api/v1/admin/labels", h.saveAdminLabel)
	router.Put("/api/v1/admin/labels/{label}", h.saveAdminLabel)
	router.Delete("/api/v1/admin/labels/{label}", h.deleteAdminLabel)
	router.Put("/api/v1/admin/labels/sort-order", h.reorderAdminLabels)
	for _, prefix := range []string{"/api/v1", "/api/web"} {
		router.Get(prefix+"/labels", h.labels)
		router.Get(prefix+"/me/skills", h.mySkills)
		router.Get(prefix+"/me/stars", h.myStars)
		router.Get(prefix+"/me/subscriptions", h.mySubscriptions)
		if prefix == "/api/web" {
			router.Get(prefix+"/skills", h.search)
		}
		router.Post(prefix+"/skills/{namespace}/publish", h.publish)
		router.Get(prefix+"/skills/{namespace}/{slug}", h.detail)
		router.Delete(prefix+"/skills/{namespace}/{slug}", h.deleteSkill)
		router.Post(prefix+"/skills/{namespace}/{slug}/archive", h.skillStatus("ARCHIVED"))
		router.Post(prefix+"/skills/{namespace}/{slug}/unarchive", h.skillStatus("ACTIVE"))
		router.Get(prefix+"/skills/{namespace}/{slug}/versions", h.versions)
		router.Get(prefix+"/skills/{namespace}/{slug}/versions/compare", h.compareVersions)
		router.Get(prefix+"/skills/{namespace}/{slug}/versions/{version}", h.version)
		router.Delete(prefix+"/skills/{namespace}/{slug}/versions/{version}", h.deleteVersion)
		router.Get(prefix+"/skills/{namespace}/{slug}/versions/{version}/files", h.files)
		router.Get(prefix+"/skills/{namespace}/{slug}/versions/{version}/file", h.file)
		router.Get(prefix+"/skills/{namespace}/{slug}/versions/{version}/download", h.downloadVersion)
		router.Get(prefix+"/skills/{namespace}/{slug}/download", h.downloadLatest)
		router.Get(prefix+"/skills/{namespace}/{slug}/resolve", h.resolve)
		router.Post(prefix+"/skills/{namespace}/{slug}/versions/{version}/withdraw-review", h.withdraw)
		router.Post(prefix+"/skills/{namespace}/{slug}/versions/{version}/rerelease", h.rerelease)
		router.Post(prefix+"/skills/{namespace}/{slug}/submit-review", h.submitReview)
		router.Post(prefix+"/skills/{namespace}/{slug}/confirm-publish", h.confirmPublish)
		router.Get(prefix+"/skills/{namespace}/{slug}/labels", h.skillLabels)
		router.Put(prefix+"/skills/{namespace}/{slug}/labels/{label}", h.attachLabel)
		router.Delete(prefix+"/skills/{namespace}/{slug}/labels/{label}", h.detachLabel)
		router.Get(prefix+"/skills/{namespace}/{slug}/tags", h.tags)
		router.Put(prefix+"/skills/{namespace}/{slug}/tags/{tag}", h.setTag)
		router.Delete(prefix+"/skills/{namespace}/{slug}/tags/{tag}", h.deleteTag)
		router.Get(prefix+"/skills/{namespace}/{slug}/tags/{tag}/download", h.downloadTag)
		router.Get(prefix+"/skills/{skillID}/star", h.starStatus)
		router.Put(prefix+"/skills/{skillID}/star", h.setStar(true))
		router.Delete(prefix+"/skills/{skillID}/star", h.setStar(false))
		router.Get(prefix+"/skills/{skillID}/rating", h.ratingStatus)
		router.Put(prefix+"/skills/{skillID}/rating", h.rate)
		router.Get(prefix+"/skills/{skillID}/subscription", h.subscriptionStatus)
		router.Put(prefix+"/skills/{skillID}/subscription", h.setSubscription(true))
		router.Delete(prefix+"/skills/{skillID}/subscription", h.setSubscription(false))
	}
}

func (h skillHandler) optionalActor(r *http.Request) requestActor {
	if caller, ok := CurrentCaller(r.Context()); ok {
		return requestActor{UserID: caller.UserID, Roles: caller.PlatformRoles, Scopes: caller.Scopes, Bearer: true}
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return requestActor{}
	}
	user, err := h.authService.CurrentUser(r.Context(), cookie.Value)
	if err != nil {
		return requestActor{}
	}
	return requestActor{UserID: user.ID, Roles: user.PlatformRoles}
}
func (h skillHandler) actor(w http.ResponseWriter, r *http.Request, scope string) (requestActor, bool) {
	if caller, ok := CurrentCaller(r.Context()); ok {
		if scope != "" && !slices.Contains(caller.Scopes, scope) {
			WriteError(w, r, http.StatusForbidden, "auth.forbidden")
			return requestActor{}, false
		}
		return requestActor{UserID: caller.UserID, Roles: caller.PlatformRoles, Scopes: caller.Scopes, Bearer: true}, true
	}
	user, ok := currentSessionUser(w, r, h.authService, r.Method != http.MethodGet && r.Method != http.MethodHead)
	if !ok {
		return requestActor{}, false
	}
	return requestActor{UserID: user.ID, Roles: user.PlatformRoles}, true
}

func (h skillHandler) publish(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "skill:publish")
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 34<<20)
	if err := r.ParseMultipartForm(34 << 20); err != nil {
		WriteError(w, r, http.StatusBadRequest, "skill.invalid")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		WriteError(w, r, http.StatusBadRequest, "skill.invalid")
		return
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		WriteError(w, r, http.StatusBadRequest, "skill.invalid")
		return
	}
	pkg, err := skill.ExtractZip(content)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	result, err := h.service.Publish(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), r.FormValue("visibility"), actor.Roles, pkg)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.published", result)
}
func (h skillHandler) search(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	page, size := pageParams(r, 12)
	result, err := h.service.Search(r.Context(), actor.UserID, r.URL.Query().Get("q"), r.URL.Query().Get("namespace"), r.URL.Query().Get("label"), r.URL.Query().Get("sort"), page, size)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", result)
}
func (h skillHandler) detail(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	value, err := h.service.GetDetail(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", value)
}
func (h skillHandler) versions(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	values, err := h.service.ListVersions(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", map[string]any{"items": values, "total": len(values), "page": 0, "size": len(values)})
}
func (h skillHandler) version(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	value, err := h.service.GetVersion(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "version"), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", value)
}
func (h skillHandler) compareVersions(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	value, err := h.service.CompareVersions(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), r.URL.Query().Get("from"), r.URL.Query().Get("to"), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", value)
}
func (h skillHandler) files(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	values, err := h.service.ListFiles(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "version"), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", values)
}
func (h skillHandler) file(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	stream, file, err := h.service.OpenFile(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "version"), r.URL.Query().Get("path"), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	defer stream.Close()
	w.Header().Set("Content-Type", file.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, stream)
}
func (h skillHandler) downloadLatest(w http.ResponseWriter, r *http.Request) {
	h.download(w, r, "", "", "")
}
func (h skillHandler) downloadVersion(w http.ResponseWriter, r *http.Request) {
	h.download(w, r, chi.URLParam(r, "version"), "", "")
}
func (h skillHandler) downloadTag(w http.ResponseWriter, r *http.Request) {
	h.download(w, r, "", chi.URLParam(r, "tag"), "")
}
func (h skillHandler) download(w http.ResponseWriter, r *http.Request, selector, tag, hash string) {
	actor := h.optionalActor(r)
	stream, version, err := h.service.OpenBundle(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), selector, tag, hash, actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	defer stream.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", chi.URLParam(r, "slug")+"-"+version.Version+".zip"))
	_, _ = io.Copy(w, stream)
}
func (h skillHandler) resolve(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	value, err := h.service.Resolve(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), r.URL.Query().Get("version"), r.URL.Query().Get("tag"), r.URL.Query().Get("hash"), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", value)
}
func (h skillHandler) skillStatus(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.actor(w, r, "")
		if !ok {
			return
		}
		if err := h.service.ChangeSkillStatus(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), status, actor.Roles); err != nil {
			writeSkillError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "skill.updated", nil)
	}
}
func (h skillHandler) deleteSkill(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	if err := h.service.DeleteSkill(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), actor.Roles); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.deleted", map[string]any{"namespace": chi.URLParam(r, "namespace"), "slug": chi.URLParam(r, "slug"), "deleted": true})
}
func (h skillHandler) deleteVersion(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	if err := h.service.DeleteVersion(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "version"), actor.Roles); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.deleted", nil)
}
func (h skillHandler) withdraw(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	if err := h.service.WithdrawReview(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "version")); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.updated", nil)
}
func (h skillHandler) submitReview(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	var request struct {
		Version          string `json:"version"`
		TargetVisibility string `json:"targetVisibility"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.service.SubmitReview(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), request.Version, request.TargetVisibility); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.updated", nil)
}

func (h skillHandler) confirmPublish(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	var request struct {
		Version string `json:"version"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.service.ConfirmPublish(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), request.Version); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.updated", nil)
}

func (h skillHandler) mySkills(w http.ResponseWriter, r *http.Request) { h.myList(w, r, "") }
func (h skillHandler) myStars(w http.ResponseWriter, r *http.Request)  { h.myList(w, r, "stars") }
func (h skillHandler) mySubscriptions(w http.ResponseWriter, r *http.Request) {
	h.myList(w, r, "subscriptions")
}
func (h skillHandler) myList(w http.ResponseWriter, r *http.Request, kind string) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	page, size := pageParams(r, 20)
	var result skill.Page
	var err error
	if kind == "" {
		result, err = h.service.ListMine(r.Context(), actor.UserID, page, size)
	} else {
		result, err = h.service.ListSocial(r.Context(), actor.UserID, kind, page, size)
	}
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", result)
}

func localeOf(r *http.Request) string {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "zh") {
		return "zh-CN"
	}
	return "en-US"
}
func (h skillHandler) labels(w http.ResponseWriter, r *http.Request) {
	values, err := h.service.ListLabels(r.Context(), localeOf(r))
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", values)
}
func (h skillHandler) skillLabels(w http.ResponseWriter, r *http.Request) {
	values, err := h.service.ListSkillLabels(r.Context(), chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), localeOf(r))
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", values)
}
func (h skillHandler) attachLabel(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	value, err := h.service.AttachLabel(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "label"), localeOf(r), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.updated", value)
}
func (h skillHandler) detachLabel(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	if err := h.service.DetachLabel(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "label"), actor.Roles); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.deleted", nil)
}

func (h skillHandler) labelAdmin(w http.ResponseWriter, r *http.Request, csrf bool) (requestActor, bool) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return requestActor{}, false
	}
	if !slices.Contains(actor.Roles, "SKILL_ADMIN") && !slices.Contains(actor.Roles, "SUPER_ADMIN") {
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
		return requestActor{}, false
	}
	return actor, true
}
func (h skillHandler) adminLabels(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.labelAdmin(w, r, false); !ok {
		return
	}
	values, err := h.service.ListLabelDefinitions(r.Context())
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", values)
}
func (h skillHandler) saveAdminLabel(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.labelAdmin(w, r, true); !ok {
		return
	}
	var value skill.LabelDefinition
	if !decodeJSON(w, r, &value) {
		return
	}
	if pathSlug := chi.URLParam(r, "label"); pathSlug != "" {
		value.Slug = pathSlug
	}
	saved, err := h.service.SaveLabelDefinition(r.Context(), value)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.updated", saved)
}
func (h skillHandler) deleteAdminLabel(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.labelAdmin(w, r, true); !ok {
		return
	}
	if err := h.service.DeleteLabelDefinition(r.Context(), chi.URLParam(r, "label")); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.deleted", nil)
}
func (h skillHandler) reorderAdminLabels(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.labelAdmin(w, r, true); !ok {
		return
	}
	var request struct {
		Items []struct {
			Slug      string `json:"slug"`
			SortOrder int    `json:"sortOrder"`
		} `json:"items"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	items := make(map[string]int, len(request.Items))
	for _, item := range request.Items {
		items[item.Slug] = item.SortOrder
	}
	values, err := h.service.ReorderLabelDefinitions(r.Context(), items)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.updated", values)
}
func (h skillHandler) rerelease(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	var request struct {
		TargetVersion string `json:"targetVersion"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	result, err := h.service.Rerelease(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "version"), request.TargetVersion, actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.published", result)
}
func (h skillHandler) tags(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalActor(r)
	values, err := h.service.ListTags(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", values)
}
func (h skillHandler) setTag(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	var request struct {
		Version string `json:"version"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	value, err := h.service.SetTag(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "tag"), request.Version, actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.updated", value)
}
func (h skillHandler) deleteTag(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	if err := h.service.DeleteTag(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), chi.URLParam(r, "tag"), actor.Roles); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.deleted", nil)
}
func skillID(r *http.Request) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, "skillID"), 10, 64)
}
func (h skillHandler) setStar(enabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.actor(w, r, "")
		if !ok {
			return
		}
		id, err := skillID(r)
		if err == nil {
			err = h.service.SetStar(r.Context(), actor.UserID, id, enabled)
		}
		if err != nil {
			writeSkillError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "skill.updated", nil)
	}
}
func (h skillHandler) rate(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	id, err := skillID(r)
	var request struct {
		Score  int `json:"score"`
		Rating int `json:"rating"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Score == 0 {
		request.Score = request.Rating
	}
	if err == nil {
		err = h.service.SetRating(r.Context(), actor.UserID, id, request.Score)
	}
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.updated", nil)
}
func (h skillHandler) setSubscription(enabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.actor(w, r, "")
		if !ok {
			return
		}
		id, err := skillID(r)
		if err == nil {
			err = h.service.SetSubscription(r.Context(), actor.UserID, id, enabled)
		}
		if err != nil {
			writeSkillError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "skill.updated", nil)
	}
}
func (h skillHandler) starStatus(w http.ResponseWriter, r *http.Request) {
	h.socialStatus(w, r, "skill_star", "starred")
}
func (h skillHandler) subscriptionStatus(w http.ResponseWriter, r *http.Request) {
	h.socialStatus(w, r, "skill_subscription", "subscribed")
}
func (h skillHandler) ratingStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	id, err := skillID(r)
	if err != nil {
		writeSkillError(w, r, skill.ErrInvalidPackage)
		return
	}
	var score int
	err = h.service.SocialValue(r.Context(), "skill_rating", actor.UserID, id, &score)
	if err != nil && !errors.Is(err, skill.ErrNotFound) {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", map[string]any{"rated": err == nil, "score": score})
}
func (h skillHandler) socialStatus(w http.ResponseWriter, r *http.Request, table, key string) {
	actor, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	id, err := skillID(r)
	if err != nil {
		writeSkillError(w, r, skill.ErrInvalidPackage)
		return
	}
	var exists bool
	err = h.service.SocialValue(r.Context(), table, actor.UserID, id, &exists)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", map[string]bool{key: exists})
}
func writeSkillError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, skill.ErrInvalidPackage):
		// TIPS: 把 ParseSkillMD/ExtractZip 产出的精确原因透传给客户端，
		// 让前端能直接告诉用户「version 字段缺失 / version 不是 semver」，
		// 而不是笼统的「技能包或请求参数无效」。
		WriteErrorDetail(w, r, http.StatusBadRequest, "skill.invalid", skill.InvalidPackageDetail(err))
	case errors.Is(err, skill.ErrNotFound):
		WriteError(w, r, http.StatusNotFound, "skill.not_found")
	case errors.Is(err, skill.ErrForbidden):
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
	case errors.Is(err, skill.ErrConflict):
		WriteError(w, r, http.StatusConflict, "skill.conflict")
	default:
		if strings.Contains(err.Error(), "duplicate") {
			WriteError(w, r, http.StatusConflict, "skill.conflict")
		} else {
			WriteError(w, r, http.StatusInternalServerError, "internal_error")
		}
	}
}
