# Spec Delta: mcp-catalog

## Updated Requirement: 外部批量导入

系统 SHALL 支持从官方 Registry 以外的第三方数据源（如 Smithery）批量导入 MCP 条目，每条条目包含 server.json 文档与可选工具清单。

批量导入 MUST 接受调用方指定的数据源标识（slug），系统自动确保该数据源存在。单条条目写入失败 MUST NOT 中断整批导入，该条计入跳过计数。

从 Smithery 等托管平台导入时，系统 MUST 从 `configSchema` 中识别密钥类配置项（字段名或描述命中 key/token/secret），将其映射为 server.json 的 secret header 声明，使派生判定能正确标记 `auth_kind` 与 `requires_secret`。

官方 server.json 没有 OAuth 概念。对于 identity-scoped 服务（Gmail、Slack、GitHub 等），其 configSchema 可能为空但实际需要用户 OAuth 授权。导入工具 MUST 按平台规则补标 `auth_kind = OAUTH` 与 `credential_mode_hint = per_member`。

### Scenario: 批量导入含工具清单的条目
- **WHEN** 管理员提交一批 MCP 条目，每条含名称、远程端点与工具清单
- **THEN** 系统逐条构造 server.json、派生判定并写入目录，工具来源标记为 IMPORT

### Scenario: 从 configSchema 识别密钥
- **WHEN** 导入的条目 configSchema 含名为 braveApiKey 的必填字段
- **THEN** 系统将其映射为 secret header，派生 auth_kind 为 APIKEY_HEADER，requires_secret 为 true

### Scenario: identity-scoped 服务补标 OAuth
- **WHEN** 导入的条目名称命中 identity-scoped 关键字（如 gmail）且 configSchema 为空
- **THEN** 该条目的 auth_kind 标记为 OAUTH，credential_mode_hint 标记为 per_member

### Scenario: 批量导入中单条失败
- **WHEN** 一批 300 条中有 2 条因工具名重复约束冲突
- **THEN** 其余 298 条正常入库，2 条计入跳过，导入状态为 PARTIAL

### Scenario: 指定数据源自动创建
- **WHEN** 导入请求指定 sourceSlug 为 smithery 且该数据源不存在
- **THEN** 系统自动创建该数据源（类型为 IMPORT）并继续导入
