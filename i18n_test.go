package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIEnglishHelpAndErrors(t *testing.T) {
	env := envWith(testEnv(t), "MUSERQUEST_LANG", "en")
	out, code := runCLI(t, env, "--help")
	if code != 0 || !strings.Contains(out, "choose the agent and check dependencies") {
		t.Fatalf("English help missing or wrong: code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "init")
	if code != 2 || !strings.Contains(out, "init requires a project path") {
		t.Fatalf("English CLI error not translated: code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "definitely-not-a-command")
	if code != 2 || !strings.Contains(out, "Unknown command") {
		t.Fatalf("English unknown-command error not translated: code=%d out=%s", code, out)
	}
}

func TestCLIChineseDefaultIsPreserved(t *testing.T) {
	out, code := runCLI(t, testEnv(t), "--help")
	if code != 0 || !strings.Contains(out, "选择 Agent 并检查依赖") {
		t.Fatalf("default Chinese help changed: code=%d out=%s", code, out)
	}
}

func TestCLILanguageFromGlobalConfig(t *testing.T) {
	env := testEnv(t)
	home := testEnvHome(env)
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"),
		[]byte(`{"language":"en"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env = envWithout(env, "MUSERQUEST_LANG")
	out, code := runCLI(t, env, "--help")
	if code != 0 || !strings.Contains(out, "choose the agent and check dependencies") {
		t.Fatalf("global config language=en was not applied: code=%d out=%s", code, out)
	}
}

func TestEnglishMessageCatalogIsPopulated(t *testing.T) {
	if len(englishMessages) == 0 {
		t.Fatal("English message catalog is empty")
	}
	for source, translated := range englishMessages {
		if source == "" || translated == "" {
			t.Fatalf("empty translation entry: %q -> %q", source, translated)
		}
	}
}

func TestWorkerMetadataHasEnglishTranslations(t *testing.T) {
	for _, worker := range workerRegistry {
		texts := []string{worker.Desc, worker.Need}
		texts = append(texts, worker.Guide...)
		for _, text := range texts {
			if text != "" && englishMessages[text] == "" {
				t.Errorf("worker %s metadata has no English translation: %q", worker.Name, text)
			}
		}
	}
}

func TestEnglishProjectTemplates(t *testing.T) {
	env := envWith(testEnv(t), "MUSERQUEST_LANG", "en")
	project := filepath.Join(t.TempDir(), "EnglishProject")
	out, code := runCLI(t, env, "init", project,
		"--agent", "codex", "--model", "gpt-6.2-sol")
	if code != 0 {
		t.Fatalf("English init failed: code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "Project imported into MuserQuest") {
		t.Fatalf("English init output was not translated: %s", out)
	}
	agents, err := os.ReadFile(filepath.Join(project, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agents), "MuserQuest Project Rules") {
		t.Fatalf("English AGENTS.md template was not used:\n%s", agents)
	}
	intro, err := os.ReadFile(filepath.Join(project, "docs", "muserquest", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(intro), "Flow: feasibility") {
		t.Fatalf("English project README template was not used:\n%s", intro)
	}
}
