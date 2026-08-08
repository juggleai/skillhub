package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultRegistryBaseURL 是官方 MCP Registry 的正式版本基址。
const DefaultRegistryBaseURL = "https://registry.modelcontextprotocol.io/v0.1"

const (
	registryMaxPageSize     = 100
	registryResponseMaxSize = 8 << 20
	registryMetaKey         = "io.modelcontextprotocol.registry/official"
)

// RegistryEntry 是 registry 返回的一条记录：server.json 原文加平台元数据。
type RegistryEntry struct {
	Document ServerJSON
	Raw      []byte
	Status   string
	IsLatest bool
	Updated  string
}

// RegistryClient 访问上游 MCP Registry。
type RegistryClient struct {
	BaseURL string
	Client  *http.Client
}

// NewRegistryClient 创建带默认超时的上游客户端。
func NewRegistryClient(baseURL string) *RegistryClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultRegistryBaseURL
	}
	return &RegistryClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Client:  &http.Client{Timeout: 20 * time.Second},
	}
}

type registryEnvelope struct {
	Servers  []json.RawMessage `json:"servers"`
	Metadata struct {
		NextCursor string `json:"nextCursor"`
	} `json:"metadata"`
}

type registryRecord struct {
	Server json.RawMessage            `json:"server"`
	Meta   map[string]json.RawMessage `json:"_meta"`
}

type registryOfficialMeta struct {
	Status    string `json:"status"`
	IsLatest  bool   `json:"isLatest"`
	UpdatedAt string `json:"updatedAt"`
}

// FetchLatest 按精确名称拉取该 MCP 的最新版本。
//
// TIPS：必须走 `/servers/{name}/versions` 精确路径，不能用 `?search=`。
// search 是子串匹配，`io.github.*` 这类前缀会召回大量无关条目，
// 按名字取第一条极易拿错服务器。
//
// @param ctx 请求上下文
// @param name registry 中的完整名称，如 io.github.github/github-mcp-server
// @return 最新版本记录；上游无该名称时返回 ErrNotFound
func (c *RegistryClient) FetchLatest(ctx context.Context, name string) (RegistryEntry, error) {
	entries, err := c.FetchVersions(ctx, name)
	if err != nil {
		return RegistryEntry{}, err
	}
	for _, entry := range entries {
		if entry.IsLatest {
			return entry, nil
		}
	}
	if len(entries) > 0 {
		return entries[len(entries)-1], nil
	}
	return RegistryEntry{}, ErrNotFound
}

// FetchVersions 拉取某个 MCP 的全部已发布版本。
func (c *RegistryClient) FetchVersions(ctx context.Context, name string) ([]RegistryEntry, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, ErrInvalid
	}
	endpoint := c.BaseURL + "/servers/" + url.PathEscape(trimmed) + "/versions"
	envelope, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	return decodeEntries(envelope.Servers), nil
}

// ListLatest 分页拉取 registry 中的最新版本条目。
//
// @param ctx 请求上下文
// @param cursor 上一页返回的游标，首页留空
// @param limit 单页条数，上限 100
// @return 本页条目与下一页游标
func (c *RegistryClient) ListLatest(ctx context.Context, cursor string, limit int) ([]RegistryEntry, string, error) {
	if limit <= 0 || limit > registryMaxPageSize {
		limit = registryMaxPageSize
	}
	query := url.Values{}
	query.Set("version", "latest")
	query.Set("limit", strconv.Itoa(limit))
	if strings.TrimSpace(cursor) != "" {
		query.Set("cursor", cursor)
	}
	envelope, err := c.get(ctx, c.BaseURL+"/servers?"+query.Encode())
	if err != nil {
		return nil, "", err
	}
	return decodeEntries(envelope.Servers), envelope.Metadata.NextCursor, nil
}

func (c *RegistryClient) get(ctx context.Context, endpoint string) (registryEnvelope, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return registryEnvelope{}, fmt.Errorf("构造 registry 请求: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	response, err := c.Client.Do(request)
	if err != nil {
		return registryEnvelope{}, fmt.Errorf("请求 registry: %w", err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode == http.StatusNotFound {
		return registryEnvelope{}, ErrNotFound
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return registryEnvelope{}, fmt.Errorf("registry 返回 HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, registryResponseMaxSize))
	if err != nil {
		return registryEnvelope{}, fmt.Errorf("读取 registry 响应: %w", err)
	}
	var envelope registryEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return registryEnvelope{}, fmt.Errorf("解析 registry 响应: %w", err)
	}
	return envelope, nil
}

// decodeEntries 解析条目，单条解析失败只跳过该条而不中断整页。
//
// TIPS：上游允许字符串里出现未转义控制字符等边缘情况，一条坏数据不应让整次同步失败。
func decodeEntries(records []json.RawMessage) []RegistryEntry {
	entries := make([]RegistryEntry, 0, len(records))
	for _, raw := range records {
		var record registryRecord
		if err := json.Unmarshal(raw, &record); err != nil || len(record.Server) == 0 {
			continue
		}
		var document ServerJSON
		if err := json.Unmarshal(record.Server, &document); err != nil || strings.TrimSpace(document.Name) == "" {
			continue
		}
		entry := RegistryEntry{Document: document, Raw: record.Server}
		if metaRaw, exists := record.Meta[registryMetaKey]; exists {
			var meta registryOfficialMeta
			if err := json.Unmarshal(metaRaw, &meta); err == nil {
				entry.Status, entry.IsLatest, entry.Updated = meta.Status, meta.IsLatest, meta.UpdatedAt
			}
		}
		entries = append(entries, entry)
	}
	return entries
}
