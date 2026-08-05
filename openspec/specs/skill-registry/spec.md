# skill-registry Specification

## Purpose
TBD - created by archiving change migrate-skillhub-backend-to-go. Update Purpose after archive.
## Requirements
### Requirement: 技能包发布与校验
系统 SHALL 接收 zip 或 multipart 技能包，校验安全路径、文件数量、大小、根目录 `SKILL.md`、frontmatter、slug 和版本，并持久化技能、版本、文件及 bundle。

#### Scenario: 合法技能包
- **WHEN** 已授权用户向 ACTIVE 命名空间上传合法技能包
- **THEN** 系统原子创建或更新技能版本并返回技能 ID、坐标、版本、状态、文件数和总大小

#### Scenario: 路径穿越包
- **WHEN** 压缩包包含绝对路径或 `..` 穿越路径
- **THEN** 系统拒绝发布且不写入业务数据或存储对象

### Requirement: 技能查询与可见性
系统 MUST 根据技能 visibility、hidden、latest published pointer、owner 和命名空间成员关系控制列表、详情、版本、文件与下载访问。

#### Scenario: 匿名访问公开技能
- **WHEN** PUBLIC 技能存在 PUBLISHED 版本且未隐藏
- **THEN** 匿名用户可读取详情和已发布文件

#### Scenario: 访问私有技能
- **WHEN** 非 owner 且非命名空间管理员访问 PRIVATE 技能
- **THEN** 系统返回 403 或 404 而不泄露私有内容

### Requirement: 版本生命周期和解析
系统 SHALL 支持版本列表、版本详情、latest、自定义标签、hash、归档、恢复、撤回、删除可替换版本、重发和 yank 语义。

#### Scenario: latest 解析
- **WHEN** 客户端未指定版本、标签或 hash
- **THEN** 系统只解析 `latest_version_id` 指向的可分发版本

#### Scenario: 已撤回版本
- **WHEN** 客户端下载 YANKED 版本
- **THEN** 系统拒绝下载且不得回退到其他版本

### Requirement: 搜索和社交能力
系统 SHALL 支持技能关键字/命名空间/标签/排序搜索，以及收藏、评分、订阅和对应的我的列表。

#### Scenario: 搜索公开技能
- **WHEN** 匿名用户执行关键字搜索
- **THEN** 结果仅包含其有权读取且存在已发布版本的技能

#### Scenario: 重复收藏
- **WHEN** 用户重复收藏同一技能
- **THEN** 操作保持幂等且收藏计数不重复增加

