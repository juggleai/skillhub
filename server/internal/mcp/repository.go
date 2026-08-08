package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository 承载 MCP 目录的持久化访问。
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository 创建 MCP 目录仓储。
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

const summaryColumns = `s.name, s.server_name, s.title, s.summary, s.labels_json, s.transport,
	s.credential_placement, s.credential_mode_hint, s.auth_kind, s.secret_count, s.requires_secret,
	s.tool_count, s.hostable, s.hostable_reason, s.latest_version, s.curation_status,
	s.repository_url, s.website_url, s.updated_at::text, src.slug`

// SearchQuery 描述目录检索条件。
type SearchQuery struct {
	Query        string
	Label        string
	Hostable     string
	Transport    string
	ApprovedOnly bool
	Page         int
	Size         int
}

// Search 按关键词、分类与可托管性检索目录。
//
// TIPS：关键词同时走 tsvector 与 ILIKE。tsvector 负责英文词干与相关度，
// ILIKE 负责中文与短前缀——PostgreSQL 默认分词器不切中文，只靠 tsvector
// 搜「地图」会一条都召不回。
//
// TIPS：ILIKE 匹配 server_name 而非完整 name。完整 name 带 registry 的反向域名前缀，
// 搜 "github" 会把所有 io.github.* 条目全部召回，相关度彻底失效。
func (r *Repository) Search(ctx context.Context, query SearchQuery) (Page, error) {
	keyword := strings.TrimSpace(query.Query)
	pattern := "%" + strings.ToLower(keyword) + "%"
	where := `s.curation_status <> 'REJECTED'
		AND (NOT $5 OR s.curation_status = 'APPROVED')
		AND ($1 = '' OR d.tsv @@ websearch_to_tsquery('simple', $1) OR lower(s.title) LIKE $6 OR lower(s.summary) LIKE $6 OR lower(s.server_name) LIKE $6)
		AND ($2 = '' OR s.labels_json @> to_jsonb(ARRAY[$2]::text[]))
		AND ($3 = '' OR s.hostable = $3)
		AND ($4 = '' OR s.transport = $4)`
	args := []any{keyword, query.Label, query.Hostable, query.Transport, query.ApprovedOnly, pattern}

	var total int64
	countSQL := `SELECT count(*) FROM mcp_server s
		JOIN mcp_source src ON src.id = s.source_id
		LEFT JOIN mcp_server_search_document d ON d.server_id = s.id
		WHERE ` + where
	if err := r.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("统计 MCP 目录: %w", err)
	}

	order := "s.updated_at DESC, s.name"
	if keyword != "" {
		order = "ts_rank(COALESCE(d.tsv, ''::tsvector), websearch_to_tsquery('simple', $1)) DESC, s.tool_count DESC, s.name"
	}
	listSQL := `SELECT ` + summaryColumns + ` FROM mcp_server s
		JOIN mcp_source src ON src.id = s.source_id
		LEFT JOIN mcp_server_search_document d ON d.server_id = s.id
		WHERE ` + where + ` ORDER BY ` + order + ` LIMIT $7 OFFSET $8`
	rows, err := r.pool.Query(ctx, listSQL, append(args, query.Size, query.Page*query.Size)...)
	if err != nil {
		return Page{}, fmt.Errorf("查询 MCP 目录: %w", err)
	}
	defer rows.Close()

	items := make([]Summary, 0, query.Size)
	for rows.Next() {
		item, scanErr := scanSummary(rows)
		if scanErr != nil {
			return Page{}, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("遍历 MCP 目录: %w", err)
	}
	return Page{Items: items, Total: total, Page: query.Page, Size: query.Size}, nil
}

