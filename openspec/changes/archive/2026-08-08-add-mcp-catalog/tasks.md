# 实施任务

## 1. 前置核实

- [x] 1.1 核实上游 registry 可用性与端点形态 —— `/v0.1/servers?version=latest` 游标分页，`limit` 上限 100；按精确名称取版本走 `/servers/{urlencoded-name}/versions`，`?search=` 是子串匹配不可用于精确定位
- [x] 1.2 核实 `server.json` 的密钥声明位置 —— 实测存在四处：`remotes[].headers[].isSecret`、`remotes[].variables.*.isSecret`、`packages[].environmentVariables[].isSecret`、`packages[].runtimeArguments[].variables.*.isSecret`
- [x] 1.3 核实 opencode 的服务名约束 —— `jugglework-desktop/apps/app/src/app/mcp.ts` 的 `validateMcpServerName` 要求 `^[A-Za-z0-9_-]+$`，registry 的 `com.amap/amap-maps` 不满足
- [x] 1.4 核实管理员角色口径 —— 复用 `skill_handler.go:395` 的 `labelAdmin` 形态，即 `SKILL_ADMIN` 或 `SUPER_ADMIN`

## 2. 数据层

- [x] 2.1 新增 `server/migrations/006_mcp_catalog.sql`：六张表，时间列统一 `TIMESTAMPTZ`
- [x] 2.2 `mcp_source` 预置 `official`（REGISTRY）与 `manual`（MANUAL）两行
- [x] 2.3 枚举列加 CHECK 约束：`transport` / `credential_placement` / `credential_mode_hint` / `auth_kind` / `hostable` / `curation_status` / `probe_source` / 同步状态
- [x] 2.4 `mcp_server` 与 `mcp_server_version` 互为外键，`latest_version_id` 在版本行插入后回填
- [x] 2.5 建索引：`curation_status + updated_at DESC`、`hostable + transport`、`server_name`、检索文档 GIN

## 3. 领域逻辑

- [x] 3.1 `types.go` 定义 `ServerJSON` 解析视图与全部枚举常量
- [x] 3.2 `serverjson.go` 实现 `Derive()`：传输、凭据放置、密钥计数、URL 变量、端点拆分、`hostable` 六级判定
- [x] 3.3 实现 `NormalizeServerName()`：取 `/` 右半段并规整为 `^[A-Za-z0-9_-]+$`
- [x] 3.4 实现 `DisplayTitle()`：上游缺 title 时退回名称末段，末段为 `mcp`/`server` 等通用词时再退回厂商名
- [x] 3.5 实现 `credentialModeHint()`：仅匹配名称末段 + 标题 + 端点主机名，不匹配 registry 反向域名前缀
- [x] 3.6 `labels.go` 实现 13 分类关键字归类
- [x] 3.7 `install.go` 实现四种客户端方言编译，密钥一律渲染为 `<YOUR_XXX>` 占位符
- [x] 3.8 oci 型补 `docker run -i --rm` 前缀 —— 缺 `-i` 会让 stdio 拿不到标准输入
- [x] 3.9 `jugglework-connection` 输出 `endpointUrlBase` + `secretPlacement`，对 `desktop_only` 条目返回 `ErrInvalid`

## 4. 仓储与服务

- [x] 4.1 `repository.go` 实现 `Upsert`：单事务写服务器、版本、检索文档、工具清单，以 `name` 为幂等键
- [x] 4.2 实现 `Search`：tsvector + ILIKE 双路召回，ILIKE 匹配 `server_name` 而非完整 `name`
- [x] 4.3 实现 `Detail`：从存档 `server.json` 现算 `setupInputs`，不落库
- [x] 4.4 `ServerDocument` 指定了不存在的版本时返回 `ErrNotFound`，不静默回退到最新版
- [x] 4.5 `registry.go` 实现上游客户端，单条解析失败只跳过不中断整页
- [x] 4.6 `service.go` 编排 `SyncNames` / `SyncLatest` / `ImportManual` / `SetCuration`，失败计入 `skipped` 并以 `PARTIAL` 收尾
- [x] 4.7 `seed.go` 定义 9 条 registry 精确名称清单 + 高德手工条目

## 5. HTTP 层

- [x] 5.1 `mcp_handler.go` 注册 5 条公开只读路由，同时挂 `/api/v1` 与 `/api/web`
- [x] 5.2 注册 3 条管理员路由，限 `SKILL_ADMIN`/`SUPER_ADMIN`
- [x] 5.3 路径参数解码 —— registry 名称带斜杠，调用方 URL 编码后由 `mcpServerName()` 统一解码
- [x] 5.4 `messages.go` 补 13 条中英文案
- [x] 5.5 `config.go` 新增 `MCPRegistryBaseURL`，`main.go` 装配服务

## 6. Web 端

- [x] 6.1 `api/types.ts` 新增 MCP 类型，`api/client.ts` 新增 `mcpApi` 四个方法
- [x] 6.2 `features/mcp/` 实现查询 hooks、徽标组件、卡片、安装配置面板
- [x] 6.3 `/mcp` 目录页：搜索、分类筛选、分页，状态同步进 URL
- [x] 6.4 `/mcp/$name` 详情页：两栏版式，主栏 Tabs（安装配置 / server.json / 工具清单），边栏概览与配置项
- [x] 6.5 路由与导航注册，`/mcp` 并入与 `/search` 相同的居中定宽容器
- [x] 6.6 中英文案齐全

## 7. 测试

- [x] 7.1 `serverjson_test.go` 覆盖六种 `hostable` 形态、名称规范化、标题回退、凭据模式前缀污染
- [x] 7.2 `install_test.go` 覆盖四种方言、oci 前缀、密钥与端点分离、不可用变体拒绝
- [x] 7.3 `integration_test.go` 覆盖同步幂等、手工导入、检索过滤、中文召回、策展门禁、安装配置端到端
- [x] 7.4 Web 侧覆盖查询 key 归一与中英文案完整性
- [x] 7.5 `layout-main-content.test.ts` 锁定 `/mcp` 与 `/search` 容器一致

## 8. 验证

- [x] 8.1 真实 PostgreSQL 执行迁移，重复执行幂等
- [x] 8.2 从真实 registry 同步 9 条 + 手工导入高德，共 10 条，判定结果逐条核对
- [x] 8.3 四种客户端方言产物逐一核对，`endpointUrlBase` 确认不含密钥
- [x] 8.4 stdio 型请求组织连接草稿返回 400
- [x] 8.5 中英双语渲染实测，无控制台错误
- [x] 8.6 `go test ./...` 与 `pnpm typecheck && pnpm lint && pnpm test` 全绿
