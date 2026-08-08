package mcp

import (
	"regexp"
	"sort"
	"strings"
)

var (
	templateVariablePattern = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)
	invalidServerNameChars  = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
)

// identityScopedKeywords 列出令牌代表「个人身份」的服务关键字。
//
// TIPS：官方 server.json 没有任何字段能表达「这把凭据是组织的还是个人的」，
// 而这一判断直接决定组织能否共享一把 Key。判错的代价是不对称的——
// 把个人身份型误判成 shared 会导致全组织共用一个人的账号（越权），
// 反过来只是多让成员点一次授权。因此这里只做保守的白名单匹配，
// 命中即 per_member，未命中一律 shared，并且允许运营在目录侧手工覆盖。
var identityScopedKeywords = []string{
	"github", "gitlab", "bitbucket", "notion", "linear", "sentry", "slack",
	"atlassian", "jira", "confluence", "asana", "figma", "google", "gmail",
	"microsoft", "outlook", "onedrive", "dropbox", "salesforce", "hubspot",
	"zoom", "discord", "todoist", "trello", "monday", "clickup", "airtable",
	"intercom", "zendesk", "canva", "miro",
}

// Derive 由 server.json 推导目录判定结果。
//
// TIPS：判定顺序即优先级，命中即返回，不可调换——
// stdio 与 legacy SSE 是结构性不支持，必须先于「密钥怎么放」这类细节判定，
// 否则会对一个根本连不上的条目给出可托管的凭据方案。
//
// @param doc 已解析的 server.json
// @return 目录列表与详情所需的全部派生字段
func Derive(doc ServerJSON) Derived {
	derived := Derived{
		ServerName:          NormalizeServerName(doc.Name),
		Transport:           TransportStdio,
		CredentialPlacement: PlacementNone,
		CredentialModeHint:  CredentialModeShared,
		AuthKind:            AuthNone,
		URLVariables:        []URLVariable{},
		SetupInputs:         []SetupInput{},
	}

	remote, hasRemote := preferredRemote(doc.Remotes)
	if !hasRemote {
		derived.SecretCount, derived.SetupInputs = packageSecrets(doc.Packages)
		derived.RequiresSecret = derived.SecretCount > 0
		if derived.RequiresSecret {
			derived.CredentialPlacement = PlacementEnv
			derived.AuthKind = AuthAPIKeyEnv
		}
		if len(doc.Packages) == 0 {
			derived.Hostable, derived.HostableReason = HostableDesktopOnly, ReasonNoTransport
			return derived
		}
		derived.Hostable, derived.HostableReason = HostableDesktopOnly, ReasonStdioOnly
		derived.CredentialModeHint = credentialModeHint(doc.Name, doc.Title, "", derived.AuthKind)
		return derived
	}

	derived.Transport = remote.Type
	derived.EndpointTemplate = remote.URL
	pathVariables, queryVariables := splitTemplateVariables(remote.URL)

	secretHeaders, headerSecretCount := secretHeaderInputs(remote.Headers)
	secretURLVariables, urlSecretCount := secretURLVariableInputs(remote, pathVariables, queryVariables)
	derived.SecretCount = headerSecretCount + urlSecretCount
	derived.RequiresSecret = derived.SecretCount > 0
	derived.SetupInputs = append(append([]SetupInput{}, secretHeaders...), secretURLVariables...)
	derived.URLVariables = plainURLVariables(remote, append(append([]string{}, pathVariables...), queryVariables...))
	derived.EndpointBase, derived.SecretPlacement = splitEndpoint(remote, queryVariables, pathVariables, secretHeaders)
	derived.CredentialPlacement, derived.AuthKind = classifyCredential(remote, queryVariables, pathVariables)
	derived.CredentialModeHint = credentialModeHint(doc.Name, doc.Title, remote.URL, derived.AuthKind)

	if onlyLegacySSE(doc.Remotes) {
		derived.Hostable, derived.HostableReason = HostableDesktopOnly, ReasonLegacySSE
		return derived
	}
	if !isHTTPS(remote.URL) {
		derived.Hostable, derived.HostableReason = HostableDesktopOnly, ReasonNotHTTPS
		return derived
	}
	if derived.SecretCount > 1 {
		derived.Hostable, derived.HostableReason = HostableDesktopOnly, ReasonMultiSecret
		return derived
	}
	if len(derived.URLVariables) > 0 {
		derived.Hostable, derived.HostableReason = HostableNeedsInput, ReasonURLVariable
		return derived
	}
	derived.Hostable = HostableYes
	return derived
}

