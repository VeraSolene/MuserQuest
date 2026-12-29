# MuserQuest 使用教程

官网：[Muser.Quest](https://muser.quest)

> English: [Tutorial (English)](TUTORIAL.en.md) · [PM Coordinator protocol (English)](PM_PROTOCOL.en.md) · [Security policy (English)](../SECURITY.en.md)

> MuserQuest 是一套跨平台智能体协作工作流，支持 **Windows、Linux、macOS**。
>
> 核心理念：用户只和 MuserQuest 交谈；MuserQuest 负责可行性、需求、UI/UX、计划、任务拆分、模型路由和审查；用户选择的 CLI Worker（Codex CLI、Claude Code、Gemini CLI、OpenCode）在独立 Git 分支和 worktree 中完成任务。

---

## 1. MuserQuest 解决什么问题

传统使用多个 Agent 时，用户经常要在不同工具之间来回切换，重复说明背景、复制日志、判断模型档位，还要担心多个 Agent 同时修改同一批文件。

MuserQuest 把流程固定为：

```text
用户提出需求
  -> MuserQuest 可行性分析
  -> MuserQuest 需求分析
  -> MuserQuest UI/UX 分析
  -> MuserQuest 开发计划与开发日志
  -> MuserQuest 拆分任务并评估复杂度
  -> 按模型档位分配给所选 Worker
  -> Worker 在独立 worktree 并行开发
  -> 每个任务提交回 MuserQuest 审查
  -> 审查通过后合并与验收
```

你不需要向 Worker 重复解释项目背景。MuserQuest 会把每个任务压缩成清晰的任务包，Worker 只执行被分配的范围。

---

## 2. 系统架构

```text
┌──────────────┐
│     用户      │
└──────┬───────┘
       │ 只和 MuserQuest 交谈
┌──────▼───────┐
│ MuserQuest │  可行性 / 需求 / UI/UX / 计划 / 派工 / 审查
└──────┬───────┘
       │ 任务 JSON
┌──────▼───────────────┐
│ MuserQuest Bridge       │  队列 / 并发限制 / worktree / 日志 / 结果
└──────┬───────────────┘
       │
┌──────▼───────┐   ┌──────────────┐
│  CLI Worker  │   │  API Worker  │
└──────────────┘   └──────────────┘
```

### 2.1 MuserQuest

MuserQuest 负责：

- 判断项目是否可做、是否有合规或平台风险
- 写可行性、需求、UI/UX、开发计划和开发日志
- 把大任务拆成可独立验收的小任务
- 按复杂度选择 Agent、模型和推理档位
- 生成任务包并派工
- 审查 Worker 的 diff、测试结果和风险
- 按 P1 / P2 / P3 分级，未清零 P1 不合并

### 2.2 Worker：用户自选

Worker 只负责执行单个任务：

- 在独立 Git worktree 中修改代码
- 运行测试和构建
- 输出修改说明、测试结果、未验证项和风险
- 不自行扩大范围，不直接修改 `main`

### 2.3 MuserQuest Bridge

Bridge 是本地桥接程序，负责：

- 监听已注册项目的 `.muserquest/queue/`
- 处理项目 `.muserquest/pm/requests/` 里的 PM 派工、审查和合并请求
- 原子认领任务，避免重复执行
- 限制并行 Worker 数量，默认最多 2 个
- 为每个任务创建 `muserquest/<task-id>-<name>` 分支和独立 worktree
- 按任务指定的 Worker、模型和推理档位启动 CLI Worker
- 运行验收命令
- 把结果写入 `.muserquest/results/`，日志写入 `.muserquest/logs/`

### 2.4 PM Coordinator

PM Coordinator 是 Bridge 内的项目级文件协议。项目侧聊（例如被用户授权了 MuserQuest 工作目录的 Muse 侧聊）把 `dispatch` / `review` / `merge` 请求写成 JSON，放到项目的 `.muserquest/pm/requests/`；Bridge 校验后执行，并把每个请求的响应写到 `pm/responses/`，把状态快照写到 `pm/status.json`，把审查材料写到 `pm/reviews/<task-id>.json`。每个请求顶层必须带项目 PM 令牌 `auth`；令牌在初始化时显示一次，由用户交给项目侧聊，Bridge 只保存哈希。项目侧聊不需要 shell，也不能直接改队列或结果。协议见 [PM Coordinator 文件协议](PM_PROTOCOL.md)。

---

## 3. 支持平台与依赖

### 3.1 支持平台

| 平台 | 安装方式 | Bridge 后台服务 |
|---|---|---|
| macOS | 官网一键脚本 `curl -fsSL https://muser.quest/install.sh \| sh` | launchd |
| Linux | 官网一键脚本 `curl -fsSL https://muser.quest/install.sh \| sh` | systemd user service |
| Windows | 官网一键脚本 `irm https://muser.quest/install.ps1 \| iex`（PowerShell） | Task Scheduler 计划任务 |

### 3.2 必需依赖

用官网一键安装脚本一条命令即可，脚本会自动识别平台、下载对应二进制并校验 SHA256。

- Git（唯一必需的外部依赖，worktree 隔离靠它；未安装时安装脚本会给出官方安装引导）
- 一个执行 Worker（见第 5 章）：Codex CLI、Claude Code、Gemini CLI 或 OpenCode，安装并登录对应 CLI

纯本地运行：项目状态是本地 JSON + Git，不需要任何代码托管账号。

> 安全提醒：不要把密码、Token 发到聊天、任务文件、日志或 Git 仓库。只使用官方登录和授权流程。

---

## 4. 安装 MuserQuest

官网一键安装脚本是首选路径：一条命令完成下载、SHA256 校验和安装。

安装脚本会创建顶层工作目录 `~/muserquest`（可用 `MUSERQUEST_WORKSPACE` 覆盖）；全新或空目录同时创建 `projects/`，已有目录内容不会被覆盖。安装末尾会显示 Muse 授权目录步骤：打开 Muse 的 `Settings → File system access → Allowed folders → Add folder`，选择 `~/muserquest`。macOS 交互安装可选择立即打开 Muse 完成该步骤；`--yes`/非交互模式只打印指引，不会修改 Muse 设置；`MUSERQUEST_SKIP_MUSE_AUTH=1` 可跳过本次引导。实际授权仍需在 Muse 的目录选择器中由用户确认。

从 v0.10.2 起，Release 资产附带 GitHub artifact attestation（Sigstore 构建来源证明）。需要独立核对来源时，下载资产后运行：

```bash
gh attestation verify <下载的文件> --repo VeraSolene/MuserQuest
```

安装脚本本身仍只校验 SHA256，不要求安装 GitHub CLI；Apple Developer ID 与 Windows 代码签名仍未启用。

### 4.0 CLI 语言

CLI 默认保留中文，可用环境变量或全局配置选择英文：

```bash
MUSERQUEST_LANG=en muserquest doctor
```

- `zh`：中文（默认）。
- `en`：英文。
- `auto`：跟随 `LC_ALL`/`LC_MESSAGES`/`LANG`，`en*` 使用英文，其余使用中文。
- 环境变量优先于全局 `~/.muserquest/config.json` 中的 `"language": "en"` / `"auto"`。

帮助、错误、状态、提示、生成的邮件/通知以及 `init` 选择的新项目模板按当前语言输出；已保存的任务、结果和 PM 文件不会被追溯改写；`queued`、`needs_review`、`dispatch`、`review` 等状态和动作标识保持不变。完整英文文档见 [English tutorial](TUTORIAL.en.md)、[English PM protocol](PM_PROTOCOL.en.md) 与 [English security policy](../SECURITY.en.md)。

后台 Bridge 服务不会继承当前 shell 的环境变量；需要服务本身使用英文时，请在全局 `~/.muserquest/config.json` 中设置 `"language": "en"`。

### 4.1 macOS

打开“终端”运行：

```bash
curl -fsSL https://muser.quest/install.sh | sh
```

选择 Codex 并启用后台 Bridge：

```bash
curl -fsSL https://muser.quest/install.sh | sh -s -- --agent codex --daemon
```

选择 Claude：

```bash
curl -fsSL https://muser.quest/install.sh | sh -s -- --agent claude --daemon
```

### 4.2 Linux

打开终端运行：

```bash
curl -fsSL https://muser.quest/install.sh | sh -s -- --agent codex --daemon
```

如果系统没有 systemd 用户服务，安装脚本会提示手动运行：

```bash
muserquest bridge daemon
```

### 4.3 Windows

打开 PowerShell 运行：

```powershell
irm https://muser.quest/install.ps1 | iex
```

选择 Codex 并启用后台 Bridge（`iex` 不能传参，用环境变量）：

```powershell
$env:MUSERQUEST_AGENT = "codex"; $env:MUSERQUEST_DAEMON = "1"
irm https://muser.quest/install.ps1 | iex
```

选择 Claude：

```powershell
$env:MUSERQUEST_AGENT = "claude"; $env:MUSERQUEST_DAEMON = "1"
irm https://muser.quest/install.ps1 | iex
```

### 4.4 开发者路径：从源码构建

需要 Go 环境，适合想改代码或审计构建的开发者：

```bash
git clone <仓库地址> muserquest
cd muserquest
go build -o muserquest .
```

### 4.5 检查环境

安装后运行：

```bash
muserquest doctor
```

正常输出类似：

```text
MuserQuest 环境检查（https://muser.quest）
操作系统：macOS arm64 / MuserQuest 0.10.2
默认执行 Worker：codex
✓ Git：git version ...
可用 Worker（muserquest setup --agent <名称> 选择）：
  ✓ codex     Codex CLI        CLI：codex-cli ... ← 当前默认
  ✓ claude    Claude Code      CLI：claude-code ...
  ○ gemini    Gemini CLI       未安装
  ○ opencode  OpenCode         未安装
Bridge：可用
```

如果命令找不到，安装脚本已经打印了可直接复制的 PATH 修复命令，照着运行即可。也可以先用完整路径验证：

- macOS / Linux：`~/.local/bin/muserquest doctor`
- Windows：`& "$HOME\.local\bin\muserquest.exe" doctor`

---

## 5. 选择执行 Worker

Worker 只支持 CLI 型，用户自己选；MuserQuest 本体只依赖 Git，支持的内置 Worker CLI 未安装时会自动安装（部分方式需要 Node.js/npm、Homebrew 或网络）。创建项目或运行 `setup` 时可以选择 Worker。API 型模型不能执行 shell、不能自己改文件，对编码任务作用有限，故不提供；想用 DeepSeek/GLM/Kimi/Qwen 模型，通过 OpenCode 接入即可，Gemini 用 Gemini CLI。

| Worker | 需要什么 | 适合场景 |
|---|---|---|
| `codex` | Codex CLI（登录）；缺失时自动安装 | 自动派工、档位路由 |
| `claude` | Claude Code（登录）；缺失时自动安装 | 已有 Claude 订阅 |
| `gemini` | Gemini CLI（登录）；缺失时自动安装 | 已有 Gemini 账号 |
| `opencode` | OpenCode（配置供应商）；缺失时自动安装 | 一个入口接 DeepSeek/GLM/Kimi/Qwen 等多家模型 |
| 自定义 | 全局 config 或未被 Git 跟踪的项目 config 中的 `agent_commands`（不自动安装） | 自有编码 Agent CLI |

CLI 型 Worker 自带文件工具，在 worktree 里直接改代码并跑测试。

Claude Code Worker 以 `--permission-mode acceptEdits` 非交互运行，自动批准文件编辑；其他工具权限仍由用户级 Claude Code 设置决定。MuserQuest 同时传入 `--setting-sources user` 和 `--strict-mcp-config`，只加载用户级设置并忽略项目 `.mcp.json`，避免仓库自带的 hooks 或 MCP 服务进入 Worker 会话。使用前请确认本机 Claude Code 支持这些参数。

选择未安装的内置 CLI 时，MuserQuest 会自动通过官方渠道安装：Codex / Gemini 使用 npm（Homebrew 可作回退），Claude Code 使用官方安装脚本（npm/Homebrew 回退；Windows 使用官方 PowerShell 安装脚本），OpenCode 使用官方安装脚本或 npm。npm 安装需要 Node.js/npm；自动安装完成后，Codex / Claude / Gemini 等仍需按厂商官方流程登录。自定义 CLI 不会被自动安装。设置 `MUSERQUEST_NO_AUTO_INSTALL=1` 可以禁用自动安装。

选择或更换默认 Worker：

```bash
muserquest setup            # 交互选择，列出全部 CLI 型 Worker
muserquest setup --agent opencode
muserquest doctor           # 查看每个 Worker 是否就绪及来源
```

### 5.1 自定义 CLI Worker

在全局 `~/.muserquest/config.json` 或项目 `.muserquest/config.json` 的 `agent_commands` 中配置命令模板（`{model}`/`{effort}`/`{prompt}` 占位符，prompt 无占位符时走 stdin）。全局配置的 Worker 可用于所有项目和 `setup` / `init` 的选择器；项目配置可覆盖全局同名 Worker。例如先全局配置再运行 `muserquest setup --agent <名称>`，或创建项目时直接选择。自定义 CLI 不会被自动安装，模型列表也可能无法自动发现，创建项目时可以选择以往使用过的模型名或手动输入。

项目配置中的 `agent_commands`、`worker_sandbox` 与 `worker_sandbox_command` 只在 `.muserquest/config.json` 未被 Git 跟踪时生效。新项目会将该文件加入 `.gitignore`；这样远端仓库即使提交了同名配置，也不能注入 Worker 命令、改沙箱或挂接外部隔离命令。需要共享的自定义 Worker 应放在全局配置。

---

## 6. 创建或导入项目

初始化是纯本地的：本地目录 + Git + JSON 状态，不需要任何代码托管账号。

```text
选择 Worker（未安装的内置 CLI 会自动安装）
  -> 选择项目默认模型
  -> 指定或创建本地项目目录
  -> 导入 MuserQuest（模板、队列、配置）
  -> 开始可行性分析
```

### 6.1 新建本地项目

macOS / Linux：

```bash
muserquest init ~/muserquest/projects/MyApp
```

Windows PowerShell：

```powershell
muserquest init "$HOME\muserquest\projects\MyApp"
```

交互式创建会列出 Codex CLI、Claude Code、Gemini CLI、OpenCode 以及配置中的自定义 CLI，并标出是否已安装；选择未安装的内置 CLI 后会自动安装。随后列出该 Worker 实际可用、项目当前默认和以往使用过的模型，直接回车采用默认，或输入编号/模型名。未安装的 CLI 安装完成后仍需要按厂商流程登录。

脚本或自动化创建时可以直接指定 Worker 和模型：

```bash
muserquest init ~/muserquest/projects/MyApp \
  --agent opencode --model opencode/deepseek-v4.1-flash-free
```

非交互模式（stdin 不是终端）必须提供 `--model`；`--model` 可填写实时列表外的模型名。再次初始化已有项目且未指定 `--model` 时会沿用已有默认模型。项目选择的 Worker 和模型写入 `.muserquest/config.json`，任务（包括 PM 派工）省略 `agent` / `model` 时使用项目默认值。

### 6.2 导入已有本地项目

直接把已有目录传给 `init`：

```bash
muserquest init /path/to/existing-project
```

交互式运行会提示选择 Worker 和模型；已注册项目的本地配置会作为默认值显示。非交互运行可加 `--agent` 和 `--model`。如果目录已存在且非空，MuserQuest 只补充模板和配置，不覆盖其他已有文件。

如果目录尚未在本机注册，但里面已有 `.muserquest`，`init` 默认会把整个目录隔离到 `.muserquest.imported-<时间>`，然后创建全新的项目状态；其中的 `config.json`、队列、PM 请求和 worktree 都不会被这次导入使用。备份会保留在项目目录中供检查，并加入 `.gitignore`。只有明确确认来源可信时，才使用 `--trust-existing-state` 保留原状态。被 Git 跟踪的队列任务和 PM 请求即使保留下来也会被 Bridge 隔离，不会执行。

### 6.3 初始化后生成什么

```text
MyApp/
├── AGENTS.md
├── .gitignore
├── .muserquest/
│   ├── config.json
│   ├── queue/
│   ├── running/
│   ├── results/
│   ├── logs/
│   └── worktrees/
└── docs/
    └── muserquest/
        ├── README.md
        ├── 01-feasibility.md
        ├── 02-requirements.md
        ├── 03-ui-ux.md
        ├── 04-development-plan.md
        ├── 05-development-log.md
        └── 06-review-log.md
```

运行时目录 `queue/`、`running/`、`results/`、`logs/`、`worktrees/` 默认加入 `.gitignore`，不会提交到仓库。

`.muserquest/config.json` 记录项目的 `agent`（默认 Worker）与 `default_model`（默认模型），新项目默认忽略它，属于本机项目配置。

初始化还会生成项目的 PM 请求令牌，并在终端只显示一次原始值；Bridge 只在 `MUSERQUEST_HOME/pm-auth/` 保存其 SHA-256 哈希。把它交给项目侧聊，不要写进项目文件、任务或仓库。丢失后运行 `muserquest pm token <project>` 轮换；`muserquest pm status <project>` 只检查是否已配置。新项目默认 `worker_sandbox=required`，初始化输出会显示当前 Worker 隔离方式。

### 6.4 管理隔离状态

导入隔离和仓库跟踪防护会在项目目录外保留 `.muserquest.imported-<时间>`、`.muserquest.quarantine-<时间>` 等隔离目录，它们不会被 Bridge 读取。可以查看或清理：

```bash
muserquest quarantine list ~/muserquest/projects/MyApp
muserquest quarantine clean ~/muserquest/projects/MyApp --yes
```

如果确认某个完整导入状态可信，可以在停止 Bridge 后恢复：

```bash
muserquest quarantine restore ~/muserquest/projects/MyApp .muserquest.imported-<时间> --yes
```

恢复会把当前的 `.muserquest` 另存为 `.muserquest.replaced-<时间>`，再用备份替换；恢复后的状态仍按当前安全规则加载，被 Git 跟踪的配置可执行字段和队列/PM 请求仍然不会执行。仓库跟踪文件的隔离项（`.muserquest.quarantine-*`）只能检查或清理，不提供“恢复为项目状态”。

---

## 7. 使用 MuserQuest 开发项目

### 7.1 向MuserQuest 发起需求

初始化完成后，你只需要对 MuserQuest 说：

```text
/muserquest 我想开发一个……
```

MuserQuest 会先做可行性分析，而不是直接派工开发。涉及合规、平台规则、版权、付费绕过、账号安全或线上数据时，MuserQuest 会先给出风险结论；不可做或高风险项目会停在可行性关卡。

### 7.2 标准关卡

| 关卡 | 产物 | 通过条件 |
|---|---|---|
| G0 可行性 | `01-feasibility.md` | 技术、合规、成本、风险可接受 |
| G1 需求 | `02-requirements.md` | 目标、非目标、验收标准明确 |
| G2 UI/UX | `03-ui-ux.md` | 页面、流程、状态、异常明确 |
| G3 计划 | `04-development-plan.md` | 里程碑、任务、依赖、回滚明确 |
| G4 派工 | 任务 JSON | 范围、模型、验收命令明确 |
| G5 审查 | `06-review-log.md` | P1 清零，测试结果可信 |
| G6 合并验收 | Git 合并记录 | 编译、测试、真机/线上验证分开记录 |

### 7.3 任务拆分原则

每个任务应满足：

- 只做一件事
- 文件范围尽量不重叠
- 有明确验收命令
- 有禁止事项
- 能独立审查和回滚
- 失败时知道如何升级模型或缩小范围

不要把“开发整个 App”作为一个任务派给 Worker。应拆成登录、数据层、页面、接口、测试等独立任务。

---

## 8. 模型路由与 Token 节约

项目创建时选定的默认 Worker 与模型保存在项目配置中；任务（包括 PM 派工）省略 `agent` / `model` 时使用项目默认值。单个任务可以显式指定 Worker 或模型覆盖默认设置；如果任务换用了另一个 Worker 而又省略 `model`，会使用该 Worker 自己的默认模型，而不是项目为原 Worker 选定的模型。下面以 Codex 档位为例说明模型路由。

### 8.1 Codex 默认路由

| 档位 | 适用任务 |
|---|---|
| Luna High | 文案、格式化、批量改名、规则明确的重复任务 |
| Terra Medium | 截图/UI 检查、文档整理、轻量视觉任务 |
| Sol Medium | 默认开发档：常规功能、单模块修改、普通 Bug、单元测试 |
| Sol High | 跨文件调用链、普通重构、范围已定位的疑难问题 |
| Astra Medium | 跨客户端/服务端、授权、数据库、并发时序、复杂识别链路，或 Sol 已失败一次 |
| Astra High | 高风险、高不确定性、线上事故、数据一致性、安全问题，或低档位连续失败 |
| xhigh / max / Persistent | 只用于架构攻坚，不进入日常开发 |

不同 Worker 的定位建议：复杂、跨文件、高风险任务优先 CLI 型强模型（Codex CLI / Claude Code / Gemini CLI）；范围清晰、批量、低成本任务可用 OpenCode 接入的国产模型（DeepSeek/GLM/Kimi/Qwen）。能力随模型版本变化，以实际验收结果为准，不盲目信任低档位。

### 8.2 判断复杂度

派工前问四个问题：

1. 范围是否明确？明确就降一档。
2. 能否用测试验证？能验证就先用便宜模型。
3. 改错代价大吗？涉及授权、支付、数据库、线上数据就升一档。
4. 根因是否未知？未知且跨模块，才考虑 Astra。

### 8.3 升级规则

```text
Sol Medium 失败两次 -> Sol High
Sol High 仍定位不了 -> Astra Medium
Astra Medium 仍失败或风险很高 -> Astra High
```

不要一开始就使用 Astra High。简单任务使用高档模型通常只会增加成本，不会等比例提高质量。

### 8.4 其他节约方法

- MuserQuest 先压缩任务包，Worker 不读完整聊天记录
- 项目背景只维护一份 `AGENTS.md` 和架构摘要
- 每个任务只给相关文件范围，不全仓库乱搜
- 并行只用于独立任务，默认最多 2 个 Worker
- 失败任务先分析日志，再决定缩小范围、换模型或升档
- 在开发日志中记录模型、耗时、结果和返工次数，逐步校准路由

---

## 9. 任务文件格式

任务是 JSON 文件。示例：

```json
{
  "title": "修复登录按钮状态",
  "prompt": "只修改登录页按钮的禁用状态逻辑，并补充对应单元测试。不要改接口和数据结构。",
  "agent": "codex",
  "model": "gpt-6.2-sol",
  "effort": "medium",
  "allowed_paths": ["src/login/", "tests/login/"],
  "forbidden": ["不要修改数据库", "不要修改授权逻辑", "不要提交密钥"],
  "acceptance_commands": ["npm test -- login"],
  "timeout_seconds": 1800
}
```

字段说明：

| 字段 | 说明 |
|---|---|
| `title` | 任务标题 |
| `prompt` | 给 Worker 的具体要求 |
| `agent` | Worker 名称：`codex`/`claude`/`gemini`/`opencode` 或自定义 CLI；省略时使用项目默认 Worker |
| `model` | 模型名称；省略且任务与项目使用同一 Worker 时取项目 `default_model`，否则取该 Worker 内置默认；显式指定优先 |
| `effort` | `low` / `medium` / `high` / `xhigh` / `max` |
| `allowed_paths` | 允许修改范围 |
| `forbidden` | 写入 Worker prompt 的禁止事项；只是提示，不会强制拦截 |
| `acceptance_commands` | Bridge 在 worktree 中运行的验收命令 |
| `timeout_seconds` | 任务超时秒数 |
| `depends_on` | 依赖的任务 id 数组；依赖合并后才领取，可引用之后才出现的任务 |
| `dry_run` | 为 `true` 时不调用 Agent，只验证队列和 worktree |

> 注意：验收命令会在本机执行。只运行你信任的任务文件，不要把未知来源的任务 JSON 直接入队。`forbidden` 只是 prompt 提示，不会改变 Bridge 的范围检查；需要硬限制时使用 `allowed_paths`。

---

## 10. 派工、运行与查看结果

### 10.1 手动添加任务

```bash
muserquest enqueue ~/muserquest/projects/MyApp \
  --title "修复登录按钮" \
  --prompt "只修改登录页按钮状态，补充测试" \
  --agent codex \
  --model gpt-6.2-sol \
  --effort medium \
  --accept "npm test"
```

从任务文件入队：

```bash
muserquest enqueue ~/muserquest/projects/MyApp --task-file examples/task.example.json
```

### 10.2 执行一个任务

```bash
muserquest run-once ~/muserquest/projects/MyApp
```

Codex Worker 会优先尝试 `codex app-server` 增强模式，把命令执行、文件变更、diff 与多次 token 用量更新实时写入任务日志（`monitor` 的“最近日志”会显示）。增强模式在 turn 开始前失败时会自动回退到正常的 `codex exec` 命令；turn 开始后失败不会重跑，避免重复修改文件或重复消耗额度。项目配置中设 `"codex_app_server": false` 可关闭增强模式。

OpenCode Worker 使用其原生 `opencode acp`（Agent Client Protocol）接口，把工具请求、进行中的命令、文件操作、退出码、助手文本分片、上下文用量和最终 Token 写入日志；在 prompt 发出前的启动/握手失败才回退到原来的 `opencode run` 模板，发出后不重跑。用户取消时先发 ACP 的 `session/cancel`，再终止进程组。项目配置中设 `"opencode_acp": false` 可关闭。Codex、OpenCode 与未来的 Claude Code 原生接口各自保留自己的协议，MuserQuest 只统一日志和 monitor 展示，详见 [Worker 原生监控接口](WORKER_MONITORING.md)。

新项目默认启用严格 Worker 隔离（`worker_sandbox: "required"`），对 Worker **及其验收命令**生效，验收命令可能运行 Worker 修改过的测试脚本，因此不能豁免：

- **macOS**：使用系统 `sandbox-exec`。阻止写入当前项目根（worktree 与其私有 Git 目录除外）、其他已注册项目、`MUSERQUEST_HOME`、shell 启动文件、`~/.local/bin` 和 `~/Library/LaunchAgents`；同时阻止读取当前项目状态（worktree 与其私有 Git 目录除外）、其他已注册项目、`MUSERQUEST_HOME` 和常见凭据目录。外层隔离启用时，它是 Codex 的唯一沙箱策略：Codex 自己的 read-only/workspace-write 沙箱会被关闭（包括 `--sandbox=...`、`-s=...` 显式形式和缺省情况），app-server 使用 `danger-full-access`；显式 bypass 参数会被尊重。OpenCode 已实测在外部隔离内正常执行。
- **Linux**：使用 `bubblewrap`（`bwrap`）。以只读根挂载启动，仅工作树、私有 Git 目录和必要的 Worker 状态目录可写，并隐藏 MuserQuest 状态、其他注册项目和常见凭据目录。需要先安装 bubblewrap（例如 `sudo apt-get install bubblewrap`）。
- **Windows 与其他平台**：必须配置 `worker_sandbox_command`，把 Worker 放进外部容器或虚拟机运行；未配置时任务会被拒绝。

`worker_sandbox_command` 是 argv 前缀，MuserQuest 会把 Worker 可执行文件与参数追加在命令之后，支持 `{worktree}`、`{project}`、`{gitdir}`、`{muserquest_home}`、`{user_home}` 占位符；隔离强度由用户配置的容器/VM 包装器负责。可用 `"worker_sandbox": "external"` 明确要求使用外部命令，或设为 `"off"` 关闭隔离（不推荐）。该设置可放在全局 `~/.muserquest/config.json`，或未被 Git 跟踪的项目 `.muserquest/config.json`。已有项目保留 `auto`/`off`，不会自动升级；macOS 的 `auto` 仍只覆盖 Codex/OpenCode，可手动改为 `required`。严格隔离仍不是完整系统沙箱：网络以及上述之外的其他路径读写通常仍开放，处理不受信任的代码时请使用容器、虚拟机或独立系统账号。

### 10.3 启动 Bridge 守护进程

前台运行：

```bash
muserquest bridge daemon
```

安装为后台服务：

```bash
muserquest service install
muserquest service status
muserquest service uninstall
```

各平台服务方式：

- macOS：launchd，`~/Library/LaunchAgents/quest.muser.bridge.plist`
- Linux：systemd user，`~/.config/systemd/user/muserquest-bridge.service`
- Windows：Task Scheduler，任务名 `MuserQuestBridge`

### 10.4 查看进度

```bash
muserquest monitor ~/muserquest/projects/MyApp
muserquest monitor ~/muserquest/projects/MyApp --once
```

`monitor` 是统一实时面板：显示队列（排队时长）、运行中任务（已运行时长、超时上限、最近一行日志）和最近结果（验收通过与否、改动文件数、diff 摘要）。默认每 2 秒清屏刷新一次（`--interval 秒数` 可调），Ctrl+C 退出；`--once` 只显示一次快照。运行中任务的日志超过 5 分钟无新输出会标记“疑似卡住”（`--stuck-minutes 分钟` 可调），超过任务超时上限标记“已超时”；只提示，不会自动杀掉 Worker。旧 `status` / `status --watch` 已由 `monitor` 取代。

结果文件位于：

```text
~/muserquest/projects/MyApp/.muserquest/results/<task-id>.json
```

日志位于：

```text
~/muserquest/projects/MyApp/.muserquest/logs/<task-id>.log
```

结果状态含义：

| 状态 | 含义 |
|---|---|
| `queued` | 在队列中等待（可能还在等待依赖） |
| `running` | Worker 正在独立 worktree 中执行 |
| `needs_review` | Worker 完成且验收通过，等待 MuserQuest 审查 |
| `approved` | 审查通过，等待合并；审查后代码变化会使审批失效 |
| `rejected` | 审查拒绝；原任务不合并且不会自动恢复，返工是新任务 |
| `acceptance_failed` | Worker 完成但验收命令失败 |
| `failed` | Agent、worktree、超时或其他错误 |
| `cancelled` | 被 `cancel` 叫停，worktree 与日志保留 |
| `interrupted` | Bridge 在任务完成前退出或系统重启；Bridge 启动或后续轮询会恢复标记，worktree 与日志保留，不会自动重跑 |
| `blocked` | 依赖已终态且未合并；每次领取时会重新检查，依赖恢复等待或合并后回到队列，也可以取消 |
| `merged` | 已通过 `merge` 合并到默认分支 |

结果里的 `base_commit` 是任务 worktree 的起始提交；`changed_files` 和 `diff_stat` 从该提交计算，包含 Worker 自行提交的改动以及未提交改动。审批后的代码指纹仍包含任务分支头和未提交内容。

---

### 10.5 Worker 完成后邮件唤醒 Muse（可选）

Worker 结束后不一定要等下一次定时检查。配置后，Bridge 可以立即用你自己的 SMTP 邮箱向 Muse 的收件邮箱发送完成通知：

```bash
MUSERQUEST_SMTP_PASSWORD="Gmail 应用专用密码" \
  muserquest callback setup \
  --to "你的 Muse 收件邮箱" \
  --smtp-user "你的 Gmail 地址"

muserquest callback test
muserquest callback status
```

默认走 Gmail `smtp.gmail.com:587`（STARTTLS）。Gmail 需要开启两步验证并生成应用专用密码，不要使用登录密码，也不要把密码发到聊天或提交到 Git。密码只保存在本机 `~/.muserquest/config.json`（权限 0600），不会出现在任务日志、结果或邮件里。没有配置 callback 时 Bridge 完全跳过邮件；配置后发送失败只记入任务日志，不改变任务状态。

真实完成邮件的表单头为 `[MuserQuest] <task-id> <status>`，正文带任务 id、项目路径、状态、改动摘要、一次性令牌和本地核验记录路径。防伪造不依赖单一字段：

1. 在 Muse 的邮箱通知设置里确认收件邮箱，并把上面的发件地址设为可信指令来源（同时验证该发件地址）；Gmail 发出的邮件由 SPF/DKIM 保护。
2. Muse 收到后必须同时核对 **发件地址**、**任务 id** 和 **一次性令牌**。
3. 令牌在派工时随机生成（256 位十六进制），只存在于任务记录、邮件和项目私有的 `.muserquest/callbacks/<task-id>.json` 中。本地也可以用 `muserquest callback verify <project> <task-id> --token <token>` 核对；核验成功会写入 `used_at`，同一令牌再次核验会被拒绝。
4. 任意一项不匹配就忽略邮件；不要仅凭主题或正文里的“任务完成”文字执行动作。

完成邮件还包含一个 `BEGIN MUSERQUEST ROUTE-SAFE` / `END MUSERQUEST ROUTE-SAFE` 块，只列出项目路径、任务 id、状态、状态文件、审查包和下一步提示，不含令牌、prompt、diff 或日志。主会话或用户在本地核验后，应只把这一个块转发给项目侧聊，不要转发邮件其余内容。项目侧聊收到后仍须读取本地 `status.json`、结果和审查包，不能把通知当作跳过审查的授权。

如果依赖任务已终态且未合并，导致排队任务变为 `blocked`，Bridge 会在配置了 callback 时发送主题为 `[MuserQuest][ROUTE-SAFE] <task-id> blocked` 的纯路由邮件。这封邮件不含一次性令牌，也不生成令牌核验记录；它只用于提醒主会话或用户把安全块转发给项目侧聊。邮件通道仍不直接让 Muse 项目侧聊开始新回合；若使用方尚未配置自动转发，就需要人工推动或继续轮询本地状态。

项目用独立目录存放自己的 `.muserquest/` 状态，因此不同项目即使任务 id 相同，队列、结果、日志、worktree 与核验记录也不会互相串扰。请勿把多个开发项目放在同一个项目根目录中。`muserquest init` 只使用安装目录/内嵌模板，不读取当前工作目录里的模板。

---

## 11. 审查、返工与合并

### 审查状态机

Worker 完成后不要直接合并。任务状态流转为：

```text
queued -> running -> needs_review -> approved -> merged
                 |               -> rejected（返工是新任务）
                 -> failed / cancelled / acceptance_failed / scope_violation / interrupted
queued -> failed（任务文件损坏）/ cancelled / blocked -> queued（依赖恢复）
```

先由 MuserQuest 审查：

1. 查看结果 JSON：状态、分支、变更文件、验收结果
2. 查看 diff：是否超出允许范围
3. 按 P1 / P2 / P3 记录问题
4. P1 必须修复并回归测试
5. 区分编译、自动化测试、真机验证、线上验证
6. 审查通过后再合并到 `main`

审查用 `review` 命令记录决定，而不再直接合并 `needs_review` 任务：

```bash
muserquest review ~/muserquest/projects/MyApp <task-id> \
  --approve --note "验收通过，改动符合范围" --reviewer Muse

muserquest review ~/muserquest/projects/MyApp <task-id> \
  --reject --note "禁用状态下按钮仍可点击，请修复并补充边界测试"

# 拒绝并自动生成返工任务：
muserquest review ~/muserquest/projects/MyApp <task-id> \
  --reject --rework --note "禁用状态下按钮仍可点击，请修复并补充边界测试"
```

- `--approve` 通过审查，记录审查者、意见、时间和当前**代码指纹**（任务分支头（包含 Worker 自行提交） + worktree 未提交改动 + 未跟踪文件内容），状态变为 `approved`。
- 审查后任何人再改任务分支或 worktree，代码指纹都会变化，审批自动失效；`merge` 会拒绝，必须重新审查。
- `allowed_paths` 和结果摘要从任务起始提交计算，覆盖 Worker 自行提交的文件；`merge` 前还会再次检查全部已提交和未提交改动。
- 只有 `needs_review` 或 `approved` 可审查。`acceptance_failed`、`failed`、`cancelled`、`scope_violation`、`interrupted` 等状态不能直接审查，应根据日志重新派工或处理。
- `--reject` 把原任务标为 `rejected`。加 `--rework` 会创建新任务：继承原 prompt、`allowed_paths`、`forbidden`、验收命令、Worker/模型/effort 与超时，并追加审查意见；`rework_of` 指向直接父任务，`rework_round` 递增，最多 3 轮。未提供审查意见时会附加通用的返工指引。原任务仍是 `rejected`，不会自动恢复。
- 审查者可通过 `--reviewer NAME` 指定（默认 `MuserQuest`）。
- PM Coordinator 还会生成 `.muserquest/pm/reviews/<task-id>.json` 审查包，`review` 和 `merge` 后会刷新；本机审查时可直接读取。它含 prompt、diff 摘要、验收、Worker 输出末尾和审查记录，但不含回调令牌；其中仍可能包含代码、日志和秘密，不要整份转发。

依赖调度：

```bash
muserquest enqueue ~/muserquest/projects/MyApp \
  --title "接入登录接口" --prompt "……" \
  --depends-on <前置任务-id>
```

依赖必须在 `merged` 后才领取（仅 `approved` 不会解锁，因为代码还没进入下游 worktree 的基线）。如果依赖被拒绝但已有自动返工任务，下游会继续等待返工链；返工链中出现 `merged` 后解锁。返工链全部失败或依赖以失败/取消等终态结束时，下游标记 `blocked`。每次领取任务时都会重新检查 blocked 任务的依赖；如果之后有新返工任务或依赖变为可等待/已合并，它会自动回到 `queued`。仍阻塞时可以取消后重新派工。

### 合并

审查通过后一键合并：

```bash
muserquest merge ~/muserquest/projects/MyApp <task-id>
# 合并后同时删除任务 worktree 与分支：
muserquest merge ~/muserquest/projects/MyApp <task-id> --cleanup
```

`merge` 只接受 `approved`、验收通过、无范围违规、且审查通过的代码指纹仍与当前代码一致的任务；合并前会重新计算起始提交到任务分支的全部改动并检查 `allowed_paths`，再检查主工作区干净、位于默认分支，并先在临时 worktree 试合并——有冲突会中止并列出冲突文件，不会留下半合并状态，任务仍是 `approved`。合并使用 `--no-ff`，结果 JSON 记录合并提交哈希；重复合并会被拒绝。

方向错了随时叫停：

```bash
muserquest cancel ~/muserquest/projects/MyApp <task-id>
```

排队中的任务直接移出队列；运行中的任务终止 Worker 进程组。结果标记 `cancelled`，worktree 与日志保留供审查，不自动删除。已完成或不存在的任务会明确报错。

成本账本：

```bash
muserquest cost ~/muserquest/projects/MyApp
```

按任务与模型汇总数量、总耗时和 token 合计。token 从 Worker 输出解析（如 `tokens used: 12,345`），Worker 没报告的记为未知、不估算，汇总会注明记录覆盖率。

### PM Coordinator：项目侧聊文件协议

项目初始化会创建 `.muserquest/pm/`。授权了工作目录的项目侧聊可以不执行 shell，只通过文件与 Bridge 协作：

```text
.muserquest/pm/
├── requests/<request-id>.json     项目侧聊写入
├── processing/<request-id>.json   已被 Bridge 领取
├── processed/<request-id>.json    已归档
├── responses/<request-id>.json    每个请求的响应
├── reviews/<task-id>.json         自动生成的审查包
├── models.json                    用户刷新后的 Worker/模型目录（可选）
└── status.json                    项目状态快照
```

需要让项目侧聊按任务选择 Worker 或模型时，先运行 `muserquest models <project>`。它会探测已安装 Worker 的模型并写入 `.muserquest/pm/models.json`；`--json` 同时把完整目录打印到标准输出。该命令不会由 Bridge 自动执行，因此目录可能过时，`generated_at`、`complete` 和 `discovery_error` 必须一起看。模型出现在目录里只说明 CLI 报告可见，不代表当前账号一定有权使用。

每个请求顶层必须带用户提供的项目 PM 令牌 `auth`。`init` 只显示一次原始令牌，Bridge 只保存 SHA-256 哈希；令牌缺失或错误时请求会得到 `error` 响应且不执行动作。`muserquest pm status <project>` 查看是否已配置；`muserquest pm token <project>` 显示新令牌并立即轮换旧令牌。已有项目升级后如果 `pm status` 显示未配置，先运行 `pm token` 或重新 `init` 生成令牌，再交给项目侧聊；否则所有 PM 请求都会因缺少有效令牌被拒绝。派工请求示例（文件保存为 `.muserquest/pm/requests/req-001.json`）：

```json
{
  "api_version": 1,
  "request_id": "req-001",
  "action": "dispatch",
  "auth": "<PM_TOKEN>",
  "tasks": [
    {
      "id": "T-001",
      "title": "修复登录按钮状态",
      "prompt": "只修改登录页按钮禁用逻辑，补充单元测试，不要改接口。",
      "allowed_paths": ["src/login/", "tests/login/"],
      "forbidden": ["不要修改授权逻辑"],
      "acceptance_commands": ["npm test -- login"],
      "timeout_seconds": 1800
    }
  ]
}
```

审查与合并：

```json
{
  "api_version": 1,
  "request_id": "req-002",
  "action": "review",
  "auth": "<PM_TOKEN>",
  "task_id": "T-001",
  "decision": "approve",
  "note": "验收通过，改动符合范围。",
  "reviewer": "Muse project chat"
}
```

```json
{
  "api_version": 1,
  "request_id": "req-003",
  "action": "merge",
  "auth": "<PM_TOKEN>",
  "task_id": "T-001",
  "cleanup": true
}
```

- 所有请求顶层必须包含用户提供的项目 PM 令牌 `auth`；它不能放在任务或其他字段里。Bridge 校验前会删除 `auth`，归档请求和响应都不保留令牌。不要把令牌写进任务、note、日志、项目文件或公开聊天。
- 请求内容中的 `request_id` 必须与文件名去掉 `.json` 后一致；同一个 request id 只执行一次。响应写入 `responses/<request-id>.json`，`status` 为 `ok` 或 `error`。字段错误但 JSON 有效的请求也会归档并返回 `error`；不完整的 JSON 留在 `requests/`，下个周期重试。
- `dispatch` 的每个任务必须显式给出唯一 `id` 和 `prompt`。只允许 [PM 协议](PM_PROTOCOL.md) 列出的任务字段，出现 `status`、`review`、`callback_token`、`merged_commit` 等运行字段会让整个批次失败。已有 id（包括已合并/失败的历史 id）不能复用；未知依赖或循环依赖整批拒绝。
- `review` 使用 `approve` / `reject`；拒绝时可加 `"rework": true`。通过时若项目规则允许直接合并，可加 `"merge": true` 和可选的 `"cleanup": true`，Bridge 会在记录批准后继续执行完整合并校验；合并失败时批准仍会保留，用新的 `merge` 请求重试。独立 `merge` 也可加 `"cleanup": true`。
- `cancel` 可取消 `queued`、`blocked` 或 `running` 任务，写入 `cancelled` 结果并保留 worktree、分支和日志；已有审查结果的任务不能取消。重复取消已取消任务会成功并标记 `already_cancelled`。
- 有依赖的任务在 `status.json` 中会显示 `waiting_rework_task`、`rework_in_progress` 或 `superseded_by`，帮助侧聊辨认正在等待的返工链；终态任务不再保留过期的 `dependency_state`。
- Bridge 在 `muserquest bridge daemon` 每个周期或 `muserquest run-once` 开头处理 PM 请求。如果请求一直留在 `requests/`，先确认 Bridge 正在运行、项目已注册。项目侧聊通过读取响应、`status.json` 和审查包了解进度。
- v1 不会因为 PM 请求向聊天推送消息，也不会由 review/merge 请求触发邮件；Worker 进入终态的回调邮件保持原样。项目侧聊需要轮询本地状态，或由用户/主会话转发非敏感的任务路由信息。回调令牌不进入 PM 响应、状态或审查包。
- 给 Muse 项目侧聊的操作说明在 [skills/muserquest/SKILL.md](../skills/muserquest/SKILL.md)，完整字段与错误规则在 [PM Coordinator 文件协议](PM_PROTOCOL.md)。

PM 请求文件和任务队列一样，等同本机代码执行授权。每个请求顶层必须带用户提供的项目 PM 令牌 `auth`；Bridge 只保存令牌哈希，处理前会删除该字段，归档请求和响应都不含令牌。只让受信任的项目侧聊在已授权目录中写请求，不要把密码、回调令牌或其他秘密写进 prompt、审查 note 或请求；不要把整份审查包或日志转发到邮件/聊天。`reviewer` 仍是自述字段。

---

## 12. 并行开发规则

并行不是越多越好。默认最多 2 个 Worker。

适合并行：

- 不同模块、不同文件范围
- 前端页面与后端接口已定义好契约
- 文档、测试、独立工具脚本

不适合并行：

- 同时修改同一文件或同一数据结构
- 依赖关系未定
- 数据库迁移、授权、支付等高风险任务
- 根因未知的线上事故

每个并行任务使用独立分支和 worktree，避免互相覆盖。

---

## 13. 安全规范

- 项目纯本地存储；如需备份或分享，自行决定方式，公开前检查历史提交中是否有密钥。
- 导入尚未在本机注册的仓库时，`.muserquest` 默认隔离；被 Git 跟踪的队列任务和 PM 请求会被隔离，被跟踪的项目 `agent_commands`/`worker_sandbox`/`worker_sandbox_command` 会被忽略。不要把上游仓库的 `.muserquest` 当成本地可信状态。
- `forbidden` 只是 prompt 中的提示，不会强制拦截；需要硬边界时使用 `allowed_paths`。
- 不把密码、Token 写入聊天、任务、日志、代码或 `.env.example`。
- Worker 不直接修改 `main`。
- 生产部署、支付、发布、删除、数据库迁移必须人工批准。
- 涉及授权、卡密、用户数据、线上数据库时，先备份并写回滚方案。
- 只运行可信任务文件；验收命令会在本机执行。
- PM 请求文件同样等同本机代码执行权限；只允许受信任的项目侧聊写请求，不要把秘密放进 prompt/审查 note，也不要让请求直接改队列或结果。
- PM 请求需要项目令牌认证：每个请求顶层必须带用户提供的 `auth`，Bridge 只保存令牌哈希，处理前删除该字段，归档请求和响应不含令牌。`reviewer` 仍只是自述字段，认证不验证具体聊天身份。未启用严格隔离的 Worker 仍可能读取项目状态，因此令牌认证必须与严格 Worker 隔离同时使用；只运行来源可信的任务。
- 新项目默认 `worker_sandbox: "required"`：macOS 对所有 Worker 启用 `sandbox-exec`，阻止写入项目根、其他注册项目、`MUSERQUEST_HOME`、shell 启动文件、`~/.local/bin` 和 LaunchAgents，并阻止读取项目状态（当前 worktree 及其私有 Git 目录除外）、其他注册项目、`MUSERQUEST_HOME` 和常见凭据目录；Linux 使用 `bubblewrap`，只读根、仅工作树/私有 Git/必要 Worker 状态可写并隐藏 MuserQuest 状态、其他项目和凭据目录；Windows 与其他平台必须配置 `worker_sandbox_command` 接入容器/VM，否则任务被拒绝。外层隔离启用时，Codex 的内部沙盒（包括显式参数和缺省策略）由外层策略替代，app-server 使用 `danger-full-access`。已有项目不会自动升级；网络通常仍可用，这不是完整系统沙箱。
- 审查包、结果和日志可能含代码、prompt 与 Worker 输出；只在本地查看，不要整份转发到邮件或聊天。一次性令牌不写进请求、邮件转发内容或聊天，也不要改名为其他字段绕过保护。
- `.muserquest` 及其状态子目录、事件/日志/沙箱状态文件若是符号链接或其他非普通对象，命令会拒绝使用，不会跟随写入项目外。
- Git 状态或 diff 失败、缺少任务起始提交或分支时，改动计算 fail closed：任务标记为失败，审查/合并拒绝，不再回退到只看未提交改动或把错误当成空改动。
- Agent 权限保持最小化；不要默认开启全盘访问或危险全权限模式。

---

## 14. 常见问题

### 14.1 `muserquest` 命令找不到

macOS / Linux：

macOS（zsh）：

```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc
source ~/.zshrc
muserquest doctor
```

Linux（bash）把 `~/.zshrc` 换成 `~/.bashrc`。

Windows PowerShell（运行后关掉 PowerShell 重新打开）：

```powershell
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path","User") + ";$HOME\.local\bin", "User")
muserquest doctor
```

### 14.2 Codex CLI / Claude Code 未安装

运行：

```bash
muserquest doctor
```

若 doctor 显示未安装，在创建项目或 `muserquest setup` 时选择该 Worker，MuserQuest 会自动通过官方渠道安装 CLI；安装完成后仍需按官方流程登录。

### 14.3 Worker 已移除提示

旧配置里默认 Worker 若是 `deepseek`/`glm`/`kimi`/`qwen` 等 API 型名称，doctor/setup 会提示已移除。运行 `muserquest setup` 改选 CLI 型即可；想用这些模型通过 OpenCode 接入。

### 14.4 Bridge 没有执行任务

检查：

```bash
muserquest monitor ~/muserquest/projects/MyApp --once
muserquest service status
muserquest bridge daemon
```

确认任务 JSON 在 `.muserquest/queue/`，且项目已通过 `muserquest init` 注册。输出中出现“已隔离仓库跟踪的队列任务”时，任务不会执行；请查看项目目录下的 `.muserquest.quarantine-<时间>/`，并检查该文件是否被 Git 跟踪。导入未注册目录时旧队列会被移到项目目录下的 `.muserquest.imported-<时间>`，这是预期的导入保护。

### 14.5 worktree 创建失败

常见原因：

- 项目还没有初始提交
- 基础分支不存在，例如默认分支不是 `main`
- 同名任务分支或 worktree 已存在

初始化时可指定基础分支：

```bash
muserquest init ~/muserquest/projects/MyApp --agent codex --model gpt-6.2-sol --base-branch master
```

### 14.6 验收命令在 Windows 失败

验收命令使用当前系统 shell。Windows 上不要使用只适用于 Linux/macOS 的命令，例如 `true`、`rm -rf`、`/tmp/...`。跨平台项目建议使用项目自己的测试命令，如 `npm test`、`go test ./...`、`cargo test`。

### 14.7 任务超时或成本过高

- 缩小任务范围
- 降低模型档位或减少并行
- 增加明确文件范围和验收命令
- 先让 MuserQuest 分析日志，不要让 Worker 无限重试

### 14.8 PM 请求没有响应

先确认请求确实在项目自己的 `.muserquest/pm/requests/` 且文件名与 `request_id` 一致。若响应 `message` 提示认证失败，检查请求顶层 `auth` 是否是用户提供的最新令牌（`muserquest pm status <project>` 可确认已配置）；令牌丢失时由用户在终端用 `muserquest pm token <project>` 轮换并重新提供，不要从文件读取或绕过：

```bash
muserquest monitor ~/muserquest/projects/MyApp --once
muserquest service status
muserquest run-once ~/muserquest/projects/MyApp
```

`run-once` 会先处理 PM 请求。响应在 `pm/responses/<request-id>.json`；有效 JSON 但字段错误的请求会返回 `error` 并归档，不完整的 JSON 会留在 `requests/` 等待重试。若请求长期停在 `processing/` 且没有响应，先确认 Bridge/手动进程是否仍在运行，不要直接编辑队列或结果。确认已经处理过的 request id 不要重复使用；用新 id 重试。

### 14.9 自动安装 Worker 失败

自动安装只使用各厂商的官方渠道：Codex/Gemini 优先 npm（Homebrew 回退），Claude Code 使用官方安装脚本（Windows 官方 PowerShell 脚本），OpenCode 使用官方安装脚本或 npm。Codex/Gemini 的 npm 安装需要 Node.js/npm；安装后还要完成各 CLI 自己的登录。检查网络、代理和 npm 权限后重试。设置 `MUSERQUEST_NO_AUTO_INSTALL=1` 只会禁用自动安装，之后可以按各厂商官方文档手动安装。`muserquest doctor` 会给出缺失 Worker 的登录/安装提示。

### 14.10 导入后原来的任务或配置不见了

未注册目录里已有的 `.muserquest` 默认被整体移到同级的 `.muserquest.imported-<时间>`，并没有删除。用 `muserquest quarantine list <project>` 可以看到它；确认可信后停止 Bridge，用 `muserquest quarantine restore <project> <name> --yes` 恢复，或者在首次导入时使用 `--trust-existing-state` 保留原状态。被 Git 跟踪的队列任务、PM 请求会被隔离拒绝执行，被跟踪的项目 `agent_commands`/`worker_sandbox`/`worker_sandbox_command` 会被忽略，这是为了避免仓库配置直接执行命令、关闭沙箱或挂接外部命令。

---

## 15. 卸载

删除命令入口即可，配置和项目不受影响。

macOS / Linux：

```bash
rm ~/.local/bin/muserquest
```

完全删除配置：

```bash
rm -rf ~/.muserquest
```

Windows PowerShell：

```powershell
Remove-Item "$HOME\.local\bin\muserquest.exe"
# 完全删除配置：Remove-Item -Recurse -Force "$HOME\.muserquest"
```

卸载不会删除你的项目目录。

---

## 16. 开源与贡献

MuserQuest 以 MIT License 开源。贡献时请遵守：

- 跨平台优先：Windows、Linux、macOS 都要考虑
- 核心为 Go 单文件二进制；路径使用 `path/filepath`，不要写死系统路径
- 新增平台命令时提供降级方案
- 新增 Agent 适配器时说明登录、权限、沙箱和失败处理
- 提交前运行测试并更新教程与更新日志

本地测试：

```bash
go vet ./...
go test ./... -v
```

---

## 17. 推荐的第一次使用流程

1. 安装 MuserQuest：macOS/Linux 运行 `curl -fsSL https://muser.quest/install.sh | sh -s -- --agent codex --daemon`，Windows 在 PowerShell 运行 `irm https://muser.quest/install.ps1 | iex`
2. 按安装末尾指引，在 Muse 的 `Settings → File system access → Allowed folders` 授权 `~/muserquest`
3. 检查环境：`muserquest doctor`
4. 创建项目：`muserquest init ~/muserquest/projects/MyApp`，选择 Worker 和模型；未安装的内置 CLI 会自动安装
5. 对 MuserQuest 说：`/muserquest 我想开发……`
6. 等 MuserQuest 完成可行性、需求、UI/UX 和计划
7. MuserQuest 拆任务并派工，Worker 在独立 worktree 执行
8. MuserQuest 审查每个任务，P1 清零后合并
9. 在开发日志中记录模型、成本、结果和返工情况
