package main

import (
	"encoding/json"
	"strings"

	"github.com/juggle/skillhub/server/internal/mcp"
)

// secretKeywords 列出出现在 configSchema 字段名/描述中即判定为密钥的关键字。
var secretKeywords = []string{
	"key", "token", "secret", "password", "apikey", "api_key", "credential", "auth",
}

// buildServerJSON 将 Smithery 条目转换为 SkillHub 的 ServerJSON 结构。
//
// TIPS：Smithery 的 connections[].configSchema 描述了用户需要提供的配置项。
// 其中名称或描述命中密钥关键字的字段，会被映射为 server.json 的 secret header，
// 让 Derive 能正确识别 auth_kind=APIKEY_HEADER 和 requires_secret=true。
//
// Smithery 的 deploymentUrl 对应 streamable-http remote 端点；
// 没有 deploymentUrl 的条目仍然入库，Derive 会自动标记为 desktop_only。
func buildServerJSON(s smitheryServer) (mcp.ServerJSON, []byte) {
	doc := mcp.ServerJSON{
		Name:        s.QualifiedName,
		Title:       s.DisplayName,
		Description: s.Description,
		Version:     "1.0.0",
		WebsiteURL:  s.Homepage,
	}

	url := strings.TrimSpace(s.DeploymentURL)
	if url != "" {
		remote := mcp.Remote{
			Type: mcp.TransportStreamableHTTP,
			URL:  url,
		}
		// 从 configSchema 中提取密钥类字段，构造为 secret header
		remote.Headers = extractSecretHeaders(s.Connections)
		doc.Remotes = []mcp.Remote{remote}
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		return doc, []byte("{}")
	}
	return doc, raw
}

// extractSecretHeaders 从 Smithery connections 的 configSchema 中提取密钥类字段，
// 转换为 server.json 的 KeyValueInput（header 形态）。
//
// TIPS：Smithery 的 configSchema.properties 里名称含 key/token/secret 的字段
// 是用户需要提供的 API 密钥。将其映射为 header 声明后，
// Derive 会自动判定 auth_kind、credential_placement 和 requires_secret。
// 只取第一个密钥字段，因为 Derive 对 secretCount > 1 的条目标记为 desktop_only。
func extractSecretHeaders(connections []smitheryConnection) []mcp.KeyValueInput {
	if len(connections) == 0 {
		return nil
	}
	schema := connections[0].ConfigSchema
	if schema == nil {
		return nil
	}
	props := schema["properties"]
	if props == nil {
		return nil
	}
	propMap, ok := props.(map[string]any)
	if !ok {
		return nil
	}

	requiredFields := map[string]bool{}
	if reqList, ok := schema["required"].([]any); ok {
		for _, r := range reqList {
			if name, ok := r.(string); ok {
				requiredFields[name] = true
			}
		}
	}

	headers := make([]mcp.KeyValueInput, 0)
	for propName, propVal := range propMap {
		propMap, ok := propVal.(map[string]any)
		if !ok {
			continue
		}
		combined := strings.ToLower(propName + " " + getString(propMap, "title") + " " + getString(propMap, "description"))
		if !containsAny(combined, secretKeywords) {
			continue
		}
		// 只取第一个密钥字段，避免 secretCount > 1 被判 desktop_only
		if len(headers) >= 1 {
			continue
		}
		headerName := headerNameFromField(propName)
		headers = append(headers, mcp.KeyValueInput{
			Name:        headerName,
			Description: getString(propMap, "description"),
			IsRequired:  requiredFields[propName],
			IsSecret:    true,
			Placeholder: getString(propMap, "title"),
		})
	}
	return headers
}

// headerNameFromField 把 configSchema 的字段名转换为 HTTP header 名。
func headerNameFromField(field string) string {
	// 常见模式：Authorization / X-API-Key
	lower := strings.ToLower(field)
	switch {
	case strings.Contains(lower, "authorization") || strings.Contains(lower, "bearer"):
		return "Authorization"
	default:
		// 转为 X-Field-Name 格式
		normalized := strings.ReplaceAll(field, "_", "-")
		normalized = strings.ReplaceAll(normalized, " ", "-")
		return "X-" + normalized
	}
}

// overrideOAuth 对 identity-scoped 的免密钥 MCP 覆盖 auth_kind 为 OAUTH。
//
// TIPS：Derive 无法从 server.json 推导出 OAuth--官方注释明确说
// "OAUTH 仅由探针或平台规则得出"。Smithery 托管的 Gmail/Slack 等
// identity-scoped 服务，其 configSchema 为空但实际需要用户 OAuth 授权，
// 这里按平台规则补标。
func overrideOAuth(derived *mcp.Derived, doc mcp.ServerJSON) {
	// 已有鉴权判定的不覆盖
	if derived.AuthKind != mcp.AuthNone {
		return
	}
	// 没有密钥 header 的才考虑 OAuth
	if derived.SecretCount > 0 {
		return
	}
	if isIdentityScoped(doc.Name, doc.Title) {
		derived.AuthKind = mcp.AuthOAuth
		derived.CredentialModeHint = mcp.CredentialModePerMember
	}
}

// isIdentityScoped 判断名称是否命中 identity-scoped 关键字。
// 逻辑与 serverjson.go 的 credentialModeHint 保持一致。
func isIdentityScoped(name, title string) bool {
	// 只取 name 的最后一段，避免 io.github.* 误判
	lastName := name
	if idx := strings.LastIndex(lastName, "/"); idx >= 0 {
		lastName = lastName[idx+1:]
	}
	haystack := strings.ToLower(lastName + " " + title)
	keywords := []string{
		"github", "gitlab", "bitbucket", "notion", "linear", "sentry", "slack",
		"atlassian", "jira", "confluence", "asana", "figma", "google", "gmail",
		"microsoft", "outlook", "onedrive", "dropbox", "salesforce", "hubspot",
		"zoom", "discord", "todoist", "trello", "monday", "clickup", "airtable",
		"intercom", "zendesk", "canva", "miro", "twitter",
	}
	for _, kw := range keywords {
		if strings.Contains(haystack, kw) {
			return true
		}
	}
	return false
}

// buildTools 将 Smithery 工具列表转换为 SkillHub 的 Tool 结构。
//
// TIPS：Smithery 的工具清单来自 registry 详情接口的 tools 数组，
// probeSource 标记为 IMPORT 以区分于 PROBE（探针发现）和 MANUAL（手工录入）。
func buildTools(tools []smitheryTool) []mcp.Tool {
	result := make([]mcp.Tool, 0, len(tools))
	for _, t := range tools {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			continue
		}
		result = append(result, mcp.Tool{
			Name:        name,
			Description: t.Description,
			ProbeSource: "IMPORT",
		})
	}
	return result
}

// getString 从 map 中安全取字符串。
func getString(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

// containsAny 判断字符串是否包含列表中任意一个关键字。
func containsAny(s string, keywords []string) bool {
	for _, kw := range keywords {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}
