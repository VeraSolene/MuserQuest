package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var testBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "muserquest-test-bin")
	if err != nil {
		panic(err)
	}
	testBinary = filepath.Join(dir, "muserquest")
	if runtime.GOOS == "windows" {
		testBinary += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", testBinary, ".")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func testEnv(t *testing.T) []string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	// Some PM tests call processPMRequests directly in the test process;
	// without this the Coordinator would register tasks in the real user
	// home while child CLI processes use the temporary one.
	t.Setenv("MUSERQUEST_HOME", home)
	return append(os.Environ(),
		"MUSERQUEST_HOME="+home,
		"MUSERQUEST_NO_AUTO_INSTALL=1",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
}

func runCLI(t *testing.T, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(testBinary, args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("run %v: %v", args, err)
		}
	}
	return string(out), code
}

func TestInitEnqueueDryRun(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "MyApp")
	out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol")
	if code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	if !fileExists(filepath.Join(project, "AGENTS.md")) {
		t.Fatal("AGENTS.md not created")
	}
	if !fileExists(filepath.Join(project, ".muserquest", "config.json")) {
		t.Fatal("project config not created")
	}
	out, code = runCLI(t, env, "enqueue", project, "--title", "dry task",
		"--prompt", "do nothing", "--dry-run", "--accept", "echo 1")
	if code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	var result taskResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("result JSON: %v\n%s", err, out)
	}
	if result.Status != "needs_review" {
		t.Fatalf("status=%s", result.Status)
	}
	if !fileExists(result.Worktree) {
		t.Fatal("worktree missing")
	}
}

