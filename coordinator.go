package main

// Task lifecycle and review coordination.
//
// State machine:
//
//	queued -> running -> needs_review -> approved -> merged
//	                  |               -> rejected (rework is a new task)
//	                  -> failed / cancelled / acceptance_failed / scope_violation / interrupted
//	queued -> cancelled / blocked
//	queued -> failed (a malformed queue file that cannot be normalized)
//	blocked -> queued (dependency became active again or merged) / cancelled
//
// Review approval is bound to a code fingerprint (branch head + worktree
// diff + untracked file contents). merge refuses to run unless the task
// is approved, the fingerprint still matches, and acceptance/scope checks
// pass. A rejected task can automatically enqueue a bounded rework task.
//
// Dependencies must reach merged before a downstream task is claimed,
// because only merged code is present in the base branch used to create
// a new task worktree.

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
	"queued":            {"running", "failed", "cancelled", "blocked"},
	"running":           {"needs_review", "failed", "cancelled", "acceptance_failed", "scope_violation", "interrupted"},
	"needs_review":      {"approved", "rejected"},
	"approved":          {"merged", "approved", "rejected"},
	"rejected":          {},
	"merged":            {},
	"failed":            {},
	"cancelled":         {},
	"acceptance_failed": {},
	"scope_violation":   {},
	"interrupted":       {},
	"blocked":           {"queued", "cancelled"},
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
	case "rejected", "merged", "failed", "cancelled", "acceptance_failed", "scope_violation", "interrupted":
		return true
	}
	return false
}

// ---- event log ----

var eventMu sync.Mutex

func eventsPath(project string) string {
	return filepath.Join(dirsFor(project).base, "events.jsonl")
}

// recordEvent appends one state transition. It never writes tokens,
// passwords, prompts or review notes.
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
	line, err := json.Marshal(jsonMap{
		"at": now(), "task": taskID, "from": from, "to": to, "reason": reason,
	})
	if err == nil {
		_, _ = f.Write(append(line, '\n'))
	}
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

// ---- code fingerprint ----

// codeFingerprint hashes the task branch head plus the worktree's
// uncommitted diff and untracked file contents, so any code change after
// approval invalidates the approval.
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

type reviewOutcome struct {
	TaskID       string `json:"task_id"`
	FromStatus   string `json:"from_status"`
	ToStatus     string `json:"to_status"`
	Decision     string `json:"decision"`
	Fingerprint  string `json:"fingerprint,omitempty"`
	Reviewer     string `json:"reviewer,omitempty"`
	Note         string `json:"note,omitempty"`
	ReworkTaskID string `json:"rework_task_id,omitempty"`
	ReworkRound  int    `json:"rework_round,omitempty"`
	ReworkError  string `json:"rework_error,omitempty"`
	ReviewedAt   string `json:"reviewed_at,omitempty"`
}

func cmdReview(project, id string, o reviewOptions) int {
	project = absPath(project)
	if !validTaskID(id) {
		fmt.Println("任务 id 格式不合法。")
		return 2
	}
	outcome, err := applyReview(project, id, o)
	if outcome.ToStatus != "" {
		if outcome.ToStatus == "approved" {
			fmt.Printf("任务 %s 已审查通过（approved），可运行 merge 合并。\n", id)
		} else {
			fmt.Printf("任务 %s 已拒绝（rejected）。\n", id)
		}
		if outcome.ReworkTaskID != "" {
			fmt.Printf("返工任务已入队：%s（第 %d/%d 轮，原任务 %s）\n",
				outcome.ReworkTaskID, outcome.ReworkRound, maxReworkRounds, id)
		}
	}
	if err != nil {
		fmt.Println(err)
		return 1
	}
	return 0
}

