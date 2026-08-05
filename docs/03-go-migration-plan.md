# Go 迁移模块与功能规划

## 1. 实施原则

- 以 Web/CLI 外部契约和领域状态为迁移单位，不逐类翻译 Java。
- 每个阶段形成可启动的纵向切片，完成最小构建与契约测试后进入下一阶段。
- PostgreSQL 是业务事实源；对象内容通过存储接口访问。
- 首阶段优先单实例正确性，多实例能力在生产切流前补齐。
- scanner 不属于目标架构。

## 2. 模块依赖

```text
cmd/server
    │
    ▼
httpapi ─────► auth/access
    │              │
    ├────► namespace
    ├────► skill ─────► storage
    ├────► review/governance
    ├────► notification
    └────► compat
                   │
                   ▼
          platform/postgres
```

业务模块不得反向依赖 HTTP DTO。`compat` 只能适配协议，不复制技能业务规则。

## 3. 阶段规划

| 阶段 | 模块/功能 | 前置 | 验收 |
|---|---|---|---|
| M0 | OpenSpec、事实文档、Web 复制 | 无 | OpenSpec strict valid，Web 文件完整 |
| M1 | 配置、HTTP middleware、envelope、health/ready | M0 | `go test ./...`，health contract |
| M2 | pgx、migration、基础 schema、本地 ObjectStore | M1 | 空库迁移和重跑幂等 |
| M3 | 本地认证、Session/CSRF、Token、RBAC | M2 | 登录/越权/CSRF contract |
| M4 | 命名空间与成员 | M3 | 状态、角色和 owner 唯一性测试 |
| M5 | 包校验、发布、版本、文件、下载、搜索 | M2-M4 | Web 发布到详情/下载主链路 |
| M6 | scanner-free 回归 | M5 | 不产生扫描状态，audit 返回空 |
| M7 | 审核、提升、举报、治理、通知、审计 | M5-M6 | 并发审核与权限测试 |
| M8 | 社交、标签、订阅、管理后台 | M5 | Web 对应 feature test |
| M9 | CLI 与 ClawHub 兼容 | M3、M5 | 源 CLI 集成测试 |
| M10 | Docker/Compose、完整 E2E、切流检查 | M1-M9 | 无 scanner 部署，关键 E2E 通过 |

## 4. 首批纵向切片

首批代码必须同时包含：

1. 可启动的 Go 进程和优雅关闭。
2. request ID、日志、recover、timeout、统一 envelope 和中英文消息。
3. `/api/v1/health`、`/ready`、`/api/v1/auth/providers`。
4. scanner audit 200 空列表兼容端点。
5. 对上述行为的 httptest。
6. 完整复用 Web，并配置开发代理指向 Go 服务。

该切片不声明认证、数据库和技能发布已经完成。

## 5. 数据迁移边界

### 空库

Go migration 直接建立整理后的基线 schema，不重放 Java 43 个迁移的全部中间态。

### 既有库

生产数据迁移需要独立执行：

- schema 字段映射和枚举盘点。
- 行数、主外键、唯一约束和 latest pointer 校验。
- 文件对象 key 与数据库 `storage_key` 对账。
- scanner 历史状态专项转换。
- 双读或只读回退窗口。

## 6. 回滚边界

- M0-M9 开发阶段通过停用 Go 服务回滚，不修改源项目。
- 生产切流前创建 PostgreSQL 和对象存储快照。
- Go migration 不提供自动破坏性 down migration；失败通过向前修复或快照恢复。
- Go 服务写入新 schema 后，旧 Java 服务能否回切必须由数据兼容检查确认，不能默认成立。

## 7. 生产切流前置条件

- 明确 OAuth/OIDC provider 和用户主键映射。
- 明确是否要求多实例 Session、分布式锁和限流。
- 明确生产对象存储为本地、MinIO 或 S3。
- 完成 208 条路径的差异审计或明确裁剪清单。
- 完成关键 Web E2E、CLI 集成、数据库备份恢复演练。
- 对外说明目标版本未执行安全扫描，避免把流程直通解释为安全检测结论。
