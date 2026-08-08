# mcp-catalog Specification

## Purpose
定义 MCP 服务器目录的采集、判定、检索、策展与安装配置编译能力。

目录只回答「有哪些 MCP、需要什么凭据、提供哪些工具、怎么装」，不托管任何凭据，也不代理运行期 MCP 流量。

## Requirements
### Requirement: 上游目录同步
系统 SHALL 从官方 MCP Registry 按精确名称或分页游标拉取服务器条目，并以 registry 完整名称为幂等键写入目录。

同一名称重复同步 MUST NOT 产生第二条目录记录。单条记录解析或写入失败 MUST NOT 中断整次同步，该条计入 `skippedCount` 并使本次同步以 `PARTIAL` 状态收尾。

上游文档 MUST 原样存档，使其可完整还原；检索与判定所需字段作为派生列另行落库。

#### Scenario: 按名称清单同步
- **WHEN** 管理员提交一组 registry 完整名称
- **THEN** 系统逐条拉取其最新版本并写入目录，返回成功名称列表与跳过计数

#### Scenario: 重复同步同一名称
- **WHEN** 同一名称被再次同步
- **THEN** 目录中该条记录被更新而非新增，条目总数不变

#### Scenario: 清单中混入不存在的名称
- **WHEN** 名称清单中有一条上游不存在
- **THEN** 该条计入跳过，其余条目正常入库，同步状态为 `PARTIAL`

#### Scenario: 上游条目已下架
- **WHEN** 已入库条目在上游被删除
- **THEN** 系统将其标记为下架而不物理删除，避免破坏下游已建立的引用

### Requirement: 可托管性判定
系统 SHALL 由 `server.json` 推导每个条目的可托管性，取值为 `yes`、`needs_input` 或 `desktop_only`，并附带原因码。

判定 MUST 按固定优先级执行：仅 stdio、仅 legacy SSE、端点非 HTTPS、需要多个密钥、含非密钥 URL 变量、其余可托管。结构性不支持的形态 MUST 先于凭据细节判定。

不可托管或需补输入的条目 MUST 给出原因码，使调用方能区分「换一个 MCP」与「改由客户端本地安装」。

#### Scenario: 仅提供本地发行包
- **WHEN** 条目只有 `packages` 而没有 `remotes`
- **THEN** 判定为 `desktop_only`，原因码为 `STDIO_ONLY`

#### Scenario: 仅提供 legacy SSE 传输
- **WHEN** 条目的 `remotes` 全部为 `sse` 类型
- **THEN** 判定为 `desktop_only`，原因码为 `LEGACY_SSE`

#### Scenario: 端点含租户变量
- **WHEN** 端点 URL 含非密钥的模板变量
- **THEN** 判定为 `needs_input`，原因码为 `URL_VARIABLE`，并在条目上列出待补填的变量

#### Scenario: 需要多个密钥
- **WHEN** 条目的远程端点需要两个及以上密钥
- **THEN** 判定为 `desktop_only`，原因码为 `MULTI_SECRET`

### Requirement: 凭据声明与端点分离
系统 SHALL 扫描请求头、URL 查询串、URL 路径与本地包环境变量四处，识别条目所需的全部密钥输入。

对可托管条目，系统 MUST 产出不含密钥的端点基址与独立的密钥放置声明（位置、参数名、变量名），MUST NOT 输出已拼入密钥的完整端点。

任何对外产物 MUST NOT 包含真实密钥，密钥位置一律渲染为占位符。

#### Scenario: 密钥位于 URL 查询参数
- **WHEN** 端点形如 `https://host/mcp?key={secret}` 且该变量标记为密钥
- **THEN** 端点基址为 `https://host/mcp`，密钥放置声明为查询位置及其参数名

#### Scenario: 密钥位于自定义请求头
- **WHEN** 条目声明了非 `Authorization` 的密钥请求头
- **THEN** 鉴权形态识别为 API Key 请求头，密钥放置声明给出该头名

#### Scenario: 密钥位于本地包启动参数
- **WHEN** 密钥既不在环境变量也不在请求头，而在启动参数的模板变量中
- **THEN** 系统仍判定该条目需要密钥并列出该输入项

#### Scenario: 不可托管条目请求连接草稿
- **WHEN** 调用方为 `desktop_only` 条目请求组织连接草稿
- **THEN** 系统拒绝并返回参数无效，不产出任何端点配置

### Requirement: 目录检索
系统 SHALL 提供按关键词、分类与可托管性的分页检索，默认只返回已通过策展的条目。

关键词检索 MUST 同时支持中文与英文。检索 MUST NOT 匹配 registry 名称的反向域名前缀——该前缀表示发布平台，不构成条目语义。

#### Scenario: 中文关键词检索
- **WHEN** 用户以中文关键词检索
- **THEN** 标题或描述包含该词的条目被召回

#### Scenario: 关键词与发布平台同名
- **WHEN** 用户检索的词恰好是某个发布平台的名称
- **THEN** 结果只包含名称、标题或描述真正相关的条目，不包含仅因发布平台同名而匹配的条目

#### Scenario: 按可托管性过滤
- **WHEN** 调用方指定可托管性过滤条件
- **THEN** 结果只含该判定的条目

#### Scenario: 非法过滤值
- **WHEN** 可托管性过滤值不在允许取值内
- **THEN** 系统返回参数无效

