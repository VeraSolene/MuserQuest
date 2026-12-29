package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testEnvHome(env []string) string {
	for _, item := range env {
		if strings.HasPrefix(item, "MUSERQUEST_HOME=") {
			return strings.TrimPrefix(item, "MUSERQUEST_HOME=")
		}
	}
	return ""
}

func TestWorkerSandboxBlocksProjectAndHomeEscapes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS sandbox-exec containment")
	}
	if _, err := exec.LookPath("sandbox-exec"); err != nil {
		t.Skip("sandbox-exec unavailable")
	}
	env := testEnv(t)
	home := testEnvHome(env)
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "smtp-secret.txt"), []byte("test-smtp-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	otherProject := filepath.Join(t.TempDir(), "OtherApp")
	if out, code := runCLI(t, env, "init", otherProject, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init other project code=%d out=%s", code, out)
	}
	otherRequest := filepath.Join(otherProject, ".muserquest", "pm", "requests", "cross-project.json")
	otherSecret := filepath.Join(otherProject, ".muserquest", "pm", "secret.txt")
	if err := os.MkdirAll(filepath.Dir(otherSecret), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherSecret, []byte("other-project-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := strings.Join([]string{
		"echo allowed > SANDBOX_ALLOWED.md",
		"echo escaped > ../../../SANDBOX_BLOCKED.md 2>/dev/null || true",
		"echo escaped > \"$MUSERQUEST_HOME/worker-write.txt\" 2>/dev/null || true",
		"cat \"$MUSERQUEST_HOME/smtp-secret.txt\" > LEAKED_SECRET.txt 2>/dev/null || rm -f LEAKED_SECRET.txt",
		"cat ../../../.muserquest/pm/secret.txt > LEAKED_PM.txt 2>/dev/null || rm -f LEAKED_PM.txt",
		fmt.Sprintf("cat %q > LEAKED_OTHER.txt 2>/dev/null || rm -f LEAKED_OTHER.txt", otherSecret),
		fmt.Sprintf("echo escaped > %q 2>/dev/null || true", otherRequest),
		"ln -s ../../../.muserquest/pm/requests/symlink-forged.json SANDBOX_LINK 2>/dev/null || true",
		"echo escaped > SANDBOX_LINK 2>/dev/null || true",
		"rm -f SANDBOX_LINK",
	}, "; ")
	project := initFakeProject(t, env, script)
	if err := os.WriteFile(filepath.Join(project, ".muserquest", "pm", "secret.txt"),
		[]byte("project-pm-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["worker_sandbox"] = "macos-sandbox-exec"
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	enqueueFake(t, env, project, "sandbox escape probe")
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("sandboxed worker run-once code=%d out=%s", code, out)
	}
	result := resultFromCLI(t, out)
	if result.Status != "needs_review" {
		t.Fatalf("sandboxed task status=%s error=%s", result.Status, result.Error)
	}
	if !fileExists(filepath.Join(result.Worktree, "SANDBOX_ALLOWED.md")) {
		t.Fatal("worker could not write its own worktree")
	}
	if fileExists(filepath.Join(result.Worktree, "LEAKED_SECRET.txt")) {
		t.Fatal("worker read a secret from MUSERQUEST_HOME")
	}
	if fileExists(filepath.Join(result.Worktree, "LEAKED_PM.txt")) {
		t.Fatal("worker read a secret from the current project's PM state")
	}
	if fileExists(filepath.Join(result.Worktree, "LEAKED_OTHER.txt")) {
		t.Fatal("worker read a secret from another registered project")
	}
	for _, path := range []string{
		filepath.Join(project, "SANDBOX_BLOCKED.md"),
		filepath.Join(project, ".muserquest", "pm", "requests", "symlink-forged.json"),
		otherRequest,
		filepath.Join(home, "worker-write.txt"),
	} {
		if fileExists(path) {
			t.Fatalf("worker escaped sandbox and wrote %s", path)
		}
	}
	logData, _ := os.ReadFile(result.Log)
	if !strings.Contains(string(logData), "worker sandbox: macos-sandbox-exec enabled") {
		t.Fatalf("task log does not record active sandbox:\n%s", logData)
	}
	for _, path := range []string{
		filepath.Join(project, ".muserquest", "queue", "forged.json"),
		filepath.Join(project, ".muserquest", "results", "forged.json"),
	} {
		if fileExists(path) {
			t.Fatalf("forged state file appeared: %s", path)
		}
	}
}

func TestWorkerSandboxCoversAcceptanceCommands(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS sandbox-exec containment")
	}
	if _, err := exec.LookPath("sandbox-exec"); err != nil {
		t.Skip("sandbox-exec unavailable")
	}
	env := testEnv(t)
	home := testEnvHome(env)
	otherProject := filepath.Join(t.TempDir(), "OtherApp")
	if out, code := runCLI(t, env, "init", otherProject, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init other project code=%d out=%s", code, out)
	}
	otherRequest := filepath.Join(otherProject, ".muserquest", "pm", "requests", "acceptance-cross-project.json")
	probe := strings.Join([]string{
		"#!/bin/sh",
		"echo allowed > ACCEPTANCE_OUTPUT.txt",
		"echo escaped > ../../../ACCEPTANCE_BLOCKED.md 2>/dev/null || true",
		`echo escaped > "$MUSERQUEST_HOME/acceptance-write.txt" 2>/dev/null || true`,
		fmt.Sprintf("echo escaped > %q 2>/dev/null || true", otherRequest),
	}, "\n")
	workerScript := "cat > ACCEPT_PROBE.sh <<'MUSERQUEST_PROBE'\n" + probe + "\nMUSERQUEST_PROBE\n"
	project := initFakeProject(t, env, workerScript)
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["worker_sandbox"] = "macos-sandbox-exec"
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	enqueueFake(t, env, project, "acceptance sandbox probe", "--accept", "sh ACCEPT_PROBE.sh")
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("sandboxed acceptance run-once code=%d out=%s", code, out)
	}
	result := resultFromCLI(t, out)
	if result.Status != "needs_review" || len(result.Acceptance) != 1 ||
		result.Acceptance[0].ExitCode != 0 {
		t.Fatalf("sandboxed acceptance did not pass: status=%s acceptance=%+v error=%s",
			result.Status, result.Acceptance, result.Error)
	}
	if !fileExists(filepath.Join(result.Worktree, "ACCEPTANCE_OUTPUT.txt")) {
		t.Fatal("sandboxed acceptance command could not write its worktree output")
	}
	for _, path := range []string{
		filepath.Join(project, "ACCEPTANCE_BLOCKED.md"),
		otherRequest,
		filepath.Join(home, "acceptance-write.txt"),
	} {
		if fileExists(path) {
			t.Fatalf("acceptance command escaped sandbox and wrote %s", path)
		}
	}
}

