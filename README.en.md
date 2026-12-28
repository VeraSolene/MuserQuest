# MuserQuest

Website: [Muser.Quest](https://muser.quest) · [中文 README](README.md)

MuserQuest is a cross-platform agent project-manager workflow. You talk to MuserQuest; it handles feasibility, requirements, UI/UX, planning, task decomposition, model routing, and review. CLI workers you choose (Codex / Claude / Gemini / OpenCode; desktop-bundled Codex/Claude binaries are auto-detected) execute tasks in isolated Git worktrees.

## Highlights

- **Single entry point**: no need to re-explain context to every worker agent.
- **Analysis before development**: feasibility → requirements → UI/UX → plan → dispatch → review.
- **Model routing**: routine work starts on lower-cost tiers and escalates only after failure or when risk is high.
- **Safe isolation**: task branches, separate worktrees, enforced allowed paths, acceptance commands, structured results and logs.
- **Cross-platform**: Windows, Linux, and macOS.
- **Local by default**: local JSON + Git only; no code-hosting account needed.
- **Bring your own worker**: Codex / Claude / Gemini / OpenCode CLIs (desktop app installs count), or a custom CLI. DeepSeek/GLM/Kimi/Qwen models are reachable through OpenCode.

## Install

One command. MuserQuest is a single static binary — **no Go, Python, or other runtime required**. The installer detects your platform, downloads the matching binary, and verifies its SHA256:

macOS / Linux:

```bash
curl -fsSL https://muser.quest/install.sh | sh
```

Windows PowerShell:

```powershell
irm https://muser.quest/install.ps1 | iex
```

Pick a worker agent and enable the background Bridge:

```bash
# macOS / Linux
curl -fsSL https://muser.quest/install.sh | sh -s -- --agent codex --daemon
```

```powershell
# Windows (iex takes no parameters; use environment variables)
$env:MUSERQUEST_AGENT = "codex"; $env:MUSERQUEST_DAEMON = "1"
irm https://muser.quest/install.ps1 | iex
```

Git is the only required external dependency; the installer and `muserquest doctor` point you to the official Git download if it is missing, and print a copy-paste PATH fix if `~/.local/bin` is not on your PATH.

Workers are CLI-only: `codex`, `claude`, `gemini`, `opencode`, or a custom CLI from config `agent_commands`. API-only models cannot run shell commands or edit files themselves, so they are not offered as workers; use DeepSeek/GLM/Kimi/Qwen models through OpenCode instead. If you have the Codex/ChatGPT or Claude desktop app installed, MuserQuest auto-detects its bundled CLI binary — no separate CLI install needed (`muserquest doctor` shows the source: CLI or desktop-bundled). Desktop bundle layouts are not public and may change; if detection misses, install the CLI per the guide (same account/subscription). Never paste passwords or tokens into chat, task files, logs, or repositories.

Developers can also build from source (requires Go):

```bash
git clone <repository-url> muserquest
cd muserquest
go build -o muserquest .
```

## Create or import a project

Initialization is purely local (local directory + Git + JSON state); no code-hosting account is needed:

```bash
muserquest init ~/Projects/MyApp --agent codex
```

Existing non-empty directories are imported without overwriting files and are not automatically committed.

## Daily workflow

Tell MuserQuest:

```text
/muserquest I want to build ...
```

Manual task dispatch:

```bash
muserquest enqueue ~/Projects/MyApp \
  --title "Fix login button state" \
  --prompt "Only change the login button disabled-state logic and add tests" \
  --agent codex --model gpt-6.2-sol --effort medium \
  --accept "npm test"

muserquest run-once ~/Projects/MyApp
muserquest monitor ~/Projects/MyApp
muserquest monitor ~/Projects/MyApp --once
muserquest cancel ~/Projects/MyApp <task-id>
muserquest review ~/Projects/MyApp <task-id> --approve --note "review note"
muserquest merge ~/Projects/MyApp <task-id>
muserquest cost ~/Projects/MyApp
```

`monitor` is the unified live panel: queue, running tasks (elapsed time, timeout limit, latest log line, with a "possibly stuck" hint when the log goes quiet), and recent results (acceptance and change summary), refreshing every 2 seconds; Ctrl+C exits. `--once` prints a single snapshot (replaces the old `status`).

Codex workers prefer the app-server enhanced mode (incremental token/diff events streamed to the log) and automatically fall back to plain exec on startup/protocol failure; set `codex_app_server: false` in the project config to disable.

Optional email wake-up: after `muserquest callback setup`, the bridge emails your Muse mailbox from your verified sender address when a task finishes, carrying a one-time token so MuserQuest reviews immediately. Unconfigured means skipped; send failures only log and never change results. The SMTP app password stays in local `~/.muserquest/config.json` (mode 0600) — never paste it into chat.

Each task runs on a `muserquest/<task-id>-<name>` branch in an isolated worktree. Results are written to `.muserquest/results/` for review before merge.

Task state machine: `queued -> running -> needs_review -> approved/rejected -> merged`; illegal transitions are refused. `review --approve` records the decision plus a fingerprint of the reviewed code — any later code change invalidates the approval. `review --reject --rework` auto-queues a rework task (original task + review note, max 3 rounds). `enqueue --depends-on <task-id>` declares dependencies, claimed only after dependencies are `merged` (approved code is not on the base branch yet); a failed/cancelled dependency marks downstream tasks `blocked` in monitor, and dependency cycles are refused at enqueue. Transitions append to `.muserquest/events.jsonl`; see `muserquest events <project>`.

`cancel` stops a queued or running task (terminates the worker process group, marks the result cancelled, keeps worktree and log). After review, `merge` merges into the default branch (trial merge first; conflicts abort cleanly; `--cleanup` removes the task worktree and branch). `cost` summarizes duration and token usage per task and model (unknown when the worker does not report tokens; never estimated).

## Documentation

- [Chinese tutorial](docs/TUTORIAL.md)
- [Workflow](docs/WORKFLOW.md)

## License

MIT. See [LICENSE](LICENSE).
