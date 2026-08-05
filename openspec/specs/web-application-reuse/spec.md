# web-application-reuse Specification

## Purpose
TBD - created by archiving change migrate-skillhub-backend-to-go. Update Purpose after archive.
## Requirements
### Requirement: 复用 React Web 工程
系统 SHALL 在当前仓库包含源项目 React 19、TypeScript、Vite Web 源码，但 MUST 排除 `node_modules`、构建产物和本机缓存。

#### Scenario: 前端构建
- **WHEN** 使用锁文件安装依赖并执行构建
- **THEN** TypeScript 检查和 Vite 生产构建成功

### Requirement: Web API 契约兼容
Go 服务 MUST 保持 Web 调用所依赖的路径、方法、query、body、状态码、响应 envelope 与二进制响应语义。

#### Scenario: Web JSON 请求
- **WHEN** Web 调用 `/api/web` 或 `/api/v1` JSON 端点
- **THEN** Go 服务返回可被现有 `fetchJson` 正确解包的结构

#### Scenario: Web 二进制下载
- **WHEN** Web 请求技能下载或文件内容
- **THEN** Go 服务返回原始响应体和正确的 Content-Type/Content-Disposition，不使用 JSON envelope

### Requirement: 运行时 API 地址配置
Web SHALL 继续通过 runtime config 选择 API base URL，并在未配置时使用同源地址。

#### Scenario: 同源开发
- **WHEN** runtime config 未设置 API base URL
- **THEN** Web 向当前 origin 发起 API 请求