func TestServiceStatus(t *testing.T) {
	out, code := runCLI(t, testEnv(t), "service", "status")
	if code != 0 || !strings.Contains(out, "Bridge") {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

func TestDoctorRuns(t *testing.T) {
	out, _ := runCLI(t, testEnv(t), "doctor", "--agent", "codex")
	if !strings.Contains(out, "MuserQuest 环境检查") {
		t.Fatalf("doctor out=%s", out)
	}
	if strings.Contains(out, "Python") {
		t.Fatalf("doctor must not require Python: %s", out)
	}
}

func TestVersionAndHelp(t *testing.T) {
	out, code := runCLI(t, testEnv(t), "--version")
	if code != 0 || strings.TrimSpace(out) != version {
		t.Fatalf("version code=%d out=%q", code, out)
	}
	out, code = runCLI(t, testEnv(t), "--help")
	if code != 0 || !strings.Contains(out, "enqueue") {
		t.Fatalf("help code=%d out=%s", code, out)
	}
}

// --- security regression tests (ported from the Python core's 0.2.1 suite) ---

func TestTaskIDPathTraversalRejected(t *testing.T) {
	for _, bad := range []string{"../../evil", "..", "a/b", "-flag", ""} {
		if _, err := normalizeTask(jsonMap{"id": bad, "prompt": "x"}, t.TempDir()); err == nil {
			t.Fatalf("id %q must be rejected", bad)
		}
	}
}

func TestModelAndEffortValidation(t *testing.T) {
	dir := t.TempDir()
	if _, err := normalizeTask(jsonMap{"prompt": "x", "model": "--dangerous"}, dir); err == nil {
		t.Fatal("flag-like model must be rejected")
	}
	if _, err := normalizeTask(jsonMap{"prompt": "x", "effort": "turbo"}, dir); err == nil {
		t.Fatal("unknown effort must be rejected")
	}
	if _, err := normalizeTask(jsonMap{"prompt": "x", "allowed_paths": []any{"../outside"}}, dir); err == nil {
		t.Fatal("escaping allowed_paths must be rejected")
	}
	if _, err := normalizeTask(jsonMap{"prompt": "x", "timeout_seconds": 0}, dir); err == nil {
		t.Fatal("timeout 0 must be rejected")
	}
	if _, err := normalizeTask(jsonMap{"prompt": "x", "timeout_seconds": "abc"}, dir); err == nil {
		t.Fatal("non-integer timeout must be rejected")
	}
}

func TestScopeViolations(t *testing.T) {
	if got := scopeViolations([]string{"src/a.go"}, []string{"src"}); len(got) != 0 {
		t.Fatalf("in-scope flagged: %v", got)
	}
	if got := scopeViolations([]string{"src2/a.go"}, []string{"src"}); len(got) != 1 {
		t.Fatalf("prefix-sibling must violate: %v", got)
	}
	if got := scopeViolations([]string{"any.go"}, nil); len(got) != 0 {
		t.Fatalf("empty allowed_paths means unrestricted: %v", got)
	}
}

func TestInitNonemptyDirNotAutoCommitted(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "Existing")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "secret.txt"), []byte("do not commit me"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := runCLI(t, env, "init", project, "--model", "gpt-6.2-sol")
	if code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	head := exec.Command("git", "-C", project, "rev-parse", "--verify", "HEAD")
	if err := head.Run(); err == nil {
		t.Fatal("existing files must not be auto-committed")
	}
}

// --- Go-core additions ---

func TestDiffStatIncludesUntracked(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "MyApp")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init: %s", out)
	}
	if err := os.WriteFile(filepath.Join(project, "HELLO.md"), []byte("MuserQuest verification OK\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stat := diffStat(project)
	if !strings.Contains(stat, "HELLO.md") || !strings.Contains(stat, "new file") {
		t.Fatalf("diff_stat must reflect untracked file, got %q", stat)
	}
}

func TestClaimDoesNotOverwriteRunning(t *testing.T) {
	project := t.TempDir()
	dirs := ensureProjectDirs(project)
	// Same task id already running; queued copy must stay queued.
	if err := os.WriteFile(filepath.Join(dirs.running, "t1.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.queue, "t1.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if claimed := claimNext(project); claimed != "" {
		t.Fatalf("must not claim over running task, got %s", claimed)
	}
	if !fileExists(filepath.Join(dirs.queue, "t1.json")) {
		t.Fatal("queued task must remain queued")
	}
}

func TestLegacyPythonConfigCompatible(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	// Config exactly as written by the Python core.
	legacy := "{\n  \"default_agent\": \"claude\",\n  \"max_workers\": 3,\n  \"poll_seconds\": 5\n}\n"
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "projects.json"), []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUSERQUEST_HOME", home)
	cfg := loadGlobalConfig()
	if cfg["default_agent"] != "claude" {
		t.Fatalf("default_agent=%v", cfg["default_agent"])
	}
	if n, ok := toInt(cfg["max_workers"]); !ok || n != 3 {
		t.Fatalf("max_workers=%v", cfg["max_workers"])
	}
}

func TestServiceFileEscaping(t *testing.T) {
	plist := launchdPlist(`/Users/a b/<x>&"y"/muserquest`, "/Users/a b/.muserquest")
	if strings.Contains(plist, "<x>") || !strings.Contains(plist, "&lt;x&gt;") {
		t.Fatalf("plist not XML-escaped:\n%s", plist)
	}
	unit := systemdUnit(`/home/a b/100%/muserquest`)
	if !strings.Contains(unit, `"/home/a b/100%%/muserquest" bridge daemon`) {
		t.Fatalf("systemd unit not quoted/escaped:\n%s", unit)
	}
}

// --- 0.4.0: local-by-default, CLI-only workers, desktop detection ---

func TestInitDefaultLocalNoGitHub(t *testing.T) {
	env := testEnv(t)
	// Simulate a machine without gh: PATH with only git's directory is hard
	// to arrange portably, so assert the default flow and doctor wording.
	project := filepath.Join(t.TempDir(), "LocalApp")
	out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol")
	if code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	if strings.Contains(out, "GitHub CLI") || strings.Contains(out, "--github") {
		t.Fatalf("init must not mention GitHub integration: %s", out)
	}
	out, _ = runCLI(t, env, "doctor", "--agent", "codex")
	if strings.Contains(out, "GitHub CLI") || strings.Contains(out, "gh auth") {
		t.Fatalf("doctor must have no gh/GitHub line: %s", out)
	}
	// Removed GitHub flags must be rejected, not silently accepted.
	if _, code := runCLI(t, env, "init", filepath.Join(t.TempDir(), "X"), "--github", "create"); code == 0 {
		t.Fatal("init --github must no longer exist")
	}
	for _, name := range []string{"codex", "claude", "gemini", "opencode"} {
		if !strings.Contains(out, name) {
			t.Fatalf("doctor worker list missing %s: %s", name, out)
		}
	}
	for _, name := range []string{"deepseek", "glm", "kimi", "qwen"} {
		if strings.Contains(out, " "+name+"  ") && strings.Contains(out, "API") {
			t.Fatalf("doctor must not list removed API worker %s: %s", name, out)
		}
	}
}

func TestNewCLIWorkerTemplates(t *testing.T) {
	cfg := jsonMap{"agent_commands": jsonMap{}}
	for _, w := range workerRegistry {
		cfg["agent_commands"].(jsonMap)[w.Name] = stringsToAny(w.Command)
	}
	gemini, ok := agentCommand(cfg, "gemini")
	if !ok || gemini[0] != "gemini" || !strings.Contains(strings.Join(gemini, " "), "{prompt}") {
		t.Fatalf("gemini template: %v", gemini)
	}
	opencode, ok := agentCommand(cfg, "opencode")
	if !ok || opencode[0] != "opencode" || opencode[1] != "run" {
		t.Fatalf("opencode template: %v", opencode)
	}
	for _, name := range []string{"codex", "claude", "gemini", "opencode"} {
		task, err := normalizeTask(jsonMap{"prompt": "x", "agent": name}, t.TempDir())
		if err != nil {
			t.Fatalf("agent %s must be accepted: %v", name, err)
		}
		if task["model"] == "" || task["model"] == nil {
			t.Fatalf("agent %s needs a default model", name)
		}
	}
	if _, err := normalizeTask(jsonMap{"prompt": "x", "agent": "nosuchworker"}, t.TempDir()); err == nil {
		t.Fatal("unknown worker must be rejected")
	}
	for _, name := range []string{"deepseek", "glm", "kimi", "qwen"} {
		_, err := normalizeTask(jsonMap{"prompt": "x", "agent": name}, t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "已移除") || !strings.Contains(err.Error(), "OpenCode") {
			t.Fatalf("removed API worker %s must be rejected with hint, got %v", name, err)
		}
	}
}

func TestSetupAcceptsNewWorkers(t *testing.T) {
	env := testEnv(t)
	out, code := runCLI(t, env, "setup", "--agent", "opencode")
	// doctor part may return 2 (opencode not installed in test env); setup itself saves.
	if !strings.Contains(out, "已保存默认 Worker：opencode") {
		t.Fatalf("setup opencode code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "setup", "--agent", "deepseek")
	if code == 0 || !strings.Contains(out, "已移除") {
		t.Fatalf("setup removed API worker must fail with hint code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "setup", "--agent", "nosuchworker")
	if code == 0 || !strings.Contains(out, "未知 Worker") {
		t.Fatalf("setup unknown must fail code=%d out=%s", code, out)
	}
}

func TestOldConfigWithGitHubFieldIgnored(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := "{\n  \"default_agent\": \"codex\",\n  \"github\": {\"repo\": \"owner/repo\"},\n  \"max_workers\": 2\n}\n"
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUSERQUEST_HOME", home)
	cfg := loadGlobalConfig()
	if cfg["default_agent"] != "codex" {
		t.Fatalf("default_agent=%v", cfg["default_agent"])
	}
}

func writeFakeExe(t *testing.T, path, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "#!/bin/sh\necho " + version + "\n"
	if runtime.GOOS == "windows" {
		body = "@echo " + version + "\r\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopCandidatePaths(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	// Claude macOS: versioned dir under Application Support, newest wins,
	// non-executable files are skipped.
	base := filepath.Join(home, "Library", "Application Support", "Claude", "claude-code")
	writeFakeExe(t, filepath.Join(base, "1.9.0", "claude"), "claude 1.9")
	writeFakeExe(t, filepath.Join(base, "1.10.0", "claude"), "claude 1.10")
	// A newer but non-executable file must not win.
	plain := filepath.Join(base, "2.0.0", "claude")
	if err := os.MkdirAll(filepath.Dir(plain), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plain, []byte("not executable"), 0o644); err != nil {
		t.Fatal(err)
	}
	cands := desktopCandidatesFor("darwin", home, "", "", "claude")
	if len(cands) == 0 || cands[0].glob == "" {
		t.Fatalf("claude darwin candidates: %+v", cands)
	}
	if runtime.GOOS != "windows" {
		// The darwin layout has no .exe extension; executable-bit checks
		// only apply on Unix hosts.
		if hit := globLatestExecutable(cands[0].glob); !strings.Contains(hit, "1.10.0") {
			t.Fatalf("glob must pick newest executable version, got %s", hit)
		}
	}
	// Codex Windows: WindowsApps versioned package dir.
	pf := filepath.Join(t.TempDir(), "Program Files")
	winBase := filepath.Join(pf, "WindowsApps")
	writeFakeExe(t, filepath.Join(winBase, "OpenAI.Codex_1.9.0_x64", "app", "resources", "codex.exe"), "codex 1.9")
	writeFakeExe(t, filepath.Join(winBase, "OpenAI.Codex_1.10.0_x64", "app", "resources", "codex.exe"), "codex 1.10")
	cands = desktopCandidatesFor("windows", "", "", pf, "codex")
	if len(cands) != 1 || cands[0].glob == "" {
		t.Fatalf("codex windows candidates: %+v", cands)
	}
	if runtime.GOOS == "windows" {
		if hit := globLatestExecutable(cands[0].glob); !strings.Contains(hit, "1.10.0") {
			t.Fatalf("windows glob newest, got %s", hit)
		}
	}
	// Claude Windows: %APPDATA%\Claude\claude-code\*\claude.exe
	appData := filepath.Join(t.TempDir(), "AppData", "Roaming")
	cands = desktopCandidatesFor("windows", "", appData, "", "claude")
	if len(cands) != 1 || !strings.Contains(cands[0].glob, "claude-code") {
		t.Fatalf("claude windows candidates: %+v", cands)
	}
	// Codex macOS: exact Codex.app path + ChatGPT.app bundle search.
	cands = desktopCandidatesFor("darwin", home, "", "", "codex")
	if len(cands) != 2 || cands[0].exact != "/Applications/Codex.app/Contents/Resources/codex" || cands[1].bundle != "/Applications/ChatGPT.app" {
		t.Fatalf("codex darwin candidates: %+v", cands)
	}
	// Gemini/OpenCode have no desktop-bundled concept.
	for _, name := range []string{"gemini", "opencode"} {
		if got := desktopCandidatesFor("darwin", home, "", "", name); got != nil {
			t.Fatalf("%s must have no desktop candidates: %+v", name, got)
		}
	}
}

func TestFindInBundleLimitedDepth(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bundle search is a macOS .app concept; fake binaries have no .exe extension")
	}
	root := filepath.Join(t.TempDir(), "ChatGPT.app")
	writeFakeExe(t, filepath.Join(root, "Contents", "Resources", "codex"), "codex desktop")
	writeFakeExe(t, filepath.Join(root, "Contents", "Frameworks", "Deep", "codex"), "codex deep")
	if hit := findInBundle(root, "codex", 6); !strings.Contains(hit, "Resources") {
		t.Fatalf("shallowest bundle match must win, got %s", hit)
	}
	if hit := findInBundle(root, "nosuchbin", 6); hit != "" {
		t.Fatalf("missing binary must return empty, got %s", hit)
	}
}

func TestDetectWorkerBinaryPathFirst(t *testing.T) {
	binDir := filepath.Join(t.TempDir(), "bin")
	name := "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	writeFakeExe(t, filepath.Join(binDir, name), "codex-cli 9.9.9")
	t.Setenv("PATH", binDir)
	path, source, ok := detectWorkerBinary("codex", "codex")
	if !ok || source != sourceCLI || !strings.HasPrefix(path, binDir) {
		t.Fatalf("PATH binary must win: path=%s source=%s ok=%v", path, source, ok)
	}
	if got := formatWorkerDetail(sourceDesktop, "/Applications/Codex.app/Contents/Resources/codex", "codex 1.0"); !strings.Contains(got, "桌面端内置") || !strings.Contains(got, "/Applications/Codex.app") {
		t.Fatalf("desktop detail: %s", got)
	}
	if got := formatWorkerDetail(sourceCLI, path, "codex 9.9"); !strings.HasPrefix(got, "CLI：") {
		t.Fatalf("cli detail: %s", got)
	}
	// Unknown custom binary: not found, no desktop fallback.
	if _, _, ok := detectWorkerBinary("custom", "muserquest-nosuch-binary-xyz"); ok {
		t.Fatal("unknown binary must not be detected")
	}
}

func TestOldConfigAPIDefaultMigrationHint(t *testing.T) {
	env := testEnv(t)
	home := ""
	for _, e := range env {
		if strings.HasPrefix(e, "MUSERQUEST_HOME=") {
			home = strings.TrimPrefix(e, "MUSERQUEST_HOME=")
		}
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"),
		[]byte("{\"default_agent\": \"deepseek\", \"max_workers\": 2}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := runCLI(t, env, "doctor")
	if code == 0 || !strings.Contains(out, "已移除") || !strings.Contains(out, "setup") {
		t.Fatalf("doctor must give migration hint code=%d out=%s", code, out)
	}
	// Config must not be silently rewritten.
	data, _ := os.ReadFile(filepath.Join(home, "config.json"))
	if !strings.Contains(string(data), "deepseek") {
		t.Fatalf("config must not be silently changed: %s", data)
	}
	// Setup with no --agent surfaces the same hint (interactive users
	// then pick a CLI worker; non-TTY fails instead of saving the old
	// API default again).
	out, code = runCLI(t, env, "setup")
	if !strings.Contains(out, "已移除") {
		t.Fatalf("setup must give migration hint code=%d out=%s", code, out)
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[time.Duration]string{
		0: "0秒", 45 * time.Second: "45秒", 125 * time.Second: "2分05秒",
		3725 * time.Second: "1时02分", 90000 * time.Second: "1天1时",
		-time.Second: "0秒",
	}
	for in, want := range cases {
		if got := formatDuration(in); got != want {
			t.Fatalf("formatDuration(%v)=%q want %q", in, got, want)
		}
	}
}

func TestStuckHint(t *testing.T) {
	if got := stuckHint(2*time.Hour, time.Minute, time.Hour, 5*time.Minute, true); got != "已超时" {
		t.Fatalf("overtime: %q", got)
	}
	if got := stuckHint(10*time.Minute, 6*time.Minute, time.Hour, 5*time.Minute, true); got != "疑似卡住" {
		t.Fatalf("stuck: %q", got)
	}
	if got := stuckHint(10*time.Minute, time.Minute, time.Hour, 5*time.Minute, true); got != "" {
		t.Fatalf("healthy: %q", got)
	}
	if got := stuckHint(10*time.Minute, time.Hour, time.Hour, 5*time.Minute, false); got != "" {
		t.Fatalf("no log must not be stuck: %q", got)
	}
}

func TestLastLogLine(t *testing.T) {
	dir := t.TempDir()
	if _, _, ok := lastLogLine(filepath.Join(dir, "missing.log")); ok {
		t.Fatal("missing log must report not ok")
	}
	p := filepath.Join(dir, "a.log")
	_ = os.WriteFile(p, []byte("first\n\x00\x01binary\xff line\n\nlast line here\n\n"), 0o644)
	line, _, ok := lastLogLine(p)
	if !ok || line != "last line here" {
		t.Fatalf("line=%q ok=%v", line, ok)
	}
	_ = os.WriteFile(p, []byte(strings.Repeat("x", 500)+"\n"), 0o644)
	line, _, _ = lastLogLine(p)
	if len([]rune(line)) > 121 {
		t.Fatalf("long line not truncated: %d runes", len([]rune(line)))
	}
	// Oversized log: only the tail is read, last line still found.
	big := strings.Repeat("padding line\n", 20000) + "tail-marker\n"
	_ = os.WriteFile(p, []byte(big), 0o644)
	line, _, ok = lastLogLine(p)
	if !ok || line != "tail-marker" {
		t.Fatalf("big log line=%q ok=%v", line, ok)
	}
}

func TestRenderMonitorView(t *testing.T) {
	project := t.TempDir()
	dirs := ensureProjectDirs(project)
	nowT := time.Now()
	write := func(path string, data jsonMap) {
		if err := writeJSON(path, data); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dirs.queue, "q1.json"), jsonMap{
		"id": "q1", "title": "排队任务", "agent": "codex", "model": "gpt-6.2-sol",
		"created_at": nowT.Add(-3 * time.Minute).UTC().Format(time.RFC3339Nano),
	})
	write(filepath.Join(dirs.running, "r1.json"), jsonMap{
		"id": "r1", "title": "运行任务", "agent": "claude", "model": "sonnet",
		"timeout_seconds": 3600,
		"started_at":      nowT.Add(-10 * time.Minute).UTC().Format(time.RFC3339Nano),
	})
	logPath := filepath.Join(dirs.logs, "r1.log")
	_ = os.WriteFile(logPath, []byte("working...\ncompiling package foo\n"), 0o644)
	old := nowT.Add(-6 * time.Minute)
	_ = os.Chtimes(logPath, old, old)
	write(filepath.Join(dirs.results, "d1.json"), jsonMap{
		"id": "d1", "title": "完成任务", "status": "needs_review",
		"acceptance":    []any{jsonMap{"command": "go test", "exit_code": float64(0)}},
		"changed_files": []any{"a.go", "b.go"},
		"diff_stat":     " a.go | 2 +-\n b.go | 1 +",
	})
	out := renderMonitor(project, 5*time.Minute, 5, nowT)
	for _, want := range []string{
		"queue: 1", "已排队 3分", "running: 1", "已运行 10分",
		"超时上限 1时00分", "疑似卡住", "最近日志：compiling package foo",
		"results: 1", "needs_review", "验收：通过", "改动 2 个文件",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("renderMonitor missing %q in:\n%s", want, out)
		}
	}
}

func TestResultSummaries(t *testing.T) {
	if got := acceptanceSummary(jsonMap{}); got != "验收：无" {
		t.Fatalf("no acceptance: %q", got)
	}
	failed := jsonMap{"acceptance": []any{jsonMap{"exit_code": float64(1)}}}
	if got := acceptanceSummary(failed); got != "验收：未通过" {
		t.Fatalf("failed acceptance: %q", got)
	}
	if got := diffStatSummary(jsonMap{"diff_stat": " a.go | 1 +"}); got != "a.go | 1 +" {
		t.Fatalf("diff stat: %q", got)
	}
}

// --- v0.6 cancel / merge / cost ---

// initFakeProject creates a project whose "fake" worker runs script via sh.
func initFakeProject(t *testing.T, env []string, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh; Windows cancel/merge paths are CI-compiled only")
	}
	project := filepath.Join(t.TempDir(), "MyApp")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["agent_commands"] = jsonMap{"fake": []any{"sh", "-c", script}}
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	return project
}

func enqueueFake(t *testing.T, env []string, project, title string, extra ...string) string {
	t.Helper()
	args := append([]string{"enqueue", project, "--title", title,
		"--prompt", "do it", "--agent", "fake", "--model", "fake-1"}, extra...)
	out, code := runCLI(t, env, args...)
	if code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	queued := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
	if len(queued) == 0 {
		t.Fatalf("no queued task after enqueue: %s", out)
	}
	// Newest task id sorts last by timestamp prefix.
	return strings.TrimSuffix(filepath.Base(queued[len(queued)-1]), ".json")
}

func TestCancelQueuedAndCompletedAndMissing(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo hi")
	id := enqueueFake(t, env, project, "queued task")
	out, code := runCLI(t, env, "cancel", project, id)
	if code != 0 || !strings.Contains(out, "已取消") {
		t.Fatalf("cancel queued code=%d out=%s", code, out)
	}
	data, ok := loadResultMap(project, id)
	if !ok || getString(data, "status", "") != "cancelled" {
		t.Fatalf("result after cancel: %v", data)
	}
	if fileExists(filepath.Join(project, ".muserquest", "queue", id+".json")) {
		t.Fatal("cancelled task still in queue")
	}
	// Already cancelled: idempotent success. Missing: error. Bad id: error.
	if out, code := runCLI(t, env, "cancel", project, id); code != 0 {
		t.Fatalf("cancel again code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "cancel", project, "no-such-task"); code == 0 {
		t.Fatalf("cancel missing must fail: %s", out)
	}
	if out, code := runCLI(t, env, "cancel", project, "../../evil"); code == 0 {
		t.Fatalf("cancel bad id must fail: %s", out)
	}
	// Completed task cannot be cancelled.
	id2 := enqueueFake(t, env, project, "done task")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "cancel", project, id2); code == 0 ||
		!strings.Contains(out, "已完成") {
		t.Fatalf("cancel completed code=%d out=%s", code, out)
	}
}

func TestCancelRunningFakeAgent(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo started; sleep 30")
	id := enqueueFake(t, env, project, "long task")
	cmd := exec.Command(testBinary, "run-once", project)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Wait until the worker PID is recorded in the running file.
	runningPath := filepath.Join(project, ".muserquest", "running", id+".json")
	deadline := time.Now().Add(15 * time.Second)
	for {
		if task, ok := readJSON(runningPath, nil).(jsonMap); ok {
			if pid, ok := toInt(task["worker_pid"]); ok && pid > 1 {
				break
			}
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("worker pid never recorded")
		}
		time.Sleep(100 * time.Millisecond)
	}
	start := time.Now()
	out, code := runCLI(t, env, "cancel", project, id)
	if code != 0 || !strings.Contains(out, "已取消") {
		t.Fatalf("cancel running code=%d out=%s", code, out)
	}
	if elapsed := time.Since(start); elapsed > 15*time.Second {
		t.Fatalf("cancel took too long: %v", elapsed)
	}
	_ = cmd.Wait() // run-once exits after writing the cancelled result
	data, ok := loadResultMap(project, id)
	if !ok || getString(data, "status", "") != "cancelled" {
		t.Fatalf("result after running cancel: %v", data)
	}
	if !fileExists(filepath.Join(project, ".muserquest", "worktrees", id)) {
		t.Fatal("worktree must be kept after cancel")
	}
	if !fileExists(filepath.Join(project, ".muserquest", "logs", id+".log")) {
		t.Fatal("log must be kept after cancel")
	}
}

func TestMergeSuccessAndRepeatRefused(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo hello > HELLO.md; echo 'total tokens: 500'")
	id := enqueueFake(t, env, project, "add hello", "--accept", "test -f HELLO.md")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "review", project, id, "--approve", "--note", "审查通过"); code != 0 {
		t.Fatalf("review code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "merge", project, id)
	if code != 0 || !strings.Contains(out, "已合并") {
		t.Fatalf("merge code=%d out=%s", code, out)
	}
	content, err := os.ReadFile(filepath.Join(project, "HELLO.md"))
	if err != nil || !strings.Contains(string(content), "hello") {
		t.Fatalf("merged file missing: %v %q", err, content)
	}
	data, _ := loadResultMap(project, id)
	if getString(data, "status", "") != "merged" || getString(data, "merged_commit", "") == "" {
		t.Fatalf("result after merge: %v", data)
	}
	if n, ok := toInt(data["token_total"]); !ok || n != 500 {
		t.Fatalf("token_total not recorded: %v", data["token_total"])
	}
	if out, code := runCLI(t, env, "merge", project, id); code == 0 ||
		!strings.Contains(out, "已合并") {
		t.Fatalf("repeat merge code=%d out=%s", code, out)
	}
}

func TestMergeConflictAbortsCleanly(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo one > F.txt")
	// Commit a base file both tasks will fight over.
	if err := os.WriteFile(filepath.Join(project, "F.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "F.txt"}, {"commit", "-m", "base"}} {
		c := exec.Command("git", args...)
		c.Dir = project
		c.Env = env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	id1 := enqueueFake(t, env, project, "one")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once 1 code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "review", project, id1, "--approve", "--note", "ok"); code != 0 {
		t.Fatalf("review 1 code=%d out=%s", code, out)
	}
	// Second worker writes different content to the same file.
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["agent_commands"] = jsonMap{"fake": []any{"sh", "-c", "echo two > F.txt"}}
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	id2 := enqueueFake(t, env, project, "two")
	if out, code := runCLI(t, env, "run-once", project); code != 0 {
		t.Fatalf("run-once 2 code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "review", project, id2, "--approve", "--note", "ok"); code != 0 {
		t.Fatalf("review 2 code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "merge", project, id1); code != 0 {
		t.Fatalf("merge 1 code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "merge", project, id2)
	if code == 0 || !strings.Contains(out, "冲突") || !strings.Contains(out, "F.txt") {
		t.Fatalf("merge conflict code=%d out=%s", code, out)
	}
	content, _ := os.ReadFile(filepath.Join(project, "F.txt"))
	if strings.TrimSpace(string(content)) != "one" {
		t.Fatalf("main workspace changed by aborted merge: %q", content)
	}
	if fileExists(filepath.Join(project, ".git", "MERGE_HEAD")) {
		t.Fatal("half-merged state left behind")
	}
	data, _ := loadResultMap(project, id2)
	if getString(data, "status", "") != "approved" {
		t.Fatalf("conflicting task status changed: %v", data)
	}
}

func TestMergeAcceptanceFailedRefused(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo hi")
	id := enqueueFake(t, env, project, "failing", "--accept", "false")
	if out, code := runCLI(t, env, "run-once", project); code == 0 {
		t.Fatalf("run-once should fail acceptance: %s", out)
	}
	out, code := runCLI(t, env, "merge", project, id)
	if code == 0 || !strings.Contains(out, "不能合并") && !strings.Contains(out, "验收") {
		t.Fatalf("merge acceptance_failed code=%d out=%s", code, out)
	}
}

func TestParseTokenUsage(t *testing.T) {
	_, _, total := parseTokenUsage("done\ntokens used: 12,345\n")
	if total == nil || *total != 12345 {
		t.Fatalf("tokens used parse: %v", total)
	}
	in, out, total := parseTokenUsage(`{"input_tokens": 100, "output_tokens": 50}`)
	if in == nil || *in != 100 || out == nil || *out != 50 || total == nil || *total != 150 {
		t.Fatalf("json usage parse: %v %v %v", in, out, total)
	}
	in, out, total = parseTokenUsage("no usage here")
	if in != nil || out != nil || total != nil {
		t.Fatalf("unknown must stay nil: %v %v %v", in, out, total)
	}
}

func TestRenderCost(t *testing.T) {
	project := t.TempDir()
	dirs := ensureProjectDirs(project)
	results := []jsonMap{
		{"id": "t1", "title": "a", "agent": "codex", "model": "m1", "effort": "low",
			"status": "merged", "duration_seconds": float64(60), "token_total": float64(1000)},
		{"id": "t2", "title": "b", "agent": "codex", "model": "m1", "effort": "high",
			"status": "needs_review", "duration_seconds": float64(120)},
		{"id": "t3", "title": "c", "agent": "claude", "model": "m2", "effort": "medium",
			"status": "cancelled", "started_at": "2026-12-28T00:00:00Z",
			"finished_at": "2026-12-28T00:01:00Z", "token_total": float64(500)},
	}
	for _, r := range results {
		if err := writeJSON(filepath.Join(dirs.results, r["id"].(string)+".json"), r); err != nil {
			t.Fatal(err)
		}
	}
	out := renderCost(project)
	for _, want := range []string{"成本账本", "m1：2 个任务", "token 合计 1500",
		"2/3 个任务", "token 未知", "总计：3 个任务"} {
		if !strings.Contains(out, want) {
			t.Fatalf("renderCost missing %q in:\n%s", want, out)
		}
	}
}
