package main

// PM Coordinator: a per-project local file protocol that lets the
// project-manager agent (Muse side chat) dispatch tasks, submit review
// decisions and request merges without having a local shell.
//
// Files live inside the project, so two projects with the same task ids
// never share a manager inbox:
//
//	<project>/.muserquest/pm/
//	  requests/<request-id>.json     manager writes a request here
//	  processing/<request-id>.json   atomically claimed by Bridge
//	  processed/<request-id>.json    archived request
//	  responses/<request-id>.json    Coordinator result/error
//	  status.json                    generated project snapshot
//	  reviews/<task-id>.json         generated review packet
//
// The manager never edits queue/results/worktrees directly; Bridge
// validates every request, performs the state transition, and returns
// one response per request id. Requests are idempotent by request id.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const pmAPIVersion = 1

func pmRoot(project string) string {
	return filepath.Join(dirsFor(project).base, "pm")
}

func pmRequestsDir(project string) string {
	return filepath.Join(pmRoot(project), "requests")
}

func pmProcessingDir(project string) string {
	return filepath.Join(pmRoot(project), "processing")
}

func pmProcessedDir(project string) string {
	return filepath.Join(pmRoot(project), "processed")
}

func pmResponsesDir(project string) string {
	return filepath.Join(pmRoot(project), "responses")
}

func pmReviewsDir(project string) string {
	return filepath.Join(pmRoot(project), "reviews")
}

func pmStatusPath(project string) string {
	return filepath.Join(pmRoot(project), "status.json")
}

func ensurePMDirs(project string) error {
	if err := ensureStateBase(project); err != nil {
		return err
	}
	if err := ensureStateDir(pmRoot(project), 0o755, true); err != nil {
		return err
	}
	for _, dir := range []string{pmRequestsDir(project), pmProcessingDir(project),
		pmProcessedDir(project), pmResponsesDir(project), pmReviewsDir(project)} {
		if err := ensureStateDir(dir, 0o755, true); err != nil {
			return err
		}
	}
	return nil
}

func recoverPMProcessing(project string) {
	for _, f := range listTaskFiles(pmProcessingDir(project)) {
		base := filepath.Base(f)
		responsePath := filepath.Join(pmResponsesDir(project), base)
		requestPath := filepath.Join(pmRequestsDir(project), base)
		processedPath := filepath.Join(pmProcessedDir(project), base)
		if fileExists(responsePath) {
			_ = os.Rename(f, processedPath)
			continue
		}
		if !fileExists(requestPath) {
			_ = os.Rename(f, requestPath)
		} else {
			// Both copies exist; keep the queued request for a fresh claim
			// and drop the stale processing copy.
			_ = os.Remove(f)
		}
	}
}

func pmResultMap(v any) jsonMap {
	data, err := json.Marshal(v)
	if err != nil {
		return jsonMap{}
	}
	var out jsonMap
	if json.Unmarshal(data, &out) != nil {
		return jsonMap{}
	}
	return out
}

func pmResponse(requestID, action, status, message string, result jsonMap) jsonMap {
	resp := jsonMap{
		"api_version":  pmAPIVersion,
		"request_id":   requestID,
		"action":       action,
		"status":       status,
		"message":      message,
		"completed_at": now(),
	}
	if result != nil {
		resp["result"] = result
	}
	return resp
}

