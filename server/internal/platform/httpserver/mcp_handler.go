package httpserver

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/mcp"
)

type mcpHandler struct {
	authService *auth.Service
	service     *mcp.Service
}

// registerMCPRoutes 注册 MCP 目录的公开检索接口与管理员同步接口。
//
// TIPS：公开接口同时挂在 /api/v1 与 /api/web 两个前缀下，与技能目录保持一致——
// Web 端统一走 /api/web，机器调用（jugglework-server 服务端代理）走 /api/v1。
func registerMCPRoutes(router chi.Router, authService *auth.Service, service *mcp.Service) {
	if service == nil {
		return
	}
	h := mcpHandler{authService: authService, service: service}
	for _, prefix := range []string{"/api/v1", "/api/web"} {
		router.Get(prefix+"/mcp/servers", h.search)
		router.Get(prefix+"/mcp/labels", h.labels)
		router.Get(prefix+"/mcp/servers/{name}", h.detail)
		router.Get(prefix+"/mcp/servers/{name}/versions", h.versions)
		router.Get(prefix+"/mcp/servers/{name}/install-config", h.installConfig)
	}
	router.Post("/api/v1/admin/mcp/seed", h.seed)
	router.Post("/api/v1/admin/mcp/sync", h.sync)
	router.Post("/api/v1/admin/mcp/import", h.importBatch)
	router.Put("/api/v1/admin/mcp/servers/{name}/curation", h.setCuration)
}

func (h mcpHandler) search(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	size, _ := strconv.Atoi(query.Get("size"))
	result, err := h.service.Search(r.Context(), mcp.SearchQuery{
		Query:        query.Get("q"),
		Label:        query.Get("label"),
		Hostable:     query.Get("hostable"),
		Transport:    query.Get("transport"),
		ApprovedOnly: parseBoolDefault(query.Get("approvedOnly"), true),
		Page:         page,
		Size:         size,
	})
	if err != nil {
		h.writeError(w, r, err, "mcp.invalid")
		return
	}
	WriteSuccess(w, r, http.StatusOK, "mcp.servers", result)
}

func (h mcpHandler) labels(w http.ResponseWriter, r *http.Request) {
	counts, err := h.service.Labels(r.Context(), parseBoolDefault(r.URL.Query().Get("approvedOnly"), true))
	if err != nil {
		h.writeError(w, r, err, "mcp.invalid")
		return
	}
	items := make([]map[string]any, 0, len(mcp.CatalogLabels))
	for _, label := range mcp.CatalogLabels {
		if count, exists := counts[label]; exists {
			items = append(items, map[string]any{"slug": label, "count": count})
		}
	}
	WriteSuccess(w, r, http.StatusOK, "mcp.labels", items)
}

func (h mcpHandler) detail(w http.ResponseWriter, r *http.Request) {
	detail, err := h.service.Detail(r.Context(), mcpServerName(r))
	if err != nil {
		h.writeError(w, r, err, "mcp.not_found")
		return
	}
	WriteSuccess(w, r, http.StatusOK, "mcp.detail", detail)
}

func (h mcpHandler) versions(w http.ResponseWriter, r *http.Request) {
	versions, err := h.service.Versions(r.Context(), mcpServerName(r))
	if err != nil {
		h.writeError(w, r, err, "mcp.not_found")
		return
	}
	WriteSuccess(w, r, http.StatusOK, "mcp.versions", versions)
}

func (h mcpHandler) installConfig(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	config, err := h.service.InstallConfig(r.Context(), mcpServerName(r), query.Get("version"), query.Get("client"), query.Get("variant"))
	if err != nil {
		h.writeError(w, r, err, "mcp.install_unavailable")
		return
	}
	WriteSuccess(w, r, http.StatusOK, "mcp.install_config", config)
}

func (h mcpHandler) seed(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformAdmin(w, r) {
		return
	}
	result, err := h.service.SeedCommon(r.Context(), r.URL.Query().Get("curation"))
	if err != nil {
		h.writeError(w, r, err, "mcp.sync_failed")
		return
	}
	WriteSuccess(w, r, http.StatusOK, "mcp.seeded", result)
}

type mcpSyncRequest struct {
	Names    []string `json:"names"`
	Limit    int      `json:"limit"`
	Curation string   `json:"curation"`
}

func (h mcpHandler) sync(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformAdmin(w, r) {
		return
	}
	var request mcpSyncRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request)
	}
	var result mcp.SyncResult
	var err error
	if len(request.Names) > 0 {
		result, err = h.service.SyncNames(r.Context(), request.Names, request.Curation)
	} else {
		result, err = h.service.SyncLatest(r.Context(), request.Limit, request.Curation)
	}
	if err != nil {
		h.writeError(w, r, err, "mcp.sync_failed")
		return
	}
	WriteSuccess(w, r, http.StatusOK, "mcp.synced", result)
}