// Detail 返回单个 MCP 的目录详情。
func (r *Repository) Detail(ctx context.Context, name string) (Detail, error) {
	var detail Detail
	var urlVariables, serverJSON []byte
	err := r.pool.QueryRow(ctx, `SELECT `+summaryColumns+`, s.url_variables_json, COALESCE(v.server_json, '{}'::jsonb)
		FROM mcp_server s
		JOIN mcp_source src ON src.id = s.source_id
		LEFT JOIN mcp_server_version v ON v.id = s.latest_version_id
		WHERE s.name = $1`, name).Scan(
		&detail.Name, &detail.ServerName, &detail.Title, &detail.Summary.Summary, &detail.Labels, &detail.Transport,
		&detail.CredentialPlacement, &detail.CredentialModeHint, &detail.AuthHint, &detail.SecretCount, &detail.RequiresSecret,
		&detail.ToolCount, &detail.Hostable, &detail.HostableReason, &detail.LatestVersion, &detail.Curation,
		&detail.RepositoryURL, &detail.WebsiteURL, &detail.UpdatedAt, &detail.Source,
		&urlVariables, &serverJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("查询 MCP 详情: %w", err)
	}
	if err := json.Unmarshal(urlVariables, &detail.URLVariables); err != nil {
		detail.URLVariables = []URLVariable{}
	}
	var raw map[string]any
	if err := json.Unmarshal(serverJSON, &raw); err == nil {
		detail.ServerJSON = raw
		if description, ok := raw["description"].(string); ok {
			detail.Description = description
		}
	}
	// TIPS：setupInputs 由存档的 server.json 现算，不落库。它是纯派生数据，
	// 落库会在编译规则演进后留下一份永远对不上的陈旧副本。
	detail.SetupInputs = []SetupInput{}
	var document ServerJSON
	if err := json.Unmarshal(serverJSON, &document); err == nil {
		detail.SetupInputs = Derive(document).SetupInputs
	}
	tools, err := r.tools(ctx, name)
	if err != nil {
		return Detail{}, err
	}
	detail.Tools = tools
	versions, err := r.Versions(ctx, name)
	if err != nil {
		return Detail{}, err
	}
	detail.Versions = versions
	return detail, nil
}

