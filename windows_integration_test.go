//go:build windows

package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initWindowsFakeProject(t *testing.T, env []string, command []any) string {
	t.Helper()
	project := filepath.Join(t.TempDir(), "WindowsApp")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["agent_commands"] = jsonMap{"winfake": command}
	cfg["worker_sandbox"] = "off"
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	return project
}

func TestWindowsWorkerExecutionReviewMerge(t *testing.T) {
	env := testEnv(t)
	project := initWindowsFakeProject(t, env,
		[]any{"cmd.exe", "/c", "echo hello> WINDOWS_OK.txt"})
	out, code := runCLI(t, env, "enqueue", project,
		"--title", "windows worker smoke", "--prompt", "create WINDOWS_OK.txt",
		"--agent", "winfake", "--model", "win-model",
		"--accept", "if not exist WINDOWS_OK.txt exit /b 1")
	if code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	result := resultFromCLI(t, out)
	if result.Status != "needs_review" {
		t.Fatalf("status=%s error=%s", result.Status, result.Error)
	}
	if !fileExists(filepath.Join(result.Worktree, "WINDOWS_OK.txt")) {
		t.Fatalf("worker output missing from worktree %s", result.Worktree)
	}
	if out, code := runCLI(t, env, "review", project, result.ID, "--approve", "--note", "windows smoke"); code != 0 {
		t.Fatalf("review code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, result.ID); code != 0 {
		t.Fatalf("merge code=%d out=%s", code, out)
	}
	if !fileExists(filepath.Join(project, "WINDOWS_OK.txt")) {
		t.Fatal("merged Windows worker output is missing from the base branch")
	}
}

func TestWindowsCancelRunningWorker(t *testing.T) {
	env := testEnv(t)
	project := initWindowsFakeProject(t, env,
		[]any{"cmd.exe", "/c", "ping -n 30 127.0.0.1 > NUL"})
	out, code := runCLI(t, env, "enqueue", project,
		"--title", "windows long task", "--prompt", "wait",
		"--agent", "winfake", "--model", "win-model")
	if code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	queued := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
	if len(queued) != 1 {
		t.Fatalf("queued tasks: %v", queued)
	}
	id := strings.TrimSuffix(filepath.Base(queued[0]), ".json")
	cmd := exec.Command(testBinary, "run-once", project)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	runningPath := filepath.Join(project, ".muserquest", "running", id+".json")
	deadline := time.Now().Add(15 * time.Second)
	for {
		if task, ok := readJSON(runningPath, nil).(jsonMap); ok {
			if pid, ok := toInt(task["worker_pid"]); ok && pid > 1 {
				break
			}
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("worker pid never recorded")
		}
		time.Sleep(100 * time.Millisecond)
	}
	out, code = runCLI(t, env, "cancel", project, id)
	if code != 0 || !strings.Contains(out, "已取消") {
		t.Fatalf("cancel code=%d out=%s", code, out)
	}
	_ = cmd.Wait()
	data, ok := loadResultMap(project, id)
	if !ok || getString(data, "status", "") != "cancelled" {
		t.Fatalf("result after cancel: %v", data)
	}
	if !fileExists(filepath.Join(project, ".muserquest", "worktrees", id)) {
		t.Fatal("worktree must be kept after cancel")
	}
	if !fileExists(filepath.Join(project, ".muserquest", "logs", id+".log")) {
		t.Fatal("log must be kept after cancel")
	}
}

func TestWindowsRequiredIsolationNeedsExternalCommand(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "WindowsStrict")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	if getString(cfg, "worker_sandbox", "") != "required" {
		t.Fatalf("new Windows project worker_sandbox=%q want required", getString(cfg, "worker_sandbox", ""))
	}
	cfg["agent_commands"] = jsonMap{"winfake": []any{"cmd.exe", "/c", "echo should-not-run> UNSAFE.txt"}}
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	out, code := runCLI(t, env, "enqueue", project,
		"--title", "strict windows task", "--prompt", "must be refused",
		"--agent", "winfake", "--model", "win-model")
	if code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code == 0 {
		t.Fatalf("strict Windows task without external isolation must fail: %s", out)
	}
	result := resultFromCLI(t, out)
	if result.Status != "failed" || !strings.Contains(result.Error, "worker_sandbox") {
		t.Fatalf("unexpected strict result: status=%s error=%s", result.Status, result.Error)
	}
	if fileExists(filepath.Join(project, "UNSAFE.txt")) {
		t.Fatal("unsandboxed worker executed despite required isolation")
	}
}
