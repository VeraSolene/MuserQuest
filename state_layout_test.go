package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateDirectorySymlinkIsRejected(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "StateSymlink")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	outside := t.TempDir()
	queue := filepath.Join(project, ".muserquest", "queue")
	if err := os.RemoveAll(queue); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, queue); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	out, code := runCLI(t, env, "enqueue", project,
		"--title", "must not escape", "--prompt", "do nothing",
		"--agent", "codex", "--model", "gpt-6.2-sol")
	if code == 0 {
		t.Fatalf("enqueue accepted a symlinked state directory: %s", out)
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("enqueue wrote outside the project through a symlink: %v", entries)
	}
}

func TestStateRootSymlinkIsRejected(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "StateRootSymlink")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	base := filepath.Join(project, ".muserquest")
	real := filepath.Join(project, ".muserquest.real")
	if err := os.Rename(base, real); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, base); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	out, code := runCLI(t, env, "enqueue", project,
		"--title", "must not escape", "--prompt", "do nothing",
		"--agent", "codex", "--model", "gpt-6.2-sol")
	if code == 0 {
		t.Fatalf("enqueue accepted a symlinked state root: %s", out)
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("enqueue wrote outside the project through the state root: %v", entries)
	}
}

func TestStateGitignoreSymlinkIsRejected(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "StateIgnoreSymlink")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	outside := filepath.Join(t.TempDir(), "outside-ignore")
	if err := os.WriteFile(outside, []byte("untouched\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ignore := filepath.Join(project, ".muserquest", ".gitignore")
	if err := os.Remove(ignore); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, ignore); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	out, code := runCLI(t, env, "enqueue", project,
		"--title", "must not follow ignore", "--prompt", "do nothing",
		"--agent", "codex", "--model", "gpt-6.2-sol")
	if code == 0 {
		t.Fatalf("enqueue accepted a symlinked state ignore file: %s", out)
	}
	data, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "untouched\n" {
		t.Fatalf("state ignore symlink target was modified: %q", data)
	}
}
