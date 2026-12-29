# MuserQuest Workflow (English)

Chinese original: [WORKFLOW.md](WORKFLOW.md).

## Initialization order

1. Choose the execution Worker (CLI only): Codex CLI / Claude Code / Gemini CLI / OpenCode / a custom CLI. Missing built-in CLIs are installed through official channels.
2. Choose the project default model: prefer models reported by the Worker, and also list the current project model and previously used models.
3. Check dependencies: Git, the selected Worker (CLI login) and MuserQuest Bridge.
4. Specify or create the local project directory; a non-empty directory is imported without overwriting files.
5. Import the project into MuserQuest and generate AGENTS.md, report templates, the task queue and review rules.

## Project flow

Feasibility → requirements → UI/UX → development plan and log → task breakdown → complexity assessment and model routing → parallel Worker execution → MuserQuest review → merge and acceptance → release and retrospective.

## Review and merge

- Worker results first enter `needs_review`. `review --approve` records the decision and binds the code fingerprint; `review --reject` rejects it.
- Rejection may include `--rework` to create a rework task (up to 3 rounds, inheriting scope and acceptance commands). The original task stays `rejected`.
- Only `approved` tasks with passing acceptance, no scope violations and an unchanged fingerprint after approval can be merged. Merge conflicts never leave a half-merged state.
- Dependencies must be merged first. A rework chain for a rejected dependency can also unlock downstream tasks. If the rework chain fails, downstream tasks become `blocked`; each claim rechecks dependencies, and they return to the queue when the chain becomes active or merges. They can also be cancelled and dispatched again.
- The project side chat can perform the same flow through `.muserquest/pm/requests/` with `dispatch`, `review`, `merge` and `cancel`; every request must include the user-provided project PM token in `auth`. See [PM_PROTOCOL.en.md](PM_PROTOCOL.en.md).

## Model routing (Codex default levels; other Workers follow their positioning)

- Strong CLI models (Codex/Claude/Gemini): complex, cross-file, high-risk tasks.
- Models connected through OpenCode (DeepSeek/GLM/Kimi/Qwen): clearly scoped, batch, low-cost tasks.
- Luna High: copywriting, formatting, batch renaming and rule-based repetitive tasks.
- Terra Medium: screenshot/UI checks, documentation cleanup and light visual tasks.
- Sol Medium: default development level for routine features, single-module changes, ordinary bugs and unit tests.
- Sol High: cross-file call chains, ordinary refactoring and localized difficult issues.
- Astra Medium: client/server, authorization, database, concurrency/timing, complex recognition pipelines, or after Sol has failed once.
- Astra High: high-risk, high-uncertainty, production incidents, data consistency, security issues or repeated failures at lower levels.
- xhigh/max/Persistent: only for architecture emergencies, not everyday development.

Escalation rule: escalate only after two failures. Every task has a timeout, acceptance commands and a budget; exceeding limits returns the task to MuserQuest for reassessment.

## Parallel rules

Only mutually independent tasks with non-overlapping file scopes run in parallel. Default concurrency is 2 Workers. Each task has its own branch and worktree and merges into main only after review. New projects default to `worker_sandbox=required`: macOS uses `sandbox-exec` for all Workers and acceptance commands; Linux uses `bubblewrap`; Windows and other platforms require `worker_sandbox_command` (container/VM) or tasks are refused. Existing projects are not upgraded automatically; this is not a complete system sandbox and network access is generally available.
