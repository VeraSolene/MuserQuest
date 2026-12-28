package main

// Coordinator: explicit task state machine, review/approval bound to a
// code fingerprint, automatic rework, dependency scheduling, and an
// append-only event log (.muserquest/events.jsonl).
//
// State machine:
//
//	queued -> running -> needs_review -> approved -> merged
//	                  |               -> rejected (terminal; rework is a new task)
//	                  -> failed / cancelled / acceptance_failed / scope_violation
//	queued -> cancelled / blocked (dependency terminal but not merged)
//
// Dependencies must reach `merged` before a downstream task is claimed:
// approved alone does not put the code on the base branch the downstream
// worktree is created from, so claiming earlier would build on stale code.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var taskTransitions = map[string][]string{
	"":                  {"queued"},
	"queued":            {"running", "cancelled", "blocked"},
	"running":           {"needs_review", "failed", "cancelled", "acceptance_failed", "scope_violation"},
	"needs_review":      {"approved", "rejected"},
	"approved":          {"merged", "approved", "rejected"}, // re-review after code change
	"rejected":          {},
	"merged":            {},
	"failed":            {},
	"cancelled":         {},
	"acceptance_failed": {},
	"scope_violation":   {},
	"blocked":           {"cancelled"},
}

func validTransition(from, to string) bool {
	for _, allowed := range taskTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

func isTerminalStatus(status string) bool {
	switch status {
	case "rejected", "merged", "failed", "cancelled", "acceptance_failed", "scope_violation":
		return true
	}
	return false
}

// ---- event log ----

var eventMu sync.Mutex

func eventsPath(project string) string {
	return filepath.Join(dirsFor(project).base, "events.jsonl")
}

// recordEvent appends one state transition. Only the fields below are
// written — never tokens, passwords, prompts, or review notes.
func recordEvent(project, taskID, from, to, reason string) {
	if !validTransition(from, to) {
		return
	}
	eventMu.Lock()
	defer eventMu.Unlock()
	_ = os.MkdirAll(dirsFor(project).base, 0o755)
	f, err := os.OpenFile(eventsPath(project), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	line, _ := json.Marshal(jsonMap{
		"at": now(), "task": taskID, "from": from, "to": to, "reason": reason,
	})
	_, _ = f.Write(append(line, '\n'))
}

func readEvents(project string, limit int) []jsonMap {
	f, err := os.Open(eventsPath(project))
	if err != nil {
		return nil
	}
	defer f.Close()
	var events []jsonMap
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		var e jsonMap
		if json.Unmarshal(scanner.Bytes(), &e) == nil {
			events = append(events, e)
		}
	}
	if limit > 0 && len(events) > limit {
		events = events[len(events)-limit:]
	}
	return events
}

func renderEvents(project string, limit int) string {
	events := readEvents(project, limit)
	if len(events) == 0 {
		return "暂无事件记录。\n"
	}
	var b strings.Builder
	for _, e := range events {
		fmt.Fprintf(&b, "%s %s %s -> %s", getString(e, "at", ""), getString(e, "task", ""),
			getString(e, "from", "∅"), getString(e, "to", ""))
		if reason := getString(e, "reason", ""); reason != "" {
			fmt.Fprintf(&b, "（%s）", reason)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func cmdEvents(project string, limit int) int {
	project = absPath(project)
	fmt.Print(renderEvents(project, limit))
	return 0
}

// ---- code fingerprint ----

// codeFingerprint hashes the task branch head plus the worktree's
// uncommitted diff and untracked file contents, so any code change
// after approval changes the fingerprint and invalidates the approval.
func codeFingerprint(project string, data jsonMap) string {
	id := getString(data, "id", "")
	branch := getString(data, "branch", "")
	h := sha256.New()
	head := strings.TrimSpace(git(project, 30*time.Second,
		"rev-parse", "--verify", "--quiet", "refs/heads/"+branch).stdout)
	fmt.Fprintf(h, "branch:%s\nhead:%s\n", branch, head)
	worktree := filepath.Join(dirsFor(project).worktrees, id)
	if fileExists(worktree) {
		diff := git(worktree, 60*time.Second, "diff", "HEAD")
		h.Write([]byte(diff.stdout))
		for _, e := range changedEntries(worktree) {
			fmt.Fprintf(h, "entry:%s %s\n", e.code, e.path)
			if e.code == "??" {
				if content, err := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(e.path))); err == nil {
					h.Write(content)
				}
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ---- review / rework ----

const maxReworkRounds = 3

type reviewOptions struct {
	approve, reject, rework bool
	note, reviewer          string
}

func cmdReview(project, id string, o reviewOptions) int {
	project = absPath(project)
	if !validTaskID(id) {
		fmt.Println("任务 id 格式不合法。")
		return 2
	}
	if o.approve == o.reject {
		fmt.Println("review 需要 --approve 或 --reject 之一。")
		return 2
	}
	if o.rework && !o.reject {
		fmt.Println("--rework 只能与 --reject 一起使用。")
		return 2
	}
	dirs := ensureProjectDirs(project)
	data, ok := loadResultMap(project, id)
	if !ok {
		fmt.Printf("任务 %s 没有结果记录，不能审查。\n", id)
		return 1
	}
	status := getString(data, "status", "")
	decision := "approved"
	if o.reject {
		decision = "rejected"
	}
	if !validTransition(status, decision) {
		fmt.Printf("任务 %s 状态为 %s，不能流转到 %s（只有 needs_review/approved 可审查）。\n",
			id, status, decision)
		return 1
	}
	reviewer := firstNonEmpty(o.reviewer, "MuserQuest")
	data["review"] = jsonMap{
		"decision": decision, "note": o.note, "reviewer": reviewer,
		"reviewed_at": now(), "fingerprint": codeFingerprint(project, data),
	}
	data["status"] = decision
	if err := writeJSON(filepath.Join(dirs.results, id+".json"), data); err != nil {
		fmt.Println(err)
		return 1
	}
	recordEvent(project, id, status, decision, "review by "+reviewer)
	notifyEventCallback(project, id, decision, []string{
		"审查者：" + reviewer, "审查意见：" + o.note,
	})
	if o.approve {
		fmt.Printf("任务 %s 已审查通过（approved），可运行 merge 合并。\n", id)
		return 0
	}
	fmt.Printf("任务 %s 已拒绝（rejected）。\n", id)
	if !o.rework {
		return 0
	}
	return enqueueRework(project, data, o.note)
}

// enqueueRework creates the follow-up task for a rejected result,
// carrying the original prompt/scope plus the review note. Rounds are
// capped; exceeding the cap stops loudly instead of looping forever.
func enqueueRework(project string, data jsonMap, note string) int {
	round, _ := toInt(data["rework_round"])
	if round >= maxReworkRounds {
		msg := fmt.Sprintf("任务 %s 已返工 %d 轮，达到上限 %d，不再自动返工，请人工介入。",
			getString(data, "id", ""), round, maxReworkRounds)
		fmt.Println(msg)
		recordEvent(project, getString(data, "id", ""), "rejected", "rejected", "rework limit reached")
		notifyEventCallback(project, getString(data, "id", ""), "rework_limit", []string{msg})
		return 1
	}
	originalPrompt := getString(data, "prompt", "")
	if originalPrompt == "" {
		fmt.Println("原任务结果未记录 prompt（旧版本任务），无法自动返工，请手动 enqueue。")
		return 1
	}
	allowed, _ := toStringSlice(data["allowed_paths"])
	acceptance, _ := toStringSlice(data["acceptance_commands"])
	prompt := originalPrompt + "\n\n【返工要求】上一轮审查未通过，审查意见如下，请针对性修复，不要扩大范围：\n" + note
	raw := jsonMap{
		"title":               fmt.Sprintf("%s（返工%d）", getString(data, "title", "task"), round+1),
		"prompt":              prompt,
		"agent":               getString(data, "agent", ""),
		"model":               getString(data, "model", ""),
		"effort":              getString(data, "effort", "medium"),
		"allowed_paths":       stringsToAny(orEmpty(allowed)),
		"acceptance_commands": stringsToAny(orEmpty(acceptance)),
		"rework_of":           getString(data, "id", ""),
		"rework_round":        round + 1,
	}
	task, err := normalizeTask(raw, project)
	if err != nil {
		fmt.Println("返工任务生成失败：" + err.Error())
		return 1
	}
	task["created_at"] = now()
	task["callback_token"] = newCallbackToken()
	path := filepath.Join(dirsFor(project).queue, task["id"].(string)+".json")
	if err := writeJSON(path, task); err != nil {
		fmt.Println(err)
		return 1
	}
	registerProject(project)
	recordEvent(project, task["id"].(string), "", "queued",
		fmt.Sprintf("rework of %s round %d", getString(data, "id", ""), round+1))
	notifyEventCallback(project, task["id"].(string), "rework_queued", []string{
		fmt.Sprintf("原任务：%s，返工轮次：%d/%d", getString(data, "id", ""), round+1, maxReworkRounds),
		"审查意见：" + note,
	})
	fmt.Printf("返工任务已入队：%s（第 %d/%d 轮，原任务 %s）\n",
		task["id"], round+1, maxReworkRounds, getString(data, "id", ""))
	return 0
}

// ---- dependency scheduling ----

// taskStatusOf resolves a task's current state across queue/running/results.
func taskStatusOf(project, id string) string {
	dirs := dirsFor(project)
	if data, ok := loadResultMap(project, id); ok {
		return getString(data, "status", "")
	}
	if fileExists(filepath.Join(dirs.running, id+".json")) {
		return "running"
	}
	if data, ok := readJSON(filepath.Join(dirs.queue, id+".json"), nil).(jsonMap); ok {
		if getString(data, "status", "") == "blocked" {
			return "blocked"
		}
		return "queued"
	}
	return ""
}

// dependencyState: "ready" (all merged), "waiting", or "blocked:<dep>".
func dependencyState(project string, task jsonMap) string {
	deps, _ := toStringSlice(task["depends_on"])
	for _, dep := range deps {
		status := taskStatusOf(project, dep)
		if status == "merged" {
			continue
		}
		if isTerminalStatus(status) || status == "blocked" {
			return "blocked:" + dep
		}
		return "waiting:" + dep
	}
	return "ready"
}

// markBlocked persists the blocked state on the queued task file,
// records the event, and notifies. The task stays in the queue so
// monitor shows it and cancel can still remove it.
func markBlocked(project, queuePath string, task jsonMap, dep string) {
	if getString(task, "status", "") == "blocked" {
		return
	}
	task["status"] = "blocked"
	task["blocked_reason"] = "依赖任务 " + dep + " 已终态但未合并"
	_ = writeJSON(queuePath, task)
	id := getString(task, "id", "")
	recordEvent(project, id, "queued", "blocked", "dependency "+dep+" not merged")
	notifyEventCallback(project, id, "blocked", []string{
		"依赖任务 " + dep + " 已终态但未合并，下游任务已标记 blocked，不会被领取。",
	})
}

// detectCycle checks whether adding taskID with the given dependencies
// would create a cycle in the project's task graph (queue+running+results).
func detectCycle(project, taskID string, deps []string) bool {
	graph := map[string][]string{}
	dirs := dirsFor(project)
	for _, dir := range []string{dirs.queue, dirs.running, dirs.results} {
		for _, f := range listTaskFiles(dir) {
			data, _ := readJSON(f, jsonMap{}).(jsonMap)
			id := taskIDOf(data, f)
			if d, _ := toStringSlice(data["depends_on"]); len(d) > 0 {
				graph[id] = d
			}
		}
	}
	graph[taskID] = deps
	visited := map[string]int{} // 0 unvisited, 1 in stack, 2 done
	var visit func(string) bool
	visit = func(id string) bool {
		if visited[id] == 1 {
			return true
		}
		if visited[id] == 2 {
			return false
		}
		visited[id] = 1
		for _, dep := range graph[id] {
			if visit(dep) {
				return true
			}
		}
		visited[id] = 2
		return false
	}
	return visit(taskID)
}

// sortedQueueTasks is a small helper for monitor/run-once messages.
func sortedQueueTasks(project string) []jsonMap {
	var out []jsonMap
	for _, f := range listTaskFiles(dirsFor(project).queue) {
		data, _ := readJSON(f, jsonMap{}).(jsonMap)
		out = append(out, data)
	}
	sort.Slice(out, func(i, j int) bool {
		return getString(out[i], "id", "") < getString(out[j], "id", "")
	})
	return out
}