// processPMRequests consumes manager requests for one project. Invalid
// JSON is left in requests/ (it may still be mid-write); valid JSON with
// invalid fields receives an explicit error response. A request id that
// already has a response is never executed twice.
func processPMRequests(project string) int {
	if err := ensurePMDirs(project); err != nil {
		fmt.Fprintf(os.Stderr, tr("无法准备 PM 状态目录 %s：%v\n"), project, err)
		return 0
	}
	if err := validateProjectStateLayout(project); err != nil {
		fmt.Fprintf(os.Stderr, tr("无法检查 PM 状态目录 %s：%v\n"), project, err)
		return 0
	}
	recoverPMProcessing(project)
	processed := 0
	for _, reqPath := range listTaskFiles(pmRequestsDir(project)) {
		base := filepath.Base(reqPath)
		if strings.HasPrefix(base, ".") {
			continue
		}
		// Never follow a symlink or other non-regular object placed in the
		// inbox. The PM protocol is a regular-file contract; rejecting it
		// keeps request parsing from reading files outside the project.
		info, err := os.Lstat(reqPath)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		// A repository must not be able to supply PM requests through
		// Git. Those files are repository-controlled input; quarantine
		// them instead of dispatching, approving or merging anything.
		if isGitTracked(project, filepath.Join(".muserquest", "pm", "requests", base)) {
			if dest, err := quarantineTrackedStateFile(project, reqPath, "pm-requests"); err == nil {
				fmt.Fprintln(os.Stderr, stateQuarantineNotice(tr("PM 请求"), dest))
			} else {
				fmt.Fprintf(os.Stderr, tr("拒绝处理仓库跟踪的 PM 请求 %s（隔离失败：%v）\n"), reqPath, err)
			}
			continue
		}
		id := strings.TrimSuffix(base, ".json")
		if !validTaskID(id) {
			continue
		}
		respPath := filepath.Join(pmResponsesDir(project), base)
		claimPath := filepath.Join(pmProcessingDir(project), base)
		if fileExists(respPath) {
			_ = os.Rename(reqPath, filepath.Join(pmProcessedDir(project), base))
			continue
		}
		if fileExists(claimPath) {
			continue
		}
		if err := os.Rename(reqPath, claimPath); err != nil {
			continue
		}
		raw, ok := readJSON(claimPath, nil).(jsonMap)
		if !ok {
			// Possibly an incomplete write. Put it back for a later tick.
			_ = os.Rename(claimPath, reqPath)
			continue
		}
		action := getString(raw, "action", "")
		auth := getString(raw, "auth", "")
		// The auth field is a bearer secret. Remove it before the request
		// is archived, retried or handled so processed requests, review
		// packets and logs never retain it.
		delete(raw, "auth")
		if err := writeJSON(claimPath, raw); err != nil {
			// Do not leave a claimed file containing the secret behind.
			_ = os.Remove(claimPath)
			fmt.Fprintf(os.Stderr, tr("无法脱敏 PM 请求 %s：%v\n"), base, err)
			continue
		}
		if err := verifyPMAuth(project, auth); err != nil {
			resp := pmResponse(id, action, "error", err.Error(), nil)
			if err := writeJSON(respPath, resp); err != nil {
				continue
			}
			_ = os.Rename(claimPath, filepath.Join(pmProcessedDir(project), base))
			processed++
			continue
		}
		result, err := handlePMRequest(project, id, action, raw)
		status := "ok"
		message := "ok"
		if err != nil {
			status = "error"
			message = err.Error()
		}
		resp := pmResponse(id, action, status, message, result)
		if err := writeJSON(respPath, resp); err != nil {
			// Keep the claimed request for crash recovery instead of
			// silently losing it.
			continue
		}
		_ = os.Rename(claimPath, filepath.Join(pmProcessedDir(project), base))
		processed++
	}
	writePMStatus(project)
	return processed
}

func handlePMRequest(project, requestID, action string, raw jsonMap) (jsonMap, error) {
	if contentID := getString(raw, "request_id", ""); contentID != requestID {
		return nil, fmt.Errorf(tr("request_id 缺失或与文件名不一致（应为 %s）"), requestID)
	}
	if v, exists := raw["api_version"]; exists {
		if n, ok := toInt(v); !ok || n != pmAPIVersion {
			return nil, fmt.Errorf(tr("api_version 必须是 %d"), pmAPIVersion)
		}
	}
	switch action {
	case "dispatch":
		return pmDispatch(project, requestID, raw)
	case "review":
		return pmReview(project, raw)
	case "merge":
		return pmMerge(project, raw)
	case "cancel":
		return pmCancel(project, raw)
	case "":
		return nil, fmt.Errorf(tr("缺少 action（支持 dispatch/review/merge/cancel）"))
	default:
		return nil, fmt.Errorf(tr("未知 action：%s（支持 dispatch/review/merge/cancel）"), action)
	}
}

// pmTaskFields is the subset of task fields a manager may set. Bridge
// controls status, review records, tokens and all runtime fields.
var pmTaskFields = []string{
	"id", "title", "prompt", "agent", "model", "effort", "timeout_seconds",
	"allowed_paths", "forbidden", "acceptance_commands", "depends_on", "dry_run",
}