// NormalizeServerName 把 registry 的带斜杠名称规范化为 opencode 可接受的服务名。
//
// TIPS：opencode 的服务名校验是 `^[A-Za-z0-9_-]+$`，而 registry 的 name 形如
// `com.amap/amap-maps`。规范化必须在服务端统一完成，否则各客户端各自实现会导致
// 同一个 MCP 在不同端算出不同的名字，安装态比对随之失效。
//
// @param name registry 原始名称
// @return 规范化后的服务名，空输入返回空串
func NormalizeServerName(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	if index := strings.LastIndex(trimmed, "/"); index >= 0 {
		trimmed = trimmed[index+1:]
	}
	normalized := invalidServerNameChars.ReplaceAllString(trimmed, "-")
	normalized = strings.Trim(normalized, "-")
	if normalized == "" {
		return "mcp-server"
	}
	if len(normalized) > 64 {
		normalized = strings.Trim(normalized[:64], "-")
	}
	return normalized
}

// preferredRemote 选出用于判定的远程端点，优先 streamable-http。
func preferredRemote(remotes []Remote) (Remote, bool) {
	for _, remote := range remotes {
		if remote.Type == TransportStreamableHTTP {
			return remote, true
		}
	}
	if len(remotes) > 0 {
		return remotes[0], true
	}
	return Remote{}, false
}

func onlyLegacySSE(remotes []Remote) bool {
	if len(remotes) == 0 {
		return false
	}
	for _, remote := range remotes {
		if remote.Type != TransportSSE {
			return false
		}
	}
	return true
}

// isHTTPS 判断端点是否为 https。
//
// TIPS：不能用 url.Parse——端点可能带模板变量（如 https://{instance}.example.com/mcp），
// 花括号在主机名里非法会让整个解析失败，把一个正常条目误判成非 https。
func isHTTPS(raw string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "https://")
}

// splitTemplateVariables 区分模板变量落在 URL 路径还是查询串。
func splitTemplateVariables(raw string) (pathVariables, queryVariables []string) {
	query := ""
	if index := strings.Index(raw, "?"); index >= 0 {
		query = raw[index+1:]
	}
	seenPath := map[string]struct{}{}
	seenQuery := map[string]struct{}{}
	for _, match := range templateVariablePattern.FindAllStringSubmatch(raw, -1) {
		name, token := match[1], match[0]
		if strings.Contains(query, token) {
			if _, exists := seenQuery[name]; !exists {
				seenQuery[name] = struct{}{}
				queryVariables = append(queryVariables, name)
			}
			continue
		}
		if _, exists := seenPath[name]; !exists {
			seenPath[name] = struct{}{}
			pathVariables = append(pathVariables, name)
		}
	}
	return pathVariables, queryVariables
}

// secretHeaderInputs 收集请求头形态的密钥输入。
//
// TIPS：一个请求头可能以两种方式声明密钥——头本身 isSecret，
// 或头的 value 是模板且模板变量 isSecret。两种写法在 registry 里都真实存在，
// 只认其中一种会漏掉大量条目。
func secretHeaderInputs(headers []KeyValueInput) ([]SetupInput, int) {
	inputs := make([]SetupInput, 0, len(headers))
	count := 0
	for _, header := range headers {
		nested := secretVariableNames(header.Variables)
		if !header.IsSecret && len(nested) == 0 {
			continue
		}
		count++
		if len(nested) > 0 {
			for _, name := range nested {
				variable := header.Variables[name]
				inputs = append(inputs, SetupInput{
					Name:        name,
					In:          PlacementHeader,
					Description: firstNonEmpty(variable.Description, header.Description),
					IsSecret:    true,
					IsRequired:  variable.IsRequired || header.IsRequired,
					Default:     variable.Default,
					Placeholder: firstNonEmpty(variable.Placeholder, header.Placeholder),
				})
			}
			continue
		}
		inputs = append(inputs, SetupInput{
			Name:        header.Name,
			In:          PlacementHeader,
			Description: header.Description,
			IsSecret:    true,
			IsRequired:  header.IsRequired,
			Default:     header.Default,
			Placeholder: header.Placeholder,
		})
	}
	return inputs, count
}

