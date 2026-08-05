# namespace-and-governance Specification

## Purpose
TBD - created by archiving change migrate-skillhub-backend-to-go. Update Purpose after archive.
## Requirements
### Requirement: 命名空间管理
系统 SHALL 支持命名空间创建、查询、更新、冻结、解冻、归档、恢复、删除、所有权转让和成员批量管理。

#### Scenario: 冻结命名空间
- **WHEN** OWNER 或授权管理员冻结命名空间
- **THEN** 现有内容保持可读但新版本发布被拒绝

#### Scenario: 所有权转让
- **WHEN** OWNER 将所有权转给现有有效成员
- **THEN** 新成员变为 OWNER，原 OWNER 降为 ADMIN，且同一空间只有一个 OWNER

### Requirement: 技能审核
系统 SHALL 为普通用户发布的 PUBLIC/NAMESPACE_ONLY 版本创建审核任务，并支持列表、详情、文件预览、通过、拒绝和撤回。

#### Scenario: 审核通过
- **WHEN** 有权限的审核人通过 PENDING 任务
- **THEN** 版本变为 PUBLISHED、更新 latest pointer 并记录审核人与时间

#### Scenario: 并发审核
- **WHEN** 两个审核人同时处理同一任务
- **THEN** 仅一个状态更新成功，另一个收到冲突错误

### Requirement: 提升和举报治理
系统 SHALL 支持团队技能提升到 global、技能举报处理、隐藏/恢复、版本 yank 和用户治理操作。

#### Scenario: 提升通过
- **WHEN** SKILL_ADMIN 通过合法提升申请
- **THEN** 系统创建或更新目标 global 技能并保留来源关系

### Requirement: 审计和通知
系统 MUST 为权限和治理关键操作写入审计日志，并向相关用户创建可查询、可标记已读的通知。

#### Scenario: 治理状态变化
- **WHEN** 审核、提升或举报状态改变
- **THEN** 系统在同一业务提交中保存审计事实并创建接收方通知

