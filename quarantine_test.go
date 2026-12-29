package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuarantineListAndClean(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "QuarantineList")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	name := ".muserquest.imported-test"
	if err := os.MkdirAll(filepath.Join(project, name), 0o755); err != nil {
		t.Fatal(err)
	}
	out, code := runCLI(t, env, "quarantine", "list", project)
	if code != 0 || !strings.Contains(out, name) {
		t.Fatalf("list code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "quarantine", "clean", project); code == 0 {
		t.Fatalf("clean without --yes must fail: %s", out)
	}
	if !fileExists(filepath.Join(project, name)) {
		t.Fatal("clean without --yes removed quarantine state")
	}
	if out, code := runCLI(t, env, "quarantine", "clean", project, "--yes"); code != 0 {
		t.Fatalf("clean code=%d out=%s", code, out)
	}
	if fileExists(filepath.Join(project, name)) {
		t.Fatal("clean --yes left quarantine state behind")
	}
}

func TestQuarantineRestoreReplacesCurrentStateAndKeepsBackup(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "QuarantineRestore")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	current := filepath.Join(project, ".muserquest", "current.txt")
	if err := os.WriteFile(current, []byte("current\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	name := ".muserquest.imported-test"
	backup := filepath.Join(project, name)
	if err := os.MkdirAll(backup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "restored.txt"), []byte("restored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "quarantine", "restore", project, name); code == 0 {
		t.Fatalf("restore without --yes must fail: %s", out)
	}
	if !fileExists(current) || !fileExists(filepath.Join(backup, "restored.txt")) {
		t.Fatal("restore without --yes changed project state")
	}
	out, code := runCLI(t, env, "quarantine", "restore", project, name, "--yes")
	if code != 0 {
		t.Fatalf("restore code=%d out=%s", code, out)
	}
	if !fileExists(filepath.Join(project, ".muserquest", "restored.txt")) {
		t.Fatal("restored state is not active")
	}
	if fileExists(current) {
		t.Fatal("pre-restore state is still active")
	}
	if fileExists(backup) {
		t.Fatal("quarantine directory still exists after restore")
	}
	replaced, _ := filepath.Glob(filepath.Join(project, ".muserquest.replaced-*"))
	if len(replaced) != 1 || !fileExists(filepath.Join(replaced[0], "current.txt")) {
		t.Fatalf("pre-restore state was not preserved: %v", replaced)
	}
}

func TestQuarantineRestoreRejectsTrackedState(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "QuarantineReject")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	name := ".muserquest.quarantine-test"
	if err := os.MkdirAll(filepath.Join(project, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "quarantine", "restore", project, name, "--yes"); code == 0 {
		t.Fatalf("tracked-state quarantine must not be restorable as project state: %s", out)
	}
}
