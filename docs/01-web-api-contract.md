# Web API 兼容契约

## 1. 契约基线

源 Web 的生成 schema 包含 208 个唯一 HTTP 路径：

| 路径族 | 数量 | 用途 |
|---|---:|---|
| `/api/v1` | 126 | 公共 API、认证、管理端、原生 registry 兼容 |
| `/api/web` | 73 | Web 专用别名和读模型 |
| `/api/cli` | 8 | SkillHub CLI |
| `/.well-known` | 1 | ClawHub registry 发现 |

冻结事实源按优先级为：

1. `web/src/api/generated/schema.d.ts` 的路径和 OpenAPI 类型。
2. `web/src/api/client.ts` 的实际请求方法、body、query 和错误处理。
3. 源 Java Controller 的状态码、header 和权限行为。

## 2. JSON envelope

除二进制接口外，成功和失败均使用同一外层结构：

```json
{
  "code": 0,
  "msg": "成功",
  "data": {},
  "timestamp": "2026-08-05T08:00:00Z",
  "requestId": "req_..."
}
```

- 成功 `code` 固定为 `0`。
- 失败 `code` 与 HTTP 状态码一致。
- `msg` 根据 `Accept-Language` 返回中英文文本。
- 分页固定为 `{items,total,page,size}`。
- Web client 同时兼容 envelope 与少量裸数据，但 Go 服务统一返回 envelope。

## 3. 二进制接口

以下能力不使用 JSON envelope：

- 默认版本、指定版本和标签版本的 bundle 下载。
- 技能文件、审核文件的原始内容读取。
- 审核包下载和 CLI 下载。

响应必须保留正确的 `Content-Type`、`Content-Length`、ETag/摘要和 `Content-Disposition`。

## 4. API 模块

| 模块 | 代表路径 | 认证 |
|---|---|---|
| Health | `/api/v1/health` | 匿名 |
| Auth | `/api/v1/auth/me`、`methods`、`providers`、`local/*` | 混合 |
| Account | `/api/v1/account/merge/*`、`/api/v1/user/profile` | Session |
| Token | `/api/v1/tokens` | Session + CSRF |
| Namespace | `/api/v1/namespaces`、`/api/web/namespaces/*` | 公开读/授权写 |
| Skill | `/api/v1/skills/*`、`/api/web/skills/*` | 可见性控制 |
| Search | `/api/v1/search`、`/api/web/skills` | 公开读/增强登录上下文 |
| Review | `/api/v1/reviews/*`、`/api/web/reviews/*` | namespace reviewer |
| Promotion | `/api/v1/promotions/*`、`/api/web/promotions/*` | 提交人或平台治理角色 |
| Governance | `/api/web/governance/*`、`/api/v1/admin/*` | 分角色 |
| Notification | `/api/web/notifications/*`、SSE | Session |
| Native CLI | `/api/cli/v1/*` | Bearer Token |
| ClawHub | `/.well-known/clawhub.json`、兼容 `/api/v1/*` | 混合 |

## 5. 前端运行时契约

- API base URL 由 `window.__SKILLHUB_RUNTIME_CONFIG__.apiBaseUrl` 提供，空值表示同源。
- Web 从 `XSRF-TOKEN` Cookie 读取 CSRF token，并在写请求发送 `X-XSRF-TOKEN`。
- 当前用户响应包含 `id`、展示信息、平台角色和命名空间角色映射。
- `401` 触发登录流程；`403` 表示已认证但无权限；`409` 表示状态或并发冲突。

## 6. 兼容验证

每个迁移模块至少覆盖：

- 正常响应的 JSON 结构和字段。
- 未登录、越权、参数错误、未找到和冲突状态码。
- `/api/v1` 与 `/api/web` 别名行为一致。
- Web TypeScript 类型检查和相关 feature test。
- 二进制内容与 header。