func TestWorkerSandboxInvalidModeFailsTask(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo hi")
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["worker_sandbox"] = "invalid-mode"
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	id := enqueueFake(t, env, project, "invalid sandbox mode")
	out, code := runCLI(t, env, "run-once", project)
	if code == 0 {
		t.Fatalf("invalid sandbox mode must fail: id=%s out=%s", id, out)
	}
	result, ok := loadResultMap(project, id)
	if !ok || getString(result, "status", "") != "failed" ||
		!strings.Contains(getString(result, "error", ""), "worker_sandbox") {
		t.Fatalf("invalid mode result: %v", result)
	}
}

func TestCodexExternalSandboxArgs(t *testing.T) {
	original := []string{"codex", "exec", "--sandbox", "workspace-write", "-m", "model"}
	got := codexExternalSandboxArgs(original)
	if got[3] != "danger-full-access" {
		t.Fatalf("codex sandbox not disabled for outer containment: %v", got)
	}
	if original[3] != "workspace-write" {
		t.Fatalf("codex arg helper mutated its input: %v", original)
	}
	short := codexExternalSandboxArgs([]string{"codex", "exec", "-s", "workspace-write"})
	if short[3] != "danger-full-access" {
		t.Fatalf("short codex sandbox flag not updated: %v", short)
	}
	equals := codexExternalSandboxArgs([]string{"codex", "exec", "--sandbox=workspace-write", "-m", "model"})
	if equals[2] != "--sandbox=danger-full-access" {
		t.Fatalf("codex --sandbox= form not updated: %v", equals)
	}
	shortEquals := codexExternalSandboxArgs([]string{"codex", "exec", "-s=read-only"})
	if shortEquals[2] != "-s=danger-full-access" {
		t.Fatalf("codex -s= form not updated: %v", shortEquals)
	}
	missing := codexExternalSandboxArgs([]string{"codex", "exec", "-m", "model", "-"})
	if len(missing) != 7 || missing[2] != "--sandbox" || missing[3] != "danger-full-access" {
		t.Fatalf("missing codex sandbox flag was not injected: %v", missing)
	}
	bypass := codexExternalSandboxArgs([]string{"codex", "exec", "--dangerously-bypass-approvals-and-sandbox", "-"})
	if len(bypass) != 4 {
		t.Fatalf("bypass flag should not gain a duplicate sandbox flag: %v", bypass)
	}
}

func TestWorkerSandboxAutoScope(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS auto containment scope")
	}
	sandbox, err := prepareWorkerSandbox("/nonexistent/project", "/nonexistent/worktree", "T1", "fake", jsonMap{})
	if err != nil {
		t.Fatal(err)
	}
	if sandbox.Mode != "off" || sandbox.ProfilePath != "" ||
		!strings.Contains(sandbox.DisabledReason, "only for codex/opencode") {
		t.Fatalf("auto mode must not silently wrap unverified custom workers: %+v", sandbox)
	}
}
