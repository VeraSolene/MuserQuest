package main

// Model selection for project creation.
//
// A project gets one default Worker and one default model. The model
// chooser prefers models reported by the installed CLI itself, then
// models already used by the user's MuserQuest projects, then the
// Worker's built-in fallback only when live discovery is unavailable.
// Users can always type a custom model name; the list is a convenience,
// not a whitelist enforced at task execution.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type modelOption struct {
	ID        string
	Label     string
	Used      bool
	Current   bool
	Suggested bool
}

func (m modelOption) display() string {
	label := m.ID
	if m.Label != "" && m.Label != m.ID {
		label += " — " + m.Label
	}
	var notes []string
	if m.Current {
		notes = append(notes, tr("当前项目默认"))
	}
	if m.Used {
		notes = append(notes, tr("已使用"))
	}
	if m.Suggested {
		notes = append(notes, tr("建议"))
	}
	if len(notes) > 0 {
		label += "（" + strings.Join(notes, "，") + "）"
	}
	return label
}

type modelCatalog struct {
	Options      []modelOption
	Default      string
	DiscoveryErr error
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func stripANSI(s string) string {
	return ansiRe.ReplaceAllString(s, "")
}

func addModelOption(options []modelOption, next modelOption) []modelOption {
	if !modelRe.MatchString(next.ID) {
		return options
	}
	for i := range options {
		if options[i].ID != next.ID {
			continue
		}
		if options[i].Label == "" {
			options[i].Label = next.Label
		}
		options[i].Used = options[i].Used || next.Used
		options[i].Current = options[i].Current || next.Current
		options[i].Suggested = options[i].Suggested || next.Suggested
		return options
	}
	return append(options, next)
}

func parseCodexModelCatalog(output string) []modelOption {
	var catalog struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Visibility  string `json:"visibility"`
		} `json:"models"`
	}
	if json.Unmarshal([]byte(output), &catalog) != nil {
		return nil
	}
	var options []modelOption
	for _, model := range catalog.Models {
		visibility := strings.ToLower(strings.TrimSpace(model.Visibility))
		if visibility != "" && visibility != "list" {
			continue
		}
		options = addModelOption(options, modelOption{ID: model.Slug, Label: model.DisplayName})
	}
	return options
}

func parseOpenCodeModelList(output string) []modelOption {
	var options []modelOption
	for _, line := range strings.Split(stripANSI(output), "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "/") || !modelRe.MatchString(line) {
			continue
		}
		options = addModelOption(options, modelOption{ID: line})
	}
	return options
}

