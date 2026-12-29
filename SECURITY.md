# Security Policy

> English: [Security Policy (English)](SECURITY.en.md)

MuserQuest 会在本机启动 Codex/Claude 等 Agent，并运行任务中的验收命令。请只运行你信任的任务文件。

## 安全默认值
- 项目纯本地存储（JSON + Git），不依赖代码托管账号；API Key 只从环境变量读取，不写入配置、日志或结果。
- Worker 在独立 Git worktree 和任务分支中工作，不直接修改 main。
- `.env` 等密钥文件默认加入 `.gitignore`。
- 不要把密码、Token、API Key 写入任务、日志、仓库或聊天。
- 生产部署、支付、发布、删除和数据库迁移需要人工批准。
- `.muserquest/queue/` 中的任务会被 Bridge 自动执行（含验收命令），请把该目录当作代码执行入口保护，不要接受不可信来源的任务文件。
- `allowed_paths` 是强制边界：Bridge 从任务起始提交计算全部改动（包括 Worker 自行提交），超出范围时任务标记为 `scope_violation`，不会进入正常审查合并流程。`forbidden` 只是 prompt 提示，不能作为强制限制。
- 导入尚未在本机注册的目录时，已有 `.muserquest` 默认隔离到 `.muserquest.imported-<时间>`；`--trust-existing-state` 才能保留。新项目默认忽略 `.muserquest/config.json`。被 Git 跟踪的队列任务、PM 请求会被隔离；被跟踪的项目 `agent_commands`/`worker_sandbox`/`worker_sandbox_command` 不生效。
- PM 请求需要项目令牌认证：每个请求顶层必须带用户提供的 `auth`，Bridge 只保存 SHA-256 哈希，处理前删除该字段，归档请求和响应都不含令牌。`reviewer` 仍只是自述字段，令牌认证不验证具体聊天身份。未启用严格隔离的 Worker 仍可能读取项目状态，因此令牌认证必须与严格 Worker 隔离同时使用；只运行来源可信的任务。
- 新项目默认 `worker_sandbox=required`：macOS 对所有 Worker 及验收命令使用 `sandbox-exec`，阻止写入项目根、其他注册项目、`MUSERQUEST_HOME`、shell 启动文件、`~/.local/bin` 和 LaunchAgents，并阻止读取当前项目状态（worktree 与其私有 Git 目录除外）、其他注册项目、`MUSERQUEST_HOME` 和常见凭据目录；Linux 使用 `bubblewrap`，只读根、仅工作树/私有 Git/必要 Worker 状态可写并隐藏 MuserQuest 状态、其他项目和凭据目录；Windows 与其他平台必须配置 `worker_sandbox_command` 接入容器/VM，否则任务被拒绝。外层隔离启用时，Codex 自身的 read-only/workspace-write 沙箱（含显式参数和缺省策略）由外层策略替代，app-server 使用 `danger-full-access`。已有项目不会自动升级。严格隔离不是完整系统沙箱：网络通常仍可用；处理不受信任的代码时使用容器、虚拟机或独立系统账号。
- `.muserquest` 及其状态子目录、事件/日志/沙箱状态文件若是符号链接或其他非普通对象，会被拒绝；Git 状态或 diff 失败时任务失败，审查与合并拒绝，不会回退为空改动。
- 从 v0.10.2 起，Release 资产由 GitHub Actions 生成 Sigstore/GitHub 构建来源证明（artifact attestations），可用 `gh attestation verify <文件> --repo VeraSolene/MuserQuest` 校验。安装脚本的 SHA256 校验和与二进制来自同一发布源，只校验下载一致性；Apple Developer ID 和 Windows 代码签名仍未启用。

## 报告问题
请通过仓库的 Security Advisory 或 Issue 报告安全问题，不要在公开 Issue 中粘贴密钥或生产数据。
