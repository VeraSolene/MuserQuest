//go:build !windows

package main

import (
	"path/filepath"
	"testing"
)

func TestExternalSandboxWrapper(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo external > EXTERNAL_OK.txt")
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["worker_sandbox"] = "external"
	cfg["worker_sandbox_command"] = []any{"sh", "-c", `exec "$@"`, "sh"}
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	enqueueFake(t, env, project, "external wrapper")
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("external wrapper run-once code=%d out=%s", code, out)
	}
	result := resultFromCLI(t, out)
	if result.Status != "needs_review" {
		t.Fatalf("external wrapper status=%s error=%s", result.Status, result.Error)
	}
	if !fileExists(filepath.Join(result.Worktree, "EXTERNAL_OK.txt")) {
		t.Fatal("external wrapper did not run the worker")
	}
}
