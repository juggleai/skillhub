# 部署、数据迁移与切流条件

## 运行拓扑

目标运行单元只有 `web`、`server`、`postgres` 和持久化对象卷。`web` 通过 Nginx 提供静态资源并反向代理 `/api/`、`/.well-known/`；`server` 在启动时串行执行内嵌 PostgreSQL migration，并将技能包写入 `SKILLHUB_STORAGE_PATH`。编排中不存在 scanner、扫描队列或扫描存储。

本地容器启动：

```bash
cp .env.example .env
docker compose up --build
```

默认入口为 `http://localhost:3000`，Go 服务仅在 Compose 内网暴露 `8080`。

## 配置事实

| 配置 | 用途 | 生产要求 |
|---|---|---|
| `SKILLHUB_DATABASE_URL` | PostgreSQL DSN | 使用独立账号、TLS 和密钥托管 |
| `SKILLHUB_STORAGE_PATH` | 技能对象根目录 | 必须挂载持久卷并纳入备份 |
| `SKILLHUB_SECURE_COOKIES` | Session Cookie Secure 标志 | HTTPS 环境必须为 `true` |
| `SKILLHUB_PUBLIC_BASE_URL` | Web/CLI 对外地址 | 使用最终 HTTPS 域名 |
| `SKILLHUB_TRUST_FORWARDED_PROTO` | 是否信任上游协议头 | 仅在可信反向代理会清洗请求头时开启 |
| `SKILLHUB_SESSION_TTL` | Web 会话有效期 | 按组织安全策略设置 |

## 数据迁移边界

Go schema 由 `server/migrations/001_*.sql` 至 `003_*.sql` 建立，迁移历史保存在 `schema_migration`。migration runner 使用 PostgreSQL advisory lock，允许多个实例同时启动但只执行一次迁移。

从 Java 版本迁移时的数据顺序固定为：

1. 用户、身份绑定、本地凭据、角色绑定；
2. 命名空间与成员关系；
3. 技能、版本、文件、标签与版本标签；
4. 审核、提升、举报、收藏、评分、订阅、通知和审计；
5. 技能对象文件；
6. 重建 `skill_search_document` 并校验 latest/version/file 指针。

源系统 scanner 数据不迁移。目标 `skill_version.status` 不接受 `SCANNING` 或 `SCAN_FAILED`；历史扫描中版本必须依据源业务最终事实映射为 `PENDING_REVIEW`、`PUBLISHED`、`REJECTED`、`UPLOADED` 或 `YANKED`。无法确认最终状态的数据不得自动发布。

对象迁移后必须校验 `bundle_sha256`、每个 `skill_file.sha256`、文件数量与总字节数。数据库切换和对象目录切换必须属于同一发布窗口；任一校验失败时继续使用旧系统写入口。

## 切流验收

生产切流前必须满足：

- PostgreSQL 全量备份和对象存储快照可恢复；
- 迁移记录、行数、OWNER 唯一约束、latest 指针和对象 hash 校验通过；
- Go 全量测试、Web typecheck/test/build、源 CLI 合约和关键 HTTP 冒烟通过；
- 反向代理限制上传体积，启用 HTTPS、Secure Cookie 和可信代理头策略；
- 旧服务进入只读或停止写入后完成增量数据核对；
- 回滚时 DNS/网关可恢复旧入口，且旧数据库和对象存储未被目标服务反向写入。

## 尚需外部接入的能力

以下能力不属于当前仓库内可独立完成的生产配置：

- OAuth/OIDC 提供方和组织身份目录；当前运行时仅公布本地密码认证。
- 密码重置邮件/短信发送器；默认实现只受理请求，不向外部渠道发送验证码。
- 生产级共享对象存储；当前实现为单机文件系统，横向扩容必须挂共享持久卷或实现新的 `storage.Store`。
- 生产域名、TLS 证书、WAF/限流、日志采集、告警和备份系统。
- Java 生产数据的字段级转换脚本与停机窗口；其连接信息和真实数据分布不在本仓库中。

这些条件未完成时，容器编排适用于开发、验收和单实例部署，不构成生产切流授权。
