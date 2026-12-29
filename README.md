<p align="center">
  <img src="icon.png" width="88" height="88" alt="MuserQuest">
</p>

<h1 align="center">MuserQuest</h1>

<p align="center">
  <a href="https://github.com/VeraSolene/MuserQuest/actions/workflows/ci.yml"><img src="https://github.com/VeraSolene/MuserQuest/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
</p>

<p align="center"><strong>一个 Agent 管项目，四个 CLI 写代码。</strong></p>
<p align="center">从需求、计划、派工到审查与合并，MuserQuest 在本地完成整个开发闭环。</p>

<p align="center">
  <a href="https://muser.quest">官网</a> ·
  <a href="https://muser.quest/docs/">文档</a> ·
  <a href="https://github.com/VeraSolene/MuserQuest/releases">Releases</a> ·
  <a href="README.en.md">English</a>
</p>

## 概览

MuserQuest 是本地优先的编码 Agent 项目管理工作流。你描述目标，它把目标推进为可执行的计划，调度 Codex CLI、Claude Code、Gemini CLI 或 OpenCode 在独立 Git worktree 中完成任务，再经过验收、审查，最后合并。

```text
你 → MuserQuest → Worker CLI → worktree → 验收 → 审查 → merge
```

每个任务都有明确的范围、验收命令、分支和审查记录。只有审查通过的改动才会进入默认分支；队列、日志、结果和项目状态都保存在本地。

## 核心能力

- **分阶段推进**：可行性、需求、UI/UX、开发计划、派工、审查与合并。
- **按任务选择模型**：为不同任务指定 Worker、模型和推理档位；项目默认值可在创建项目时选择。
- **并行但隔离**：每个任务使用独立分支和 worktree，`allowed_paths` 越界会被拦截。
- **审查作为门禁**：验收命令、改动范围和代码指纹全部满足后才可合并；支持拒绝与自动返工。
- **Muse 项目侧聊**：授权项目目录后，Muse 侧聊可以通过本地文件协议派工、审查、返工、合并和取消，无需运行 shell。
- **本地优先**：纯本地 JSON + Git，不依赖代码托管账号，不保存密码或 API 密钥。

## 支持的 Worker

| Worker | CLI | 说明 |
|---|---|---|
| Codex CLI | `codex` | OpenAI 编码 CLI，支持自动化派工与推理档位 |
| Claude Code | `claude` | Anthropic Claude Code |
| Gemini CLI | `gemini` | Google Gemini CLI |
| OpenCode | `opencode` | 开源多模型 CLI；接入 DeepSeek、GLM、Kimi、Qwen 等模型 |

Worker 均以 CLI 方式执行，并需按各自官方流程完成登录。模型由对应 CLI 管理；创建项目时可以从已安装 Worker 的模型目录中选择默认模型，也可以为单个任务覆盖 Worker 和模型。

Claude Code 以 `acceptEdits` 权限模式非交互运行，自动批准文件编辑；其他工具权限由用户级 Claude Code 设置决定。项目级 hooks 和 MCP 配置不会加载。新项目默认忽略 `.muserquest/config.json`；项目级 `agent_commands`、`worker_sandbox` 与 `worker_sandbox_command` 只在它未被 Git 跟踪时生效。需要共享的自定义 Worker 请放在全局配置。

新项目默认启用严格 Worker 隔离（`worker_sandbox=required`）：macOS 使用 `sandbox-exec`，Linux 使用 `bubblewrap`（`bwrap`），Windows 和其他平台需要配置 `worker_sandbox_command` 接入外部容器/VM。无法建立隔离时任务会被拒绝。

## 安装

一条命令完成安装。安装脚本会自动识别平台、下载对应二进制并校验 SHA256：

macOS / Linux：

```bash
curl -fsSL https://muser.quest/install.sh | sh
```

Windows PowerShell：

```powershell
irm https://muser.quest/install.ps1 | iex
```

安装需要 Git。安装后运行 `muserquest doctor`，确认 Git 与 Worker CLI 可用。

