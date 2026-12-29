# Security Policy

MuserQuest 会在本机启动 Codex/Claude 等 Agent，并运行任务中的验收命令。请只运行你信任的任务文件。

## 安全默认值
- 项目纯本地存储（JSON + Git），不依赖代码托管账号；API Key 只从环境变量读取，不写入配置、日志或结果。
- Worker 在独立 Git worktree 和任务分支中工作，不直接修改 main。
- `.env` 等密钥文件默认加入 `.gitignore`。
- 不要把密码、Token、API Key 写入任务、日志、仓库或聊天。
- 生产部署、支付、发布、删除和数据库迁移需要人工批准。
- `.muserquest/queue/` 中的任务会被 Bridge 自动执行（含验收命令），请把该目录当作代码执行入口保护，不要接受不可信来源的任务文件。
- `allowed_paths` 是强制边界：Bridge 从任务起始提交计算全部改动（包括 Worker 自行提交），超出范围时任务标记为 `scope_violation`，不会进入正常审查合并流程。`forbidden` 只是 prompt 提示，不能作为强制限制。
- 导入尚未在本机注册的目录时，已有 `.muserquest` 默认隔离到 `.muserquest.imported-<时间>`；`--trust-existing-state` 才能保留。新项目默认忽略 `.muserquest/config.json`。被 Git 跟踪的队列任务、PM 请求会被隔离；被跟踪的项目 `agent_commands`/`worker_sandbox` 不生效。
- PM 请求没有身份认证，`reviewer` 只是自述字段。未隔离的 Worker 若能写项目目录，也能写 PM 请求；在 Linux/Windows 以及未启用沙箱的 Worker 上，审查不是抵御恶意 Worker 的安全边界。
- macOS 的 `worker_sandbox` 默认只覆盖 Codex/OpenCode，且不是完整系统沙箱：网络以及上述之外的其他路径读写仍开放。处理不受信任的代码时使用容器、虚拟机或独立系统账号。
- 安装脚本的 SHA256 校验和与二进制来自同一发布源，只校验下载一致性；当前发布物没有独立签名。

## 报告问题
请通过仓库的 Security Advisory 或 Issue 报告安全问题，不要在公开 Issue 中粘贴密钥或生产数据。
