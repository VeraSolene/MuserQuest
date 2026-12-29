# PM Coordinator 文件协议（v1）

> English: [PM Coordinator File Protocol (v1, English)](PM_PROTOCOL.en.md)

PM Coordinator 让项目侧聊（Muse）在不执行 shell 的情况下，通过本地文件向 MuserQuest 派工、提交审查决定和请求合并。协议完全在项目目录内运行，不经过网络；请求由本机 Bridge 校验并执行。

> v1 不创建项目、不向聊天推送消息，也不代替用户授权目录。项目必须先用 `muserquest init` 初始化，并且有 `muserquest bridge daemon` 或 `muserquest run-once` 在运行，请求才会被处理。

## 1. 目录

每个项目拥有自己的收件箱，互不共享：

```text
<project>/.muserquest/pm/
├── requests/<request-id>.json     项目侧聊写入请求
├── processing/<request-id>.json   已被领取、正在处理
├── processed/<request-id>.json    处理完成后的请求归档
├── responses/<request-id>.json    每个请求一个响应
├── reviews/<task-id>.json         自动生成的审查包
└── status.json                    当前项目状态快照
```

所有路径都在项目的 `.muserquest/` 下，`.muserquest/pm/` 与 `.muserquest/events.jsonl` 会写入项目的 `.gitignore`。不同项目可以有相同的 request id 或 task id，不会互相影响。

旧版本创建的项目即使根 `.gitignore` 还没有新条目，Bridge 在创建项目目录时也会补写一个自忽略的 `.muserquest/.gitignore`，覆盖 config.json、queue / running / results / logs / worktrees / callbacks / pm / sandbox 与 `events.jsonl`，避免本地状态被误提交。若项目已存在自定义的 `.muserquest/.gitignore`，Bridge 会保留已有内容并补充缺少的状态条目，不会整份覆盖。

## 2. 安全边界

- **请求文件等同于本机代码执行授权。** `dispatch` 的 `prompt` 会交给 Worker，`acceptance_commands` 会在 worktree 中执行。只允许受信任的项目侧聊写请求；不要把邮件正文、网页或第三方文本自动转换成任务。
- 只把 Muse 的文件访问权限授予顶层 MuserQuest 工作目录（默认 `~/muserquest`），不要授予整个主目录。
- **信任边界**：项目侧聊（在用户确认的 Muse 文件授权下）是受信任的 PM 写入者；任务 Worker 和它们生成的代码、日志、审查输出都是待审查数据，不是受信任的 PM 请求来源。不要根据 Worker 输出自动写 `dispatch` / `review` / `merge` / `cancel` 请求，除非用户明确要求。
- **PM 请求需要令牌认证。** 每个请求顶层必须带用户提供的项目 PM 令牌 `auth`。`init` 只显示一次令牌；Bridge 只保存 SHA-256 哈希（位于 `MUSERQUEST_HOME/pm-auth/`），并在处理请求前删除 `auth` 字段，归档请求和响应都不保留令牌。`reviewer` 仍然只是自述字段，不等于令牌认证；令牌认证只证明请求持有该项目的令牌，不证明请求由特定的人或聊天发出。丢失令牌后用 `muserquest pm token <project>` 轮换；重新初始化已注册项目不会轮换令牌。未提供令牌或令牌错误会得到 `error` 响应，不执行动作。已有项目升级后若尚未配置令牌，运行 `muserquest pm token <project>` 或重新 `init` 生成令牌。
- **Worker 隔离。** 新项目默认 `worker_sandbox: "required"`。macOS 对所有 Worker **及验收命令**启用 `sandbox-exec`：阻止写入当前项目根（worktree 与其私有 Git 目录除外）、其他已注册项目、`MUSERQUEST_HOME`、shell 启动文件、`~/.local/bin` 和 LaunchAgents；阻止读取当前项目状态（worktree 与其私有 Git 目录除外）、其他已注册项目、`MUSERQUEST_HOME` 和常见凭据目录。Linux 使用 `bubblewrap`（`bwrap`）：只读根，仅工作树、私有 Git 目录和必要的 Worker 状态目录可写，并隐藏 MuserQuest 状态、其他项目和常见凭据目录。Windows 与其他平台必须配置 `worker_sandbox_command` 接入容器/VM，否则任务被拒绝；外部包装器的隔离强度由用户配置负责。旧项目保留 `auto`/`off`，不会自动升级。网络以及上述之外的其他路径读写通常仍开放，这不是完整系统沙箱；处理不受信任的代码时使用容器、虚拟机或独立系统账号。
- **仓库跟踪的请求不会处理。** `.muserquest/pm/requests/` 中被 Git 跟踪的请求文件会被移到项目目录下的 `.muserquest.quarantine-<时间>/` 并跳过；仓库也不能通过提交 `agent_commands`、`worker_sandbox` 或 `worker_sandbox_command` 改变 Worker 行为（项目配置中的这些字段只在文件未被 Git 跟踪时生效）。
- 请求、任务 prompt、审查 note 都会被保存；审查包还会包含 Worker 输出的末尾片段。**不要在这些位置写入密码、API Key、回调令牌或其他秘密。** 需要秘密时由本机环境或 Worker 自己读取，不要把值放进协议。
- 一次性回调令牌由 Bridge 生成，只保存在任务记录和 `.muserquest/callbacks/<task-id>.json` 中。v1 的响应、状态快照和审查包都不会返回该令牌，任务请求也不能设置它。不要在聊天、邮件或任务正文里复制或改名转发原始令牌。
- PM 请求令牌是 bearer 凭证，只应保存在用户的项目侧聊上下文中。不要写入任务、审查 note、日志、代码仓库或公开聊天，也不要让 Worker 读取。项目侧聊不要把令牌写进它创建的临时文件或摘要。
- 项目侧聊只能写 `pm/requests/`，**不要直接修改** `.muserquest/queue/`、`running/`、`results/`、`callbacks/`，也不要修改结果里的 `status`、`review`、`merged_commit` 等字段。所有状态变化必须经过请求或 CLI。

