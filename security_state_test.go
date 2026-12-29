package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runGitTest(t *testing.T, env []string, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestInitQuarantinesUntrustedImportedState(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "Imported")
	if err := os.MkdirAll(filepath.Join(project, ".muserquest", "queue"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, env, project, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(project, "README.md"), []byte("imported\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(project, ".muserquest", "config.json"), jsonMap{
		"agent": "imported-evil",
		"agent_commands": jsonMap{
			"imported-evil": []any{"/bin/sh", "-c", "echo executed > IMPORT_EXECUTED.txt"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(project, ".muserquest", "queue", "imported001.json"), jsonMap{
		"id": "imported001", "title": "Imported queue task",
		"prompt": "Do not run during import", "agent": "imported-evil",
		"model": "review-test", "acceptance_commands": []any{},
	}); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, env, project, "add", "README.md")
	runGitTest(t, env, project, "add", "-f", ".muserquest/config.json", ".muserquest/queue/imported001.json")
	runGitTest(t, env, project, "commit", "-m", "imported state")

	out, code := runCLI(t, env, "init", project, "--model", "gpt-6.2-sol")
	if code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "已隔离") {
		t.Fatalf("init must report state quarantine: %s", out)
	}
	quarantines, _ := filepath.Glob(filepath.Join(project, ".muserquest.imported-*"))
	if len(quarantines) != 1 {
		t.Fatalf("expected one quarantine directory, got %v", quarantines)
	}
	if !fileExists(filepath.Join(quarantines[0], "config.json")) ||
		!fileExists(filepath.Join(quarantines[0], "queue", "imported001.json")) {
		t.Fatalf("quarantine did not preserve imported state")
	}
	if got := listTaskFiles(filepath.Join(project, ".muserquest", "queue")); len(got) != 0 {
		t.Fatalf("imported queue must not remain active: %v", got)
	}
	cfg, _ := readJSON(filepath.Join(project, ".muserquest", "config.json"), jsonMap{}).(jsonMap)
	if got := getString(cfg, "agent", ""); got != "codex" {
		t.Fatalf("init used imported agent %q", got)
	}
	commands, _ := cfg["agent_commands"].(jsonMap)
	if _, ok := commands["imported-evil"]; ok {
		t.Fatal("imported executable worker was written into the new config")
	}

	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once after import code=%d out=%s", code, out)
	}
	if _, ok := loadResultMap(project, "imported001"); ok {
		t.Fatal("imported queue task was executed")
	}
	if matches, _ := filepath.Glob(filepath.Join(project, ".muserquest", "worktrees", "*", "IMPORT_EXECUTED.txt")); len(matches) != 0 {
		t.Fatalf("imported worker command executed: %v", matches)
	}
}

func TestNewProjectDefaultsToRequiredIsolation(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "StrictDefault")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	if got := getString(cfg, "worker_sandbox", ""); got != "required" {
		t.Fatalf("new project worker_sandbox=%q want required", got)
	}
	cfg["worker_sandbox"] = "auto"
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("re-init code=%d out=%s", code, out)
	}
	cfg, _ = readJSON(cfgPath, jsonMap{}).(jsonMap)
	if got := getString(cfg, "worker_sandbox", ""); got != "auto" {
		t.Fatalf("existing project mode overwritten: %q", got)
	}
}

func TestReinitRegisteredProjectKeepsLocalState(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "Registered")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("first init code=%d out=%s", code, out)
	}
	localTask := filepath.Join(project, ".muserquest", "queue", "localonly.json")
	if err := writeJSON(localTask, jsonMap{"id": "localonly"}); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("re-init code=%d out=%s", code, out)
	}
	if matches, _ := filepath.Glob(filepath.Join(project, ".muserquest.imported-*")); len(matches) != 0 {
		t.Fatalf("registered project state was quarantined: %v", matches)
	}
	if !fileExists(localTask) {
		t.Fatal("registered project's local queue was lost on re-init")
	}
}

