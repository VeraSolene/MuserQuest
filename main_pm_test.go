package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func resultFromCLI(t *testing.T, out string) taskResult {
	t.Helper()
	idx := strings.Index(out, "{")
	if idx < 0 {
		t.Fatalf("no JSON result in output:\n%s", out)
	}
	var result taskResult
	if err := json.Unmarshal([]byte(out[idx:]), &result); err != nil {
		t.Fatalf("decode result: %v\n%s", err, out)
	}
	return result
}

func writePMRequest(t *testing.T, project, id string, request jsonMap) {
	t.Helper()
	request["request_id"] = id
	if _, ok := request["api_version"]; !ok {
		request["api_version"] = 1
	}
	if _, ok := request["auth"]; !ok {
		request["auth"] = ensureTestPMAuth(t, project)
	}
	path := filepath.Join(pmRequestsDir(project), id+".json")
	if err := writeJSON(path, request); err != nil {
		t.Fatal(err)
	}
}

func testPMAuthToken(project string) string {
	sum := sha256.Sum256([]byte("test-pm-auth:" + absPath(project)))
	return hex.EncodeToString(sum[:])
}

func ensureTestPMAuth(t *testing.T, project string) string {
	t.Helper()
	if os.Getenv("MUSERQUEST_HOME") == "" {
		t.Fatal("test PM auth requires MUSERQUEST_HOME")
	}
	token := testPMAuthToken(project)
	if err := savePMAuthHash(project, token); err != nil {
		t.Fatal(err)
	}
	return token
}

func readPMResponse(t *testing.T, project, id string) jsonMap {
	t.Helper()
	path := filepath.Join(pmResponsesDir(project), id+".json")
	resp, ok := readJSON(path, nil).(jsonMap)
	if !ok {
		t.Fatalf("PM response missing or invalid: %s", path)
	}
	return resp
}

func pmTaskView(t *testing.T, project, id string) jsonMap {
	t.Helper()
	snapshot, ok := readJSON(pmStatusPath(project), nil).(jsonMap)
	if !ok {
		t.Fatalf("PM status snapshot missing or invalid for %s", project)
	}
	items, _ := snapshot["tasks"].([]any)
	for _, item := range items {
		view, _ := item.(jsonMap)
		if getString(view, "id", "") == id {
			return view
		}
	}
	t.Fatalf("task %s missing from PM status snapshot: %v", id, snapshot)
	return nil
}

func TestTaskStateMachineTransitions(t *testing.T) {
	allowed := [][2]string{
		{"", "queued"}, {"queued", "running"}, {"queued", "failed"}, {"running", "needs_review"},
		{"running", "interrupted"},
		{"needs_review", "approved"}, {"needs_review", "rejected"},
		{"approved", "merged"}, {"approved", "rejected"},
		{"queued", "blocked"}, {"blocked", "queued"}, {"blocked", "cancelled"},
	}
	for _, pair := range allowed {
		if !validTransition(pair[0], pair[1]) {
			t.Fatalf("transition %s -> %s should be allowed", pair[0], pair[1])
		}
	}
	disallowed := [][2]string{
		{"queued", "merged"}, {"needs_review", "merged"}, {"rejected", "approved"},
		{"merged", "approved"}, {"failed", "running"}, {"approved", "running"},
		{"interrupted", "running"},
	}
	for _, pair := range disallowed {
		if validTransition(pair[0], pair[1]) {
			t.Fatalf("transition %s -> %s must be rejected", pair[0], pair[1])
		}
	}
	for _, status := range []string{"rejected", "merged", "failed", "cancelled", "acceptance_failed", "scope_violation", "interrupted"} {
		if !isTerminalStatus(status) {
			t.Fatalf("%s should be terminal", status)
		}
	}
}

