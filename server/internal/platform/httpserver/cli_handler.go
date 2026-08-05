package httpserver

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/skill"
)

type cliHandler struct {
	authService *auth.Service
	service     *skill.Service
}

func registerCLIRoutes(router chi.Router, authService *auth.Service, service *skill.Service) {
	if authService == nil || service == nil {
		return
	}
	h := cliHandler{authService: authService, service: service}
	router.Get("/api/cli/v1/auth/whoami", h.whoami)
	router.Get("/api/cli/v1/skills/search", h.search)
	router.Get("/api/cli/v1/skills/{namespace}/{slug}/resolve", h.resolve)
	router.Get("/api/cli/v1/skills/{namespace}/{slug}/check", h.check)
	router.Get("/api/cli/v1/skills/{namespace}/{slug}/download", h.downloadLatest)
	router.Get("/api/cli/v1/skills/{namespace}/{slug}/versions/{version}/download", h.downloadVersion)
	router.Delete("/api/cli/v1/skills/{namespace}/{slug}", h.delete)
	router.Post("/api/cli/v1/skills/{namespace}/publish/validate", h.validatePublish)
	router.Post("/api/cli/v1/skills/{namespace}/publish", h.publish)
	router.Get("/.well-known/clawhub.json", h.wellKnown)
	router.Get("/api/v1/search", h.clawSearch)
	router.Get("/api/v1/resolve", h.clawResolveQuery)
	router.Get("/api/v1/resolve/{canonicalSlug}", h.clawResolvePath)
	router.Get("/api/v1/download", h.clawDownloadQuery)
	router.Get("/api/v1/download/{canonicalSlug}", h.clawDownloadPath)
	router.Get("/api/v1/skills/{canonicalSlug}", h.clawSkill)
	router.Get("/api/v1/skills", h.clawList)
	router.Post("/api/v1/skills", h.clawPublishFiles)
	router.Delete("/api/v1/skills/{canonicalSlug}", h.clawDelete)
	router.Post("/api/v1/skills/{canonicalSlug}/undelete", h.clawUndelete)
	router.Post("/api/v1/stars/{canonicalSlug}", h.clawStar(true))
	router.Delete("/api/v1/stars/{canonicalSlug}", h.clawStar(false))
	router.Post("/api/v1/publish", h.clawPublish)
	router.Get("/api/v1/whoami", h.clawWhoami)
}

func (h cliHandler) caller(w http.ResponseWriter, r *http.Request, scope string) (requestActor, bool) {
	caller, ok := CurrentCaller(r.Context())
	if !ok {
		WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
		return requestActor{}, false
	}
	if scope != "" && !slices.Contains(caller.Scopes, scope) {
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
		return requestActor{}, false
	}
	return requestActor{UserID: caller.UserID, Roles: caller.PlatformRoles, Scopes: caller.Scopes, Bearer: true}, true
}

func (h cliHandler) optionalCaller(r *http.Request) requestActor {
	caller, ok := CurrentCaller(r.Context())
	if !ok {
		return requestActor{}
	}
	return requestActor{UserID: caller.UserID, Roles: caller.PlatformRoles, Scopes: caller.Scopes, Bearer: true}
}

func (h cliHandler) whoami(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r, "")
	if !ok {
		return
	}
	user, err := h.authService.FindUser(r.Context(), actor.UserID)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", map[string]string{"handle": user.Username, "displayName": user.DisplayName, "email": user.Email})
}

func (h cliHandler) search(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalCaller(r)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit = 20
	}
	page, err := h.service.Search(r.Context(), actor.UserID, r.URL.Query().Get("q"), "", "", "relevance", 0, limit)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(page.Items))
	for _, item := range page.Items {
		version := ""
		if item.PublishedVersion != nil {
			version = item.PublishedVersion.Version
		}
		items = append(items, map[string]any{"namespace": item.Namespace, "slug": item.Slug, "latestVersion": version, "summary": item.Description})
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", map[string]any{"items": items, "total": page.Total, "limit": limit})
}

