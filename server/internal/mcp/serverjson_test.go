package mcp

import (
	"encoding/json"
	"testing"
)

func mustParse(t *testing.T, raw string) ServerJSON {
	t.Helper()
	var document ServerJSON
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		t.Fatalf("解析 server.json 失败: %v", err)
	}
	return document
}

func TestDeriveAmapQuerySecret(t *testing.T) {
	document, _, err := AmapSeedDocument()
	if err != nil {
		t.Fatalf("读取高德种子失败: %v", err)
	}
	derived := Derive(document)

	if derived.Hostable != HostableYes {
		t.Fatalf("hostable = %q, 期望 %q（原因 %q）", derived.Hostable, HostableYes, derived.HostableReason)
	}
	if derived.CredentialPlacement != PlacementQuery || derived.AuthKind != AuthAPIKeyQuery {
		t.Fatalf("凭据放置 = %q/%q, 期望 query/APIKEY_QUERY", derived.CredentialPlacement, derived.AuthKind)
	}
	if derived.ServerName != "amap-maps" {
		t.Fatalf("serverName = %q, 期望 amap-maps", derived.ServerName)
	}
	if derived.SecretCount != 1 || !derived.RequiresSecret {
		t.Fatalf("密钥数 = %d, requiresSecret = %v, 期望 1/true", derived.SecretCount, derived.RequiresSecret)
	}
	// 端点基址必须已剥离密钥参数，否则 Key 会随 endpointUrl 明文入库并下发全组织。
	if derived.EndpointBase != "https://mcp.amap.com/mcp" {
		t.Fatalf("endpointBase = %q, 期望不含 key 参数", derived.EndpointBase)
	}
	if derived.SecretPlacement == nil || derived.SecretPlacement.In != PlacementQuery || derived.SecretPlacement.Name != "key" {
		t.Fatalf("secretPlacement = %+v, 期望 query/key", derived.SecretPlacement)
	}
	if derived.CredentialModeHint != CredentialModeShared {
		t.Fatalf("credentialModeHint = %q, 期望 shared", derived.CredentialModeHint)
	}
}

func TestDeriveStdioOnlyIsDesktopOnly(t *testing.T) {
	document := mustParse(t, `{
		"name": "io.github.upstash/context7",
		"version": "1.0.0",
		"packages": [{
			"registryType": "npm", "identifier": "@upstash/context7-mcp", "version": "1.0.0",
			"transport": {"type": "stdio"},
			"environmentVariables": [{"name": "CONTEXT7_API_KEY", "isSecret": true, "isRequired": true}]
		}]
	}`)
	derived := Derive(document)

	if derived.Hostable != HostableDesktopOnly || derived.HostableReason != ReasonStdioOnly {
		t.Fatalf("hostable = %q/%q, 期望 desktop_only/STDIO_ONLY", derived.Hostable, derived.HostableReason)
	}
	if derived.SecretCount != 1 {
		t.Fatalf("密钥数 = %d, 期望 1", derived.SecretCount)
	}
}

func TestDeriveLegacySSEOnlyIsDesktopOnly(t *testing.T) {
	document := mustParse(t, `{
		"name": "com.example/legacy", "version": "1.0.0",
		"remotes": [{"type": "sse", "url": "https://mcp.example.com/sse"}]
	}`)
	if derived := Derive(document); derived.Hostable != HostableDesktopOnly || derived.HostableReason != ReasonLegacySSE {
		t.Fatalf("hostable = %q/%q, 期望 desktop_only/LEGACY_SSE", derived.Hostable, derived.HostableReason)
	}
}

func TestDeriveTenantVariableNeedsInput(t *testing.T) {
	document := mustParse(t, `{
		"name": "com.brightsec/mcp", "version": "1.0.0",
		"remotes": [{
			"type": "streamable-http",
			"url": "https://{instance}.brightsec.com/mcp",
			"headers": [{"name": "Authorization", "isSecret": true, "isRequired": true}],
			"variables": {"instance": {"description": "实例名", "isRequired": true, "default": "app"}}
		}]
	}`)
	derived := Derive(document)

	if derived.Hostable != HostableNeedsInput || derived.HostableReason != ReasonURLVariable {
		t.Fatalf("hostable = %q/%q, 期望 needs_input/URL_VARIABLE", derived.Hostable, derived.HostableReason)
	}
	if len(derived.URLVariables) != 1 || derived.URLVariables[0].Name != "instance" {
		t.Fatalf("urlVariables = %+v, 期望仅 instance", derived.URLVariables)
	}
	if derived.CredentialPlacement != PlacementHeader || derived.AuthKind != AuthBearer {
		t.Fatalf("凭据放置 = %q/%q, 期望 header/BEARER", derived.CredentialPlacement, derived.AuthKind)
	}
}

func TestDeriveCustomSecretHeader(t *testing.T) {
	document := mustParse(t, `{
		"name": "ai.reka/mcp", "version": "0.1.10",
		"remotes": [{
			"type": "streamable-http", "url": "https://mcp.reka.ai/mcp",
			"headers": [{"name": "X-Reka-API-Key", "isSecret": true, "isRequired": true, "description": "Reka API key"}]
		}]
	}`)
	derived := Derive(document)

	if derived.AuthKind != AuthAPIKeyHead {
		t.Fatalf("authKind = %q, 期望 APIKEY_HEADER", derived.AuthKind)
	}
	if derived.SecretPlacement == nil || derived.SecretPlacement.Name != "X-Reka-API-Key" {
		t.Fatalf("secretPlacement = %+v, 期望头名 X-Reka-API-Key", derived.SecretPlacement)
	}
	if derived.Hostable != HostableYes {
		t.Fatalf("hostable = %q, 期望 yes", derived.Hostable)
	}
}

