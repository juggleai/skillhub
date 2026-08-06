# 技术设计

## Context

前端已按源 Java 服务契约实现完毕，Go 服务缺失对应实现。设计目标是让现有前端零改动可用，因此响应结构必须逐字段对齐 `web/src/api/client.ts` 中已声明的类型。

源实现参考 `/Users/panyantong/Downloads/skillhub-main`：

| 关注点 | 源文件 |
|---|---|
| 自助接口 | `server/skillhub-app/.../controller/UserProfileController.java` |
| 审核接口 | `server/skillhub-app/.../controller/admin/AdminProfileReviewController.java` |
| 变更领域逻辑 | `server/skillhub-domain/.../domain/user/UserProfileService.java` |
| 审核领域逻辑 | `server/skillhub-domain/.../domain/user/ProfileReviewService.java` |
| 表结构 | `server/skillhub-app/.../db/migration/V27__profile_change_request.sql` |
| 字段策略默认值 | `server/skillhub-app/src/main/resources/application.yml` 的 `skillhub.profile` |

## Goals / Non-Goals

**Goals**

- 前端 `settings/profile` 与管理端审核页零改动恢复可用。
- 响应字段名、状态枚举、分页结构与源契约一致。
- 变更与审核动作可审计。

**Non-Goals**

- 不实现机器审核（敏感词检测）。源项目该能力为可插拔接口且开源默认无实现，本仓库同样不提供。
- 不新增 `avatarUrl` 的编辑能力。源实现的 `applyChanges` 也只处理 `displayName`，`avatarUrl` 仅在响应中回显。
- 不做资料变更的通知推送。源项目通过 `ProfileReviewSubmittedEvent` 发事件，本仓库通知体系不在本次范围。

## Decisions

### 决策一：机器审核落地为恒定 SKIPPED

源实现有 `machine_result` 字段，取值 `PASS`/`FAIL`/`SKIPPED`，由可插拔的 `ProfileModerationService` 决定；开源默认实现是恒通过的 no-op。

本仓库已确立 scanner-free 立场——`openspec/specs/scanner-free-lifecycle/spec.md` 要求安全审计返回空集合而非伪造 `SAFE` 结论。资料机器审核采用同一原则：保留 `machine_result` 列以维持前端契约，但恒定写入 `SKIPPED`，绝不写 `PASS`。

*理由*：写 `PASS` 会让管理员误以为系统做过敏感词检测。`SKIPPED` 如实表达"未执行"。

*代价*：前端审核列表的机器结果列信息量为零。可接受——本来就没有检测能力。

### 决策二：人工审核默认关闭

源配置 `SKILLHUB_PROFILE_HUMAN_REVIEW_ENABLED` 默认 `true`，本仓库改为默认 `false`。`displayName.requiresReview` 仍绑定该开关，语义与源一致，只是默认值相反。

*理由*：当前部署只有一个管理员账号，默认开启会让每次改名都卡在人工队列。需要审核的场景置一个环境变量即可开启，不需要改代码。

*代价*：默认配置下审核队列恒为空，三条审核接口在开关打开前拿不到数据。**接口仍必须实现**——前端管理页无条件调用，不实现就是 404，正是本次要修的问题。

*注意*：这是与源项目行为不同的一处。升级或对齐源项目时需要显式设置该环境变量，不能假设两边默认值相同。

### 决策三：同一用户至多一条 PENDING 请求

提交新变更时把既有 `PENDING` 置为 `CANCELLED`，与源实现 `cancelPendingRequests` 一致。

*理由*：避免审核队列里同一用户堆积多条互相矛盾的改名申请，管理员无从判断以哪条为准。

### 决策四：复用 account 模块而非新建模块

资料能力放进既有 `server/internal/account/`，与账号合并、管理员用户管理同属一个模块。

*理由*：`account_handler.go` 已承载 `/api/v1/admin/users/*`，审核接口的鉴权与之同级；拆新模块会把用户域切碎。

### 决策五：待审值在自助查询中前置显示

`GET /api/v1/user/profile` 在存在 `PENDING` 请求时返回申请值而非账户值，与源实现一致。

*理由*：用户提交改名后刷新页面，若看到旧名字会以为提交失败而重复提交。

*注意*：此处返回的是"自视角"值，其他用户看到的仍是账户当前值。两者语义不同，实现时不可复用同一查询。

## Risks / Trade-offs

**风险一：PG13 的 JSONB 与时间戳类型**
源迁移用 `TIMESTAMP`，本仓库既有迁移统一用 `TIMESTAMPTZ`。新表跟随本仓库约定使用 `TIMESTAMPTZ`，避免同库内时区语义不一致。GIN 索引在 PG13 上可用，无兼容问题。

**风险二：会话展示名刷新 —— 已核实解除**
`auth/repository.go:223` 的 `findBySession` 每次请求都 JOIN `user_account` 现读 `display_name`、`email`、`avatar_url`，会话不缓存用户快照。资料写入账户后下一次请求自然读到新值，无需移植源实现的 `refreshSession`/`attachToAuthenticatedSession` 逻辑。

**风险三：审核列表的 N+1 查询**
列表需要提交人用户名和审核人展示名，逐行查 `user_account` 会产生 N+1。应在单条 SQL 中 join 两次 `user_account`。

## Migration Plan

1. 新增 `server/migrations/005_user_profile.sql`，建表与四个索引。
2. 迁移 runner 自动执行，无需停机；新表无既有数据，无回填。
3. 回滚：删除路由注册即可让前端回到当前的 404 退化状态；表可保留，不影响其他功能。

## Open Questions

- 审核队列是否需要接入现有 `governance_notification` 表，给提交人发通知？本次按 Non-Goal 排除，若产品要求可另开 change。
- `avatarUrl` 的编辑与上传是否纳入路线图？当前前端不提供该编辑入口，暂不处理。
