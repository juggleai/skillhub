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

### Requirement: 用户资料自助查询
系统 SHALL 向已登录用户提供 `GET /api/v1/user/profile`，返回自视角的 `displayName`、`avatarUrl`、`email`、待处理变更请求和逐字段编辑策略。

当存在 `PENDING` 变更请求时，返回的 `displayName` 与 `avatarUrl` MUST 反映用户最近一次提交的值而非账户当前值，使提交者看到自己的待审内容。

#### Scenario: 无待审变更
- **WHEN** 已登录用户查询资料且没有待处理变更请求
- **THEN** 系统返回账户当前值，`pendingChanges` 为 null，并附带各字段的 `editable` 与 `requiresReview`

#### Scenario: 存在待审变更
- **WHEN** 已登录用户查询资料且存在 `PENDING` 变更请求
- **THEN** 系统返回该请求中提交的字段值，并在 `pendingChanges` 中给出状态、变更内容、审核意见和提交时间

#### Scenario: 变更被驳回后查询
- **WHEN** 用户最近一次变更请求状态为 `REJECTED`
- **THEN** 系统在 `pendingChanges` 中返回该驳回记录及审核意见，但 `displayName` 回落为账户当前值

#### Scenario: 未登录查询
- **WHEN** 请求未携带有效会话
- **THEN** 系统返回 401 且不泄露任何资料字段

### Requirement: 用户资料自助修改
系统 SHALL 向已登录用户提供 `PATCH /api/v1/user/profile`，按逐字段策略决定立即生效还是进入人工审核队列。

请求 MUST 至少包含一个可编辑字段；标记为 `editable: false` 的字段 MUST 被拒绝修改。提交新的变更请求时，该用户既有的 `PENDING` 请求 MUST 转为 `CANCELLED`，保证同一用户至多一条待审记录。

#### Scenario: 立即生效
- **WHEN** 用户修改的字段策略为不需要审核
- **THEN** 系统写入账户、记录 `APPROVED` 变更请求、刷新会话中的展示名，并返回 `APPLIED`

#### Scenario: 进入审核队列
- **WHEN** 用户修改的字段策略为需要审核且人工审核开关开启
- **THEN** 系统不修改账户，创建 `PENDING` 变更请求，并返回 `PENDING_REVIEW`

#### Scenario: 部分生效
- **WHEN** 单次请求同时包含需审核字段和不需审核字段
- **THEN** 系统立即应用不需审核字段、将需审核字段挂起，并返回 `PARTIALLY_APPLIED` 及两类字段清单

#### Scenario: 修改只读字段
- **WHEN** 用户提交 `email` 等 `editable: false` 的字段
- **THEN** 系统返回 400 且不创建变更请求

#### Scenario: 空请求
- **WHEN** 请求未包含任何可识别字段
- **THEN** 系统返回 400

#### Scenario: 覆盖既有待审请求
- **WHEN** 用户在已有 `PENDING` 请求时再次提交修改
- **THEN** 系统将原请求置为 `CANCELLED` 并创建新的 `PENDING` 请求

### Requirement: 资料变更审核
系统 SHALL 向 `USER_ADMIN` 与 `SUPER_ADMIN` 提供资料变更请求的分页查询、通过和驳回接口。

审核动作 MUST 仅对 `PENDING` 请求生效；驳回 MUST 携带审核意见。通过时系统 MUST 把请求中的字段写入账户并记录审核人和审核时间。

#### Scenario: 分页查询待审列表
- **WHEN** 管理员按 `status`、`page`、`size`、`sortDirection` 查询
- **THEN** 系统返回请求 ID、提交用户、当前展示名、申请展示名、状态、机器审核结果、审核人、审核意见和时间的分页结果

#### Scenario: 审核通过
- **WHEN** 管理员通过一条 `PENDING` 请求
- **THEN** 系统把变更写入账户、状态置为 `APPROVED`、记录审核人和审核时间

#### Scenario: 审核驳回
- **WHEN** 管理员携带审核意见驳回一条 `PENDING` 请求
- **THEN** 系统状态置为 `REJECTED`、保存审核意见，且不修改账户

#### Scenario: 驳回未填意见
- **WHEN** 驳回请求未携带审核意见
- **THEN** 系统返回 400 且不改变请求状态

#### Scenario: 重复审核
- **WHEN** 管理员对非 `PENDING` 状态的请求执行通过或驳回
- **THEN** 系统返回 409 且不改变请求状态

#### Scenario: 越权审核
- **WHEN** 不具备 `USER_ADMIN` 或 `SUPER_ADMIN` 的用户调用审核接口
- **THEN** 系统返回 403

### Requirement: 资料字段策略与审核开关
系统 SHALL 通过配置声明逐字段的 `editable` 与 `requiresReview`，并提供人工审核总开关。

默认配置 MUST 为人工审核关闭、`displayName` 可编辑且立即生效、`email` 只读。人工审核总开关关闭时，所有可编辑字段 MUST 立即生效，且 MUST NOT 产生待审记录。开关开启时 `displayName` 的 `requiresReview` MUST 随之为真。

#### Scenario: 默认配置下改名
- **WHEN** 未设置人工审核开关的部署中用户修改展示名
- **THEN** 修改立即写入账户，不产生 `PENDING` 请求，审核队列保持为空

#### Scenario: 开启人工审核
- **WHEN** 人工审核开关配置为开启
- **THEN** `displayName` 的修改进入待审队列而不直接写入账户

#### Scenario: 策略下发前端
- **WHEN** 前端查询资料
- **THEN** 系统返回与当前配置一致的字段策略，使前端据此决定是否渲染编辑入口

### Requirement: 资料变更审计
系统 MUST 为资料修改、审核通过和审核驳回写入审计日志，记录操作人、动作、目标和请求上下文。

#### Scenario: 记录变更前后值
- **WHEN** 资料修改立即生效
- **THEN** 系统写入包含变更字段与旧值快照的审计记录

#### Scenario: 记录审核动作
- **WHEN** 管理员通过或驳回变更请求
- **THEN** 系统以审核人身份写入 `PROFILE_REVIEW_APPROVE` 或 `PROFILE_REVIEW_REJECT` 审计记录

### Requirement: 机器审核不启用
本仓库 MUST NOT 提供机器审核实现，资料变更请求的机器审核结果 MUST 恒为 `SKIPPED`。

系统 MUST NOT 返回 `PASS` 或 `FAIL` 等表示已执行机器审核的结论，避免管理员据此误判。

#### Scenario: 提交变更请求
- **WHEN** 用户提交任意资料变更
- **THEN** 变更请求的机器审核结果为 `SKIPPED`，机器审核原因为空

#### Scenario: 审核列表展示
- **WHEN** 管理员查看审核列表
- **THEN** 机器审核结果列统一显示 `SKIPPED`，不展示未执行的检测结论

