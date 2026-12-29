package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestProjectConfigIsIgnoredByDefault(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "ConfigIgnored")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	check := git(project, 30*time.Second, "check-ignore", "-q", "--", ".muserquest/config.json")
	if check.code != 0 {
		t.Fatal(".muserquest/config.json is not ignored by a new project")
	}
}
