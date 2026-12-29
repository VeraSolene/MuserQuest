# Changelog

## 0.10.2 - 2026-12-29
- Codex 沙箱策略明确为“外层替代”：当 MuserQuest 外部隔离启用时，Codex 自身的 read-only/workspace-write 沙箱不再嵌套。`codexExternalSandboxArgs` 会替换 `--sandbox`/`-s` 的分离、等号形式及不同模式，缺少沙箱参数时在 `exec` 子命令后补 `--sandbox danger-full-access`；显式 bypass 参数被尊重。Codex app-server 的 `thread/start` 继续使用 `danger-full-access`，外层 `sandbox-exec`/`bwrap`/外部容器是唯一策略。新增参数转换测试。
- 双语 CLI：新增 `MUSERQUEST_LANG`（`zh` 默认、`en`、`auto` 跟随系统 locale）和全局 `config.json` 的 `language` 设置，环境变量优先。CLI 帮助、错误、状态、提示、生成的邮件/通知和 Worker prompt 都通过统一消息目录输出英文；`init` 在英文模式下选择 `templates/en/` 的英文项目模板，中文模板继续保留。中文原文仍是默认回退和规范键，已有中文 CLI 行为保留。已保存的任务/结果/PM 文件不追溯改写，状态与动作标识保持英文稳定值。
- 英文文档：新增 [docs/TUTORIAL.en.md](docs/TUTORIAL.en.md)、[docs/PM_PROTOCOL.en.md](docs/PM_PROTOCOL.en.md)、[docs/WORKFLOW.en.md](docs/WORKFLOW.en.md)、[docs/WORKER_MONITORING.en.md](docs/WORKER_MONITORING.en.md)、[SECURITY.en.md](SECURITY.en.md) 与 [skills/muserquest/SKILL.en.md](skills/muserquest/SKILL.en.md)，README/教程/PM 协议补充中英文互链；新增 CLI 语言、Codex 外层沙箱策略和英文配置说明。中文文档继续保留并作为完整版本。
- Release 来源证明：`release.yml` 增加 `actions/attest-build-provenance`，在发布前为 `dist/*` 中的二进制、压缩包和校验和文件生成 GitHub artifact attestation（Sigstore 构建来源证明）；需要 `id-token: write` 与 `attestations: write`。文档补充 `gh attestation verify` 核验方式；SHA256 仍只用于下载一致性，Apple/Windows 代码签名仍未启用。
- 状态目录符号链接防护：`.muserquest` 及其 queue/running/results/logs/worktrees/callbacks/sandbox/pm 等子目录在创建和写入前都会检查，遇到符号链接或非目录对象即拒绝；`.muserquest/.gitignore`、项目 `.gitignore`、事件日志、任务日志、沙箱 profile 和回调记录改为拒绝符号链接或非普通文件，不再跟随写入。PM/审查/合并/取消/恢复/模型目录等入口都会处理状态目录错误并中止。
- diff fail-closed：`git status`/`git diff` 失败、输出格式异常、缺少 `base_commit` 或分支时，改动列表、diff 摘要和审查指纹不再回退到只看未提交改动或空结果。任务会标记为 `failed`，review/merge 拒绝；合并前的主工作区检查、已提交范围复核和 `rev-list`/合并提交检查也失败即拒绝。`isGitTracked` 遇到非“未跟踪”的 Git 错误时同样按仓库控制处理（fail closed）。
- PM 请求认证：每个 PM 请求顶层必须带项目 PM 令牌 `auth`。`init` 为新项目生成令牌并只显示一次，Bridge 只在 `MUSERQUEST_HOME/pm-auth/` 保存 SHA-256 哈希；处理前删除 `auth`，归档请求、响应和审查材料都不保留令牌；无效或缺失认证返回 `error` 且不执行动作。新增 `muserquest pm token <project>` 轮换令牌和 `muserquest pm status <project>` 查看配置；已注册项目重新 `init` 不轮换令牌，升级后尚未配置令牌的已有项目需要生成一次。
- 严格 Worker 隔离：新项目默认 `worker_sandbox=required`。macOS 对所有 Worker 及验收命令使用 `sandbox-exec`，并扩展为阻止读取当前项目状态、其他注册项目、`MUSERQUEST_HOME` 和常见凭据目录；Linux 使用 `bubblewrap`（只读根，仅工作树、私有 Git 目录和必要 Worker 状态可写，并隐藏 MuserQuest 状态、其他项目和凭据目录）；Windows 与其他平台必须配置 `worker_sandbox_command` 接入外部容器/VM，否则任务被拒绝。外部命令支持 `{worktree}`、`{project}`、`{gitdir}`、`{muserquest_home}`、`{user_home}` 占位符。已有项目保留 `auto`/`off`，不会自动升级。
- 隔离管理字段：`worker_sandbox`、`worker_sandbox_command` 与 `agent_commands` 一样，仅在项目配置文件未被 Git 跟踪时生效；全局配置支持 `worker_sandbox_command`。`init` 输出当前 Worker 隔离摘要。
- 导入隔离：`init` 对尚未在本机注册的目录默认把已有 `.muserquest` 隔离到 `.muserquest.imported-<时间>`，避免执行仓库带入的配置、任务或 PM 请求；`--trust-existing-state` 才能显式保留。新项目默认忽略 `.muserquest/config.json`；被 Git 跟踪的队列任务和 PM 请求会被隔离，项目配置中的 `agent_commands` / `worker_sandbox` 仅在 `.muserquest/config.json` 未被 Git 跟踪时生效。
- 提交范围校验：任务记录起始提交 `base_commit`；完成时、结果摘要和合并前复核都从该提交计算改动，覆盖 Worker 自行提交的内容。验收失败、取消或超时结果也报告实际改动，任务提示明确要求 Worker 不自行 commit。
- Claude Code 非交互运行显式使用 `--permission-mode acceptEdits`、`--setting-sources user` 和 `--strict-mcp-config`，修复 Worker 可能无法编辑文件的问题，并避免加载仓库自带的 hooks/MCP。
- 中断任务恢复：Bridge 启动和轮询时把失去所有者的 `running` 记录标记为 `interrupted`（已请求取消的标记为 `cancelled`），保留 worktree 与日志，不自动重跑；仍由存活 Bridge 或 Worker 持有的任务不会被误回收。
- macOS Worker 隔离增强：默认阻止读取 `MUSERQUEST_HOME`，并阻止写入 shell 启动文件、`~/.local/bin` 与 LaunchAgents；网络和其他路径读取仍是已披露的限制。
- Worker 探测只保留 CLI：移除 Codex/Claude 桌面端内置二进制探测及相关测试，`doctor` 只报告 CLI 来源。
- 隔离状态管理：新增 `muserquest quarantine list/clean/restore`；清理和恢复都需要显式 `--yes`，恢复前拒绝存在运行中任务或处理中 PM 请求的项目，并把当前状态保留为 `.muserquest.replaced-<时间>`。
- Windows 集成覆盖：新增 cmd.exe Worker 执行、验收、审查、合并和运行中取消测试；CI 同时上传 Linux coverage 工件并输出覆盖率摘要。
- 官网清理：移除邀请码、资讯、教程、旧 Product 等组件与页面，只构建 `/`、`/en/`、`/docs/`、`/en/docs/`；删除旧社区 Pages Functions，旧社区路径继续由 `_redirects` 301 到首页，未知路径和旧 API 返回 404。
- 认证与隔离测试：覆盖令牌生成/不轮换/轮换、缺失和错误认证拒绝、归档与响应脱敏、严格模式默认值和旧项目保留、macOS 读取逃逸、外部包装器以及 Windows `required` 无外部命令拒绝；CI 在 Ubuntu 安装 bubblewrap 运行 Linux 隔离测试。
- 新增导入隔离、被跟踪的配置/任务/PM 请求、Worker 自行提交、合并前范围复核、中断恢复、Claude 参数和沙箱策略的回归测试；README、教程、PM 协议与命令审计同步更新。

