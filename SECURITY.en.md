# Security Policy

MuserQuest starts Codex/Claude and other coding agents locally and runs acceptance commands from task files. Only run task files you trust.

Chinese original: [SECURITY.md](SECURITY.md).

## Safety defaults

- Projects are stored locally (JSON + Git). API keys are read from the Worker environment and are not written into configuration, logs or results.
- Every task runs in its own Git worktree and branch; it does not directly modify `main`.
- `.env` and similar secret files are ignored by Git by default.
- Do not write passwords, tokens or API keys into tasks, logs, repositories or chat.
- Production deployment, payments, releases, deletion and database migrations require human approval.
- Tasks in `.muserquest/queue/` are executed automatically by Bridge, including their acceptance commands. Protect that directory as a code-execution entry point and never accept task files from untrusted sources.
- `allowed_paths` is an enforced boundary: Bridge computes all changes from the task's starting commit (including commits made by the Worker); out-of-scope changes mark the task `scope_violation` and block normal review/merge. `forbidden` is only prompt text.
- Importing an unregistered directory quarantines an existing `.muserquest` to `.muserquest.imported-<time>`; `--trust-existing-state` keeps it. New projects ignore `.muserquest/config.json` by default. Queue tasks and PM requests tracked by Git are quarantined; tracked project `agent_commands`, `worker_sandbox` and `worker_sandbox_command` do not take effect.
- PM requests require per-project token authentication: every request has a top-level `auth`; Bridge stores only a SHA-256 hash, deletes the field before handling, and archives no token in requests or responses. `reviewer` is self-reported; token authentication does not verify a specific chat identity. Workers without strict isolation may read project state, so use token authentication together with strict Worker isolation.
- New projects default to `worker_sandbox=required`: macOS uses `sandbox-exec` for all Workers and acceptance commands, blocking writes to the project root (except the task worktree and its private Git directory), other registered projects, `MUSERQUEST_HOME`, shell startup files, `~/.local/bin` and LaunchAgents, and blocking reads of project state, other registered projects, `MUSERQUEST_HOME` and common credential directories. Linux uses `bubblewrap` with a read-only root, only the worktree/private Git/necessary Worker state writable, and MuserQuest state, other projects and credential directories hidden. Windows and other platforms require `worker_sandbox_command` (container/VM) or tasks are refused. Existing projects are not upgraded automatically. Strict isolation is not a complete system sandbox: network access is generally available; use a container, VM or separate system account for untrusted code.
- When outer isolation is active, MuserQuest's outer policy is the sole sandbox policy for Codex. Codex's own `read-only`/`workspace-write` sandbox is disabled (including explicit `--sandbox=...`, `-s=...` forms and a missing flag), and app-server receives `danger-full-access`; an explicit bypass flag is respected. This avoids nested sandbox failure and does not weaken the outer MuserQuest policy.
- `.muserquest` and its state subdirectories, event/log/sandbox state files, `.gitignore` and callback records are rejected when they are symlinks or otherwise non-regular; Git status/diff failures, missing starting commits/branches and malformed status output fail closed, marking tasks failed and blocking review/merge.
- Release assets are built by GitHub Actions; starting with v0.10.2 they include Sigstore/GitHub artifact attestations (build provenance), verifiable with `gh attestation verify <file> --repo VeraSolene/MuserQuest`. The installer's SHA256 checksums and binaries come from the same release workflow and verify download consistency only. Apple Developer ID and Windows code signing are not enabled.

## Reporting

Report security issues through the repository's Security Advisory or Issue tracker. Do not paste secrets or production data into a public issue.