要让 Bridge 在后台运行：

```bash
muserquest service install
muserquest service status
```

## CLI 语言

CLI 支持中英双语，中文仍是默认语言；英文为显式选择：

```bash
MUSERQUEST_LANG=en muserquest doctor
```

`MUSERQUEST_LANG=auto` 会跟随 `LC_ALL`/`LC_MESSAGES`/`LANG`；也可以在全局 `~/.muserquest/config.json` 中持久设置：

```json
{ "language": "en" }
```

环境变量优先于全局配置。帮助、错误、状态输出、提示、生成的邮件/通知和新项目模板会按当前语言输出；已保存的任务、结果和 PM 文件不会被追溯改写，`queued`、`needs_review`、`dispatch`、`review` 等状态或动作标识保持不变。

后台 Bridge 服务不会继承当前 shell 的环境变量；需要服务本身使用英文时，请在全局 `config.json` 中设置 `"language": "en"`。

## 快速开始

```bash
muserquest init ~/muserquest/projects/MyApp
muserquest service install
```

`init` 会交互选择默认 Worker 与模型，并创建本地 Git 仓库及项目状态。如果目标目录尚未在本机注册且已有 `.muserquest`，`init` 会先把旧状态隔离到 `.muserquest.imported-<时间>`，再使用全新状态；确认可信时显式传入 `--trust-existing-state`。初始化还会生成只显示一次的 PM 请求令牌；把它交给项目侧聊，PM 请求需要通过 `auth` 字段认证。丢失令牌后用 `muserquest pm token <project>` 轮换。随后直接对 MuserQuest 说：

```text
/muserquest 我想开发……
```

也可以手动派工和推进任务：

```bash
muserquest enqueue ~/muserquest/projects/MyApp \
  --title "修复登录按钮" \
  --prompt "只修改登录页按钮状态，补充测试" \
  --accept "npm test"

muserquest monitor ~/muserquest/projects/MyApp
muserquest review ~/muserquest/projects/MyApp <task-id> --approve
muserquest merge ~/muserquest/projects/MyApp <task-id>
```

其他常用命令：

```bash
muserquest cancel ~/muserquest/projects/MyApp <task-id>
muserquest models ~/muserquest/projects/MyApp
muserquest cost ~/muserquest/projects/MyApp
```

完整命令、任务格式和 PM 文件协议见 [中文教程](docs/TUTORIAL.md)、[English tutorial](docs/TUTORIAL.en.md)、[中文 PM 协议](docs/PM_PROTOCOL.md) 与 [English PM protocol](docs/PM_PROTOCOL.en.md)。

## 项目侧聊

项目初始化会创建 `.muserquest/pm/`。授权工作目录后，项目侧聊可以按 [Muse 项目侧聊技能](skills/muserquest/SKILL.md)（[English skill](skills/muserquest/SKILL.en.md)）向 `pm/requests/` 写入 JSON 请求：

- `dispatch`：派工
- `review`：批准、拒绝或自动返工；批准时可同时请求合并
- `merge`：合并已批准的任务
- `cancel`：取消排队、阻塞或运行中的任务

Bridge 负责校验认证、状态机、范围和代码指纹，并生成 `status.json` 与审查包。项目侧聊不直接修改队列、结果或 worktree。每个 PM 请求顶层必须包含用户提供的 `auth` 令牌；Bridge 只保存令牌哈希，并在处理前移除该字段，归档请求和响应都不会保留令牌。`muserquest pm status <project>` 查看是否已配置；`muserquest pm token <project>` 轮换令牌。升级已有项目后若尚未配置令牌，先运行 `muserquest pm token <project>`（或重新 `init`）生成并交给项目侧聊，否则 PM 请求会被拒绝。

## 安全模型

