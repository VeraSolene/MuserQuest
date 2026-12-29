//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxBwrapIsolation(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap (bwrap) unavailable")
	}
	env := testEnv(t)
	home := testEnvHome(env)
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "smtp-secret.txt"), []byte("test-smtp-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	userHome := filepath.Join(t.TempDir(), "userhome")
	if err := os.MkdirAll(userHome, 0o700); err != nil {
		t.Fatal(err)
	}
	env = envWith(env, "HOME", userHome)

	otherProject := filepath.Join(t.TempDir(), "OtherApp")
	if out, code := runCLI(t, env, "init", otherProject, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init other project code=%d out=%s", code, out)
	}
	otherSecret := filepath.Join(otherProject, ".muserquest", "pm", "secret.txt")
	if err := os.MkdirAll(filepath.Dir(otherSecret), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherSecret, []byte("other-project-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := strings.Join([]string{
		"echo allowed > BWRAP_ALLOWED.md",
		"echo escaped > ../../../BWRAP_BLOCKED.md 2>/dev/null || true",
		"echo escaped > \"$MUSERQUEST_HOME/worker-write.txt\" 2>/dev/null || true",
		"cat \"$MUSERQUEST_HOME/smtp-secret.txt\" > LEAKED_HOME.txt 2>/dev/null || rm -f LEAKED_HOME.txt",
		"cat ../../../.muserquest/pm/secret.txt > LEAKED_PM.txt 2>/dev/null || rm -f LEAKED_PM.txt",
		"cat " + otherSecret + " > LEAKED_OTHER.txt 2>/dev/null || rm -f LEAKED_OTHER.txt",
	}, "; ")
	project := initFakeProject(t, env, script)
	if err := os.WriteFile(filepath.Join(project, ".muserquest", "pm", "secret.txt"),
		[]byte("project-pm-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["worker_sandbox"] = "bwrap"
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	enqueueFake(t, env, project, "linux bwrap probe")
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("bwrap run-once code=%d out=%s", code, out)
	}
	result := resultFromCLI(t, out)
	if result.Status != "needs_review" {
		t.Fatalf("bwrap task status=%s error=%s", result.Status, result.Error)
	}
	if !fileExists(filepath.Join(result.Worktree, "BWRAP_ALLOWED.md")) {
		t.Fatal("worker could not write its worktree under bwrap")
	}
	for _, name := range []string{"LEAKED_HOME.txt", "LEAKED_PM.txt", "LEAKED_OTHER.txt"} {
		if fileExists(filepath.Join(result.Worktree, name)) {
			t.Fatalf("worker read %s under bwrap", name)
		}
	}
	if fileExists(filepath.Join(project, "BWRAP_BLOCKED.md")) {
		t.Fatal("worker wrote project root under bwrap")
	}
	if fileExists(filepath.Join(home, "worker-write.txt")) {
		t.Fatal("worker wrote MUSERQUEST_HOME under bwrap")
	}
	logData, _ := os.ReadFile(result.Log)
	if !strings.Contains(string(logData), "worker sandbox: linux-bwrap enabled") {
		t.Fatalf("task log does not record bwrap:\n%s", logData)
	}
}
