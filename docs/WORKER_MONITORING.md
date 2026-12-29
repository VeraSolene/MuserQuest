# Worker 原生实时监控接口

> English: [WORKER_MONITORING.en.md](WORKER_MONITORING.en.md)

原则：**不统一不同 Worker 的外部协议，只统一 MuserQuest 内部写入任务日志、结果 JSON 与 `monitor` 展示的活动信息。**

代码中每个 Worker 保持独立适配文件，不使用一个跨厂商的“万能协议”：

| Worker | 原生接口 | 适配代码 | 当前状态 |
|---|---|---|---|
| Codex CLI | `codex app-server --listen stdio://` | `codex_appserver.go` | 已接入；支持实时工具/命令/文件变更、diff、增量 token；turn 开始后才失败不回退 |
| OpenCode CLI | `opencode acp`（Agent Client Protocol，stdio JSON-RPC） | `opencode_acp.go` | 已接入并在本机 OpenCode v2.6.7 实测；会话开始前失败回退到 `opencode run` |
| Claude Code | Claude Code 自己的 `stream-json` 接口（候选） | 尚未实现 | 本机无 Claude Code 和官方 CLI 登录，未实机测试 |

## OpenCode ACP

启动命令：

```text
opencode acp
```

OpenCode 启动一个私有 OpenCode Server，并通过 stdin/stdout 交换换行分隔的 JSON-RPC 2.0 消息（ACP 协议版本 1），不开放网络端口。实测流程：

```text
initialize
session/new                    → sessionId + configOptions
session/set_config_option      → 设置任务指定的 model
session/prompt                 → 任务提示
  ← session/update ...         → 持续事件
  ← session/prompt result      → stopReason + usage
```

MuserQuest 当前处理的事件：

- `tool_call` / `tool_call_update`：工具 `pending`、`in_progress`、`completed`、`failed`；
- `rawInput` 中的 `command`、`path`、`content`：显示正在运行的命令与文件操作；
- `content`、`rawOutput.metadata.exit`：命令输出与退出码；
- `agent_message_chunk`：累积最终回复；
- `usage_update`：上下文 used/size 与累计成本；
- 最终 `session/prompt` 响应的 `usage`：写入结果的输入/输出/总 Token 字段；
- `agent_thought_chunk`：不写入用户可见活动日志。

实测 v2.6.7 中，`session/update` 会在长命令仍执行时到达 `in_progress`；命令的完整 stdout 在工具完成时随 `content` 返回，不是逐行流式输出。Token 的 final usage 在 prompt 接近结束时返回，实时粒度不如 Codex `app-server` 的增量累计值。

取消：MuserQuest 的取消标志触发后，桥接层先发送 `session/cancel`，等待短暂的 `cancelled` 收尾，再终止整个进程组。权限请求默认选择 `reject_once`/`reject_always` 或 cancelled，并不无条件放行；客户端能力保持最小。

仅在 `session/prompt` 发出前失败才回退到原有 `agent_commands` 模板（默认 `opencode run --model {model} {prompt}`）。一旦 prompt 已发出，不再重跑以免重复修改。项目配置：

```json
{
  "opencode_acp": false
}
```

可关闭 ACP 增强模式。

## Claude Code（尚未实机测试）

目前本机检查情况：

- `/Applications/Claude.app` 是 Claude 桌面应用，未提供可用 `claude` CLI；
- PATH、`~/.local/bin`、npm 全局目录中未发现 `claude` 命令；
- 历史记录确认这台 Mac 当时只有 Claude 应用 Free 登录，没有 Claude Code 授权。

依据 Anthropic 当前官方文档，Claude Code 自己提供的非交互流式接口是：

```bash
claude -p "<prompt>" --output-format stream-json --verbose --include-partial-messages
```

它输出逐行 JSON；文档说明流中会出现 `system/init`、流式事件、带 `tool_use` / `tool_result` 的 assistant/user 消息，以及最终 `result`（包含结果、成本与会话元数据）。另有双向模式：

```bash
claude -p --input-format stream-json --output-format stream-json --verbose
```

这与 Codex 的 `app-server`、OpenCode 的 `acp` 是不同协议，MuserQuest 后续应单独实现 Claude 适配，不应将 Claude 的流伪装成 ACP。获得官方 Claude Code 及登录授权后，建议先做一个最小任务并抓取真实 JSON 事件，再实现 `claude_stream.go`：解析助手文本分片、工具调用/结果、`result` 的 usage 与 is_error，并在 prompt 已发送后禁止 exec 重跑。

参考：

- [OpenCode ACP 官方文档](https://opencode.ai/docs/cli/acp/)
- [Claude Code 编程式运行与 stream-json 官方文档](https://code.claude.com/docs/en/headless)
- [Claude Code CLI reference](https://code.claude.com/docs/en/cli-reference)