## 0.10.1 - 2026-12-28
- 修复验收阶段沙箱缺口：在 macOS `worker_sandbox` 生效时，验收命令现在与 Worker 共享同一份写入隔离，不能再借由 Worker 修改过的测试脚本写入当前项目根、其他已注册项目的 PM 收件箱或 `MUSERQUEST_HOME`。验收仍可在任务 worktree 内写测试输出、使用系统临时目录和读取正常工作区。
- 新增验收逃逸回归测试，并同步 PM 协议、教程、README、英文 README、命令审计、工作流和 Skill 的说明；本机验证依赖仍为同一隔离配置。

## 0.10.0 - 2026-12-28
- macOS Worker 写入隔离：新增项目配置 `worker_sandbox`（默认 `auto`）。在 macOS 上对已验证的 Codex 和 OpenCode 外层启用 `/usr/bin/sandbox-exec`，阻止 Worker 写入当前项目根（当前任务 worktree 与其私有 Git 目录除外）、所有已注册项目目录以及 `MUSERQUEST_HOME`，防止 Worker 直接篡改 PM 收件箱、队列、结果或注册表。`off` 可关闭；其他 Worker/自定义 CLI 可通过 `macos-sandbox-exec` 显式启用。
- Codex 外部沙箱适配：外层启用时自动关闭 Codex 内层 workspace-write 沙箱（使用外部沙箱模式支持的 `danger-full-access` 语义），并在 `codex app-server` 的 `thread/start` 中同步；避免嵌套 seatbelt 导致文件写入和命令执行失败。OpenCode ACP 无需修改。
- 回归测试与真实兼容性验证：新增写入逃逸测试（当前项目根、其他已注册项目、`MUSERQUEST_HOME`、worktree 内符号链接）、Codex 参数转换测试和沙箱配置错误测试；真实 OpenCode ACP、真实 Codex app-server 与 Codex exec 回退均在同一 macOS 机器上跑通简单任务。沙箱不是完整桌面沙箱，读取不受限，Linux/Windows 默认无同等隔离。
- 协议、Skill、教程、README、英文 README、命令审计和工作流文档同步说明 macOS 定向写入隔离、`worker_sandbox` 配置和剩余威胁边界。

