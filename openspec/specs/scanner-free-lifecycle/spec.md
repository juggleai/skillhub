# scanner-free-lifecycle Specification

## Purpose
TBD - created by archiving change migrate-skillhub-backend-to-go. Update Purpose after archive.
## Requirements
### Requirement: 不依赖 scanner 运行时
系统 MUST NOT 包含 scanner 服务调用、扫描队列、扫描消费者、扫描重试、scanner 健康依赖或 scanner 部署单元。

#### Scenario: 启动时没有 scanner
- **WHEN** 环境未配置 scanner 地址、队列或凭据
- **THEN** Go 服务正常启动且发布能力可用

### Requirement: 发布按扫描成功路径继续
系统 SHALL 在同步技能包协议校验通过后直接应用原扫描成功后的目标状态，不创建 `SCANNING` 或 `SCAN_FAILED` 中间状态。

#### Scenario: 公开技能普通发布
- **WHEN** 普通用户发布合法 PUBLIC 或 NAMESPACE_ONLY 技能包
- **THEN** 版本直接进入 PENDING_REVIEW 且立即可由审核人处理

#### Scenario: 私有技能发布
- **WHEN** 用户发布合法 PRIVATE 技能包
- **THEN** 版本直接进入 UPLOADED 并按私有可见性提供给授权用户

#### Scenario: 管理员直发
- **WHEN** SUPER_ADMIN 发布合法技能包
- **THEN** 版本直接进入 PUBLISHED 并更新 latest pointer

### Requirement: 安全审计兼容响应不伪造结果
系统 SHALL 保留 Web 已调用的安全审计查询路径，但 MUST 返回成功的空集合，且不得生成虚假的 SAFE 扫描记录。

#### Scenario: 查询安全审计
- **WHEN** 客户端查询任意存在版本的安全审计
- **THEN** 系统返回 `data=[]` 并保持 HTTP 200

### Requirement: 审核不受扫描状态阻断
系统 MUST 仅依据审核任务和版本发布状态判断能否审核，不检查 scanner 状态。

#### Scenario: 提交后立即审核
- **WHEN** 合法公开版本已创建 PENDING 审核任务
- **THEN** 有权限的审核人可立即通过或拒绝

