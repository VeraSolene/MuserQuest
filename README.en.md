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

Claude Code runs non-interactively in `acceptEdits` mode, which auto-approves file edits; other tool permissions follow your user-level Claude Code settings. Project hooks and MCP configuration are not loaded. New projects ignore `.muserquest/config.json` by default; project-level `agent_commands`, `worker_sandbox` and `worker_sandbox_command` only take effect when it is untracked by Git. Put shared custom Workers in the global config.

New projects enable strict Worker isolation by default (`worker_sandbox=required`): macOS uses `sandbox-exec`, Linux uses `bubblewrap` (`bwrap`), and Windows and other platforms must configure `worker_sandbox_command` to attach an external container/VM. Tasks are refused when isolation cannot be established.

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

## CLI language

The CLI is bilingual. Chinese remains the default; English is opt-in:

```bash
MUSERQUEST_LANG=en muserquest doctor
```

Use `MUSERQUEST_LANG=auto` to follow `LC_ALL`/`LC_MESSAGES`/`LANG`, or set a persistent value in `~/.muserquest/config.json`:

```json
{ "language": "en" }
```

The environment variable overrides the config. Help, errors, status messages, prompts, generated notifications and new project templates are translated; stored task/result/PM files are not rewritten retroactively, and identifiers such as `queued`, `needs_review`, `dispatch` and `review` remain unchanged.

Background Bridge services do not inherit the current shell's environment variables; set `"language": "en"` in the global config if the service itself should use English.

## Quick start

```bash
muserquest init ~/muserquest/projects/MyApp
muserquest service install
```

`init` selects the default Worker and model interactively and creates a local Git repository with project state. If the target directory is not registered on this machine and already contains `.muserquest`, `init` first quarantines the old state to `.muserquest.imported-<time>` and starts fresh; pass `--trust-existing-state` only when you trust it. Initialization also generates a PM request token shown only once; give it to the project side chat, because PM requests authenticate with an `auth` field. Rotate it with `muserquest pm token <project>` if it is lost. Then tell MuserQuest what you want to build:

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

See the [English tutorial](docs/TUTORIAL.en.md), [Chinese tutorial](docs/TUTORIAL.md), [English PM Coordinator protocol](docs/PM_PROTOCOL.en.md) and [Chinese PM protocol](docs/PM_PROTOCOL.md) for the complete command set, task schema, isolation and language behavior.

## Project side chat

Project initialization creates `.muserquest/pm/`. After the workspace is authorized, a project side chat can follow the [English project side chat skill](skills/muserquest/SKILL.en.md) (Chinese: [SKILL.md](skills/muserquest/SKILL.md)) and write JSON requests to `pm/requests/`:

- `dispatch`: create tasks
- `review`: approve, reject or request rework; approval can also request a merge
- `merge`: merge an approved task
- `cancel`: cancel a queued, blocked or running task

Bridge validates authentication, state machine, scope and code fingerprint, then writes `status.json` and review packets. The side chat never edits queues, results or worktrees directly. Every PM request must include the user-provided `auth` token at the top level; Bridge stores only its hash and removes the field before handling, so archived requests and responses never retain the token. Use `muserquest pm status <project>` to check whether authentication is configured and `muserquest pm token <project>` to rotate the token. After upgrading an existing project, generate a token with `muserquest pm token <project>` (or re-run `init`) if none is configured, then give it to the side chat; PM requests are refused otherwise.

## Security model

- Every task runs in its own Git worktree; the default branch is untouched until merge.
- Bridge computes all changes from the task's starting commit (including commits made by the Worker) and enforces `allowed_paths`, acceptance commands, scope checks and a pre-merge recheck.
- Approval is bound to a code fingerprint; code changes after approval invalidate it.
- Existing `.muserquest` state in an unregistered directory is quarantined as a whole; queue tasks and PM requests tracked by Git are quarantined and never executed. Tracked project `agent_commands` / `worker_sandbox` / `worker_sandbox_command` are ignored.
- `forbidden` is prompt text only and is not enforced; use `allowed_paths` for hard limits.
- New projects default to `worker_sandbox=required`: macOS runs all Workers under `sandbox-exec`; Linux uses `bubblewrap`; Windows and other platforms require `worker_sandbox_command` (a container/VM wrapper). Existing projects keep their prior default and can opt in by setting `required`.
- macOS strict isolation blocks writes to the project root, other registered projects, `MUSERQUEST_HOME`, shell startup files, `~/.local/bin` and LaunchAgents; it blocks reads of project state (except the current worktree and its private Git directory), other registered projects, `MUSERQUEST_HOME` and common credential directories. When outer isolation is active it is the sole sandbox policy for Codex: Codex's own read-only/workspace-write sandbox is disabled (including explicit `--sandbox=...`, `-s=...` forms and a missing flag), and app-server receives `danger-full-access`; an explicit bypass flag is respected. Network and reads/writes elsewhere remain open unless an external wrapper restricts them.
- Linux `bubblewrap` starts with a read-only root, makes only the worktree, private Git directory and necessary Worker state directories writable, and hides MuserQuest state, other projects and common credential directories. The behavior of an external isolation command is the responsibility of the user-provided container/VM wrapper.
- Task files, acceptance commands and PM requests are local code-execution authority. PM requests now require per-project token authentication; the user gives the token to the project side chat and Bridge stores only its hash. Workers without strict isolation may still read project files, so strict isolation and request authentication must be used together. Only run trusted tasks and never put tokens, passwords or private keys into repositories, tasks, logs or public chat.
- Strict isolation is not a complete system sandbox: network access is generally still available, and existing projects using `worker_sandbox=auto` are not automatically upgraded to strict isolation. Use a container, VM or separate system account for untrusted code.
- `.muserquest`, its state subdirectories, and event/log/sandbox state files are rejected when they are symlinks or other non-regular objects, so state writes cannot follow them outside the project. Git status/diff failures mark a task failed and block review/merge; failures no longer fall back to an empty change set.
- Starting with v0.10.2, release assets are built with GitHub artifact attestations (Sigstore build provenance), verifiable with `gh attestation verify <file> --repo VeraSolene/MuserQuest`. The installer's SHA256 checksums and binaries come from the same release workflow; they verify download consistency only and do not replace provenance. Apple Developer ID and Windows code signing are still not enabled.

## Documentation

- [English tutorial](docs/TUTORIAL.en.md)
- [English PM Coordinator file protocol](docs/PM_PROTOCOL.en.md)
- [English security policy](SECURITY.en.md)
- [Chinese tutorial](docs/TUTORIAL.md)
- [Chinese PM Coordinator file protocol](docs/PM_PROTOCOL.md)
- [English development workflow](docs/WORKFLOW.en.md)
- [English Worker monitoring interfaces](docs/WORKER_MONITORING.en.md)
- [Chinese development workflow](docs/WORKFLOW.md)
- [Chinese Worker monitoring interfaces](docs/WORKER_MONITORING.md)
- [Contributing](CONTRIBUTING.md) · [Security (English)](SECURITY.en.md) · [Security (Chinese)](SECURITY.md) · [Changelog](CHANGELOG.md)

## License

[MIT](LICENSE)
