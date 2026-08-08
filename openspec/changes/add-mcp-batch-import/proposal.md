# 新增 MCP 目录批量导入接口

## Why

当前目录只有两种写入路径：从官方 Registry 同步（`SyncNames` / `SyncLatest`）和单条手工录入（`ImportManual`）。手工录入走 `"manual"` 固定来源，无法区分第三方 ETL 数据源（如 Smithery），也没有批量 API。

事实依据：

- Smithery Registry 提供 7000+ 托管 MCP，含完整工具清单与鉴权声明，是官方 Registry 之外的第二个可用全量源。
- `ImportManual` 硬编码来源为 `"manual"`，无法区分数据来自手工录入还是外部 ETL。
- 没有批量导入 HTTP 端点，灌入 300 条数据只能编译独立 Go 程序直连数据库。

## What Changes

- 新增 `Service.ImportWithSource`：与 `ImportManual` 逻辑一致，增加 `sourceSlug` 参数指定数据来源。
- 新增 `Service.EnsureSource` / `Repository.EnsureSource`：确保指定 slug 的数据源存在，不存在则创建（`IMPORT` 类型）。
- 新增 `POST /api/v1/admin/mcp/import` 批量导入端点：接收最多 32MB 的 JSON 数组，逐条构造 server.json 并调用 `ImportWithSource`，单条失败只跳过不中断。
- 新增 `server/cmd/import-mcp/` 命令行工具：从 Smithery JSON 批量导入，含 configSchema 密钥识别与 OAuth 补标。

**BREAKING**: 无。`ImportManual` 改为委托 `ImportWithSource`，行为不变。

## Impact

- 受影响规格：`mcp-catalog` 新增「外部批量导入」Requirement
- 受影响代码：
  - `server/internal/mcp/service.go`（`ImportWithSource`、`EnsureSource`）
  - `server/internal/mcp/repository.go`（`EnsureSource`）
  - `server/internal/platform/httpserver/mcp_handler.go`（`importBatch` 端点）
  - `server/cmd/import-mcp/`（命令行导入工具）