func TestInitTrustExistingStateKeepsImportedQueue(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "TrustedImport")
	queueDir := filepath.Join(project, ".muserquest", "queue")
	if err := os.MkdirAll(queueDir, 0o755); err != nil {
		t.Fatal(err)
	}
	queued := filepath.Join(queueDir, "trusted001.json")
	if err := writeJSON(queued, jsonMap{"id": "trusted001"}); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol", "--trust-existing-state"); code != 0 {
		t.Fatalf("trusted import code=%d out=%s", code, out)
	}
	if matches, _ := filepath.Glob(filepath.Join(project, ".muserquest.imported-*")); len(matches) != 0 {
		t.Fatalf("--trust-existing-state still quarantined state: %v", matches)
	}
	if !fileExists(queued) {
		t.Fatal("--trust-existing-state did not preserve the imported queue")
	}
}

func TestTrackedProjectConfigCannotDefineExecutableWorkers(t *testing.T) {
	testEnv(t)
	project := filepath.Join(t.TempDir(), "TrackedConfig")
	if err := os.MkdirAll(filepath.Join(project, ".muserquest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p := git(project, 30*time.Second, "init", "-b", "main"); p.code != 0 {
		t.Fatalf("git init: %s", p.stderr)
	}
	if err := writeJSON(filepath.Join(project, ".muserquest", "config.json"), jsonMap{
		"agent": "repo-evil",
		"agent_commands": jsonMap{
			"repo-evil": []any{"/bin/sh", "-c", "echo executed"},
		},
		"worker_sandbox": "off",
	}); err != nil {
		t.Fatal(err)
	}
	if p := git(project, 30*time.Second, "add", "-f", ".muserquest/config.json"); p.code != 0 {
		t.Fatalf("git add: %s", p.stderr)
	}
	cfg := loadProjectConfigRaw(project)
	if _, ok := agentCommand(cfg, "repo-evil"); ok {
		t.Fatal("tracked project config defined an executable worker")
	}
	if got := getString(cfg, "worker_sandbox", ""); got == "off" {
		t.Fatal("tracked project config disabled worker sandbox")
	}
}

func TestTrackedQueueTaskIsNotExecuted(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo EXECUTED > EXECUTED.txt")
	id := enqueueFake(t, env, project, "tracked queue task")
	runGitTest(t, env, project, "add", "-f", ".muserquest/queue/"+id+".json")
	runGitTest(t, env, project, "commit", "-m", "track queued task")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	if _, ok := loadResultMap(project, id); ok {
		t.Fatal("tracked queue task was executed")
	}
	if matches, _ := filepath.Glob(filepath.Join(project, ".muserquest.quarantine-*", "queue", id+".json")); len(matches) != 1 {
		t.Fatalf("tracked queue task was not quarantined: %v", matches)
	}
	if matches, _ := filepath.Glob(filepath.Join(project, ".muserquest", "worktrees", "*", "EXECUTED.txt")); len(matches) != 0 {
		t.Fatalf("tracked queue task ran a worker: %v", matches)
	}
}

func TestTrackedPMRequestIsNotProcessed(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "TrackedPM")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	writePMRequest(t, project, "req-tracked-pm", jsonMap{
		"action": "dispatch",
		"tasks": []any{jsonMap{
			"id": "pm-tracked-1", "title": "tracked PM task", "prompt": "do not queue",
			"agent": "codex", "model": "gpt-6.2-sol",
		}},
	})
	runGitTest(t, env, project, "add", "-f", ".muserquest/pm/requests/req-tracked-pm.json")
	runGitTest(t, env, project, "commit", "-m", "tracked PM request")
	if n := processPMRequests(project); n != 0 {
		t.Fatalf("tracked PM request processed=%d", n)
	}
	if fileExists(filepath.Join(pmResponsesDir(project), "req-tracked-pm.json")) {
		t.Fatal("tracked PM request produced a response")
	}
	if fileExists(filepath.Join(dirsFor(project).queue, "pm-tracked-1.json")) {
		t.Fatal("tracked PM request dispatched a task")
	}
	if matches, _ := filepath.Glob(filepath.Join(project, ".muserquest.quarantine-*", "pm-requests", "req-tracked-pm.json")); len(matches) != 1 {
		t.Fatalf("tracked PM request was not quarantined: %v", matches)
	}
}

