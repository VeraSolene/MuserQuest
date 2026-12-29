package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func installerEnv(home string, extra ...string) []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "HOME", "MUSERQUEST_HOME", "MUSERQUEST_WORKSPACE", "MUSERQUEST_SKIP_MUSE_AUTH",
			"MUSERQUEST_NO_AUTO_INSTALL":
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "HOME="+home, "MUSERQUEST_NO_AUTO_INSTALL=1")
	return append(env, extra...)
}

func TestInstallCreatesWorkspaceAndPrintsMuseAuthorization(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is the Unix installer")
	}
	home := t.TempDir()
	src := t.TempDir()
	bin := filepath.Join(src, "muserquest")
	data, err := os.ReadFile(testBinary)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	scriptData, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(src, "install.sh")
	if err := os.WriteFile(script, scriptData, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", script, "--yes", "--agent", "codex")
	cmd.Env = installerEnv(home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, out)
	}
	text := string(out)
	workspace := filepath.Join(home, "muserquest")
	if !fileExists(workspace) || !fileExists(filepath.Join(workspace, "projects")) {
		t.Fatalf("workspace/projects not created under %s:\n%s", home, text)
	}
	for _, want := range []string{
		"已创建 MuserQuest 顶层工作目录：" + workspace,
		"Muse 授权目录",
		"Settings → File system access → Allowed folders",
		"muserquest init \"" + filepath.Join(workspace, "projects", "MyApp") + "\"",
		"创建项目时会列出 Worker 和模型供选择",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("install output missing %q:\n%s", want, text)
		}
	}

	// Re-running the installer must preserve user files in an existing workspace.
	keep := filepath.Join(workspace, "KEEP-ME.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("bash", script, "--yes", "--agent", "codex")
	cmd.Env = installerEnv(home)
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("second install.sh failed: %v\n%s", err, out)
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "keep" {
		t.Fatalf("existing workspace content changed: err=%v data=%q", err, data)
	}
	if !strings.Contains(string(out), "使用已有 MuserQuest 顶层工作目录") {
		t.Fatalf("existing workspace not reported:\n%s", out)
	}
}

func TestInstallWorkspaceOverrideAndSkipAuthorization(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is the Unix installer")
	}
	home := t.TempDir()
	workspace := filepath.Join(home, "custom-workspace")
	src := t.TempDir()
	data, err := os.ReadFile(testBinary)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "muserquest"), data, 0o755); err != nil {
		t.Fatal(err)
	}
	scriptData, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(src, "install.sh")
	if err := os.WriteFile(script, scriptData, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", script, "--yes", "--agent", "codex")
	cmd.Env = installerEnv(home,
		"MUSERQUEST_WORKSPACE="+workspace,
		"MUSERQUEST_SKIP_MUSE_AUTH=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, out)
	}
	text := string(out)
	if !fileExists(filepath.Join(workspace, "projects")) {
		t.Fatalf("custom workspace not created: %s\n%s", workspace, text)
	}
	if !strings.Contains(text, "已跳过 Muse 授权目录步骤") {
		t.Fatalf("skip authorization message missing:\n%s", text)
	}
}
