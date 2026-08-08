# 新增 MCP 服务器目录

## Why

SkillHub 只收录 Skill，没有任何 MCP 服务器信息。而 MCP 已成为客户端接入外部能力的主要形态，用户要用某个 MCP 时只能自行上网查找端点与鉴权方式。

事实依据：

- `jugglework-desktop/apps/app/src/app/constants.ts` 的 `MCP_QUICK_CONNECT` 是 7 条硬编码目录（notion、linear、sentry、stripe、context7、jugglework-cloud、jugglework-ui），每加一个 MCP 都要发版。
- `jugglework-desktop/.../project-extensions/connector-picker-modal.tsx` 的「从 MCP 中心添加」入口标记为「即将支持」并置灰，源码注释 `{/* TIPS: MCP 中心尚未实现，先占位置灰。 */}`。
- `jugglework-server/webconsole/.../mcp-connections-screen.tsx` 添加 MCP 只能盲打：`classifySmartAddInput` 要求管理员先知道名称或 URL，系统内没有「有哪些 MCP 可选」的信息源。
- 官方 registry `registry.modelcontextprotocol.io/v0.1` 无鉴权、无 CORS 限制，实测抽样 2000 条中 84.2% 的传输与鉴权形态可被组织托管，是可用的全量数据源。

官方 ecosystem-vision 明确预期 subregistry 做 ETL，第三方镜像是预期用法。SkillHub 已有 PostgreSQL + tsvector 检索与策展模型，把 MCP 目录建成第二个受管域的边际成本很低。

## What Changes

- 新增 `mcp_source` / `mcp_server` / `mcp_server_version` / `mcp_server_tool` / `mcp_server_search_document` / `mcp_sync_run` 六张表与迁移 `006_mcp_catalog.sql`。
- 新增 `server/internal/mcp` 领域包：上游同步、`server.json` 派生判定、分类归类、四种客户端方言的安装配置编译。
- 新增公开只读接口：`GET /mcp/servers`、`/mcp/servers/{name}`、`/mcp/servers/{name}/versions`、`/mcp/servers/{name}/install-config`、`/mcp/labels`，同时挂在 `/api/v1` 与 `/api/web` 两个前缀下。
- 新增管理员接口：`POST /api/v1/admin/mcp/seed`、`POST /api/v1/admin/mcp/sync`、`PUT /api/v1/admin/mcp/servers/{name}/curation`，限 `SKILL_ADMIN` 与 `SUPER_ADMIN`。
- 新增配置项 `SKILLHUB_MCP_REGISTRY_BASE_URL`，留空时使用官方 registry。
- 新增 Web 页面 `/mcp` 目录页与 `/mcp/$name` 详情页，导航新增 MCPs 入口；导航「搜索」改称 Skills。

**BREAKING**: 无。纯新增表、路由与页面，不改动既有接口的路径、方法或响应结构。

## Impact

- 受影响规格：新增 `mcp-catalog`
- 受影响代码：
  - `server/migrations/006_mcp_catalog.sql`
  - `server/internal/mcp/`（领域模型、派生判定、仓储、上游客户端、编译器、种子）
  - `server/internal/platform/httpserver/mcp_handler.go`、`handler.go`、`messages.go`
  - `server/internal/platform/config/config.go`、`server/cmd/server/main.go`
  - `web/src/pages/mcp.tsx`、`web/src/pages/mcp-detail.tsx`、`web/src/features/mcp/`
  - `web/src/api/{types,client}.ts`、`web/src/app/{router,layout,layout-main-content}.tsx`
- 部署：需执行新迁移；首批目录数据由管理员调用 `POST /api/v1/admin/mcp/seed` 灌入，不随迁移自动拉取，避免启动时依赖外网。
- 下游：`jugglework-server` 可通过 `/api/v1` 前缀做服务端到服务端的选品代理；`install-config?client=jugglework-connection` 产出组织连接草稿。
