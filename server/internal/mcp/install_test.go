package mcp

import (
	"encoding/json"
	"testing"
)

func compile(t *testing.T, document ServerJSON, client, variant string) map[string]any {
	t.Helper()
	config, err := CompileInstallConfig(document, Derive(document), client, variant)
	if err != nil {
		t.Fatalf("编译 %s/%s 失败: %v", client, variant, err)
	}
	return config.Config
}

func entryOf(t *testing.T, config map[string]any, container, name string) map[string]any {
	t.Helper()
	group, ok := config[container].(map[string]any)
	if !ok {
		t.Fatalf("配置缺少容器键 %q: %v", container, config)
	}
	entry, ok := group[name].(map[string]any)
	if !ok {
		t.Fatalf("配置缺少服务名 %q: %v", name, group)
	}
	return entry
}

func TestCompileAmapRemoteAcrossClients(t *testing.T) {
	document, _, err := AmapSeedDocument()
	if err != nil {
		t.Fatalf("读取高德种子失败: %v", err)
	}

	claude := entryOf(t, compile(t, document, ClientClaudeCode, VariantRemote), "mcpServers", "amap-maps")
	if claude["type"] != "http" {
		t.Fatalf("claude-code type = %v, 期望 http", claude["type"])
	}
	if url, _ := claude["url"].(string); url != "https://mcp.amap.com/mcp?key=<YOUR_AMAP_KEY>" {
		t.Fatalf("claude-code url = %q, 期望占位符形式", url)
	}

	opencode := entryOf(t, compile(t, document, ClientOpenCode, VariantRemote), "mcp", "amap-maps")
	if opencode["type"] != "remote" || opencode["enabled"] != true {
		t.Fatalf("opencode entry = %v, 期望 type=remote/enabled=true", opencode)
	}
}

func TestCompileAmapLocalDialects(t *testing.T) {
	document, _, err := AmapSeedDocument()
	if err != nil {
		t.Fatalf("读取高德种子失败: %v", err)
	}

	claude := entryOf(t, compile(t, document, ClientClaudeCode, VariantLocal), "mcpServers", "amap-maps")
	if claude["command"] != "npx" {
		t.Fatalf("claude-code command = %v, 期望 npx", claude["command"])
	}
	args, _ := claude["args"].([]string)
	if len(args) != 2 || args[0] != "-y" || args[1] != "@amap/amap-maps-mcp-server@0.0.8" {
		t.Fatalf("claude-code args = %v, 期望 [-y @amap/amap-maps-mcp-server@0.0.8]", args)
	}
	env, ok := claude["env"].(map[string]any)
	if !ok || env["AMAP_MAPS_API_KEY"] != "<YOUR_AMAP_MAPS_API_KEY>" {
		t.Fatalf("claude-code env = %v, 期望密钥占位符", claude["env"])
	}

	// opencode 把命令合并成单个数组，且环境变量键名是 environment 而非 env。
	opencode := entryOf(t, compile(t, document, ClientOpenCode, VariantLocal), "mcp", "amap-maps")
	command, _ := opencode["command"].([]string)
	if len(command) != 3 || command[0] != "npx" {
		t.Fatalf("opencode command = %v, 期望合并成单数组", command)
	}
	if _, exists := opencode["env"]; exists {
		t.Fatalf("opencode 不应出现 env 键: %v", opencode)
	}
	if _, exists := opencode["environment"]; !exists {
		t.Fatalf("opencode 缺少 environment 键: %v", opencode)
	}
}

func TestCompileOCIPackagePrefixesDockerRun(t *testing.T) {
	var document ServerJSON
	if err := json.Unmarshal([]byte(`{
		"name": "io.github.github/github-mcp-server", "version": "1.8.0",
		"packages": [{
			"registryType": "oci", "identifier": "ghcr.io/github/github-mcp-server:1.8.0",
			"transport": {"type": "stdio"},
			"runtimeArguments": [
				{"type": "named", "name": "-e", "value": "GITHUB_PERSONAL_ACCESS_TOKEN={token}",
				 "variables": {"token": {"isSecret": true, "isRequired": true}}}
			]
		}]
	}`), &document); err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	entry := entryOf(t, compile(t, document, ClientClaudeCode, VariantLocal), "mcpServers", "github-mcp-server")
	args, _ := entry["args"].([]string)
	if entry["command"] != "docker" || len(args) < 4 {
		t.Fatalf("命令 = %v %v, 期望 docker run -i --rm 前缀", entry["command"], args)
	}
	if args[0] != "run" || args[1] != "-i" || args[2] != "--rm" {
		t.Fatalf("args 前缀 = %v, 期望 [run -i --rm]", args[:3])
	}
	if args[len(args)-1] != "ghcr.io/github/github-mcp-server:1.8.0" {
		t.Fatalf("镜像应在末位, args = %v", args)
	}
	if args[4] != "GITHUB_PERSONAL_ACCESS_TOKEN=<YOUR_TOKEN>" {
		t.Fatalf("模板变量未替换为占位符: %v", args)
	}
}

func TestCompileConnectionDraftSeparatesSecret(t *testing.T) {
	document, _, err := AmapSeedDocument()
	if err != nil {
		t.Fatalf("读取高德种子失败: %v", err)
	}
	config, err := CompileInstallConfig(document, Derive(document), ClientJuggleWork, "")
	if err != nil {
		t.Fatalf("编译连接草稿失败: %v", err)
	}

	if config.Config["endpointUrlBase"] != "https://mcp.amap.com/mcp" {
		t.Fatalf("endpointUrlBase = %v, 期望不含 key", config.Config["endpointUrlBase"])
	}
	placement, ok := config.Config["secretPlacement"].(*SecretPlacement)
	if !ok || placement.In != PlacementQuery || placement.Name != "key" || placement.Variable != "amap_key" {
		t.Fatalf("secretPlacement = %v, 期望 query/key/amap_key", config.Config["secretPlacement"])
	}
	if config.Config["credentialModeHint"] != CredentialModeShared {
		t.Fatalf("credentialModeHint = %v, 期望 shared", config.Config["credentialModeHint"])
	}
	if len(config.SetupInputs) != 1 || !config.SetupInputs[0].IsSecret {
		t.Fatalf("setupInputs = %+v, 期望一项密钥输入", config.SetupInputs)
	}
}

func TestCompileConnectionDraftRejectsDesktopOnly(t *testing.T) {
	var document ServerJSON
	if err := json.Unmarshal([]byte(`{
		"name": "io.github.upstash/context7", "version": "1.0.0",
		"packages": [{"registryType": "npm", "identifier": "@upstash/context7-mcp", "transport": {"type": "stdio"}}]
	}`), &document); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if _, err := CompileInstallConfig(document, Derive(document), ClientJuggleWork, ""); !IsInvalid(err) {
		t.Fatalf("err = %v, 期望 ErrInvalid（stdio 型不可托管）", err)
	}
}

func TestCompileRejectsUnavailableVariant(t *testing.T) {
	var document ServerJSON
	if err := json.Unmarshal([]byte(`{
		"name": "com.notion/mcp", "version": "1.0.1",
		"remotes": [{"type": "streamable-http", "url": "https://mcp.notion.com/mcp"}]
	}`), &document); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if _, err := CompileInstallConfig(document, Derive(document), ClientClaudeCode, VariantLocal); !IsInvalid(err) {
		t.Fatalf("err = %v, 期望 ErrInvalid（无本地包）", err)
	}
}
