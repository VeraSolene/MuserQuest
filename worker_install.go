package main

// Worker selection and automatic installation.
//
// Selecting an installed Worker is enough for normal use. If the user
// explicitly selects one of the built-in Workers and its CLI is not
// present, MuserQuest runs the Worker's official installer (npm,
// Homebrew, or the vendor install script) without an extra prompt.
// Only the official installers below are ever executed; a custom
// agent_commands entry is never installed automatically.

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type workerChoice struct {
	Name        string
	Label       string
	Description string
	Need        string
	Installed   bool
	Detail      string
	CanInstall  bool
}

func customWorkerNames(cfg jsonMap) []string {
	commands, _ := cfg["agent_commands"].(jsonMap)
	var names []string
	for name := range commands {
		if _, builtin := workerByName(name); !builtin {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func workerChoices(cfg jsonMap) []workerChoice {
	var choices []workerChoice
	for _, def := range workerRegistry {
		ready, detail := workerStatus(cfg, def.Name)
		choices = append(choices, workerChoice{
			Name: def.Name, Label: tr(def.Label), Description: tr(def.Desc), Need: tr(def.Need),
			Installed: ready, Detail: detail, CanInstall: true,
		})
	}
	for _, name := range customWorkerNames(cfg) {
		ready, detail := workerStatus(cfg, name)
		choices = append(choices, workerChoice{
			Name: name, Label: tr("自定义 CLI"), Installed: ready, Detail: detail, CanInstall: false,
		})
	}
	return choices
}

func promptWorkerChoice(r *bufio.Reader, out io.Writer, choices []workerChoice, defaultAgent string) (string, error) {
	if len(choices) == 0 {
		return "", fmt.Errorf(tr("没有可选择的 Worker"))
	}
	defaultName := ""
	for _, choice := range choices {
		if choice.Name == defaultAgent {
			defaultName = choice.Name
			break
		}
	}
	if defaultName == "" {
		defaultName = choices[0].Name
	}
	fmt.Fprintln(out, tr("选择执行 Worker（未安装的内置 CLI 选择后会自动安装）："))
	for i, choice := range choices {
		mark := "○"
		detail := choice.Detail
		if choice.Installed {
			mark = "✓"
		} else if choice.CanInstall {
			detail = tr("未安装（选择后自动安装）")
		} else {
			detail = tr("未安装（自定义 CLI，请手动安装）")
		}
		selected := ""
		if choice.Name == defaultName {
			selected = tr(" ← 默认")
		}
		fmt.Fprintf(out, "  %d) %-10s %-16s %s %s%s\n",
			i+1, choice.Name, choice.Label, mark, detail, selected)
		if choice.Description != "" {
			extra := "     " + choice.Description
			if choice.Need != "" {
				extra += tr("；需要：") + choice.Need
			}
			fmt.Fprintln(out, extra)
		}
	}
	for attempt := 0; attempt < 3; attempt++ {
		fmt.Fprintf(out, tr("请输入编号或名称 [直接回车使用 %s]："), defaultName)
		line, err := r.ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return "", fmt.Errorf(tr("未读取到 Worker 选择"))
		}
		line = strings.TrimSpace(line)
		if line == "" {
			return defaultName, nil
		}
		for _, choice := range choices {
			if choice.Name == line {
				return line, nil
			}
		}
		if n, convErr := strconv.Atoi(line); convErr == nil {
			if n >= 1 && n <= len(choices) {
				return choices[n-1].Name, nil
			}
			fmt.Fprintf(out, tr("编号需要在 1 到 %d 之间。\n"), len(choices))
			continue
		}
		fmt.Fprintf(out, tr("没有名为 %q 的 Worker。\n"), line)
	}
	return "", fmt.Errorf(tr("连续三次没有选择有效 Worker"))
}

type installSpec struct {
	Label string
	Name  string
	Args  []string
}

func firstAvailableCommand(has func(string) bool, names ...string) string {
	for _, name := range names {
		if has(name) {
			return name
		}
	}
	return ""
}

func npmInstallSpec(has func(string) bool, pkg, label string) (installSpec, bool) {
	if !has("npm") {
		return installSpec{}, false
	}
	return installSpec{
		Label: label,
		Name:  "npm",
		Args:  []string{"install", "-g", pkg + "@latest"},
	}, true
}

func brewInstallSpec(has func(string) bool, args []string, label string) (installSpec, bool) {
	if !has("brew") {
		return installSpec{}, false
	}
	return installSpec{Label: label, Name: "brew", Args: args}, true
}

func shellInstallSpec(has func(string) bool, url, label string) (installSpec, bool) {
	if !has("bash") {
		return installSpec{}, false
	}
	var command string
	switch {
	case has("curl"):
		command = "curl -fsSL " + url + " | bash"
	case has("wget"):
		command = "wget -qO- " + url + " | bash"
	default:
		return installSpec{}, false
	}
	return installSpec{Label: label, Name: "bash", Args: []string{"-c", command}}, true
}

// workerInstallSpecs returns fallback-ordered official installation
// methods. All URLs and package names are constants; no value from a
// project, task, or config is interpolated into a shell command.
func workerInstallSpecs(agent, goos string, has func(string) bool) []installSpec {
	var specs []installSpec
	add := func(spec installSpec, ok bool) {
		if ok {
			specs = append(specs, spec)
		}
	}
	switch agent {
	case "codex":
		add(npmInstallSpec(has, "@openai/codex", "npm: @openai/codex"))
		if goos == "darwin" {
			add(brewInstallSpec(has, []string{"install", "--cask", "codex"}, "Homebrew cask: codex"))
		}
	case "gemini":
		add(npmInstallSpec(has, "@google/gemini-cli", "npm: @google/gemini-cli"))
		add(brewInstallSpec(has, []string{"install", "gemini-cli"}, "Homebrew: gemini-cli"))
	case "claude":
		if goos == "windows" {
			if ps := firstAvailableCommand(has, "powershell.exe", "powershell", "pwsh"); ps != "" {
				specs = append(specs, installSpec{
					Label: tr("Claude Code 官方 Windows 安装脚本"),
					Name:  ps,
					Args: []string{
						"-NoProfile", "-ExecutionPolicy", "Bypass",
						"-Command", "irm https://claude.ai/install.ps1 | iex",
					},
				})
			}
		} else {
			add(shellInstallSpec(has, "https://claude.ai/install.sh", tr("Claude Code 官方安装脚本")))
		}
		add(npmInstallSpec(has, "@anthropic-ai/claude-code", "npm: @anthropic-ai/claude-code"))
		if goos == "darwin" {
			add(brewInstallSpec(has, []string{"install", "--cask", "claude-code"}, "Homebrew cask: claude-code"))
		}
	case "opencode":
		if goos == "windows" {
			add(npmInstallSpec(has, "@opencode/cli", "npm: @opencode/cli"))
		} else {
			add(shellInstallSpec(has, "https://opencode.ai/v2/install", tr("OpenCode 官方安装脚本")))
			add(npmInstallSpec(has, "@opencode/cli", "npm: @opencode/cli"))
			add(brewInstallSpec(has, []string{"install", "opencode"}, "Homebrew: opencode"))
		}
	}
	return specs
}

func refreshWorkerPATH() {
	home, _ := os.UserHomeDir()
	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".opencode", "bin"),
	}
	if _, err := exec.LookPath("npm"); err == nil {
		p := runCmd(20*time.Second, "", "", "npm", "prefix", "-g")
		if p.err == nil && p.code == 0 {
			prefix := strings.TrimSpace(p.stdout)
			if prefix != "" {
				if runtime.GOOS == "windows" {
					dirs = append(dirs, prefix)
				} else {
					dirs = append(dirs, filepath.Join(prefix, "bin"))
				}
			}
		}
	}
	path := os.Getenv("PATH")
	sep := string(os.PathListSeparator)
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		dir = filepath.Clean(dir)
		if !strings.HasPrefix(path, dir+sep) && path != dir {
			path = dir + sep + path
		}
	}
	_ = os.Setenv("PATH", path)
}