// applyReview records a review decision against the current code
// fingerprint. It returns a non-empty outcome.ToStatus when the decision
// itself was recorded, even if an optional rework enqueue failed.
func applyReview(project, id string, o reviewOptions) (reviewOutcome, error) {
	var outcome reviewOutcome
	if o.approve == o.reject {
		return outcome, fmt.Errorf("review 需要 --approve 或 --reject 之一")
	}
	if o.rework && !o.reject {
		return outcome, fmt.Errorf("--rework 只能与 --reject 一起使用")
	}
	dirs := ensureProjectDirs(project)
	data, ok := loadResultMap(project, id)
	if !ok {
		return outcome, fmt.Errorf("任务 %s 没有结果记录，不能审查", id)
	}
	status := getString(data, "status", "")
	decision := "approved"
	if o.reject {
		decision = "rejected"
	}
	if !validTransition(status, decision) {
		return outcome, fmt.Errorf("任务 %s 状态为 %s，不能流转到 %s（只有 needs_review/approved 可审查）",
			id, status, decision)
	}
	reviewer := firstNonEmpty(o.reviewer, "MuserQuest")
	fingerprint := codeFingerprint(project, data)
	reviewedAt := now()
	data["review"] = jsonMap{
		"decision": decision, "note": o.note, "reviewer": reviewer,
		"reviewed_at": reviewedAt, "fingerprint": fingerprint,
	}
	data["status"] = decision
	if err := writeJSON(filepath.Join(dirs.results, id+".json"), data); err != nil {
		return outcome, err
	}
	refreshReviewPacket(project, id)
	recordEvent(project, id, status, decision, "review by "+reviewer)
	outcome = reviewOutcome{
		TaskID: id, FromStatus: status, ToStatus: decision, Decision: decision,
		Fingerprint: fingerprint, Reviewer: reviewer, Note: o.note, ReviewedAt: reviewedAt,
	}
	if o.approve {
		writePMStatus(project)
		return outcome, nil
	}
	if !o.rework {
		writePMStatus(project)
		return outcome, nil
	}
	reworkID, round, err := enqueueRework(project, data, o.note)
	if err != nil {
		outcome.ReworkError = err.Error()
		writePMStatus(project)
		return outcome, err
	}
	outcome.ReworkTaskID = reworkID
	outcome.ReworkRound = round
	writePMStatus(project)
	return outcome, nil
}

