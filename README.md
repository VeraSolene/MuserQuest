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

Claude Code 以 `acceptEdits` 权限模式非交互运行，自动批准文件编辑；其他工具权限由用户级 Claude Code 设置决定。项目级 hooks 和 MCP 配置不会加载。新项目默认忽略 `.muserquest/config.json`；项目级 `agent_commands` 与 `worker_sandbox` 只在它未被 Git 跟踪时生效。需要共享的自定义 Worker 请放在全局配置。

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

## 快速开始

```bash
muserquest init ~/muserquest/projects/MyApp
muserquest service install
```

`init` 会交互选择默认 Worker 与模型，并创建本地 Git 仓库及项目状态。如果目标目录尚未在本机注册且已有 `.muserquest`，`init` 会先把旧状态隔离到 `.muserquest.imported-<时间>`，再使用全新状态；确认可信时显式传入 `--trust-existing-state`。随后直接对 MuserQuest 说：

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

完整命令、任务格式和 PM 文件协议见 [教程](docs/TUTORIAL.md) 与 [PM Coordinator 协议](docs/PM_PROTOCOL.md)。

## 项目侧聊

项目初始化会创建 `.muserquest/pm/`。授权工作目录后，项目侧聊可以按 [Muse 项目侧聊技能](skills/muserquest/SKILL.md) 向 `pm/requests/` 写入 JSON 请求：

- `dispatch`：派工
- `review`：批准、拒绝或自动返工；批准时可同时请求合并
- `merge`：合并已批准的任务
- `cancel`：取消排队、阻塞或运行中的任务

Bridge 负责校验状态机、范围和代码指纹，并生成 `status.json` 与审查包。项目侧聊不直接修改队列、结果或 worktree。

## 安全模型

- 所有任务在独立 Git worktree 中执行；审核通过前不会改动默认分支。
- Bridge 从任务起始提交计算全部改动（包括 Worker 自行提交的内容），强制执行 `allowed_paths`、验收命令、范围检查和合并前复核。
- 批准会绑定代码指纹；批准后代码变化会使审批失效。
- 未注册目录里已有的 `.muserquest` 默认整体隔离；仓库通过 Git 跟踪的队列任务和 PM 请求会被隔离且不会执行。被跟踪的项目 `agent_commands` / `worker_sandbox` 不生效。
- `forbidden` 只写入 Worker prompt，不会被强制拦截；需要强制限制时使用 `allowed_paths`。
- macOS 上，Codex CLI 与 OpenCode 的 Worker 及验收命令默认使用 `sandbox-exec`：阻止写入项目根、其他已注册项目和 `MUSERQUEST_HOME`，阻止读取 `MUSERQUEST_HOME`，并阻止写入 shell 启动文件、`~/.local/bin` 和 LaunchAgents。Codex 的内部 `workspace-write` 沙箱由外层替代；除上述限制外，其他路径的读写和网络仍开放。可通过 `worker_sandbox` 显式调整。
- 任务文件、验收命令和 PM 请求都等同于本机代码执行权限。PM 请求没有身份认证；未隔离的 Worker 也能写项目文件。只运行来源可信的任务，不要把密码、令牌或私钥写入请求、prompt 或日志。
- 该隔离不是完整系统沙箱；Linux、Windows 以及其他 Worker 默认没有同等保护。处理不受信任的代码时，请使用容器、虚拟机或独立系统账号。
- 安装脚本的 SHA256 校验和与二进制来自同一发布源，只用于校验下载一致性；当前发布物没有独立签名。

## 文档

- [完整教程](docs/TUTORIAL.md)
- [PM Coordinator 文件协议](docs/PM_PROTOCOL.md)
- [开发流程](docs/WORKFLOW.md)
- [Worker 原生监控接口](docs/WORKER_MONITORING.md)
- [贡献指南](CONTRIBUTING.md) · [安全说明](SECURITY.md) · [更新日志](CHANGELOG.md)

## License

[MIT](LICENSE)
