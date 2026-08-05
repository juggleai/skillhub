# go-service-runtime Specification

## Purpose
TBD - created by archiving change migrate-skillhub-backend-to-go. Update Purpose after archive.
## Requirements
### Requirement: Go 服务可独立运行
系统 SHALL 提供单一 Go 服务进程，从环境变量和配置文件读取监听地址、数据库与存储配置，并支持优雅启动和关闭。

#### Scenario: 启动服务
- **WHEN** 必需配置有效且 PostgreSQL 可连接
- **THEN** 服务完成迁移并开始接受 HTTP 请求

#### Scenario: 配置无效
- **WHEN** 必需配置缺失或格式错误
- **THEN** 服务以非零状态退出并输出不含敏感值的错误信息

### Requirement: 统一 HTTP 基础能力
系统 MUST 为 JSON API 提供统一 envelope、request ID、访问日志、panic 恢复、CORS、超时与国际化消息能力。

#### Scenario: 成功响应
- **WHEN** handler 返回业务数据
- **THEN** 响应包含 `code=0`、`msg`、`data`、UTC `timestamp` 和 `requestId`

#### Scenario: 未处理异常
- **WHEN** 请求处理发生 panic
- **THEN** 系统返回统一 500 响应且服务保持运行

### Requirement: PostgreSQL 迁移
系统 SHALL 通过内嵌、可追踪版本的 SQL migration 从空数据库创建业务 schema，并保证已执行版本不会重复执行。

#### Scenario: 首次启动空库
- **WHEN** 数据库没有 migration 历史
- **THEN** 系统按版本顺序执行全部待执行迁移

#### Scenario: 重复启动
- **WHEN** 所有 migration 已执行
- **THEN** 系统不重复修改 schema 或种子数据

### Requirement: 存储抽象
系统 SHALL 通过对象存储接口保存、读取、删除技能文件和 bundle，并提供本地文件系统实现。

#### Scenario: 本地存储读取
- **WHEN** 已保存对象按 key 被请求
- **THEN** 系统返回原始内容和元数据