## 3. 请求通用格式

一个请求是一份 UTF-8 JSON，文件名为 `<request-id>.json`：

```json
{
  "api_version": 1,
  "request_id": "req-20261228-001",
  "action": "dispatch",
  "auth": "<PM_TOKEN>"
}
```

| 字段 | 要求 |
|---|---|
| `api_version` | 当前为 `1`；提供时必须等于 `1` |
| `request_id` | 必须存在，且与文件名去掉 `.json` 后完全一致；只能包含字母、数字、点、下划线和连字符，以字母或数字开头，最长 64，且不能包含 `..` |
| `action` | `dispatch`、`review`、`merge` 或 `cancel` |
| `auth` | **必填。** 用户提供的项目 PM 令牌；Bridge 只保存哈希并在校验前立即删除该字段 |

写文件时优先先写临时文件（例如 `<request-id>.json.tmp`），再重命名为 `<request-id>.json`。如果工具只能直接写文件，也可以直接写；Bridge 发现 JSON 不完整时会把它留在 `requests/`，下个周期再试，不会把半份文件当成有效请求。

收件箱只接受普通文件；符号链接或其他非普通对象会被忽略，不读取其目标文件，也不会生成响应。

`auth` 是顶层字段，每个请求都必须携带，不能放在任务对象里，也不能从项目文件、环境变量或 Worker 输出中推断。项目侧聊从用户处获得令牌，并在自己的请求中填写；不要自行读取 `pm-auth` 记录（其中只有哈希）。令牌错误时请求会得到 `status: "error"` 响应并归档，但不会执行任何动作，归档内容也不含 `auth`。

### 幂等与重试

- 同一个 `request_id` 只会执行一次。已有响应后，再次出现同名请求会被归档，不产生新的动作。
- 不要用同一个 `request_id` 提交不同内容。需要重试时，先修正问题，再使用新的 `request_id`。
- 有效 JSON 但字段错误会得到 `status: "error"` 响应，请求仍会进入 `processed/`。修正后必须用新的请求 id 重试。
- 无效 JSON 不会得到响应，也不会被归档；修正该文件后可继续处理。
- 请求处理按文件名顺序逐个执行。一个请求内已经发生的状态变化不会因为响应报错自动回滚。

## 4. 处理时机与响应

Bridge 在 `muserquest bridge daemon` 的每个轮询周期处理所有已注册项目的 PM 请求；`muserquest run-once <project>` 也会先处理 PM 请求，再尝试领取一个任务。`muserquest init` 会创建上述目录。

响应写到 `responses/<request-id>.json`：

```json
{
  "api_version": 1,
  "request_id": "req-20261228-001",
  "action": "dispatch",
  "status": "ok",
  "message": "ok",
  "completed_at": "2026-12-28T23:59:00Z",
  "result": {}
}
```