// mcpImportEntry 是批量导入请求中的单条 MCP 条目。
type mcpImportEntry struct {
	Name        string             `json:"name"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Version     string             `json:"version"`
	WebsiteURL  string             `json:"websiteUrl"`
	Repository  *mcp.SourceRepository `json:"repository"`
	Remotes     []mcp.Remote       `json:"remotes"`
	Tools       []mcpImportTool    `json:"tools"`
}

// mcpImportTool 是导入条目中的单个工具。
type mcpImportTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// mcpImportRequest 是批量导入请求体。
type mcpImportRequest struct {
	SourceSlug string            `json:"sourceSlug"`
	SourceName string            `json:"sourceName"`
	SourceBase string            `json:"sourceBaseUrl"`
	Curation   string            `json:"curation"`
	Servers    []mcpImportEntry  `json:"servers"`
}

// importBatch 批量导入 MCP 条目。
//
// TIPS：请求体最大 32MB，可容纳约 300 个带工具清单的条目。
// 单条失败只跳过并记入 skipped，不中断整批导入。
func (h mcpHandler) importBatch(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformAdmin(w, r) {
		return
	}
	var request mcpImportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&request); err != nil {
		WriteError(w, r, http.StatusBadRequest, "mcp.invalid")
		return
	}
	sourceSlug := strings.TrimSpace(request.SourceSlug)
	if sourceSlug == "" {
		sourceSlug = "manual"
	}
	sourceName := strings.TrimSpace(request.SourceName)
	if sourceName == "" {
		sourceName = "批量导入"
	}
	// 确保数据源存在
	if err := h.service.EnsureSource(r.Context(), sourceSlug, sourceName, request.SourceBase, "IMPORT"); err != nil {
		WriteErrorDetail(w, r, http.StatusInternalServerError, "mcp.import_failed", err.Error())
		return
	}

	type importResult struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Error  string `json:"error,omitempty"`
	}
	results := make([]importResult, 0, len(request.Servers))
	imported := 0
	skipped := 0

	for _, entry := range request.Servers {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			skipped++
			results = append(results, importResult{Status: "skipped", Error: "empty name"})
			continue
		}
		// 构造 server.json 原文
		doc := mcp.ServerJSON{
			Name:        name,
			Title:       entry.Title,
			Description: entry.Description,
			Version:     entry.Version,
			WebsiteURL:  entry.WebsiteURL,
			Repository:  entry.Repository,
			Remotes:     entry.Remotes,
		}
		if doc.Version == "" {
			doc.Version = "1.0.0"
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			skipped++
			results = append(results, importResult{Name: name, Status: "skipped", Error: err.Error()})
			continue
		}
		// 构造工具清单
		tools := make([]mcp.Tool, 0, len(entry.Tools))
		for _, t := range entry.Tools {
			toolName := strings.TrimSpace(t.Name)
			if toolName == "" {
				continue
			}
			tools = append(tools, mcp.Tool{
				Name:        toolName,
				Description: t.Description,
				ProbeSource: "IMPORT",
			})
		}
		if _, err := h.service.ImportWithSource(r.Context(), sourceSlug, raw, tools, request.Curation); err != nil {
			skipped++
			results = append(results, importResult{Name: name, Status: "skipped", Error: err.Error()})
			continue
		}
		imported++
		results = append(results, importResult{Name: name, Status: "imported"})
	}

	WriteSuccess(w, r, http.StatusOK, "mcp.imported", map[string]any{
		"imported": imported,
		"skipped":  skipped,
		"total":    len(request.Servers),
		"results":  results,
	})
}

type mcpCurationRequest struct {
	Status string `json:"status"`
}

func (h mcpHandler) setCuration(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformAdmin(w, r) {
		return
	}
	var request mcpCurationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&request); err != nil {
		WriteError(w, r, http.StatusBadRequest, "mcp.invalid")
		return
	}
	if err := h.service.SetCuration(r.Context(), mcpServerName(r), strings.ToUpper(strings.TrimSpace(request.Status))); err != nil {
		h.writeError(w, r, err, "mcp.invalid")
		return
	}
	WriteSuccess(w, r, http.StatusOK, "mcp.curation_updated", map[string]string{"name": mcpServerName(r), "status": request.Status})
}

// mcpServerName 还原路径参数中的 registry 完整名称。
//
// TIPS：registry 名称形如 com.amap/amap-maps，斜杠必须由调用方 URL 编码；
// chi 交回的仍是编码后的值，这里统一解码一次，避免各处重复处理。
func mcpServerName(r *http.Request) string {
	raw := chi.URLParam(r, "name")
	if decoded, err := url.PathUnescape(raw); err == nil {
		return decoded
	}
	return raw
}

func parseBoolDefault(value string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return fallback
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// requirePlatformAdmin 要求调用方具备目录管理角色，沿用技能标签管理的同一套角色口径。
func (h mcpHandler) requirePlatformAdmin(w http.ResponseWriter, r *http.Request) bool {
	roles, ok := h.callerRoles(w, r)
	if !ok {
		return false
	}
	if !slices.Contains(roles, "SKILL_ADMIN") && !slices.Contains(roles, "SUPER_ADMIN") {
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
		return false
	}
	return true
}

func (h mcpHandler) callerRoles(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	if caller, ok := CurrentCaller(r.Context()); ok {
		return caller.PlatformRoles, true
	}
	if h.authService == nil {
		WriteError(w, r, http.StatusUnauthorized, "auth.unauthorized")
		return nil, false
	}
	user, ok := currentSessionUser(w, r, h.authService, true)
	if !ok {
		return nil, false
	}
	return user.PlatformRoles, true
}

func (h mcpHandler) writeError(w http.ResponseWriter, r *http.Request, err error, fallbackKey string) {
	switch {
	case mcp.IsNotFound(err):
		WriteError(w, r, http.StatusNotFound, "mcp.not_found")
	case mcp.IsInvalid(err):
		WriteError(w, r, http.StatusBadRequest, "mcp.invalid")
	default:
		WriteErrorDetail(w, r, http.StatusInternalServerError, fallbackKey, err.Error())
	}
}
