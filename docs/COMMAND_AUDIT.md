# 命令审查（v0.10.1）

审查原则来自已确认的实施顺序：**替代功能先就绪并验证，再移除旧入口**。
本阶段只移除已被 `monitor` 完全替代的 `status`；其余命令按职责和现有调用方审计，
没有替代入口或仍被安装器/后台服务/任务协议依赖的，不直接删除。

| 命令 | 当前职责 | 结论 | 理由 |
|---|---|---|---|
| `setup` | 选择默认 Worker、并行数并写全局配置；缺失内置 CLI 自动安装 | 保留 | 安装引导和重新选择 Worker 的写入口；`doctor` 只读，不能替代 |
| `doctor` | 检查 Git、Worker 来源、版本与安装状态 | 保留 | 安装后自检与排障入口，安装脚本和教程引用 |
| `init` | 创建/导入项目；交互选择 Worker 和默认模型；缺失内置 CLI 自动安装 | 保留 | 每个项目独立目录/状态的起点；新增项目级 `default_model`，脚本可用 `--agent` / `--model` |
| `enqueue` | 校验并写入任务 JSON、生成一次性邮件令牌、依赖校验 | 保留（高级/脚本/调试入口） | PM `dispatch` 的等价 CLI 入口；任务 JSON 协议与测试仍依赖，且供没有项目侧聊时手动恢复 |
| `run-once` | 前台执行队列中一个任务 | 保留（调试/无服务执行） | 未安装后台服务时的手动执行路径，也用于验证取消和 app-server 行为 |
| `bridge daemon` | 持续监听已注册项目、并行执行任务 | 保留（必需） | macOS launchd、Linux systemd、Windows Task Scheduler 的服务定义直接引用 |
| `service install/uninstall/status` | 管理三平台后台服务 | 保留（必需） | 自动后台运行与自启动的唯一入口；`service status` 是子命令，不是已移除的顶层 `status` |
| `monitor` | 队列/运行/结果统一实时面板 | 保留 | 替代 `status`；显示 PM 待处理请求数与依赖等待/blocked 状态 |
| `models` | 探测已安装 Worker 的模型并写 `.muserquest/pm/models.json` | 新增 | 任务级模型路由的可信目录；手动刷新，避免 Bridge 在轮询周期中调用外部 CLI |
| `status`（含 `--watch`） | 旧状态查看 | **已移除** | 功能已由 `monitor` / `monitor --once` 完整替代，相关解析和旧 `statusOptions` 已删除 |
| `cancel` | 叫停排队中或运行中的任务，终止进程组 | 保留 | 唯一的确定性急救控制；monitor 目前只读，尚无交互式取消替代 |
| `review` | `--approve` / `--reject`，拒绝可 `--rework` 自动返工 | **新增（v0.8.0）** | CLI 审查状态机的唯一写入口；通过时绑定代码指纹，merge 只接受通过审批的任务 |
| `merge` | 审查通过后合并到默认分支，试合并查冲突 | 保留 | 仅接受 `approved` 且指纹一致的任务；PM 的 `merge` action 与 CLI 共用同一实现 |
| `cost` | 按任务/模型汇总耗时与 token | 保留 | 成本可见性；实时监控面板已显示任务活动，但独立账本尚未被替代 |
| `callback setup/test/status/verify` | 配置/测试邮件唤醒，核对一次性令牌 | 新增 | 用户要求的 Worker 完成即时唤醒通道；邮件内含不含令牌的路由安全块，依赖阻塞会发送纯路由提醒 |
| `pm token/status` | 生成并显示新的项目 PM 认证令牌，或查看认证是否已配置 | 新增 | PM 请求认证的管理入口；`token` 会立即轮换旧令牌且只显示一次原始值，Bridge 只保存哈希；`status` 不显示令牌 |
| `quarantine list/clean/restore` | 查看、清理或恢复项目隔离状态 | 新增 | 导入隔离与仓库跟踪状态的可管理入口；`clean` 和 `restore` 都要求显式 `--yes`，恢复前拒绝运行中任务与处理中 PM 请求 |

## Worker 与模型选择（v0.8.1 新增）

- `init` 交互选择支持内置 Codex CLI、Claude Code、Gemini CLI、OpenCode 以及全局/项目 `agent_commands` 中的自定义 CLI；`--agent` / `--model` 可跳过对应提示，非交互式创建必须用 `--model` 指定默认模型。
- 模型来源优先为该 Worker 报告的可用模型，并合并当前项目默认与已使用的模型；无法枚举时保留回退建议和手动输入。Claude Code 使用官方模型别名（sonnet/opus/haiku/fable/default）。
- 选择未安装的内置 Worker 时自动运行固定的官方安装命令；自定义 CLI 不会自动安装；`MUSERQUEST_NO_AUTO_INSTALL=1` 可禁用。

## Worker 隔离（v0.10.0 新增，未发布改动加强）

