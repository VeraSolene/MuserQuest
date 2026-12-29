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

The installer also creates the top-level workspace directory `~/muserquest` (override with `MUSERQUEST_WORKSPACE`). A fresh or empty directory also gets `projects/`; existing directory contents are never overwritten. At the end it shows the **Muse folder-authorization step**: in Muse open `Settings → File system access → Allowed folders → Add folder` and choose `~/muserquest`. Interactive macOS installs can offer to open Muse immediately; `--yes` and non-interactive installs only print the instructions and never change Muse settings. Set `MUSERQUEST_SKIP_MUSE_AUTH=1` to skip the guide. Authorization is confirmed in Muse's own folder picker so project side chats can read local projects and review materials.

Workers are CLI-only: `codex`, `claude`, `gemini`, `opencode`, or a custom CLI from config `agent_commands`. API-only models cannot run shell commands or edit files themselves, so they are not offered as workers; use DeepSeek/GLM/Kimi/Qwen models through OpenCode instead. If you have the Codex/ChatGPT or Claude desktop app installed, MuserQuest auto-detects its bundled CLI binary — no separate CLI install needed (`muserquest doctor` shows the source: CLI or desktop-bundled). Desktop bundle layouts are not public and may change; if detection misses, install the CLI per the guide (same account/subscription). Never paste passwords or tokens into chat, task files, logs, or repositories.

Selecting an uninstalled built-in CLI during `setup` or project creation automatically installs it through official channels: npm (with Homebrew fallback) for Codex and Gemini, the official install script (npm/Homebrew fallback; official PowerShell script on Windows) for Claude Code, and the official installer or npm for OpenCode. npm installs require Node.js/npm. Auto-install runs only fixed official commands, never installs custom workers, and does not replace the vendor login flow (Codex/Claude/Gemini still require their normal sign-in). Set `MUSERQUEST_NO_AUTO_INSTALL=1` to disable it.

Developers can also build from source (requires Go):

```bash
git clone <repository-url> muserquest
cd muserquest
go build -o muserquest .
```

## Create or import a project

Initialization is purely local (local directory + Git + JSON state); no code-hosting account is needed:

```bash
muserquest init ~/muserquest/projects/MyApp
```

Interactive creation first lists the built-in Workers and configured custom CLIs (marking which are installed and offering automatic installation for missing built-ins), then lists that Worker's available models together with the project's current model and previously used models. You can also type a model name. The choice is stored as the project's default Worker and model. Scripts can specify them directly:

```bash
muserquest init ~/muserquest/projects/MyApp \
  --agent opencode --model opencode/deepseek-v4.1-flash-free
```

Non-interactive creation requires `--model`; re-initializing an existing project without `--model` keeps its existing default. Tasks (including PM `dispatch`) that omit `agent`/`model` use the project defaults; a task that explicitly selects another Worker is not given the project's model automatically.

Existing non-empty directories are imported without overwriting files and are not automatically committed.

## Daily workflow

Tell MuserQuest:

```text
/muserquest I want to build ...
```

Manual task dispatch (an advanced/scripting entry point; normal use is telling MuserQuest what you need):

```bash
muserquest enqueue ~/muserquest/projects/MyApp \
  --title "Fix login button state" \
  --prompt "Only change the login button disabled-state logic and add tests" \
  --agent codex --model gpt-6.2-sol --effort medium \
  --accept "npm test"

muserquest run-once ~/muserquest/projects/MyApp
muserquest monitor ~/muserquest/projects/MyApp
muserquest monitor ~/muserquest/projects/MyApp --once
muserquest models ~/muserquest/projects/MyApp
muserquest cancel ~/muserquest/projects/MyApp <task-id>
muserquest review ~/muserquest/projects/MyApp <task-id> --approve --note "review passed"
muserquest review ~/muserquest/projects/MyApp <task-id> --reject --rework --note "please fix ..."
muserquest merge ~/muserquest/projects/MyApp <task-id>
muserquest cost ~/muserquest/projects/MyApp
```

`monitor` is the unified real-time panel: it shows the queue, running tasks (elapsed time, timeout limit, latest log line, with a "possibly stuck" hint when the log goes quiet), and recent results (acceptance and change summary). It refreshes every 2 seconds by default; Ctrl+C exits. `--once` prints a single snapshot. The old `status` / `status --watch` commands are removed; use `monitor --once` for a one-shot view.

Each task runs on a `muserquest/<task-id>-<name>` branch in an isolated worktree. Results are written to `.muserquest/results/` for review before merge.

Review with `review`: `--approve` records approval bound to a code fingerprint, `--reject` rejects, and `--reject --rework` creates a follow-up task (it inherits the original prompt, allowed/forbidden scope, acceptance commands, worker/model and timeout; at most 3 rounds). `merge` accepts only an `approved` task whose acceptance passed, has no scope violations and whose code still matches the approved fingerprint. `enqueue --depends-on <task-id>` (or `depends_on` in task JSON) makes a downstream task wait for its dependency to merge. If a dependency is rejected but its rework chain is still active, the downstream keeps waiting; a merged rework task unlocks it, while an exhausted chain leaves it `blocked`. Blocked tasks are re-checked on each claim attempt and return to `queued` if a rework task appears or the dependency later becomes active/merged.