## 0.9.0 - 2026-12-28
- PM Coordinator 新增 `cancel`：可取消 `queued` / `blocked` / `running` 任务，复用 CLI 的进程组终止与结果写入逻辑；重复取消返回成功并标记 `already_cancelled`，已有审查结果的任务不会被取消。`review` 通过时可附加 `"merge": true` 和可选 `"cleanup"`，在记录批准后立即执行同一套指纹、验收、范围、分支和试合并检查；合并失败时批准保留并返回 `merge_error`，可用新的 `merge` 请求继续。
- PM `status.json` 增加默认 Worker/模型与模型目录元数据；依赖中的任务会显示 `waiting_rework_task`，被拒绝且仍有活动返工链的原任务显示 `rework_in_progress`，返工链合并后显示 `superseded_by`，终态任务不再保留可能过期的 `dependency_state`。
- 新增 `muserquest models <project> [--json]`：手动探测已安装 Worker 的模型，写入 `.muserquest/pm/models.json`，记录默认值、`installed`、`complete`、`discovery_error` 和各 Worker 的当前/已使用/建议模型。模型目录不会由 Bridge 在轮询周期中自动探测；自定义 CLI 只列出已知模型并提示需手动指定。Skill 文档要求区分 `complete` 与真实账号可用权限，不凭不完整目录编造模型。
- 回调通知加固：任务完成邮件增加不含令牌、prompt、diff 或日志的 `BEGIN/END MUSERQUEST ROUTE-SAFE` 块；依赖阻塞任务会收到主题为 `[MuserQuest][ROUTE-SAFE]` 的纯路由邮件，不写入令牌核验记录。文档与 Skill 说明只转发路由安全块，且邮件通道仍不会直接触发新的 Muse 侧聊回合。
- PM 请求边界：Bridge 只接受普通文件，忽略符号链接和其他非普通对象，不跟随其目标；PM 协议明确 `reviewer` 是自述字段、Worker 不是受信任的 PM 写入者，且当前 worktree 不是 OS 级沙箱。需要强隔离时应使用容器、虚拟机或独立系统账号。
- 测试环境修复：`testEnv` 为进程内测试设置临时 `MUSERQUEST_HOME`，避免 PM 协调器测试把失效路径写入真实用户注册表；已清理此前泄漏到本机注册表的 39 条 `TestPM...` 路径（保留用户已有项目条目）。
- 文档与技能：PM 协议、教程、命令审计、README/英文 README 和 Muse Skill 同步更新 `cancel`、批准后合并、模型目录、依赖状态字段与路由安全通知；版本更新为 0.9.0。

