<p align="center">
  <img src="icon.png" width="88" height="88" alt="MuserQuest">
</p>

<h1 align="center">MuserQuest</h1>

<p align="center">
  <a href="https://github.com/VeraSolene/MuserQuest/actions/workflows/ci.yml"><img src="https://github.com/VeraSolene/MuserQuest/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
</p>

<p align="center"><strong>One agent manages the project. Four CLIs write the code.</strong></p>
<p align="center">From requirements and planning to dispatch, review and merge, MuserQuest closes the development loop locally.</p>

<p align="center">
  <a href="https://muser.quest">Website</a> ·
  <a href="https://muser.quest/en/docs/">Docs</a> ·
  <a href="https://github.com/VeraSolene/MuserQuest/releases">Releases</a> ·
  <a href="README.md">中文</a>
</p>

## Overview

MuserQuest is a local-first project-management workflow for coding agents. Describe the goal, and MuserQuest turns it into an executable plan, dispatches Codex CLI, Claude Code, Gemini CLI or OpenCode into an isolated Git worktree, then verifies, reviews and merges the result.

```text
You → MuserQuest → Worker CLI → worktree → acceptance → review → merge
```

Every task has an explicit scope, acceptance commands, branch and review record. Only reviewed changes reach the default branch; queues, logs, results and project state stay local.

## Highlights

- **Staged delivery**: feasibility, requirements, UI/UX, plan, dispatch, review and merge.
- **Per-task model choice**: pick a Worker, model and effort level for each task; set project defaults at creation time.
- **Parallel, isolated execution**: one branch and worktree per task, with `allowed_paths` enforced.
- **Review as a gate**: acceptance commands, change scope and code fingerprint must all pass before merge; rejection can create a rework task.
- **Muse project side chat**: an authorized side chat can dispatch, review, rework, merge and cancel through a local file protocol without running a shell.
- **Local-first**: plain JSON and Git; no code-hosting account required, and no passwords or API keys stored.

## Supported Workers

| Worker | CLI | Notes |
|---|---|---|
| Codex CLI | `codex` | OpenAI coding CLI with automated dispatch and effort levels |
| Claude Code | `claude` | Anthropic Claude Code |
| Gemini CLI | `gemini` | Google Gemini CLI |
| OpenCode | `opencode` | Open-source, multi-provider CLI for DeepSeek, GLM, Kimi, Qwen and more |

Workers run as command-line tools and require their own official login. Models are managed by each CLI. Project creation can select a default model from the Worker model catalog, and individual tasks can override the Worker and model.

Claude Code runs non-interactively in `acceptEdits` mode, which auto-approves file edits; other tool permissions follow your user-level Claude Code settings. Project hooks and MCP configuration are not loaded. New projects ignore `.muserquest/config.json` by default; project-level `agent_commands` and `worker_sandbox` only take effect when it is untracked by Git. Put shared custom Workers in the global config.

## Installation

One command. The installer detects your platform, downloads the matching binary and verifies its SHA256:

macOS / Linux:

```bash
curl -fsSL https://muser.quest/install.sh | sh
```

Windows PowerShell:

```powershell
irm https://muser.quest/install.ps1 | iex
```

Installation requires Git. Run `muserquest doctor` afterwards to verify Git and your Worker CLI.

To run Bridge in the background:

```bash
muserquest service install
muserquest service status
```

## Quick start

```bash
muserquest init ~/muserquest/projects/MyApp
muserquest service install
```

`init` selects the default Worker and model interactively and creates a local Git repository with project state. If the target directory is not registered on this machine and already contains `.muserquest`, `init` first quarantines the old state to `.muserquest.imported-<time>` and starts fresh; pass `--trust-existing-state` only when you trust it. Then tell MuserQuest what you want to build:

```text
/muserquest I want to build ...
```

You can also dispatch and progress tasks from the CLI:

```bash
muserquest enqueue ~/muserquest/projects/MyApp \
  --title "Fix login button" \
  --prompt "Only change the login button state and add tests" \
  --accept "npm test"

muserquest monitor ~/muserquest/projects/MyApp
muserquest review ~/muserquest/projects/MyApp <task-id> --approve
muserquest merge ~/muserquest/projects/MyApp <task-id>
```

Other common commands:

```bash
muserquest cancel ~/muserquest/projects/MyApp <task-id>
muserquest models ~/muserquest/projects/MyApp
muserquest cost ~/muserquest/projects/MyApp
```

See the [tutorial](docs/TUTORIAL.md) and [PM Coordinator protocol](docs/PM_PROTOCOL.md) for the full command set, task schema and file protocol.

## Project side chat

Project initialization creates `.muserquest/pm/`. After the workspace is authorized, a project side chat can follow the [Muse project side chat skill](skills/muserquest/SKILL.md) and write JSON requests to `pm/requests/`:

- `dispatch`: create tasks
- `review`: approve, reject or request rework; approval can also request a merge
- `merge`: merge an approved task
- `cancel`: cancel a queued, blocked or running task

Bridge validates the state machine, scope and code fingerprint, then writes `status.json` and review packets. The side chat never edits queues, results or worktrees directly.

## Security model

- Every task runs in its own Git worktree; the default branch is untouched until merge.
- Bridge computes all changes from the task's starting commit (including commits made by the Worker) and enforces `allowed_paths`, acceptance commands, scope checks and a pre-merge recheck.
- Approval is bound to a code fingerprint; code changes after approval invalidate it.
- Existing `.muserquest` state in an unregistered directory is quarantined as a whole; queue tasks and PM requests tracked by Git are quarantined and never executed. Tracked project `agent_commands` / `worker_sandbox` are ignored.
- `forbidden` is prompt text only and is not enforced; use `allowed_paths` for hard limits.
- On macOS, Codex CLI and OpenCode Workers and their acceptance commands use `sandbox-exec` by default: writes are blocked for the project root, other registered projects and `MUSERQUEST_HOME`; reads of `MUSERQUEST_HOME` are blocked; shell startup files, `~/.local/bin` and LaunchAgents are write-protected. Codex's internal `workspace-write` sandbox is replaced by this outer profile; except for those restrictions, reads and writes elsewhere and network access remain available. Adjust it explicitly with `worker_sandbox`.
- Task files, acceptance commands and PM requests are local code-execution authority. PM requests have no authentication, and an unsandboxed Worker can also write project files. Only run trusted tasks and never put passwords, tokens or private keys into requests, prompts or logs.
- This is not a complete system sandbox. Linux, Windows and other Workers have no equivalent protection by default. Use a container, VM or separate system account for untrusted code.
- The installer's SHA256 checksums and binaries come from the same release source. They verify download consistency only; releases currently have no independent signature.

## Documentation

- [Tutorial](docs/TUTORIAL.md)
- [PM Coordinator file protocol](docs/PM_PROTOCOL.md)
- [Development workflow](docs/WORKFLOW.md)
- [Native Worker monitoring interfaces](docs/WORKER_MONITORING.md)
- [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [Changelog](CHANGELOG.md)

## License

[MIT](LICENSE)
