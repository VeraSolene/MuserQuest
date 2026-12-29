package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestWorkerSandboxPolicyProtectsSecretsAndStartupFiles(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS sandbox profile")
	}
	userHome := t.TempDir()
	mqHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("MUSERQUEST_HOME", mqHome)
	project := filepath.Join(t.TempDir(), "Policy")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if p := git(project, 30*time.Second, "init", "-b", "main"); p.code != 0 {
		t.Fatalf("git init: %s", p.stderr)
	}
	profile, err := writeWorkerSandboxProfile(project, project, "T1")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(profile)
	content, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	userHome = canonicalWorkerPath(userHome)
	mqHome = canonicalWorkerPath(mqHome)
	wants := []string{
		"(deny file-read* (subpath " + sbplString(mqHome) + "))",
		"(deny file-write* (literal " + sbplString(filepath.Join(userHome, ".zshrc")) + "))",
		"(deny file-write* (literal " + sbplString(filepath.Join(userHome, ".bashrc")) + "))",
		"(deny file-write* (subpath " + sbplString(filepath.Join(userHome, ".local", "bin")) + "))",
		"(deny file-write* (subpath " + sbplString(filepath.Join(userHome, "Library", "LaunchAgents")) + "))",
	}
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Fatalf("sandbox profile missing %q:\n%s", want, text)
		}
	}
}
