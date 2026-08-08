# PRD：SkillHub MCP 目录与组织托管分发

| 项 | 值 |
| --- | --- |
| 版本 | v1.0 |
| 日期 | 2026-08-08 |
| 涉及系统 | juggle-skillhub、jugglework-server、jugglework-desktop |
| 规模 | 大型（预估 45–60 人天） |
| 依据 | docs/06–14 |

---

## 1. 背景

### 1.1 现状数据

- **桌面端 MCP 目录是 7 条硬编码。** `jugglework-desktop/apps/app/src/app/constants.ts` 的 `MCP_QUICK_CONNECT` 写死 7 个条目（notion、linear、sentry、stripe、context7、jugglework-cloud、jugglework-ui），每增加一个 MCP 都要发版。
- **桌面端 MCP 中心入口已置灰等待近半年。** `connector-picker-modal.tsx` 中 `from_mcp_hub`（"从 MCP 中心添加"）标记为"即将支持"，源码注释 `{/* TIPS: MCP 中心尚未实现，先占位置灰。 */}`。
- **webconsole 添加 MCP 只能盲打。** `mcp-connections-screen.tsx` 的 smart add 要求管理员先在别处知道 MCP 的名称或 URL，`planSmartAdd` 才能做后续判定。系统内没有任何"有哪些 MCP 可选"的信息源。
- **官方 registry 有 2000+ 条可用条目**（实测抽样，`registry.modelcontextprotocol.io/v0.1`，无鉴权、无 CORS 限制），其中 84.2% 的传输与鉴权形态可被组织托管。

### 1.2 问题

管理员想给团队配一个 MCP（如高德地图），当前必须：自己上网找到这个 MCP → 找到它的端点 URL → 猜它的鉴权方式 → 在 Connectors 页手工输入 → 失败了不知道为什么。

成员侧则只有 7 条硬编码可选，且这 7 条中 5 条是 OAuth 型，需要各自授权。

### 1.3 机会

官方 registry 的 ecosystem-vision 明确预期 subregistry 做 ETL，第三方镜像是预期用法。SkillHub 已有 PostgreSQL + tsvector 检索、skill 治理与策展模型，把 MCP 目录建成第二个受管域的边际成本很低。

---

## 2. 目标与非目标

### 2.1 目标

| # | 目标 | 衡量 |
| --- | --- | --- |
| G1 | 管理员能在 webconsole 里浏览、搜索、选中一个 MCP 并完成组织级配置 | 从进入 Connectors 页到成员可用 ≤ 3 分钟，全程不离开 webconsole |
| G2 | 组织凭据不落到任何成员终端 | 成员机器上的 `opencode.jsonc` 与资源快照中不出现任何明文密钥 |
| G3 | 目录覆盖官方 registry 全量并可检索 | 首批入库 ≥ 1000 条，中文关键词可召回 |
| G4 | 管理员在选品阶段就能判断"这个 MCP 能不能托管" | 列表页直出 `hostable` 判定，导入失败率 < 5% |

### 2.2 非目标（本期不做）

| # | 非目标 | 原因 |
| --- | --- | --- |
| N1 | desktop 直连公开源（方式二） | 需先有 `policy.mcpDirectSourceEnabled` 治理开关，见 docs/11，排 V2 |
| N2 | SkillHub 托管凭据 | jugglework-server 已有 AES-GCM + 三级授权 + OAuth 事务，重做只增泄露面 |
| N3 | SkillHub 做运行期 MCP 网关 | 分发平台不做运行时，见 docs/08 §5 |
| N4 | stdio 型 MCP 的组织托管 | `ExternalMCPConnection` 强制 https，结构性不支持，见 docs/13 §2.1 |
| N5 | 目录条目的社区提交与评论 | 首期只做官方 registry 同步 + 运营手工录入 |

---

## 3. 用户与场景

### 3.1 角色

| 角色 | 系统 | 关心 |
| --- | --- | --- |
| **组织管理员** | webconsole | 给团队配什么 MCP、Key 放哪、谁能用 |
| **组织成员** | desktop | 我有哪些工具可用，要不要自己配 |
| **平台运营** | SkillHub 后台 | 目录质量、策展、同步健康 |

### 3.2 场景一：配一个共享 Key 的 MCP（高德地图）

> 张明是某地产科技公司的技术负责人，团队 40 人用 JuggleWork Desktop 做需求分析。业务要查地块周边配套，他想给全组织配上高德地图 MCP。公司已有一个高德开放平台企业账号，一把 Key 全公司用，**不可能让 40 个人各自去申请**。

1. 张明打开 webconsole → Connectors 页 → 点「从 SkillHub 目录浏览」
2. 搜索"地图"，第一条就是高德地图，徽标显示「共享 Key · 12 个工具」
3. 点「添加」→ 步骤 1 核对信息（端点、传输、鉴权方式、工具清单）
4. 步骤 2 填 Key。凭据模式默认选中「全组织共用一把 Key」——这是目录给的建议值
5. 步骤 3 选「全体成员」，归入插件「地图与位置服务」
6. 完成。系统提示"连接成功，发现 12 个工具"
7. 团队成员的桌面端下次同步后出现「高德地图 · 已托管」，**没有"连接"按钮，没有填 Key 的表单**

**关键约束**：那把 Key 加密存在服务端，成员的机器上永远拿不到。

### 3.3 场景二：配一个每人授权的 MCP（GitHub）

> 同一个张明，还想让团队用 GitHub MCP 管 Issue 和 PR。但 GitHub 的令牌代表"某个人"——共享一把等于全组织用他的身份提交代码。

1. 同样的浏览 → 搜索 GitHub → 徽标显示「每人授权 · 41 个工具」
2. 步骤 2 的凭据模式**锁死在「每位成员各自授权」且不可切换**，只需勾选申请的权限范围
3. 步骤 3 选范围 → 完成
4. 成员的桌面端出现「GitHub · 待连接」，各自点「连接」走 OAuth 授权自己的账号