func (h cliHandler) resolve(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalCaller(r)
	namespace, slug := chi.URLParam(r, "namespace"), chi.URLParam(r, "slug")
	version, err := h.service.Resolve(r.Context(), actor.UserID, namespace, slug, r.URL.Query().Get("version"), "", "", actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	downloadURL := requestOrigin(r) + "/api/cli/v1/skills/" + url.PathEscape(namespace) + "/" + url.PathEscape(slug) + "/versions/" + url.PathEscape(version.Version) + "/download"
	WriteSuccess(w, r, http.StatusOK, "skill.read", map[string]any{"namespace": namespace, "slug": slug, "version": version.Version, "versionId": version.ID, "fingerprint": version.BundleSHA256, "downloadUrl": downloadURL})
}

func (h cliHandler) check(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalCaller(r)
	namespace, slug := chi.URLParam(r, "namespace"), chi.URLParam(r, "slug")
	resolved, err := h.service.Resolve(r.Context(), actor.UserID, namespace, slug, r.URL.Query().Get("version"), "", "", actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	fingerprint := r.URL.Query().Get("fingerprint")
	WriteSuccess(w, r, http.StatusOK, "skill.read", map[string]any{
		"namespace": namespace, "slug": slug, "version": resolved.Version, "versionId": resolved.ID,
		"fingerprint": resolved.BundleSHA256, "upToDate": fingerprint != "" && fingerprint == resolved.BundleSHA256,
		"downloadUrl": requestOrigin(r) + "/api/cli/v1/skills/" + url.PathEscape(namespace) + "/" + url.PathEscape(slug) + "/versions/" + url.PathEscape(resolved.Version) + "/download",
	})
}

func (h cliHandler) downloadLatest(w http.ResponseWriter, r *http.Request) {
	h.download(w, r, "")
}

func (h cliHandler) downloadVersion(w http.ResponseWriter, r *http.Request) {
	h.download(w, r, chi.URLParam(r, "version"))
}

func (h cliHandler) download(w http.ResponseWriter, r *http.Request, version string) {
	actor := h.optionalCaller(r)
	stream, resolved, err := h.service.OpenBundle(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), version, "", "", actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	defer stream.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+chi.URLParam(r, "slug")+`-`+resolved.Version+`.zip"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, stream)
}

func (h cliHandler) delete(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r, "skill:delete")
	if !ok {
		return
	}
	namespace, slug := chi.URLParam(r, "namespace"), chi.URLParam(r, "slug")
	if err := h.service.ChangeSkillStatus(r.Context(), actor.UserID, namespace, slug, "ARCHIVED", actor.Roles); err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.deleted", map[string]any{"ok": true, "scope": namespace, "action": "deleted", "namespace": namespace, "slug": slug})
}

func (h cliHandler) validatePublish(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.caller(w, r, "skill:publish"); !ok {
		return
	}
	pkg, err := readSkillPackage(w, r)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.read", map[string]any{"valid": true, "errors": []string{}, "warnings": []string{}, "resolvedSlug": skill.Slugify(pkg.Metadata.Name), "resolvedVersion": pkg.Metadata.Version})
}

func (h cliHandler) publish(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r, "skill:publish")
	if !ok {
		return
	}
	pkg, err := readSkillPackage(w, r)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	visibility := r.FormValue("visibility")
	if visibility == "" {
		visibility = "PUBLIC"
	}
	result, err := h.service.Publish(r.Context(), actor.UserID, chi.URLParam(r, "namespace"), visibility, actor.Roles, pkg)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "skill.published", map[string]string{"namespace": result.Namespace, "slug": result.Slug, "version": result.Version, "visibility": visibility})
}

func readSkillPackage(w http.ResponseWriter, r *http.Request) (skill.Package, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 34<<20)
	if err := r.ParseMultipartForm(34 << 20); err != nil {
		return skill.Package{}, skill.ErrInvalidPackage
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		return skill.Package{}, skill.ErrInvalidPackage
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		return skill.Package{}, skill.ErrInvalidPackage
	}
	return skill.ExtractZip(content)
}

func (h cliHandler) wellKnown(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"apiBase": "/api/v1"})
}

func (h cliHandler) clawSearch(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalCaller(r)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit = 20
	}
	result, err := h.service.Search(r.Context(), actor.UserID, r.URL.Query().Get("q"), "", "", "relevance", page, limit)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(result.Items))
	for _, item := range result.Items {
		version := ""
		if item.PublishedVersion != nil {
			version = item.PublishedVersion.Version
		}
		items = append(items, map[string]any{"slug": canonicalSlug(item.Namespace, item.Slug), "displayName": item.DisplayName, "summary": item.Description, "version": version, "score": float64(item.StarCount*10+item.DownloadCount) / 100, "updatedAt": epochMillis(item.UpdatedAt)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": items})
}

func (h cliHandler) clawResolveQuery(w http.ResponseWriter, r *http.Request) {
	h.clawResolve(w, r, r.URL.Query().Get("slug"), r.URL.Query().Get("version"), r.URL.Query().Get("hash"))
}

func (h cliHandler) clawResolvePath(w http.ResponseWriter, r *http.Request) {
	h.clawResolve(w, r, chi.URLParam(r, "canonicalSlug"), r.URL.Query().Get("version"), "")
}

func (h cliHandler) clawResolve(w http.ResponseWriter, r *http.Request, canonical, version, hash string) {
	actor := h.optionalCaller(r)
	namespace, slug := splitCanonicalSlug(canonical)
	if version == "latest" {
		version = ""
	}
	resolved, err := h.service.Resolve(r.Context(), actor.UserID, namespace, slug, version, "", hash, actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"match": map[string]string{"version": resolved.Version}, "latestVersion": map[string]string{"version": resolved.Version}})
}

func (h cliHandler) clawDownloadQuery(w http.ResponseWriter, r *http.Request) {
	h.clawDownload(w, r, r.URL.Query().Get("slug"), r.URL.Query().Get("version"))
}

func (h cliHandler) clawDownloadPath(w http.ResponseWriter, r *http.Request) {
	h.clawDownload(w, r, chi.URLParam(r, "canonicalSlug"), r.URL.Query().Get("version"))
}

func (h cliHandler) clawDownload(w http.ResponseWriter, r *http.Request, canonical, version string) {
	namespace, slug := splitCanonicalSlug(canonical)
	location := "/api/web/skills/" + url.PathEscape(namespace) + "/" + url.PathEscape(slug)
	if version != "" && version != "latest" {
		location += "/versions/" + url.PathEscape(version)
	}
	http.Redirect(w, r, location+"/download", http.StatusFound)
}

func (h cliHandler) clawSkill(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalCaller(r)
	namespace, slug := splitCanonicalSlug(chi.URLParam(r, "canonicalSlug"))
	detail, err := h.service.GetDetail(r.Context(), actor.UserID, namespace, slug, actor.Roles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	version := map[string]any(nil)
	if detail.PublishedVersion != nil {
		resolved, resolveErr := h.service.Resolve(r.Context(), actor.UserID, namespace, slug, detail.PublishedVersion.Version, "", "", actor.Roles)
		if resolveErr == nil {
			version = map[string]any{"version": resolved.Version, "createdAt": epochMillis(resolved.PublishedAt), "changelog": resolved.Changelog, "license": nil}
		}
	}
	response := map[string]any{
		"skill":         map[string]any{"slug": canonicalSlug(namespace, slug), "displayName": detail.DisplayName, "summary": detail.Description, "tags": map[string]any{}, "stats": map[string]any{"downloads": detail.DownloadCount, "stars": detail.StarCount}, "createdAt": int64(0), "updatedAt": epochMillis(detail.UpdatedAt)},
		"latestVersion": version,
		"owner":         map[string]any{"handle": detail.OwnerID, "displayName": detail.OwnerDisplayName, "image": nil},
		// TIPS: scanner 已移除；兼容层仅声明无可疑/阻断标记，不伪造扫描引擎或更新时间。
		"moderation": map[string]any{"isSuspicious": false, "isMalwareBlocked": false, "verdict": "clean", "reasonCodes": []string{}, "updatedAt": nil, "engineVersion": nil, "summary": nil},
	}
	writeJSON(w, http.StatusOK, response)
}

func (h cliHandler) clawList(w http.ResponseWriter, r *http.Request) {
	actor := h.optionalCaller(r)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit = 25
	}
	result, err := h.service.Search(r.Context(), actor.UserID, "", "", "", r.URL.Query().Get("sort"), page, limit)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(result.Items))
	for _, item := range result.Items {
		var latest any
		if item.PublishedVersion != nil {
			latest = map[string]any{"version": item.PublishedVersion.Version, "createdAt": epochMillis(item.UpdatedAt), "changelog": "", "license": nil}
		}
		items = append(items, map[string]any{"slug": canonicalSlug(item.Namespace, item.Slug), "displayName": item.DisplayName, "summary": item.Description, "tags": map[string]any{}, "stats": map[string]any{"downloads": item.DownloadCount, "stars": item.StarCount}, "createdAt": int64(0), "updatedAt": epochMillis(item.UpdatedAt), "latestVersion": latest})
	}
	var nextCursor any
	if int64((page+1)*limit) < result.Total {
		nextCursor = strconv.Itoa(page + 1)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "nextCursor": nextCursor})
}

func (h cliHandler) clawDelete(w http.ResponseWriter, r *http.Request) {
	h.clawLifecycle(w, r, "ARCHIVED")
}

func (h cliHandler) clawUndelete(w http.ResponseWriter, r *http.Request) {
	h.clawLifecycle(w, r, "ACTIVE")
}

func (h cliHandler) clawLifecycle(w http.ResponseWriter, r *http.Request, status string) {
	actor, ok := h.caller(w, r, "skill:delete")
	if !ok {
		return
	}
	namespace, slug := splitCanonicalSlug(chi.URLParam(r, "canonicalSlug"))
	if err := h.service.ChangeSkillStatus(r.Context(), actor.UserID, namespace, slug, status, actor.Roles); err != nil {
		writeSkillError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h cliHandler) clawStar(starred bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.caller(w, r, "")
		if !ok {
			return
		}
		namespace, slug := splitCanonicalSlug(chi.URLParam(r, "canonicalSlug"))
		detail, err := h.service.GetDetail(r.Context(), actor.UserID, namespace, slug, actor.Roles)
		if err != nil {
			writeSkillError(w, r, err)
			return
		}
		var existed bool
		_ = h.service.SocialValue(r.Context(), "skill_star", actor.UserID, detail.ID, &existed)
		if err = h.service.SetStar(r.Context(), actor.UserID, detail.ID, starred); err != nil {
			writeSkillError(w, r, err)
			return
		}
		if starred {
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "starred": true, "alreadyStarred": existed})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "unstarred": true, "alreadyUnstarred": !existed})
	}
}

func (h cliHandler) clawPublish(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r, "skill:publish")
	if !ok {
		return
	}
	pkg, err := readSkillPackage(w, r)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	result, err := h.service.Publish(r.Context(), actor.UserID, r.FormValue("namespace"), "PUBLIC", actor.Roles, pkg)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skillId": strconv.FormatInt(result.SkillID, 10), "versionId": strconv.FormatInt(result.VersionID, 10)})
}

func (h cliHandler) clawPublishFiles(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r, "skill:publish")
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 34<<20)
	if err := r.ParseMultipartForm(34 << 20); err != nil {
		writeSkillError(w, r, skill.ErrInvalidPackage)
		return
	}
	var payload struct {
		Namespace string `json:"namespace"`
	}
	if json.Unmarshal([]byte(r.FormValue("payload")), &payload) != nil || payload.Namespace == "" {
		writeSkillError(w, r, skill.ErrInvalidPackage)
		return
	}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, header := range r.MultipartForm.File["files"] {
		file, err := header.Open()
		if err != nil {
			writeSkillError(w, r, skill.ErrInvalidPackage)
			return
		}
		entry, err := writer.Create(header.Filename)
		if err == nil {
			_, err = io.Copy(entry, file)
		}
		_ = file.Close()
		if err != nil {
			writeSkillError(w, r, skill.ErrInvalidPackage)
			return
		}
	}
	if writer.Close() != nil {
		writeSkillError(w, r, skill.ErrInvalidPackage)
		return
	}
	pkg, err := skill.ExtractZip(archive.Bytes())
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	result, err := h.service.Publish(r.Context(), actor.UserID, payload.Namespace, "PUBLIC", actor.Roles, pkg)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skillId": strconv.FormatInt(result.SkillID, 10), "versionId": strconv.FormatInt(result.VersionID, 10)})
}

func (h cliHandler) clawWhoami(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r, "")
	if !ok {
		return
	}
	user, err := h.authService.FindUser(r.Context(), actor.UserID)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": map[string]any{"handle": user.Username, "displayName": user.DisplayName, "image": user.AvatarURL}})
}

func canonicalSlug(namespace, slug string) string {
	if namespace == "global" {
		return slug
	}
	return namespace + "--" + slug
}

func splitCanonicalSlug(value string) (string, string) {
	namespace, slug, found := strings.Cut(value, "--")
	if found && namespace != "" && slug != "" {
		return namespace, slug
	}
	return "global", value
}

func requestOrigin(r *http.Request) string {
	scheme := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if scheme == "" {
		scheme = "http"
	}
	return scheme + "://" + r.Host
}

func epochMillis(value string) int64 {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return 0
	}
	return parsed.UnixMilli()
}
