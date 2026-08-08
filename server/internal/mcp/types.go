// Package mcp 提供 MCP 服务器目录的采集、检索与安装配置编译能力。
package mcp

import "errors"

// ErrNotFound 表示目录中不存在该 MCP 服务器或版本。
var ErrNotFound = errors.New("mcp not found")

// ErrInvalid 表示请求参数不合法。
var ErrInvalid = errors.New("mcp invalid request")

// 可托管性判定结果。yes 可直接建组织连接；needs_input 需管理员补填非密钥变量；
// desktop_only 表示组织无法托管，只能由成员在桌面端本地安装。
const (
	HostableYes         = "yes"
	HostableNeedsInput  = "needs_input"
	HostableDesktopOnly = "desktop_only"
)

// 不可托管或需补输入的原因码，前端据此给出针对性文案。
const (
	ReasonStdioOnly   = "STDIO_ONLY"
	ReasonLegacySSE   = "LEGACY_SSE"
	ReasonMultiSecret = "MULTI_SECRET"
	ReasonNotHTTPS    = "NOT_HTTPS"
	ReasonNoTransport = "NO_TRANSPORT"
	ReasonURLVariable = "URL_VARIABLE"
)

// 凭据放置位置。决定 jugglework-server 运行期把密钥注入到哪里。
const (
	PlacementHeader = "header"
	PlacementQuery  = "query"
	PlacementPath   = "path"
	PlacementEnv    = "env"
	PlacementNone   = "none"
)

// 鉴权形态提示。官方 server.json 没有 OAuth 概念，OAUTH 仅由探针或平台规则得出。
const (
	AuthNone        = "NONE"
	AuthOAuth       = "OAUTH"
	AuthBearer      = "BEARER"
	AuthAPIKeyHead  = "APIKEY_HEADER"
	AuthAPIKeyQuery = "APIKEY_QUERY"
	AuthAPIKeyPath  = "APIKEY_PATH"
	AuthAPIKeyEnv   = "APIKEY_ENV"
)

// 凭据共享模式建议值。shared 为平台配额型（一把 Key 全组织用），
// per_member 为用户身份型（每人授权自己的账号）。
const (
	CredentialModeShared    = "shared"
	CredentialModePerMember = "per_member"
)

// 传输形态。
const (
	TransportStreamableHTTP = "streamable-http"
	TransportSSE            = "sse"
	TransportStdio          = "stdio"
)

// 策展状态。面向组织的接口只放出 APPROVED。
const (
	CurationPending  = "PENDING"
	CurationApproved = "APPROVED"
	CurationRejected = "REJECTED"
	CurationDelisted = "DELISTED"
)

// SourceRepository 描述 MCP 服务器的源码仓库。
type SourceRepository struct {
	URL    string `json:"url"`
	Source string `json:"source"`
}

// Icon 描述上游声明的图标。
type Icon struct {
	Src      string `json:"src"`
	MimeType string `json:"mimeType"`
}

// Variable 描述 URL 模板变量或参数变量的声明。
type Variable struct {
	Description string   `json:"description"`
	IsRequired  bool     `json:"isRequired"`
	IsSecret    bool     `json:"isSecret"`
	Default     string   `json:"default"`
	Placeholder string   `json:"placeholder"`
	Format      string   `json:"format"`
	Choices     []string `json:"choices"`
}

// KeyValueInput 描述请求头或环境变量的声明。
type KeyValueInput struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	IsRequired  bool                `json:"isRequired"`
	IsSecret    bool                `json:"isSecret"`
	Value       string              `json:"value"`
	Default     string              `json:"default"`
	Placeholder string              `json:"placeholder"`
	Variables   map[string]Variable `json:"variables"`
}

// Argument 描述本地包的启动参数。
type Argument struct {
	Type        string              `json:"type"`
	Name        string              `json:"name"`
	Value       string              `json:"value"`
	Default     string              `json:"default"`
	Description string              `json:"description"`
	IsRequired  bool                `json:"isRequired"`
	IsRepeated  bool                `json:"isRepeated"`
	Variables   map[string]Variable `json:"variables"`
}

// PackageTransport 描述本地包的传输声明。
type PackageTransport struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// Package 描述一个可本地拉起的 MCP 发行包。
type Package struct {
	RegistryType         string           `json:"registryType"`
	RegistryBaseURL      string           `json:"registryBaseUrl"`
	Identifier           string           `json:"identifier"`
	Version              string           `json:"version"`
	RuntimeHint          string           `json:"runtimeHint"`
	Transport            PackageTransport `json:"transport"`
	RuntimeArguments     []Argument       `json:"runtimeArguments"`
	PackageArguments     []Argument       `json:"packageArguments"`
	EnvironmentVariables []KeyValueInput  `json:"environmentVariables"`
}

