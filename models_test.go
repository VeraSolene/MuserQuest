package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseCodexModelCatalog(t *testing.T) {
	options := parseCodexModelCatalog(`{"models":[
		{"slug":"gpt-6.2-sol","display_name":"GPT-6.2-Sol","visibility":"list"},
		{"slug":"gpt-hidden","display_name":"Hidden","visibility":"hide"}]}`)
	if len(options) != 1 || options[0].ID != "gpt-6.2-sol" || options[0].Label != "GPT-6.2-Sol" {
		t.Fatalf("codex catalog parsed incorrectly: %+v", options)
	}
}

func TestParseOpenCodeModelList(t *testing.T) {
	options := parseOpenCodeModelList("\x1b[32mopencode/deepseek-v4.1-flash-free\x1b[0m\n" +
		"not a model\nprovider/model\n\n")
	if len(options) != 2 || options[0].ID != "opencode/deepseek-v4.1-flash-free" ||
		options[1].ID != "provider/model" {
		t.Fatalf("opencode models parsed incorrectly: %+v", options)
	}
}

func TestParseGeminiModelList(t *testing.T) {
	options := parseGeminiModelList(`[{"id":"gemini-3.5-flash","displayName":"Gemini 3.5 Flash"}]`)
	if len(options) != 1 || options[0].ID != "gemini-3.5-flash" || options[0].Label != "Gemini 3.5 Flash" {
		t.Fatalf("gemini JSON list parsed incorrectly: %+v", options)
	}
	text := parseGeminiModelList("Available Gemini Models:\n\nauto (Auto)\n" +
		"  Context limit: 1,048,576 input tokens\n\ngemini-2.5-pro (gemini-2.5-pro)\n")
	if len(text) != 2 || text[0].ID != "auto" || text[1].ID != "gemini-2.5-pro" {
		t.Fatalf("gemini text list parsed incorrectly: %+v", text)
	}
}

func TestClaudeAliasesListed(t *testing.T) {
	seen := map[string]bool{}
	for _, option := range claudeModelOptions() {
		seen[option.ID] = true
	}
	for _, want := range []string{"sonnet", "opus", "haiku", "fable", "default"} {
		if !seen[want] {
			t.Fatalf("Claude alias %s missing: %+v", want, seen)
		}
	}
}

func TestPromptModelChoice(t *testing.T) {
	catalog := modelCatalog{
		Options: []modelOption{
			{ID: "opencode/one", Used: true},
			{ID: "opencode/two", Label: "Second", Current: true},
		},
		Default: "opencode/two",
	}
	var out bytes.Buffer
	got, err := promptModelChoice(bufio.NewReader(strings.NewReader("\n")), &out, "opencode", catalog)
	if err != nil || got != "opencode/two" {
		t.Fatalf("empty input should use default: got=%q err=%v out=%s", got, err, out.String())
	}
	if !strings.Contains(out.String(), "当前项目默认") || !strings.Contains(out.String(), "已使用") {
		t.Fatalf("model notes missing:\n%s", out.String())
	}

	out.Reset()
	got, err = promptModelChoice(bufio.NewReader(strings.NewReader("1\n")), &out, "opencode", catalog)
	if err != nil || got != "opencode/one" {
		t.Fatalf("numeric model selection failed: got=%q err=%v out=%s", got, err, out.String())
	}

	out.Reset()
	got, err = promptModelChoice(bufio.NewReader(strings.NewReader("custom/model\n")), &out, "opencode", catalog)
	if err != nil || got != "custom/model" {
		t.Fatalf("manual model selection failed: got=%q err=%v out=%s", got, err, out.String())
	}

	out.Reset()
	got, err = promptModelChoice(bufio.NewReader(strings.NewReader("999\nnot valid\n2\n")), &out, "opencode", catalog)
	if err != nil || got != "opencode/two" {
		t.Fatalf("retry after invalid model input failed: got=%q err=%v out=%s", got, err, out.String())
	}
}

