# Native Worker Monitoring Interfaces (English)

Chinese original: [WORKER_MONITORING.md](WORKER_MONITORING.md).

Principle: **do not unify the external protocols of different Workers; only unify the activity information MuserQuest writes to task logs, result JSON and the `monitor` view.**

Each Worker keeps an independent adapter; there is no cross-vendor universal protocol:

| Worker | Native interface | Adapter | Current status |
|---|---|---|---|
| Codex CLI | `codex app-server --listen stdio://` | `codex_appserver.go` | Integrated; supports live tool/command/file changes, diffs and incremental tokens; failures after a turn starts do not trigger a fallback |
| OpenCode CLI | `opencode acp` (Agent Client Protocol, stdio JSON-RPC) | `opencode_acp.go` | Integrated and tested with local OpenCode v2.6.7; failures before a session starts fall back to `opencode run` |
| Claude Code | Claude Code's own `stream-json` interface (candidate) | Not implemented | No local Claude Code CLI/login; not tested on this machine |

## OpenCode ACP

Start command:

```text
opencode acp
```

OpenCode starts a private OpenCode Server and exchanges newline-delimited JSON-RPC 2.0 messages over stdin/stdout (ACP protocol version 1), without opening a network port. Observed flow:

```text
initialize
session/new                    → sessionId + configOptions
session/set_config_option      → set the model selected by the task
session/prompt                 → task prompt
  ← session/update ...         → continuous events
  ← session/prompt result      → stopReason + usage
```

Events currently handled by MuserQuest:

- `tool_call` / `tool_call_update`: tool status `pending`, `in_progress`, `completed`, `failed`;
- `command`, `path`, `content` in `rawInput`: show the running command and file operations;
- `content`, `rawOutput.metadata.exit`: command output and exit code;
- `agent_message_chunk`: accumulate the final response;
- `usage_update`: context used/size and cumulative cost;
- final `session/prompt` response `usage`: input/output/total token fields written to the result;
- `agent_thought_chunk`: not written to user-visible activity logs.

In the tested v2.6.7, `session/update` reaches `in_progress` while a long command is still running; the complete command stdout returns with `content` when the tool completes rather than streaming line by line. Final token usage arrives near the end of the prompt, with less real-time granularity than Codex app-server's incremental totals.

Cancellation: when MuserQuest's cancel flag fires, the bridge sends `session/cancel`, waits briefly for a `cancelled` shutdown, then terminates the whole process group. Permission requests default to `reject_once`/`reject_always` or cancelled, never unconditional approval; client capabilities stay minimal.

Fallback to the existing `agent_commands` template (default `opencode run --model {model} {prompt}`) happens only when `session/prompt` fails before it is sent. Once the prompt has been sent, the task is not rerun to avoid duplicate changes. Project config:

```json
{
  "opencode_acp": false
}
```

disables ACP enhanced mode.

## Claude Code (not yet tested on this machine)

Local inspection at the time of writing:

- `/Applications/Claude.app` is the Claude desktop application, not a usable `claude` CLI;
- `claude` was not found on PATH, in `~/.local/bin` or in the npm global directory;
- history showed only a Claude app Free login on this Mac, with no Claude Code authorization.

According to Anthropic's current official documentation, Claude Code's non-interactive streaming interface is:

```bash
claude -p "<prompt>" --output-format stream-json --verbose --include-partial-messages
```

It emits line-delimited JSON; the stream includes `system/init`, streaming events, assistant/user messages with `tool_use`/`tool_result`, and a final `result` with result text, cost and session metadata. There is also a bidirectional mode:

```bash
claude -p --input-format stream-json --output-format stream-json --verbose
```

This is a different protocol from Codex `app-server` and OpenCode `acp`; a future Claude adapter should be implemented separately and should not pretend Claude's stream is ACP. After obtaining official Claude Code and login authorization, run a minimal task and capture real JSON events first, then implement `claude_stream.go`: parse assistant text chunks, tool calls/results, `result` usage and `is_error`, and forbid exec reruns after the prompt has been sent.

Reference:

- [OpenCode ACP official documentation](https://opencode.ai/docs/cli/acp/)