// Remote 描述一个远程 MCP 端点。
type Remote struct {
	Type      string              `json:"type"`
	URL       string              `json:"url"`
	Headers   []KeyValueInput     `json:"headers"`
	Variables map[string]Variable `json:"variables"`
}

// ServerJSON 是上游 server.json 的解析视图。
// 原始文档另以 JSONB 原样存档，本结构只承载判定与展示所需字段。
type ServerJSON struct {
	Schema      string            `json:"$schema"`
	Name        string            `json:"name"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Version     string            `json:"version"`
	WebsiteURL  string            `json:"websiteUrl"`
	Repository  *SourceRepository `json:"repository"`
	Icons       []Icon            `json:"icons"`
	Packages    []Package         `json:"packages"`
	Remotes     []Remote          `json:"remotes"`
}

// URLVariable 描述建连接前必须由管理员补填的非密钥变量。
type URLVariable struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	IsRequired  bool   `json:"isRequired"`
	Default     string `json:"default"`
}

// SetupInput 描述安装该 MCP 时需要填写的一项输入。
type SetupInput struct {
	Name        string `json:"name"`
	In          string `json:"in"`
	Description string `json:"description"`
	IsSecret    bool   `json:"isSecret"`
	IsRequired  bool   `json:"isRequired"`
	Default     string `json:"default"`
	Placeholder string `json:"placeholder"`
}

// SecretPlacement 描述密钥在请求中的落点，供服务端运行期注入。
type SecretPlacement struct {
	In       string `json:"in"`
	Name     string `json:"name"`
	Variable string `json:"variable"`
}

// Derived 是由 server.json 推导出的目录判定结果。
type Derived struct {
	ServerName          string
	Transport           string
	CredentialPlacement string
	CredentialModeHint  string
	AuthKind            string
	SecretCount         int
	RequiresSecret      bool
	URLVariables        []URLVariable
	Hostable            string
	HostableReason      string
	SetupInputs         []SetupInput
	SecretPlacement     *SecretPlacement
	EndpointTemplate    string
	EndpointBase        string
}

// Summary 是目录列表项。
type Summary struct {
	Name                string   `json:"name"`
	ServerName          string   `json:"serverName"`
	Title               string   `json:"title"`
	Summary             string   `json:"summary"`
	Labels              []string `json:"labels"`
	Transport           string   `json:"transport"`
	CredentialPlacement string   `json:"credentialPlacement"`
	CredentialModeHint  string   `json:"credentialModeHint"`
	AuthHint            string   `json:"authHint"`
	SecretCount         int      `json:"secretCount"`
	RequiresSecret      bool     `json:"requiresSecret"`
	ToolCount           int      `json:"toolCount"`
	Hostable            string   `json:"hostable"`
	HostableReason      string   `json:"hostableReason"`
	LatestVersion       string   `json:"latestVersion"`
	Curation            string   `json:"curation"`
	RepositoryURL       string   `json:"repositoryUrl"`
	WebsiteURL          string   `json:"websiteUrl"`
	UpdatedAt           string   `json:"updatedAt"`
	Source              string   `json:"source"`
}

// Tool 描述目录记录的下游工具。
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ProbeSource string `json:"probeSource"`
	ProbedAt    string `json:"probedAt"`
}

// VersionRef 描述一个历史版本条目。
type VersionRef struct {
	Version     string `json:"version"`
	PublishedAt string `json:"publishedAt"`
	IsLatest    bool   `json:"isLatest"`
}

// Detail 是目录详情。
type Detail struct {
	Summary
	Description  string        `json:"description"`
	URLVariables []URLVariable `json:"urlVariables"`
	SetupInputs  []SetupInput  `json:"setupInputs"`
	Tools        []Tool        `json:"tools"`
	Versions     []VersionRef  `json:"versions"`
	ServerJSON   any           `json:"serverJson"`
}

// Page 是目录检索的分页结果。
type Page struct {
	Items []Summary `json:"items"`
	Total int64     `json:"total"`
	Page  int       `json:"page"`
	Size  int       `json:"size"`
}

// SyncResult 描述一次同步的执行结果。
type SyncResult struct {
	RunID        int64    `json:"runId"`
	Source       string   `json:"source"`
	Status       string   `json:"status"`
	FetchedCount int      `json:"fetchedCount"`
	SkippedCount int      `json:"skippedCount"`
	Names        []string `json:"names"`
	Error        string   `json:"error,omitempty"`
}
