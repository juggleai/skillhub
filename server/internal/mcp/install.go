package mcp

import (
	"strings"
)

// 支持的安装配置目标客户端。
const (
	ClientClaudeCode  = "claude-code"
	ClientOpenCode    = "opencode"
	ClientMCPHub      = "mcphub"
	ClientJuggleWork  = "jugglework-connection"
	VariantRemote     = "remote"
	VariantLocal      = "local"
	defaultClientName = ClientClaudeCode
)

// InstallConfig 是编译后的安装配置产物。
type InstallConfig struct {
	Client      string         `json:"client"`
	Variant     string         `json:"variant"`
	ServerName  string         `json:"serverName"`
	Config      map[string]any `json:"config"`
	SetupInputs []SetupInput   `json:"setupInputs"`
	Notes       []string       `json:"notes"`
}

// CompileInstallConfig 把 server.json 编译成目标客户端可直接写入的配置。
//
// TIPS：三种客户端方言的差异集中在四处——容器键（mcpServers / mcp）、
// 本地命令形态（command+args 分离 / command 单数组）、环境变量键（env / environment）、
// 以及类型标记（type: http / type: remote）。编译统一放在服务端，
// 客户端零转换，避免同一条 server.json 在不同端被推导成不同配置。
//
// @param doc 已解析的 server.json
// @param derived 由 Derive 得到的派生判定
// @param client 目标客户端标识
// @param variant remote 或 local，留空时按可用传输自动选择
// @return 编译产物；参数非法时返回 ErrInvalid
func CompileInstallConfig(doc ServerJSON, derived Derived, client, variant string) (InstallConfig, error) {
	client = strings.TrimSpace(strings.ToLower(client))
	if client == "" {
		client = defaultClientName
	}
	variant = strings.TrimSpace(strings.ToLower(variant))

	remote, hasRemote := preferredRemote(doc.Remotes)
	hasPackage := len(doc.Packages) > 0
	if variant == "" {
		if hasRemote {
			variant = VariantRemote
		} else {
			variant = VariantLocal
		}
	}
	if variant == VariantRemote && !hasRemote {
		return InstallConfig{}, ErrInvalid
	}
	if variant == VariantLocal && !hasPackage {
		return InstallConfig{}, ErrInvalid
	}

	if client == ClientJuggleWork {
		return compileConnectionDraft(doc, derived)
	}

	result := InstallConfig{
		Client:      client,
		Variant:     variant,
		ServerName:  derived.ServerName,
		SetupInputs: derived.SetupInputs,
		Notes:       []string{},
	}
	var entry map[string]any
	if variant == VariantRemote {
		entry = remoteEntry(remote, client)
	} else {
		entry = localEntry(doc.Packages[0], client)
		result.Notes = append(result.Notes, "本地型 MCP 会在你的机器上拉起进程，执行前请确认命令来源可信。")
	}

	switch client {
	case ClientOpenCode:
		result.Config = map[string]any{"mcp": map[string]any{derived.ServerName: entry}}
	case ClientClaudeCode, ClientMCPHub:
		result.Config = map[string]any{"mcpServers": map[string]any{derived.ServerName: entry}}
	default:
		return InstallConfig{}, ErrInvalid
	}
	if derived.RequiresSecret {
		result.Notes = append(result.Notes, "配置中的占位符需替换为你自己的密钥，请勿提交到代码仓库。")
	}
	return result, nil
}

// compileConnectionDraft 产出 jugglework-server 建组织连接所需的草稿。
//
// TIPS：这里必须输出「不含密钥的基址」+「密钥落点声明」两件东西，
// 而不是一条拼好的完整 URL。密钥一旦进入 endpointUrl 就脱离了加密凭据存储，
// 并会随连接投影下发到组织每一台客户端。
func compileConnectionDraft(doc ServerJSON, derived Derived) (InstallConfig, error) {
	if derived.Hostable == HostableDesktopOnly {
		return InstallConfig{}, ErrInvalid
	}
	config := map[string]any{
		"name":                firstNonEmpty(doc.Title, derived.ServerName),
		"endpointUrlTemplate": derived.EndpointTemplate,
		"endpointUrlBase":     derived.EndpointBase,
		"transport":           derived.Transport,
		"credentialModeHint":  derived.CredentialModeHint,
		"authHint":            derived.AuthKind,
		"sourceServerName":    doc.Name,
		"version":             doc.Version,
		"urlVariables":        derived.URLVariables,
	}
	if derived.SecretPlacement != nil {
		config["secretPlacement"] = derived.SecretPlacement
	}
	return InstallConfig{
		Client:      ClientJuggleWork,
		Variant:     VariantRemote,
		ServerName:  derived.ServerName,
		Config:      config,
		SetupInputs: derived.SetupInputs,
		Notes:       []string{},
	}, nil
}

