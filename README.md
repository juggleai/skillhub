# Juggle SkillHub

当前仓库承载 SkillHub 的 Go 服务端迁移与复用后的 React Web。规格和实施进度由 OpenSpec 变更 `migrate-skillhub-backend-to-go` 管理。

## 目录

```text
docs/       原项目分析、API 契约、scanner-free 语义与迁移规划
openspec/   proposal、design、capability specs 与 tasks
server/     Go 服务端、PostgreSQL migration 和本地对象存储
web/        复用的 React 19 / TypeScript / Vite Web
scripts/    纵向冒烟测试
```

## 已实现

- Go 配置、优雅关闭、request ID、日志、recover、timeout、CORS、统一响应和中英文消息。
- `/api/v1/health`、`/ready`、runtime config、认证方式目录。
- PostgreSQL 连接、事务辅助和三份内嵌基线 migration。
- 本地对象存储的原子写、读取、删除和路径安全校验。
- 本地认证、Session/CSRF、API Token、RBAC、用户治理、密码重置和账号合并。
- 命名空间生命周期、成员管理和唯一 OWNER 所有权转让。
- scanner-free 技能发布、审核、搜索、版本、文件、下载、标签和社交能力。
- 提升、举报、隐藏/yank、治理中心、通知偏好和审计日志。
- 源 CLI `/api/cli/v1` 与 ClawHub 兼容层。
- Web scanner UI 清理、开发代理、生产构建和 Nginx 反向代理。
- 不含 scanner 的 Go/Web/PostgreSQL Compose 编排。

## 本地启动

服务端要求 PostgreSQL 可用：

```bash
cd server
export SKILLHUB_DATABASE_URL='postgres://skillhub:skillhub@localhost:5432/skillhub?sslmode=disable'
export SKILLHUB_STORAGE_PATH='./data/objects'
go run ./cmd/server
```

Web 默认将 `/api` 和 `/oauth2` 代理到 `http://localhost:8080`：

```bash
cd web
pnpm install --frozen-lockfile
pnpm dev
```

## 验证

```bash
make test-server
make test-web
make build-web
```

真实 PostgreSQL 纵向冒烟测试需要传入专用测试数据库，脚本会启动临时 Go 进程，但不会创建或删除数据库：

```bash
SKILLHUB_TEST_DATABASE_URL='postgres://localhost/skillhub_test?sslmode=disable' make smoke-web-go
```

## Scanner 约束

目标项目不包含 scanner 服务、队列、表、配置或部署单元。技能包同步协议校验通过后直接进入对应的发布/审核状态；兼容安全审计查询返回空集合，不伪造安全扫描结果。