**关键约束**：`credentialModeHint` 决定第 2 步的形态。选错会导致越权。

### 3.4 场景三：选到一个不能托管的 MCP

> 张明搜"文件"，看到 Filesystem MCP，很想要。

1. 该条目徽标是灰色的「仅桌面端」，主按钮是「详情」而非「添加」
2. 说明文字：「本地运行型，组织无法托管凭据。成员可在桌面端自行安装」
3. 张明理解了，不会点进去配半天才发现配不成

**关键约束**：`hostable` 判定必须在**列表页**出现，不能等到导入失败才告知。

---

## 4. 三方职责

| 系统 | 本期职责 | 工作量 |
| --- | --- | --- |
| **juggle-skillhub** | 目录的采集、存储、检索、策展、编译产出 | 新建，约 25 人天 |
| **jugglework-server** | 来源注册、目录代理、导入编排、凭据放置扩展 | 增量，约 18 人天 |
| **jugglework-desktop** | — | **无需实现** |

### 4.1 desktop 无需实现的依据

本期链路完全落在 desktop **已实现**的托管路径上：

```ts
// extensions-store.ts:869 — 引用型 payload 分支已存在
if (payload.juggleworkManaged === "den_external_mcp") {
  const id = readNonEmptyString(payload.externalMcpConnectionId);
  files.push({ path: `den#mcp-connection.${id}`, ... });
  continue;                        // 不写 opencode.jsonc，不落任何凭据
}