`status` 只有 `ok` 或 `error`。`error` 时 `message` 说明具体校验或执行失败原因，`result` 可能仍包含已经记录的动作（例如审查拒绝已写入但返工入队失败）。

## 5. `dispatch`

```json
{
  "api_version": 1,
  "request_id": "req-20261228-002",
  "action": "dispatch",
  "auth": "<PM_TOKEN>",
  "tasks": [
    {
      "id": "T-001",
      "title": "修复登录按钮",
      "prompt": "只修改登录页按钮禁用状态，补充测试。不要改接口和数据结构。",
      "agent": "codex",
      "model": "gpt-6.2-sol",
      "effort": "medium",
      "timeout_seconds": 1800,
      "allowed_paths": ["src/login/", "tests/login/"],
      "forbidden": ["不要修改授权逻辑", "不要提交密钥"],
      "acceptance_commands": ["npm test -- login"],
      "depends_on": ["T-000"],
      "dry_run": false
    }
  ]
}
```

`tasks` 必须是非空数组。每个任务对象只允许以下字段；出现 `status`、`review`、`reviewed_by`、`callback_token`、`merged_commit` 等运行时字段会直接得到错误响应，整个批次不入队：

| 字段 | 说明 |
|---|---|
| `id` | **必填。** 稳定、唯一的任务 id；格式同 `request_id`。队列、运行中或历史结果里已有的 id 不能复用 |
| `title` | 标题，默认 `Untitled task` |
| `prompt` | **必填。** 给 Worker 的任务说明 |
| `agent` | Worker；省略时使用项目配置的默认 Worker |
| `model` | 模型；省略时，若任务 Worker 与项目默认 Worker 相同则使用项目 `default_model`，否则使用该 Worker 内置默认 |
| `effort` | `low` / `medium` / `high` / `xhigh` / `max`，默认 `medium` |
| `timeout_seconds` | 1–86400；省略时使用项目 `max_task_seconds`，否则 3600 |
| `allowed_paths` | 允许修改的项目内相对路径；不填表示不限制 |
| `forbidden` | 写入 Worker prompt 的禁止事项 |
| `acceptance_commands` | Bridge 在 worktree 中运行的验收命令，可引用该项目自己的测试命令 |
| `depends_on` | 依赖的任务 id；依赖达到 `merged` 后才领取。可以是已有任务或同批任务 |
| `dry_run` | `true` 时不调用 Worker，只验证队列和 worktree |

批次内 id 不能重复，依赖必须已经存在或也在本批次中，且整个依赖图不能有环。任何一项失败都不会写入队列文件。成功响应只返回任务摘要：

```json
{
  "status": "ok",
  "message": "ok",
  "result": {
    "tasks": [
      {
        "id": "T-001",
        "title": "修复登录按钮",
        "status": "queued",
        "agent": "codex",
        "model": "gpt-6.2-sol",
        "depends_on": []
      }
    ]
  }
}
```

已存在的 id（包括已合并或已失败的历史任务）不能通过 PM 重新派工；需要新任务请使用新的 id。CLI 的 `enqueue --depends-on` 仍允许前向引用尚未出现的依赖，PM 协议的 `dispatch` 则要求依赖已知，以便在领取前就发现无法完成的依赖。

## 6. `review`

```json
{
  "api_version": 1,
  "request_id": "req-20261228-003",
  "action": "review",
  "auth": "<PM_TOKEN>",
  "task_id": "T-001",
  "decision": "approve",
  "note": "验收通过，改动符合范围。",
  "reviewer": "Muse project chat"
}
```

拒绝并要求自动返工时：

```json
{
  "api_version": 1,
  "request_id": "req-20261228-004",
  "action": "review",
  "auth": "<PM_TOKEN>",
  "task_id": "T-001",
  "decision": "reject",
  "note": "登录按钮在禁用状态下仍可点击，请修复并补充边界测试。",
  "rework": true,
  "reviewer": "Muse project chat"
}
```

字段：

| 字段 | 说明 |
|---|---|
| `task_id` | 必填，已有结果的任务 id |
| `decision` | `approve` 或 `reject`（也接受 `approved` / `rejected`） |
| `note` | 审查意见；会写入结果和审查包 |
| `reviewer` | 审查者名称（自述字段，不做身份认证），默认 `MuserQuest` |
| `rework` | 布尔值；只能与 `reject` 一起使用 |
| `merge` | 布尔值；只能与 `approve` 一起使用。审查通过后立即调用同一套合并校验，减少一次请求写入 |
| `cleanup` | 布尔值；与 `merge` 一起使用时控制合并后是否清理任务 worktree 和分支，默认 `false` |