### PM Coordinator: project side-chat file protocol

Project initialization creates `.muserquest/pm/`. An authorized project side chat (for example a Muse project chat) does not run commands; it writes JSON to `.muserquest/pm/requests/<request-id>.json` with `dispatch`, `review`, `merge` or `cancel`. An approving `review` may also set `"merge": true`, in which case Bridge runs the full merge checks in the same request. `muserquest bridge daemon` or `run-once` claims and validates each request, writes the reply to `responses/<request-id>.json`, the project snapshot to `status.json` and review materials to `reviews/<task-id>.json`. Requests are idempotent by request id and can set only the allowed task fields; they cannot forge task status, review records or callback tokens. PM request files are local code-execution authority, just like the task queue: never put passwords, tokens or other secrets into requests, prompts or review notes, and do not forward whole review packets or logs. See the [PM Coordinator file protocol](docs/PM_PROTOCOL.md) and the [Muse project chat skill](skills/muserquest/SKILL.md).

Worktree isolation is a collaboration and merge boundary, not a complete desktop sandbox. On macOS, the `worker_sandbox` setting defaults to `auto` and uses `/usr/bin/sandbox-exec` for the verified Codex and OpenCode Workers and their acceptance commands. It blocks writes to the current project root (except the task worktree and its private Git dir), other registered project roots and `MUSERQUEST_HOME`. Acceptance commands can run test scripts modified by the Worker, so they share the same containment. Codex's inner sandbox is disabled to avoid nested sandboxing and relies on the outer containment. Set `worker_sandbox: "off"` to disable it; other Workers/custom CLIs can opt in with `"macos-sandbox-exec"`. This is targeted write containment, not a full desktop sandbox: Linux/Windows default to no equivalent, reads are not restricted, and a shell-capable Worker may still modify other user-accessible paths. Do not run untrusted tasks without external isolation such as a container, VM or separate OS account. The PM `reviewer` field is self-declared, not authentication.

Every project is its own file-isolation boundary: source, the `.muserquest/` queue, running state, results, logs, worktrees and callback verification records live under that project's root directory only. Two projects with identical task ids never share state or context, and `init` never reads templates from the current working directory. Use one directory per project; do not initialize multiple projects inside one MuserQuest project root.

For the Codex worker, MuserQuest prefers the enhanced `codex app-server` transport and streams command, file-change, diff and incremental token updates into the task log. If the enhanced transport fails before a turn starts, it falls back to the configured `codex exec` template. Once a turn has started it is never re-run as a fallback, which avoids duplicate file edits. Set `codex_app_server: false` in the project config to disable enhanced mode.

The OpenCode worker uses its own native ACP interface, `opencode acp` (stdio JSON-RPC). It streams tool requests, in-progress commands, file operations, exit codes, assistant text chunks, context usage and final token usage into the task log. Only a handshake failure before the prompt falls back to the configured `opencode run` template; once the prompt is sent it is never re-run. Cancellation sends `session/cancel` first and then terminates the process group. Set `opencode_acp: false` in the project config to disable it. Each worker keeps its own external protocol; only the task log and monitor presentation are shared. See [native worker monitoring interfaces](docs/WORKER_MONITORING.md).

Optional completion email: run `muserquest callback setup --to <Muse inbox> --smtp-user <your Gmail>` and provide a Gmail app-specific password through the local `MUSERQUEST_SMTP_PASSWORD` environment variable (or edit `~/.muserquest/config.json`, mode 0600, as instructed). Use `muserquest callback test` to check the mail path and `muserquest callback status` to inspect the config. Once configured, when a task reaches a terminal state Bridge emails the Muse inbox from the verified sender with the task id, status and a one-time token. The token is also persisted in the project-private `.muserquest/callbacks/<task-id>.json`. Muse must verify the sender address, task id and token; ignore the message if any of them does not match. The message also includes a token-free `MUSERQUEST ROUTE-SAFE` block that may be forwarded on its own to a project side chat after verification; tasks blocked by dependencies receive a token-free `[MUSERQUEST][ROUTE-SAFE]` routing email. An SMTP failure is only logged and never changes the task result. The SMTP app password is kept local in `~/.muserquest/config.json` (mode 0600); never commit it or paste it into chat.

`cancel` stops a queued or running task (terminates the worker process group, marks the result cancelled, keeps worktree and log). After review, `merge` merges into the default branch (trial merge first; conflicts abort cleanly; `--cleanup` removes the task worktree and branch). `cost` summarizes duration and token usage per task and model (unknown when the worker does not report tokens; never estimated).

The uninstaller never removes the top-level workspace `~/muserquest` or its projects; `--purge` only removes the config directory `~/.muserquest` in addition.

## Documentation

- [Chinese tutorial](docs/TUTORIAL.md)
- [Workflow](docs/WORKFLOW.md)
- [Worker monitoring interfaces](docs/WORKER_MONITORING.md)
- [PM Coordinator file protocol](docs/PM_PROTOCOL.md)
- [Muse project chat skill](skills/muserquest/SKILL.md)

## License

MIT. See [LICENSE](LICENSE).
