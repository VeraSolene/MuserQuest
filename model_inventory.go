package main

// Model inventory for project managers.
//
// Project initialization selects one default Worker and model. Task-level
// routing needs a manager-readable snapshot of what other installed
// Workers currently report. Discovery is deliberately manual: invoking
// this command may run CLIs that contact their providers, so the Bridge
// never probes models on a polling tick.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type modelInventoryModel struct {
	ID        string `json:"id"`
	Label     string `json:"label,omitempty"`
	Current   bool   `json:"current,omitempty"`
	Used      bool   `json:"used,omitempty"`
	Suggested bool   `json:"suggested,omitempty"`
}

type modelInventoryWorker struct {
	Worker             string                `json:"worker"`
	Label              string                `json:"label,omitempty"`
	Installed          bool                  `json:"installed"`
	Detail             string                `json:"detail,omitempty"`
	DiscoverySupported bool                  `json:"discovery_supported"`
	Complete           bool                  `json:"complete"`
	DiscoveryError     string                `json:"discovery_error,omitempty"`
	SuggestedDefault   string                `json:"suggested_default,omitempty"`
	Models             []modelInventoryModel `json:"models"`
}

type modelInventorySnapshot struct {
	APIVersion    int                    `json:"api_version"`
	Project       string                 `json:"project"`
	GeneratedAt   string                 `json:"generated_at"`
	DefaultWorker string                 `json:"default_worker"`
	DefaultModel  string                 `json:"default_model"`
	Workers       []modelInventoryWorker `json:"workers"`
}

func modelInventoryPath(project string) string {
	return filepath.Join(pmRoot(project), "models.json")
}

func buildModelInventoryWith(project string, choices []workerChoice, discover func(jsonMap, string, string) modelCatalog) modelInventorySnapshot {
	project = absPath(project)
	cfg := loadProjectConfigRaw(project)
	defaultWorker := getString(cfg, "agent", "")
	defaultModel := getString(cfg, "default_model", "")
	snapshot := modelInventorySnapshot{
		APIVersion: pmAPIVersion, Project: project, GeneratedAt: now(),
		DefaultWorker: defaultWorker, DefaultModel: defaultModel,
		Workers: make([]modelInventoryWorker, 0, len(choices)),
	}
	for _, choice := range choices {
		_, builtin := workerByName(choice.Name)
		current := ""
		if choice.Name == defaultWorker {
			current = defaultModel
		}
		view := modelInventoryWorker{
			Worker: choice.Name, Label: choice.Label, Installed: choice.Installed,
			Detail: choice.Detail, DiscoverySupported: builtin,
			Models: []modelInventoryModel{},
		}
		if !choice.Installed {
			view.DiscoveryError = tr("Worker 未安装，未探测模型")
			snapshot.Workers = append(snapshot.Workers, view)
			continue
		}
		if !builtin {
			// Custom CLIs can still use project-default/current and
			// previously-used model names, but have no standard model
			// discovery command.
			catalog := discover(cfg, choice.Name, current)
			for _, option := range catalog.Options {
				view.Models = append(view.Models, inventoryModel(option))
			}
			if catalog.Default != "" {
				view.SuggestedDefault = catalog.Default
			}
			view.DiscoveryError = tr("自定义 CLI 无法自动枚举模型；只能列出当前项目或历史已使用的模型，完整模型名可手动指定")
			snapshot.Workers = append(snapshot.Workers, view)
			continue
		}
		catalog := discover(cfg, choice.Name, current)
		for _, option := range catalog.Options {
			view.Models = append(view.Models, inventoryModel(option))
		}
		view.SuggestedDefault = catalog.Default
		if catalog.DiscoveryErr != nil {
			view.DiscoveryError = catalog.DiscoveryErr.Error()
		} else {
			view.Complete = true
		}
		snapshot.Workers = append(snapshot.Workers, view)
	}
	return snapshot
}

func inventoryModel(option modelOption) modelInventoryModel {
	return modelInventoryModel{
		ID: option.ID, Label: option.Label, Current: option.Current,
		Used: option.Used, Suggested: option.Suggested,
	}
}

func buildModelInventory(project string) modelInventorySnapshot {
	return buildModelInventoryWith(project, workerChoices(loadProjectConfigRaw(project)), workerModelCatalog)
}

func cmdModels(project string, asJSON bool) int {
	project = absPath(project)
	if !fileExists(filepath.Join(project, ".muserquest", "config.json")) {
		fmt.Fprintf(os.Stderr, tr("项目尚未初始化 MuserQuest：%s\n"), project)
		return 1
	}
	if err := ensurePMDirs(project); err != nil {
		fmt.Fprintf(os.Stderr, tr("无法准备 PM 状态目录：%v\n"), err)
		return 1
	}
	if err := validateProjectStateLayout(project); err != nil {
		fmt.Fprintf(os.Stderr, tr("无法检查状态目录：%v\n"), err)
		return 1
	}
	snapshot := buildModelInventory(project)
	if err := writeJSON(modelInventoryPath(project), snapshot); err != nil {
		fmt.Fprintf(os.Stderr, tr("写入模型目录失败：%v\n"), err)
		return 1
	}
	// Publish the catalog pointer immediately so a manager does not need
	// to wait for the next Bridge tick before seeing the new snapshot.
	writePMStatus(project)
	if asJSON {
		data, err := marshalJSON(snapshot)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Print(string(data))
		return 0
	}
	fmt.Printf(tr("模型目录已更新：%s\n"), modelInventoryPath(project))
	fmt.Printf(tr("项目默认：%s / %s\n"), snapshot.DefaultWorker, snapshot.DefaultModel)
	for _, worker := range snapshot.Workers {
		mark := "○"
		if worker.Installed {
			mark = "✓"
		}
		line := fmt.Sprintf("  %s %-10s", mark, worker.Worker)
		if worker.Label != "" {
			line += " " + worker.Label
		}
		if worker.Installed {
			if worker.Complete {
				line += fmt.Sprintf(tr("：%d 个模型"), len(worker.Models))
			} else {
				line += fmt.Sprintf(tr("：%d 个模型（不完整）"), len(worker.Models))
			}
			if worker.SuggestedDefault != "" {
				line += tr("，建议默认 ") + worker.SuggestedDefault
			}
		} else {
			line += tr("：未安装")
		}
		fmt.Println(line)
		if worker.DiscoveryError != "" {
			fmt.Printf(tr("    提示：%s\n"), compactInventoryText(worker.DiscoveryError, 180))
		}
	}
	return 0
}

func compactInventoryText(text string, maxRunes int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return text
}
