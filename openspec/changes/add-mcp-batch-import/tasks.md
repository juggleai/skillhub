# 实施任务

## 1. 服务层

- [x] 1.1 `ImportWithSource(ctx, sourceSlug, raw, tools, curation)` — 与 `ImportManual` 一致，增加 sourceSlug 参数
- [x] 1.2 `ImportManual` 改为委托 `ImportWithSource(ctx, "manual", ...)`，行为不变
- [x] 1.3 `EnsureSource(ctx, slug, name, baseURL, kind)` — 确保数据源存在，`ON CONFLICT DO NOTHING`

## 2. 仓储层

- [x] 2.1 `Repository.EnsureSource` — `INSERT ... ON CONFLICT (slug) DO NOTHING`

## 3. HTTP 层

- [x] 3.1 `POST /api/v1/admin/mcp/import` 端点，限 `SKILL_ADMIN` / `SUPER_ADMIN`
- [x] 3.2 请求体上限 32MB，接收 `{sourceSlug, sourceName, sourceBaseUrl, curation, servers[]}`
- [x] 3.3 每条 server 含 name / title / description / version / remotes / tools，自动构造 server.json 调用 `ImportWithSource`
- [x] 3.4 单条失败只跳过并记录 error，不中断整批；返回 imported / skipped / results

## 4. 命令行工具

- [x] 4.1 `server/cmd/import-mcp/` 从 Smithery JSON 批量导入
- [x] 4.2 configSchema 密钥字段识别 → 构造 secret header → Derive 自动判定 APIKEY_HEADER
- [x] 4.3 identity-scoped MCP 的 OAuth 补标（Derive 无法推导 OAuth）

## 5. 规格

- [x] 5.1 更新 `mcp-catalog` spec 新增「外部批量导入」Requirement
