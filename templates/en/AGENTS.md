# {{PROJECT_NAME}} — MuserQuest Project Rules

Worker: {{AGENT}}

## Roles
- MuserQuest is the project manager/foreman: requirements, planning, task breakdown, model routing and review.
- The selected Worker (CLI or API model) completes only the assigned task and does not expand scope.
- The user talks only to MuserQuest and does not need to repeat background for each Worker.

## Development rules
- Do not modify main directly; each task uses a muserquest/<task-id>-<name> branch and its own worktree.
- Modify only the allowed scope; report out-of-scope issues instead of refactoring opportunistically.
- Never commit keys, tokens, passwords, production data or .env files.
- For authorization, payment, databases or production data, prepare a backup and rollback plan first and do not execute without approval.
- When done, state what changed, test results, unverified items and remaining risks.
- Distinguish compile, automated-test, device and production verification.

## Review rules
- MuserQuest reviews by P1/P2/P3; do not merge until P1 is cleared.
- Task results first go to .muserquest/results/ and are merged only after review approval.
