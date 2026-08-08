package mcp

import "strings"

// CatalogLabels 是目录使用的分类集合，沿用 MCP 生态既有的分类命名以便日后互通。
var CatalogLabels = []string{
	"dev-tools",
	"databases",
	"web-services",
	"knowledge-base",
	"productivity",
	"finance",
	"media-creation",
	"analytics",
	"messaging",
	"system-tools",
	"ai-systems",
	"security",
	"maps-location",
}

// labelKeywords 把分类映射到判定关键字。
//
// TIPS：官方 registry 不提供任何分类字段，而选品时「按用途筛」是第一需求。
// 这里用标题与描述的关键字做自动归类，结果仅作检索辅助，不作权威分类；
// 未命中任何关键字的条目不带分类，不会被硬塞进某一类造成误导。
var labelKeywords = map[string][]string{
	"dev-tools":      {"github", "gitlab", "bitbucket", "git ", "repository", "code", "ci/cd", "pipeline", "deploy", "debug", "lint", "compiler", "sdk", "devops", "kubernetes", "docker", "terraform"},
	"databases":      {"database", "postgres", "mysql", "sqlite", "mongodb", "redis", "clickhouse", "snowflake", "bigquery", "sql", "duckdb", "elasticsearch", "vector store"},
	"web-services":   {"api", "http", "rest", "webhook", "scrape", "crawl", "browser", "web search", "website", "url"},
	"knowledge-base": {"documentation", "docs", "wiki", "knowledge", "notion", "confluence", "obsidian", "note", "memory", "rag"},
	"productivity":   {"calendar", "task", "todo", "project management", "jira", "asana", "trello", "linear", "workflow", "reminder", "schedule"},
	"finance":        {"payment", "invoice", "stripe", "accounting", "billing", "trading", "stock", "crypto", "market data", "financial", "bank"},
	"media-creation": {"image", "video", "audio", "design", "figma", "render", "photo", "music", "speech", "canvas"},
	"analytics":      {"analytics", "metrics", "dashboard", "telemetry", "tracking", "report", "insight", "observability", "monitoring"},
	"messaging":      {"slack", "discord", "telegram", "email", "mail", "sms", "chat", "message", "notification", "whatsapp"},
	"system-tools":   {"filesystem", "file system", "shell", "terminal", "process", "local file", "directory", "command line"},
	"ai-systems":     {"llm", "model", "agent", "embedding", "inference", "prompt", "openai", "anthropic", "machine learning"},
	"security":       {"security", "vulnerability", "scan", "audit", "secret", "compliance", "penetration", "threat", "malware"},
	"maps-location":  {"map", "geocod", "location", "route", "navigation", "poi", "weather", "地图", "地理", "导航", "天气"},
}

// ClassifyLabels 依据标题与描述自动归类。
//
// @param texts 参与判定的文本（标题、描述、名称等）
// @return 命中的分类 slug，按 CatalogLabels 顺序稳定输出
func ClassifyLabels(texts ...string) []string {
	haystack := strings.ToLower(strings.Join(texts, " "))
	if strings.TrimSpace(haystack) == "" {
		return []string{}
	}
	matched := make(map[string]struct{})
	for label, keywords := range labelKeywords {
		for _, keyword := range keywords {
			if strings.Contains(haystack, keyword) {
				matched[label] = struct{}{}
				break
			}
		}
	}
	labels := make([]string, 0, len(matched))
	for _, label := range CatalogLabels {
		if _, exists := matched[label]; exists {
			labels = append(labels, label)
		}
	}
	return labels
}