// extension-items.ts:99 — 共享托管的 UI 文案已存在
if (connection.credentialMode === "shared") return t("extension_items.managed_label");
```

运行期调用经 Agent Gateway 的 `mcp:<连接ID>:<工具名>` 能力名，由服务端注入凭据。

**需在联调阶段验证而非改代码的一点**：`extension-items.ts:133` 的 `orgConnectionCanRender` 对 `shared` 模式要求 `connection.connected === true`。服务端 `SetAPIKey` 会把 `CredentialHealth` 置为 `connected`，需确认该值正确投影到 `DenExternalMcpConnection.connected`，否则共享型条目不渲染。此项列入 AC，不计入 desktop 工作量。

---

## 5. 功能需求

### F1 目录数据采集（SkillHub）

**输入**：官方 registry `GET /v0.1/servers?version=latest&limit=100&cursor=`（游标分页，limit 上限 100）

**处理**：
1. 逐页拉取，`server.json` **原样存入 JSONB**（上游 schema `2025-12-11` 与 `2025-09-29` 双版本并存且在演进，不做字段拆解式落库）
2. 抽取检索投影：`name`、`title`、`description`、`version`、`repository.url`、`_meta.*.status`
3. 计算派生字段：`server_name`（取 `/` 右半段，跨源冲突加来源前缀，满足 opencode 的 `^[A-Za-z0-9_-]+$`）、`requires_secret`、`transport`、`credential_placement`、`secret_count`、`url_variables`、`hostable`
4. 写入 `mcp_sync_run` 记录本次同步的起止、条数、错误

**输出**：`mcp_server` + `mcp_server_version` 行，`mcp_server_search_document` 的 tsvector 更新

**异常**：
- 上游 5xx / 超时 → 本页重试 3 次，仍失败则中断本次同步并保留游标，`mcp_sync_run.status = PARTIAL`
- 单条记录字段缺失（无 `name` 或既无 `packages` 也无 `remotes`）→ 跳过并计入 `skipped_count`，不中断
- 同步期间上游条目被删除 → 本地标 `status = DELISTED`，**不物理删除**（可能已被组织导入）

**TIPS：`requires_secret` 必须扫三处**——`packages[].environmentVariables[].isSecret`、`packages[].runtimeArguments[].variables.*.isSecret`、`remotes[].headers[].isSecret` 及 `remotes[].variables.*.isSecret`。GitHub MCP 的密钥一个都不在 `environmentVariables` 里。

### F2 `hostable` 判定（SkillHub）

**输入**：单条 `server.json`

**处理**：按序判定，命中即返回

| 序 | 条件 | 结果 | 原因码 |
| --- | --- | --- | --- |
| 1 | 无 `remotes`，仅 `packages` | `desktop_only` | `STDIO_ONLY` |
| 2 | `remotes` 全部为 `type: sse` | `desktop_only` | `LEGACY_SSE` |
| 3 | 需要 ≥2 个密钥 | `desktop_only` | `MULTI_SECRET` |
| 4 | URL 含非密钥变量（租户/实例） | `needs_input` | `URL_VARIABLE` |
| 5 | 其余 | `yes` | — |

**输出**：`hostable` 枚举 + `hostable_reason`

**异常**：`remotes[].url` 非 https → `desktop_only` / `NOT_HTTPS`

### F3 目录检索接口（SkillHub）

**输入**：`GET /api/v1/mcp/servers?q=&label=&hostable=&transport=&cursor=&limit=`

**处理**：tsvector 全文检索（中英双语）+ 标签过滤 + `curation_status = APPROVED` 过滤，游标分页

**输出**：

```json
{
  "items": [{
    "name": "com.amap/amap-maps",
    "serverName": "amap-maps",
    "title": "高德地图",
    "summary": "地理编码、路径规划、天气查询、POI 搜索",
    "labels": ["Web Services"],
    "transport": "streamable-http",
    "credentialPlacement": "query",
    "credentialModeHint": "shared",
    "authHint": "APIKEY_QUERY",
    "secretCount": 1,
    "urlVariables": [],
    "toolCount": 12,
    "hostable": "yes",
    "hostableReason": null,
    "latestVersion": "0.0.8",
    "curation": "APPROVED"
  }],
  "nextCursor": "com.amap/amap-maps:0.0.8",
  "total": 1284
}
```

**异常**：`limit > 100` → 400 `invalid_request`；游标失效 → 400 并提示重新从首页开始

### F4 连接草稿编译（SkillHub）

**输入**：`GET /api/v1/mcp/servers/{name}/install-config?client=jugglework-connection`

**处理**：把 `server.json` 编译成 jugglework-server 可直接建连接的草稿，完成端点模板与密钥的分离

**输出**：

```json
{
  "name": "高德地图",
  "endpointUrlTemplate": "https://mcp.amap.com/mcp?key={amap_key}",
  "endpointUrlBase": "https://mcp.amap.com/mcp",
  "transport": "streamable-http",
  "credentialModeHint": "shared",
  "authHint": "APIKEY_QUERY",
  "secretPlacement": { "in": "query", "name": "key", "variable": "amap_key" },
  "setupInputs": [{
    "name": "amap_key", "isSecret": true, "isRequired": true,
    "description": "高德开放平台申请的 Key",
    "applyUrl": "https://lbs.amap.com/api/mcp-server"
  }],
  "sourceServerName": "com.amap/amap-maps",
  "version": "0.0.8"
}
```

**异常**：`hostable != yes|needs_input` → 422 并回传 `hostableReason`

**TIPS：`endpointUrlBase` 与 `secretPlacement` 是分离的关键。** 端点模板里的密钥变量必须被剥离出来单独声明，否则管理员填的 Key 会随 `EndpointURL` 明文入库并下发全组织。

### F5 来源注册（jugglework-server）

**输入**：`POST /api/v1/skillhub-sources { baseUrl, apiToken?, allowedLabels[] }`

**处理**：
1. `OutboundURLPolicy.Validate` 校验 baseUrl（https、非私网）
2. 打 `GET {baseUrl}/api/v1/mcp/catalog/meta` 探活
3. `apiToken` 走 AES-GCM 加密存储
4. 写 `skillhub_source`

**输出**：`{ id, name, catalogCount, labelCount, status }`

**异常**：
- 探活失败 → 400 `source_unreachable`，附上游 HTTP 状态
- baseUrl 指向私网 → 400 `invalid_request`（SSRF 防护，不透出细节）
- 同组织重复 baseUrl → 409 `source_exists`

### F6 目录代理（jugglework-server）

**输入**：`GET /api/v1/skillhub-sources/:id/catalog?q=&label=&cursor=`

**处理**：服务端到服务端转发至 SkillHub，**执行 `allowed_labels_json` 过滤**（策展范围的执行点），结果缓存 15 分钟

**输出**：与 F3 同构，附 `cachedAt`

**异常**：
- 上游不可达且有缓存 → 200 + `stale: true` + `cachedAt`
- 上游不可达且无缓存 → 503 `catalog_unavailable`
- 来源 `status = disabled` → 403

**TIPS：必须服务端代理，不能让浏览器直连 SkillHub。** 私有云 webconsole 大概率不出公网；代理层同时是策展范围与审计的唯一执行点。

### F7 导入编排（jugglework-server）

**输入**：`POST /api/v1/skillhub-sources/:id/import`

```json
{
  "serverName": "com.amap/amap-maps",
  "version": "0.0.8",
  "connection": {
    "name": "高德地图",
    "endpointUrl": "https://mcp.amap.com/mcp",
    "authType": "apikey",
    "credentialMode": "shared",
    "apiKeyPlacement": "query",
    "apiKeyName": "key",
    "urlVariables": {}
  },
  "credential": { "apiKey": "<明文，仅此一跳>" },
  "access": { "orgWide": true, "teamIds": [], "memberIds": [] },
  "plugin": { "marketplaceId": "mkt_xxx", "name": "地图与位置服务", "createIfMissing": true }
}
```

**处理**（单事务）：
1. 建 `ExternalMCPConnection`
2. 凭据 AES-GCM 入 `ExternalMCPConnectionCredential`
3. **验活**：按 `apiKeyPlacement` 注入凭据，跑 `initialize` + `tools/list`，结果写 `ExternalMCPTool`
4. 建 `ExternalMCPConnectionAccessGrant`
5. 建/挂 `Plugin` + `ConfigObject(type=mcp)`，payload 为引用型：
   ```json
   { "juggleworkManaged": "den_external_mcp", "externalMcpConnectionId": "mcpconn_xxx" }
   ```
   `ConfigObjectVersion.SourceRevisionRef` 记 `com.amap/amap-maps@0.0.8`
6. 建 `PluginMCPConnectionBinding`
7. 写 `skillhub_import`
8. 组织资源版本 +1

**输出**：`{ connectionId, pluginId, toolCount, tools[] }`

**异常**：
- 第 3 步验活失败 → **整事务回滚**，返回 422 + 下游错误码，明确区分「凭据无效」「端点不可达」「协议不兼容」三类
- OAuth 型 → 跳过第 2、3 步（无凭据可验），连接建成 `credentialHealth = pending`，成员各自授权后转 `connected`
- 同一 `serverName` 已导入 → 409 `already_imported` + 已有 `connectionId`

**TIPS：验活必须在事务内且失败即回滚。** 否则会留下一个填了错 Key、成员看得见却用不了的连接。

### F8 更新检测（jugglework-server）

**输入**：`GET /api/v1/skillhub-sources/:id/updates`

**处理**：拿 `skillhub_import` 全部 `source_server_name` + `imported_version`，向 SkillHub 批量查最新版本，比对

**输出**：`[{ serverName, importedVersion, latestVersion, endpointChanged: bool }]`

**异常**：上游条目已下架 → 标 `delisted: true`

**TIPS：`endpointChanged` 是重点。** 版本变了但端点没变，管理员无需操作；端点变了必须提示，否则连接会静默失效。

---

## 6. UI 交互

### 6.1 Sources 页（webconsole）—— 新增第三张卡片

副标题需从「连接 GitHub 或 Bitbucket…」改为覆盖三类来源。

```
┌────────────────────────────────────────────────────────────────────┐
│ 🔌 来源                                                 [Preview]  │
│ 连接 GitHub、Bitbucket 或 SkillHub 目录。关联后，其中的插件、       │
│ Skill 与 MCP 会出现在插件页面。                                     │
└────────────────────────────────────────────────────────────────────┘

