package main

// v0.7.1 Coordinator: state machine, review fingerprint, rework,
// dependency scheduling, event log.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateMachineTransitions(t *testing.T) {
	legal := [][2]string{
		{"", "queued"}, {"queued", "running"}, {"queued", "cancelled"},
		{"queued", "blocked"}, {"running", "needs_review"},
		{"needs_review", "approved"}, {"needs_review", "rejected"},
		{"approved", "merged"}, {"approved", "approved"}, {"blocked", "cancelled"},
	}
	for _, tr := range legal {
		if !validTransition(tr[0], tr[1]) {
			t.Fatalf("legal transition rejected: %q -> %q", tr[0], tr[1])
		}
	}
	illegal := [][2]string{
		{"queued", "merged"}, {"needs_review", "merged"},
		{"merged", "approved"}, {"rejected", "merged"},
		{"cancelled", "running"}, {"failed", "needs_review"},
		{"blocked", "running"}, {"approved", "running"},
	}
	for _, tr := range illegal {
		if validTransition(tr[0], tr[1]) {
			t.Fatalf("illegal transition allowed: %q -> %q", tr[0], tr[1])
		}
	}
}

func TestReviewFingerprintInvalidationAndMerge(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo hello > HELLO.md")
	id := enqueueFake(t, env, project, "add hello", "--accept", "test -f HELLO.md")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "review", project, id, "--approve", "--note", "P1 无"); code != 0 ||
		!strings.Contains(out, "approved") {
		t.Fatalf("approve code=%d out=%s", code, out)
	}
	data, _ := loadResultMap(project, id)
	review, _ := data["review"].(jsonMap)
	if getString(data, "status", "") != "approved" ||
		getString(review, "fingerprint", "") == "" ||
		getString(review, "reviewer", "") != "MuserQuest" {
		t.Fatalf("review record incomplete: %v", data)
	}
	// Code change after approval invalidates the fingerprint.
	worktree := filepath.Join(project, ".muserquest", "worktrees", id)
	if err := os.WriteFile(filepath.Join(worktree, "HELLO.md"), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "merge", project, id); code == 0 ||
		!strings.Contains(out, "审批失效") {
		t.Fatalf("merge after tamper must fail code=%d out=%s", code, out)
	}
	// Re-review binds the new fingerprint; merge then succeeds.
	if out, code := runCLI(t, env, "review", project, id, "--approve", "--note", "rechecked"); code != 0 {
		t.Fatalf("re-review code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, id); code != 0 ||
		!strings.Contains(out, "已合并") {
		t.Fatalf("merge code=%d out=%s", code, out)
	}
	// Illegal: reviewing a merged task.
	if out, code := runCLI(t, env, "review", project, id, "--approve"); code == 0 {
		t.Fatalf("review merged must fail: %s", out)
	}
	// Event log records the whole chain without secrets.
	out, code := runCLI(t, env, "events", project)
	if code != 0 {
		t.Fatalf("events code=%d out=%s", code, out)
	}
	for _, want := range []string{"queued -> running", "running -> needs_review",
		"needs_review -> approved", "approved -> merged"} {
		if !strings.Contains(out, want) {
			t.Fatalf("events missing %q:\n%s", want, out)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(project, ".muserquest", "events.jsonl"))
	if strings.Contains(string(raw), "callback_token") || strings.Contains(string(raw), "smtp") {
		t.Fatal("event log must not contain token/password fields")
	}
	// Monitor shows recent events.
	out, _ = runCLI(t, env, "monitor", project, "--once")
	if !strings.Contains(out, "最近事件") {
		t.Fatalf("monitor missing events:\n%s", out)
	}
}

func TestRejectReworkRoundsLimit(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo x > X.md")
	id := enqueueFake(t, env, project, "rework me")
	current := id
	for round := 1; round <= maxReworkRounds; round++ {
		if out, code := runCLI(t, env, "run-once", project); code != 0 {
			t.Fatalf("round %d run-once code=%d out=%s", round, code, out)
		}
		out, code := runCLI(t, env, "review", project, current,
			"--reject", "--rework", "--note", "fix it")
		if code != 0 || !strings.Contains(out, "返工任务已入队") {
			t.Fatalf("round %d reject+rework code=%d out=%s", round, code, out)
		}
		queued := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
		if len(queued) != 1 {
			t.Fatalf("round %d queue=%v", round, queued)
		}
		task, _ := readJSON(queued[0], jsonMap{}).(jsonMap)
		if getString(task, "rework_of", "") != current {
			t.Fatalf("rework_of not linked: %v", task)
		}
		if n, _ := toInt(task["rework_round"]); n != round {
			t.Fatalf("rework_round=%v want %d", task["rework_round"], round)
		}
		if !strings.Contains(getString(task, "prompt", ""), "fix it") {
			t.Fatalf("rework prompt missing review note: %v", task["prompt"])
		}
		current = getString(task, "id", "")
	}
	// Round 4 exceeds the cap: reject succeeds, rework stops loudly.
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("final run-once code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "review", project, current,
		"--reject", "--rework", "--note", "still bad")
	if code == 0 || !strings.Contains(out, "达到上限") {
		t.Fatalf("rework over limit must stop code=%d out=%s", code, out)
	}
	if queued := listTaskFiles(filepath.Join(project, ".muserquest", "queue")); len(queued) != 0 {
		t.Fatalf("no rework task may be queued over the limit: %v", queued)
	}
	data, _ := loadResultMap(project, current)
	if getString(data, "status", "") != "rejected" {
		t.Fatalf("final status: %v", data)
	}
}

func TestDependencySchedulingAndBlocked(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo ok > OK.md")
	idA := enqueueFake(t, env, project, "base task")
	idB := enqueueFake(t, env, project, "dependent task", "--depends-on", idA)
	// First run claims A (B waits for A to merge, not just finish).
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run A code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 || !strings.Contains(out, "等待依赖") {
		t.Fatalf("B must wait for merge code=%d out=%s", code, out)
	}
	if _, ok := loadResultMap(project, idB); ok {
		t.Fatal("dependent task ran before dependency merged")
	}
	out, _ = runCLI(t, env, "monitor", project, "--once")
	if !strings.Contains(out, "等待依赖") {
		t.Fatalf("monitor must show waiting dependency:\n%s", out)
	}
	// Approve + merge A, then B becomes claimable.
	if out, code := runCLI(t, env, "review", project, idA, "--approve"); code != 0 {
		t.Fatalf("approve A code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, idA); code != 0 {
		t.Fatalf("merge A code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run B code=%d out=%s", code, out)
	}
	if data, ok := loadResultMap(project, idB); !ok ||
		getString(data, "status", "") != "needs_review" {
		t.Fatalf("B result: %v", data)
	}

	// Blocked: dependency fails acceptance -> downstream blocked.
	idC := enqueueFake(t, env, project, "failing base", "--accept", "false")
	idD := enqueueFake(t, env, project, "blocked downstream", "--depends-on", idC)
	if out, code := runCLI(t, env, "run-once", project); code == 0 {
		t.Fatalf("run C should fail acceptance: %s", out)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 || !strings.Contains(out, "blocked") {
		t.Fatalf("D must be blocked code=%d out=%s", code, out)
	}
	if status := taskStatusOf(project, idD); status != "blocked" {
		t.Fatalf("D status=%q want blocked", status)
	}
	out, _ = runCLI(t, env, "monitor", project, "--once")
	if !strings.Contains(out, "blocked") {
		t.Fatalf("monitor must show blocked:\n%s", out)
	}
	if out, code := runCLI(t, env, "cancel", project, idD); code != 0 {
		t.Fatalf("cancel blocked code=%d out=%s", code, out)
	}
}

func TestDependencyCycleRejected(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo hi")
	writeTask := func(id, dep string) string {
		path := filepath.Join(t.TempDir(), id+".json")
		task := jsonMap{
			"id": id, "title": id, "prompt": "do it", "agent": "fake",
			"model": "fake-1", "depends_on": []any{dep},
		}
		if err := writeJSON(path, task); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if out, code := runCLI(t, env, "enqueue", project,
		"--task-file", writeTask("cyc-a", "cyc-b")); code != 0 {
		t.Fatalf("enqueue cyc-a code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "enqueue", project,
		"--task-file", writeTask("cyc-b", "cyc-a"))
	if code == 0 || !strings.Contains(out, "循环") {
		t.Fatalf("cycle must be rejected code=%d out=%s", code, out)
	}
	// Self-dependency and bad ids are rejected in normalization.
	if out, code := runCLI(t, env, "enqueue", project,
		"--task-file", writeTask("self-a", "self-a")); code == 0 {
		t.Fatalf("self dependency must fail: %s", out)
	}
	if out, code := runCLI(t, env, "enqueue", project, "--title", "x",
		"--prompt", "y", "--agent", "fake", "--depends-on", "../evil"); code == 0 {
		t.Fatalf("bad dependency id must fail: %s", out)
	}
}
