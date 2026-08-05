# cli-compatibility Specification

## Purpose
TBD - created by archiving change migrate-skillhub-backend-to-go. Update Purpose after archive.
## Requirements
### Requirement: 原生 CLI API
系统 SHALL 提供 Bearer Token 认证的 whoami、搜索、发布校验、发布、解析、检查和下载能力，并保持原 CLI 使用的路径与字段。

#### Scenario: CLI 发布
- **WHEN** 已认证 CLI 上传合法技能包
- **THEN** 系统返回可被现有 CLI 解析的发布结果并应用统一发布状态机

### Requirement: ClawHub registry 兼容
系统 SHALL 提供 well-known 发现、canonical slug 查询、resolve、download、publish、star、undelete 和 whoami 兼容端点。

#### Scenario: Registry 发现
- **WHEN** 客户端请求 `/.well-known/clawhub.json`
- **THEN** 系统返回指向当前服务兼容 API 的 registry 元数据

#### Scenario: Canonical slug 映射
- **WHEN** 客户端使用兼容 canonical slug 查询技能
- **THEN** 系统按冻结映射规则解析到内部 namespace/skill 坐标

### Requirement: 完整性校验
系统 SHALL 在 resolve 和 check 响应中提供版本、摘要和可下载定位信息，使 CLI 能判断本地内容是否需要更新。

#### Scenario: 本地摘要一致
- **WHEN** CLI 提交的摘要与目标版本 bundle 摘要一致
- **THEN** 系统明确返回无需更新的结果