func secretURLVariableInputs(remote Remote, pathVariables, queryVariables []string) ([]SetupInput, int) {
	inputs := make([]SetupInput, 0)
	count := 0
	for _, group := range []struct {
		names []string
		in    string
	}{{pathVariables, PlacementPath}, {queryVariables, PlacementQuery}} {
		for _, name := range group.names {
			variable, exists := remote.Variables[name]
			if !exists || !variable.IsSecret {
				continue
			}
			count++
			inputs = append(inputs, SetupInput{
				Name:        name,
				In:          group.in,
				Description: variable.Description,
				IsSecret:    true,
				IsRequired:  variable.IsRequired,
				Default:     variable.Default,
				Placeholder: variable.Placeholder,
			})
		}
	}
	return inputs, count
}

// plainURLVariables 收集非密钥的 URL 变量，即建连接前管理员必须补填的租户/实例标识。
func plainURLVariables(remote Remote, names []string) []URLVariable {
	variables := make([]URLVariable, 0, len(names))
	for _, name := range names {
		variable, exists := remote.Variables[name]
		if exists && variable.IsSecret {
			continue
		}
		variables = append(variables, URLVariable{
			Name:        name,
			Description: variable.Description,
			IsRequired:  !exists || variable.IsRequired,
			Default:     variable.Default,
		})
	}
	return variables
}

// splitEndpoint 把端点模板拆成不含密钥的基址与密钥落点声明。
//
// TIPS：这一步是「Key 不会随端点明文入库」的技术前提。密钥若留在 EndpointURL 里，
// 就脱离了加密凭据存储，并且会随连接投影下发到每个成员的客户端。
func splitEndpoint(remote Remote, queryVariables, pathVariables []string, secretHeaders []SetupInput) (string, *SecretPlacement) {
	for _, name := range queryVariables {
		variable, exists := remote.Variables[name]
		if !exists || !variable.IsSecret {
			continue
		}
		return stripQueryParameter(remote.URL, name), &SecretPlacement{In: PlacementQuery, Name: queryParameterName(remote.URL, name), Variable: name}
	}
	for _, name := range pathVariables {
		variable, exists := remote.Variables[name]
		if !exists || !variable.IsSecret {
			continue
		}
		return remote.URL, &SecretPlacement{In: PlacementPath, Name: name, Variable: name}
	}
	if len(secretHeaders) > 0 {
		for _, header := range remote.Headers {
			if header.IsSecret || len(secretVariableNames(header.Variables)) > 0 {
				return remote.URL, &SecretPlacement{In: PlacementHeader, Name: header.Name, Variable: secretHeaders[0].Name}
			}
		}
	}
	return remote.URL, nil
}

// stripQueryParameter 从 URL 中移除承载密钥的查询参数，保留其余参数。
func stripQueryParameter(raw, variable string) string {
	index := strings.Index(raw, "?")
	if index < 0 {
		return raw
	}
	base, query := raw[:index], raw[index+1:]
	kept := make([]string, 0)
	for _, pair := range strings.Split(query, "&") {
		if pair == "" || strings.Contains(pair, "{"+variable+"}") {
			continue
		}
		kept = append(kept, pair)
	}
	if len(kept) == 0 {
		return base
	}
	return base + "?" + strings.Join(kept, "&")
}

// queryParameterName 找出承载该模板变量的查询参数名，例如 `?key={amap_key}` 返回 `key`。
func queryParameterName(raw, variable string) string {
	index := strings.Index(raw, "?")
	if index < 0 {
		return variable
	}
	for _, pair := range strings.Split(raw[index+1:], "&") {
		key, value, found := strings.Cut(pair, "=")
		if found && strings.Contains(value, "{"+variable+"}") {
			return key
		}
	}
	return variable
}

func classifyCredential(remote Remote, queryVariables, pathVariables []string) (string, string) {
	for _, name := range queryVariables {
		if variable, exists := remote.Variables[name]; exists && variable.IsSecret {
			return PlacementQuery, AuthAPIKeyQuery
		}
	}
	for _, name := range pathVariables {
		if variable, exists := remote.Variables[name]; exists && variable.IsSecret {
			return PlacementPath, AuthAPIKeyPath
		}
	}
	for _, header := range remote.Headers {
		if !header.IsSecret && len(secretVariableNames(header.Variables)) == 0 {
			continue
		}
		if strings.EqualFold(header.Name, "Authorization") {
			return PlacementHeader, AuthBearer
		}
		return PlacementHeader, AuthAPIKeyHead
	}
	return PlacementNone, AuthNone
}

