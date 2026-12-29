# MuserQuest Tutorial (English)

> This is the English guide. The Chinese tutorial remains available at [TUTORIAL.md](TUTORIAL.md). The CLI is bilingual: Chinese is the default, English can be enabled with `MUSERQUEST_LANG=en` (see [CLI language](#cli-language)).

## 1. What MuserQuest does

MuserQuest is a local-first project-management workflow for coding agents. One project side chat or the local CLI manages the project; Worker CLIs write code in isolated Git worktrees. Every task has explicit scope, acceptance commands, logs, a review record and a merge gate.

```text
project side chat / CLI
        |
        v
  MuserQuest Bridge ---> Worker CLI (Codex, Claude Code, Gemini CLI, OpenCode)
        |                         |
        |                         v
        |                 task worktree + branch
        v
 acceptance -> review -> merge (only reviewed code reaches the default branch)
```

Everything is local JSON and Git. MuserQuest does not require a code-hosting account and does not store model API keys in its configuration, logs or results.

## 2. Platforms and requirements

| Platform | Install | Bridge background service |
|---|---|---|
| macOS | `curl -fsSL https://muser.quest/install.sh \| sh` | launchd |
| Linux | `curl -fsSL https://muser.quest/install.sh \| sh` | systemd user service |
| Windows | `irm https://muser.quest/install.ps1 \| iex` | Task Scheduler |

Requirements:

- Git (required; worktrees depend on it).
- A supported Worker CLI if you want to execute tasks: `codex`, `claude`, `gemini` or `opencode`, plus the Worker's own official login.

`muserquest doctor` checks Git, the selected Worker and the installation environment.

## 3. Installation and release verification

macOS / Linux:

```bash
curl -fsSL https://muser.quest/install.sh | sh
```

Windows PowerShell:

```powershell
irm https://muser.quest/install.ps1 | iex
```

The installers select the platform binary, verify its SHA256 against the published checksum file, and install MuserQuest. The installer creates the workspace (`~/muserquest` by default; override with `MUSERQUEST_WORKSPACE`) and, when interactive, offers to open Muse so you can authorize only that workspace.

Starting with v0.10.2, release assets carry GitHub artifact attestations (Sigstore build provenance). To verify a downloaded binary or archive with GitHub CLI:

```bash
gh attestation verify <file> --repo VeraSolene/MuserQuest
```

The SHA256 checksums and binaries come from the same release workflow; SHA256 verifies download consistency and does not replace provenance. Apple Developer ID notarization and Windows code signing are not enabled.

## 4. CLI language

The existing Chinese CLI remains the default. English is opt-in:

```bash
MUSERQUEST_LANG=en muserquest doctor
```

Supported values:

- `zh` (default): Chinese messages, help and generated text.
- `en`: English messages, help and generated text.
- `auto`: follow `LC_ALL`, `LC_MESSAGES` or `LANG` (`en*` selects English; otherwise Chinese).

The environment variable takes precedence over the global config. A persistent choice can be stored in `~/.muserquest/config.json`:

```json
{
  "language": "en"
}
```

The same file accepts `"language": "auto"`. The CLI language affects new CLI output, prompts, generated messages and project templates selected by `init`. Existing task/result/PM files are not rewritten retroactively; status/action identifiers such as `queued`, `needs_review`, `dispatch` and `review` remain stable.

Background Bridge services do not inherit the current shell's environment variables; set `"language": "en"` in the global config if the service itself should use English.

English documentation:

- [English tutorial](TUTORIAL.en.md) (this file)
- [English PM Coordinator protocol](PM_PROTOCOL.en.md)
- [English security policy](../SECURITY.en.md)
- [Chinese tutorial](TUTORIAL.md) · [Chinese protocol](PM_PROTOCOL.md)

## 5. Setup and doctor

Choose a default Worker and check dependencies:

```bash
muserquest setup
muserquest doctor
```

`setup` saves the default Worker and maximum parallel Worker count in the global config. It does not create a project. Use `muserquest setup --agent <name>` to skip the Worker prompt and `--max-workers N` to limit concurrency.

## 6. Create or import a project

Interactive creation:

```bash
muserquest init ~/muserquest/projects/MyApp
```

Non-interactive creation:

```bash
muserquest init ~/muserquest/projects/MyApp \
  --agent opencode \
  --model opencode/deepseek-v4.1-flash-free
```

Options include `--name`, `--base-branch`, `--no-git` and `--trust-existing-state`. If the directory is not registered and already contains `.muserquest`, the old state is quarantined to `.muserquest.imported-<time>` by default. `--trust-existing-state` must be explicit. Tracked `.muserquest` queue tasks and PM requests are still quarantined when executed or processed.

Initialization creates `.muserquest/` local state, project templates, a local Git repository and (for a new project) an initial commit containing only MuserQuest-generated files. It also generates a PM request token shown only once:

- Give the token to the project side chat; it is required as the top-level `auth` field in every PM request.
- Bridge stores only the token hash in `~/.muserquest/pm-auth/`.
- Lost token: `muserquest pm token <project>` rotates it and prints the new token once.
- Check configuration: `muserquest pm status <project>`.
- Existing projects without a token must generate one with `pm token` or re-run `init` before PM requests can succeed.

New projects default to strict Worker isolation (`worker_sandbox=required`):

- macOS: all Workers and acceptance commands run under `sandbox-exec`.
- Linux: `bubblewrap` (`bwrap`) with a read-only root and writable worktree/private Git/Worker state directories.
- Windows and other platforms: `worker_sandbox_command` must wrap the Worker in an external container or VM; otherwise tasks are refused.

Existing projects keep their previous `auto`/`off` setting and are not upgraded automatically. Set `"worker_sandbox": "required"` in the untracked project config (or the global config) to opt in.

## 7. Workers and models

| Worker | CLI | Notes |
|---|---|---|
| Codex CLI | `codex` | OpenAI coding CLI |
| Claude Code | `claude` | Claude Code, non-interactive `acceptEdits` mode |
| Gemini CLI | `gemini` | Google Gemini CLI headless mode |
| OpenCode | `opencode` | Open-source multi-provider CLI |

Claude Code runs with `--permission-mode acceptEdits`, `--setting-sources user` and `--strict-mcp-config`; project hooks and MCP configuration are not loaded. Other permissions follow the user-level Claude Code settings.

Custom CLIs can be defined with `agent_commands` in the global config or an untracked project config. Use `{model}`, `{effort}` and `{prompt}` placeholders. Project-level `agent_commands`, `worker_sandbox` and `worker_sandbox_command` are ignored when `.muserquest/config.json` is tracked by Git.

Refresh the Worker model catalog for the PM side chat:

```bash
muserquest models ~/muserquest/projects/MyApp
```

The command writes `.muserquest/pm/models.json`. `--json` also prints the catalog. The catalog is not refreshed automatically; check `generated_at`, `complete` and `discovery_error`.

### Codex sandbox policy

When MuserQuest's outer isolation is active, it is the sole sandbox policy for Codex. The default Codex command uses `--sandbox workspace-write`; MuserQuest replaces it with `danger-full-access` so that Codex's internal seatbelt sandbox cannot nest inside `sandbox-exec`, `bwrap` or an external wrapper. Explicit `--sandbox=...` and `-s=...` forms are handled, a missing sandbox flag is injected after `exec`, and `codex app-server` receives `sandbox: "danger-full-access"` in `thread/start`. An explicit `--dangerously-bypass-approvals-and-sandbox` is respected. The outer policy — not Codex's internal sandbox — remains authoritative; network access and paths outside the protected state are still available unless an external wrapper restricts them.

## 8. Task files and dispatch

Dispatch from the CLI:

```bash
muserquest enqueue ~/muserquest/projects/MyApp \
  --title "Fix login button" \
  --prompt "Only change the login button state and add tests" \
  --accept "npm test -- login"
```

`enqueue` supports `--task-file`, `--title`, `--prompt`, `--agent`, `--model`, `--effort`, `--accept`, `--depends-on` and `--dry-run`. Use `--task-file` when you need `allowed_paths`, `forbidden` or other JSON fields. A task file is JSON. Key fields:

- `id`, `title`, `prompt` (required)
- `agent`, `model`, `effort`, `timeout_seconds`
- `allowed_paths` (hard scope limit), `forbidden` (prompt text only)
- `acceptance_commands`, `depends_on`, `dry_run`

Task ids must start with a letter or digit, contain only letters, digits, dots, underscores and hyphens, and must not contain `..`. Dependencies must reach `merged` before a downstream task is claimed. `forbidden` is not enforced; use `allowed_paths` for hard boundaries.

## 9. Run, monitor and cancel

Run one task from the foreground:

```bash
muserquest run-once ~/muserquest/projects/MyApp
```

Run the Bridge daemon:

```bash
muserquest bridge daemon
```

Install the background service:

```bash
muserquest service install
muserquest service status
muserquest service uninstall
```

View progress:

```bash
muserquest monitor ~/muserquest/projects/MyApp
muserquest monitor ~/muserquest/projects/MyApp --once
muserquest monitor ~/muserquest/projects/MyApp --interval 2 --stuck-minutes 5
```

Cancel a queued, blocked or running task:

```bash
muserquest cancel ~/muserquest/projects/MyApp <task-id>
```

Cancellation of a running task terminates its process group and keeps the worktree and logs for inspection. Already reviewed/merged/rejected tasks cannot be cancelled.

Cost and duration summary:

```bash
muserquest cost ~/muserquest/projects/MyApp
```

Email wake-up can be configured with `muserquest callback setup`, tested with `callback test`, inspected with `callback status`, and verified with `callback verify`. Callback tokens are one-time, local verification tokens and are not PM auth tokens.

## 10. Review, rework and merge

Review a task that is `needs_review`:

```bash
muserquest review ~/muserquest/projects/MyApp <task-id> \
  --approve --note "Acceptance passed; changes are within scope"

muserquest review ~/muserquest/projects/MyApp <task-id> \
  --reject --rework --note "Fix the disabled-button regression"
```

- `approve` records the current code fingerprint. Any change to the task branch/worktree after approval invalidates it.
- `reject` records a rejection. `--rework` creates a new rework task (up to 3 rounds).
- `merge` requires an `approved` task, valid approval fingerprint, passing acceptance, no scope violations, a clean main workspace, a valid task branch and a successful trial merge.
- `merge --cleanup` removes the task worktree and branch after success.
- A task marked `merged` must not be merged again.

Task statuses include `queued`, `running`, `blocked`, `needs_review`, `approved`, `rejected`, `merged`, `failed`, `cancelled`, `acceptance_failed`, `scope_violation` and `interrupted`. `failed`, `scope_violation` and interrupted tasks are not directly reviewable; inspect the logs and dispatch a new task or ask the user.

## 11. Project side chat (PM Coordinator)

The project side chat is an authorized project manager (for example Muse) that can write JSON requests to `.muserquest/pm/requests/` without running a shell. Bridge processes requests, validates the state machine, and writes `.muserquest/pm/status.json`, review packets and one response per request.

Supported actions:

- `dispatch`: create tasks
- `review`: approve/reject; optional rework; optional merge after approval
- `merge`: merge an approved task
- `cancel`: cancel a queued, blocked or running task

Every request must include the top-level `auth` field with the user-provided project PM token. The token is a bearer credential: keep it in the project side chat context, do not write it into tasks, notes, logs, repositories or public chat, and do not make Workers read it. `reviewer` is a self-reported field; token authentication does not prove which chat or person sent a request.

See the complete [English PM Coordinator protocol](PM_PROTOCOL.en.md) and [English project side chat skill](../skills/muserquest/SKILL.en.md) for field tables, examples, idempotency, response shapes and operating rules.

## 12. Parallel development rules

Default concurrency is 2 Workers. Parallel work is appropriate for independent modules/files with clear contracts. Do not parallelize changes to the same file/data structure, dependency-ordered work, authorization/payment/migration changes or root-cause-unknown incidents. Each task uses its own branch and worktree.

## 13. Security model

- **Strict Worker isolation by default (new projects)**: macOS `sandbox-exec` for all Workers and acceptance commands; Linux `bubblewrap`; Windows/others require `worker_sandbox_command` (container/VM). Existing projects are not automatically upgraded.
- **macOS strict isolation** blocks writes to the project root (except the task worktree and its private Git directory), other registered projects, `MUSERQUEST_HOME`, shell startup files, `~/.local/bin` and LaunchAgents. It blocks reads of project state (except the worktree/private Git directory), other registered projects, `MUSERQUEST_HOME` and common credential directories.
- **Linux `bubblewrap`** starts from a read-only root, makes only the worktree, private Git directory and necessary Worker state directories writable, and hides MuserQuest state, other projects and common credential directories.
- **External wrappers** are provided by the user; their isolation strength is the user's responsibility. The wrapper must hide project/PM state from untrusted Workers.
- **State directory safety**: `.muserquest` and its state subdirectories must be real directories; state files, `.gitignore`, event logs, task logs, sandbox profiles and callback records reject symlinks/non-regular objects. Commands fail closed instead of following them.
- **Diff fail-closed**: `git status`/`git diff` failures, malformed status output, missing `base_commit` or branch, or unreadable untracked files make change computation fail. Tasks become `failed`; review/merge refuse. Failures no longer look like an empty change set.
- **PM authentication**: every PM request has a top-level `auth`; Bridge stores only a SHA-256 hash and removes the field before processing. Archived requests and responses do not contain the token.
- **Tracked state is untrusted**: queue tasks/PM requests tracked by Git are quarantined; tracked project `agent_commands`, `worker_sandbox` and `worker_sandbox_command` are ignored.
- **Secrets**: only use trusted task files. Never put passwords, tokens or private keys into requests, prompts, notes, logs, repositories or public chat. Workers can read what their sandbox permits; strict isolation is not a complete desktop sandbox. Network access is generally available.

## 14. Quarantine management

List, clean and restore quarantined state:

```bash
muserquest quarantine list ~/muserquest/projects/MyApp
muserquest quarantine clean ~/muserquest/projects/MyApp --yes
muserquest quarantine restore ~/muserquest/projects/MyApp .muserquest.imported-<time> --yes
```

`clean` and `restore` require `--yes`. Restore refuses projects with running tasks or requests being processed, preserves the current state as `.muserquest.replaced-<time>`, and does not treat repository-tracked file quarantine entries as restorable project state.

## 15. Troubleshooting

- **Command not found**: add `~/.local/bin` to `PATH` using the command printed by the installer, or run the full path. Run `muserquest doctor`.
- **Worker missing**: install the Worker from its official channel and log in; `muserquest setup` can install built-in CLIs after selection. For custom CLIs, verify the executable in `agent_commands`.
- **No task runs**: confirm the task is in `.muserquest/queue/`, the project is registered, Bridge is running, and the task is not blocked by a dependency. Tracked queue tasks are quarantined and not executed.
- **Worktree creation fails**: confirm the project has an initial commit and the configured base branch exists.
- **Acceptance fails on Windows**: use the project's own cross-platform test command; do not use Unix-only commands.
- **Task times out or costs too much**: narrow the scope, lower the effort/model, increase timeouts only when justified, and inspect logs before retrying.
- **PM request has no response**: verify `requests/<id>.json` matches `request_id`, Bridge is running, and the top-level `auth` token is current. Invalid JSON stays in the request directory; valid but invalid-field requests get an `error` response. Invalid/missing auth gets an `error` response and no action.
- **After import, old state is missing**: check `quarantine list`; restore with `--yes` only after confirming the backup is trustworthy, or pass `--trust-existing-state` during the original import.

## 16. Uninstall and contributing

Uninstall runs the official uninstaller; it does not delete projects. See the repository [CONTRIBUTING.md](../CONTRIBUTING.md), [SECURITY.md](../SECURITY.md) (Chinese), [SECURITY.en.md](../SECURITY.en.md), and [LICENSE](../LICENSE) (MIT).