func pmDispatch(project, requestID string, raw jsonMap) (jsonMap, error) {
	rawTasks, ok := raw["tasks"].([]any)
	if !ok || len(rawTasks) == 0 {
		return nil, fmt.Errorf(tr("dispatch 需要非空 tasks 数组"))
	}
	var tasks []jsonMap
	extraDeps := map[string][]string{}
	seen := map[string]bool{}
	for idx, item := range rawTasks {
		itemMap, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf(tr("tasks[%d] 必须是对象"), idx)
		}
		if getString(itemMap, "id", "") == "" {
			return nil, fmt.Errorf(tr("tasks[%d] 缺少 id（PM 派工必须显式指定稳定任务 id）"), idx)
		}
		filtered := jsonMap{}
		for field := range itemMap {
			allowed := false
			for _, name := range pmTaskFields {
				if field == name {
					allowed = true
					break
				}
			}
			if !allowed {
				return nil, fmt.Errorf(tr("tasks[%d] 包含不允许的字段：%s"), idx, field)
			}
		}
		for _, field := range pmTaskFields {
			if v, exists := itemMap[field]; exists {
				filtered[field] = v
			}
		}
		task, err := normalizeTask(filtered, project)
		if err != nil {
			return nil, fmt.Errorf("tasks[%d]：%w", idx, err)
		}
		id := task["id"].(string)
		if seen[id] || taskStatusOf(project, id) != "" {
			return nil, fmt.Errorf(tr("任务 id 已存在：%s"), id)
		}
		seen[id] = true
		task["created_at"] = now()
		task["callback_token"] = newCallbackToken()
		deps, _ := toStringSlice(task["depends_on"])
		extraDeps[id] = deps
		tasks = append(tasks, task)
	}
	// Validate dependencies across existing tasks and this batch before
	// writing anything. Unknown dependencies would otherwise wait forever.
	graph := dependencyGraph(project, extraDeps)
	for _, task := range tasks {
		id := task["id"].(string)
		deps, _ := toStringSlice(task["depends_on"])
		for _, dep := range deps {
			if _, exists := graph[dep]; !exists {
				return nil, fmt.Errorf(tr("任务 %s 的依赖不存在：%s"), id, dep)
			}
		}
		if graphHasCycle(graph, id) {
			return nil, fmt.Errorf(tr("任务 %s 的依赖存在循环"), id)
		}
	}
	dirs, err := ensureProjectDirs(project)
	if err != nil {
		return nil, fmt.Errorf(tr("项目状态目录不安全，拒绝派工：%w"), err)
	}
	var written []string
	for _, task := range tasks {
		path := filepath.Join(dirs.queue, task["id"].(string)+".json")
		if err := writeJSON(path, task); err != nil {
			for _, p := range written {
				_ = os.Remove(p)
			}
			return nil, err
		}
		written = append(written, path)
	}
	registerProject(project)
	views := make([]any, 0, len(tasks))
	for _, task := range tasks {
		id := task["id"].(string)
		recordEvent(project, id, "", "queued", "pm dispatch "+requestID)
		deps, _ := toStringSlice(task["depends_on"])
		views = append(views, jsonMap{
			"id": id, "title": getString(task, "title", ""),
			"status": "queued", "agent": getString(task, "agent", ""),
			"model": getString(task, "model", ""), "depends_on": stringsToAny(deps),
		})
	}
	return jsonMap{"tasks": views}, nil
}

func pmReview(project string, raw jsonMap) (jsonMap, error) {
	id := getString(raw, "task_id", "")
	if !validTaskID(id) {
		return nil, fmt.Errorf(tr("task_id 缺失或格式不合法"))
	}
	decision := strings.ToLower(getString(raw, "decision", ""))
	opts := reviewOptions{
		note:     getString(raw, "note", ""),
		reviewer: firstNonEmpty(getString(raw, "reviewer", ""), "MuserQuest"),
	}
	switch decision {
	case "approve", "approved":
		opts.approve = true
	case "reject", "rejected":
		opts.reject = true
	default:
		return nil, fmt.Errorf(tr("decision 必须是 approve 或 reject"))
	}
	if rework, _ := raw["rework"].(bool); rework {
		if !opts.reject {
			return nil, fmt.Errorf(tr("rework 只能与 reject 一起使用"))
		}
		opts.rework = true
	}
	mergeAfterApprove, _ := raw["merge"].(bool)
	if mergeAfterApprove && !opts.approve {
		return nil, fmt.Errorf(tr("merge 只能与 approve 一起使用"))
	}
	cleanup, _ := raw["cleanup"].(bool)
	outcome, err := applyReview(project, id, opts)
	result := pmResultMap(outcome)
	if err != nil {
		return result, err
	}
	if mergeAfterApprove {
		merged, mergeErr := mergeTask(project, id, cleanup)
		result["merge_requested"] = true
		if mergeErr != nil {
			// The approval itself is already durable. Keep that outcome
			// visible so the caller can issue a fresh merge request after
			// fixing the reported merge problem.
			result["merge_error"] = mergeErr.Error()
			return result, mergeErr
		}
		result["merge_status"] = merged.Status
		result["base_branch"] = merged.BaseBranch
		result["merged_commit"] = merged.MergedCommit
		result["cleanup"] = merged.Cleanup
	}
	return result, nil
}

