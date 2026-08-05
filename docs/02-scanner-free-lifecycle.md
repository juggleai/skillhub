# Scanner-free 生命周期

## 1. 范围

目标项目不包含 scanner 组件，也不连接或模拟外部 scanner。源项目的下列内容全部删除：

- `SecurityScanner`、HTTP adapter 和 scanner 配置。
- Redis scan task producer/consumer、重试与 reclaim。
- scanner 临时目录、bundle staging 和 scanner 指标。
- `SCANNING`、`SCAN_FAILED` 作为目标状态机可达状态。
- scanner Docker/Compose/Kubernetes/Helm/监控与验证脚本。

## 2. 同步校验边界

发布仍必须执行服务端自身校验：

- zip/multipart 格式、路径穿越和解压配额。
- 文件数、单文件大小、总大小和禁止项。
- 根目录 `SKILL.md` 存在。
- frontmatter、name/slug、version/semver 和 manifest 合法。
- namespace 状态、成员身份、版本唯一性和可见性权限。
- 文件 SHA-256 和 bundle 完整性摘要。

这些校验通过表示“包协议验证通过”，不表示执行过安全扫描。

## 3. 发布状态映射

| 发布者/可见性 | 源 scanner 成功后的状态 | Go 目标直接状态 | 后续动作 |
|---|---|---|---|
| `SUPER_ADMIN` / 任意 | `PUBLISHED` | `PUBLISHED` | 更新 latest，发出发布事件 |
| 普通用户 / `PRIVATE` | `UPLOADED` | `UPLOADED` | 作为授权用户可用版本，不创建审核任务 |
| 普通用户 / `PUBLIC` | `PENDING_REVIEW` | `PENDING_REVIEW` | 同事务创建 PENDING 审核任务 |
| 普通用户 / `NAMESPACE_ONLY` | `PENDING_REVIEW` | `PENDING_REVIEW` | 同事务创建 PENDING 审核任务 |

`SCANNING` 和 `SCAN_FAILED` 不写入数据库、不返回给新 API、不作为审核前置条件。

## 4. 审核规则

- PENDING 审核任务创建后可立即通过、拒绝或撤回。
- 通过：版本转为 `PUBLISHED`，更新 `latest_version_id` 和实际 visibility。
- 拒绝：版本转为 `REJECTED`，记录原因。
- 撤回：版本转为 `DRAFT`，关闭或删除 PENDING task。
- 乐观锁或条件更新保证同一任务只有一个终态成功。

## 5. Web 兼容

安全审计查询路径保留：

```text
GET /api/v1/skills/{skillId}/versions/{versionId}/security-audit
```

对于存在且当前用户可读的版本，返回 HTTP 200 和 `data=[]`。接口不得创建 `SAFE`、`PASS` 或其他虚假 audit 记录。

Web 中下列状态成为不可达分支：

- `SCANNING`
- `SCAN_FAILED`
- “等待扫描完成后才能审核”
- scanner 类型、扫描耗时、finding 展示

前端清理以“不展示不存在的安全保障”为准；保留 API 空列表兼容用于渐进迁移。

## 6. 数据兼容

若迁移旧数据库：

- `SCANNING` 版本按 requested visibility 转为 `UPLOADED` 或 `PENDING_REVIEW`。
- `SCAN_FAILED` 版本需要业务确认后重传；自动迁移不得擅自发布历史失败内容。
- 历史 `security_audit` 可只读保留用于审计，但 Go 服务不新增记录。
- 空库部署不创建 `security_audit` 表，兼容查询直接返回空集合。