只有 `needs_review` 或 `approved` 可以审查。`acceptance_failed`、`failed`、`cancelled`、`scope_violation`、`merged` 等状态不能直接审查；请重新派工或在需要时取消任务。

- `approve` 记录当前代码指纹并将状态设为 `approved`。指纹包含任务分支头、worktree 未提交改动和未跟踪文件内容。审查后任何代码变化都会让审批失效，必须重新审查。
- `reject` 将状态设为 `rejected`。它不会自动删除 worktree 或日志。
- `reject` + `rework: true` 会在原结果之外创建一个新的返工任务，原任务保持 `rejected`。返工任务沿用原 prompt、`allowed_paths`、`forbidden`、`acceptance_commands`、`agent`、`model`、`effort`、`timeout_seconds`，并附上审查意见；它不继承原任务的 `depends_on`。返工任务有 Bridge 生成的新 id，`rework_of` 指向直接父任务，`rework_round` 递增。
- 自动返工最多 3 轮。达到上限后，拒绝仍会记录，但返工不会入队，响应为 `status: "error"`，并带有 `rework_error`。

如果项目规则允许审查通过后直接合并，可以在 `approve` 请求中加入 `"merge": true`：

```json
{
  "api_version": 1,
  "request_id": "req-20261228-006",
  "action": "review",
  "auth": "<PM_TOKEN>",
  "task_id": "T-001",
  "decision": "approve",
  "note": "验收通过，改动符合范围。",
  "reviewer": "Muse project chat",
  "merge": true,
  "cleanup": false
}
```

`merge` 不能与 `reject` 一起使用。Bridge 会先记录 `approved`，再执行与独立 `merge` 请求完全相同的分支、审查指纹、验收、范围和冲突检查。成功时 `result.to_status` 仍是 `approved`（这是审查决定的流转），并增加 `merge_requested: true`、`merge_status: "merged"`、`merged_commit`、`base_branch` 和 `cleanup`。合并失败时响应为 `error`，但批准记录已经保存；`result` 中会有 `to_status: "approved"` 和 `merge_error`，修正问题后使用新的 `merge` 请求继续，不要重复审批或复用失败请求 id。

响应 `result` 包含 `task_id`、`from_status`、`to_status`、`decision`、`reviewer`、`fingerprint`（通过时）、`rework_task_id`（返工时）和 `rework_round` 等字段。通过示例：

```json
{
  "status": "ok",
  "message": "ok",
  "result": {
    "task_id": "T-001",
    "from_status": "needs_review",
    "to_status": "approved",
    "decision": "approved",
    "reviewer": "Muse project chat",
    "reviewed_at": "2026-12-29T00:05:00Z",
    "fingerprint": "…"
  }
}
```

## 7. `merge`

```json
{
  "api_version": 1,
  "request_id": "req-20261228-005",
  "action": "merge",
  "auth": "<PM_TOKEN>",
  "task_id": "T-001",
  "cleanup": true
}
```

`cleanup: true` 会在合并成功后删除任务 worktree 与分支。`merge` 只有在以下条件全部满足时才执行：

1. 任务状态是 `approved`；
2. 存在 `decision: "approved"` 的审查记录，且当前代码指纹与审查时一致；
3. 验收没有失败、没有范围违规；
4. 主工作区在默认分支上且没有未提交改动，任务分支合法且存在；
5. 临时 worktree 试合并无冲突。

成功结果的 `result` 包含 `task_id`、`base_branch`、`merged_commit`、`cleanup`、`status: "merged"`。失败响应为 `error`，不会留下半合并状态；任务在合并失败时仍是 `approved`，可修复后重试（若代码在批准后发生变化，必须重新审查）。

### 取消（`cancel`）

用于取消排队、被依赖阻塞或正在运行的任务：

```json
{
  "api_version": 1,
  "request_id": "req-20261228-007",
  "action": "cancel",
  "auth": "<PM_TOKEN>",
  "task_id": "T-002"
}
```

- `queued` / `blocked` 任务会离开队列，写入 `cancelled` 结果并保留日志与审查包；
- `running` 任务会先设置取消标记，再终止 Worker 进程组并等待或补写 `cancelled` 结果；worktree 和日志保留供排查；
- 已经处于 `cancelled` 时仍返回 `status: "ok"`，`result.already_cancelled` 为 `true`；
- 已进入 `needs_review`、`approved`、`merged`、`rejected` 等结果状态的任务不能取消，响应为 `error` 且不改变结果。

