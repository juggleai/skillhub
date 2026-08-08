package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/juggle/skillhub/server/migrations"
)

// newTestService 连接测试库、执行迁移并清空 MCP 目录相关表。
//
// TIPS：上游 registry 用 httptest 打桩而非真连公网——同步逻辑的正确性
// 不该依赖外部服务的可用性与内容漂移。
func newTestService(t *testing.T, handler http.HandlerFunc) (*Service, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("SKILLHUB_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SKILLHUB_TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("pgxpool.New() error = %v", err)
	}
	t.Cleanup(pool.Close)
	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("migrations.Run() error = %v", err)
	}
	for _, table := range []string{"mcp_sync_run", "mcp_server_tool", "mcp_server_search_document"} {
		if _, err := pool.Exec(ctx, "DELETE FROM "+table); err != nil {
			t.Fatalf("清理 %s 失败: %v", table, err)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE mcp_server SET latest_version_id = NULL"); err != nil {
		t.Fatalf("解除最新版本引用失败: %v", err)
	}
	for _, table := range []string{"mcp_server_version", "mcp_server"} {
		if _, err := pool.Exec(ctx, "DELETE FROM "+table); err != nil {
			t.Fatalf("清理 %s 失败: %v", table, err)
		}
	}

	registry := NewRegistryClient(DefaultRegistryBaseURL)
	if handler != nil {
		upstream := httptest.NewServer(handler)
		t.Cleanup(upstream.Close)
		registry = NewRegistryClient(upstream.URL)
	}
	return NewService(NewRepository(pool), registry), pool
}

const stubGitHubServer = `{
	"name": "io.github.github/github-mcp-server",
	"title": "GitHub",
	"description": "Connect AI assistants to GitHub - manage repos, issues, PRs, and workflows.",
	"version": "1.8.0",
	"repository": {"url": "https://github.com/github/github-mcp-server", "source": "github"},
	"remotes": [{
		"type": "streamable-http",
		"url": "https://api.githubcopilot.com/mcp/",
		"headers": [{"name": "Authorization", "isSecret": true, "isRequired": true}]
	}]
}`

