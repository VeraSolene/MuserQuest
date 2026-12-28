# Security Policy

MuserQuest 会在本机启动 Codex/Claude 等 Agent，并运行任务中的验收命令。请只运行你信任的任务文件。

## 安全默认值
- 项目纯本地存储（JSON + Git），不依赖代码托管账号；API Key 只从环境变量读取，不写入配置、日志或结果。
- Worker 在独立 Git worktree 和任务分支中工作，不直接修改 main。
- `.env` 等密钥文件默认加入 `.gitignore`。
- 不要把密码、Token、API Key 写入任务、日志、仓库或聊天。
- 生产部署、支付、发布、删除和数据库迁移需要人工批准。
- `.muserquest/queue/` 中的任务会被 Bridge 自动执行（含验收命令），请把该目录当作代码执行入口保护，不要接受不可信来源的任务文件。
- allowed_paths 是强制边界：Worker 改动超出范围时任务标记为 scope_violation，不会进入正常审查合并流程。

## 报告问题
请通过仓库的 Security Advisory 或 Issue 报告安全问题，不要在公开 Issue 中粘贴密钥或生产数据。