`result` 包含 `task_id`、`status: "cancelled"`、`from_status`（`queued` / `blocked` / `running`）以及重复取消时的 `already_cancelled`。取消不会删除工作树或分支；需要清理时由用户另行处理。

## 8. 状态快照与审查包

### `status.json`

由 Bridge 自动生成，不包含 prompt、日志正文或令牌：

```json
{
  "api_version": 1,
  "project": "/path/to/project",
  "generated_at": "2026-12-29T00:00:00Z",
  "default_worker": "opencode",
  "default_model": "opencode/deepseek-v4.1-flash-free",
  "model_catalog": "/path/to/project/.muserquest/pm/models.json",
  "model_catalog_generated_at": "2026-12-29T00:00:00Z",
  "task_count": 2,
  "counts": {"needs_review": 1, "merged": 1},
  "pending_requests": 0,
  "processing_requests": 0,
  "tasks": [
    {
      "id": "T-001",
      "title": "修复登录按钮",
      "status": "needs_review",
      "agent": "codex",
      "model": "gpt-6.2-sol",
      "effort": "medium",
      "source": "result",
      "review_packet": "/path/to/project/.muserquest/pm/reviews/T-001.json",
      "result_file": "/path/to/project/.muserquest/results/T-001.json"
    }
  ],
  "recent_events": []
}
```

每个任务包含当前状态、来源（`queue` / `running` / `result`）、依赖、返工信息和审查决定；存在审查包时会给出路径。有依赖且尚未终态的任务带 `dependency_state`（`ready`、`waiting:<dep>` 或 `blocked:<dep>`，包含返工链判断）；终态任务（例如已 `merged`）不再保留可能过期的依赖状态。阻塞任务带 `blocked_reason`。

为帮助侧聊区分“等待原始任务”与“等待返工链”，`status.json` 还会给出：

- 下游任务的 `waiting_rework_task`：`dependency_state` 为 `waiting:<dep>` 且该依赖正由某个返工任务推进时，给出当前返工任务 id；
- 已被拒绝但仍在返工中的原任务带 `rework_in_progress`；返工链已有合并结果时带 `superseded_by`，值为已合并的返工任务 id。

`pending_requests` 是仍在 `requests/` 的数量，`processing_requests` 是已领取但尚无响应的数量。若响应文件尚未出现，先确认 Bridge 是否在运行，而不是重复写入同一请求。

### `models.json`

用户或主会话运行 `muserquest models <project>` 后生成，供项目侧聊选择任务级 `agent` / `model`。它不是 Bridge 自动探测的结果，命令执行时才调用已安装 Worker 的模型发现接口，因此可能较慢，也可能需要对应 CLI 已登录。

```json
{
  "api_version": 1,
  "project": "/path/to/project",
  "generated_at": "2026-12-29T00:00:00Z",
  "default_worker": "opencode",
  "default_model": "opencode/deepseek-v4.1-flash-free",
  "workers": [
    {
      "worker": "opencode",
      "label": "OpenCode",
      "installed": true,
      "discovery_supported": true,
      "complete": true,
      "suggested_default": "opencode/deepseek-v4.1-flash-free",
      "models": [
        {"id": "opencode/deepseek-v4.1-flash-free", "current": true}
      ]
    }
  ]
}
```

- `complete: true` 表示该 Worker 的自动发现成功且列表可用；`false` 表示未安装、探测失败或只是已使用/建议模型回退。
- `discovery_error` 给出失败或限制原因。自定义 CLI 的 `discovery_supported` 为 `false`，不会自动枚举模型。
- 模型在 CLI 目录中可见不等于当前账号一定有调用权限；实际失败会反映在任务结果和日志中。
- `status.json` 存在模型目录时才会给出 `model_catalog` 和 `model_catalog_generated_at`。目录可能过时，派工前应查看 `generated_at`；需要更新时由用户重新运行命令。

### `reviews/<task-id>.json`

Worker 写入结果或任务被取消时自动生成；审查和合并后会刷新状态。它包含：

- 任务 id、标题、状态、Worker / 模型 / effort；
- 原 prompt、`allowed_paths`、`forbidden`、验收命令与验收结果；
- 改动文件、`diff_stat`、范围违规、错误、日志路径、结果文件路径；
- 任务分支与 worktree 路径；
- `agent_output`（Worker 输出的末尾片段，若有）；
- `rework_of`、`rework_round`；
- 审查记录（`review`）以及合并后的 `merged_commit` / `merged_at`（若已发生）；
- `review_required`（仅状态为 `needs_review` 时为 `true`）。