- 所有任务在独立 Git worktree 中执行；审核通过前不会改动默认分支。
- Bridge 从任务起始提交计算全部改动（包括 Worker 自行提交的内容），强制执行 `allowed_paths`、验收命令、范围检查和合并前复核。
- 批准会绑定代码指纹；批准后代码变化会使审批失效。
- 未注册目录里已有的 `.muserquest` 默认整体隔离；仓库通过 Git 跟踪的队列任务和 PM 请求会被隔离且不会执行。被跟踪的项目 `agent_commands` / `worker_sandbox` / `worker_sandbox_command` 不生效。
- `forbidden` 只写入 Worker prompt，不会被强制拦截；需要强制限制时使用 `allowed_paths`。
- 新项目默认 `worker_sandbox=required`：macOS 所有 Worker 使用 `sandbox-exec`；Linux 使用 `bubblewrap`；Windows 和其他平台必须配置 `worker_sandbox_command`（容器/VM 包装器）。已有项目保留原有默认值，可手动改为 `required`。
- macOS 的严格隔离阻止写入项目根、其他已注册项目、`MUSERQUEST_HOME`、shell 启动文件、`~/.local/bin` 和 LaunchAgents；阻止读取项目状态（当前 worktree 与其私有 Git 目录除外）、其他已注册项目、`MUSERQUEST_HOME` 和常见本机凭据目录。外层隔离启用时，MuserQuest 的外层策略是 Codex 的唯一沙箱策略：Codex 自己的 read-only/workspace-write 沙箱会被关闭（包括 `--sandbox=...`、`-s=...` 显式形式和缺省情况），app-server 使用 `danger-full-access`；显式 bypass 参数会被尊重。网络和其他路径的读写仍开放，除非外部包装器另行限制。
- Linux `bubblewrap` 以只读根挂载启动，仅工作树、私有 Git 目录和必要的 Worker 状态目录可写，并隐藏 MuserQuest 状态、其他项目和常见凭据目录。外部隔离命令的行为由用户提供的容器/VM 包装器负责。
- 任务文件、验收命令和 PM 请求都等同于本机代码执行权限。PM 请求现在需要项目令牌认证；令牌由用户交给项目侧聊，Bridge 只保存哈希。未启用严格隔离的 Worker 仍可能读取项目文件，因此严格隔离与请求认证需要同时使用。只运行来源可信的任务，不要把令牌、密码、私钥写入仓库、任务、日志或公开聊天。
- 严格隔离不是完整系统沙箱：网络一般仍可用；`worker_sandbox=auto` 的旧项目不会自动升级为严格隔离。处理不受信任的代码时，请使用容器、虚拟机或独立系统账号。
- `.muserquest` 及其状态子目录、事件/日志/沙箱状态文件如果是符号链接或其他非普通对象，命令会拒绝使用，不会跟随写入项目外；Git 状态或 diff 失败时任务标记为失败，审查与合并也会拒绝，不再把失败回退成“没有改动”。
- 从 v0.10.2 起，Release 资产会在 GitHub Actions 中生成构建来源证明（Sigstore/GitHub artifact attestations），可用 `gh attestation verify <文件> --repo VeraSolene/MuserQuest` 校验。安装脚本的 SHA256 校验和与二进制来自同一发布流程，只校验下载一致性，不能替代来源证明；Apple Developer ID 和 Windows 代码签名仍未启用。

## 文档

- [完整中文教程](docs/TUTORIAL.md)
- [English tutorial](docs/TUTORIAL.en.md)
- [中文 PM Coordinator 文件协议](docs/PM_PROTOCOL.md)
- [English PM Coordinator protocol](docs/PM_PROTOCOL.en.md)
- [English security policy](SECURITY.en.md)
- [中文开发流程](docs/WORKFLOW.md) · [English workflow](docs/WORKFLOW.en.md)
- [中文 Worker 监控接口](docs/WORKER_MONITORING.md) · [English monitoring](docs/WORKER_MONITORING.en.md)
- [贡献指南](CONTRIBUTING.md) · [安全说明](SECURITY.md) · [更新日志](CHANGELOG.md)

## License

[MIT](LICENSE)