func remoteEntry(remote Remote, client string) map[string]any {
	url := renderTemplate(remote.URL, remote.Variables)
	headers := map[string]any{}
	for _, header := range remote.Headers {
		if header.Name == "" {
			continue
		}
		headers[header.Name] = renderHeaderValue(header)
	}

	if client == ClientOpenCode {
		entry := map[string]any{"type": "remote", "url": url, "enabled": true}
		if len(headers) > 0 {
			entry["headers"] = headers
		}
		return entry
	}
	entry := map[string]any{"type": "http", "url": url}
	if len(headers) > 0 {
		entry["headers"] = headers
	}
	return entry
}

func localEntry(pkg Package, client string) map[string]any {
	command := buildCommand(pkg)
	environment := map[string]any{}
	for _, variable := range pkg.EnvironmentVariables {
		if variable.Name == "" {
			continue
		}
		environment[variable.Name] = renderHeaderValue(variable)
	}

	if client == ClientOpenCode {
		entry := map[string]any{"type": "local", "command": command, "enabled": true}
		if len(environment) > 0 {
			entry["environment"] = environment
		}
		return entry
	}
	entry := map[string]any{"command": command[0]}
	if len(command) > 1 {
		entry["args"] = command[1:]
	} else {
		entry["args"] = []string{}
	}
	if len(environment) > 0 {
		entry["env"] = environment
	}
	return entry
}

// buildCommand 按发行包类型拼出完整启动命令。
//
// TIPS：oci 型必须补 `docker run -i --rm` 前缀——registry 的 identifier 只是镜像名，
// 缺少 `-i` 会让 stdio 传输拿不到标准输入，表现为客户端连上后一直没有响应。
func buildCommand(pkg Package) []string {
	identifier := strings.TrimSpace(pkg.Identifier)
	runtimeArgs := renderArguments(pkg.RuntimeArguments)
	packageArgs := renderArguments(pkg.PackageArguments)

	switch strings.ToLower(pkg.RegistryType) {
	case "npm":
		target := identifier
		if pkg.Version != "" {
			target = identifier + "@" + pkg.Version
		}
		return concat([]string{"npx", "-y", target}, packageArgs)
	case "pypi":
		return concat([]string{"uvx", identifier}, packageArgs)
	case "oci", "docker":
		return concat(concat([]string{"docker", "run", "-i", "--rm"}, runtimeArgs), concat([]string{identifier}, packageArgs))
	case "nuget":
		return concat([]string{"dnx", identifier, "--yes"}, packageArgs)
	default:
		base := firstNonEmpty(pkg.RuntimeHint, identifier)
		return concat(concat([]string{base}, runtimeArgs), packageArgs)
	}
}

func renderArguments(arguments []Argument) []string {
	rendered := make([]string, 0, len(arguments)*2)
	for _, argument := range arguments {
		value := renderTemplate(firstNonEmpty(argument.Value, argument.Default), argument.Variables)
		if argument.Type == "named" && argument.Name != "" {
			rendered = append(rendered, argument.Name)
			if value != "" {
				rendered = append(rendered, value)
			}
			continue
		}
		if value != "" {
			rendered = append(rendered, value)
		}
	}
	return rendered
}

func renderHeaderValue(input KeyValueInput) string {
	if input.Value != "" {
		return renderTemplate(input.Value, input.Variables)
	}
	if input.IsSecret {
		return placeholderFor(input.Name, input.Placeholder, input.Default)
	}
	return firstNonEmpty(input.Default, input.Placeholder)
}

// renderTemplate 把模板变量替换为可读占位符，绝不填入真实密钥。
func renderTemplate(template string, variables map[string]Variable) string {
	if template == "" {
		return ""
	}
	return templateVariablePattern.ReplaceAllStringFunc(template, func(token string) string {
		name := strings.Trim(token, "{}")
		variable, exists := variables[name]
		if !exists {
			return placeholderFor(name, "", "")
		}
		if !variable.IsSecret && variable.Default != "" {
			return variable.Default
		}
		return placeholderFor(name, variable.Placeholder, variable.Default)
	})
}

func placeholderFor(name, placeholder, defaultValue string) string {
	if strings.TrimSpace(placeholder) != "" {
		return placeholder
	}
	if strings.TrimSpace(defaultValue) != "" {
		return defaultValue
	}
	normalized := invalidServerNameChars.ReplaceAllString(strings.TrimSpace(name), "_")
	normalized = strings.ToUpper(strings.ReplaceAll(normalized, "-", "_"))
	if normalized == "" {
		normalized = "VALUE"
	}
	return "<YOUR_" + normalized + ">"
}

func concat(left, right []string) []string {
	result := make([]string, 0, len(left)+len(right))
	result = append(result, left...)
	return append(result, right...)
}
