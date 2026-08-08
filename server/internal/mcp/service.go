package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	defaultPageSize = 20
	maxPageSize     = 100
)

// Service 编排 MCP 目录的检索、同步与安装配置编译。
type Service struct {
	repository *Repository
	registry   *RegistryClient
}

// NewService 创建目录服务。
func NewService(repository *Repository, registry *RegistryClient) *Service {
	if registry == nil {
		registry = NewRegistryClient(DefaultRegistryBaseURL)
	}
	return &Service{repository: repository, registry: registry}
}

// Search 检索目录。
//
// @param ctx 请求上下文
// @param query 检索条件；size 超过 100 会被截断到 100
// @return 分页结果
func (s *Service) Search(ctx context.Context, query SearchQuery) (Page, error) {
	query.Query = strings.TrimSpace(query.Query)
	query.Label = strings.TrimSpace(query.Label)
	query.Hostable = strings.TrimSpace(query.Hostable)
	query.Transport = strings.TrimSpace(query.Transport)
	if query.Page < 0 {
		query.Page = 0
	}
	if query.Size <= 0 {
		query.Size = defaultPageSize
	}
	if query.Size > maxPageSize {
		query.Size = maxPageSize
	}
	if query.Hostable != "" && query.Hostable != HostableYes && query.Hostable != HostableNeedsInput && query.Hostable != HostableDesktopOnly {
		return Page{}, ErrInvalid
	}
	return s.repository.Search(ctx, query)
}

// Detail 返回单个 MCP 的目录详情。
func (s *Service) Detail(ctx context.Context, name string) (Detail, error) {
	if strings.TrimSpace(name) == "" {
		return Detail{}, ErrInvalid
	}
	return s.repository.Detail(ctx, name)
}

// Versions 返回某个 MCP 的版本列表。
func (s *Service) Versions(ctx context.Context, name string) ([]VersionRef, error) {
	if strings.TrimSpace(name) == "" {
		return nil, ErrInvalid
	}
	versions, err := s.repository.Versions(ctx, name)
	if err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, ErrNotFound
	}
	return versions, nil
}

// Labels 返回目录分类及条目数。
func (s *Service) Labels(ctx context.Context, approvedOnly bool) (map[string]int, error) {
	return s.repository.Labels(ctx, approvedOnly)
}

// InstallConfig 编译指定 MCP 的安装配置。
//
// @param ctx 请求上下文
// @param name registry 完整名称
// @param version 版本号，留空取最新
// @param client 目标客户端：claude-code / opencode / mcphub / jugglework-connection
// @param variant remote 或 local，留空自动选择
// @return 编译产物
func (s *Service) InstallConfig(ctx context.Context, name, version, client, variant string) (InstallConfig, error) {
	raw, resolvedVersion, err := s.repository.ServerDocument(ctx, name, version)
	if err != nil {
		return InstallConfig{}, err
	}
	var document ServerJSON
	if err := json.Unmarshal(raw, &document); err != nil {
		return InstallConfig{}, fmt.Errorf("解析 server.json: %w", err)
	}
	if document.Version == "" {
		document.Version = resolvedVersion
	}
	config, err := CompileInstallConfig(document, Derive(document), client, variant)
	if err != nil {
		return InstallConfig{}, err
	}
	return config, nil
}

// SetCuration 更新策展状态。
func (s *Service) SetCuration(ctx context.Context, name, status string) error {
	switch status {
	case CurationPending, CurationApproved, CurationRejected, CurationDelisted:
	default:
		return ErrInvalid
	}
	return s.repository.SetCuration(ctx, name, status)
}

// SyncNames 按名称清单从上游 registry 同步。
//
// TIPS：单条失败只计入 skipped 并继续，最终以 PARTIAL 收尾。
// 选品清单里混进一个已下架的名字，不应该让整批同步前功尽弃。
//
// @param ctx 请求上下文
// @param names registry 完整名称清单
// @param curation 写入时的策展状态，留空为 PENDING
// @return 同步结果，含成功名称与失败计数
func (s *Service) SyncNames(ctx context.Context, names []string, curation string) (SyncResult, error) {
	if len(names) == 0 {
		return SyncResult{}, ErrInvalid
	}
	runID, err := s.repository.StartSyncRun(ctx, "official")
	if err != nil {
		return SyncResult{}, err
	}
	result := SyncResult{RunID: runID, Source: "official", Names: make([]string, 0, len(names))}
	failures := make([]string, 0)

	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			continue
		}
		entry, fetchErr := s.registry.FetchLatest(ctx, trimmed)
		if fetchErr != nil {
			result.SkippedCount++
			failures = append(failures, trimmed+": "+fetchErr.Error())
			continue
		}
		if _, upsertErr := s.persist(ctx, "official", entry, curation); upsertErr != nil {
			result.SkippedCount++
			failures = append(failures, trimmed+": "+upsertErr.Error())
			continue
		}
		result.FetchedCount++
		result.Names = append(result.Names, entry.Document.Name)
	}

	result.Status = "OK"
	if result.SkippedCount > 0 {
		result.Status = "PARTIAL"
		result.Error = strings.Join(failures, "; ")
	}
	if result.FetchedCount == 0 {
		result.Status = "FAILED"
	}
	if err := s.repository.FinishSyncRun(ctx, runID, result.Status, result.FetchedCount, result.SkippedCount, "", result.Error); err != nil {
		return result, err
	}
	return result, nil
}

