# SkillHub 源项目分析

## 1. 项目定位

源项目 `/Users/panyantong/Downloads/skillhub-main` 是企业内部可自托管的 Agent Skill Registry，提供技能包发布、发现、版本管理、组织空间、审核治理、社交互动、Web 管理端和 CLI 协议兼容。

源项目规模基线：

| 范围 | 数量 |
|---|---:|
| 服务端主代码与资源 | 670 个文件 |
| 服务端测试 | 218 个文件 |
| Web `src` | 394 个文件 |
| Web E2E | 51 个文件 |
| PostgreSQL migration | 43 个 |
| OpenAPI 唯一路径 | 208 个 |

## 2. 源技术架构

| 层 | 技术 | 职责 |
|---|---|---|
| Web | React 19、TypeScript、Vite、TanStack Query/Router、Radix UI | 门户、工作台、治理后台 |
| Server | Java 21、Spring Boot 3.2.3、Spring Security、Spring Data JPA | HTTP、领域规则、认证、治理 |
| Database | PostgreSQL 16、Flyway | 业务事实、全文搜索、审计 |
| Cache/Queue | Redis 7、Redisson | Session、限流、锁、异步 stream |
| Storage | LocalFile、S3/MinIO | 技能文件和 bundle |
| Scanner | Python/FastAPI 外部服务 | 异步安全扫描；目标项目删除 |

## 3. 服务端模块事实

| 源模块 | 主要能力 | Go 目标包 |
|---|---|---|
| `skillhub-app` | 启动、Controller、DTO、应用服务、查询仓库、任务与 SSE | `cmd/server`、`internal/httpapi`、各业务模块 `service` |
| `skillhub-domain` | 实体、状态机、规则、repository interface、领域事件 | `internal/skill`、`namespace`、`review`、`governance` |
| `skillhub-auth` | 本地认证、OAuth、Device Flow、Token、RBAC、账号合并 | `internal/auth`、`internal/access` |
| `skillhub-search` | PostgreSQL 全文搜索 SPI 与实现 | `internal/search` |
| `skillhub-storage` | 本地与 S3 对象存储 | `internal/storage` |
| `skillhub-infra` | JPA repository、scanner adapter、通用基础设施 | `internal/platform/postgres`；scanner 部分删除 |
| `skillhub-notification` | 站内通知、SSE、邮件 | `internal/notification` |

目标采用 Go 模块化单体。HTTP handler、应用用例、领域规则和基础设施之间保持单向依赖，不复制 Spring bean/module 数量。

## 4. 核心领域

### 4.1 身份与授权

- 用户主键在所有 API、审计和关联字段中为字符串。
- 平台角色：`SUPER_ADMIN`、`SKILL_ADMIN`、`USER_ADMIN`、`AUDITOR`。
- 命名空间角色：`OWNER`、`ADMIN`、`MEMBER`。
- Web 使用 Session 与 CSRF；CLI 使用 Bearer API Token；OAuth/OIDC 是可扩展认证来源。

### 4.2 命名空间

- `GLOBAL` 空间全局唯一，内置 slug 为 `global`。
- `TEAM` 空间支持创建、成员管理、冻结、归档和所有权转让。
- `FROZEN` 只读；`ARCHIVED` 对外不可见。

### 4.3 技能与版本

- 技能坐标为 `@{namespace}/{skill}`。
- 技能容器状态与版本状态分离。
- `latest_version_id` 只表示当前可分发版本指针。
- visibility 为 `PUBLIC`、`NAMESPACE_ONLY`、`PRIVATE`；hidden 是独立治理覆盖层。
- 技能包必须在根目录包含 `SKILL.md`，服务端保存解析元数据、manifest、单文件摘要和 bundle。

### 4.4 治理

- 普通公开发布进入命名空间审核；管理员可直发。
- 团队技能可申请提升到 global。
- 举报、隐藏、yank、用户治理均写审计日志并产生通知。

### 4.5 社交与分发

- 收藏、评分、订阅形成用户列表和计数。
- Web、原生 CLI 与 ClawHub 兼容层共享同一领域事实和权限判断。

## 5. 目标目录

```text
.
├── docs/                         # 探索、契约与迁移规划
├── openspec/                     # OpenSpec 规格和任务事实源
├── server/
│   ├── cmd/server/               # 进程入口
│   ├── internal/
│   │   ├── platform/             # config/http/postgres/storage
│   │   ├── auth/                 # 身份、会话、Token
│   │   ├── access/               # RBAC 与 namespace role
│   │   ├── namespace/            # 空间与成员
│   │   ├── skill/                # 技能包、版本、文件、标签
│   │   ├── review/               # 审核与提升
│   │   ├── governance/           # 举报、治理、审计
│   │   ├── notification/         # 通知与 SSE
│   │   └── compat/               # CLI 与 ClawHub 兼容
│   └── migrations/               # Go 目标 schema
└── web/                          # 复用的 React Web
```

## 6. 不迁移内容

- `scanner/` 全目录。
- scanner deployment、Helm template、Compose service、验证脚本和监控项。
- Java Maven module、JAR、`target/` 和 Spring 专属配置。
- 源项目中的依赖缓存、前端构建产物和开发机状态。