## 0.8.1 - 2026-12-28
- 项目创建流程支持选择 Worker 与项目默认模型：`muserquest init` 在交互模式下列出支持的内置 CLI（Codex CLI、Claude Code、Gemini CLI、OpenCode）及项目/全局配置中的自定义 CLI，并标出已安装状态；选定 Worker 后列出可用模型，优先使用 Worker CLI 实时报告的模型（Codex `debug models`、OpenCode `models`、Gemini `models`），Claude Code 列出官方模型别名，同时合并当前项目模型与用户已使用过的模型，并允许手动输入模型名。`--agent` / `--model` 可跳过对应提示；非交互式创建项目必须提供 `--model`（已有项目配置可沿用）。
- 新增项目级 `default_model` 配置：省略 `agent`/`model` 的任务使用项目默认 Worker 与模型；任务显式使用其他 Worker 时不会被套用该模型。`init` 会保留已有项目的 Worker/模型默认值。
- 选择未安装的内置 Worker 时自动安装 CLI：Codex / Gemini 使用 npm（并支持 Homebrew 回退），Claude Code 使用官方安装脚本（回退 npm/Homebrew，Windows 使用官方 PowerShell 安装脚本），OpenCode 使用官方安装脚本或 npm（Windows 使用 npm）。只执行固定的官方安装命令；自定义 CLI 不会自动安装。设置 `MUSERQUEST_NO_AUTO_INSTALL=1` 可禁用自动安装；自动安装后仍需按各厂商流程登录。
- 修复 `stdinIsTTY` 将 `/dev/null` 误判为交互终端的问题，避免非交互脚本/测试意外进入选择提示；Windows 使用控制台 API 判断交互。
- 全局配置中的 `agent_commands` 现在也作为项目默认自定义 Worker 合并（项目配置可覆盖），自定义 Worker 可在项目创建选择器中显示。
- 安装器下一步提示改为交互式 `muserquest init <project>`，并说明可选择 Worker/模型、未安装的内置 CLI 会自动安装；README、教程、PM 协议、命令审计同步更新。