审查包不含回调令牌，但它可能包含 prompt 和代码/日志内容。它是**本地审查材料**，不要把整份内容粘贴到邮件或可转发聊天。真正完整的日志与结果仍在 `.muserquest/logs/`、`.muserquest/results/`，需要时在已授权目录中读取。

## 9. 状态机

```text
queued ──领取──> running ──验收通过──> needs_review ──approve──> approved ──merge──> merged
  │                 │                    │                          │
  │                 ├──验收失败──────────┴──> acceptance_failed     └──reject──> rejected
  │                 ├──失败──────────────────> failed
  │                 ├──越界──────────────────> scope_violation
  │                 └──取消──────────────────> cancelled
  │
  ├──取消──> cancelled
  ├──任务文件无法通过校验──> failed
  └──依赖已终态且未合并──> blocked ──取消──> cancelled
                                  └──依赖重新等待或合并──> queued
```

`rejected` 是原任务的终态；返工会创建一条以该任务为父的新任务。`approved` 在代码变化后可以重新审查为 `approved` 或 `rejected`。`merge` 失败不改状态。

依赖规则：

- 依赖必须是 `merged` 才能领取下游任务。
- 如果依赖为 `rejected` 但已经有返工任务，依赖视为仍在等待；返工链上出现 `merged` 后，下游任务即可领取。这条规则让“拒绝并自动返工”不会让下游永久卡死。
- 返工链全部结束且没有合并，或者依赖因失败/取消等成为终态，下游会被标记为 `blocked`。Bridge 每次尝试领取任务时都会重新检查 `blocked` 任务的依赖：如果有返工任务出现，或依赖后来变为可等待/已合并，任务会自动回到 `queued`；仍为阻塞状态时继续跳过。也可以手动取消 blocked 任务后重新派工。

Bridge 为 `blocked` 任务写入 `blocked_reason`，`monitor` 和 `status.json` 都会显示。

## 10. 事件日志

`.muserquest/events.jsonl` 以每行一个 JSON 记录状态变化：`at`、`task`、`from`、`to`、`reason`。常见原因包括 `enqueue`、`claimed`、`review by <reviewer>`、`pm dispatch <request-id>`、`rework of <父任务> round <n>`、`dependency ... not merged`、`cancel` 和合并提交哈希。事件日志不记录 prompt、审查 note 或令牌；只应把简短、不含秘密的原因写入 reviewer 等字段。

## 11. CLI 与 PM 的关系

CLI 与 PM 请求使用同一套状态机：

```bash
muserquest review <project> <task-id> --approve --note "…"
muserquest review <project> <task-id> --reject --rework --note "…"
muserquest merge <project> <task-id> [--cleanup]
muserquest cancel <project> <task-id>
muserquest models <project>
muserquest enqueue <project> --depends-on <task-id> …
muserquest run-once <project>
muserquest bridge daemon
muserquest pm status <project>
muserquest pm token <project>
```

CLI 的 `review`、`merge` 也会刷新 `status.json` 与审查包。`pm token` 重新生成并显示一次令牌（旧令牌立即失效），`pm status` 只显示是否已配置。PM 请求是给没有 shell 的项目侧聊的等价入口；两者不要同时对同一任务提交冲突动作。

## 12. 技能文件

仓库里的 `skills/muserquest/SKILL.md` 是给项目侧聊（如 Muse 项目侧聊）的操作说明。源码发布包与手动安装包会包含 `skills/`；用包内安装脚本安装后位于 `~/.muserquest/app/skills/muserquest/SKILL.md`。网页一键安装器当前只下载并安装二进制，不包含该技能文件；需要时从源码仓库或对应平台包获取，并按所用 Side Chat 的技能导入方式提供给它。

## 13. 当前版本不包含

- 通过 PM 协议创建/初始化项目；
- 由 PM 请求直接触发聊天消息或 review/merge 邮件；Worker 进入终态时仍走原有 callback，依赖阻塞会额外发送不含令牌的路由安全邮件，但这些邮件不会主动创建新的 Muse 侧聊回合；
- 自定义 action 或插件回调。

需要扩展 action 时，修改 `pm_coordinator.go` 的 action 分派和对应校验，并遵循“任务请求只能设置允许的任务字段、所有状态变化写事件、响应按 request id 幂等”的约束。