// enqueueRework creates the follow-up task for a rejected result,
// carrying the original prompt/scope plus the review note. Rounds are
// capped; exceeding the cap stops loudly instead of looping forever.
func enqueueRework(project string, data jsonMap, note string) (string, int, error) {
	round, _ := toInt(data["rework_round"])
	if round >= maxReworkRounds {
		return "", round, fmt.Errorf("任务 %s 已返工 %d 轮，达到上限 %d，不再自动返工，请人工介入",
			getString(data, "id", ""), round, maxReworkRounds)
	}
	originalPrompt := getString(data, "prompt", "")
	if originalPrompt == "" {
		return "", round, fmt.Errorf("原任务结果未记录 prompt（旧版本任务），无法自动返工，请手动重新派工")
	}
	allowed, _ := toStringSlice(data["allowed_paths"])
	forbidden, _ := toStringSlice(data["forbidden"])
	acceptance, _ := toStringSlice(data["acceptance_commands"])
	if strings.TrimSpace(note) == "" {
		note = "未提供具体审查意见，请依据原任务说明与验收要求定位并修复问题。"
	}
	prompt := originalPrompt + "\n\n【返工要求】上一轮审查未通过，审查意见如下，请针对性修复，不要扩大范围：\n" + note
	raw := jsonMap{
		"title":               fmt.Sprintf("%s（返工%d）", getString(data, "title", "task"), round+1),
		"prompt":              prompt,
		"agent":               getString(data, "agent", ""),
		"model":               getString(data, "model", ""),
		"effort":              getString(data, "effort", "medium"),
		"allowed_paths":       stringsToAny(orEmpty(allowed)),
		"forbidden":           stringsToAny(orEmpty(forbidden)),
		"acceptance_commands": stringsToAny(orEmpty(acceptance)),
		"rework_of":           getString(data, "id", ""),
		"rework_round":        round + 1,
	}
	if timeout, ok := toInt(data["timeout_seconds"]); ok && timeout > 0 {
		raw["timeout_seconds"] = timeout
	}
	task, err := normalizeTask(raw, project)
	if err != nil {
		return "", round, fmt.Errorf("返工任务生成失败：%w", err)
	}
	task["created_at"] = now()
	task["callback_token"] = newCallbackToken()
	path := filepath.Join(dirsFor(project).queue, task["id"].(string)+".json")
	if err := writeJSON(path, task); err != nil {
		return "", round, err
	}
	registerProject(project)
	recordEvent(project, task["id"].(string), "", "queued",
		fmt.Sprintf("rework of %s round %d", getString(data, "id", ""), round+1))
	writePMStatus(project)
	return task["id"].(string), round + 1, nil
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

type reworkLink struct {
	ID       string
	ReworkOf string
}

func allReworkLinks(project string) []reworkLink {
	dirs := dirsFor(project)
	seen := map[string]bool{}
	var links []reworkLink
	for _, dir := range []string{dirs.results, dirs.running, dirs.queue} {
		for _, f := range listTaskFiles(dir) {
			data, _ := readJSON(f, jsonMap{}).(jsonMap)
			id := taskIDOf(data, f)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			links = append(links, reworkLink{ID: id, ReworkOf: getString(data, "rework_of", "")})
		}
	}
	return links
}

// reworkOutcome resolves a task through its rework chain. A rejected
// task's descendant is a fresh task with a new id, but its merged result
// already contains the fix, so anything that depended on the original
// must wait for that chain instead of blocking forever.
func reworkOutcome(project, id string) string {
	links := allReworkLinks(project)
	children := map[string][]string{}
	for _, link := range links {
		if link.ReworkOf != "" {
			children[link.ReworkOf] = append(children[link.ReworkOf], link.ID)
		}
	}
	visited := map[string]bool{}
	var inspect func(string) string
	inspect = func(parent string) string {
		outcome := "blocked"
		for _, child := range children[parent] {
			if visited[child] {
				continue
			}
			visited[child] = true
			switch status := taskStatusOf(project, child); status {
			case "merged":
				return "merged"
			case "queued", "running", "needs_review", "approved":
				outcome = "waiting"
			case "rejected":
				if sub := inspect(child); sub == "merged" {
					return "merged"
				} else if sub == "waiting" {
					outcome = "waiting"
				}
			}
		}
		return outcome
	}
	return inspect(id)
}

// findReworkDescendant walks a task's rework chain and returns the first
// task whose current status matches the supplied predicate.
func findReworkDescendant(project, parent string, match func(string) bool) string {
	children := map[string][]string{}
	for _, link := range allReworkLinks(project) {
		if link.ReworkOf != "" {
			children[link.ReworkOf] = append(children[link.ReworkOf], link.ID)
		}
	}
	visited := map[string]bool{}
	var inspect func(string) string
	inspect = func(id string) string {
		for _, child := range children[id] {
			if visited[child] {
				continue
			}
			visited[child] = true
			status := taskStatusOf(project, child)
			if match(status) {
				return child
			}
			if status == "rejected" {
				if nested := inspect(child); nested != "" {
					return nested
				}
			}
		}
		return ""
	}
	return inspect(parent)
}

func activeReworkTask(project, parent string) string {
	return findReworkDescendant(project, parent, func(status string) bool {
		switch status {
		case "queued", "running", "needs_review", "approved":
			return true
		}
		return false
	})
}

func mergedReworkTask(project, parent string) string {
	return findReworkDescendant(project, parent, func(status string) bool {
		return status == "merged"
	})
}

func dependencyOutcome(project, id string) string {
	status := taskStatusOf(project, id)
	switch {
	case status == "merged":
		return "merged"
	case status == "", status == "queued", status == "running",
		status == "needs_review", status == "approved":
		return "waiting"
	}
	// rejected/failed/cancelled/acceptance_failed/scope_violation/interrupted/blocked:
	// only a rework chain that reaches merged can satisfy the dependency.
	return reworkOutcome(project, id)
}

// dependencyState: "ready" (all dependencies merged or resolved by their
// rework chain), "waiting:<dep>", or "blocked:<dep>".
func dependencyState(project string, task jsonMap) string {
	deps, _ := toStringSlice(task["depends_on"])
	for _, dep := range deps {
		switch dependencyOutcome(project, dep) {
		case "merged":
			continue
		case "waiting":
			return "waiting:" + dep
		default:
			return "blocked:" + dep
		}
	}
	return "ready"
}

// markBlocked persists the blocked state on the queued task file.
func markBlocked(project, queuePath string, task jsonMap, dep string) {
	if getString(task, "status", "") == "blocked" {
		return
	}
	task["status"] = "blocked"
	task["blocked_reason"] = "依赖任务 " + dep + " 已终态但未合并"
	_ = writeJSON(queuePath, task)
	id := getString(task, "id", "")
	recordEvent(project, id, "queued", "blocked", "dependency "+dep+" not merged")
	writePMStatus(project)
	notifyPMBlocked(project, task, dep)
}

func dependencyGraph(project string, extra map[string][]string) map[string][]string {
	graph := map[string][]string{}
	dirs := dirsFor(project)
	for _, dir := range []string{dirs.queue, dirs.running, dirs.results} {
		for _, f := range listTaskFiles(dir) {
			data, _ := readJSON(f, jsonMap{}).(jsonMap)
			id := taskIDOf(data, f)
			if deps, _ := toStringSlice(data["depends_on"]); len(deps) > 0 {
				graph[id] = deps
			} else if id != "" {
				if _, exists := graph[id]; !exists {
					graph[id] = nil
				}
			}
		}
	}
	for id, deps := range extra {
		graph[id] = deps
	}
	return graph
}

func graphHasCycle(graph map[string][]string, root string) bool {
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
	return visit(root)
}

func detectCycle(project, taskID string, deps []string) bool {
	return graphHasCycle(dependencyGraph(project, map[string][]string{taskID: deps}), taskID)
}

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
