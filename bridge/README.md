# MuserQuest Bridge

Bridge 实现位于仓库根目录 `main.go`（Go，仅标准库，编译为单文件二进制，无需 Python 等运行时）。

- `muserquest bridge daemon`：监听已注册项目的 `.muserquest/queue/`
- 原子认领任务，限制并行 Worker 数量
- 为每个任务创建独立 Git 分支和 worktree
- 按任务指定的 Worker、模型和推理档位调用 Codex CLI、Claude Code、Gemini CLI、OpenCode 或自定义 CLI Worker
- 运行验收命令，写入 `.muserquest/results/<task-id>.json` 和日志
- 结果状态为 `needs_review` 后，由 MuserQuest 审查再决定合并