## 0.8.0 - 2026-12-28
- 新增 `muserquest review <project> <task-id>`：`--approve` 通过审查，`--reject` 拒绝，拒绝时可 `--rework` 自动生成返工任务。明确任务状态机 `queued → running → needs_review → approved/rejected → merged`；仅 `needs_review` / `approved` 可审查，`merge` 只接受 `approved`。
- 审查通过绑定代码指纹（任务分支头 + worktree 改动 + 未跟踪文件内容）；审查后代码变化会让审批失效，必须重新审查。返工任务继承原 prompt、`allowed_paths`、`forbidden`、验收命令、Worker/模型/effort 与超时，`rework_of` 指向直接父任务、`rework_round` 递增，最多 3 轮；原任务保持 `rejected`。
- 依赖调度：`enqueue --depends-on`、任务 JSON 和 PM 派工支持 `depends_on`，校验任务 id、未知依赖与循环依赖；依赖必须 `merged` 才领取下游任务。被拒绝依赖的返工链会保持下游等待，返工链合并后解锁；返工链耗尽或依赖以失败/取消等终态结束时下游标记 `blocked`，每次领取时重新检查依赖，之后出现返工任务或依赖合并会自动回到 `queued`。
- 新增 PM Coordinator 项目级文件协议：项目内 `.muserquest/pm/requests/<request-id>.json` 支持 `dispatch` / `review` / `merge`，由 `bridge daemon` 或 `run-once` 领取校验；响应写入 `responses/`，请求按 request id 幂等归档。`status.json` 提供任务/请求快照，`reviews/<task-id>.json` 提供审查包（含 prompt、验收、diff 摘要、Worker 输出末尾、审查与合并状态，不含回调令牌）；`.muserquest/events.jsonl` 记录状态流转。入队、开始执行、完成、审查、返工、合并和取消都会刷新快照；损坏的排队任务文件会直接记录 `failed` 并生成审查包与状态。
- PM 协议只允许白名单任务字段，不能设置 `status`、`review`、`callback_token` 等运行字段；有效但字段错误的请求整批拒绝并返回 `error` 响应，不完整 JSON 留在收件箱等待重试。CLI 与 PM 共用同一状态机、审查指纹、验收和试合并检查。
- 旧版本项目也会在状态目录补写自忽略的 `.muserquest/.gitignore`（覆盖队列、结果、日志、worktree、邮件核验记录、PM 请求与事件日志），防止升级后本地 prompt、状态或令牌记录被 `git add -A` 误提交。
- 文档与技能：新增 `docs/PM_PROTOCOL.md`（目录、请求格式、幂等、状态机、错误与安全边界）和 `skills/muserquest/SKILL.md`（Muse 项目侧聊操作规则）；README、英文 README、教程、工作流、命令审查和源码发布包同步更新。

## 0.7.2 - 2026-12-28
- 安装流程创建顶层工作目录 `~/muserquest`（可用 `MUSERQUEST_WORKSPACE` 覆盖）；全新/空目录同时创建 `projects/`，已有目录内容绝不被覆盖。网页安装、手动包安装、Windows PowerShell 安装逻辑保持一致。
- 安装末尾新增 Muse 授权目录引导步骤：打印工作目录及 `Muse → Settings → File system access → Allowed folders → Add folder` 操作路径；macOS 交互安装可选择打开 Muse 后完成授权，`--yes`/非交互模式只提示，`MUSERQUEST_SKIP_MUSE_AUTH=1` 可跳过。授权本身由 Muse 的文件夹选择器确认，安装脚本不会修改应用设置。
- 新安装的下一步示例改为 `muserquest init "~/muserquest/projects/MyApp"`；网页安装脚本默认版本同步为 `0.7.2`。

## 0.7.1 - 2026-12-28
- OpenCode Worker 原生实时监控：优先使用 `opencode acp`（Agent Client Protocol v1，stdio JSON-RPC），实时写入工具 `pending/in_progress/completed/failed`、命令与文件操作、退出码/输出摘要、助手文本分片、上下文用量与成本、最终 prompt Token（输入/输出/总量）到任务日志与结果。仅在 `session/prompt` 发出前启动/握手/模型配置失败时才回退原有 `opencode run` 模板；prompt 发出后不重跑。取消先发送原生 `session/cancel`，超时再终止进程组；权限请求默认显式拒绝，不无条件放行。项目配置 `opencode_acp: false` 可关闭。已在 OpenCode v2.6.7 实机跑通 Bridge 任务。
- 架构口径明确：不统一 Codex/OpenCode/Claude 的外部协议，只统一 MuserQuest 内部日志/结果/monitor 展示。Codex 继续使用 `codex app-server`，OpenCode 使用 `opencode acp`。Claude CLI 原生的 `stream-json`（含可选双向 stream-json）接口已调研并记录于 `docs/WORKER_MONITORING.md`，因本机没有 Claude Code CLI 与官方 CLI 登录，暂未实现/实机验证。