┌──────────────────────────────┐   ┌──────────────────────────────┐
│ ⬛ GitHub          ● 已连接  │   │ ⬛ Bitbucket       即将支持  │
│                  [连接另一个] │   │                    [即将支持] │
├──────────────────────────────┤   └──────────────────────────────┘
│ 👤 @jugglework-labs           │
│    由 张明 添加 · 2026-07-12  │   ┌──────────────────────────────┐
│                               │   │ 🧩 SkillHub        ● 已连接  │
│ 已配置的仓库                  │   │                        [管理] │
│  ⑂ labs/plugins           ⚙  │   ├──────────────────────────────┤
│  ⑂ labs/internal-skills   ⚙  │   │ 🌐 skillhub.example.com       │
│  [+ 添加仓库]                 │   │    目录 1,284 条 · 2 小时前同步│
└──────────────────────────────┘   │    可见分类 3 / 13            │
                                    │                               │
                                    │ 已导入的 MCP                  │
                                    │  🗺 高德地图      共享 Key ⚙ │
                                    │  🐙 GitHub        每人授权 ⚙ │
                                    │  🔍 Firecrawl     共享 Key ⚙ │
                                    │  [+ 浏览目录]                 │
                                    └──────────────────────────────┘
```

**未连接态**：

```
┌──────────────────────────────┐
│ 🧩 SkillHub       ○ 未连接   │
│                        [连接] │
│ 连接 MCP 目录，浏览并一键为   │
│ 团队配置 MCP 服务器。         │
└──────────────────────────────┘
```

### 6.2 连接来源对话框

与 GitHub 不同，这里是地址表单而非 OAuth 跳转。

```
┌─ 连接 SkillHub 目录 ───────────────────────────────┐
│                                                     │
│  目录地址                                           │
│  [ https://skillhub.example.com                 ]  │
│                                                     │
│  访问令牌                                  可选     │
│  [ ••••••••••••••••                             ]  │
│  ⓘ 仅私有部署的目录需要                             │
│                                                     │
│  ──────────────────────────────────────────────    │
│                                                     │
│  成员可见范围                                       │
│  ○ 全部分类                                         │
│  ● 仅选定分类                                       │
│    [Dev Tools ×] [Databases ×] [Web Services ×]    │
│    [+ 添加分类]                                     │
│  ⓘ 限制后，浏览目录时只显示这些分类下的 MCP         │
│                                                     │
│                          [ 取消 ]  [ 测试并连接 ]   │
└─────────────────────────────────────────────────────┘
```

**测试成功**：

```
│  ✓ 已连通 · 目录 1,284 条 · 13 个分类               │
│                          [ 取消 ]  [ 确认连接 ]     │
```

**测试失败**：

```
│  ✕ 无法连接到该地址                                 │
│    上游返回 HTTP 502。请检查地址是否正确、目录服务   │
│    是否运行中。                                      │
│                          [ 取消 ]  [ 重试 ]         │
```

### 6.3 Connectors 页 —— 新增浏览入口

```
┌────────────────────────────────────────────────────────────────────┐
│ 🔗 Connectors                                              [Beta]  │
│ 在这里添加整个团队都能用的 MCP 服务器。                             │
├────────────────────────────────────────────────────────────────────┤
│                                                                     │
│  [ 输入名称或地址，例如 Notion / https://mcp.example.com        ]   │
│                                                                     │
│  ──────────────  或  ──────────────                                │
│                                                                     │
│  [ 📚 从 SkillHub 目录浏览 ]        ← 新增                          │
│                                                                     │
│  快捷添加： [Google Workspace]  [Microsoft 365]  [Telegram]        │
└────────────────────────────────────────────────────────────────────┘
```

未连接 SkillHub 来源时，该按钮不渲染。

### 6.4 目录浏览抽屉

```
┌─ SkillHub 目录 ───────────────────────────────────────────── ✕ ─┐
│                                                                   │
│  [ 🔍 搜索 MCP…                    ]  [ 全部分类 ▾ ] [ 可托管 ▾ ] │
│                                                                   │
├───────────────────────────────────────────────────────────────────┤
│  🗺  高德地图                            共享 Key · 12 个工具     │
│      地理编码、逆地理编码、路径规划、天气查询、POI 搜索           │
│      Web Services · v0.0.8                            [ 添加 ]   │
├───────────────────────────────────────────────────────────────────┤
│  🐙  GitHub                              每人授权 · 41 个工具     │
│      仓库、Issue、PR、Actions、代码搜索                           │
│      Dev Tools · v1.8.0                        ✓ 已导入 · 管理   │
├───────────────────────────────────────────────────────────────────┤
│  🔍  Firecrawl                           共享 Key · 8 个工具      │
│      网页抓取与结构化提取                                          │
│      Web Services · v2.1.0            ✓ 已导入 · 可更新 v2.2.0   │
├───────────────────────────────────────────────────────────────────┤
│  🏢  BrightSec                        需填写实例地址 · 15 个工具  │
│      安全扫描与漏洞管理                                            │
│      Dev Tools · v3.0.1                               [ 添加 ]   │
├───────────────────────────────────────────────────────────────────┤
│  📁  Filesystem                                        仅桌面端   │
│      本地文件读写                                                  │
│      ⓘ 本地运行型，组织无法托管凭据。成员可在桌面端自行安装        │
│      System Tools · v0.6.2                            [ 详情 ]   │
├───────────────────────────────────────────────────────────────────┤
│                                              加载更多（共 1,284） │
└───────────────────────────────────────────────────────────────────┘
```

**条目状态与 `hostable` 的映射**：

| `hostable` | 徽标 | 主按钮 | 底色 |
| --- | --- | --- | --- |
| `yes` + `shared` | 共享 Key | 添加 | 正常 |
| `yes` + `per_member` | 每人授权 | 添加 | 正常 |
| `yes` + 无鉴权 | 免鉴权 | 添加 | 正常 |
| `needs_input` | 需填写实例地址 | 添加 | 正常 |
| `desktop_only` | 仅桌面端 | 详情 | 灰底 |
| 已导入 | — | `✓ 已导入 · 管理` | 正常 |
| 已导入且有新版 | — | `✓ 已导入 · 可更新 vX` | 正常 |

**降级态（上游不可达但有缓存）**：

```
┌─ SkillHub 目录 ───────────────────────────────────────────── ✕ ─┐
│  ⚠ 目录暂时无法访问，以下为 3 小时前的缓存内容。[ 重试 ]         │
│  [ 🔍 搜索 MCP…                    ]  [ 全部分类 ▾ ] [ 可托管 ▾ ] │
├───────────────────────────────────────────────────────────────────┤
│  🗺  高德地图                            共享 Key · 12 个工具     │
│      ...                                          [ 添加 ] (禁用) │
```

**空态（策展范围排除全部）**：

```
│                                                                   │
│                          🗂                                       │
│              当前来源未开放任何分类                                │
│         请在「来源」页面调整该目录的可见范围                       │
│                    [ 前往来源设置 ]                                │
│                                                                   │
```

### 6.5 添加向导 —— 步骤 1/3 核对

```
┌─ 添加「高德地图」 ─────────────────────────── 步骤 1/3 ─── ✕ ─┐
│  ●───────○───────○                                             │
│  核对     凭据    范围                                          │
│                                                                 │
│  服务器地址   https://mcp.amap.com/mcp                          │
│  传输方式     streamable-http                                   │
│  鉴权方式     API Key（URL 参数 key）                           │
│  工具数量     12 个                              [ 展开查看 ▾ ] │
│                                                                 │
│  来源         com.amap/amap-maps · v0.0.8                       │
│               ⓘ 由 SkillHub 目录提供，已通过策展审核            │
│                                                                 │
│  ────────────────────────────────────────────────────────────  │
│                                                                 │
│  显示名称   [ 高德地图                                      ]  │
│  ⓘ 成员在桌面端看到的名字                                       │
│                                                                 │
│                                        [ 取消 ]  [ 下一步 ]    │
└─────────────────────────────────────────────────────────────────┘
```

工具清单展开：

```
│  工具数量     12 个                              [ 收起 ▴ ]     │
│    · maps_geo                 地址转坐标                        │
│    · maps_regeocode           坐标转地址                        │
│    · maps_direction_driving   驾车路径规划                      │
│    · maps_weather             天气查询                          │
│    · maps_text_search         关键词搜索 POI                    │
│    ... 另 7 个                                                  │
```

### 6.6 添加向导 —— 步骤 2/3 凭据（共享 Key 型）

```
┌─ 添加「高德地图」 ─────────────────────────── 步骤 2/3 ─── ✕ ─┐
│  ●───────●───────○                                             │
│  核对     凭据    范围                                          │
│                                                                 │
│  凭据模式                                                       │
│  ● 全组织共用一把 Key            ← 目录建议                     │
│    管理员配置一次，所有成员共用。适合平台配额型服务。            │
│  ○ 每位成员各自填写                                             │
│    每人配置自己的 Key。适合按人计费或需区分身份的服务。          │
│                                                                 │
│  ────────────────────────────────────────────────────────────  │
│                                                                 │
│  高德开放平台 Key                                    * 必填     │
│  [ ••••••••••••••••••••••••••••••••                        ]   │
│  ↗ 前往 lbs.amap.com 申请                                       │
│                                                                 │
│  ┌───────────────────────────────────────────────────────────┐ │
│  │ 🔒 Key 加密保存在服务端。成员的桌面端不会拿到它，          │ │
│  │    调用时由服务端注入。                                    │ │
│  └───────────────────────────────────────────────────────────┘ │
│                                                                 │
│                                  [ 上一步 ]  [ 验证并继续 ]    │
└─────────────────────────────────────────────────────────────────┘
```

**验证失败**：

```
│  ✕ 验证失败：凭据无效                                           │
│    高德服务返回「INVALID_USER_KEY」。请检查 Key 是否正确、       │
│    是否已开通 MCP Server 服务。                                  │
│                                  [ 上一步 ]  [ 重试 ]          │
```

### 6.7 添加向导 —— 步骤 2/3 凭据（OAuth 型）

```
┌─ 添加「GitHub」 ───────────────────────────── 步骤 2/3 ─── ✕ ─┐
│  ●───────●───────○                                             │
│                                                                 │
│  凭据模式                                                       │
│  ● 每位成员各自授权              ← 目录建议 · 不可更改          │
│    此服务的令牌代表个人身份，共享会造成越权。                    │
│                                                                 │
│  ────────────────────────────────────────────────────────────  │
│                                                                 │
│  授权服务器   github.com                    ✓ 已内置客户端      │
│                                                                 │
│  申请权限                                                       │
│  [repo ×] [read:org ×] [read:user ×]              [ + 添加 ]   │
│  ⓘ 成员授权时会看到这些权限，请只勾选团队实际需要的              │
│                                                                 │
│  ┌───────────────────────────────────────────────────────────┐ │
│  │ ⓘ 完成添加后，成员会在桌面端看到「连接」按钮，             │ │
│  │   各自登录 GitHub 授权。在此之前该 MCP 不可用。            │ │
│  └───────────────────────────────────────────────────────────┘ │
│                                                                 │
│                                      [ 上一步 ]  [ 下一步 ]    │
└─────────────────────────────────────────────────────────────────┘
```

**授权服务器不在预设名单且不支持动态注册时**：

```
│  授权服务器   auth.example.com          ⚠ 需注册 OAuth 客户端   │
│                                                                 │
│  客户端 ID     [                                            ]  │
│  客户端密钥    [ ••••••••••••                               ]  │
│  ⓘ 请在该服务的开发者后台注册应用，回调地址填：                 │
│    https://your-console.com/api/v1/mcp-connections/oauth/callback│
```

### 6.8 添加向导 —— 步骤 2/3 变量（`needs_input` 型）

```
│  实例地址                                            * 必填     │
│  https:// [ acme                    ] .brightsec.com/mcp        │
│           ↑ instance                                            │
│  ⓘ 你的 BrightSec 实例子域名                                    │
```

### 6.9 添加向导 —— 步骤 3/3 范围

```
┌─ 添加「高德地图」 ─────────────────────────── 步骤 3/3 ─── ✕ ─┐
│  ●───────●───────●                                             │
│  核对     凭据    范围                                          │
│                                                                 │
│  ✓ 连接成功，发现 12 个工具                                     │
│                                                                 │
│  ────────────────────────────────────────────────────────────  │
│                                                                 │
│  谁可以使用                                                     │
│  ● 全体成员                                        （40 人）    │
│  ○ 指定团队      [ 选择团队…                              ]   │
│  ○ 指定成员      [ 选择成员…                              ]   │
│                                                                 │
│  ────────────────────────────────────────────────────────────  │
│                                                                 │
│  归入插件                                                       │
│  [ 地图与位置服务                                        ▾ ]   │
│  或 [ + 新建插件 ]                                              │
│  ⓘ 插件决定它在成员的插件页面里如何分组                         │
│                                                                 │
│                                  [ 上一步 ]  [ 完成添加 ]      │
└─────────────────────────────────────────────────────────────────┘
```

**完成提示**：

```
┌─────────────────────────────────────────────────────────────────┐
│  ✓ 已添加「高德地图」                                            │
│    12 个工具已就绪，40 位成员将在下次同步后看到。                │
│                                    [ 查看连接 ]  [ 继续浏览 ]   │
└─────────────────────────────────────────────────────────────────┘
```

### 6.10 Plugins 页呈现

```
┌─ 地图与位置服务 ──────────────────────────────────────────────┐
│  来源   🧩 SkillHub 目录 · skillhub.example.com                │
│  成员   全体成员（40 人）                                       │
│                                                                 │
│  组件                                                           │
│   🔌 高德地图              MCP · 12 个工具 · 已托管            │
│                                                                 │
└─────────────────────────────────────────────────────────────────┘
```

「已托管」区别于从 GitHub 仓库导入的普通 MCP ConfigObject（那类会把 URL 与环境变量明文下发）。

### 6.11 断开来源确认

与 GitHub 的删除语义**不同**，必须明示。

```
┌─ 断开 skillhub.example.com？ ──────────────────────────────────┐
│                                                                 │
│  🗑                                                             │
│                                                                 │
│  断开后：                                                       │
│   · 停止浏览目录与接收更新提示                                  │
│   · 已导入的 3 个 MCP 连接保持不变，成员继续可用                │
│   · 如需停用某个连接，请到 Connectors 页单独操作                │
│                                                                 │
│                              [ 取消 ]  [ 断开来源 ]            │
└─────────────────────────────────────────────────────────────────┘
```

### 6.12 desktop 呈现（无需实现，仅描述预期结果）

```
┌─ 扩展 ────────────────────────────────────────────────┐
│                                                        │
│  🗺 高德地图                                  已托管   │
│     地理编码、路径规划、天气查询、POI 搜索             │
│     ● 已连接                                           │
│                                                        │
│  🐙 GitHub                                    待连接   │
│     仓库、Issue、PR、Actions                           │
│                                          [ 连接 ]      │
│                                                        │
└────────────────────────────────────────────────────────┘
```

共享型无「连接」按钮、无 Key 输入框；每人授权型显示「连接」按钮走 OAuth。

---

## 7. 数据模型

### 7.1 SkillHub 新增

```sql
mcp_source
  id, slug, name, base_url, kind(REGISTRY|MANUAL|IMPORT),
  enabled, last_synced_at, created_at, updated_at

mcp_server
  id, source_id, name UNIQUE,          -- com.amap/amap-maps
  server_name,                          -- amap-maps，opencode 规范化名
  title, summary, repository_url, icon_url,
  latest_version_id,
  transport, credential_placement, credential_mode_hint,
  auth_kind, secret_count, url_variables_json,
  requires_secret, hostable, hostable_reason,
  curation_status(PENDING|APPROVED|REJECTED|DELISTED),
  tool_count, created_at, updated_at

mcp_server_version
  id, server_id, version,
  server_json JSONB,                    -- 上游原文，不拆解
  published_at, is_latest,
  UNIQUE(server_id, version)

mcp_server_tool
  id, server_id, version_id, tool_name, description,
  input_schema JSONB, probed_at, probe_source(PROBE|MANUAL|IMPORT),
  UNIQUE(version_id, tool_name)

mcp_server_probe
  id, server_id, version_id, probed_at, ok,
  auth_kind, tool_count, error

mcp_server_search_document
  server_id, tsv tsvector, updated_at        -- GIN 索引

mcp_sync_run
  id, source_id, started_at, finished_at,
  status(OK|PARTIAL|FAILED), fetched_count, skipped_count,
  cursor, error
```

### 7.2 jugglework-server 新增

```sql
skillhub_source
  id, organization_id, name, base_url,
  api_token_ciphertext,
  status(active|disabled),
  catalog_version, allowed_labels_json,
  last_synced_at, last_error_code,
  created_by_member_id, created_at, updated_at

skillhub_import
  id, organization_id, source_id,
  source_server_name, imported_version,
  connection_id, plugin_id, config_object_id,
  created_at, updated_at,
  UNIQUE(organization_id, source_server_name)
```

### 7.3 jugglework-server 既有表变更

```
ExternalMCPConnection
  + APIKeyPlacement  varchar(16)   -- "header" | "query" | "path"，默认 "header"
  + APIKeyName       varchar(128)  -- query/path 的参数名，或非 Bearer 的头名
```

**TIPS：这两列是全案的阻塞项。** 当前 `externalMCPRequest` 只做 `Authorization: Bearer`，实测 registry 中 2.2% 的服务用自定义头（`X-API-Key` 占绝大多数）、0.3% 在 URL path、0.15% 在 query（高德属此类）。不加这两列，向导第 2 步对这些服务全部走不通。

---

## 8. 非功能需求

| 项 | 要求 | 依据 |
| --- | --- | --- |
| 目录检索延迟 | P95 < 300ms（1284 条规模） | tsvector + GIN |
| 目录代理缓存 | 15 分钟 | 上游变更频率低，翻页不应打穿 |
| 导入事务时长 | P95 < 8s（含一次 `tools/list` 往返） | 下游握手 30s 上限内 |
| 同步任务 | 每日一次全量 + 每小时增量 | `updated_since` |
| 密钥存储 | AES-GCM，密文不出库 | 复用既有 `ExternalMCPCredentialService` |
| 出网防护 | 所有外呼过 `OutboundURLPolicy` | SSRF + 私网拦截 |
| 目录接口鉴权 | 服务端到服务端用 API Token，非 Session/CSRF | 私有云代理调用 |
| 下游调用上限 | 30s / 4MB（沿用 `MCP.ExecutionSeconds` / `MaxResponseBytes`） | 既有配置 |

---

## 9. 验收标准

### AC 组一：目录采集

- **AC1.1** 执行一次全量同步后，`mcp_server` 行数 ≥ 1000，`mcp_sync_run.status = OK`
- **AC1.2** 随机抽取 20 条，其 `mcp_server_version.server_json` 与官方 registry 同名条目逐字节相同
- **AC1.3** 对含 `runtimeArguments[].variables.*.isSecret` 但 `environmentVariables` 为空的条目（如 GitHub MCP），`requires_secret = true`
- **AC1.4** 上游中途返回 502 时，同步中断且 `status = PARTIAL`，`cursor` 保留，二次执行从断点继续
- **AC1.5** 上游删除某条目后再次同步，本地该行 `curation_status = DELISTED` 且未被物理删除

### AC 组二：`hostable` 判定

- **AC2.1** 仅有 `packages` 无 `remotes` 的条目 → `desktop_only` / `STDIO_ONLY`
- **AC2.2** `remotes` 全为 `type: sse` 的条目 → `desktop_only` / `LEGACY_SSE`
- **AC2.3** URL 形如 `https://{instance}.example.com/mcp` 且 `instance` 非密钥 → `needs_input` / `URL_VARIABLE`
- **AC2.4** 高德地图（`remotes[].url` 含 `{amap_key}` 且 `isSecret: true`）→ `yes`，`credentialPlacement = query`

### AC 组三：来源与代理

- **AC3.1** 注册 baseUrl 指向 `http://` 或私网地址 → 400，且响应体不含内部解析细节
- **AC3.2** 同组织重复注册同一 baseUrl → 409 `source_exists`
- **AC3.3** `allowedLabels = ["Dev Tools"]` 时，代理返回结果中不含任何其他分类的条目
- **AC3.4** 上游不可达且缓存在 15 分钟内 → 200 + `stale: true` + `cachedAt`
- **AC3.5** 上游不可达且无缓存 → 503 `catalog_unavailable`

### AC 组四：导入（核心）

- **AC4.1** 高德地图以 `apiKeyPlacement = query` 导入，服务端实际请求 URL 为 `https://mcp.amap.com/mcp?key=<真实Key>`，`tools/list` 返回 12 个工具
- **AC4.2** 导入完成后，`ExternalMCPConnection.EndpointURL` **不含** Key，Key 仅存在于 `ExternalMCPConnectionCredential.Ciphertext`
- **AC4.3** `GET /api/v1/mcp-connections` 返回的 `url` 字段不含 Key（投影脱敏）
- **AC4.4** 填入错误 Key 时，返回 422 且**无任何数据落库**（连接、凭据、grant、Plugin 均无残留）
- **AC4.5** OAuth 型导入后 `credentialHealth = pending`，成员完成授权后转 `connected`
- **AC4.6** 重复导入同一 `serverName` → 409 并返回已有 `connectionId`
- **AC4.7** `ConfigObjectVersion.NormalizedPayloadJSON` 内容为 `{"juggleworkManaged":"den_external_mcp","externalMcpConnectionId":"..."}`，**不含 url / headers / environment 任一字段**

### AC 组五：端到端与 desktop 验证

- **AC5.1** 管理员完成导入后，成员桌面端下次同步（≤ 60s）出现该条目，标签为「已托管」
- **AC5.2** 成员机器上 `opencode.jsonc` 中**不存在**该 MCP 的任何配置项
- **AC5.3** 成员机器上全盘搜索该 Key 明文，零命中
- **AC5.4** 成员在会话中调用该 MCP 的工具，请求经 `mcp:<连接ID>:<工具名>` 能力名成功返回
- **AC5.5** 管理员撤销某成员的 grant 后，该成员**当次会话内**再调用即返回 403（不依赖桌面端重新同步）
- **AC5.6** 共享型连接在管理员填入 Key 后，`DenExternalMcpConnection.connected = true`，桌面端条目正常渲染（验证 `orgConnectionCanRender` 门槛）

### AC 组六：UI

- **AC6.1** 列表页 `desktop_only` 条目主按钮为「详情」且不可点击「添加」
- **AC6.2** `credentialModeHint = per_member` 时，步骤 2 的凭据模式单选**不可切换到 shared**
- **AC6.3** 断开来源的确认弹窗明确写出「已导入的 N 个 MCP 连接保持不变」
- **AC6.4** 未连接 SkillHub 来源时，Connectors 页不渲染「从 SkillHub 目录浏览」按钮

---

## 10. 数据埋点

| 事件 | 触发条件 | 字段 |
| --- | --- | --- |
| `mcp_catalog_source_connected` | 来源注册成功 | `orgId`, `catalogCount`, `labelCount`, `hasToken` |
| `mcp_catalog_browse_opened` | 打开目录抽屉 | `orgId`, `sourceId`, `entryPoint`(connectors\|sources) |
| `mcp_catalog_searched` | 搜索框提交 | `orgId`, `query`, `resultCount`, `labelFilter`, `hostableFilter` |
| `mcp_catalog_item_viewed` | 点开条目详情 | `orgId`, `serverName`, `hostable` |
| `mcp_import_started` | 点「添加」进入向导 | `orgId`, `serverName`, `hostable`, `credentialModeHint` |
| `mcp_import_step_completed` | 每步「下一步」 | `orgId`, `serverName`, `step`(1\|2\|3) |
| `mcp_import_verify_failed` | 步骤 2 验活失败 | `orgId`, `serverName`, `errorKind`(credential\|unreachable\|protocol) |
| `mcp_import_completed` | 导入成功 | `orgId`, `serverName`, `credentialMode`, `accessScope`, `toolCount`, `durationMs` |
| `mcp_import_abandoned` | 关闭向导未完成 | `orgId`, `serverName`, `lastStep` |
| `mcp_catalog_unavailable` | 代理返回 503 或 stale | `orgId`, `sourceId`, `stale` |

**关键分析口径**：
- 导入漏斗 = `browse_opened` → `import_started` → `import_completed`，目标转化率 ≥ 60%
- `import_verify_failed` 按 `errorKind` 分布，`credential` 占比高说明申请指引不清晰
- `import_abandoned` 按 `lastStep` 分布，集中在 step 2 说明凭据环节门槛过高

---

## 11. 里程碑

| 阶段 | 内容 | 人天 | 交付判据 |
| --- | --- | --- | --- |
| **M0 阻塞项** | `APIKeyPlacement` / `APIKeyName` 两列 + `externalMCPRequest` 三形态注入 + URL 投影脱敏 | 4 | AC4.1–4.3 |
| **M1 目录底座** | F1 采集、F2 判定、数据模型、同步任务 | 12 | AC1.\*、AC2.\* |
| **M2 目录接口** | F3 检索、F4 编译、探针补 `tool_count` / `auth_kind` | 8 | AC 组二全通 |
| **M3 来源与代理** | F5 注册、F6 代理、`skillhub_source` 表 | 6 | AC3.\* |
| **M4 导入编排** | F7 事务、`skillhub_import` 表 | 8 | AC4.\* |
| **M5 webconsole** | Sources 卡片、连接对话框、浏览抽屉、三步向导 | 12 | AC6.\* |
| **M6 联调验收** | 端到端 + desktop 侧验证 | 5 | AC5.\* |

**M0 必须先于 M4、M5**：向导第 2 步对高德这类 query 型 Key 依赖它。

---

## 12. 风险

| 风险 | 影响 | 处置 |
| --- | --- | --- |
| `APIKeyPlacement` 改动触及既有连接的调用路径 | 存量连接失效 | 默认值 `header` 保持现有行为；改动附既有连接回归用例 |
| 官方 registry schema 演进 | 采集解析失败 | `server_json` 原样存档，解析层失败不阻断入库，标 `PARSE_WARN` |
| 目录含 spam 条目 | 管理员选到劣质 MCP | 面向组织的接口强制 `curation_status = APPROVED`；首批种子用策展集而非全量 |
| 私有云不出公网 | 目录不可达，功能不可用 | F6 缓存降级 + 离线镜像包（`GET /api/v1/mcp/export/snapshot`）导入 |
| 探针拉取 `tools/list` 需密钥 | 大量条目 `tool_count` 缺失 | 免鉴权型直接探；需密钥型留空并在 UI 显示「工具数未知」，不阻断导入 |
| 管理员误把 per_member 型配成 shared | 全组织共用个人身份，越权 | `credentialModeHint = per_member` 时前端锁死选项 + 后端二次校验 |

---

## 13. 未决项

| # | 问题 | 建议 | 需谁决策 |
| --- | --- | --- | --- |
| U1 | 首批入库范围：官方 registry 全量 2000+ 还是策展 100 条起步 | 全量入库 + 策展位 `APPROVED` 只放 100 条，组织侧只看策展位 | 产品 |
| U2 | SkillHub 目录是否对外公开（未登录可浏览） | 公开只读，写操作需鉴权 | 产品 + 安全 |
| U3 | 多密钥型（28 条）是否本期支持 | 不支持，判 `desktop_only` / `MULTI_SECRET` | 技术 |
| U4 | 下游 prompts / resources 是否透传 | 本期不做，网关仅代理 tools | 技术 |
| U5 | 目录条目的中文标题与描述来源 | 首期机翻 + 运营校对 Top 100 | 运营 |