func TestPromptWorkerChoice(t *testing.T) {
	choices := []workerChoice{
		{Name: "codex", Label: "Codex CLI", Installed: true, Detail: "CLI：fake", CanInstall: true},
		{Name: "claude", Label: "Claude Code", Installed: false, CanInstall: true},
		{Name: "custom", Label: "自定义 CLI", Installed: false, CanInstall: false},
	}
	var out bytes.Buffer
	got, err := promptWorkerChoice(bufio.NewReader(strings.NewReader("2\n")), &out,
		choices, "codex")
	if err != nil || got != "claude" {
		t.Fatalf("worker numeric selection failed: got=%q err=%v out=%s", got, err, out.String())
	}
	if !strings.Contains(out.String(), "未安装（选择后自动安装）") ||
		!strings.Contains(out.String(), "未安装（自定义 CLI") {
		t.Fatalf("worker installation hints missing:\n%s", out.String())
	}
	out.Reset()
	got, err = promptWorkerChoice(bufio.NewReader(strings.NewReader("\n")), &out,
		choices, "codex")
	if err != nil || got != "codex" {
		t.Fatalf("worker default failed: got=%q err=%v", got, err)
	}
	out.Reset()
	got, err = promptWorkerChoice(bufio.NewReader(strings.NewReader("custom\n")), &out,
		choices, "codex")
	if err != nil || got != "custom" {
		t.Fatalf("worker name selection failed: got=%q err=%v", got, err)
	}
}

