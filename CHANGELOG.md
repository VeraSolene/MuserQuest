# Changelog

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