func stubRegistryHandler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/versions") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"servers":[{"server":` + stubGitHubServer + `,
			"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":true,"updatedAt":"2026-07-01T00:00:00Z"}}}]}`))
	}
}

func TestSyncNamesAndSearchRoundTrip(t *testing.T) {
	service, _ := newTestService(t, stubRegistryHandler(t))
	ctx := context.Background()

	result, err := service.SyncNames(ctx, []string{"io.github.github/github-mcp-server"}, CurationApproved)
	if err != nil {
		t.Fatalf("SyncNames() error = %v", err)
	}
	if result.Status != "OK" || result.FetchedCount != 1 {
		t.Fatalf("同步结果 = %+v, 期望 OK/1", result)
	}

	page, err := service.Search(ctx, SearchQuery{Query: "github", ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("检索结果 = %+v, 期望命中 1 条", page)
	}
	item := page.Items[0]
	if item.ServerName != "github-mcp-server" || item.Hostable != HostableYes {
		t.Fatalf("条目 = %+v, 期望 github-mcp-server/yes", item)
	}
	if item.CredentialModeHint != CredentialModePerMember {
		t.Fatalf("credentialModeHint = %q, 期望 per_member", item.CredentialModeHint)
	}
	if item.AuthHint != AuthBearer || item.CredentialPlacement != PlacementHeader {
		t.Fatalf("鉴权判定 = %q/%q, 期望 BEARER/header", item.AuthHint, item.CredentialPlacement)
	}

	// 检索词不得命中 registry 的反向域名前缀：搜 "upstash" 只应命中真正叫这个名字的条目，
	// 而不是所有 io.github.upstash/* 或恰好由该组织发布的服务器。
	noisy, err := service.Search(ctx, SearchQuery{Query: "githubcopilot", ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if noisy.Total != 0 {
		t.Fatalf("端点域名不应参与检索, 却命中 %d 条", noisy.Total)
	}

	// 重复同步必须幂等：同一 name 不会产生第二行。
	if _, err := service.SyncNames(ctx, []string{"io.github.github/github-mcp-server"}, CurationApproved); err != nil {
		t.Fatalf("重复 SyncNames() error = %v", err)
	}
	page, err = service.Search(ctx, SearchQuery{ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if page.Total != 1 {
		t.Fatalf("重复同步后总数 = %d, 期望 1", page.Total)
	}
}

func TestManualImportAndDetail(t *testing.T) {
	service, _ := newTestService(t, nil)
	ctx := context.Background()

	_, raw, err := AmapSeedDocument()
	if err != nil {
		t.Fatalf("读取高德种子失败: %v", err)
	}
	name, err := service.ImportManual(ctx, raw, amapTools, CurationApproved)
	if err != nil {
		t.Fatalf("ImportManual() error = %v", err)
	}
	if name != "com.amap/amap-maps" {
		t.Fatalf("name = %q, 期望 com.amap/amap-maps", name)
	}

	detail, err := service.Detail(ctx, name)
	if err != nil {
		t.Fatalf("Detail() error = %v", err)
	}
	if detail.ToolCount != len(amapTools) || len(detail.Tools) != len(amapTools) {
		t.Fatalf("工具数 = %d/%d, 期望 %d", detail.ToolCount, len(detail.Tools), len(amapTools))
	}
	if len(detail.Versions) != 1 || !detail.Versions[0].IsLatest {
		t.Fatalf("版本 = %+v, 期望一条最新版", detail.Versions)
	}
	if detail.Source != "manual" {
		t.Fatalf("source = %q, 期望 manual", detail.Source)
	}
	// 详情必须带上密钥输入项，否则页面无从告知用户要填什么。
	if len(detail.SetupInputs) != 1 || detail.SetupInputs[0].Name != "amap_key" || !detail.SetupInputs[0].IsSecret {
		t.Fatalf("setupInputs = %+v, 期望一项名为 amap_key 的密钥", detail.SetupInputs)
	}
	if detail.SetupInputs[0].In != PlacementQuery {
		t.Fatalf("setupInputs[0].in = %q, 期望 query", detail.SetupInputs[0].In)
	}

	// server.json 必须原样存档，可完整还原上游文档。
	stored, err := json.Marshal(detail.ServerJSON)
	if err != nil {
		t.Fatalf("序列化存档失败: %v", err)
	}
	var original, roundTripped map[string]any
	if err := json.Unmarshal(raw, &original); err != nil {
		t.Fatalf("解析原文失败: %v", err)
	}
	if err := json.Unmarshal(stored, &roundTripped); err != nil {
		t.Fatalf("解析存档失败: %v", err)
	}
	if len(original) != len(roundTripped) || original["name"] != roundTripped["name"] {
		t.Fatalf("存档与原文不一致: %v vs %v", original, roundTripped)
	}

	// 中文关键词必须能召回——PostgreSQL 默认分词器不切中文，检索需靠 ILIKE 兜底。
	page, err := service.Search(ctx, SearchQuery{Query: "高德", ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("中文检索 error = %v", err)
	}
	if page.Total != 1 {
		t.Fatalf("中文检索命中 %d 条, 期望 1", page.Total)
	}
}

func TestSearchFiltersAndLabels(t *testing.T) {
	service, _ := newTestService(t, nil)
	ctx := context.Background()

	_, raw, _ := AmapSeedDocument()
	if _, err := service.ImportManual(ctx, raw, amapTools, CurationApproved); err != nil {
		t.Fatalf("ImportManual() error = %v", err)
	}
	stdio := []byte(`{"name":"io.github.upstash/context7","title":"Context7","description":"Up-to-date code documentation for LLMs","version":"1.0.31",
		"packages":[{"registryType":"npm","identifier":"@upstash/context7-mcp","transport":{"type":"stdio"}}]}`)
	if _, err := service.ImportManual(ctx, stdio, nil, CurationApproved); err != nil {
		t.Fatalf("导入 stdio 条目失败: %v", err)
	}

	hostablePage, err := service.Search(ctx, SearchQuery{Hostable: HostableYes, ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("hostable 过滤 error = %v", err)
	}
	if hostablePage.Total != 1 || hostablePage.Items[0].Name != "com.amap/amap-maps" {
		t.Fatalf("hostable=yes 结果 = %+v, 期望仅高德", hostablePage.Items)
	}

	desktopPage, err := service.Search(ctx, SearchQuery{Hostable: HostableDesktopOnly, ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("desktop_only 过滤 error = %v", err)
	}
	if desktopPage.Total != 1 || desktopPage.Items[0].HostableReason != ReasonStdioOnly {
		t.Fatalf("desktop_only 结果 = %+v, 期望 STDIO_ONLY", desktopPage.Items)
	}

	labelPage, err := service.Search(ctx, SearchQuery{Label: "maps-location", ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("分类过滤 error = %v", err)
	}
	if labelPage.Total != 1 {
		t.Fatalf("maps-location 命中 %d 条, 期望 1", labelPage.Total)
	}

	labels, err := service.Labels(ctx, true)
	if err != nil {
		t.Fatalf("Labels() error = %v", err)
	}
	if labels["maps-location"] != 1 {
		t.Fatalf("分类统计 = %v, 期望 maps-location=1", labels)
	}

	if _, err := service.Search(ctx, SearchQuery{Hostable: "bogus"}); !IsInvalid(err) {
		t.Fatalf("非法 hostable err = %v, 期望 ErrInvalid", err)
	}
}

func TestInstallConfigFromCatalog(t *testing.T) {
	service, _ := newTestService(t, nil)
	ctx := context.Background()

	_, raw, _ := AmapSeedDocument()
	if _, err := service.ImportManual(ctx, raw, amapTools, CurationApproved); err != nil {
		t.Fatalf("ImportManual() error = %v", err)
	}

	config, err := service.InstallConfig(ctx, "com.amap/amap-maps", "", ClientOpenCode, VariantRemote)
	if err != nil {
		t.Fatalf("InstallConfig() error = %v", err)
	}
	group, _ := config.Config["mcp"].(map[string]any)
	entry, _ := group["amap-maps"].(map[string]any)
	if entry == nil || entry["type"] != "remote" {
		t.Fatalf("opencode 产物 = %v, 期望 type=remote", config.Config)
	}
	if url, _ := entry["url"].(string); strings.Contains(url, "{amap_key}") {
		t.Fatalf("url 仍含未替换模板: %q", url)
	}

	// 指定了不存在的版本必须 404，而不是静默回退到最新版。
	if _, err := service.InstallConfig(ctx, "com.amap/amap-maps", "9.9.9", ClientOpenCode, VariantRemote); !IsNotFound(err) {
		t.Fatalf("未知版本 err = %v, 期望 ErrNotFound", err)
	}
	if _, err := service.InstallConfig(ctx, "com.example/missing", "", ClientOpenCode, ""); !IsNotFound(err) {
		t.Fatalf("未知服务器 err = %v, 期望 ErrNotFound", err)
	}
}

func TestCurationGatesCatalogVisibility(t *testing.T) {
	service, _ := newTestService(t, nil)
	ctx := context.Background()

	_, raw, _ := AmapSeedDocument()
	if _, err := service.ImportManual(ctx, raw, amapTools, CurationPending); err != nil {
		t.Fatalf("ImportManual() error = %v", err)
	}

	approved, err := service.Search(ctx, SearchQuery{ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if approved.Total != 0 {
		t.Fatalf("未策展条目不应出现在 APPROVED 结果中: %+v", approved.Items)
	}

	if err := service.SetCuration(ctx, "com.amap/amap-maps", CurationApproved); err != nil {
		t.Fatalf("SetCuration() error = %v", err)
	}
	approved, err = service.Search(ctx, SearchQuery{ApprovedOnly: true, Size: 10})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if approved.Total != 1 {
		t.Fatalf("策展通过后应可见, 实际 %d 条", approved.Total)
	}

	if err := service.SetCuration(ctx, "com.amap/amap-maps", "BOGUS"); !IsInvalid(err) {
		t.Fatalf("非法策展状态 err = %v, 期望 ErrInvalid", err)
	}
	if err := service.SetCuration(ctx, "com.example/missing", CurationApproved); !IsNotFound(err) {
		t.Fatalf("未知服务器 err = %v, 期望 ErrNotFound", err)
	}
}
