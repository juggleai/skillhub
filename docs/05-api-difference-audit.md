# API 差异审计

## 已保持的契约

- Web 主路径同时提供 `/api/web` 与 `/api/v1` 兼容入口，JSON 使用 `code/msg/data/timestamp/requestId` envelope。
- 文件预览和 zip 下载保持二进制响应，不包 JSON envelope，并设置 `X-Content-Type-Options: nosniff`。
- `/api/cli/v1` 保持源 CLI 所需的 whoami、搜索、resolve、下载、删除、发布预检与发布字段。
- `/.well-known/clawhub.json` 返回 `/api/v1`；canonical slug 规则为 global 直接使用 slug，其他空间使用 `namespace--slug`。
- ClawHub 搜索、resolve、下载、详情、发布、收藏、删除和恢复使用原始 JSON/302 形式，不套 Web envelope。

## scanner-free 差异

- 目标服务不存在 scanner 组件、队列、配置、表或部署单元。
- 普通公开/空间发布同步校验后直接进入 `PENDING_REVIEW`，私有发布进入 `UPLOADED`，超级管理员发布进入 `PUBLISHED`。
- 安全审计查询返回 HTTP 200 与空列表。
- ClawHub `moderation` 只返回未标记可疑/未阻断的兼容字段；`engineVersion`、`updatedAt` 和扫描摘要为空，不表示执行过扫描。

## 有意保留的运行差异

- OAuth provider 列表当前为空，本地账号是可运行认证方式。
- 密码重置发送器默认不接外部邮件服务。
- ObjectStore 当前落在本地/共享文件系统，而非源项目的外部对象存储实现。
- 搜索使用 PostgreSQL `tsvector`，排序和召回分值不保证与源 Java 实现逐项相同，但返回结构、可见性边界和分页语义一致。
- 版本对比返回文件级新增、修改和删除摘要；不生成文本 hunk。

## 安全与权限边界

- Web 写请求使用 Session + CSRF；CLI/ClawHub 写请求使用 Bearer Token scope。
- 审核采用数据库条件更新抢占 `PENDING` 状态，并发请求只能成功一次。
- 私有、空间可见技能的搜索、resolve、文件和下载共同使用服务层可见性判断。
- 用户治理、技能治理和审计分别限制 `USER_ADMIN`、`SKILL_ADMIN`/`SUPER_ADMIN`、`AUDITOR`/管理员角色。