- 新项目默认 `worker_sandbox: "required"`，对 Worker 与验收命令生效。macOS 对所有 Worker 使用 `sandbox-exec`；Linux 使用 `bubblewrap`（`bwrap`）；Windows 与其他平台必须配置 `worker_sandbox_command` 接入外部容器/VM，无法建立隔离时任务被拒绝。
- macOS 的 `required` 阻止写入当前项目根（worktree 与其私有 Git 目录除外）、其他已注册项目、`MUSERQUEST_HOME`、shell 启动文件、`~/.local/bin` 和 `~/Library/LaunchAgents`，并阻止读取当前项目状态（worktree 与其私有 Git 目录除外）、其他已注册项目、`MUSERQUEST_HOME` 和常见凭据目录。外层隔离启用时是 Codex 的唯一策略：Codex 自身 read-only/workspace-write 沙箱（包括 `--sandbox`/`-s` 的分离与等号形式以及缺省参数）被替换为 `danger-full-access`，app-server 的 `thread/start` 同步；显式 bypass 参数被尊重。OpenCode 直接使用外部隔离。验收可能执行 Worker 改过的测试脚本，必须在同一隔离内运行。
- Linux `bwrap` 以只读根启动，仅工作树、私有 Git 目录与必要的 Worker 状态目录可写，并隐藏 MuserQuest 状态、其他注册项目和常见凭据目录。`worker_sandbox_command` 是 argv 前缀，MuserQuest 在其后追加 Worker 可执行文件与参数；隔离强度由用户的容器/VM 包装器负责。
- 已有的 `"auto"`/`"off"` 项目不会自动升级；macOS 的 `"auto"` 仍只覆盖 Codex/OpenCode。`"off"` 可关闭隔离，`"external"` 明确要求外部命令。该功能不是完整系统沙箱：网络以及上述之外的其他路径读写通常仍开放。

## 导入状态与提交范围校验（未发布）

- `init` 对尚未注册的目录默认隔离已有的 `.muserquest` 到 `.muserquest.imported-<时间>`，不读取其配置、队列、PM 请求或 worktree；`--trust-existing-state` 是显式信任开关。已注册项目重新 `init` 保留本地状态。
- Bridge 会隔离被 Git 跟踪的队列任务与 PM 请求。项目 `.muserquest/config.json` 默认被忽略；其中的 `agent_commands`、`worker_sandbox` 和 `worker_sandbox_command` 只在配置文件未被 Git 跟踪时生效；共享自定义 Worker 使用全局配置。
- 任务结果记录起始提交 `base_commit`；完成时和合并前都从该提交计算改动、范围违规和 diff 摘要，覆盖 Worker 自行提交的改动。`forbidden` 只是 prompt 文本，不参与强制拦截。
- Claude Code 的非交互命令显式使用 `--permission-mode acceptEdits`、`--setting-sources user`、`--strict-mcp-config`；项目级 hooks/MCP 不加载，用户级权限设置仍然生效。
- Bridge 启动/轮询会把失去所有者的 running 记录标记为 `interrupted`（或按取消标记为 `cancelled`），保留 worktree 与日志，不自动重跑；仍由存活 Bridge 或 Worker 持有的任务不会被误回收。

## PM Coordinator（v0.8.0 新增）

项目侧聊不经过 CLI，通过项目内文件协议调用同一套状态机：

- 请求：`.muserquest/pm/requests/<request-id>.json`，支持 `dispatch` / `review` / `merge` / `cancel`；`review` 通过时可加 `merge: true`，继续执行完整合并校验。
- 响应：`pm/responses/<request-id>.json`；状态快照：`pm/status.json`；审查包：`pm/reviews/<task-id>.json`。
- 幂等键是 request id；有效但错误的请求得到 `error`，不完整 JSON 留在收件箱等待重试。
- 请求认证：每个 PM 请求顶层必须带用户提供的项目 PM 令牌 `auth`；`init` 只显示一次令牌，Bridge 只保存 SHA-256 哈希（`MUSERQUEST_HOME/pm-auth/`），处理前删除该字段，归档请求与响应不含令牌；失败请求返回 `error` 且不执行动作。`reviewer` 仍是自述字段。
- 任务字段白名单限制项目侧聊只能设置任务内容，不能伪造状态/审查/令牌。
- 模型目录：`.muserquest/pm/models.json`，由 `muserquest models` 手动刷新；`status.json` 给出默认 Worker/模型和目录生成时间。
- `bridge daemon` 与 `run-once` 都会处理 PM 请求；CLI 与 PM 写入同一事件日志与状态机。详见 `docs/PM_PROTOCOL.md`。

## 仍在后续阶段评估的候选

- `enqueue`、`run-once`：PM Coordinator 已落地并通过自动化测试，但仍保留为脚本、调试与手动恢复入口；当前删除会破坏任务 JSON 协议、自动化测试和没有项目侧聊时的恢复通道。
- `merge`：PM 的 `merge` action 与 CLI 共用审批指纹校验；保留 CLI 供本地排障和人工恢复。
- `cost`：若监控面板后续内嵌完整账本并提供脚本可读输出，可再评估合并；当前保留独立命令。

## 兼容映射

```text
muserquest status <project>          →  muserquest monitor <project> --once
muserquest status <project> --watch  →  muserquest monitor <project>
```

任务与结果 JSON 格式向后兼容。新增 `prompt`、`acceptance_commands`、`timeout_seconds`、`depends_on`、`rework_of`、`rework_round`、`review` 等字段用于审查、返工和依赖调度；`callback_token` 仍只存在于任务/运行记录与本项目私有核验记录，不写入结果 JSON、任务日志或代码仓库。

## 依赖与阻塞策略（v0.8.0）

- 依赖必须达到 `merged` 才能领取下游任务。
- `rejected` 任务若有活动的返工任务，下游保持 `waiting`；返工链上出现 `merged` 即解锁。
- 返工链耗尽且未合并，或依赖进入失败/取消等终态时，下游变成 `blocked`。每次领取任务都会重新检查 blocked 任务的依赖；如果依赖后来出现返工任务、变为等待或已合并，任务自动回到 `queued`；仍阻塞时可取消后重新派工。