// SyncLatest 从上游分页拉取最新版本条目。
//
// @param ctx 请求上下文
// @param limit 最多同步多少条，0 表示使用单页上限
// @param curation 写入时的策展状态
// @return 同步结果
func (s *Service) SyncLatest(ctx context.Context, limit int, curation string) (SyncResult, error) {
	if limit <= 0 {
		limit = registryMaxPageSize
	}
	runID, err := s.repository.StartSyncRun(ctx, "official")
	if err != nil {
		return SyncResult{}, err
	}
	result := SyncResult{RunID: runID, Source: "official", Names: make([]string, 0, limit)}
	cursor := ""
	var syncError string

	for result.FetchedCount < limit {
		pageSize := limit - result.FetchedCount
		entries, nextCursor, listErr := s.registry.ListLatest(ctx, cursor, pageSize)
		if listErr != nil {
			syncError = listErr.Error()
			break
		}
		if len(entries) == 0 {
			break
		}
		for _, entry := range entries {
			if result.FetchedCount >= limit {
				break
			}
			if _, upsertErr := s.persist(ctx, "official", entry, curation); upsertErr != nil {
				result.SkippedCount++
				continue
			}
			result.FetchedCount++
			result.Names = append(result.Names, entry.Document.Name)
		}
		if nextCursor == "" {
			break
		}
		cursor = nextCursor
	}

	result.Status = "OK"
	if syncError != "" || result.SkippedCount > 0 {
		result.Status = "PARTIAL"
		result.Error = syncError
	}
	if result.FetchedCount == 0 {
		result.Status = "FAILED"
	}
	if err := s.repository.FinishSyncRun(ctx, runID, result.Status, result.FetchedCount, result.SkippedCount, cursor, result.Error); err != nil {
		return result, err
	}
	return result, nil
}

// ImportManual 手工录入一条不在官方 registry 中的 MCP。
//
// TIPS：高德地图这类国内服务不在官方 registry 里，但组织确实要用。
// 手工录入走同一套派生与检索逻辑，只在来源上区分，避免出现第二套字段口径。
//
// @param ctx 请求上下文
// @param raw 符合 server.json 结构的原始文档
// @param tools 可选的工具清单，来源标记为 MANUAL
// @param curation 策展状态
// @return 写入后的服务器名称
func (s *Service) ImportManual(ctx context.Context, raw []byte, tools []Tool, curation string) (string, error) {
	return s.ImportWithSource(ctx, "manual", raw, tools, curation)
}

// ImportWithSource 从指定数据源录入一条 MCP。
//
// TIPS：与 ImportManual 逻辑完全一致，仅多一个 sourceSlug 参数，
// 用于区分数据来源（如 smithery、manual），避免所有导入都挂在 manual 下。
//
// @param ctx 请求上下文
// @param sourceSlug 数据源 slug，必须已在 mcp_source 表中存在
// @param raw 符合 server.json 结构的原始文档
// @param tools 可选的工具清单
// @param curation 策展状态
// @return 写入后的服务器名称
func (s *Service) ImportWithSource(ctx context.Context, sourceSlug string, raw []byte, tools []Tool, curation string) (string, error) {
	var document ServerJSON
	if err := json.Unmarshal(raw, &document); err != nil {
		return "", ErrInvalid
	}
	if strings.TrimSpace(document.Name) == "" {
		return "", ErrInvalid
	}
	entry := RegistryEntry{Document: document, Raw: raw, Status: "active", IsLatest: true}
	if _, err := s.persistWithTools(ctx, sourceSlug, entry, curation, tools); err != nil {
		return "", err
	}
	return document.Name, nil
}

// EnsureSource 确保指定 slug 的数据源存在，不存在则创建。
//
// @param ctx 请求上下文
// @param slug 数据源唯一标识
// @param name 显示名称
// @param baseURL 上游基址
// @param kind 来源类型：REGISTRY / MANUAL / IMPORT
func (s *Service) EnsureSource(ctx context.Context, slug, name, baseURL, kind string) error {
	return s.repository.EnsureSource(ctx, slug, name, baseURL, kind)
}

func (s *Service) persist(ctx context.Context, source string, entry RegistryEntry, curation string) (int64, error) {
	return s.persistWithTools(ctx, source, entry, curation, nil)
}

func (s *Service) persistWithTools(ctx context.Context, source string, entry RegistryEntry, curation string, tools []Tool) (int64, error) {
	derived := Derive(entry.Document)
	labels := ClassifyLabels(entry.Document.Name, entry.Document.Title, entry.Document.Description)
	var publishedAt *string
	if strings.TrimSpace(entry.Updated) != "" {
		value := entry.Updated
		publishedAt = &value
	}
	return s.repository.Upsert(ctx, UpsertInput{
		SourceSlug:     source,
		Document:       entry.Document,
		Derived:        derived,
		RawJSON:        entry.Raw,
		Labels:         labels,
		PublishedAt:    publishedAt,
		UpstreamStatus: entry.Status,
		Curation:       curation,
		Tools:          tools,
	})
}

// IsNotFound 判断错误是否为目录未命中。
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

// IsInvalid 判断错误是否为参数非法。
func IsInvalid(err error) bool { return errors.Is(err, ErrInvalid) }
