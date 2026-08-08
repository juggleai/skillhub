# 技术设计

## Context

MCP 目录与 Skill 目录看似同构，实际共享面很小：MCP 没有 bundle、没有文件树、没有发布评审与晋升流程，其核心信息是「端点在哪、要什么凭据、有哪些工具」。因此新建 `mcp_*` 域而非复用 `skill_*`。

上游数据来自官方 registry，实测结论（抽样 2000 条，游标按 name 排序）：

| 占比 | 形态 |
| --- | --- |
| 84.2% | `Authorization` 头，或未声明鉴权 |
| 10.8% | 仅 stdio（`packages` 无 `remotes`） |
| 2.2% | 自定义密钥头（`X-API-Key` 为主） |
| 1.4% | 仅 legacy SSE |
| 0.4% | URL 含租户/实例变量 |
| 0.45% | 密钥在 URL path 或 query |

## Goals / Non-Goals

**Goals**

- 目录条目自带「能不能被组织托管」的判定，且判定在列表阶段即可见。
- 上游 `server.json` 可完整还原，不因本地建模丢失信息。
- 同一份 `server.json` 在任何客户端下编译出的服务名一致。

**Non-Goals**

- 不做运行期 MCP 网关。SkillHub 是分发平台，代理 MCP 流量会引入进程管理、鉴权透传与密钥托管一整套责任。
- 不托管任何凭据。目录只声明「需要哪些输入」，真实密钥由客户端本地填写或由 `jugglework-server` 加密保管。
- 不做 stdio 型 MCP 的组织托管判定之外的支持。该形态没有可托管的远端端点。
- 首期不做定时同步。同步由管理员显式触发，避免服务启动依赖外网可达。

## 决策一：`server_json` 原样存档，判定字段派生落库

上游 schema 存在 `2025-12-11` 与 `2025-09-29` 两个版本并存且仍在演进。若按字段拆解建表，每次上游加字段都要改迁移，且历史数据无法回填。

因此 `mcp_server_version.server_json` 存 JSONB 原文，检索与判定所需字段（`transport` / `credential_placement` / `hostable` 等）作为派生列落在 `mcp_server` 上，由 `Derive()` 在写入时计算。

`setup_inputs` 是唯一例外——它不落库，详情接口每次从存档的 `server.json` 现算。它是纯派生数据，落库会在编译规则演进后留下一份永远对不上的陈旧副本。

## 决策二：`hostable` 判定顺序即优先级

```
1. 无 remotes 仅 packages   → desktop_only / STDIO_ONLY
2. remotes 全为 sse         → desktop_only / LEGACY_SSE
3. 端点非 https             → desktop_only / NOT_HTTPS
4. 需要 ≥2 个密钥           → desktop_only / MULTI_SECRET
5. URL 含非密钥变量         → needs_input  / URL_VARIABLE
6. 其余                     → yes
```

顺序不可调换。stdio 与 legacy SSE 是结构性不支持，必须先于「密钥怎么放」这类细节判定，否则会对一个根本连不上的条目给出可托管的凭据方案。

判定必须带原因码。只说「不支持」，用户无从判断是换一个 MCP 还是改用桌面端自行安装。

## 决策三：密钥必须与端点基址分离

`Derive()` 产出 `EndpointBase`（剥离密钥后的 URL）与 `SecretPlacement`（`in` / `name` / `variable`）两件东西，而不是一条拼好的完整 URL。

理由：高德这类服务把 Key 放在 URL query（`?key={amap_key}`）。若密钥留在端点里，在组织托管场景下会脱离加密凭据存储，并随连接投影下发到每一台成员机器。

密钥放置实测有四种：`Authorization` 头、自定义头、URL query、URL path。编译器与 `secretPlacement` 都必须覆盖全部四种。

## 决策四：registry 的反向域名前缀不参与任何语义判定

`io.github.<owner>/<name>` 中的 `io.github` 只表示发布平台。踩过两次：

- `credentialModeHint` 用完整 name 做关键字匹配，把所有 `io.github.*` 条目误判成 `per_member`——等于建议全组织各自去授权，纯属误导。
- 检索的 ILIKE 匹配完整 name，搜 `github` 召回 5 条无关条目，相关度失效。

统一改为只取名称末段 + 标题 + 端点主机名参与匹配，检索文档同样不收录完整 name。

## 决策五：`credentialModeHint` 采用保守白名单

官方 schema 没有任何字段能表达「这把凭据是组织的还是个人的」，而这一判断决定组织能否共享一把 Key。

判错的代价不对称：把个人身份型误判成 `shared` 会导致全组织共用一个人的账号（越权），反过来只是多让成员点一次授权。因此只做保守的关键字白名单匹配，命中即 `per_member`，未命中一律 `shared`。

该字段定位为选品提示，不作接入依据。真正建连接时由 `jugglework-server` 的 `external_mcp_discovery` 重新发现并校验。

## 决策六：检索双路召回

关键词同时走 tsvector 与 ILIKE：

- tsvector 负责英文词干与相关度排序
- ILIKE 负责中文与短前缀——PostgreSQL 默认分词器不切中文，只靠 tsvector 搜「地图」一条都召不回

## 决策七：分类由关键字自动归类

官方 registry 不提供分类字段，而选品时「按用途筛」是第一需求。采用标题与描述的关键字匹配自动归类到 13 个分类，未命中任何关键字的条目不带分类，不硬塞进某一类造成误导。

结果仅作检索辅助，不作权威分类。

## 决策八：目录页不暴露可托管性与传输筛选

`hostable` 与 `transport` 是组织管理员选品时的决策依据，属于 `jugglework-server` 选品抽屉的关注点。SkillHub 公共目录的访客是找 MCP 来用的开发者，关心的是「有哪些、能做什么、怎么装」。

因此这两个维度只作为卡片徽标呈现，不做筛选维度。服务端接口仍保留 `?hostable=` 与 `?transport=` 参数，供 `jugglework-server` 代理调用。

同理，`install-config?client=jugglework-connection` 产出的组织连接草稿不在公共详情页暴露——它是服务端到服务端的产物，不是访客能直接粘贴的配置。

## 风险

| 风险 | 处置 |
| --- | --- |
| 上游 schema 演进导致解析失败 | `server_json` 原样存档，单条解析失败只跳过该条并计入 `skipped_count`，不中断整次同步 |
| registry 含 spam 条目 | 面向组织的接口强制 `curation_status = APPROVED`；首批种子用精确名称清单而非搜索结果排序 |
| 上游条目下架 | 标 `DELISTED` 而非物理删除，可能已被下游导入 |
| 跨端编译规则漂移 | 编译统一放服务端，客户端零转换；服务名规范化由 `NormalizeServerName` 唯一实现 |