### Requirement: 策展门禁
系统 SHALL 为每个条目维护策展状态，默认面向调用方的检索只返回已通过策展的条目。

未通过策展的条目 MUST NOT 出现在默认检索结果中。策展状态变更 MUST 立即影响后续检索。

#### Scenario: 未策展条目不可见
- **WHEN** 条目处于待策展状态
- **THEN** 默认检索结果中不包含该条目

#### Scenario: 策展通过后可见
- **WHEN** 管理员将条目置为已通过
- **THEN** 该条目立即出现在默认检索结果中

#### Scenario: 非法策展状态
- **WHEN** 提交的策展状态不在允许取值内
- **THEN** 系统返回参数无效且不修改任何条目

### Requirement: 安装配置编译
系统 SHALL 把条目编译为目标客户端可直接写入的配置，覆盖 Claude Code、opencode、MCPHub 三种终端客户端方言与组织连接草稿。

服务名 MUST 由服务端统一规范化为客户端可接受的形式，同一条目在任何客户端下产出的服务名必须一致。

指定了不存在的版本时，系统 MUST 返回未找到，MUST NOT 静默回退到其他版本。

#### Scenario: 远程条目编译到不同客户端
- **WHEN** 同一远程条目分别编译到 Claude Code 与 opencode
- **THEN** 两者容器键、类型标记与启用字段按各自方言产出，服务名一致

#### Scenario: 本地条目编译
- **WHEN** 本地发行包条目编译到 opencode
- **THEN** 启动命令合并为单个数组，环境变量使用该方言的键名

#### Scenario: 容器镜像条目编译
- **WHEN** 条目的发行包为容器镜像
- **THEN** 启动命令带交互式与自动清理前缀，镜像位于参数末位

#### Scenario: 请求不可用的形态
- **WHEN** 为只有远程端点的条目请求本地形态配置
- **THEN** 系统返回参数无效

#### Scenario: 请求未收录的版本
- **WHEN** 调用方指定目录中不存在的版本
- **THEN** 系统返回未找到

### Requirement: 外部批量导入
系统 SHALL 支持从官方 Registry 以外的第三方数据源（如 Smithery）批量导入 MCP 条目，每条条目包含 server.json 文档与可选工具清单。

批量导入 MUST 接受调用方指定的数据源标识（slug），系统自动确保该数据源存在。单条条目写入失败 MUST NOT 中断整批导入，该条计入跳过计数。

从 Smithery 等托管平台导入时，系统 MUST 从 `configSchema` 中识别密钥类配置项（字段名或描述命中 key/token/secret），将其映射为 server.json 的 secret header 声明，使派生判定能正确标记 `auth_kind` 与 `requires_secret`。

官方 server.json 没有 OAuth 概念。对于 identity-scoped 服务（Gmail、Slack、GitHub 等），其 configSchema 可能为空但实际需要用户 OAuth 授权。导入工具 MUST 按平台规则补标 `auth_kind = OAUTH` 与 `credential_mode_hint = per_member`。

#### Scenario: 批量导入含工具清单的条目
- **WHEN** 管理员提交一批 MCP 条目，每条含名称、远程端点与工具清单
- **THEN** 系统逐条构造 server.json、派生判定并写入目录，工具来源标记为 IMPORT

#### Scenario: 从 configSchema 识别密钥
- **WHEN** 导入的条目 configSchema 含名为 braveApiKey 的必填字段
- **THEN** 系统将其映射为 secret header，派生 auth_kind 为 APIKEY_HEADER，requires_secret 为 true

#### Scenario: identity-scoped 服务补标 OAuth
- **WHEN** 导入的条目名称命中 identity-scoped 关键字（如 gmail）且 configSchema 为空
- **THEN** 该条目的 auth_kind 标记为 OAUTH，credential_mode_hint 标记为 per_member

#### Scenario: 批量导入中单条失败
- **WHEN** 一批 300 条中有 2 条因工具名重复约束冲突
- **THEN** 其余 298 条正常入库，2 条计入跳过，导入状态为 PARTIAL

#### Scenario: 指定数据源自动创建
- **WHEN** 导入请求指定 sourceSlug 为 smithery 且该数据源不存在
- **THEN** 系统自动创建该数据源（类型为 IMPORT）并继续导入

### Requirement: 目录浏览界面
Web 端 SHALL 提供 MCP 目录页与详情页，目录页支持关键词检索、分类筛选与分页，页面状态同步进 URL。

详情页 MUST 展示条目的凭据要求、工具清单与各客户端安装配置。不可托管条目 MUST 在列表阶段即以徽标标明，MUST NOT 让用户进入配置流程后才发现不可用。

面向访客的界面 MUST NOT 暴露服务端到服务端的组织连接草稿。

#### Scenario: 检索状态可分享
- **WHEN** 用户输入关键词并选择分类
- **THEN** 条件写入 URL，该链接可分享并还原相同结果

#### Scenario: 不可托管条目的列表呈现
- **WHEN** 目录中存在仅限客户端本地安装的条目
- **THEN** 其卡片带明确徽标与原因说明

#### Scenario: 复制安装配置
- **WHEN** 用户在详情页选择目标客户端
- **THEN** 页面给出可直接复制的配置，密钥位置为占位符