## 0.7.0 - 2026-12-28
- `muserquest monitor <project>` 统一实时面板进入主程序：队列/运行中（耗时、超时上限、最近日志行、卡住检测）/最近结果，默认每 2 秒刷新，`--once` 单次快照。旧 `status`（含 `--watch`）已移除，由 `monitor` 替代（`service status` 子命令不受影响）；其余命令经 `docs/COMMAND_AUDIT.md` 审计后，保留 0.6 已有且仍承担唯一职责的入口。
- 项目硬隔离加固：每个项目的队列、运行中状态、结果、日志、worktree 与新增的邮件核验记录都只位于该项目自己的 `.muserquest/`；移除 `init` 从当前工作目录读取模板的回退路径，模板仅来自安装目录或内嵌资源，避免不同项目通过 cwd 相互污染。
- Codex Worker 默认优先 `codex app-server --listen stdio://`：JSON-RPC 流式采集命令开始/结束、文件变更、diff 与累计 token 更新写入任务日志；只有在 turn 开始前的启动/握手/协议失败才回退到配置的 `codex exec` 模板，turn 开始后失败不重跑；兼容取消、超时与进程组终止。项目配置 `codex_app_server: false` 可关闭。
- 完成邮件唤醒：`muserquest callback setup/test/status/verify`。任务进入终态后通过用户自己的 SMTP（Gmail 应用专用密码，STARTTLS）向 Muse 邮箱发送带任务 id、状态、一次性随机令牌（派工时生成）的邮件；令牌另存于项目私有 `.muserquest/callbacks/<task-id>.json`（0600）供 Muse 核对，SMTP 密码只存 `~/.muserquest/config.json`（0600），不进日志、结果或邮件；发送失败只记日志不影响任务结果。新增 `callback verify` 本地核对任务 id 与令牌，核验成功后标记 `used_at` 并拒绝同一令牌再次使用。

## 0.6.0 - 2026-12-28
- `muserquest cancel <project> <task-id>` 安全叫停：排队中任务原子移出队列标记 cancelled；运行中任务终止 Worker 进程组（PID 记录在 running 文件，Unix 进程组信号、Windows taskkill /T，Windows 未实机验证），结果标记 cancelled，worktree 与日志保留供审查；已完成/不存在任务明确报错。
- `muserquest merge <project> <task-id> [--cleanup]` 审查通过后一键合并：仅 needs_review 且验收通过、无范围违规可合并；合并前检查主工作区干净、位于默认分支，并在临时 worktree 试合并，冲突则中止并报告冲突文件、不留半合并状态；`--no-ff` 合并提交含任务 id/标题，结果记录合并提交哈希；`--cleanup` 删除任务 worktree 与分支。
- 成本账本：结果记录模型、effort、开始/结束时间、耗时，并从 Worker 输出解析 token 用量（解析不到记未知，不估算）；`muserquest cost <project>` 按任务与模型汇总数量、总耗时与 token 合计，并注明 token 记录覆盖率。

## 0.5.0 - 2026-12-28
- `muserquest status <project> --watch` 实时状态：每 2 秒清屏刷新（`--interval` 可调），显示队列排队时长、运行中任务已运行时长/超时上限/最近一行日志、最近结果的验收与改动摘要；Ctrl+C 退出。
- 卡住检测：运行中任务日志超过 5 分钟无新输出标记“疑似卡住”（`--stuck-minutes` 可调），超过任务 timeout 标记“已超时”；只提示，不自动杀进程。
- 任务日志改为实时流式落盘，普通 `status` 同步显示运行中任务时长与最近日志行；结果行增加验收通过与否、改动文件数与 diff 摘要。

