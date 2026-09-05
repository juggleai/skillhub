# 事件触发自动化 · 写回验证

这是一次一次性的验证用改动，用来端到端验证 `jugglework-desktop` 的事件触发自动化功能：

1. GitHub 在这个 PR 上产生 `pull_request` / `issue_comment` 等事件。
2. `jugglework-server` 的事件中继把事件路由给订阅了这个仓库的自动化。
3. `jugglework-desktop` 认领投递后执行一次运行，运行期换取本次 GitHub App 安装令牌，
   把它挂载成一个远程 MCP 写回工具（`github-writeback-<automationId>`，指向 GitHub 官方
   托管的 `https://api.githubcopilot.com/mcp/`）。
4. 模型调用这个工具，在本 PR 下发表一条评论，完成写回闭环。

验证完成后这个 PR 可以直接关闭，不需要合并；这个文件也可以随时删除。
