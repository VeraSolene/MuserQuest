package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModelInventorySnapshotAndStatusLink(t *testing.T) {
	env := testEnv(t)
	project := initFakeProject(t, env, "echo hi")
	choices := []workerChoice{
		{Name: "codex", Label: "Codex CLI", Installed: true, Detail: "CLI：codex-test", CanInstall: true},
		{Name: "claude", Label: "Claude Code", Installed: false, Detail: "未安装", CanInstall: true},
		{Name: "fake", Label: "自定义 CLI", Installed: true, Detail: "CLI：fake-test", CanInstall: false},
	}
	discover := func(cfg jsonMap, agent, current string) modelCatalog {
		switch agent {
		case "codex":
			return modelCatalog{
				Options: []modelOption{
					{ID: "gpt-6.2-sol", Label: "GPT Test", Current: current == "gpt-6.2-sol"},
					{ID: "gpt-6.2-mini", Used: true},
				},
				Default: current,
			}
		case "fake":
			return modelCatalog{
				Options: []modelOption{{ID: "fake-1", Used: true}},
				Default: "fake-1",
			}
		default:
			t.Fatalf("unexpected model discovery for %s", agent)
			return modelCatalog{}
		}
	}
	snapshot := buildModelInventoryWith(project, choices, discover)
	if snapshot.DefaultWorker != "codex" || snapshot.DefaultModel != "gpt-6.2-sol" {
		t.Fatalf("snapshot defaults: %+v", snapshot)
	}
	if len(snapshot.Workers) != 3 {
		t.Fatalf("workers=%d want 3", len(snapshot.Workers))
	}
	byWorker := map[string]modelInventoryWorker{}
	for _, worker := range snapshot.Workers {
		byWorker[worker.Worker] = worker
	}
	codex := byWorker["codex"]
	if !codex.Installed || !codex.DiscoverySupported || !codex.Complete ||
		codex.SuggestedDefault != "gpt-6.2-sol" || len(codex.Models) != 2 ||
		!codex.Models[0].Current || !codex.Models[1].Used {
		t.Fatalf("codex inventory: %+v", codex)
	}
	claude := byWorker["claude"]
	if claude.Installed || claude.Complete || claude.DiscoveryError == "" || len(claude.Models) != 0 {
		t.Fatalf("uninstalled worker inventory: %+v", claude)
	}
	fake := byWorker["fake"]
	if !fake.Installed || fake.DiscoverySupported || fake.Complete ||
		fake.DiscoveryError == "" || len(fake.Models) != 1 || fake.Models[0].ID != "fake-1" {
		t.Fatalf("custom worker inventory: %+v", fake)
	}

	if err := writeJSON(modelInventoryPath(project), snapshot); err != nil {
		t.Fatal(err)
	}
	writePMStatus(project)
	status, ok := readJSON(pmStatusPath(project), nil).(jsonMap)
	if !ok {
		t.Fatal("PM status missing after inventory write")
	}
	if getString(status, "default_worker", "") != "codex" ||
		getString(status, "default_model", "") != "gpt-6.2-sol" ||
		getString(status, "model_catalog", "") != modelInventoryPath(project) ||
		getString(status, "model_catalog_generated_at", "") != snapshot.GeneratedAt {
		t.Fatalf("status missing model catalog metadata: %v", status)
	}
	if stored, ok := readJSON(modelInventoryPath(project), nil).(jsonMap); !ok ||
		getString(stored, "project", "") != absPath(project) {
		t.Fatalf("stored model inventory invalid: %v", stored)
	}
}

func TestModelsCommandRegisteredAndRequiresInitializedProject(t *testing.T) {
	out, code := runCLI(t, testEnv(t), "--help")
	if code != 0 || !strings.Contains(out, "models") {
		t.Fatalf("models command missing from help: code=%d out=%s", code, out)
	}
	out, code = runCLI(t, testEnv(t), "models", "--help")
	if code != 0 || !strings.Contains(out, "--json") || !strings.Contains(out, "project") {
		t.Fatalf("models help malformed: code=%d out=%s", code, out)
	}
	missing := filepath.Join(t.TempDir(), "NotAProject")
	out, code = runCLI(t, testEnv(t), "models", missing)
	if code == 0 || !strings.Contains(out, "尚未初始化") {
		t.Fatalf("uninitialized models command should fail: code=%d out=%s", code, out)
	}
	if _, err := os.Stat(modelInventoryPath(missing)); !os.IsNotExist(err) {
		t.Fatalf("uninitialized project must not get model inventory: %v", err)
	}
}
