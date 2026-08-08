package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"
)

// CommonServerNames 是首批入库的常用 MCP 名称清单，全部来自官方 registry。
//
// TIPS：全部使用官方或厂商第一方条目。registry 的 search 是子串匹配，
// 同一个产品名下往往有大量第三方分叉，选品必须用精确名称而非搜索结果排序。
var CommonServerNames = []string{
	"io.github.github/github-mcp-server",
	"com.notion/mcp",
	"app.linear/linear",
	"com.stripe/mcp",
	"com.figma.mcp/mcp",
	"io.github.getsentry/sentry-mcp",
	"io.github.upstash/context7",
	"io.github.firecrawl/firecrawl-mcp-server",
	"io.github.microsoft/playwright-mcp",
}

//go:embed seed/amap.json
var amapServerJSON []byte

// amapTools 是高德地图 MCP 的工具清单。
// 官方 server.json 不含工具信息，手工录入的条目由运营补齐。
var amapTools = []Tool{
	{Name: "maps_geo", Description: "地址转经纬度坐标", ProbeSource: "MANUAL"},
	{Name: "maps_regeocode", Description: "经纬度坐标转地址", ProbeSource: "MANUAL"},
	{Name: "maps_ip_location", Description: "IP 定位", ProbeSource: "MANUAL"},
	{Name: "maps_weather", Description: "按城市查询天气", ProbeSource: "MANUAL"},
	{Name: "maps_search_detail", Description: "查询 POI 详情", ProbeSource: "MANUAL"},
	{Name: "maps_bicycling", Description: "骑行路径规划", ProbeSource: "MANUAL"},
	{Name: "maps_direction_walking", Description: "步行路径规划", ProbeSource: "MANUAL"},
	{Name: "maps_direction_driving", Description: "驾车路径规划", ProbeSource: "MANUAL"},
	{Name: "maps_direction_transit_integrated", Description: "公交路径规划", ProbeSource: "MANUAL"},
	{Name: "maps_distance", Description: "距离测量", ProbeSource: "MANUAL"},
	{Name: "maps_text_search", Description: "关键词搜索 POI", ProbeSource: "MANUAL"},
	{Name: "maps_around_search", Description: "周边搜索 POI", ProbeSource: "MANUAL"},
}

// SeedResult 描述一次种子导入的结果。
type SeedResult struct {
	Registry SyncResult `json:"registry"`
	Manual   []string   `json:"manual"`
	Total    int        `json:"total"`
}

// SeedCommon 导入首批常用 MCP：registry 精确同步 + 手工条目。
//
// @param ctx 请求上下文
// @param curation 写入时的策展状态，留空为 APPROVED
// @return 种子导入结果
func (s *Service) SeedCommon(ctx context.Context, curation string) (SeedResult, error) {
	if strings.TrimSpace(curation) == "" {
		curation = CurationApproved
	}
	result := SeedResult{Manual: make([]string, 0, 1)}

	syncResult, err := s.SyncNames(ctx, CommonServerNames, curation)
	if err != nil {
		return result, err
	}
	result.Registry = syncResult

	name, err := s.ImportManual(ctx, amapServerJSON, amapTools, curation)
	if err != nil {
		return result, err
	}
	result.Manual = append(result.Manual, name)
	result.Total = syncResult.FetchedCount + len(result.Manual)
	return result, nil
}

// AmapSeedDocument 暴露高德条目的原始文档，供测试与离线校验使用。
func AmapSeedDocument() (ServerJSON, []byte, error) {
	var document ServerJSON
	if err := json.Unmarshal(amapServerJSON, &document); err != nil {
		return ServerJSON{}, nil, err
	}
	return document, amapServerJSON, nil
}
