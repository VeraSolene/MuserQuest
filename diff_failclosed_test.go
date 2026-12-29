package main

import (
	"path/filepath"
	"testing"
)

func TestDiffHelpersFailClosedOutsideGitRepository(t *testing.T) {
	dir := t.TempDir()
	if _, err := changedEntries(dir); err == nil {
		t.Fatal("changedEntries accepted a non-Git directory")
	}
	if _, err := changedFiles(dir); err == nil {
		t.Fatal("changedFiles accepted a non-Git directory")
	}
	if _, err := changedFilesFromBase(dir, "HEAD"); err == nil {
		t.Fatal("changedFilesFromBase accepted a non-Git directory")
	}
	if _, err := changedFilesBetween(dir, "HEAD", "HEAD"); err == nil {
		t.Fatal("changedFilesBetween accepted a non-Git directory")
	}
	if _, err := diffStat(dir); err == nil {
		t.Fatal("diffStat accepted a non-Git directory")
	}
	if _, err := diffStatFromBase(dir, "HEAD"); err == nil {
		t.Fatal("diffStatFromBase accepted a non-Git directory")
	}
}

func TestDiffHelpersRejectMissingBaseAndBranch(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "DiffMissingBase")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	if _, err := changedFilesFromBase(project, ""); err == nil {
		t.Fatal("changedFilesFromBase fell back to worktree status when base was missing")
	}
	if _, err := changedFilesBetween(project, "", "HEAD"); err == nil {
		t.Fatal("changedFilesBetween accepted a missing base")
	}
	if _, err := diffStatFromBase(project, ""); err == nil {
		t.Fatal("diffStatFromBase fell back to HEAD when base was missing")
	}
	if _, err := codeFingerprint(project, jsonMap{"id": "missing-branch", "branch": "does-not-exist"}); err == nil {
		t.Fatal("codeFingerprint accepted a missing task branch")
	}
}