func TestUsedModelsByAgentScansProjects(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUSERQUEST_HOME", home)
	project := t.TempDir()
	dirs, err := ensureProjectDirs(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(dirs.config, jsonMap{
		"agent": "opencode", "default_model": "opencode/default-used",
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(dirs.results, "r1.json"), jsonMap{
		"id": "r1", "agent": "opencode", "model": "opencode/result-used",
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(dirs.results, "r2.json"), jsonMap{
		"id": "r2", "agent": "claude", "model": "sonnet",
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(dirs.queue, "q1.json"), jsonMap{
		"id": "q1", "agent": "opencode", "model": "opencode/queue-used",
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(projectsPath(), []any{project}); err != nil {
		t.Fatal(err)
	}
	opencode := usedModelsByAgent("opencode")
	for _, want := range []string{
		"opencode/default-used", "opencode/result-used", "opencode/queue-used",
	} {
		found := false
		for _, model := range opencode {
			if model == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("used model %s missing from %v", want, opencode)
		}
	}
	claude := usedModelsByAgent("claude")
	if len(claude) != 1 || claude[0] != "sonnet" {
		t.Fatalf("claude used models wrong: %v", claude)
	}
}

func TestGlobalCustomWorkerAvailableToProjects(t *testing.T) {
	t.Setenv("MUSERQUEST_HOME", t.TempDir())
	if err := writeJSON(globalConfigPath(), jsonMap{
		"default_agent": "codex",
		"agent_commands": jsonMap{
			"mycli": []any{"/bin/echo", "global"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	cfg := loadProjectConfigRaw(project)
	if !isKnownWorker(cfg, "mycli") {
		t.Fatal("global custom worker should be known to a project")
	}
	if err := writeJSON(dirsFor(project).config, jsonMap{
		"agent_commands": jsonMap{"mycli": []any{"/bin/echo", "project"}},
	}); err != nil {
		t.Fatal(err)
	}
	command, ok := agentCommand(loadProjectConfigRaw(project), "mycli")
	if !ok || len(command) != 2 || command[1] != "project" {
		t.Fatalf("project command must override global: %v", command)
	}
}

func TestWorkerModelCatalogUsesWorkerDiscovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake Worker uses sh")
	}
	t.Setenv("MUSERQUEST_HOME", t.TempDir())
	script := filepath.Join(t.TempDir(), "fake-codex")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat <<'EOF'\n"+
		`{"models":[{"slug":"gpt-test","display_name":"GPT Test","visibility":"list"},`+
		`{"slug":"gpt-hidden","display_name":"Hidden","visibility":"hide"}]}`+
		"\nEOF\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := jsonMap{"agent_commands": jsonMap{"codex": []any{script}}}
	catalog := workerModelCatalog(cfg, "codex", "gpt-6.2-sol")
	if catalog.DiscoveryErr != nil {
		t.Fatalf("unexpected discovery error: %v", catalog.DiscoveryErr)
	}
	if len(catalog.Options) != 2 || catalog.Options[0].ID != "gpt-test" ||
		catalog.Options[1].ID != "gpt-6.2-sol" || !catalog.Options[1].Current {
		t.Fatalf("catalog merge wrong: %+v", catalog.Options)
	}
	if catalog.Default != "gpt-6.2-sol" {
		t.Fatalf("current default should be selected: %q", catalog.Default)
	}
}

func TestNormalizeTaskUsesProjectDefaultModel(t *testing.T) {
	project := t.TempDir()
	if err := writeJSON(dirsFor(project).config, jsonMap{
		"agent": "opencode", "default_model": "opencode/deepseek-v4.1-flash-free",
	}); err != nil {
		t.Fatal(err)
	}
	task, err := normalizeTask(jsonMap{"prompt": "x"}, project)
	if err != nil {
		t.Fatal(err)
	}
	if task["agent"] != "opencode" || task["model"] != "opencode/deepseek-v4.1-flash-free" {
		t.Fatalf("project default not applied: agent=%v model=%v", task["agent"], task["model"])
	}
	other, err := normalizeTask(jsonMap{"prompt": "x", "agent": "codex"}, project)
	if err != nil {
		t.Fatal(err)
	}
	if other["model"] == "opencode/deepseek-v4.1-flash-free" || other["model"] == "" {
		t.Fatalf("project model leaked to another Worker: %v", other["model"])
	}
	explicit, err := normalizeTask(jsonMap{"prompt": "x", "model": "explicit/model"}, project)
	if err != nil {
		t.Fatal(err)
	}
	if explicit["model"] != "explicit/model" {
		t.Fatalf("explicit model was overwritten: %v", explicit["model"])
	}
}

func TestInitRequiresModelWhenNonInteractive(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "NoModel")
	out, code := runCLI(t, env, "init", project, "--agent", "codex")
	if code == 0 || !strings.Contains(out, "非交互模式创建项目需要用 --model") {
		t.Fatalf("init without model must fail clearly: code=%d out=%s", code, out)
	}
	if fileExists(filepath.Join(project, ".muserquest", "config.json")) {
		t.Fatal("init without model must not create a project config")
	}
}

func TestInitRejectsInvalidModel(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "BadModel")
	out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "bad model")
	if code == 0 || !strings.Contains(out, "模型名格式不合法") {
		t.Fatalf("invalid model must be rejected: code=%d out=%s", code, out)
	}
	if fileExists(filepath.Join(project, ".muserquest", "config.json")) {
		t.Fatal("invalid model must not create a project config")
	}
}

func TestInitStoresAndPreservesProjectModel(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "ModelProject")
	out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol")
	if code != 0 || !strings.Contains(out, "默认模型：gpt-6.2-sol") {
		t.Fatalf("init with model code=%d out=%s", code, out)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, nil).(jsonMap)
	if getString(cfg, "default_model", "") != "gpt-6.2-sol" {
		t.Fatalf("default_model not stored: %v", cfg)
	}
	// Re-initializing an existing project without --model keeps its
	// configured model instead of forcing another prompt or dropping it.
	if out, code := runCLI(t, env, "init", project, "--agent", "codex"); code != 0 {
		t.Fatalf("re-init without explicit model failed: code=%d out=%s", code, out)
	}
	cfg, _ = readJSON(cfgPath, nil).(jsonMap)
	if getString(cfg, "default_model", "") != "gpt-6.2-sol" {
		t.Fatalf("default_model lost on re-init: %v", cfg)
	}
}

// Ensure the tests do not rely on the host having an installed Gemini CLI.
func geminiInstalledForTest() bool {
	if _, err := exec.LookPath("gemini"); err == nil {
		return true
	}
	return false
}
