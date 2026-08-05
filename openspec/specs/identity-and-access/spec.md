# identity-and-access Specification

## Purpose
TBD - created by archiving change migrate-skillhub-backend-to-go. Update Purpose after archive.
## Requirements
### Requirement: 本地账户认证
系统 SHALL 支持本地账号注册、登录、登出、当前用户查询、修改密码和密码重置基础流程，并使用安全密码哈希。

#### Scenario: 登录成功
- **WHEN** ACTIVE 用户提交正确凭据
- **THEN** 系统创建会话并返回当前用户及平台角色

#### Scenario: 禁用用户登录
- **WHEN** DISABLED 用户提交正确凭据
- **THEN** 系统拒绝登录且不创建会话

### Requirement: Web Session 与 CSRF
系统 MUST 使用 HttpOnly Session Cookie 认证 Web 请求，并对非安全方法校验 `XSRF-TOKEN` Cookie 与 `X-XSRF-TOKEN` Header。

#### Scenario: 合法写请求
- **WHEN** 已登录请求携带匹配的 CSRF Cookie 和 Header
- **THEN** 系统继续执行业务处理

#### Scenario: CSRF 不匹配
- **WHEN** 写请求的 CSRF Cookie 和 Header 缺失或不匹配
- **THEN** 系统返回 403 统一错误响应

### Requirement: API Token
系统 SHALL 支持用户创建、分页查询、修改有效期和撤销 API Token，数据库只保存不可逆摘要。

#### Scenario: Bearer Token 认证
- **WHEN** CLI 携带未过期且未撤销的 Token
- **THEN** 系统解析用户、scope 和角色上下文

### Requirement: 分层授权
系统 MUST 同时支持平台角色 `SUPER_ADMIN`、`SKILL_ADMIN`、`USER_ADMIN`、`AUDITOR` 与命名空间角色 `OWNER`、`ADMIN`、`MEMBER`。

#### Scenario: 命名空间管理员操作
- **WHEN** ADMIN 管理所属命名空间成员或技能
- **THEN** 系统允许操作并写入审计日志

#### Scenario: 越权操作
- **WHEN** 用户缺少目标权限
- **THEN** 系统返回 403 且不改变业务状态