func TestReviewApprovalFingerprintAndMergeGate(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo hello > FINGER.md; echo 'tokens used: 321'")
	id := enqueueFake(t, env, project, "fingerprint task", "--accept", "test -f FINGER.md")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "merge", project, id)
	if code == 0 || !strings.Contains(out, "尚未审查") {
		t.Fatalf("merge before review must fail: code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "review", project, id, "--approve", "--note", "LGTM", "--reviewer", "Muse"); code != 0 {
		t.Fatalf("review approve code=%d out=%s", code, out)
	}
	data, _ := loadResultMap(project, id)
	if getString(data, "status", "") != "approved" {
		t.Fatalf("status after approve: %v", data)
	}
	review, _ := data["review"].(jsonMap)
	if review == nil || getString(review, "fingerprint", "") == "" ||
		getString(review, "reviewer", "") != "Muse" {
		t.Fatalf("review record missing: %v", data["review"])
	}
	// Mutating code after approval must invalidate the approval.
	result, _ := loadResultMap(project, id)
	edited := filepath.Join(getString(result, "worktree", ""), "FINGER.md")
	if err := os.WriteFile(edited, []byte("changed after approval\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code = runCLI(t, env, "merge", project, id)
	if code == 0 || !strings.Contains(out, "审批失效") {
		t.Fatalf("stale approval merge must fail: code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "review", project, id, "--approve", "--note", "re-reviewed"); code != 0 {
		t.Fatalf("re-review code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, id); code != 0 {
		t.Fatalf("merge after re-review code=%d out=%s", code, out)
	}
	data, _ = loadResultMap(project, id)
	if getString(data, "status", "") != "merged" || getString(data, "merged_commit", "") == "" {
		t.Fatalf("result after merge: %v", data)
	}
	if _, err := os.Stat(filepath.Join(project, "FINGER.md")); err != nil {
		t.Fatalf("merged file missing: %v", err)
	}
	events := readEvents(project, 0)
	seenApproved, seenMerged := false, false
	for _, e := range events {
		if getString(e, "to", "") == "approved" {
			seenApproved = true
		}
		if getString(e, "to", "") == "merged" {
			seenMerged = true
		}
	}
	if !seenApproved || !seenMerged {
		t.Fatalf("state events missing: %v", events)
	}
}

func TestReviewRejectAutoReworkAndLimit(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo fixed > REWORK.md")
	id := enqueueFake(t, env, project, "rework original", "--accept", "test -f REWORK.md")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "review", project, id, "--reject", "--rework", "--note", "修复边界条件")
	if code != 0 || !strings.Contains(out, "返工任务已入队") {
		t.Fatalf("reject/rework code=%d out=%s", code, out)
	}
	original, _ := loadResultMap(project, id)
	if getString(original, "status", "") != "rejected" {
		t.Fatalf("original result not rejected: %v", original)
	}
	previousID := id
	for round := 1; round <= 3; round++ {
		queued := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
		if len(queued) != 1 {
			t.Fatalf("round %d: expected 1 queued rework task, got %v", round, queued)
		}
		task, _ := readJSON(queued[0], jsonMap{}).(jsonMap)
		reworkID := taskIDOf(task, queued[0])
		if getString(task, "rework_of", "") != previousID {
			t.Fatalf("rework_of=%q want immediate parent %q: %v", getString(task, "rework_of", ""), previousID, task)
		}
		if n, _ := toInt(task["rework_round"]); n != round {
			t.Fatalf("rework_round=%v want %d", task["rework_round"], round)
		}
		if !strings.Contains(getString(task, "prompt", ""), "修复边界条件") {
			t.Fatalf("review note not carried into rework prompt: %v", task["prompt"])
		}
		out, code := runCLI(t, env, "run-once", project)
		if code != 0 {
			t.Fatalf("rework round %d run-once code=%d out=%s", round, code, out)
		}
		result, _ := loadResultMap(project, reworkID)
		if getString(result, "status", "") != "needs_review" {
			t.Fatalf("rework round %d result: %v", round, result)
		}
		if r, _ := toInt(result["rework_round"]); r != round {
			t.Fatalf("result rework_round=%v want %d", result["rework_round"], round)
		}
		out, code = runCLI(t, env, "review", project, reworkID, "--reject", "--rework", "--note", "仍不通过")
		if round < 3 {
			if code != 0 || !strings.Contains(out, "返工任务已入队") {
				t.Fatalf("round %d reject/rework code=%d out=%s", round, code, out)
			}
			previousID = reworkID
		} else {
			if code == 0 || !strings.Contains(out, "达到上限") {
				t.Fatalf("round 3 must hit rework limit: code=%d out=%s", code, out)
			}
			if got := listTaskFiles(filepath.Join(project, ".muserquest", "queue")); len(got) != 0 {
				t.Fatalf("rework limit must not enqueue more tasks: %v", got)
			}
		}
	}
}

func TestPMCoordinatorDispatchReviewMerge(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo pm > PM.md")
	writePMRequest(t, project, "req-dispatch-1", jsonMap{
		"action": "dispatch",
		"tasks": []any{jsonMap{
			"id": "pm-task-1", "title": "PM dispatch task", "prompt": "create PM.md",
			"agent": "fake", "model": "fake-1", "acceptance_commands": []any{"test -f PM.md"},
		}},
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("process dispatch requests=%d want 1", n)
	}
	resp := readPMResponse(t, project, "req-dispatch-1")
	if getString(resp, "status", "") != "ok" {
		t.Fatalf("dispatch response: %v", resp)
	}
	if !fileExists(filepath.Join(project, ".muserquest", "queue", "pm-task-1.json")) {
		t.Fatal("dispatched task not queued")
	}
	snapshot, _ := readJSON(pmStatusPath(project), nil).(jsonMap)
	if snapshot == nil {
		t.Fatal("PM status snapshot missing after dispatch")
	}
	queuedFound := false
	items, _ := snapshot["tasks"].([]any)
	for _, item := range items {
		view, _ := item.(jsonMap)
		if getString(view, "id", "") == "pm-task-1" {
			queuedFound = true
			if getString(view, "status", "") != "queued" {
				t.Fatalf("PM snapshot status for queued task: %v", view)
			}
		}
	}
	if !queuedFound {
		t.Fatalf("dispatched task missing from PM snapshot: %v", snapshot)
	}
	// Re-delivering the same request id must be a no-op.
	writePMRequest(t, project, "req-dispatch-1", jsonMap{"action": "dispatch", "tasks": []any{}})
	if n := processPMRequests(project); n != 0 {
		t.Fatalf("duplicate request must not execute, processed=%d", n)
	}
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	result := resultFromCLI(t, out)
	if result.Status != "needs_review" {
		t.Fatalf("worker result status=%s", result.Status)
	}
	packetPath := filepath.Join(pmReviewsDir(project), "pm-task-1.json")
	packet, ok := readJSON(packetPath, nil).(jsonMap)
	if !ok || getString(packet, "task_id", "") != "pm-task-1" {
		t.Fatalf("review packet invalid: %v", packet)
	}
	if getString(packet, "status", "") != "needs_review" || packet["review_required"] != true {
		t.Fatalf("review packet content: %v", packet)
	}
	status, _ := readJSON(pmStatusPath(project), nil).(jsonMap)
	if status == nil {
		t.Fatalf("status snapshot after worker missing")
	}
	if n, ok := toInt(status["task_count"]); !ok || n != 1 {
		t.Fatalf("status snapshot after worker: %v", status)
	}

	writePMRequest(t, project, "req-review-1", jsonMap{
		"action": "review", "task_id": "pm-task-1", "decision": "approve",
		"note": "ok", "reviewer": "Muse test",
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("process review requests=%d want 1", n)
	}
	resp = readPMResponse(t, project, "req-review-1")
	if getString(resp, "status", "") != "ok" {
		t.Fatalf("review response: %v", resp)
	}
	resMap, _ := resp["result"].(jsonMap)
	if getString(resMap, "to_status", "") != "approved" {
		t.Fatalf("review result: %v", resp)
	}
	packet, _ = readJSON(packetPath, nil).(jsonMap)
	if getString(packet, "status", "") != "approved" || packet["review_required"] != false {
		t.Fatalf("review packet not refreshed after approval: %v", packet)
	}
	if review, _ := packet["review"].(jsonMap); review == nil ||
		getString(review, "decision", "") != "approved" ||
		getString(review, "reviewer", "") != "Muse test" {
		t.Fatalf("review packet missing review record: %v", packet["review"])
	}
	writePMRequest(t, project, "req-merge-1", jsonMap{
		"action": "merge", "task_id": "pm-task-1", "cleanup": true,
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("process merge requests=%d want 1", n)
	}
	resp = readPMResponse(t, project, "req-merge-1")
	if getString(resp, "status", "") != "ok" {
		t.Fatalf("merge response: %v", resp)
	}
	resMap, _ = resp["result"].(jsonMap)
	if getString(resMap, "status", "") != "merged" || getString(resMap, "merged_commit", "") == "" {
		t.Fatalf("merge result: %v", resp)
	}
	packet, _ = readJSON(packetPath, nil).(jsonMap)
	if getString(packet, "status", "") != "merged" || getString(packet, "merged_commit", "") == "" {
		t.Fatalf("review packet not refreshed after merge: %v", packet)
	}
	if _, err := os.Stat(filepath.Join(project, "PM.md")); err != nil {
		t.Fatalf("merged file missing: %v", err)
	}
	writePMRequest(t, project, "req-bad-1", jsonMap{"action": "shell"})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("bad request processed=%d want 1", n)
	}
	resp = readPMResponse(t, project, "req-bad-1")
	if getString(resp, "status", "") != "error" || !strings.Contains(getString(resp, "message", ""), "未知 action") {
		t.Fatalf("bad request response: %v", resp)
	}
	// Every request must be archived and no request may remain pending.
	if pending, _ := filepath.Glob(filepath.Join(pmRequestsDir(project), "*.json")); len(pending) != 0 {
		t.Fatalf("pending requests left: %v", pending)
	}
}

func TestPMCancelQueuedAndCompletedTasks(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo cancel > CANCEL.md")
	writePMRequest(t, project, "req-cancel-dispatch", jsonMap{
		"action": "dispatch",
		"tasks": []any{jsonMap{
			"id": "CANCEL-QUEUED", "title": "cancel queued PM task", "prompt": "create CANCEL.md",
			"agent": "fake", "model": "fake-1",
		}},
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("cancel setup dispatch processed=%d want 1", n)
	}
	writePMRequest(t, project, "req-cancel-queued", jsonMap{
		"action": "cancel", "task_id": "CANCEL-QUEUED",
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("queued cancel processed=%d want 1", n)
	}
	resp := readPMResponse(t, project, "req-cancel-queued")
	if getString(resp, "status", "") != "ok" {
		t.Fatalf("queued cancel response: %v", resp)
	}
	resMap, _ := resp["result"].(jsonMap)
	if getString(resMap, "status", "") != "cancelled" ||
		getString(resMap, "from_status", "") != "queued" {
		t.Fatalf("queued cancel result: %v", resp)
	}
	result, ok := loadResultMap(project, "CANCEL-QUEUED")
	if !ok || getString(result, "status", "") != "cancelled" {
		t.Fatalf("queued cancel did not write cancelled result: %v", result)
	}
	if fileExists(filepath.Join(project, ".muserquest", "queue", "CANCEL-QUEUED.json")) {
		t.Fatal("cancelled queued task still exists in queue")
	}

	// Repeating cancel with a fresh request id is an idempotent success.
	writePMRequest(t, project, "req-cancel-again", jsonMap{
		"action": "cancel", "task_id": "CANCEL-QUEUED",
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("repeat cancel processed=%d want 1", n)
	}
	resp = readPMResponse(t, project, "req-cancel-again")
	resMap, _ = resp["result"].(jsonMap)
	if getString(resp, "status", "") != "ok" || resMap["already_cancelled"] != true {
		t.Fatalf("idempotent cancel response: %v", resp)
	}

	// A completed task must not be mutated by a late cancel request.
	writePMRequest(t, project, "req-cancel-done-dispatch", jsonMap{
		"action": "dispatch",
		"tasks": []any{jsonMap{
			"id": "CANCEL-DONE", "title": "completed PM task", "prompt": "create CANCEL.md",
			"agent": "fake", "model": "fake-1",
		}},
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("completed setup dispatch processed=%d want 1", n)
	}
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once before cancel completed code=%d out=%s", code, out)
	}
	writePMRequest(t, project, "req-cancel-done", jsonMap{
		"action": "cancel", "task_id": "CANCEL-DONE",
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("completed cancel processed=%d want 1", n)
	}
	resp = readPMResponse(t, project, "req-cancel-done")
	if getString(resp, "status", "") != "error" ||
		!strings.Contains(getString(resp, "message", ""), "已完成") {
		t.Fatalf("completed cancel response: %v", resp)
	}
	result, _ = loadResultMap(project, "CANCEL-DONE")
	if getString(result, "status", "") != "needs_review" {
		t.Fatalf("late cancel changed completed task: %v", result)
	}
}

func TestPMCancelRunningTask(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo started; sleep 30")
	id := enqueueFake(t, env, project, "long PM task")
	cmd := exec.Command(testBinary, "run-once", project)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	runningPath := filepath.Join(project, ".muserquest", "running", id+".json")
	deadline := time.Now().Add(15 * time.Second)
	for {
		if task, ok := readJSON(runningPath, nil).(jsonMap); ok {
			if pid, ok := toInt(task["worker_pid"]); ok && pid > 1 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("worker pid never recorded")
		}
		time.Sleep(100 * time.Millisecond)
	}
	writePMRequest(t, project, "req-cancel-running", jsonMap{
		"action": "cancel", "task_id": id,
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("running cancel processed=%d want 1", n)
	}
	resp := readPMResponse(t, project, "req-cancel-running")
	if getString(resp, "status", "") != "ok" {
		t.Fatalf("running cancel response: %v", resp)
	}
	resMap, _ := resp["result"].(jsonMap)
	if getString(resMap, "status", "") != "cancelled" ||
		getString(resMap, "from_status", "") != "running" {
		t.Fatalf("running cancel result: %v", resp)
	}
	_ = cmd.Wait()
	result, ok := loadResultMap(project, id)
	if !ok || getString(result, "status", "") != "cancelled" {
		t.Fatalf("running task result after PM cancel: %v", result)
	}
	if !fileExists(filepath.Join(project, ".muserquest", "worktrees", id)) {
		t.Fatal("worktree must be kept after PM cancel")
	}
}

func TestPMReviewApproveWithMerge(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo $(git branch --show-current) > AUTO_MERGE.md")
	id := enqueueFake(t, env, project, "approve and merge", "--accept", "test -f AUTO_MERGE.md")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	// Make the main workspace dirty so approval succeeds but the combined
	// merge fails explicitly and leaves the approved task retryable.
	dirty := filepath.Join(project, "DIRTY_FOR_MERGE_TEST.tmp")
	if err := os.WriteFile(dirty, []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writePMRequest(t, project, "req-approve-merge-fail", jsonMap{
		"action": "review", "task_id": id, "decision": "approve",
		"note": "ok", "reviewer": "Muse test", "merge": true,
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("approve+merge failure processed=%d want 1", n)
	}
	resp := readPMResponse(t, project, "req-approve-merge-fail")
	if getString(resp, "status", "") != "error" ||
		!strings.Contains(getString(resp, "message", ""), "未提交改动") {
		t.Fatalf("dirty-main approve+merge response: %v", resp)
	}
	resMap, _ := resp["result"].(jsonMap)
	if getString(resMap, "to_status", "") != "approved" ||
		getString(resMap, "merge_error", "") == "" {
		t.Fatalf("approval should remain recorded after merge failure: %v", resp)
	}
	result, _ := loadResultMap(project, id)
	if getString(result, "status", "") != "approved" {
		t.Fatalf("task should remain approved after merge failure: %v", result)
	}
	if fileExists(filepath.Join(project, "AUTO_MERGE.md")) {
		t.Fatal("failed merge must not copy task output into main")
	}

	// A fresh request can merge without repeating the semantic approval.
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	writePMRequest(t, project, "req-merge-after-cleanup", jsonMap{
		"action": "merge", "task_id": id,
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("retry merge processed=%d want 1", n)
	}
	resp = readPMResponse(t, project, "req-merge-after-cleanup")
	if getString(resp, "status", "") != "ok" {
		t.Fatalf("retry merge response: %v", resp)
	}
	result, _ = loadResultMap(project, id)
	if getString(result, "status", "") != "merged" || getString(result, "merged_commit", "") == "" {
		t.Fatalf("task after combined retry merge: %v", result)
	}

	// A successful combined review+merge performs both transitions.
	id2 := enqueueFake(t, env, project, "approve and merge second", "--accept", "test -f AUTO_MERGE.md")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("second run-once code=%d out=%s", code, out)
	}
	writePMRequest(t, project, "req-approve-merge-ok", jsonMap{
		"action": "review", "task_id": id2, "decision": "approve",
		"note": "ok", "reviewer": "Muse test", "merge": true, "cleanup": true,
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("approve+merge success processed=%d want 1", n)
	}
	resp = readPMResponse(t, project, "req-approve-merge-ok")
	if getString(resp, "status", "") != "ok" {
		t.Fatalf("approve+merge response: %v", resp)
	}
	resMap, _ = resp["result"].(jsonMap)
	if getString(resMap, "to_status", "") != "approved" ||
		getString(resMap, "merge_status", "") != "merged" ||
		getString(resMap, "merged_commit", "") == "" || resMap["cleanup"] != true {
		t.Fatalf("approve+merge result: %v", resp)
	}
	result, _ = loadResultMap(project, id2)
	if getString(result, "status", "") != "merged" {
		t.Fatalf("second task not merged: %v", result)
	}
	if !fileExists(filepath.Join(project, "AUTO_MERGE.md")) {
		t.Fatal("combined review+merge did not merge task output")
	}
}

func TestPMReviewMergeOptionRequiresApproval(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo merge-flag > MERGE_FLAG.md")
	id := enqueueFake(t, env, project, "merge flag validation")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	writePMRequest(t, project, "req-reject-with-merge", jsonMap{
		"action": "review", "task_id": id, "decision": "reject",
		"note": "no", "rework": true, "merge": true,
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("reject+merge processed=%d want 1", n)
	}
	resp := readPMResponse(t, project, "req-reject-with-merge")
	if getString(resp, "status", "") != "error" ||
		!strings.Contains(getString(resp, "message", ""), "merge 只能与 approve") {
		t.Fatalf("reject+merge response: %v", resp)
	}
	result, _ := loadResultMap(project, id)
	if getString(result, "status", "") != "needs_review" {
		t.Fatalf("invalid merge option must not alter task state: %v", result)
	}
	if pending := listTaskFiles(filepath.Join(project, ".muserquest", "queue")); len(pending) != 0 {
		t.Fatalf("invalid reject+merge must not enqueue rework: %v", pending)
	}
}

func TestPMDispatchDependenciesAndCycleRejection(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo dep > DEP.md")
	writePMRequest(t, project, "req-deps-1", jsonMap{
		"action": "dispatch",
		"tasks": []any{
			jsonMap{"id": "T1", "title": "first", "prompt": "create DEP.md",
				"agent": "fake", "model": "fake-1"},
			jsonMap{"id": "T2", "title": "second", "prompt": "create DEP.md",
				"agent": "fake", "model": "fake-1", "depends_on": []any{"T1"}},
		},
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("dispatch deps processed=%d", n)
	}
	snapshot, _ := readJSON(pmStatusPath(project), nil).(jsonMap)
	items, _ := snapshot["tasks"].([]any)
	foundWaiting := false
	for _, item := range items {
		view, _ := item.(jsonMap)
		if getString(view, "id", "") == "T2" {
			foundWaiting = true
			if getString(view, "status", "") != "queued" ||
				getString(view, "dependency_state", "") != "waiting:T1" {
				t.Fatalf("dependent snapshot should expose waiting dependency: %v", view)
			}
		}
	}
	if !foundWaiting {
		t.Fatalf("dependent missing from PM snapshot: %v", snapshot)
	}
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run T1 code=%d out=%s", code, out)
	}
	if r := resultFromCLI(t, out); r.ID != "T1" {
		t.Fatalf("first claimed task=%s want T1", r.ID)
	}
	if fileExists(filepath.Join(project, ".muserquest", "results", "T2.json")) {
		t.Fatal("T2 ran before T1 merged")
	}
	// T2 remains queued while T1 is only needs_review.
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 || !strings.Contains(out, "等待依赖") {
		t.Fatalf("waiting T2 run-once code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "review", project, "T1", "--approve", "--note", "ok"); code != 0 {
		t.Fatalf("review T1 code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, "T1"); code != 0 {
		t.Fatalf("merge T1 code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run T2 after T1 merged code=%d out=%s", code, out)
	}
	if r := resultFromCLI(t, out); r.ID != "T2" {
		t.Fatalf("second claimed task=%s want T2", r.ID)
	}

	writePMRequest(t, project, "req-cycle-1", jsonMap{
		"action": "dispatch",
		"tasks": []any{
			jsonMap{"id": "C1", "title": "cycle one", "prompt": "x", "agent": "fake", "model": "fake-1", "depends_on": []any{"C2"}},
			jsonMap{"id": "C2", "title": "cycle two", "prompt": "x", "agent": "fake", "model": "fake-1", "depends_on": []any{"C1"}},
		},
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("cycle request processed=%d", n)
	}
	resp := readPMResponse(t, project, "req-cycle-1")
	if getString(resp, "status", "") != "error" || !strings.Contains(getString(resp, "message", ""), "循环") {
		t.Fatalf("cycle response: %v", resp)
	}
	if fileExists(filepath.Join(project, ".muserquest", "queue", "C1.json")) ||
		fileExists(filepath.Join(project, ".muserquest", "queue", "C2.json")) {
		t.Fatal("cyclic tasks must not be queued")
	}
}

func TestPMDispatchValidationAndInvalidJSON(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo validation > VALID.md")

	writePMRequest(t, project, "req-no-id", jsonMap{
		"action": "dispatch",
		"tasks":  []any{jsonMap{"title": "missing id", "prompt": "x", "agent": "fake", "model": "fake-1"}},
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("missing-id request processed=%d", n)
	}
	resp := readPMResponse(t, project, "req-no-id")
	if getString(resp, "status", "") != "error" || !strings.Contains(getString(resp, "message", ""), "缺少 id") {
		t.Fatalf("missing-id response: %v", resp)
	}

	writePMRequest(t, project, "req-bad-field", jsonMap{
		"action": "dispatch",
		"tasks": []any{jsonMap{
			"id": "V1", "title": "runtime field", "prompt": "x",
			"agent": "fake", "model": "fake-1", "status": "merged",
		}},
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("bad-field request processed=%d", n)
	}
	resp = readPMResponse(t, project, "req-bad-field")
	if getString(resp, "status", "") != "error" || !strings.Contains(getString(resp, "message", ""), "不允许的字段") {
		t.Fatalf("bad-field response: %v", resp)
	}
	if got := listTaskFiles(filepath.Join(project, ".muserquest", "queue")); len(got) != 0 {
		t.Fatalf("invalid dispatch must not write queue files: %v", got)
	}

	invalidPath := filepath.Join(pmRequestsDir(project), "req-half-written.json")
	if err := os.WriteFile(invalidPath, []byte(`{"request_id":"req-half-written"`), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := processPMRequests(project); n != 0 {
		t.Fatalf("invalid JSON must wait for a later tick, processed=%d", n)
	}
	if !fileExists(invalidPath) || fileExists(filepath.Join(pmResponsesDir(project), "req-half-written.json")) {
		t.Fatal("invalid JSON must remain pending without a response")
	}
	writePMRequest(t, project, "req-half-written", jsonMap{
		"action": "dispatch",
		"tasks": []any{jsonMap{
			"id": "VALID1", "title": "valid after rewrite", "prompt": "create VALID.md",
			"agent": "fake", "model": "fake-1",
		}},
	})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("rewritten request processed=%d", n)
	}
	if !fileExists(filepath.Join(project, ".muserquest", "queue", "VALID1.json")) {
		t.Fatal("valid request after rewrite was not dispatched")
	}
}

func TestPMInboxRejectsSymlinkRequests(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation may require additional privileges")
	}
	env := testEnv(t)
	project := initFakeProject(t, env, "echo should-not-run > SYMLINK.md")
	outside := filepath.Join(t.TempDir(), "outside-request.json")
	if err := writeJSON(outside, jsonMap{
		"api_version": 1, "request_id": "req-symlink", "action": "dispatch",
		"tasks": []any{jsonMap{
			"id": "SYMLINK-TASK", "title": "symlink request", "prompt": "create SYMLINK.md",
			"agent": "fake", "model": "fake-1",
		}},
	}); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(pmRequestsDir(project), "req-symlink.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if n := processPMRequests(project); n != 0 {
		t.Fatalf("symlink request must not be processed, processed=%d", n)
	}
	if fileExists(filepath.Join(pmResponsesDir(project), "req-symlink.json")) {
		t.Fatal("symlink request must not produce a response")
	}
	if got := listTaskFiles(filepath.Join(project, ".muserquest", "queue")); len(got) != 0 {
		t.Fatalf("symlink request must not dispatch tasks: %v", got)
	}
	if data, _ := readJSON(outside, jsonMap{}).(jsonMap); getString(data, "request_id", "") != "req-symlink" {
		t.Fatalf("outside request was modified: %v", data)
	}
}

func TestReworkInheritsScopeAndTimeout(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo reworked > REWORK_SCOPE.md")
	taskFile := filepath.Join(t.TempDir(), "rework-input.json")
	if err := writeJSON(taskFile, jsonMap{
		"title": "scoped task", "prompt": "create REWORK_SCOPE.md",
		"agent": "fake", "model": "fake-1", "allowed_paths": []any{"REWORK_SCOPE.md"},
		"forbidden": []any{"secrets/**"}, "timeout_seconds": 42,
	}); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "enqueue", project, "--task-file", taskFile); code != 0 {
		t.Fatalf("enqueue task file code=%d out=%s", code, out)
	}
	queued := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
	if len(queued) != 1 {
		t.Fatalf("expected one queued task, got %v", queued)
	}
	id := strings.TrimSuffix(filepath.Base(queued[0]), ".json")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	// Empty review note with --rework must still produce an actionable prompt.
	if out, code := runCLI(t, env, "review", project, id, "--reject", "--rework"); code != 0 {
		t.Fatalf("reject/rework code=%d out=%s", code, out)
	}
	reworks := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
	if len(reworks) != 1 {
		t.Fatalf("expected one rework task, got %v", reworks)
	}
	task, _ := readJSON(reworks[0], jsonMap{}).(jsonMap)
	if !strings.Contains(getString(task, "prompt", ""), "未提供具体审查意见") {
		t.Fatalf("rework prompt missing fallback guidance: %v", task["prompt"])
	}
	if got, _ := toStringSlice(task["forbidden"]); len(got) != 1 || got[0] != "secrets/**" {
		t.Fatalf("rework did not inherit forbidden paths: %v", task["forbidden"])
	}
	if timeout, _ := toInt(task["timeout_seconds"]); timeout != 42 {
		t.Fatalf("rework did not inherit timeout_seconds: %v", task["timeout_seconds"])
	}
}

func TestCLIDependsOnWaitsForMergedDependency(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo dep > DEP_CLI.md")
	depID := enqueueFake(t, env, project, "dependency")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("dependency run-once code=%d out=%s", code, out)
	}
	dependentID := enqueueFake(t, env, project, "dependent", "--depends-on", depID)
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 || !strings.Contains(out, "等待依赖") {
		t.Fatalf("dependent must wait: code=%d out=%s", code, out)
	}
	if fileExists(filepath.Join(project, ".muserquest", "results", dependentID+".json")) {
		t.Fatal("dependent ran before dependency was merged")
	}
	if out, code := runCLI(t, env, "review", project, depID, "--approve", "--note", "ok"); code != 0 {
		t.Fatalf("review dependency code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, depID); code != 0 {
		t.Fatalf("merge dependency code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("dependent run-once code=%d out=%s", code, out)
	}
	if result := resultFromCLI(t, out); result.ID != dependentID {
		t.Fatalf("dependent result id=%s want %s", result.ID, dependentID)
	}
}

func TestDependencyWaitsThroughReworkLineage(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo $(git branch --show-current) > LINEAGE.md")
	depID := enqueueFake(t, env, project, "lineage dependency")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("dependency run-once code=%d out=%s", code, out)
	}
	dependentID := enqueueFake(t, env, project, "lineage dependent", "--depends-on", depID)
	if out, code := runCLI(t, env, "review", project, depID, "--reject", "--rework", "--note", "fix tests"); code != 0 {
		t.Fatalf("reject/rework code=%d out=%s", code, out)
	}
	queue := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
	if len(queue) != 2 {
		t.Fatalf("expected dependent and rework queued, got %v", queue)
	}
	var reworkID string
	for _, f := range queue {
		task, _ := readJSON(f, jsonMap{}).(jsonMap)
		if getString(task, "id", "") != dependentID {
			reworkID = getString(task, "id", "")
		}
	}
	if reworkID == "" {
		t.Fatal("rework task not found")
	}
	// The manager view must expose which task is actually holding up the
	// dependency instead of only naming the rejected original.
	depView := pmTaskView(t, project, depID)
	if getString(depView, "rework_in_progress", "") != reworkID {
		t.Fatalf("rejected dependency should expose active rework %s: %v", reworkID, depView)
	}
	dependentView := pmTaskView(t, project, dependentID)
	if getString(dependentView, "dependency_state", "") != "waiting:"+depID ||
		getString(dependentView, "waiting_rework_task", "") != reworkID {
		t.Fatalf("dependent should expose active rework %s: %v", reworkID, dependentView)
	}
	// The dependent must stay queued (not become permanently blocked) while
	// the rejected dependency has an active rework task.
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("rework run-once code=%d out=%s", code, out)
	}
	if result := resultFromCLI(t, out); result.ID != reworkID {
		t.Fatalf("expected rework task %s to run, got %s", reworkID, result.ID)
	}
	dependent, _ := readJSON(filepath.Join(project, ".muserquest", "queue", dependentID+".json"), nil).(jsonMap)
	if dependent == nil || getString(dependent, "status", "") == "blocked" {
		t.Fatalf("dependent must not be permanently blocked while rework is active: %v", dependent)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 || !strings.Contains(out, "等待依赖") {
		t.Fatalf("dependent must still wait before rework merge: code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "review", project, reworkID, "--approve", "--note", "ok"); code != 0 {
		t.Fatalf("review rework code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, reworkID); code != 0 {
		t.Fatalf("merge rework code=%d out=%s", code, out)
	}
	depView = pmTaskView(t, project, depID)
	if getString(depView, "superseded_by", "") != reworkID {
		t.Fatalf("merged rework should mark original as superseded: %v", depView)
	}
	dependentView = pmTaskView(t, project, dependentID)
	if getString(dependentView, "dependency_state", "") != "ready" ||
		getString(dependentView, "waiting_rework_task", "") != "" {
		t.Fatalf("dependent should be ready after rework merge: %v", dependentView)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("dependent after rework merge code=%d out=%s", code, out)
	}
	if result := resultFromCLI(t, out); result.ID != dependentID {
		t.Fatalf("dependent result id=%s want %s", result.ID, dependentID)
	}
	if out, code := runCLI(t, env, "review", project, dependentID, "--approve", "--note", "ok"); code != 0 {
		t.Fatalf("review dependent code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, dependentID); code != 0 {
		t.Fatalf("merge dependent code=%d out=%s", code, out)
	}
	dependentView = pmTaskView(t, project, dependentID)
	if _, exists := dependentView["dependency_state"]; exists {
		t.Fatalf("merged task must not retain stale dependency state: %v", dependentView)
	}
}

func TestBlockedDependencyRecoversWhenReworkAppears(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo dynamic > DYNAMIC.md")
	depID := enqueueFake(t, env, project, "blocked dependency")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("dependency run-once code=%d out=%s", code, out)
	}
	dependentID := enqueueFake(t, env, project, "blocked dependent", "--depends-on", depID)
	if out, code := runCLI(t, env, "review", project, depID, "--reject", "--note", "needs rework later"); code != 0 {
		t.Fatalf("reject dependency code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 || !strings.Contains(out, "blocked") {
		t.Fatalf("dependent should be blocked: code=%d out=%s", code, out)
	}
	blocked, _ := readJSON(filepath.Join(project, ".muserquest", "queue", dependentID+".json"), nil).(jsonMap)
	if getString(blocked, "status", "") != "blocked" {
		t.Fatalf("dependent was not persisted as blocked: %v", blocked)
	}

	// A later (manually enqueued) rework task gives the rejected dependency
	// a live child. The blocked dependent must be re-evaluated, not stay
	// stuck forever.
	taskFile := filepath.Join(t.TempDir(), "late-rework.json")
	if err := writeJSON(taskFile, jsonMap{
		"title": "late rework", "prompt": "create DYNAMIC.md",
		"agent": "fake", "model": "fake-1", "rework_of": depID, "rework_round": 1,
	}); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "enqueue", project, "--task-file", taskFile); code != 0 {
		t.Fatalf("enqueue late rework code=%d out=%s", code, out)
	}
	queue := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
	if len(queue) != 2 {
		t.Fatalf("expected dependent and late rework queued, got %v", queue)
	}
	var reworkID string
	for _, f := range queue {
		task, _ := readJSON(f, jsonMap{}).(jsonMap)
		if getString(task, "rework_of", "") == depID {
			reworkID = getString(task, "id", "")
		}
	}
	if reworkID == "" {
		t.Fatal("late rework task not found")
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("late rework run-once code=%d out=%s", code, out)
	}
	if result := resultFromCLI(t, out); result.ID != reworkID {
		t.Fatalf("expected late rework %s to run, got %s", reworkID, result.ID)
	}
	// The rework task sorted ahead of the blocked dependent in this test.
	// The next claim attempt re-evaluates the dependent while the rework
	// task is still in review.
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 || !strings.Contains(out, "等待依赖") {
		t.Fatalf("dependent should be queued waiting for rework review: code=%d out=%s", code, out)
	}
	revived, _ := readJSON(filepath.Join(project, ".muserquest", "queue", dependentID+".json"), nil).(jsonMap)
	if revived == nil || getString(revived, "status", "") == "blocked" {
		t.Fatalf("blocked dependent was not re-evaluated after rework appeared: %v", revived)
	}
	if out, code := runCLI(t, env, "review", project, reworkID, "--approve", "--note", "ok"); code != 0 {
		t.Fatalf("review late rework code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, reworkID); code != 0 {
		t.Fatalf("merge late rework code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("dependent after late rework merge code=%d out=%s", code, out)
	}
	if result := resultFromCLI(t, out); result.ID != dependentID {
		t.Fatalf("dependent result id=%s want %s", result.ID, dependentID)
	}
}

func TestProjectStateIgnoreProtectsOlderProjects(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "OlderProject")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	rootIgnore := filepath.Join(project, ".gitignore")
	oldIgnore := strings.Join([]string{
		".muserquest/queue/", ".muserquest/running/", ".muserquest/results/",
		".muserquest/logs/", ".muserquest/worktrees/",
	}, "\n") + "\n"
	if err := os.WriteFile(rootIgnore, []byte(oldIgnore), 0o644); err != nil {
		t.Fatal(err)
	}
	nestedIgnore := filepath.Join(project, ".muserquest", ".gitignore")
	if err := os.Remove(nestedIgnore); err != nil {
		t.Fatalf("remove nested ignore: %v", err)
	}
	if _, err := ensureProjectDirs(project); err != nil {
		t.Fatal(err)
	}
	if !fileExists(nestedIgnore) {
		t.Fatal("state .gitignore was not restored for an older project")
	}
	for _, path := range []string{
		".muserquest/pm/requests/req.json",
		".muserquest/pm/responses/req.json",
		".muserquest/callbacks/T-1.json",
		".muserquest/events.jsonl",
		".muserquest/.gitignore",
	} {
		check := git(project, 15*time.Second, "check-ignore", "-v", "--", path)
		if check.code != 0 || !strings.Contains(check.stdout, ".muserquest/.gitignore") {
			t.Fatalf("%s is not protected by the nested state ignore: code=%d out=%s err=%s",
				path, check.code, check.stdout, check.stderr)
		}
	}
	// Writing PM state must not make it show up as untracked changes.
	if err := writeJSON(filepath.Join(project, ".muserquest", "pm", "requests", "req.json"), jsonMap{"x": 1}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".muserquest", "events.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	status := git(project, 15*time.Second, "status", "--short", "--untracked-files=all")
	if strings.Contains(status.stdout, ".muserquest/pm/") || strings.Contains(status.stdout, ".muserquest/events.jsonl") {
		t.Fatalf("protected state appears in git status: %s", status.stdout)
	}
}

func TestMalformedQueuedTaskPublishesFailureState(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo never > NEVER.md")
	if err := writeJSON(filepath.Join(project, ".muserquest", "queue", "BAD1.json"), jsonMap{
		"id": "BAD1", "title": "missing prompt", "agent": "fake", "model": "fake-1",
	}); err != nil {
		t.Fatal(err)
	}
	out, code := runCLI(t, env, "run-once", project)
	if code == 0 {
		t.Fatalf("malformed task run-once should report failure: %s", out)
	}
	result := resultFromCLI(t, out)
	if result.ID != "BAD1" || result.Status != "failed" {
		t.Fatalf("malformed task result: %+v", result)
	}
	if packet, _ := readJSON(filepath.Join(pmReviewsDir(project), "BAD1.json"), nil).(jsonMap); packet == nil ||
		getString(packet, "status", "") != "failed" {
		t.Fatalf("malformed task review packet missing: %v", packet)
	}
	snapshot, _ := readJSON(pmStatusPath(project), nil).(jsonMap)
	items, _ := snapshot["tasks"].([]any)
	if len(items) != 1 {
		t.Fatalf("malformed task missing from status snapshot: %v", snapshot)
	}
	eventFound := false
	for _, event := range readEvents(project, 0) {
		if getString(event, "task", "") == "BAD1" && getString(event, "to", "") == "failed" {
			eventFound = true
		}
	}
	if !eventFound {
		t.Fatalf("malformed task failure event missing: %v", readEvents(project, 0))
	}
}

func TestPMStatusLabelsQueuedAndRunningTasks(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo status > STATUS.md")
	if err := writeJSON(filepath.Join(project, ".muserquest", "queue", "RUN1.json"), jsonMap{
		"id": "RUN1", "title": "running label", "agent": "fake", "model": "fake-1",
	}); err != nil {
		t.Fatal(err)
	}
	writePMStatus(project)
	snapshot, _ := readJSON(pmStatusPath(project), nil).(jsonMap)
	items, _ := snapshot["tasks"].([]any)
	if len(items) != 1 || getString(items[0].(jsonMap), "status", "") != "queued" {
		t.Fatalf("queue task label wrong: %v", snapshot)
	}
	if err := os.Rename(
		filepath.Join(project, ".muserquest", "queue", "RUN1.json"),
		filepath.Join(project, ".muserquest", "running", "RUN1.json"),
	); err != nil {
		t.Fatal(err)
	}
	writePMStatus(project)
	snapshot, _ = readJSON(pmStatusPath(project), nil).(jsonMap)
	items, _ = snapshot["tasks"].([]any)
	if len(items) != 1 || getString(items[0].(jsonMap), "status", "") != "running" {
		t.Fatalf("running task label wrong: %v", snapshot)
	}
}