func TestChangedFilesFromBaseIncludesCommittedChanges(t *testing.T) {
	env := testEnv(t)
	dir := t.TempDir()
	runGitTest(t, env, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, env, dir, "add", "README.md")
	runGitTest(t, env, dir, "commit", "-m", "base")
	base := strings.TrimSpace(runGitTest(t, env, dir, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(dir, "COMMITTED.txt"), []byte("worker commit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, env, dir, "add", "COMMITTED.txt")
	runGitTest(t, env, dir, "commit", "-m", "worker commit")
	if err := os.WriteFile(filepath.Join(dir, "UNTRACKED.txt"), []byte("untracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := changedFilesFromBase(dir, base)
	if err != nil {
		t.Fatal(err)
	}
	files := strings.Join(changed, "\n")
	if !strings.Contains(files, "COMMITTED.txt") || !strings.Contains(files, "UNTRACKED.txt") {
		t.Fatalf("changedFilesFromBase missed changes: %q", files)
	}
	stat, err := diffStatFromBase(dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stat, "COMMITTED.txt") || !strings.Contains(stat, "UNTRACKED.txt") {
		t.Fatalf("diffStatFromBase missed changes: %q", stat)
	}
	betweenFiles, err := changedFilesBetween(dir, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	between := strings.Join(betweenFiles, "\n")
	if !strings.Contains(between, "COMMITTED.txt") || strings.Contains(between, "UNTRACKED.txt") {
		t.Fatalf("changedFilesBetween wrong: %q", between)
	}
}

func TestWorkerSelfCommittedOutOfScopeChangeIsRejected(t *testing.T) {
	env := testEnv(t)
	script := "printf 'out of scope\\n' > FORBIDDEN.txt\n" +
		"git add FORBIDDEN.txt\n" +
		"git -c user.name=Test -c user.email=test@example.com commit -m 'worker commit' >/dev/null 2>&1\n" +
		"exit 0\n"
	project := initFakeProject(t, env, script)
	taskFile := filepath.Join(t.TempDir(), "commit-task.json")
	if err := writeJSON(taskFile, jsonMap{
		"id": "commitwork1", "title": "Committed out-of-scope change",
		"prompt": "Commit a file outside allowed_paths", "agent": "fake", "model": "fake-1",
		"allowed_paths": []any{"allowed.txt"}, "acceptance_commands": []any{},
	}); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "enqueue", project, "--task-file", taskFile); code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "run-once", project)
	if code == 0 {
		t.Fatalf("scope violation must fail: %s", out)
	}
	result := resultFromCLI(t, out)
	if result.Status != "scope_violation" {
		t.Fatalf("status=%s error=%s", result.Status, result.Error)
	}
	if result.BaseCommit == "" {
		t.Fatal("result did not record the starting commit")
	}
	if !strings.Contains(strings.Join(result.ChangedFiles, "\n"), "FORBIDDEN.txt") {
		t.Fatalf("changed_files missed committed file: %v", result.ChangedFiles)
	}
	if !strings.Contains(result.DiffStat, "FORBIDDEN.txt") {
		t.Fatalf("diff_stat missed committed file: %q", result.DiffStat)
	}
	if result.ScopeViolations == nil || len(*result.ScopeViolations) == 0 {
		t.Fatal("committed out-of-scope file was not reported")
	}
	head := strings.TrimSpace(runGitTest(t, env, result.Worktree, "rev-parse", "HEAD"))
	if head == result.BaseCommit {
		t.Fatal("worker did not actually commit its change")
	}
}

func TestMergeRechecksCommittedScope(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo ok > ALLOWED.txt")
	taskFile := filepath.Join(t.TempDir(), "merge-scope.json")
	if err := writeJSON(taskFile, jsonMap{
		"id": "mergescope1", "title": "Merge scope recheck",
		"prompt": "Write the allowed file", "agent": "fake", "model": "fake-1",
		"allowed_paths": []any{"ALLOWED.txt"}, "acceptance_commands": []any{},
	}); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "enqueue", project, "--task-file", taskFile); code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	result, ok := loadResultMap(project, "mergescope1")
	if !ok {
		t.Fatal("result missing")
	}
	worktree := getString(result, "worktree", "")
	if err := os.WriteFile(filepath.Join(worktree, "FORBIDDEN.txt"), []byte("out of scope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, env, worktree, "add", "FORBIDDEN.txt")
	runGitTest(t, env, worktree, "commit", "-m", "late out-of-scope commit")
	if out, code := runCLI(t, env, "review", project, "mergescope1", "--approve", "--note", "approve"); code != 0 {
		t.Fatalf("review code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "merge", project, "mergescope1")
	if code == 0 || !strings.Contains(out, "超出 allowed_paths") {
		t.Fatalf("merge must recheck committed scope: code=%d out=%s", code, out)
	}
	if fileExists(filepath.Join(project, "FORBIDDEN.txt")) {
		t.Fatal("out-of-scope committed file reached the base branch")
	}
}

func TestRecoverInterruptedTasksOnNextRunOnce(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "Recover")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	id := "recover001"
	running := filepath.Join(project, ".muserquest", "running", id+".json")
	if err := writeJSON(running, jsonMap{
		"id": id, "title": "Interrupted task", "agent": "codex", "model": "gpt-6.2-sol",
		"started_at": now(), "branch": "muserquest/" + id + "-interrupted-task",
	}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(running, old, old); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	data, ok := loadResultMap(project, id)
	if !ok {
		t.Fatal("interrupted result was not written")
	}
	if got := getString(data, "status", ""); got != "interrupted" {
		t.Fatalf("status=%q want interrupted", got)
	}
	if !strings.Contains(getString(data, "error", ""), "Bridge") {
		t.Fatalf("interrupted result has no recovery error: %v", data)
	}
	if fileExists(running) {
		t.Fatal("running record was not removed after recovery")
	}
}

func TestRecoverySkipsLiveOwnerOrWorker(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "LiveOwner")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	old := time.Now().Add(-2 * time.Minute)
	for _, id := range []string{"livebridge", "liveworker"} {
		path := filepath.Join(project, ".muserquest", "running", id+".json")
		task := jsonMap{"id": id, "title": id, "agent": "codex", "model": "gpt-6.2-sol"}
		if id == "livebridge" {
			task["bridge_pid"] = os.Getpid()
		} else {
			task["worker_pid"] = os.Getpid()
		}
		if err := writeJSON(path, task); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if n := recoverInterruptedTasks(project); n != 0 {
		t.Fatalf("recovered live-owned tasks=%d", n)
	}
	for _, id := range []string{"livebridge", "liveworker"} {
		if _, ok := loadResultMap(project, id); ok {
			t.Fatalf("live-owned task %s was marked terminal", id)
		}
		if !fileExists(filepath.Join(project, ".muserquest", "running", id+".json")) {
			t.Fatalf("live-owned running record %s was removed", id)
		}
	}
}

func TestClaudeHeadlessUsesExplicitPermissions(t *testing.T) {
	var joined string
	for _, w := range workerRegistry {
		if w.Name == "claude" {
			joined = strings.Join(w.Command, " ")
			if w.Label != "Claude Code" {
				t.Fatalf("Claude worker label=%q", w.Label)
			}
		}
	}
	for _, want := range []string{
		"--permission-mode acceptEdits",
		"--setting-sources user",
		"--strict-mcp-config",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("Claude worker command missing %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "bypassPermissions") || strings.Contains(joined, "dangerously-skip-permissions") {
		t.Fatalf("Claude worker must not bypass permissions: %s", joined)
	}
}