func parseGeminiModelList(output string) []modelOption {
	type geminiModel struct {
		ID          string `json:"id"`
		ModelID     string `json:"modelId"`
		DisplayName string `json:"displayName"`
		Name        string `json:"name"`
	}
	var rows []geminiModel
	if start := strings.Index(output, "["); start >= 0 {
		if json.Unmarshal([]byte(output[start:]), &rows) != nil {
			rows = nil
		}
	}
	if rows == nil {
		var wrapper struct {
			Models []geminiModel `json:"models"`
		}
		if start := strings.Index(output, "{"); start >= 0 && json.Unmarshal([]byte(output[start:]), &wrapper) == nil {
			rows = wrapper.Models
		}
	}
	var options []modelOption
	for _, row := range rows {
		id := row.ID
		if id == "" {
			id = row.ModelID
		}
		label := row.DisplayName
		if label == "" {
			label = row.Name
		}
		options = addModelOption(options, modelOption{ID: id, Label: label})
	}
	if len(options) > 0 {
		return options
	}
	// Older Gemini CLI versions only have --list-models. Its text output
	// contains lines like "gemini-2.5-pro (gemini-2.5-pro)".
	lineRe := regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._/-]*)\s+\((.+)\)\s*$`)
	for _, line := range strings.Split(stripANSI(output), "\n") {
		match := lineRe.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		options = addModelOption(options, modelOption{ID: match[1], Label: match[2]})
	}
	return options
}

func claudeModelOptions() []modelOption {
	return []modelOption{
		{ID: "sonnet", Label: tr("最新 Sonnet")},
		{ID: "opus", Label: tr("最新 Opus")},
		{ID: "haiku", Label: tr("最新 Haiku")},
		{ID: "fable", Label: tr("最新 Fable")},
		{ID: "default", Label: tr("由 Claude Code 选择")},
	}
}

// workerExecutable resolves the binary used for model discovery and the
// same binary the task runner will execute.
func workerExecutable(cfg jsonMap, agent string) string {
	binary := agent
	if w, ok := workerByName(agent); ok && w.Binary != "" {
		binary = w.Binary
	}
	if tmpl, ok := agentCommand(cfg, agent); ok && len(tmpl) > 0 {
		binary = tmpl[0]
	}
	if path, ok := detectWorkerBinary(agent, binary); ok {
		return path
	}
	return ""
}

func shortCommandError(label string, p cmdResult) error {
	detail := strings.TrimSpace(firstNonEmpty(p.stderr, p.stdout))
	if p.err != nil {
		detail = firstNonEmpty(p.err.Error(), detail)
	}
	if detail != "" {
		detail = tail(detail, 500)
	}
	if detail == "" {
		return fmt.Errorf(tr("%s 失败（退出码 %d）"), label, p.code)
	}
	return fmt.Errorf(tr("%s 失败：%s"), label, detail)
}

func workerAvailableModels(cfg jsonMap, agent string) ([]modelOption, error) {
	exe := workerExecutable(cfg, agent)
	if exe == "" {
		return nil, fmt.Errorf(tr("未检测到 %s 的可执行文件"), agent)
	}
	switch agent {
	case "codex":
		var lastErr error
		for _, args := range [][]string{
			{"debug", "models"},
			{"debug", "models", "--bundled"},
		} {
			p := runCmd(45*time.Second, "", "", exe, args...)
			if p.err == nil && p.code == 0 {
				if options := parseCodexModelCatalog(p.stdout); len(options) > 0 {
					return options, nil
				}
			}
			lastErr = shortCommandError("codex "+strings.Join(args, " "), p)
		}
		return nil, lastErr
	case "opencode":
		p := runCmd(30*time.Second, "", "", exe, "models")
		if p.err != nil || p.code != 0 {
			return nil, shortCommandError("opencode models", p)
		}
		options := parseOpenCodeModelList(p.stdout)
		if len(options) == 0 {
			return nil, fmt.Errorf(tr("opencode models 没有返回可识别的模型"))
		}
		return options, nil
	case "gemini":
		p := runCmd(30*time.Second, "", "", exe, "models", "-o", "json")
		if p.err == nil && p.code == 0 {
			if options := parseGeminiModelList(p.stdout); len(options) > 0 {
				return options, nil
			}
		}
		fallback := runCmd(30*time.Second, "", "", exe, "--list-models")
		if fallback.err == nil && fallback.code == 0 {
			if options := parseGeminiModelList(fallback.stdout); len(options) > 0 {
				return options, nil
			}
		}
		if p.err != nil || p.code != 0 {
			return nil, shortCommandError("gemini models", p)
		}
		return nil, shortCommandError("gemini --list-models", fallback)
	case "claude":
		// Claude Code exposes aliases rather than a non-interactive model
		// list. Full model names can still be typed manually.
		return claudeModelOptions(), nil
	default:
		// Custom CLI workers do not have a standard model-discovery
		// protocol. Previously used names and manual input still work.
		return nil, nil
	}
}

// usedModelsByAgent finds default or task models already used by the
// user's registered projects. This keeps known-good choices available
// even when a CLI cannot enumerate its catalog without a login.
func usedModelsByAgent(agent string) []string {
	if agent == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(model string) {
		if !modelRe.MatchString(model) || seen[model] {
			return
		}
		seen[model] = true
		out = append(out, model)
	}
	for _, raw := range loadProjects() {
		project := expandPath(raw)
		if project == "" {
			continue
		}
		if cfg, ok := readJSON(dirsFor(project).config, nil).(jsonMap); ok &&
			getString(cfg, "agent", "") == agent {
			add(getString(cfg, "default_model", ""))
		}
		dirs := dirsFor(project)
		for _, dir := range []string{dirs.results, dirs.running, dirs.queue} {
			files := listTaskFiles(dir)
			if len(files) > 200 {
				files = files[len(files)-200:]
			}
			for _, file := range files {
				task, _ := readJSON(file, jsonMap{}).(jsonMap)
				if getString(task, "agent", "") == agent {
					add(getString(task, "model", ""))
				}
			}
		}
	}
	return out
}

func workerModelCatalog(cfg jsonMap, agent, current string) modelCatalog {
	var catalog modelCatalog
	available, err := workerAvailableModels(cfg, agent)
	catalog.DiscoveryErr = err
	for _, option := range available {
		catalog.Options = addModelOption(catalog.Options, option)
	}
	if len(available) == 0 {
		if _, builtin := workerByName(agent); builtin {
			if fallback := defaultModelFor(agent); fallback != "" {
				catalog.Options = addModelOption(catalog.Options,
					modelOption{ID: fallback, Suggested: true})
			}
		}
	}
	if current != "" {
		catalog.Options = addModelOption(catalog.Options,
			modelOption{ID: current, Current: true})
	}
	for _, used := range usedModelsByAgent(agent) {
		catalog.Options = addModelOption(catalog.Options, modelOption{ID: used, Used: true})
	}
	has := func(id string) bool {
		for _, option := range catalog.Options {
			if option.ID == id {
				return true
			}
		}
		return false
	}
	switch {
	case current != "" && has(current):
		catalog.Default = current
	case has(defaultModelFor(agent)):
		catalog.Default = defaultModelFor(agent)
	case len(catalog.Options) > 0:
		catalog.Default = catalog.Options[0].ID
	}
	return catalog
}

func promptModelChoice(r *bufio.Reader, out io.Writer, agent string, catalog modelCatalog) (string, error) {
	if catalog.DiscoveryErr != nil {
		if len(catalog.Options) == 0 {
			fmt.Fprintf(out, tr("无法读取 %s 的模型列表：%v\n"), agent, catalog.DiscoveryErr)
		} else {
			fmt.Fprintf(out, tr("提示：没有完整读取到 %s 的实时模型列表（%v）；下面包含已有/建议模型。\n"),
				agent, catalog.DiscoveryErr)
		}
	}
	if len(catalog.Options) > 0 {
		fmt.Fprintf(out, tr("选择项目默认模型（%s）：\n"), agent)
		for i, option := range catalog.Options {
			fmt.Fprintf(out, "  %d) %s\n", i+1, option.display())
		}
	}
	for attempt := 0; attempt < 3; attempt++ {
		if catalog.Default != "" {
			fmt.Fprintf(out, tr("请输入编号或模型名 [直接回车使用 %s]："), catalog.Default)
		} else {
			fmt.Fprint(out, tr("请输入模型名："))
		}
		line, err := r.ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return "", fmt.Errorf(tr("未读取到模型选择"))
		}
		line = strings.TrimSpace(line)
		if line == "" {
			if catalog.Default != "" {
				return catalog.Default, nil
			}
			fmt.Fprintln(out, tr("需要输入一个模型名。"))
			continue
		}
		for _, option := range catalog.Options {
			if option.ID == line {
				return line, nil
			}
		}
		if n, convErr := strconv.Atoi(line); convErr == nil {
			if n >= 1 && n <= len(catalog.Options) {
				return catalog.Options[n-1].ID, nil
			}
			if len(catalog.Options) > 0 {
				fmt.Fprintf(out, tr("编号需要在 1 到 %d 之间。\n"), len(catalog.Options))
				continue
			}
		}
		if !modelRe.MatchString(line) {
			fmt.Fprintln(out, tr("模型名格式不合法：只能包含字母、数字、点、下划线、斜杠和连字符，且不能以符号开头。"))
			continue
		}
		fmt.Fprintf(out, tr("将使用自定义模型：%s\n"), line)
		return line, nil
	}
	return "", fmt.Errorf(tr("连续三次没有选择有效模型"))
}
