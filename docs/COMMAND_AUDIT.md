# 命令审查（v0.7.0）

审查原则来自已确认的实施顺序：**替代功能先就绪并验证，再移除旧入口**。
本阶段只移除已被 `monitor` 完全替代的 `status`；其余命令按职责和现有调用方审计，
没有替代入口或仍被安装器/后台服务/任务协议依赖的，不直接删除。

| 命令 | 当前职责 | 结论 | 理由 |
|---|---|---|---|
| `setup` | 首次选择默认 Worker、并行数并写全局配置 | 保留 | 安装引导和重新选择 Worker 的写入口；`doctor` 只读，不能替代 |
| `doctor` | 检查 Git、Worker 来源、版本与安装状态 | 保留 | 安装后自检与排障入口，安装脚本和教程引用 |
| `init` | 创建/导入本地项目并注册 | 保留 | 每个项目独立目录/状态的起点；Muse/Bridge 无法替用户安全选择项目目录 |
| `enqueue` | 校验并写入任务 JSON、生成一次性邮件令牌 | 保留（高级/脚本入口） | Manager 协议落地前的派工写端；0.6 任务 JSON 协议与测试依赖 |
| `run-once` | 前台执行队列中一个任务 | 保留（调试/无服务执行） | 未安装后台服务时的手动执行路径，也用于验证取消和 app-server 行为 |
| `bridge daemon` | 持续监听已注册项目、并行执行任务 | 保留（必需） | macOS launchd、Linux systemd、Windows Task Scheduler 的服务定义直接引用 |
| `service install/uninstall/status` | 管理三平台后台服务 | 保留（必需） | 自动后台运行与自启动的唯一入口；`service status` 是子命令，不是已移除的顶层 `status` |
| `monitor` | 队列/运行/结果统一实时面板 | 新增/保留 | 替代 `status`；默认实时刷新，`--once` 覆盖一次性状态查看 |
| `status`（含 `--watch`） | 旧状态查看 | **已移除** | 功能已由 `monitor` / `monitor --once` 完整替代，相关解析和旧 `statusOptions` 已删除 |
| `cancel` | 叫停排队中或运行中的任务，终止进程组 | 保留 | 唯一的确定性急救控制；monitor 目前只读，尚无交互式取消替代 |
| `merge` | 审查后合并到默认分支，试合并查冲突 | 保留 | 审查闭环的执行端；自动合并的 Coordinator/审批协议尚未在本阶段落地 |
| `cost` | 按任务/模型汇总耗时与 token | 保留 | 成本可见性；实时监控面板已显示任务活动，但独立账本尚未被替代 |
| `callback setup/test/status/verify` | 配置/测试邮件唤醒，核对一次性令牌 | 新增 | 用户要求的 Worker 完成即时唤醒通道；`verify` 用于核对发件后的任务 id 与令牌 |

## 仍在后续阶段评估的候选

- `enqueue`、`run-once`：等 Manager 文件协议/Coordinator 落地并由真实闭环验证后，可降级为内部调试命令；当前删除会破坏 0.6 的任务协议、自动化测试和手动恢复通道。
- `merge`：等 Muse 批准与审批指纹校验的自动合并路径就绪后，可评估移除人工入口；当前删除会让审查后的成果无法合并。
- `cost`：若监控面板后续内嵌完整账本并提供脚本可读输出，可再评估合并；当前保留独立命令。

## 兼容映射

```text
muserquest status <project>          →  muserquest monitor <project> --once
muserquest status <project> --watch  →  muserquest monitor <project>
```

任务与结果 JSON 格式向后兼容。新增 `callback_token` 仅存在于任务/运行记录与本项目私有核验记录，不写入结果 JSON、任务日志或代码仓库。