func TestDeriveMultiSecretIsDesktopOnly(t *testing.T) {
	document := mustParse(t, `{
		"name": "com.example/multi", "version": "1.0.0",
		"remotes": [{
			"type": "streamable-http", "url": "https://mcp.example.com/mcp",
			"headers": [
				{"name": "X-API-Key", "isSecret": true},
				{"name": "X-Ado-Pat", "isSecret": true}
			]
		}]
	}`)
	if derived := Derive(document); derived.Hostable != HostableDesktopOnly || derived.HostableReason != ReasonMultiSecret {
		t.Fatalf("hostable = %q/%q, 期望 desktop_only/MULTI_SECRET", derived.Hostable, derived.HostableReason)
	}
}

// TestDeriveSecretInsideRuntimeArgument 覆盖 GitHub MCP 的形态：
// 密钥既不在 environmentVariables 也不在 headers，而在 runtimeArguments 的模板变量里。
func TestDeriveSecretInsideRuntimeArgument(t *testing.T) {
	document := mustParse(t, `{
		"name": "io.github.github/github-mcp-server", "version": "1.8.0",
		"packages": [{
			"registryType": "oci", "identifier": "ghcr.io/github/github-mcp-server:1.8.0",
			"transport": {"type": "stdio"},
			"runtimeArguments": [
				{"type": "named", "name": "-e", "value": "GITHUB_PERSONAL_ACCESS_TOKEN={token}",
				 "variables": {"token": {"format": "string", "isSecret": true, "isRequired": true}}}
			]
		}]
	}`)
	derived := Derive(document)

	if !derived.RequiresSecret || derived.SecretCount != 1 {
		t.Fatalf("requiresSecret = %v, secretCount = %d, 期望 true/1", derived.RequiresSecret, derived.SecretCount)
	}
	if derived.ServerName != "github-mcp-server" {
		t.Fatalf("serverName = %q, 期望 github-mcp-server", derived.ServerName)
	}
	if derived.CredentialModeHint != CredentialModePerMember {
		t.Fatalf("credentialModeHint = %q, 期望 per_member", derived.CredentialModeHint)
	}
}

func TestDeriveNoTransport(t *testing.T) {
	document := mustParse(t, `{"name": "com.example/empty", "version": "1.0.0"}`)
	if derived := Derive(document); derived.Hostable != HostableDesktopOnly || derived.HostableReason != ReasonNoTransport {
		t.Fatalf("hostable = %q/%q, 期望 desktop_only/NO_TRANSPORT", derived.Hostable, derived.HostableReason)
	}
}

func TestNormalizeServerName(t *testing.T) {
	cases := map[string]string{
		"com.amap/amap-maps":                 "amap-maps",
		"io.github.github/github-mcp-server": "github-mcp-server",
		"com.notion/mcp":                     "mcp",
		"weird name!!":                       "weird-name",
		"":                                   "",
	}
	for input, expected := range cases {
		if actual := NormalizeServerName(input); actual != expected {
			t.Fatalf("NormalizeServerName(%q) = %q, 期望 %q", input, actual, expected)
		}
	}
}

// TestCredentialModeHintIgnoresRegistryNamespace 锁住一个真实踩过的坑：
// registry 的 io.github.<owner> 前缀只表示发布平台，不能参与凭据归属判定。
func TestCredentialModeHintIgnoresRegistryNamespace(t *testing.T) {
	cases := []struct {
		name     string
		title    string
		endpoint string
		expected string
	}{
		{"io.github.firecrawl/firecrawl-mcp-server", "Firecrawl", "", CredentialModeShared},
		{"io.github.microsoft/playwright-mcp", "", "", CredentialModeShared},
		{"io.github.upstash/context7", "Context7", "", CredentialModeShared},
		{"com.stripe/mcp", "", "https://mcp.stripe.com/", CredentialModeShared},
		{"io.github.github/github-mcp-server", "GitHub", "", CredentialModePerMember},
		{"io.github.getsentry/sentry-mcp", "", "", CredentialModePerMember},
		{"com.notion/mcp", "", "https://mcp.notion.com/mcp", CredentialModePerMember},
		{"com.figma.mcp/mcp", "Figma MCP Server", "", CredentialModePerMember},
	}
	for _, testCase := range cases {
		actual := credentialModeHint(testCase.name, testCase.title, testCase.endpoint, AuthNone)
		if actual != testCase.expected {
			t.Fatalf("credentialModeHint(%q) = %q, 期望 %q", testCase.name, actual, testCase.expected)
		}
	}
}

func TestDisplayTitleFallsBackToNameSegment(t *testing.T) {
	cases := map[string]string{
		`{"name":"io.github.microsoft/playwright-mcp","title":""}`: "playwright-mcp",
		`{"name":"com.notion/mcp","title":""}`:                     "Notion",
		`{"name":"com.stripe/mcp","title":""}`:                     "Stripe",
		`{"name":"com.figma.mcp/mcp","title":""}`:                  "Figma",
		`{"name":"com.amap/amap-maps","title":"高德地图"}`:             "高德地图",
	}
	for raw, expected := range cases {
		if actual := DisplayTitle(mustParse(t, raw)); actual != expected {
			t.Fatalf("DisplayTitle(%s) = %q, 期望 %q", raw, actual, expected)
		}
	}
}

func TestClassifyLabels(t *testing.T) {
	labels := ClassifyLabels("com.amap/amap-maps", "高德地图", "地理编码、路径规划、POI 搜索、天气查询")
	if len(labels) == 0 || labels[0] != "maps-location" {
		t.Fatalf("labels = %v, 期望包含 maps-location", labels)
	}
	if empty := ClassifyLabels("", "", ""); len(empty) != 0 {
		t.Fatalf("空输入 labels = %v, 期望空", empty)
	}
}