// credentialModeHint 给出凭据共享模式的建议值，仅作选品提示，不作接入依据。
//
// TIPS：判定文本必须剔除 registry 的反向域名前缀。`io.github.firecrawl/firecrawl-mcp-server`
// 里的 "github" 只是发布者所在的托管平台，与这个 MCP 的凭据归属毫无关系；
// 拿完整 name 做子串匹配会把所有 `io.github.*` 条目一律误判成 per_member。
func credentialModeHint(name, title, endpoint, authKind string) string {
	if authKind == AuthOAuth {
		return CredentialModePerMember
	}
	haystack := strings.ToLower(strings.Join([]string{lastNameSegment(name), title, hostOf(endpoint)}, " "))
	for _, keyword := range identityScopedKeywords {
		if strings.Contains(haystack, keyword) {
			return CredentialModePerMember
		}
	}
	return CredentialModeShared
}

func lastNameSegment(name string) string {
	if index := strings.LastIndex(name, "/"); index >= 0 {
		return name[index+1:]
	}
	return name
}

// hostOf 取出端点主机名，模板变量原样保留。
func hostOf(endpoint string) string {
	trimmed := strings.TrimSpace(endpoint)
	for _, scheme := range []string{"https://", "http://"} {
		trimmed = strings.TrimPrefix(trimmed, scheme)
	}
	if index := strings.IndexAny(trimmed, "/?#"); index >= 0 {
		trimmed = trimmed[:index]
	}
	return trimmed
}

// genericNameSegments 是不足以标识产品的通用名称段。
var genericNameSegments = map[string]struct{}{
	"mcp": {}, "server": {}, "mcp-server": {}, "mcp_server": {}, "main": {}, "app": {},
}

// DisplayTitle 返回可展示的标题。
//
// TIPS：registry 里相当一部分条目没有 title，且末段常常就叫 "mcp"
// （com.notion/mcp、com.stripe/mcp 都是），直接用末段会让目录里出现一排同名条目。
// 这种情况退回到反向域名的最后一节，即厂商名。
func DisplayTitle(doc ServerJSON) string {
	if title := strings.TrimSpace(doc.Title); title != "" {
		return title
	}
	segment := strings.TrimSpace(lastNameSegment(doc.Name))
	if _, generic := genericNameSegments[strings.ToLower(segment)]; segment != "" && !generic {
		return segment
	}
	namespace := strings.TrimSpace(doc.Name)
	if index := strings.LastIndex(namespace, "/"); index >= 0 {
		namespace = namespace[:index]
	}
	parts := strings.Split(namespace, ".")
	for i := len(parts) - 1; i >= 0; i-- {
		candidate := strings.TrimSpace(parts[i])
		if _, generic := genericNameSegments[strings.ToLower(candidate)]; candidate != "" && !generic {
			return capitalizeFirst(candidate)
		}
	}
	return strings.TrimSpace(doc.Name)
}

func capitalizeFirst(value string) string {
	runes := []rune(value)
	if len(runes) == 0 {
		return value
	}
	return strings.ToUpper(string(runes[0])) + string(runes[1:])
}

// packageSecrets 扫描本地包声明的密钥。
//
// TIPS：必须同时扫环境变量与两类启动参数的模板变量。实测 GitHub MCP 的密钥
// 一个都不在 environmentVariables 里，只看环境变量会把它判成「无需密钥」。
func packageSecrets(packages []Package) (int, []SetupInput) {
	inputs := make([]SetupInput, 0)
	count := 0
	for _, pkg := range packages {
		for _, variable := range pkg.EnvironmentVariables {
			nested := secretVariableNames(variable.Variables)
			if !variable.IsSecret && len(nested) == 0 {
				continue
			}
			count++
			inputs = append(inputs, SetupInput{
				Name:        variable.Name,
				In:          PlacementEnv,
				Description: variable.Description,
				IsSecret:    true,
				IsRequired:  variable.IsRequired,
				Default:     variable.Default,
				Placeholder: variable.Placeholder,
			})
		}
		for _, argument := range append(append([]Argument{}, pkg.RuntimeArguments...), pkg.PackageArguments...) {
			for _, name := range secretVariableNames(argument.Variables) {
				variable := argument.Variables[name]
				count++
				inputs = append(inputs, SetupInput{
					Name:        name,
					In:          PlacementEnv,
					Description: firstNonEmpty(variable.Description, argument.Description),
					IsSecret:    true,
					IsRequired:  variable.IsRequired || argument.IsRequired,
					Default:     variable.Default,
					Placeholder: variable.Placeholder,
				})
			}
		}
	}
	return count, inputs
}

// secretVariableNames 返回按名称排序的密钥变量列表，保证派生结果稳定可比对。
func secretVariableNames(variables map[string]Variable) []string {
	names := make([]string, 0, len(variables))
	for name, variable := range variables {
		if variable.IsSecret {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