// Versions 返回某个 MCP 的全部已收录版本，最新在前。
func (r *Repository) Versions(ctx context.Context, name string) ([]VersionRef, error) {
	rows, err := r.pool.Query(ctx, `SELECT v.version, COALESCE(v.published_at::text, ''), v.is_latest
		FROM mcp_server_version v JOIN mcp_server s ON s.id = v.server_id
		WHERE s.name = $1 ORDER BY v.is_latest DESC, v.published_at DESC NULLS LAST, v.version DESC`, name)
	if err != nil {
		return nil, fmt.Errorf("查询 MCP 版本: %w", err)
	}
	defer rows.Close()
	versions := make([]VersionRef, 0)
	for rows.Next() {
		var version VersionRef
		if err := rows.Scan(&version.Version, &version.PublishedAt, &version.IsLatest); err != nil {
			return nil, fmt.Errorf("读取 MCP 版本: %w", err)
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

// ServerDocument 读取指定版本的 server.json 原文；version 留空取最新版。
func (r *Repository) ServerDocument(ctx context.Context, name, version string) ([]byte, string, error) {
	var raw []byte
	var resolved string
	// TIPS：指定了版本却查不到时直接 404，不回退到最新版——
	// 静默返回另一个版本的配置会让调用方以为拿到的就是它要的那一版。
	query := `SELECT v.server_json, v.version FROM mcp_server_version v
		JOIN mcp_server s ON s.id = v.server_id WHERE s.name = $1 AND ($2 = '' OR v.version = $2)
		ORDER BY v.is_latest DESC, v.published_at DESC NULLS LAST LIMIT 1`
	err := r.pool.QueryRow(ctx, query, name, version).Scan(&raw, &resolved)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("查询 server.json: %w", err)
	}
	return raw, resolved, nil
}

// Labels 返回目录中实际出现过的分类及其条目数。
func (r *Repository) Labels(ctx context.Context, approvedOnly bool) (map[string]int, error) {
	rows, err := r.pool.Query(ctx, `SELECT label, count(*) FROM mcp_server s,
		LATERAL jsonb_array_elements_text(s.labels_json) AS label
		WHERE s.curation_status <> 'REJECTED' AND (NOT $1 OR s.curation_status = 'APPROVED')
		GROUP BY label`, approvedOnly)
	if err != nil {
		return nil, fmt.Errorf("统计 MCP 分类: %w", err)
	}
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var label string
		var count int
		if err := rows.Scan(&label, &count); err != nil {
			return nil, fmt.Errorf("读取 MCP 分类: %w", err)
		}
		counts[label] = count
	}
	return counts, rows.Err()
}

// UpsertInput 描述一次目录写入所需的全部数据。
type UpsertInput struct {
	SourceSlug     string
	Document       ServerJSON
	Derived        Derived
	RawJSON        []byte
	Labels         []string
	PublishedAt    *string
	UpstreamStatus string
	Curation       string
	Tools          []Tool
}

// Upsert 以 name 为幂等键写入服务器、版本、检索文档与工具清单。
//
// TIPS：整个写入放在单事务里，且 mcp_server.latest_version_id 必须在版本行插入之后
// 才能回填——两张表互为外键，顺序颠倒会直接违反约束。
func (r *Repository) Upsert(ctx context.Context, input UpsertInput) (int64, error) {
	transaction, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("开启目录写入事务: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	var sourceID int64
	if err := transaction.QueryRow(ctx, `SELECT id FROM mcp_source WHERE slug = $1`, input.SourceSlug).Scan(&sourceID); err != nil {
		return 0, fmt.Errorf("查询目录来源 %s: %w", input.SourceSlug, err)
	}

	labels, err := json.Marshal(defaultStringSlice(input.Labels))
	if err != nil {
		return 0, fmt.Errorf("序列化分类: %w", err)
	}
	urlVariables, err := json.Marshal(defaultURLVariables(input.Derived.URLVariables))
	if err != nil {
		return 0, fmt.Errorf("序列化 URL 变量: %w", err)
	}
	curation := input.Curation
	if curation == "" {
		curation = CurationPending
	}

	var serverID int64
	err = transaction.QueryRow(ctx, `INSERT INTO mcp_server (
			source_id, name, server_name, title, summary, repository_url, website_url, latest_version,
			transport, credential_placement, credential_mode_hint, auth_kind, secret_count,
			url_variables_json, labels_json, requires_secret, hostable, hostable_reason,
			curation_status, upstream_status, published_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15::jsonb,$16,$17,$18,$19,$20,$21::timestamptz,CURRENT_TIMESTAMP)
		ON CONFLICT (name) DO UPDATE SET
			source_id = EXCLUDED.source_id, server_name = EXCLUDED.server_name, title = EXCLUDED.title,
			summary = EXCLUDED.summary, repository_url = EXCLUDED.repository_url, website_url = EXCLUDED.website_url,
			latest_version = EXCLUDED.latest_version, transport = EXCLUDED.transport,
			credential_placement = EXCLUDED.credential_placement, credential_mode_hint = EXCLUDED.credential_mode_hint,
			auth_kind = EXCLUDED.auth_kind, secret_count = EXCLUDED.secret_count,
			url_variables_json = EXCLUDED.url_variables_json, labels_json = EXCLUDED.labels_json,
			requires_secret = EXCLUDED.requires_secret, hostable = EXCLUDED.hostable,
			hostable_reason = EXCLUDED.hostable_reason, upstream_status = EXCLUDED.upstream_status,
			published_at = EXCLUDED.published_at, updated_at = CURRENT_TIMESTAMP
		RETURNING id`,
		sourceID, input.Document.Name, input.Derived.ServerName, DisplayTitle(input.Document), input.Document.Description,
		repositoryURL(input.Document), input.Document.WebsiteURL, input.Document.Version,
		input.Derived.Transport, input.Derived.CredentialPlacement, input.Derived.CredentialModeHint,
		input.Derived.AuthKind, input.Derived.SecretCount, string(urlVariables), string(labels),
		input.Derived.RequiresSecret, input.Derived.Hostable, input.Derived.HostableReason,
		curation, input.UpstreamStatus, input.PublishedAt).Scan(&serverID)
	if err != nil {
		return 0, fmt.Errorf("写入 MCP 服务器 %s: %w", input.Document.Name, err)
	}

	if _, err := transaction.Exec(ctx, `UPDATE mcp_server_version SET is_latest = FALSE WHERE server_id = $1`, serverID); err != nil {
		return 0, fmt.Errorf("重置最新版本标记: %w", err)
	}
	var versionID int64
	err = transaction.QueryRow(ctx, `INSERT INTO mcp_server_version (server_id, version, server_json, published_at, is_latest)
		VALUES ($1,$2,$3::jsonb,$4::timestamptz,TRUE)
		ON CONFLICT (server_id, version) DO UPDATE SET
			server_json = EXCLUDED.server_json, published_at = EXCLUDED.published_at,
			is_latest = TRUE, updated_at = CURRENT_TIMESTAMP
		RETURNING id`, serverID, versionValue(input.Document.Version), string(input.RawJSON), input.PublishedAt).Scan(&versionID)
	if err != nil {
		return 0, fmt.Errorf("写入 MCP 版本: %w", err)
	}
	if _, err := transaction.Exec(ctx, `UPDATE mcp_server SET latest_version_id = $2 WHERE id = $1`, serverID, versionID); err != nil {
		return 0, fmt.Errorf("回填最新版本: %w", err)
	}

	// 检索文档只收录规范化服务名，不收录带 io.github.* 前缀的完整 name，
	// 否则发布者所在平台会变成人人共享的检索词。
	content := strings.Join([]string{DisplayTitle(input.Document), input.Document.Description,
		input.Derived.ServerName, strings.Join(input.Labels, " ")}, " ")
	if _, err := transaction.Exec(ctx, `INSERT INTO mcp_server_search_document (server_id, content, tsv, updated_at)
		VALUES ($1, $2, to_tsvector('simple', $2), CURRENT_TIMESTAMP)
		ON CONFLICT (server_id) DO UPDATE SET content = EXCLUDED.content, tsv = EXCLUDED.tsv, updated_at = CURRENT_TIMESTAMP`,
		serverID, content); err != nil {
		return 0, fmt.Errorf("写入检索文档: %w", err)
	}

	if len(input.Tools) > 0 {
		if _, err := transaction.Exec(ctx, `DELETE FROM mcp_server_tool WHERE version_id = $1`, versionID); err != nil {
			return 0, fmt.Errorf("清理工具清单: %w", err)
		}
		for index, tool := range input.Tools {
			source := tool.ProbeSource
			if source == "" {
				source = "MANUAL"
			}
			if _, err := transaction.Exec(ctx, `INSERT INTO mcp_server_tool (server_id, version_id, tool_name, description, probe_source, sort_order)
				VALUES ($1,$2,$3,$4,$5,$6)`, serverID, versionID, tool.Name, tool.Description, source, index); err != nil {
				return 0, fmt.Errorf("写入工具 %s: %w", tool.Name, err)
			}
		}
		if _, err := transaction.Exec(ctx, `UPDATE mcp_server SET tool_count = $2 WHERE id = $1`, serverID, len(input.Tools)); err != nil {
			return 0, fmt.Errorf("更新工具数: %w", err)
		}
	}

	if err := transaction.Commit(ctx); err != nil {
		return 0, fmt.Errorf("提交目录写入: %w", err)
	}
	return serverID, nil
}

// SetCuration 更新策展状态。
func (r *Repository) SetCuration(ctx context.Context, name, status string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE mcp_server SET curation_status = $2, updated_at = CURRENT_TIMESTAMP WHERE name = $1`, name, status)
	if err != nil {
		return fmt.Errorf("更新策展状态: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// StartSyncRun 记录一次同步的开始。
func (r *Repository) StartSyncRun(ctx context.Context, sourceSlug string) (int64, error) {
	var runID int64
	err := r.pool.QueryRow(ctx, `INSERT INTO mcp_sync_run (source_id, status)
		SELECT id, 'RUNNING' FROM mcp_source WHERE slug = $1 RETURNING id`, sourceSlug).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("记录同步开始: %w", err)
	}
	return runID, nil
}

// FinishSyncRun 记录一次同步的结束。
func (r *Repository) FinishSyncRun(ctx context.Context, runID int64, status string, fetched, skipped int, cursor, syncError string) error {
	if _, err := r.pool.Exec(ctx, `UPDATE mcp_sync_run
		SET finished_at = CURRENT_TIMESTAMP, status = $2, fetched_count = $3, skipped_count = $4, cursor = $5, error = $6
		WHERE id = $1`, runID, status, fetched, skipped, truncate(cursor, 512), truncate(syncError, 1024)); err != nil {
		return fmt.Errorf("记录同步结束: %w", err)
	}
	if status == "OK" || status == "PARTIAL" {
		if _, err := r.pool.Exec(ctx, `UPDATE mcp_source SET last_synced_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
			WHERE id = (SELECT source_id FROM mcp_sync_run WHERE id = $1)`, runID); err != nil {
			return fmt.Errorf("更新来源同步时间: %w", err)
		}
	}
	return nil
}

func (r *Repository) tools(ctx context.Context, name string) ([]Tool, error) {
	rows, err := r.pool.Query(ctx, `SELECT t.tool_name, t.description, t.probe_source, t.probed_at::text
		FROM mcp_server_tool t
		JOIN mcp_server s ON s.id = t.server_id
		WHERE s.name = $1 AND t.version_id = s.latest_version_id
		ORDER BY t.sort_order, t.tool_name`, name)
	if err != nil {
		return nil, fmt.Errorf("查询工具清单: %w", err)
	}
	defer rows.Close()
	tools := make([]Tool, 0)
	for rows.Next() {
		var tool Tool
		if err := rows.Scan(&tool.Name, &tool.Description, &tool.ProbeSource, &tool.ProbedAt); err != nil {
			return nil, fmt.Errorf("读取工具清单: %w", err)
		}
		tools = append(tools, tool)
	}
	return tools, rows.Err()
}

func scanSummary(rows pgx.Rows) (Summary, error) {
	var item Summary
	if err := rows.Scan(&item.Name, &item.ServerName, &item.Title, &item.Summary, &item.Labels, &item.Transport,
		&item.CredentialPlacement, &item.CredentialModeHint, &item.AuthHint, &item.SecretCount, &item.RequiresSecret,
		&item.ToolCount, &item.Hostable, &item.HostableReason, &item.LatestVersion, &item.Curation,
		&item.RepositoryURL, &item.WebsiteURL, &item.UpdatedAt, &item.Source); err != nil {
		return Summary{}, fmt.Errorf("读取目录条目: %w", err)
	}
	if item.Labels == nil {
		item.Labels = []string{}
	}
	return item, nil
}

func repositoryURL(doc ServerJSON) string {
	if doc.Repository == nil {
		return ""
	}
	return doc.Repository.URL
}

func versionValue(version string) string {
	if strings.TrimSpace(version) == "" {
		return "0.0.0"
	}
	return version
}

func defaultStringSlice(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func defaultURLVariables(values []URLVariable) []URLVariable {
	if values == nil {
		return []URLVariable{}
	}
	return values
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

// EnsureSource 确保指定 slug 的数据源存在，不存在则创建。
func (r *Repository) EnsureSource(ctx context.Context, slug, name, baseURL, kind string) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO mcp_source (slug, name, base_url, kind) VALUES ($1, $2, $3, $4)
		ON CONFLICT (slug) DO NOTHING`, slug, name, baseURL, kind)
	if err != nil {
		return fmt.Errorf("确保数据源 %s: %w", slug, err)
	}
	return nil
}
