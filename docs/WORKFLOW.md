# MuserQuest 工作流

> English: [WORKFLOW.en.md](WORKFLOW.en.md)

## 初始化顺序
1. 选择执行 Worker（只支持 CLI 型）：Codex CLI / Claude Code / Gemini CLI / OpenCode / 自定义 CLI；未安装的内置 CLI 通过官方渠道自动安装。
2. 选择项目默认模型：优先使用 Worker 报告的可用模型，同时列出项目当前模型和已使用模型。
3. 检测依赖：Git、所选 Worker（CLI 登录）、MuserQuest Bridge。
4. 指定或创建本地项目目录；非空目录只导入，不覆盖。
5. 导入 MuserQuest，生成 AGENTS.md、报告模板、任务队列和审查规则。

## 项目流程
可行性分析 → 需求分析 → UI/UX 分析 → 开发计划与开发日志 → 任务拆分 → 复杂度评估与模型路由 → Worker 并行执行 → MuserQuest 审查 → 合并与验收 → 发布与复盘。

## 审查与合并
- Worker 结果先进入 `needs_review`；`review --approve` 记录审查决定并绑定代码指纹，`review --reject` 拒绝。
- 拒绝时可加 `--rework` 自动生成返工任务（最多 3 轮，继承范围与验收命令）；原任务保持 `rejected`。
- 只有 `approved`、验收通过、无范围违规且审批后代码未变化的任务才能 `merge`；合并冲突不会留下半合并状态。
- 依赖任务必须先合并；被拒绝依赖的返工链合并后也会解锁下游。返工链失败则下游进入 `blocked`；每次领取会重新检查依赖，返工链恢复或合并后自动回到队列，也可取消后重新派工。
- 项目侧聊可通过 `.muserquest/pm/requests/` 的 `dispatch` / `review` / `merge` / `cancel` 请求执行同一套流程；每个请求必须带用户提供的项目 PM 令牌 `auth`，见 `docs/PM_PROTOCOL.md`。

## 模型路由（Codex 默认档位；其他 Worker 按定位选择）
- CLI 型强模型（Codex/Claude/Gemini）：复杂、跨文件、高风险任务。
- OpenCode 接入的国产模型（DeepSeek/GLM/Kimi/Qwen）：范围清晰、批量、低成本任务。
- Luna High：文案、格式化、批量改名、规则明确的重复任务。
- Terra Medium：截图/UI 检查、文档整理、轻量视觉任务。
- Sol Medium：默认开发档，常规功能、单模块修改、普通 Bug、单元测试。
- Sol High：跨文件调用链、普通重构、范围已定位的疑难问题。
- Astra Medium：跨客户端/服务端、授权、数据库、并发时序、复杂识别链路，或 Sol 已失败一次。
- Astra High：高风险、高不确定性、线上事故、数据一致性、安全问题，或低档位连续失败。
- xhigh/max/Persistent：只用于架构攻坚，不进入日常开发。

升级规则：失败两次才升一档；每个任务有超时、验收命令和预算，超限回 MuserQuest 重新评估。

## 并行规则
只有互不依赖、文件范围不重叠的任务才并行。默认最多 2 个 Worker。每个任务独立分支和 worktree，审查通过后才合并 main。新项目默认 `worker_sandbox=required`：macOS 对所有 Worker 与验收命令使用 `sandbox-exec`，Linux 使用 `bubblewrap`，Windows 与其他平台必须配置 `worker_sandbox_command` 接入容器/VM，否则任务被拒绝。已有项目不会自动升级；这不是完整系统沙箱，网络通常仍可用。
