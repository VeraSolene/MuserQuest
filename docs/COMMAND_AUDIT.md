# 命令审查（v0.7 第一阶段）

审查原则：替代功能就绪后才移除旧入口。本阶段只移除已被 `monitor`
替代的 `status`，其余命令逐个评估后保留或标注待移除，不擅自删除。

| 命令 | 用途 | 结论 | 理由 |
|---|---|---|---|
| `setup` | 选择默认 Worker、并行上限，写全局配置 | 保留 | 首次引导入口；与 doctor 的检查职责不同（setup 写、doctor 只读） |
| `doctor` | 环境与 Worker 来源检查（CLI/桌面端内置） | 保留 | 安装后自检与排障第一入口，教程/安装脚本多处引用 |
| `init` | 指定/创建本地项目目录并导入 | 保留 | 项目硬隔离的起点，注册项目供 Bridge 监听 |
| `enqueue` | 添加任务到队列（含生成回调令牌） | 保留 | 派工唯一入口，任务 JSON 协议的写端 |
| `run-once` | 前台执行队列中一个任务 | 保留 | 无后台服务时的手动执行与调试入口；与 bridge daemon 互补 |
| `bridge daemon` | 持续监听已注册项目并行执行 | 保留（必需） | 三平台后台服务（launchd/systemd/Task Scheduler）直接引用此命令，删除会破坏已安装服务 |
| `service install/uninstall/status` | Bridge 后台服务管理 | 保留 | 跨平台服务安装唯一入口；`service status` 是子命令，与已移除的顶层 `status` 无关 |
| `status`（含 `--watch`） | 查看队列/运行/结果 | **已移除（v0.7）** | 被 `monitor` 完全替代：默认实时面板，`monitor --once` 覆盖一次性查看 |
| `monitor` | 统一实时面板（队列/运行/结果、卡住检测） | 新增（v0.7） | 替代 status；只读，不写项目文件 |
| `cancel` | 叫停排队/运行中任务 | 保留 | 干预能力，无替代入口 |
| `merge` | 审查通过后一键合并 | 保留 | 合并安全检查（试合并/冲突中止）无替代入口 |
| `cost` | 成本账本汇总 | 保留 | token/耗时可见性；未来可考虑并入 monitor 面板，届时再评估移除 |
| `callback setup/test/status` | 任务完成邮件唤醒配置与测试 | 新增（v0.7） | 即时唤醒 MuserQuest 审查；未配置时完全跳过 |

## 待移除候选（本阶段不删）

- `cost`：若后续 monitor 面板内嵌成本汇总，可评估合并；当前独立命令更适合脚本读取，保留。
- `run-once`：若后续 Coordinator 接管调度，可评估降级为调试命令；当前是无服务用户的主执行路径，保留。

## 兼容说明

- 旧脚本中的 `muserquest status <project>` 改为 `muserquest monitor <project> --once`；
  `status --watch` 改为 `monitor <project>`。
- 任务/结果 JSON 格式向后兼容；新字段 `callback_token` 只存在于任务记录，不进结果。