func installWorker(agent string) error {
	specs := workerInstallSpecs(agent, runtime.GOOS, func(name string) bool {
		_, err := exec.LookPath(name)
		return err == nil
	})
	if len(specs) == 0 {
		return fmt.Errorf(tr("缺少可用的安装工具（npm、Homebrew 或官方安装脚本所需的命令）"))
	}
	var failures []string
	for _, spec := range specs {
		fmt.Printf(tr("尝试通过 %s 安装 %s…\n"), spec.Label, agent)
		p := runCmd(10*time.Minute, "", "", spec.Name, spec.Args...)
		refreshWorkerPATH()
		if p.err == nil && p.code == 0 {
			if ready, _ := workerStatus(jsonMap{}, agent); ready {
				return nil
			}
			failures = append(failures, spec.Label+tr(" 返回成功，但未检测到可执行文件"))
			continue
		}
		failures = append(failures, spec.Label+"："+shortCommandError(spec.Label, p).Error())
	}
	return fmt.Errorf("%s", strings.Join(failures, "\n"))
}

// ensureWorkerReady installs a missing built-in CLI when the user has
// selected it. Existing/custom commands are never replaced. Set
// MUSERQUEST_NO_AUTO_INSTALL=1 in offline or test environments.
func ensureWorkerReady(cfg jsonMap, agent string, out io.Writer) error {
	if ready, _ := workerStatus(cfg, agent); ready {
		return nil
	}
	def, builtin := workerByName(agent)
	if !builtin {
		fmt.Fprintf(out, tr("提示：未检测到自定义 Worker %s；请确认 agent_commands 的可执行文件已安装。\n"), agent)
		return nil
	}
	if os.Getenv("MUSERQUEST_NO_AUTO_INSTALL") == "1" {
		return nil
	}
	fmt.Fprintf(out, tr("未检测到 %s，正在自动安装…\n"), def.Label)
	if err := installWorker(agent); err != nil {
		return fmt.Errorf(tr("自动安装 %s 失败：%w"), def.Label, err)
	}
	refreshWorkerPATH()
	if ready, detail := workerStatus(cfg, agent); ready {
		fmt.Fprintf(out, tr("已自动安装 %s（%s）。\n"), def.Label, detail)
		return nil
	}
	return fmt.Errorf(tr("已尝试自动安装 %s，但仍未检测到可执行文件；请重新打开终端后再试"), def.Label)
}

// knownWorkerPaths covers official per-user install locations used by
// native installers. They let the current process use a newly installed
// CLI without requiring a new shell to reload PATH.
func knownWorkerPaths(name string) []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	var names []string
	switch name {
	case "claude":
		names = []string{
			filepath.Join(home, ".local", "bin", "claude"),
			filepath.Join(home, ".claude", "local", "claude"),
		}
	case "opencode":
		names = []string{filepath.Join(home, ".opencode", "bin", "opencode")}
	}
	if runtime.GOOS == "windows" {
		for i := range names {
			names[i] += ".exe"
		}
	}
	return names
}
