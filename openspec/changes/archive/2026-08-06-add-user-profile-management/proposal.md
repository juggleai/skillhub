# 补齐用户资料管理与资料变更审核

## Why

Go 服务未实现 `/api/v1/user/profile` 与 `/api/v1/admin/profile-reviews` 两组接口，前端调用返回 404。

事实依据：

- 前端 `web/src/api/client.ts` 的 `profileApi`、`adminApi.getProfileReviews/approveProfileReview/rejectProfileReview` 共调用 5 条路径，Go 服务的 124 条 `/api/v1` 路由中一条都没有注册，线上实测全部返回 `{"code":404,"msg":"接口不存在"}`。
- 这些路径存在于 `web/src/api/generated/schema.d.ts`，该文件由 `pnpm generate-api` 从源 Java 服务的 `/v3/api-docs` 生成，前端是照源契约写的。
- `server/migrations/` 没有 `profile_change_request` 表，缺的是整块能力，不是路由接线遗漏。

用户可见后果：`settings/profile` 页面 `fieldPolicies` 为空对象，`hasEditableFields` 恒为 false，编辑入口不渲染，页面退化为只读，同时触发全局错误提示；管理端资料变更审核列表拉不到数据。

该缺口同时违反已归档的 `web-application-reuse` 规格中「Web API 契约兼容」要求。

## What Changes

- 新增 `profile_change_request` 表与迁移 `005_user_profile.sql`。
- 新增自助资料接口：`GET /api/v1/user/profile`、`PATCH /api/v1/user/profile`。
- 新增审核接口：`GET /api/v1/admin/profile-reviews`、`POST /api/v1/admin/profile-reviews/{id}/approve`、`POST /api/v1/admin/profile-reviews/{id}/reject`，限 `USER_ADMIN` 与 `SUPER_ADMIN`。
- 新增字段策略与审核开关配置，默认 `displayName` 可编辑且立即生效，`email` 只读；人工审核为可选开关，默认关闭。
- 资料变更、审核通过、审核驳回写入 `audit_log`。
- 机器审核在本仓库落地为不启用：机器结果恒为 `SKIPPED`，与既有 scanner-free 立场一致，不伪造审核结论。

**BREAKING**: 无。纯新增路由，不改动既有接口的路径、方法或响应结构。

## Impact

- 受影响规格：`identity-and-access`
- 受影响代码：
  - `server/migrations/005_user_profile.sql`、`migrations/migrations.go`
  - `server/internal/account/`（资料读写与审核领域逻辑）
  - `server/internal/platform/httpserver/account_handler.go`（5 条路由注册）
  - `server/internal/platform/config/config.go`（字段策略与人工审核开关）
- 前端：无需改动，现有页面按原契约即可工作。
- 部署：需执行新迁移；`SKILLHUB_PROFILE_HUMAN_REVIEW_ENABLED` 未设置时默认关闭人工审核，改名立即生效，审核队列恒为空。三条审核接口仍必须实现——前端管理页无条件调用，缺失即 404。
