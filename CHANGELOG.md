# Changelog

## 0.7.1 - 2026-12-28
- Coordinator 状态机显式化：`queued → running → needs_review → approved/rejected → merged`，及 failed/cancelled/acceptance_failed/scope_violation/blocked 终态，非法流转拒绝。新增 `muserquest review <project> <task-id> --approve|--reject --note "..."` 记录审查结论、审查者、时间与被审代码指纹（分支提交 + worktree diff 哈希）；`merge` 必须 approved 且指纹一致，代码变更后审批失效需重审。旧 needs_review 任务无审批记录时 merge 拒绝并提示先 review（行为变更：merge 前必须先 review --approve）。
- 自动返工：`review --reject --rework` 自动生成返工任务入队（携带原任务、审查意见、allowed_paths），`rework_of` 关联可追溯，轮次上限 3，超限停止并明确报告。
- 依赖调度：`enqueue --depends-on <task-id>`（可多个），Bridge 只领取依赖已 merged 的任务（approved 代码未进默认分支，下游会基于旧代码）；依赖失败/取消时下游标记 blocked 并在 monitor 显示；循环依赖入队拒绝。
- Coordinator 事件日志：`.muserquest/events.jsonl` 追加记录状态流转（不含令牌/密码），`muserquest events <project>` 查看，monitor 显示最近事件。review/rework/blocked 事件复用邮件回调通知（未配置跳过）。

## 0.7.0 - 2026-12-28
- `muserquest monitor <project>` 统一实时面板进主仓库：队列/运行中（耗时、超时上限、最近日志行、卡住检测）/最近结果，每 2 秒刷新，Ctrl+C 退出；`--once` 单次快照。旧 `status` 命令（含 `--watch`）移除，由 monitor 完全替代。
- Bridge 邮件即时唤醒：`muserquest callback setup/test/status` 配置后，任务进入终态即从已验证发件地址经 SMTP（STARTTLS）发邮件到 Muse 邮箱，主题 `[MuserQuest] <task-id> <status>`，正文带派工时生成的一次性令牌、项目路径与结果摘要。SMTP 应用专用密码只存本机 config.json（0600），不进日志/结果/邮件；未配置完全跳过，发送失败只记日志不影响结果。
- Codex Worker 优先 app-server 增强模式（`codex app-server --listen stdio://` JSON-RPC）：增量 token 与 diff 事件实时写入日志；启动/协议失败（turn 开始前）自动回退普通 exec 并在日志注明，增强模式失败不导致任务失败。项目配置 `codex_app_server: false` 可关闭。
- 项目硬隔离核查：队列/running/结果/日志/worktree 全部在项目 `.muserquest/` 内，同名任务 id 跨项目不串扰；修复模板查找读取当前目录 `templates/` 的串扰点（只用安装目录与内嵌模板）。
- 命令审查结论见 `docs/COMMAND_AUDIT.md`：本阶段仅移除 status，其余命令保留（bridge daemon 被三平台服务引用，必需保留）。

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
