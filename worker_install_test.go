package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func hasCommands(names ...string) func(string) bool {
	set := map[string]bool{}
	for _, name := range names {
		set[name] = true
	}
	return func(name string) bool { return set[name] }
}

func envWithout(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return out
}

func envWith(env []string, key, value string) []string {
	env = envWithout(env, key)
	return append(env, key+"="+value)
}

func TestWorkerInstallSpecs(t *testing.T) {
	codex := workerInstallSpecs("codex", "darwin", hasCommands("npm", "brew"))
	if len(codex) < 2 || codex[0].Name != "npm" || codex[0].Args[0] != "install" ||
		codex[0].Args[len(codex[0].Args)-1] != "@openai/codex@latest" {
		t.Fatalf("codex install order wrong: %+v", codex)
	}
	if !strings.Contains(strings.Join(codex[1].Args, " "), "--cask codex") {
		t.Fatalf("codex brew fallback missing: %+v", codex)
	}

	gemini := workerInstallSpecs("gemini", "linux", hasCommands("brew"))
	if len(gemini) != 1 || gemini[0].Name != "brew" || gemini[0].Args[1] != "gemini-cli" {
		t.Fatalf("gemini brew fallback wrong: %+v", gemini)
	}

	claude := workerInstallSpecs("claude", "darwin", hasCommands("bash", "curl", "npm"))
	if len(claude) != 2 || claude[0].Name != "bash" ||
		!strings.Contains(strings.Join(claude[0].Args, " "), "https://claude.ai/install.sh") ||
		claude[1].Name != "npm" {
		t.Fatalf("claude install specs wrong: %+v", claude)
	}
	claudeWin := workerInstallSpecs("claude", "windows", hasCommands("powershell.exe", "npm"))
	if len(claudeWin) != 2 || claudeWin[0].Name != "powershell.exe" ||
		!strings.Contains(strings.Join(claudeWin[0].Args, " "), "https://claude.ai/install.ps1") {
		t.Fatalf("claude Windows specs wrong: %+v", claudeWin)
	}

	opencode := workerInstallSpecs("opencode", "windows", hasCommands("npm"))
	if len(opencode) != 1 || opencode[0].Name != "npm" ||
		opencode[0].Args[len(opencode[0].Args)-1] != "@opencode/cli@latest" {
		t.Fatalf("opencode Windows specs wrong: %+v", opencode)
	}
	opencodeUnix := workerInstallSpecs("opencode", "linux", hasCommands("bash", "wget", "npm", "brew"))
	if len(opencodeUnix) != 3 || !strings.Contains(strings.Join(opencodeUnix[0].Args, " "), "https://opencode.ai/v2/install") {
		t.Fatalf("opencode Unix specs wrong: %+v", opencodeUnix)
	}

	if specs := workerInstallSpecs("codex", "linux", hasCommands()); len(specs) != 0 {
		t.Fatalf("codex without npm/brew should have no auto installer: %+v", specs)
	}
	if specs := workerInstallSpecs("unknown", "darwin", hasCommands("npm", "brew", "bash", "curl")); len(specs) != 0 {
		t.Fatalf("unknown worker must not have specs: %+v", specs)
	}
}

func TestInitAutoInstallsUninstalledWorkerWithOfficialNpm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake npm installer uses sh")
	}
	if geminiInstalledForTest() {
		t.Skip("real Gemini CLI is already installed on PATH")
	}
	fakeBin := t.TempDir()
	prefix := t.TempDir()
	npmScript := `#!/bin/sh
set -eu
if [ "${1:-}" = "prefix" ]; then
  printf '%s\n' "$FAKE_NPM_PREFIX"
  exit 0
fi
if [ "${1:-}" = "install" ]; then
  mkdir -p "$FAKE_NPM_PREFIX/bin"
  cat > "$FAKE_NPM_PREFIX/bin/gemini" <<'SCRIPT'
#!/bin/sh
if [ "${1:-}" = "models" ]; then
  printf '%s\n' '[{"id":"gemini-test","displayName":"Gemini Test"}]'
  exit 0
fi
if [ "${1:-}" = "--version" ]; then
  echo "gemini-fake 0.0.0"
  exit 0
fi
echo "fake gemini"
SCRIPT
  chmod +x "$FAKE_NPM_PREFIX/bin/gemini"
  exit 0
fi
exit 1
`
	if err := os.WriteFile(filepath.Join(fakeBin, "npm"), []byte(npmScript), 0o755); err != nil {
		t.Fatal(err)
	}
	env := envWithout(testEnv(t), "MUSERQUEST_NO_AUTO_INSTALL")
	env = envWith(env, "FAKE_NPM_PREFIX", prefix)
	env = envWith(env, "PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	project := filepath.Join(t.TempDir(), "GeminiApp")
	out, code := runCLI(t, env, "init", project, "--agent", "gemini", "--model", "gemini-test")
	if code != 0 {
		t.Fatalf("init with auto-install code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "正在自动安装") || !strings.Contains(out, "已自动安装") {
		t.Fatalf("auto-install progress/output missing:\n%s", out)
	}
	if !fileExists(filepath.Join(prefix, "bin", "gemini")) {
		t.Fatal("fake npm did not create the fake gemini binary")
	}
	cfg, _ := readJSON(filepath.Join(project, ".muserquest", "config.json"), nil).(jsonMap)
	if getString(cfg, "agent", "") != "gemini" || getString(cfg, "default_model", "") != "gemini-test" {
		t.Fatalf("init config after auto-install: %v", cfg)
	}
}