func pmMerge(project string, raw jsonMap) (jsonMap, error) {
	id := getString(raw, "task_id", "")
	if !validTaskID(id) {
		return nil, fmt.Errorf(tr("task_id 缺失或格式不合法"))
	}
	cleanup, _ := raw["cleanup"].(bool)
	out, err := mergeTask(project, id, cleanup)
	if err != nil {
		return nil, err
	}
	return pmResultMap(out), nil
}

// pmCancel cancels a queued, blocked or running task through the same
// coordinator logic used by the CLI. Unlike CLI cancel it returns a
// structured outcome and is safe to retry for an already-cancelled task.
func pmCancel(project string, raw jsonMap) (jsonMap, error) {
	id := getString(raw, "task_id", "")
	if !validTaskID(id) {
		return nil, fmt.Errorf(tr("task_id 缺失或格式不合法"))
	}
	outcome, err := cancelTask(project, id)
	if err != nil {
		return nil, err
	}
	return pmResultMap(outcome), nil
}

// writePMStatus refreshes the manager-readable project snapshot. It
// never includes prompts, tokens, credentials or raw logs.
func writePMStatus(project string) {
	if err := ensurePMDirs(project); err != nil {
		return
	}
	if err := validateProjectStateLayout(project); err != nil {
		return
	}
	views := map[string]jsonMap{}
	for _, source := range []struct {
		dir, kind string
	}{
		{dirsFor(project).queue, "queue"},
		{dirsFor(project).running, "running"},
		{dirsFor(project).results, "result"},
	} {
		for _, f := range listTaskFiles(source.dir) {
			data, _ := readJSON(f, jsonMap{}).(jsonMap)
			id := taskIDOf(data, f)
			if id == "" {
				continue
			}
			status := getString(data, "status", "")
			switch source.kind {
			case "queue":
				status = firstNonEmpty(status, "queued")
			case "running":
				status = "running"
			}
			view := jsonMap{
				"id": id, "title": getString(data, "title", ""),
				"status": status,
				"agent":  getString(data, "agent", ""), "model": getString(data, "model", ""),
				"effort": getString(data, "effort", ""), "source": source.kind,
			}
			if deps, _ := toStringSlice(data["depends_on"]); len(deps) > 0 {
				view["depends_on"] = stringsToAny(deps)
				// Once a task is terminal its dependency state is no longer
				// actionable. In particular, a merged task must not keep a
				// stale "ready" marker forever.
				if !isTerminalStatus(status) {
					state := dependencyState(project, data)
					view["dependency_state"] = state
					if dep, ok := strings.CutPrefix(state, "waiting:"); ok {
						if reworkID := activeReworkTask(project, dep); reworkID != "" {
							view["waiting_rework_task"] = reworkID
						}
					}
				}
			}
			if reason := getString(data, "blocked_reason", ""); reason != "" {
				view["blocked_reason"] = reason
			}
			if reworkOf := getString(data, "rework_of", ""); reworkOf != "" {
				view["rework_of"] = reworkOf
			}
			if status == "rejected" {
				if mergedID := mergedReworkTask(project, id); mergedID != "" {
					view["superseded_by"] = mergedID
				} else if activeID := activeReworkTask(project, id); activeID != "" {
					view["rework_in_progress"] = activeID
				}
			}
			if n, ok := toInt(data["rework_round"]); ok && n > 0 {
				view["rework_round"] = n
			}
			if review, _ := data["review"].(jsonMap); review != nil {
				view["review_decision"] = getString(review, "decision", "")
				view["reviewed_at"] = getString(review, "reviewed_at", "")
			}
			if fileExists(filepath.Join(pmReviewsDir(project), id+".json")) {
				view["review_packet"] = filepath.Join(pmReviewsDir(project), id+".json")
			}
			if source.kind == "result" {
				view["result_file"] = f
			}
			views[id] = view
		}
	}
	ids := make([]string, 0, len(views))
	for id := range views {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	tasks := make([]any, 0, len(ids))
	counts := jsonMap{}
	for _, id := range ids {
		v := views[id]
		tasks = append(tasks, v)
		status := getString(v, "status", "")
		n, _ := toInt(counts[status])
		counts[status] = n + 1
	}
	pending, _ := filepath.Glob(filepath.Join(pmRequestsDir(project), "*.json"))
	processing, _ := filepath.Glob(filepath.Join(pmProcessingDir(project), "*.json"))
	cfg := loadProjectConfigRaw(project)
	status := jsonMap{
		"api_version":         pmAPIVersion,
		"project":             project,
		"generated_at":        now(),
		"default_worker":      getString(cfg, "agent", ""),
		"default_model":       getString(cfg, "default_model", ""),
		"task_count":          len(tasks),
		"counts":              counts,
		"pending_requests":    len(pending),
		"processing_requests": len(processing),
		"tasks":               tasks,
		"recent_events":       jsonMapsToAny(readEvents(project, 20)),
	}
	if inventory, ok := readJSON(modelInventoryPath(project), nil).(jsonMap); ok {
		status["model_catalog"] = modelInventoryPath(project)
		status["model_catalog_generated_at"] = getString(inventory, "generated_at", "")
	}
	_ = writeJSON(pmStatusPath(project), status)
}

func jsonMapsToAny(in []jsonMap) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

// writeReviewPacket creates a manager-readable summary after a worker
// result is written. It deliberately omits callback tokens and raw logs.
func writeReviewPacket(project string, task jsonMap, result taskResult) {
	id := result.ID
	if !validTaskID(id) {
		return
	}
	dirs := dirsFor(project)
	if err := ensurePMDirs(project); err != nil {
		return
	}
	if err := validateProjectStateLayout(project); err != nil {
		return
	}
	packet := jsonMap{
		"api_version":         pmAPIVersion,
		"task_id":             id,
		"project":             project,
		"title":               result.Title,
		"status":              result.Status,
		"agent":               result.Agent,
		"model":               result.Model,
		"effort":              result.Effort,
		"branch":              result.Branch,
		"worktree":            result.Worktree,
		"prompt":              getString(task, "prompt", ""),
		"allowed_paths":       orEmpty(result.AllowedPaths),
		"forbidden":           orEmpty(result.Forbidden),
		"acceptance_commands": stringsToAny(orEmpty(result.AcceptanceCommands)),
		"timeout_seconds":     result.TimeoutSeconds,
		"acceptance":          result.Acceptance,
		"changed_files":       orEmpty(result.ChangedFiles),
		"diff_stat":           result.DiffStat,
		"scope_violations":    []string{},
		"error":               result.Error,
		"log":                 result.Log,
		"result_file":         filepath.Join(dirs.results, id+".json"),
		"review_required":     result.Status == "needs_review",
		"rework_of":           result.ReworkOf,
		"rework_round":        result.ReworkRound,
		"depends_on":          stringsToAny(orEmpty(result.DependsOn)),
		"generated_at":        now(),
	}
	if result.ScopeViolations != nil {
		packet["scope_violations"] = orEmpty(*result.ScopeViolations)
	}
	if result.AgentOutput != nil {
		packet["agent_output"] = *result.AgentOutput
	}
	if result.Review != nil {
		packet["review"] = result.Review
	}
	if result.MergedCommit != "" {
		packet["merged_commit"] = result.MergedCommit
		packet["merged_at"] = result.MergedAt
	}
	_ = writeJSON(filepath.Join(pmReviewsDir(project), id+".json"), packet)
}

// refreshReviewPacket regenerates the packet from the result file after a
// review decision or a merge, so the manager never acts on a stale status.
func refreshReviewPacket(project, id string) {
	if !validTaskID(id) {
		return
	}
	data, ok := loadResultMap(project, id)
	if !ok {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	var result taskResult
	if json.Unmarshal(raw, &result) != nil {
		return
	}
	writeReviewPacket(project, jsonMap{"prompt": result.Prompt}, result)
}
