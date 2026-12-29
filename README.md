# MuserQuest

官网：[Muser.Quest](https://muser.quest) · [English README](README.en.md)

MuserQuest 是跨平台智能体项目经理工作流：**用户只和 MuserQuest 交谈**，MuserQuest 负责可行性、需求、UI/UX、计划、任务拆分、模型路由和审查；用户自选的 CLI 型 Worker（Codex / Claude / Gemini / OpenCode，Codex/Claude 桌面端内置二进制也会自动检测），在独立 Git worktree 中完成任务。

MuserQuest 提供 Windows、Linux、macOS 跨平台本地 Bridge 和项目初始化工具。完整教程见 [docs/TUTORIAL.md](docs/TUTORIAL.md)。

## 快速安装

一条命令完成安装。MuserQuest 是单文件程序，**不需要预装 Go、Python 或其他运行时**，安装脚本会自动识别平台、下载对应二进制并校验 SHA256：

macOS / Linux：

```bash
curl -fsSL https://muser.quest/install.sh | sh
```

Windows PowerShell：

```powershell
irm https://muser.quest/install.ps1 | iex
```

指定执行 Agent 并启用后台 Bridge：

```bash
# macOS / Linux
curl -fsSL https://muser.quest/install.sh | sh -s -- --agent codex --daemon
```

```powershell
# Windows（iex 不能传参，用环境变量）
$env:MUSERQUEST_AGENT = "codex"; $env:MUSERQUEST_DAEMON = "1"
irm https://muser.quest/install.ps1 | iex
```

唯一必需的外部依赖是 Git（worktree 隔离靠它）；未安装时安装脚本和 `muserquest doctor` 会给出官方安装引导。如果终端提示找不到 `muserquest` 命令，安装脚本会打印可直接复制的 PATH 修复命令。

安装脚本会创建顶层工作目录 `~/muserquest`（可用 `MUSERQUEST_WORKSPACE` 覆盖）；全新或空目录会同时创建 `projects/`，已有目录的内容不会被覆盖。安装末尾会显示 **Muse 授权目录步骤**：在 Muse 中打开 `Settings → File system access → Allowed folders → Add folder`，选择 `~/muserquest`。macOS 交互安装可选择立即打开 Muse 完成该步骤；`--yes`/非交互安装只打印指引，不会自动修改 Muse 设置；设置 `MUSERQUEST_SKIP_MUSE_AUTH=1` 可跳过引导。授权用 Muse 自己的文件夹选择器确认，以便项目侧聊读取本机项目和审查材料。

安装时会引导选择执行 Worker；MuserQuest 本体只依赖 Git，支持的内置 Worker CLI 可在缺失时自动安装（部分安装方式需要 Node/npm、Homebrew 或网络），纯本地 JSON + Git，不需要任何代码托管账号。创建项目时还可以再次选择 Worker 与模型：

| Worker | 类型 | 需要什么 | 适合场景 |
|---|---|---|---|
| `codex` | CLI | Codex / ChatGPT 桌面端或 Codex CLI（登录）；缺失时自动安装 | 自动派工、档位路由 |
| `claude` | CLI | Claude 桌面端或 Claude Code（登录）；缺失时自动安装 | 已有 Claude 订阅 |
| `gemini` | CLI | Gemini CLI（登录）；缺失时自动安装 | 已有 Gemini 账号 |
| `opencode` | CLI | OpenCode（配置供应商）；缺失时自动安装 | 一个入口接 DeepSeek/GLM/Kimi/Qwen 等多家模型 |
| 自定义 | CLI | 全局或项目 config 的 `agent_commands`（不自动安装） | 自有编码 Agent CLI |

Worker 只支持 CLI 型：API 型模型不能执行 shell、不能自己改文件，对编码任务作用有限，故不提供。想用 DeepSeek/GLM/Kimi/Qwen 模型，通过 OpenCode 接入即可；Gemini 用 Gemini CLI。装了 Codex/Claude 桌面端的用户无需再装 CLI，MuserQuest 会自动检测桌面端内置二进制（doctor 会显示来源：CLI 或桌面端内置）；桌面端内部布局未公开、可能随版本变化，检测不到时按引导装 CLI 即可（同一账号/订阅）。

项目创建或 `setup` 选择未安装的内置 CLI 时，MuserQuest 会自动通过官方渠道安装：Codex / Gemini 使用 npm（Homebrew 回退），Claude Code 使用官方安装脚本（npm/Homebrew 回退；Windows 使用官方 PowerShell 脚本），OpenCode 使用官方安装脚本或 npm。npm 方式需要 Node.js/npm。自动安装只执行固定的官方安装命令，不会自动安装自定义 CLI；安装完成后，Codex / Claude / Gemini 等仍需按厂商官方流程登录。设置 `MUSERQUEST_NO_AUTO_INSTALL=1` 可禁用自动安装。

可选：让 Bridge 登录后自动运行（macOS launchd / Linux systemd user / Windows Task Scheduler）：

```bash
muserquest service install
muserquest service status
```

开发者也可以从源码构建（需要 Go 环境）：

```bash
git clone <仓库地址> muserquest
cd muserquest
go build -o muserquest .
```

## 创建或导入项目

初始化是纯本地的（本地目录 + Git + JSON 状态），不需要任何代码托管账号：

```bash
muserquest init ~/muserquest/projects/MyApp
```

交互式创建会先列出内置 Worker 与配置中的自定义 CLI（标出是否已安装；选择未安装的内置 CLI 会自动安装），再列出该 Worker 可用的模型、当前项目模型和以往使用过的模型供选择，也可以手动输入模型名。选择会写入项目配置，作为该项目的默认 Worker 与模型。脚本方式可显式指定：

```bash
muserquest init ~/muserquest/projects/MyApp \
  --agent opencode --model opencode/deepseek-v4.1-flash-free
```

非交互式创建（stdin 不是终端）必须提供 `--model`；再次初始化已有项目且未指定 `--model` 时会沿用已有默认模型。省略 `agent` / `model` 的任务（包括 PM `dispatch`）会使用项目默认值；显式使用其他 Worker 的任务不会被套用该项目默认模型。

目录已存在且非空时，MuserQuest 只导入和补充模板，不覆盖已有文件。

## 日常使用

对 MuserQuest 说：

```text
/muserquest 我想开发……
```

MuserQuest 会按顺序产出：可行性分析 → 需求分析 → UI/UX 分析 → 开发计划与开发日志 → 任务拆分 → 按复杂度指定 Worker 与模型 → Worker 并行执行 → MuserQuest 审查。

手动添加任务（高级/脚本入口；正常使用只需对 MuserQuest 说出需求）：

```bash
muserquest enqueue ~/muserquest/projects/MyApp \
  --title "修复登录按钮" \
  --prompt "只修改登录页按钮状态，补充测试" \
  --agent codex --model gpt-6.2-sol --effort medium \
  --accept "npm test"
```

执行一个任务或启动 Bridge：

```bash
muserquest run-once ~/muserquest/projects/MyApp
muserquest bridge daemon
muserquest monitor ~/muserquest/projects/MyApp
muserquest monitor ~/muserquest/projects/MyApp --once
muserquest models ~/muserquest/projects/MyApp
muserquest cancel ~/muserquest/projects/MyApp <task-id>
muserquest review ~/muserquest/projects/MyApp <task-id> --approve --note "审查通过"
muserquest review ~/muserquest/projects/MyApp <task-id> --reject --rework --note "请修复……"
muserquest merge ~/muserquest/projects/MyApp <task-id>
muserquest cost ~/muserquest/projects/MyApp
```

`monitor` 是统一实时面板：显示队列、运行中任务（已运行时长、超时上限、最近日志行，日志长时间无输出会标记“疑似卡住”）和最近结果（验收与改动摘要），默认每 2 秒刷新，Ctrl+C 退出；`--once` 只输出一次快照。旧 `status` / `status --watch` 已移除，一次性查看请改用 `monitor --once`。

每个任务在 `muserquest/<task-id>-<name>` 分支和独立 worktree 中执行，结果写入 `.muserquest/results/`，等待 MuserQuest 审查后再合并。

审查使用 `review`：`--approve` 通过并绑定当前代码指纹，`--reject` 拒绝；拒绝时加 `--rework` 会自动生成返工任务（继承原 prompt、允许/禁止范围、验收命令、Worker/模型/超时，最多 3 轮），也可以只拒绝。只有 `approved`、验收通过、无范围违规且审查后代码指纹未变化的任务才能 `merge`。`enqueue --depends-on <task-id>`（或任务 JSON 的 `depends_on`）会让下游任务等待依赖合并；依赖被拒绝但仍在返工链中时下游继续等待，返工链合并后解锁，返工链全部失败则进入 `blocked`，之后依赖恢复时会自动重新检查。

### PM Coordinator：项目侧聊文件协议

项目初始化会创建 `.muserquest/pm/`。授权了工作目录的项目侧聊（如 Muse 项目侧聊）不需要执行命令，只需向 `.muserquest/pm/requests/<request-id>.json` 写 JSON，支持 `dispatch`（派工）、`review`（审查）、`merge`（合并）和 `cancel`（取消）。`review` 通过时可选 `"merge": true`，由 Bridge 在同一请求里继续执行完整合并校验。`muserquest bridge daemon` 或 `run-once` 领取并校验请求，将结果写到 `responses/<request-id>.json`、项目快照写到 `status.json`、审查材料写到 `reviews/<task-id>.json`；每个请求按 request id 幂等归档。请求只能设置允许的任务字段，不能伪造状态、审查记录或回调令牌。完整格式、幂等和错误规则见 [PM Coordinator 文件协议](docs/PM_PROTOCOL.md)，给项目侧聊的操作说明见 [Muse 项目侧聊技能](skills/muserquest/SKILL.md)。

每个项目是独立的文件单元：源码、`.muserquest/` 队列、运行状态、结果、日志、worktree 与邮件核验记录都只保存在该项目自己的根目录下。不同项目即使使用相同的任务 id 也不会共享状态或上下文；初始化时也不会读取当前工作目录里的模板。请为每个项目使用独立目录，不要把多个项目放在同一个 `muserquest init` 目录内。

Codex Worker 默认优先使用 `codex app-server` 增强模式，实时把命令执行、文件变更、diff 与增量 token 写入任务日志；如果增强模式在 turn 开始前启动或协议失败，会自动回退到配置的 `codex exec` 模板。turn 一旦开始就不会重跑，避免重复修改文件。项目配置 `codex_app_server: false` 可关闭增强模式。

OpenCode Worker 使用它自己的 ACP 接口 `opencode acp`（stdio JSON-RPC）：实时写入工具请求、进行中的命令、文件操作、退出码、助手文本分片、上下文用量和最终 Token。prompt 发出前握手失败才回退到配置的 `opencode run` 模板；prompt 已发出后不重跑。取消时先发送 `session/cancel`，再终止进程组。项目配置 `opencode_acp: false` 可关闭。不同 Worker 的外部协议保持独立，只统一写入任务日志和 monitor 展示；详见 [Worker 原生监控接口](docs/WORKER_MONITORING.md)。

**macOS Worker 写入隔离**：`worker_sandbox` 默认 `auto`，在 macOS 上为已验证的 Codex 与 OpenCode 外层启用 `/usr/bin/sandbox-exec`，阻止 Worker **和验收命令**写入当前项目根（其 worktree 与 worktree 私有 Git 目录除外）、其他已注册项目根目录以及 `MUSERQUEST_HOME`。验收命令可能在执行 Worker 修改过的测试脚本，因此与 Worker 使用同一隔离。Codex 的内层沙箱会自动关闭以避免嵌套（使用外部提供方所支持的 `danger-full-access` 语义），OpenCode 不需要额外调整。`worker_sandbox: "off"` 可关闭；其他 Worker 或自定义 CLI 可用 `worker_sandbox: "macos-sandbox-exec"` 显式启用。该隔离是定向写入保护，不是完整桌面沙箱：Linux/Windows 默认不启用，其他用户文件仍可被当前用户进程写入；读取权限也不受此限制。

任务完成邮件唤醒（可选）：先运行 `muserquest callback setup --to <Muse 邮箱> --smtp-user <你的 Gmail>`，再通过本机环境变量 `MUSERQUEST_SMTP_PASSWORD` 提供应用专用密码（或按提示填写 `~/.muserquest/config.json`，权限 0600）。`muserquest callback test` 验证发信通道，`muserquest callback status` 查看配置。配置后，任务进入终态时 Bridge 会用已验证发件地址向 Muse 邮箱发送带任务 id、状态和一次性令牌的邮件；令牌同时保存在项目私有的 `.muserquest/callbacks/<task-id>.json` 中。Muse 需同时核对发件地址、任务 id 与令牌，任何一项不匹配都应忽略邮件。邮件还包含一个不含令牌的 `MUSERQUEST ROUTE-SAFE` 块，核验后可以只转发该块给项目侧聊；依赖阻塞任务会收到不含令牌的 `[MUSERQUEST][ROUTE-SAFE]` 路由邮件。SMTP 失败只记任务日志，不影响任务结果。

`cancel` 叫停排队中或运行中的任务（终止 Worker 进程组，结果标记 cancelled，worktree 与日志保留）；审查通过后 `merge` 一键合并到默认分支（先试合并查冲突，冲突中止不留半合并状态，`--cleanup` 同时清理 worktree 与分支）；`cost` 按任务与模型汇总耗时和 token 用量（Worker 未报告 token 时记未知，不估算）。

## 安全默认值

- 纯本地运行，任务与结果只存本机 JSON
- Agent 只在任务 worktree 中工作，不直接改 `main`
- 密钥文件默认加入 `.gitignore`
- 项目状态、队列、日志、worktree 与邮件核验记录按项目根目录隔离
- `~/.muserquest/config.json` 含 SMTP 应用专用密码时权限收紧为 0600；不要把它提交到 Git 或发到聊天
- 任务有超时、验收命令和禁止事项；allowed_paths 由 Bridge 强制检查，越界即标记 scope_violation
- 任务队列文件等同本机代码执行权限，只放入你信任的任务；导入已有目录不会自动提交原有文件
- macOS 上 Codex/OpenCode 的 Worker 与验收命令默认有 MuserQuest 定向写入隔离，阻止修改项目状态、其他已注册项目和 `MUSERQUEST_HOME`；worktree 隔离本身仍不是完整桌面沙箱，Linux/Windows 与其他 Worker 默认没有同等保护。不要运行不受信任的任务；需要强隔离时使用容器、虚拟机或独立系统账号
- 自动安装 Worker 只执行固定的官方安装命令；离线或受控环境可设置 `MUSERQUEST_NO_AUTO_INSTALL=1` 禁用；自定义 CLI 不会自动安装
- PM 请求文件同样等同本机代码执行权限；只让受信任的项目侧聊在已授权目录中写请求，不要把密码、令牌或秘密写进 prompt、审查 note 或请求
- 审查包和日志可能包含 prompt、Worker 输出与代码内容，只在本地查看；不要整份转发到邮件或聊天
- 生产、支付、发布、删除等动作不由 Worker 自行执行
- 并行上限默认 2 个 Worker

## 卸载

删除命令入口即可，配置和项目不受影响：

macOS / Linux：

```bash
rm ~/.local/bin/muserquest
# 如需连配置一起删除：rm -rf ~/.muserquest
```

Windows PowerShell：

```powershell
Remove-Item "$HOME\.local\bin\muserquest.exe"
# 如需连配置一起删除：Remove-Item -Recurse -Force "$HOME\.muserquest"
```

卸载脚本不会删除顶层工作目录 `~/muserquest` 或其中的项目；`--purge` 只额外删除配置目录 `~/.muserquest`。

## 开源

MIT License。贡献指南见 [CONTRIBUTING.md](CONTRIBUTING.md)，安全说明见 [SECURITY.md](SECURITY.md)。
