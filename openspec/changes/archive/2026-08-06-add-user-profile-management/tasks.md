# 实施任务

## 1. 前置核实

- [x] 1.1 核实 `auth.Service.CurrentUser` 是否每次从 `user_account` 读取 —— `auth/repository.go:223` 的 `findBySession` 每次 JOIN `user_account` 现读，会话不缓存快照，无需会话刷新逻辑
- [x] 1.2 核实 `audit_log` 写入辅助 —— 复用 `governance/service.go:746` 的 `writeAudit(ctx, tx, actor, action, targetType, targetID, requestID, details)` 形态

## 2. 数据层

- [x] 2.1 新增 `server/migrations/005_user_profile.sql`：`profile_change_request` 表，字段 `id/user_id/changes/old_values/status/machine_result/machine_reason/reviewer_id/review_comment/created_at/reviewed_at`，时间列用 `TIMESTAMPTZ`
- [x] 2.2 `status` 加 CHECK 约束限定 `PENDING/MACHINE_REJECTED/APPROVED/REJECTED/CANCELLED`
- [x] 2.3 建索引：`user_id`、`status`、`created_at DESC`、`changes` GIN
- [x] 2.4 确认迁移被 `migrations.go` 的 embed 收录，且在 PG13 上执行通过

## 3. 配置

- [x] 3.1 `config.go` 新增 `ProfileHumanReviewEnabled`，环境变量 `SKILLHUB_PROFILE_HUMAN_REVIEW_ENABLED`，**默认 `false`**（与源项目默认值相反，见 design.md 决策二）
- [x] 3.2 定义字段策略结构，默认 `displayName{editable:true, requiresReview:随开关}`、`email{editable:false, requiresReview:false}`
- [x] 3.3 同步更新 `server/.env.example` 与 `.env.example`

## 4. 领域逻辑

- [x] 4.1 `account` 模块新增变更请求仓储：创建、按用户查最近一条、按状态分页、取消用户既有 PENDING、按 ID 加载
- [x] 4.2 实现 `GetProfile`：读账户 + 最近一条 `PENDING`/`REJECTED` 请求，`PENDING` 时用申请值覆盖 `displayName`/`avatarUrl`
- [x] 4.3 实现 `UpdateProfile`：校验非空、拒绝只读字段、按策略拆分立即生效与待审字段、取消既有 PENDING、写 `old_values` 快照、返回 `APPLIED`/`PENDING_REVIEW`/`PARTIALLY_APPLIED`
- [x] 4.4 机器审核结果恒写 `SKIPPED`，`machine_reason` 留空
- [x] 4.5 实现 `ListProfileReviews`：单条 SQL 两次 join `user_account` 取提交人用户名与审核人展示名，避免 N+1；`PENDING` 按 `created_at` 排序，其余按 `reviewed_at`
- [x] 4.6 实现 `ApproveProfileReview`：仅 `PENDING` 可操作，写账户、置 `APPROVED`、记审核人与时间；非 PENDING 返回冲突
- [x] 4.7 实现 `RejectProfileReview`：审核意见必填，置 `REJECTED` 并保存意见，不改账户
- [x] 4.8 三类动作写审计：`PROFILE_UPDATE`、`PROFILE_REVIEW_APPROVE`、`PROFILE_REVIEW_REJECT`

## 5. HTTP 层

- [x] 5.1 注册 `GET /api/v1/user/profile`，会话鉴权，未登录 401
- [x] 5.2 注册 `PATCH /api/v1/user/profile`，会话鉴权 + CSRF
- [x] 5.3 注册 `GET /api/v1/admin/profile-reviews`，限 `USER_ADMIN`/`SUPER_ADMIN`
- [x] 5.4 注册 `POST /api/v1/admin/profile-reviews/{id}/approve` 与 `/reject`，同样限管理员角色
- [x] 5.5 响应字段逐一比对 `web/src/api/client.ts:1100-1128`（自助）与 `:1263-1290`（审核列表），字段名和可空性完全一致

## 6. 测试

- [x] 6.1 迁移测试：新表与索引在 PG13 建成
- [x] 6.2 自助查询：无待审、有 PENDING、有 REJECTED、未登录四种场景
- [x] 6.3 自助修改：立即生效、进审核、部分生效、只读字段拒绝、空请求拒绝、覆盖既有 PENDING
- [x] 6.4 审核：分页与排序、通过、驳回、驳回缺意见、重复审核、越权
- [x] 6.5 审核开关关闭（默认）时所有可编辑字段立即生效且不产生待审记录；开关开启时 `displayName` 进队列
- [x] 6.6 审计记录断言：三类动作各写一条，含操作人与目标
- [x] 6.7 `make test-server` 全量通过

## 7. 联调与部署

- [x] 7.1 本地起服务走通改名 → 待审 → 驳回/通过 → 展示新名完整链路（经 HTTP API 验证，未走浏览器 UI）
- [x] 7.2 确认 `settings/profile` 页编辑入口恢复渲染、全局错误提示消失 —— 已由使用者在浏览器确认通过
- [x] 7.3 交叉编译发布到 hk-ali，确认迁移 005 执行成功
- [x] 7.4 线上验证 5 条路径返回非 404
