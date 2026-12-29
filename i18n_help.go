package main

func mainHelpText() string {
	if isEnglishCLI() {
		return mainHelpEN
	}
	return mainHelpZH
}

func subHelpText(cmd string) string {
	if isEnglishCLI() {
		if text, ok := subHelpEN[cmd]; ok {
			return text
		}
	}
	return subHelpZH[cmd]
}

func subHelpKnown(cmd string) bool {
	_, ok := subHelpZH[cmd]
	return ok
}

const mainHelpEN = `usage: muserquest [-h] [--version]
                  {setup,doctor,init,enqueue,run-once,bridge,service,monitor,models,review,cancel,merge,cost,callback,pm,quarantine}
                  ...

MuserQuest Bridge

positional arguments:
  {setup,doctor,init,enqueue,run-once,bridge,service,monitor,models,review,cancel,merge,cost,callback,pm,quarantine}
    setup               choose the agent and check dependencies
    doctor              check Git and the selected Worker
    init                create/import a local project directory into MuserQuest
    enqueue             add a task to the queue
    run-once            run one task from the queue
    bridge              Bridge daemon
    service             install/uninstall the Bridge background service (macOS/Linux/Windows)
    monitor             unified live panel: queue/running/results (--once for one snapshot)
    models              refresh the project's Worker model catalog for the PM side chat
    review              review a task: --approve to approve / --reject to reject (optionally --rework)
    cancel              cancel a queued or running task
    merge               merge an approved task branch into the default branch
    cost                cost ledger: duration and tokens by task/model
    callback            email wake-up configuration and tests
    pm                  manage PM request authentication tokens
    quarantine          list, clean, or restore quarantined project state

options:
  -h, --help            show this help message and exit
  --version             show program's version number and exit

environment:
  MUSERQUEST_LANG       zh (default), en, or auto; can also be set as language in the global config.json
`

var subHelpEN = map[string]string{
	"init": `usage: muserquest init [-h] [--name NAME] [--agent <worker>]
                       [--model MODEL] [--base-branch BASE_BRANCH]
                       [--no-git] [--trust-existing-state]
                       path

positional arguments:
  path

options:
  -h, --help            show this help message and exit
  --name NAME
  --agent <worker>      codex/claude/gemini/opencode or a custom CLI
  --model MODEL         project default model; interactive selection when omitted (required for non-interactive creation)
  --base-branch BASE_BRANCH
  --no-git
  --trust-existing-state
                        explicitly trust and keep existing .muserquest state in an unregistered directory (quarantined by default)
`,
	"enqueue": `usage: muserquest enqueue [-h] [--task-file TASK_FILE] [--title TITLE]
                          [--prompt PROMPT] [--agent <worker>]
                          [--model MODEL]
                          [--effort {low,medium,high,xhigh,max}]
                          [--accept ACCEPT] [--depends-on TASK_ID] [--dry-run]
                          project

positional arguments:
  project

options:
  -h, --help            show this help message and exit
  --task-file TASK_FILE
  --title TITLE
  --prompt PROMPT
  --agent <worker>
  --model MODEL
  --effort {low,medium,high,xhigh,max}
  --accept ACCEPT       acceptance command; repeatable
  --depends-on TASK_ID  dependency task id; repeatable; claimed only after the dependency is merged
  --dry-run
`,
	"bridge": `usage: muserquest bridge [-h] {daemon} ...

positional arguments:
  {daemon}
    daemon    watch registered projects continuously

options:
  -h, --help  show this help message and exit
`,
	"review": `usage: muserquest review [-h] (--approve | --reject) [--rework]
                          [--note NOTE] [--reviewer NAME] project task_id

options:
  -h, --help            show this help message and exit
  --approve             approve the review; record the code fingerprint before merge
  --reject              reject the review
  --rework              automatically create a rework task on rejection (up to 3 rounds)
  --note NOTE           review note
  --reviewer NAME       reviewer (default MuserQuest)
`,
	"merge": `usage: muserquest merge [-h] [--cleanup] project task_id

positional arguments:
  project
  task_id

options:
  -h, --help            show this help message and exit
  --cleanup             remove the task worktree and branch after merging (kept by default)
`,
	"monitor": `usage: muserquest monitor [-h] [--once] [--interval INTERVAL]
                          [--stuck-minutes STUCK_MINUTES]
                          project

positional arguments:
  project

options:
  -h, --help            show this help message and exit
  --once                print one snapshot and exit
  --interval INTERVAL   refresh interval in seconds (default 2)
  --stuck-minutes N     mark a running task as possibly stuck after N minutes without new log output (default 5)
`,
	"callback": `usage: muserquest callback [-h] {setup,test,status,verify} ...

Configure email wake-up after task completion:
  setup    save the Muse recipient, sender, and SMTP settings
  test     send a test email
  status   show the configuration (the password is not displayed)
  verify   verify the task id and one-time token in an email

options:
  -h, --help            show this help message and exit
`,
	"models": `usage: muserquest models [-h] [--json] project

Discover available models for installed Workers and write .muserquest/pm/models.json:
  --json   also print the full model catalog to stdout

positional arguments:
  project

options:
  -h, --help            show this help message and exit
`,
	"pm": `usage: muserquest pm [-h] {token,status} ...

PM request authentication:
  token    generate and display a new PM request token (immediately rotates the old token)
  status   show whether the project has PM request authentication configured

positional arguments:
  {token,status}

options:
  -h, --help            show this help message and exit

  pm token project
  pm status project
`,
	"quarantine": `usage: muserquest quarantine [-h] {list,clean,restore} ...

positional arguments:
  {list,clean,restore}
    list                list quarantined project state
    clean               delete quarantined state (requires --yes)
    restore             replace current project state with an imported state (requires --yes)

options:
  -h, --help            show this help message and exit

  quarantine list project
  quarantine clean project --yes
  quarantine restore project .muserquest.imported-<time> --yes
`,
}