## 0.4.0 - 2026-12-28
- 纯本地模式：初始化只用本地目录 + Git + JSON 状态，移除 GitHub 集成（init 的 --github 等参数与建仓/绑定逻辑删除，doctor 不再检查 gh）；用户不需要代码托管账号。旧配置中的 github 字段会被忽略。
- Worker 只支持 CLI 型：Codex、Claude、新增 Gemini CLI、OpenCode（可接 DeepSeek/GLM/Kimi/Qwen 等多家模型）。API 型模型不能执行 shell，不作为 Worker 提供。
- 桌面端支持：装了 Codex/ChatGPT 或 Claude 桌面端即可，自动检测桌面端内置 CLI 二进制（PATH 优先，其次桌面端路径），无需再装 CLI；doctor 显示每个 Worker 的来源（CLI / 桌面端内置 / 未安装）。
- setup 交互列出全部 CLI 型 Worker。
- 自定义 CLI Worker 继续支持 config 的 agent_commands 覆盖/新增。

## 0.3.0 - 2026-12-28
- 核心由 Python 重写为 Go，发布为单文件静态二进制：用户只需安装 MuserQuest，不再需要预装 Python 或其他运行时（Windows 尤其受益）。
- 一键安装：按平台提供 darwin-arm64 / darwin-amd64 / windows-amd64 / linux-amd64 安装包；安装脚本不再检查 Python，Git 缺失时给出官方安装引导，PATH 缺失时给出可直接复制的修复命令。
- 行为兼容：CLI 命令与参数、配置目录 `~/.muserquest`、config.json/projects.json、项目 `.muserquest/` 队列与结果 JSON 格式与 0.2.x 一致，旧版用户升级后可继续使用。
- 修复：结果 diff_stat 现在包含未跟踪新文件，不再为空。
- doctor 输出不再显示 Python 版本，改为 MuserQuest 版本。

## 0.2.2 - 2026-12-28
- 项目正式更名为 MuserQuest，官网域名为 Muser.Quest（https://muser.quest）。
- 命令更名为 `muserquest`；环境变量更名为 `MUSERQUEST_HOME`；配置目录更名为 `~/.muserquest`；项目状态目录更名为 `.muserquest/`；任务分支前缀更名为 `muserquest/`。
- 安装脚本会把旧版 `~/.musecode` 中的配置和项目注册表迁移到 `~/.muserquest`（不删除旧目录）。
- 本项目原名 MuseCode Starter，0.2.2 起统一使用 MuserQuest。

## 0.2.1 - 2026-12-27
- 安全修复：任务 id/model/effort/timeout/allowed_paths 严格校验，阻止路径穿越和参数注入。
- allowed_paths 改为 Bridge 强制检查，越界改动标记 scope_violation 且不运行验收命令。
- 导入已有非空目录时不再自动 git add -A 提交，避免把密钥或大文件扫进仓库。
- Bridge 只在有空闲 Worker 时领取任务；领取任务不再覆盖同名 running 任务。
- macOS/Linux 服务文件对路径做转义/引用，含空格路径可正常安装。

## 0.2.0 - 2026-12-27
- 跨平台支持：Windows、Linux、macOS。
- 新增 Windows PowerShell 安装/卸载脚本。
- Bridge 后台服务支持 macOS launchd、Linux systemd user、Windows Task Scheduler。
- 新增完整中文使用教程 `docs/TUTORIAL.md`。
- 新增开源项目文件：LICENSE、CONTRIBUTING、SECURITY、CI。
- doctor 输出操作系统和 Python 版本。

## 0.1.0 - 2026-12-27
- 首个 MuserQuest：Agent 选择、项目初始化、GitHub 绑定、Bridge 任务队列、独立 worktree、模型路由和审查模板。
