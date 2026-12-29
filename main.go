// MuserQuest: local project manager bridge for user-selected workers
// (Codex CLI / Claude Code / Gemini CLI / OpenCode).
//
// Single static binary, standard library only. The bridge watches registered
// projects' .muserquest/queue folders, claims task JSON files atomically,
// runs the selected agent CLI in an isolated Git worktree, runs acceptance
// commands, and writes structured results for MuserQuest to review.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const version = "0.10.1"

//go:embed templates/*.md templates/en/*.md
var templateFS embed.FS

// ---- worker registry ----
//
// Workers are CLI adapters, not hard-coded branches. Each runs an
// existing coding-agent CLI (argv template, {model}/{effort}/{prompt}
// placeholders; prompt goes on stdin when the template has no {prompt}).
// API-only models are not workers: they cannot run shell commands or
// edit files themselves. Users who want DeepSeek/GLM/Kimi/Qwen models
// reach them through OpenCode, which supports those providers.

type workerDef struct {
	Name         string
	Label        string
	Desc         string
	Need         string
	DefaultModel string
	Binary       string
	Command      []string
	Guide        []string
}

// Worker metadata stores canonical Chinese source text; display sites
// translate it with tr() at use time so package initialization does not
// depend on the active language.
var workerRegistry = []workerDef{
	{
		Name: "codex", Label: "Codex CLI",
		Desc: "OpenAI 编码 Agent，自动派工与档位路由成熟",
		Need: "Codex CLI，并登录", DefaultModel: "gpt-6.2-sol", Binary: "codex",
		Command: []string{"codex", "exec", "--sandbox", "workspace-write", "-m", "{model}", "-c", `model_reasoning_effort="{effort}"`, "-"},
		Guide: []string{
			"Codex CLI：按 OpenAI 官方 Codex 文档安装 CLI 并完成登录（同一账号/订阅）。",
			"安装后在终端运行：codex --version",
			"再运行：muserquest doctor",
		},
	},
	{
		Name: "claude", Label: "Claude Code",
		Desc: "Anthropic Claude Code，适合已有 Claude 订阅",
		Need: "Claude Code，并登录", DefaultModel: "sonnet", Binary: "claude",
		// Headless Claude Code starts in Manual mode by default. acceptEdits
		// lets the Worker modify files; user-level settings still control
		// additional tools. Only user settings are loaded so repository
		// hooks and MCP servers cannot run inside the session.
		Command: []string{"claude", "-p", "--model", "{model}", "--permission-mode", "acceptEdits", "--setting-sources", "user", "--strict-mcp-config"},
		Guide: []string{
			"Claude Code：按 Anthropic 官方 Claude Code 文档安装 CLI 并完成登录（同一账号/订阅）。",
			"Worker 自动批准文件编辑；其他权限由你的用户级 Claude Code 设置决定。",
			"安装后在终端运行：claude --version",
			"再运行：muserquest doctor",
		},
	},
	{
		Name: "gemini", Label: "Gemini CLI",
		Desc: "Google Gemini CLI headless 模式",
		Need: "安装 Gemini CLI 并登录", DefaultModel: "gemini-2.5-pro", Binary: "gemini",
		Command: []string{"gemini", "--approval-mode", "auto_edit", "-m", "{model}", "-p", "{prompt}"},
		Guide: []string{
			"Gemini CLI：按 Google 官方 Gemini CLI 文档安装，并完成登录。",
			"安装后在终端运行：gemini --version",
			"再运行：muserquest doctor",
		},
	},
	{
		Name: "opencode", Label: "OpenCode",
		Desc: "开源编码 Agent，可接 GLM/Kimi/Qwen/DeepSeek 等多家模型",
		Need: "安装 OpenCode 并配置模型供应商", DefaultModel: "zhipu/glm-4.6", Binary: "opencode",
		Command: []string{"opencode", "run", "--model", "{model}", "{prompt}"},
		Guide: []string{
			"OpenCode：按 OpenCode 官方文档安装，并配置要用的模型供应商（GLM/Kimi/Qwen/DeepSeek 等）。",
			"安装后在终端运行：opencode --version",
			"模型名用 供应商/模型 形式，如 zhipu/glm-4.6，以 OpenCode 当前支持为准。",
			"再运行：muserquest doctor",
		},
	},
}

func workerByName(name string) (workerDef, bool) {
	for _, w := range workerRegistry {
		if w.Name == name {
			return w, true
		}
	}
	return workerDef{}, false
}

func workerNames() []string {
	var names []string
	for _, w := range workerRegistry {
		names = append(names, w.Name)
	}
	return names
}

// removedAPIWorkers were selectable in an unreleased build. They are
// rejected with a migration hint instead of a generic unknown-worker error.
var removedAPIWorkers = map[string]bool{
	"deepseek": true, "glm": true, "kimi": true, "qwen": true,
}

func isRemovedAPIWorker(name string) bool { return removedAPIWorkers[name] }

func removedWorkerHint(name string) string {
	return fmt.Sprintf(tr("Worker %s 已移除：API 型模型不能执行 shell，MuserQuest 只支持 CLI 型 Worker（%s），或在 config 的 agent_commands 中自定义 CLI。想用 DeepSeek/GLM/Kimi/Qwen 模型可通过 OpenCode 接入，Gemini 请用 Gemini CLI。请运行 muserquest setup 改选。"),
		name, strings.Join(workerNames(), "/"))
}

// isKnownWorker reports whether name is a built-in CLI worker or a
// user-defined CLI command (config agent_commands).
func isKnownWorker(cfg jsonMap, name string) bool {
	if _, ok := workerByName(name); ok {
		return true
	}
	_, ok := agentCommand(cfg, name)
	return ok
}

func defaultModelFor(name string) string {
	if w, ok := workerByName(name); ok {
		return w.DefaultModel
	}
	return "default"
}

type jsonMap = map[string]any

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

var slugRe = regexp.MustCompile(`[^a-zA-Z0-9]+`)

func slugify(text string) string {
	s := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(text), "-"), "-")
	if s == "" {
		s = "task"
	}
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

func homeDir() string {
	if h := os.Getenv("MUSERQUEST_HOME"); h != "" {
		return expandPath(h)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".muserquest")
}

func expandPath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, _ := os.UserHomeDir()
		if p == "~" {
			return home
		}
		return filepath.Join(home, p[2:])
	}
	return p
}

func absPath(p string) string {
	p = expandPath(p)
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}

func readJSON(path string, def any) any {
	data, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return def
	}
	return v
}

func marshalJSON(data any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeJSON(path string, data any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content, err := marshalJSON(data)
	if err != nil {
		return err
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := path + "." + hex.EncodeToString(rnd[:]) + ".tmp"
	if err := os.WriteFile(tmp, content, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

type cmdResult struct {
	stdout, stderr string
	code           int
	err            error // timeout or start failure
}

func runCmd(timeout time.Duration, dir, input, name string, args ...string) cmdResult {
	return runCmdTee(timeout, dir, input, nil, name, args...)
}

// lockedWriter serializes concurrent stdout/stderr writes to one log file.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// runCmdTee is runCmd plus live streaming of stdout/stderr to logW (when
// non-nil) so `monitor` can show the latest log line and detect a
// worker that stopped producing output. Captured output is unchanged.
func runCmdTee(timeout time.Duration, dir, input string, logW io.Writer, name string, args ...string) cmdResult {
	return runCmdTeePID(timeout, dir, input, logW, nil, name, args...)
}

// runCmdTeePID additionally reports the child PID via onStart and runs the
// child in its own process group, so `cancel` can terminate the worker
// tree and timeouts kill grandchildren too. Used for worker and
// acceptance commands only; plain git/version calls keep default grouping.
func runCmdTeePID(timeout time.Duration, dir, input string, logW io.Writer, onStart func(pid int), name string, args ...string) cmdResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if onStart != nil {
		setProcessGroup(cmd)
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return nil
			}
			return killProcessGroup(cmd.Process.Pid, true)
		}
		cmd.WaitDelay = 5 * time.Second
	}
	if dir != "" {
		cmd.Dir = dir
	}
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	var outBuf, errBuf bytes.Buffer
	if logW != nil {
		lw := &lockedWriter{w: logW}
		cmd.Stdout = io.MultiWriter(&outBuf, lw)
		cmd.Stderr = io.MultiWriter(&errBuf, lw)
	} else {
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
	}
	if err := cmd.Start(); err != nil {
		return cmdResult{code: -1, err: err}
	}
	if onStart != nil {
		onStart(cmd.Process.Pid)
	}
	err := cmd.Wait()
	res := cmdResult{stdout: outBuf.String(), stderr: errBuf.String()}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.code = exitErr.ExitCode()
		} else {
			res.code = -1
			res.err = err
		}
		if ctx.Err() == context.DeadlineExceeded {
			res.err = context.DeadlineExceeded
		}
	}
	return res
}

func runShell(timeout time.Duration, dir, command string) cmdResult {
	return runShellTee(timeout, dir, command, nil)
}

func runShellTee(timeout time.Duration, dir, command string, logW io.Writer) cmdResult {
	return runShellTeePID(timeout, dir, command, logW, nil)
}

func runShellTeePID(timeout time.Duration, dir, command string, logW io.Writer, onStart func(pid int)) cmdResult {
	return runShellTeePIDWithSandbox(timeout, dir, command, logW, onStart, nil)
}

// runShellTeePIDWithSandbox runs an acceptance shell command inside the
// same write containment as the Worker. Acceptance often executes test
// scripts modified by the Worker, so it must not be treated as trusted.
func runShellTeePIDWithSandbox(timeout time.Duration, dir, command string, logW io.Writer,
	onStart func(pid int), sandbox *workerSandbox) cmdResult {
	if runtime.GOOS == "windows" {
		exe, prefix := "cmd", []string{}
		if sandbox != nil {
			exe, prefix = sandbox.wrap("cmd")
		}
		args := append(append([]string{}, prefix...), "/c", command)
		return runCmdTeePID(timeout, dir, "", logW, onStart, exe, args...)
	}
	exe, prefix := "sh", []string{}
	if sandbox != nil {
		exe, prefix = sandbox.wrap("sh")
	}
	args := append(append([]string{}, prefix...), "-c", command)
	return runCmdTeePID(timeout, dir, "", logW, onStart, exe, args...)
}

func git(project string, timeout time.Duration, args ...string) cmdResult {
	return runCmd(timeout, project, "", "git", args...)
}

func whichVersion(name string) (installed bool, ver string) {
	exe, err := exec.LookPath(name)
	if err != nil {
		return false, ""
	}
	p := runCmd(10*time.Second, "", "", exe, "--version")
	out := strings.TrimSpace(p.stdout)
	if out == "" {
		out = strings.TrimSpace(p.stderr)
	}
	if out != "" {
		ver = strings.SplitN(out, "\n", 2)[0]
		ver = strings.TrimRight(ver, "\r")
	}
	if p.err != nil {
		ver = fmt.Sprintf("version check failed: %v", p.err)
	}
	return true, ver
}

// ---- global / project config (JSON formats compatible with the Python core) ----

func globalConfigPath() string { return filepath.Join(homeDir(), "config.json") }

func loadGlobalConfig() jsonMap {
	cfg := jsonMap{"default_agent": "codex", "max_workers": 2, "poll_seconds": 3, "language": "zh"}
	if stored, ok := readJSON(globalConfigPath(), jsonMap{}).(jsonMap); ok {
		for k, v := range stored {
			cfg[k] = v
		}
	}
	return cfg
}

func saveGlobalConfig(cfg jsonMap) error {
	if err := writeJSON(globalConfigPath(), cfg); err != nil {
		return err
	}
	// The optional callback section holds an SMTP app password. Keep the
	// global config owner-only whenever it is present.
	if _, ok := cfg["callback"]; ok {
		_ = os.Chmod(globalConfigPath(), 0o600)
	}
	return nil
}

func projectsPath() string { return filepath.Join(homeDir(), "projects.json") }

func loadProjects() []string {
	raw, ok := readJSON(projectsPath(), []any{}).([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func registerProject(project string) {
	var projects []any
	for _, p := range loadProjects() {
		if expandPath(p) != project {
			projects = append(projects, p)
		}
	}
	projects = append(projects, project)
	_ = writeJSON(projectsPath(), projects)
}

type projectDirs struct {
	base, queue, running, results, logs, worktrees, config string
}

func dirsFor(project string) projectDirs {
	base := filepath.Join(project, ".muserquest")
	return projectDirs{
		base: base, queue: filepath.Join(base, "queue"),
		running: filepath.Join(base, "running"), results: filepath.Join(base, "results"),
		logs: filepath.Join(base, "logs"), worktrees: filepath.Join(base, "worktrees"),
		config: filepath.Join(base, "config.json"),
	}
}

func ensureProjectDirs(project string) (projectDirs, error) {
	d := dirsFor(project)
	if err := ensureStateBase(project); err != nil {
		return d, err
	}
	for _, p := range []string{d.queue, d.running, d.results, d.logs, d.worktrees} {
		if err := ensureStateDir(p, 0o755, true); err != nil {
			return d, err
		}
	}
	if err := ensurePMDirs(project); err != nil {
		return d, err
	}
	if err := ensureStateGitignore(project); err != nil {
		return d, err
	}
	if err := ensureCallbacksDir(project); err != nil {
		return d, err
	}
	if err := validateProjectStateLayout(project); err != nil {
		return d, err
	}
	return d, nil
}

func ensureCallbacksDir(project string) error {
	return ensureStateDir(filepath.Join(dirsFor(project).base, "callbacks"), 0o700, true)
}

func toStringSlice(v any) ([]string, bool) {
	switch t := v.(type) {
	case []string:
		return t, true
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		if t == float64(int(t)) {
			return int(t), true
		}
	case int:
		return t, true
	case json.Number:
		n, err := t.Int64()
		return int(n), err == nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err == nil
	}
	return 0, false
}

func getString(m jsonMap, key, def string) string {
	if s, ok := m[key].(string); ok && s != "" {
		return s
	}
	return def
}

// loadProjectConfigRaw returns the merged config as stored on disk.
func loadProjectConfigRaw(project string) jsonMap {
	global := loadGlobalConfig()
	cfg := jsonMap{
		"agent":            getString(global, "default_agent", "codex"),
		"base_branch":      "main",
		"max_task_seconds": 3600,
	}
	stored, _ := readJSON(dirsFor(project).config, jsonMap{}).(jsonMap)
	// Executable project configuration is only trusted when the config
	// file is local and untracked. A repository can otherwise commit its
	// own agent_commands or disable worker_sandbox and have Bridge use it
	// on every run. Safe defaults (agent/model/base_branch) may still be
	// shared through a tracked config, and global commands remain usable.
	storedTracked := projectConfigTracked(project)
	for k, v := range stored {
		if k == "agent_commands" || k == "worker_sandbox" || k == "worker_sandbox_command" {
			continue
		}
		cfg[k] = v
	}
	commands := jsonMap{}
	for _, w := range workerRegistry {
		commands[w.Name] = stringsToAny(w.Command)
	}
	// Global custom CLI commands are usable in every project; a project's
	// own agent_commands entry overrides the global one for that project.
	if globalCmds, ok := global["agent_commands"].(jsonMap); ok {
		for k, v := range globalCmds {
			commands[k] = v
		}
	}
	if storedCmds, ok := stored["agent_commands"].(jsonMap); ok && !storedTracked {
		for k, v := range storedCmds {
			commands[k] = v
		}
	}
	cfg["agent_commands"] = commands
	if v, ok := global["worker_sandbox"]; ok {
		cfg["worker_sandbox"] = v
	}
	if !storedTracked {
		if v, ok := stored["worker_sandbox"]; ok {
			cfg["worker_sandbox"] = v
		}
	}
	if v, ok := global["worker_sandbox_command"]; ok {
		cfg["worker_sandbox_command"] = v
	}
	if !storedTracked {
		if v, ok := stored["worker_sandbox_command"]; ok {
			cfg["worker_sandbox_command"] = v
		}
	}
	return cfg
}

func stringsToAny(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

func agentCommand(cfg jsonMap, agent string) ([]string, bool) {
	cmds, ok := cfg["agent_commands"].(jsonMap)
	if !ok {
		return nil, false
	}
	parts, ok := toStringSlice(cmds[agent])
	return parts, ok && len(parts) > 0
}

func platformName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	}
	return runtime.GOOS
}

// ---- worker binary resolution ----

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Ext(path), ".exe")
	}
	return info.Mode()&0o111 != 0
}

// detectWorkerBinary resolves a Worker CLI executable. Workers are
// CLI-only: PATH first, then known official per-user install locations
// for the built-in Workers. A custom command whose program differs from
// the built-in binary is respected as-is.
func detectWorkerBinary(name, binary string) (path string, ok bool) {
	if exe, err := exec.LookPath(binary); err == nil {
		return exe, true
	}
	if w, isBuiltin := workerByName(name); isBuiltin && binary == w.Binary {
		for _, candidate := range knownWorkerPaths(name) {
			if isExecutableFile(candidate) {
				return candidate, true
			}
		}
	}
	return "", false
}

func versionOf(exe string) string {
	p := runCmd(10*time.Second, "", "", exe, "--version")
	out := strings.TrimSpace(p.stdout)
	if out == "" {
		out = strings.TrimSpace(p.stderr)
	}
	if out != "" {
		ver := strings.SplitN(out, "\n", 2)[0]
		return strings.TrimRight(ver, "\r")
	}
	if p.err != nil {
		return fmt.Sprintf("version check failed: %v", p.err)
	}
	return tr("已安装")
}

// ---- doctor / setup ----

// workerStatus reports whether a worker looks usable right now.
func workerStatus(cfg jsonMap, name string) (ready bool, detail string) {
	binary := name
	if w, ok := workerByName(name); ok && w.Binary != "" {
		binary = w.Binary
	}
	if tmpl, ok := agentCommand(cfg, name); ok && len(tmpl) > 0 {
		binary = tmpl[0]
	}
	path, ok := detectWorkerBinary(name, binary)
	if !ok {
		return false, tr("未安装")
	}
	return true, "CLI：" + versionOf(path)
}

func printWorkerList(cfg jsonMap, selected string) {
	fmt.Println(tr("可用 Worker（muserquest setup --agent <名称> 选择）："))
	for _, w := range workerRegistry {
		ready, detail := workerStatus(cfg, w.Name)
		mark := "○"
		if ready {
			mark = "✓"
		}
		sel := ""
		if w.Name == selected {
			sel = tr(" ← 当前默认")
		}
		fmt.Printf("  %s %-9s %-16s %s%s\n", mark, w.Name, tr(w.Label), detail, sel)
	}
	fmt.Println(tr("  自定义 CLI：config 的 agent_commands，见教程。想用 DeepSeek/GLM/Kimi/Qwen 模型可通过 OpenCode 接入。"))
}

// globalWorkerContext builds the Worker command catalog used by setup and
// doctor (no project config is involved).
func globalWorkerContext(global jsonMap) jsonMap {
	cfg := jsonMap{"agent_commands": jsonMap{}}
	for _, w := range workerRegistry {
		cfg["agent_commands"].(jsonMap)[w.Name] = stringsToAny(w.Command)
	}
	if storedCmds, ok := global["agent_commands"].(jsonMap); ok {
		for k, v := range storedCmds {
			cfg["agent_commands"].(jsonMap)[k] = v
		}
	}
	return cfg
}

func printDoctor(agent string) int {
	global := loadGlobalConfig()
	selected := agent
	if selected == "" {
		selected = getString(global, "default_agent", "codex")
	}
	cfg := globalWorkerContext(global)
	fmt.Println(tr("MuserQuest 环境检查（https://muser.quest）"))
	fmt.Printf(tr("操作系统：%s %s / MuserQuest %s\n"), platformName(), runtime.GOARCH, version)
	fmt.Printf(tr("默认执行 Worker：%s\n"), selected)
	gitOK, gitVer := whichVersion("git")
	if gitOK {
		fmt.Printf("✓ Git：%s\n", gitVer)
	} else {
		fmt.Println(tr("✗ Git：未安装（必需依赖，worktree 隔离靠它）"))
		fmt.Println(tr("提示：请按官方渠道安装：https://git-scm.com/downloads"))
		switch runtime.GOOS {
		case "windows":
			fmt.Println(tr("  Windows 也可在 PowerShell 运行：winget install --id Git.Git -e"))
		case "darwin":
			fmt.Println(tr("  macOS 也可运行：xcode-select --install"))
		case "linux":
			fmt.Println(tr("  Linux 可用系统包管理器安装 git 包。"))
		}
	}
	printWorkerList(cfg, selected)
	if isRemovedAPIWorker(selected) {
		fmt.Printf("\n%s\n", removedWorkerHint(selected))
		return 2
	}
	if !isKnownWorker(cfg, selected) {
		fmt.Printf(tr("\n未知 Worker：%s。可用：%s，或在 config 中自定义。\n"),
			selected, strings.Join(workerNames(), "/"))
		return 2
	}
	ready, detail := workerStatus(cfg, selected)
	if !ready {
		fmt.Printf(tr("\n所选 Worker（%s）尚不可用：%s\n"), selected, detail)
		if w, ok := workerByName(selected); ok {
			for _, line := range w.Guide {
				fmt.Printf("- %s\n", tr(line))
			}
		}
		return 2
	}
	if !gitOK {
		return 2
	}
	fmt.Println(tr("\nBridge：可用（muserquest bridge daemon / run-once）"))
	return 0
}

func cmdSetup(agent string, maxWorkers int) int {
	cfg := loadGlobalConfig()
	if old := getString(cfg, "default_agent", ""); isRemovedAPIWorker(old) && agent == "" {
		fmt.Println(removedWorkerHint(old))
	}
	probe := globalWorkerContext(cfg)
	if agent == "" {
		if stdinIsTTY() {
			chosen, err := promptWorkerChoice(bufio.NewReader(os.Stdin), os.Stdout,
				workerChoices(probe), getString(cfg, "default_agent", "codex"))
			if err != nil {
				fmt.Println(err)
				return 2
			}
			agent = chosen
		} else {
			agent = getString(cfg, "default_agent", "codex")
		}
	}
	if isRemovedAPIWorker(agent) {
		fmt.Println(removedWorkerHint(agent))
		return 2
	}
	if !isKnownWorker(probe, agent) {
		fmt.Printf(tr("未知 Worker：%s。可用：%s，或先在 config 中自定义 agent_commands。\n"),
			agent, strings.Join(workerNames(), "/"))
		return 2
	}
	if err := ensureWorkerReady(probe, agent, os.Stdout); err != nil {
		fmt.Println(err)
		return 1
	}
	cfg["default_agent"] = agent
	cfg["max_workers"] = maxWorkers
	if err := saveGlobalConfig(cfg); err != nil {
		fmt.Println(err)
		return 1
	}
	fmt.Printf(tr("已保存默认 Worker：%s；最大并行 Worker：%d\n"), agent, maxWorkers)
	return printDoctor(agent)
}

// ---- init ----

func templateContent(name string) (string, bool) {
	names := []string{name}
	if isEnglishCLI() {
		names = []string{"en/" + name, name}
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		exeDir := filepath.Dir(exe)
		for _, candidate := range names {
			candidates = append(candidates,
				filepath.Join(exeDir, "templates", candidate),
				filepath.Join(exeDir, "..", "templates", candidate),
			)
		}
	}
	for _, candidate := range names {
		candidates = append(candidates, filepath.Join(homeDir(), "app", "templates", candidate))
	}
	// Never read templates from the current working directory: a project
	// checked out under another project (or an unrelated cwd) must not be
	// able to inject AGENTS.md/report content into a newly initialized
	// project. Only the installed binary's templates and the embedded
	// fallback are trusted.
	for _, c := range candidates {
		if data, err := os.ReadFile(c); err == nil {
			return string(data), true
		}
	}
	for _, candidate := range names {
		if data, err := templateFS.ReadFile("templates/" + candidate); err == nil {
			return string(data), true
		}
	}
	return "", false
}

func copyTemplate(name, dest string, replacements map[string]string) {
	if _, err := os.Stat(dest); err == nil {
		return
	}
	text, ok := templateContent(name)
	if !ok {
		return
	}
	for k, v := range replacements {
		text = strings.ReplaceAll(text, "{{"+k+"}}", v)
	}
	_ = os.MkdirAll(filepath.Dir(dest), 0o755)
	_ = os.WriteFile(dest, []byte(text), 0o644)
}

func ensureGitignore(project string) error {
	path := filepath.Join(project, ".gitignore")
	if err := ensureStateFile(path); err != nil {
		return err
	}
	var lines []string
	if data, err := os.ReadFile(path); err == nil {
		lines = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf(tr("无法读取 .gitignore：%w"), err)
	}
	wanted := []string{".muserquest/queue/", ".muserquest/running/", ".muserquest/results/",
		".muserquest/logs/", ".muserquest/worktrees/", ".muserquest/callbacks/",
		".muserquest/pm/", ".muserquest/sandbox/", ".muserquest/config.json",
		".muserquest/events.jsonl", ".muserquest.imported-*/", ".muserquest.quarantine-*/",
		".muserquest.replaced-*/",
		".env", ".env.*", "!.env.example"}
	changed := false
	for _, w := range wanted {
		found := false
		for _, l := range lines {
			if l == w {
				found = true
				break
			}
		}
		if !found {
			lines = append(lines, w)
			changed = true
		}
	}
	if changed {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ensureStateGitignore protects local runtime state for projects created
// by older versions, whose root .gitignore may predate PM requests, event
// logs or callback records. A nested ignore file is repository-local and
// never dirties the tracked root .gitignore. The self-entry keeps the
// ignore file itself out of `git add -A`.
func ensureStateGitignore(project string) error {
	path := filepath.Join(dirsFor(project).base, ".gitignore")
	if err := ensureStateFile(path); err != nil {
		return err
	}
	var lines []string
	exists := false
	if data, err := os.ReadFile(path); err == nil {
		exists = true
		lines = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf(tr("无法读取状态 .gitignore：%w"), err)
	}
	if !exists {
		lines = []string{"# MuserQuest local state must never be committed."}
	}
	wanted := []string{
		".gitignore",
		"config.json",
		"queue/", "running/", "results/", "logs/", "worktrees/", "callbacks/", "pm/",
		"sandbox/", "events.jsonl",
	}
	changed := !exists
	for _, w := range wanted {
		found := false
		for _, l := range lines {
			if l == w {
				found = true
				break
			}
		}
		if !found {
			lines = append(lines, w)
			changed = true
		}
	}
	if changed {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

type initOptions struct {
	path, name, agent, model, baseBranch string
	noGit, trustExistingState            bool
}

func cmdInit(o initOptions) int {
	project := absPath(o.path)
	name := o.name
	if name == "" {
		name = filepath.Base(project)
	}
	wasRegistered := isRegisteredProject(project)
	trackedConfig := projectConfigTracked(project)
	quarantined, err := quarantineImportedState(project, o.trustExistingState)
	if err != nil {
		fmt.Println(tr("无法隔离已有 .muserquest 状态，已中止导入："), err)
		return 1
	}
	if quarantined != "" {
		fmt.Printf(tr("注意：该目录尚未在 MuserQuest 注册，已有 .muserquest 状态已隔离到：%s\n"), quarantined)
		fmt.Println(tr("为避免执行仓库带入的配置、任务或 PM 请求，本次导入使用全新的运行时状态。"))
		fmt.Println(tr("这份备份不会被执行；如确认可信，请先停止 Bridge、将备份移回 .muserquest，再用 --trust-existing-state 重新导入。"))
	}
	if trackedConfig {
		fmt.Println(tr("注意：仓库跟踪了 .muserquest/config.json。其中的 agent_commands、worker_sandbox 与 worker_sandbox_command 将被忽略；"))
		fmt.Println(tr("如需项目级自定义 Worker 或沙箱设置，请取消跟踪该文件，或把命令放到全局 ~/.muserquest/config.json。"))
	}
	probe := loadProjectConfigRaw(project)
	interactive := stdinIsTTY()
	var reader *bufio.Reader
	if interactive {
		reader = bufio.NewReader(os.Stdin)
	}
	storedAgent := getString(probe, "agent", "")
	agent := o.agent
	if agent == "" {
		agent = storedAgent
		if o.model == "" && interactive {
			chosen, err := promptWorkerChoice(reader, os.Stdout, workerChoices(probe), agent)
			if err != nil {
				fmt.Println(err)
				return 2
			}
			agent = chosen
		}
	}
	if isRemovedAPIWorker(agent) {
		fmt.Println(removedWorkerHint(agent))
		return 2
	}
	if !isKnownWorker(probe, agent) {
		fmt.Printf(tr("未知 Worker：%s。可用：%s，或先在 config 中自定义 agent_commands。\n"), agent, strings.Join(workerNames(), "/"))
		return 2
	}
	model := o.model
	if model != "" && !modelRe.MatchString(model) {
		fmt.Println(tr("模型名格式不合法：只能包含字母、数字、点、下划线、斜杠和连字符，且不能以符号开头。"))
		return 2
	}
	currentModel := ""
	if agent == storedAgent {
		currentModel = getString(probe, "default_model", "")
		if currentModel != "" && !modelRe.MatchString(currentModel) {
			currentModel = ""
		}
	}
	if model == "" && !interactive && currentModel == "" {
		fmt.Println(tr("非交互模式创建项目需要用 --model 指定默认模型；交互式运行时会列出可用模型供选择。"))
		return 2
	}
	if err := ensureWorkerReady(probe, agent, os.Stdout); err != nil {
		fmt.Println(err)
		return 1
	}
	if model == "" {
		if interactive {
			catalog := workerModelCatalog(probe, agent, currentModel)
			chosen, err := promptModelChoice(reader, os.Stdout, agent, catalog)
			if err != nil {
				fmt.Println(err)
				return 2
			}
			model = chosen
		} else {
			model = currentModel
		}
	}
	if model == "" || !modelRe.MatchString(model) {
		fmt.Println(tr("默认模型不能为空，且必须符合模型名格式。"))
		return 2
	}
	nonEmpty := false
	if entries, err := os.ReadDir(project); err == nil && len(entries) > 0 {
		nonEmpty = true
	}
	if err := os.MkdirAll(project, 0o755); err != nil {
		fmt.Println(err)
		return 1
	}
	if nonEmpty {
		fmt.Printf(tr("注意：目录已存在且非空，将导入现有项目，不覆盖已有文件：%s\n"), project)
	}
	dirs, err := ensureProjectDirs(project)
	if err != nil {
		fmt.Println(tr("无法准备项目状态目录："), err)
		return 1
	}
	replacements := map[string]string{"PROJECT_NAME": name, "AGENT": agent}
	copyTemplate("AGENTS.md", filepath.Join(project, "AGENTS.md"), replacements)
	copyTemplate("README.muserquest.md", filepath.Join(project, "docs", "muserquest", "README.md"), replacements)
	for _, report := range []string{"01-feasibility.md", "02-requirements.md", "03-ui-ux.md",
		"04-development-plan.md", "05-development-log.md", "06-review-log.md"} {
		copyTemplate(report, filepath.Join(project, "docs", "muserquest", report), replacements)
	}
	if err := ensureGitignore(project); err != nil {
		fmt.Println(tr("无法更新项目 .gitignore："), err)
		return 1
	}

	cfg := loadProjectConfigRaw(project)
	if !wasRegistered && getString(cfg, "worker_sandbox", "") == "" {
		// New projects use strict isolation by default. Existing projects
		// keep their stored/default mode until the user opts in.
		cfg["worker_sandbox"] = "required"
	}
	cfg["project_name"] = name
	cfg["agent"] = agent
	cfg["default_model"] = model
	cfg["base_branch"] = o.baseBranch
	_ = writeJSON(dirs.config, cfg)

	isRepo := fileExists(filepath.Join(project, ".git"))
	if !isRepo && !o.noGit {
		p := git(project, 60*time.Second, "init", "-b", o.baseBranch)
		if p.code != 0 { // older Git fallback
			git(project, 60*time.Second, "init")
		}
		isRepo = fileExists(filepath.Join(project, ".git"))
		if isRepo {
			fmt.Println(tr("已初始化本地 Git 仓库。"))
		} else {
			fmt.Println(tr("Git 初始化失败，请先运行 muserquest doctor。"))
		}
	}
	if isRepo {
		head := git(project, 60*time.Second, "rev-parse", "--verify", "HEAD")
		if head.code != 0 {
			if nonEmpty {
				// Never sweep a pre-existing directory into a commit: it may
				// contain secrets or large files the user has not reviewed.
				fmt.Println(tr("尚未创建初始提交：目录原有文件未被自动加入 Git。请先检查文件（尤其密钥），"))
				fmt.Println(tr("再手动 git add / git commit；Bridge 需要至少一个提交来创建 worktree。"))
			} else {
				git(project, 60*time.Second, "add", "--", "AGENTS.md", ".gitignore", "docs/muserquest")
				commit := git(project, 60*time.Second, "commit", "-m", "chore: initialize MuserQuest project")
				if commit.code == 0 {
					fmt.Println(tr("已创建初始提交（仅包含 MuserQuest 生成文件）。"))
				} else {
					fmt.Println(tr("尚未创建初始提交。请先配置 Git 用户名/邮箱，再提交；Bridge 需要至少一个提交来创建 worktree。"))
					fmt.Println(strings.TrimSpace(firstNonEmpty(commit.stderr, commit.stdout)))
				}
			}
		}
	}

	pmToken, pmGenerated, err := ensurePMAuthOnInit(project, !wasRegistered)
	if err != nil {
		fmt.Println(tr("PM 请求认证初始化失败："), err)
		return 1
	}
	registerProject(project)
	fmt.Println(tr("\n项目已导入 MuserQuest"))
	fmt.Printf(tr("本地目录：%s\n"), project)
	fmt.Printf(tr("执行 Agent：%s\n"), agent)
	fmt.Printf(tr("默认模型：%s\n"), model)
	fmt.Printf(tr("默认分支：%s\n"), o.baseBranch)
	fmt.Printf(tr("Worker 隔离：%s\n"), workerIsolationSummary(cfg))
	fmt.Println(tr("下一步：对 MuserQuest 说 /muserquest + 需求；或用 muserquest enqueue 添加任务。纯本地 JSON + Git。"))
	if pmGenerated {
		fmt.Println()
		printPMAuthToken(project, pmToken)
	}
	return 0
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---- tasks ----

var (
	taskIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	modelRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)
)

func normalizeTask(raw jsonMap, project string) (jsonMap, error) {
	cfg := loadProjectConfigRaw(project)
	task := jsonMap{}
	for k, v := range raw {
		task[k] = v
	}
	if _, ok := task["id"]; !ok {
		var rnd [3]byte
		_, _ = rand.Read(rnd[:])
		task["id"] = time.Now().Format("20060102150405") + "-" + hex.EncodeToString(rnd[:])
	}
	if _, ok := task["title"]; !ok {
		task["title"] = "Untitled task"
	}
	if _, ok := task["agent"]; !ok {
		task["agent"] = getString(cfg, "agent", "codex")
	}
	if _, ok := task["model"]; !ok {
		agentName, _ := task["agent"].(string)
		task["model"] = defaultModelFor(agentName)
		if agentName == getString(cfg, "agent", "") {
			if projectModel := getString(cfg, "default_model", ""); projectModel != "" {
				task["model"] = projectModel
			}
		}
	}
	if _, ok := task["effort"]; !ok {
		task["effort"] = "medium"
	}
	if _, ok := task["timeout_seconds"]; !ok {
		if n, ok := toInt(cfg["max_task_seconds"]); ok {
			task["timeout_seconds"] = n
		} else {
			task["timeout_seconds"] = 3600
		}
	}
	for _, field := range []string{"acceptance_commands", "allowed_paths", "forbidden"} {
		if _, ok := task[field]; !ok {
			task[field] = []any{}
		}
	}
	if _, ok := task["dry_run"]; !ok {
		task["dry_run"] = false
	}
	if prompt, _ := task["prompt"].(string); prompt == "" {
		return nil, errors.New(tr("任务缺少 prompt"))
	}
	agentName, _ := task["agent"].(string)
	if isRemovedAPIWorker(agentName) {
		return nil, errors.New(removedWorkerHint(agentName))
	}
	if !isKnownWorker(cfg, agentName) {
		return nil, fmt.Errorf(tr("未知 Worker：%s。可用：%s，或在 config 中自定义 agent_commands"),
			agentName, strings.Join(workerNames(), "/"))
	}
	// Task fields become filesystem paths, a Git branch and CLI arguments.
	// Reject anything that could escape .muserquest/ or be read as a flag.
	id, _ := task["id"].(string)
	if !taskIDRe.MatchString(id) || strings.Contains(id, "..") {
		return nil, errors.New(tr("任务 id 只能包含字母、数字、点、下划线和连字符，且不能包含 .."))
	}
	model, _ := task["model"].(string)
	if !modelRe.MatchString(model) {
		return nil, errors.New(tr("model 格式不合法"))
	}
	switch task["effort"] {
	case "low", "medium", "high", "xhigh", "max":
	default:
		return nil, errors.New(tr("effort 只能是 low/medium/high/xhigh/max"))
	}
	timeout, ok := toInt(task["timeout_seconds"])
	if !ok {
		return nil, errors.New(tr("timeout_seconds 必须是整数"))
	}
	if timeout < 1 || timeout > 86400 {
		return nil, errors.New(tr("timeout_seconds 必须在 1 到 86400 之间"))
	}
	task["timeout_seconds"] = timeout
	for _, field := range []string{"acceptance_commands", "allowed_paths", "forbidden"} {
		list, ok := toStringSlice(task[field])
		if !ok {
			return nil, fmt.Errorf(tr("%s 必须是字符串数组"), field)
		}
		task[field] = stringsToAny(list)
	}
	if _, ok := task["depends_on"]; !ok {
		task["depends_on"] = []any{}
	}
	deps, ok := toStringSlice(task["depends_on"])
	if !ok {
		return nil, errors.New(tr("depends_on 必须是字符串数组"))
	}
	seenDeps := map[string]bool{}
	var uniqueDeps []string
	for _, dep := range deps {
		if !taskIDRe.MatchString(dep) || strings.Contains(dep, "..") {
			return nil, errors.New(tr("depends_on 中的任务 id 格式不合法：") + dep)
		}
		if dep == id {
			return nil, errors.New(tr("任务不能依赖自己"))
		}
		if !seenDeps[dep] {
			seenDeps[dep] = true
			uniqueDeps = append(uniqueDeps, dep)
		}
	}
	task["depends_on"] = stringsToAny(orEmpty(uniqueDeps))
	if v, ok := task["rework_of"]; ok {
		if s, ok := v.(string); !ok || (s != "" && !taskIDRe.MatchString(s)) {
			return nil, errors.New(tr("rework_of 格式不合法"))
		}
	}
	if v, ok := task["rework_round"]; ok {
		n, ok := toInt(v)
		if !ok || n < 0 || n > maxReworkRounds {
			return nil, errors.New(tr("rework_round 不合法"))
		}
		task["rework_round"] = n
	}
	allowed, _ := toStringSlice(task["allowed_paths"])
	for _, entry := range allowed {
		parts := strings.Split(strings.ReplaceAll(entry, `\`, "/"), "/")
		bad := strings.HasPrefix(entry, "/") || strings.HasPrefix(entry, "~")
		for _, part := range parts {
			if part == ".." {
				bad = true
			}
		}
		if bad {
			return nil, errors.New(tr("allowed_paths 只能是项目内的相对路径"))
		}
	}
	// A legacy task (or one written by an older manager) may not carry
	// a callback token yet. Fresh CLI dispatches always get a new token
	// in cmdEnqueue; execution must preserve the token that was already
	// stored in the claimed task.
	if getString(task, "callback_token", "") == "" {
		task["callback_token"] = newCallbackToken()
	}
	return task, nil
}

type statusEntry struct {
	code, path string
}

func gitFailure(p cmdResult) string {
	detail := strings.TrimSpace(firstNonEmpty(p.stderr, p.stdout))
	if p.err != nil {
		if detail != "" && !strings.Contains(detail, p.err.Error()) {
			detail += "；"
		}
		if detail == "" || !strings.Contains(detail, p.err.Error()) {
			detail += p.err.Error()
		}
	}
	if detail == "" {
		detail = fmt.Sprintf(tr("退出码 %d"), p.code)
	}
	return detail
}

func changedEntries(worktree string) ([]statusEntry, error) {
	p := git(worktree, 60*time.Second, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if p.err != nil || p.code != 0 {
		return nil, fmt.Errorf(tr("无法读取 Git 状态：%s"), gitFailure(p))
	}
	var raw []string
	for _, e := range strings.Split(p.stdout, "\x00") {
		if e != "" {
			raw = append(raw, e)
		}
	}
	var entries []statusEntry
	for i := 0; i < len(raw); i++ {
		entry := raw[i]
		if len(entry) < 4 {
			return nil, fmt.Errorf(tr("Git 状态输出格式异常"))
		}
		entries = append(entries, statusEntry{entry[:2], entry[3:]})
		if strings.HasPrefix(strings.TrimSpace(entry[:2]), "R") || strings.HasPrefix(strings.TrimSpace(entry[:2]), "C") {
			i++ // rename/copy: next NUL field is the original path
			if i >= len(raw) {
				return nil, fmt.Errorf(tr("Git 状态输出格式异常：重命名记录缺少原路径"))
			}
			entries = append(entries, statusEntry{entry[:2], raw[i]})
		}
	}
	return entries, nil
}

func changedFiles(worktree string) ([]string, error) {
	entries, err := changedEntries(worktree)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		files = append(files, e.path)
	}
	return files, nil
}

// changedFilesFromBase lists every path that differs from the task's
// starting commit, including commits the Worker made itself. changedFiles
// above only sees uncommitted changes and is still used for the main
// workspace cleanliness check.
func changedFilesFromBase(worktree, base string) ([]string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return nil, errors.New(tr("缺少任务起始提交，无法计算改动"))
	}
	seen := map[string]bool{}
	// --no-renames reports both sides of a rename, so a move cannot hide
	// an out-of-scope source path.
	p := git(worktree, 60*time.Second, "diff", "--name-only", "-z", "--no-renames", base, "--")
	if p.err != nil || p.code != 0 {
		return nil, fmt.Errorf(tr("无法比较任务改动：%s"), gitFailure(p))
	}
	for _, path := range strings.Split(p.stdout, "\x00") {
		if path != "" {
			seen[path] = true
		}
	}
	entries, err := changedEntries(worktree)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.code == "??" {
			seen[e.path] = true
		}
	}
	out := make([]string, 0, len(seen))
	for path := range seen {
		out = append(out, path)
	}
	sort.Strings(out)
	return out, nil
}

func changedFilesBetween(project, base, branch string) ([]string, error) {
	base = strings.TrimSpace(base)
	branch = strings.TrimSpace(branch)
	if base == "" || branch == "" {
		return nil, errors.New(tr("缺少任务起点或目标分支，无法计算改动"))
	}
	p := git(project, 60*time.Second, "diff", "--name-only", "-z", "--no-renames", base, branch, "--")
	if p.err != nil || p.code != 0 {
		return nil, fmt.Errorf(tr("无法比较任务范围：%s"), gitFailure(p))
	}
	seen := map[string]bool{}
	for _, path := range strings.Split(p.stdout, "\x00") {
		if path != "" {
			seen[path] = true
		}
	}
	out := make([]string, 0, len(seen))
	for path := range seen {
		out = append(out, path)
	}
	sort.Strings(out)
	return out, nil
}

func scopeViolations(files, allowedPaths []string) []string {
	if len(allowedPaths) == 0 {
		return nil
	}
	var allowed []string
	for _, a := range allowedPaths {
		allowed = append(allowed, strings.Trim(strings.ReplaceAll(a, `\`, "/"), "/"))
	}
	var out []string
	for _, f := range files {
		ok := false
		for _, a := range allowed {
			if f == a || strings.HasPrefix(f, a+"/") {
				ok = true
				break
			}
		}
		if !ok {
			out = append(out, f)
		}
	}
	return out
}

// diffStat summarises tracked changes against HEAD plus untracked new files,
// which plain `git diff --stat` would silently omit.
func diffStat(worktree string) (string, error) {
	var lines []string
	p := git(worktree, 60*time.Second, "diff", "--stat", "HEAD")
	if p.err != nil || p.code != 0 {
		return "", fmt.Errorf(tr("无法生成改动摘要：%s"), gitFailure(p))
	}
	if strings.TrimSpace(p.stdout) != "" {
		lines = append(lines, strings.TrimSpace(p.stdout))
	}
	entries, err := changedEntries(worktree)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.code != "??" {
			continue
		}
		lines = append(lines, untrackedStatLine(worktree, e.path))
	}
	return strings.Join(lines, "\n"), nil
}

// diffStatFromBase summarises all changes since the task started, not
// just the worktree status. Untracked files are appended explicitly
// because git diff does not include them.
func diffStatFromBase(worktree, base string) (string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return "", errors.New(tr("缺少任务起始提交，无法生成改动摘要"))
	}
	var lines []string
	p := git(worktree, 60*time.Second, "diff", "--stat", base, "--")
	if p.err != nil || p.code != 0 {
		return "", fmt.Errorf(tr("无法生成改动摘要：%s"), gitFailure(p))
	}
	if strings.TrimSpace(p.stdout) != "" {
		lines = append(lines, strings.TrimSpace(p.stdout))
	}
	entries, err := changedEntries(worktree)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.code == "??" {
			lines = append(lines, untrackedStatLine(worktree, e.path))
		}
	}
	return strings.Join(lines, "\n"), nil
}

// fillResultChanges records the complete base..worktree change set and
// summary. It writes both fields only after both Git operations succeed,
// so a failed diff can never look like an empty change set.
func fillResultChanges(result *taskResult, worktree, base string) error {
	changed, err := changedFilesFromBase(worktree, base)
	if err != nil {
		return err
	}
	stat, err := diffStatFromBase(worktree, base)
	if err != nil {
		return err
	}
	result.ChangedFiles = orEmpty(changed)
	result.DiffStat = stat
	return nil
}

func untrackedStatLine(worktree, path string) string {
	data, err := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(path)))
	if err != nil {
		return fmt.Sprintf(" %s | new file", path)
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return fmt.Sprintf(" %s | Bin %d bytes (new file)", path, len(data))
	}
	n := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	plus := strings.Repeat("+", min(n, 40))
	return fmt.Sprintf(" %s | %d %s (new file)", path, n, plus)
}

type enqueueOptions struct {
	project, taskFile, title, prompt, agent, model, effort string
	accept                                                 []string
	depends                                                []string
	dryRun                                                 bool
}

func cmdEnqueue(o enqueueOptions) int {
	project := absPath(o.project)
	dirs, err := ensureProjectDirs(project)
	if err != nil {
		fmt.Println(tr("无法准备项目状态目录："), err)
		return 1
	}
	var raw jsonMap
	if o.taskFile != "" {
		parsed, ok := readJSON(expandPath(o.taskFile), nil).(jsonMap)
		if !ok {
			fmt.Println(tr("任务文件不是有效 JSON。"))
			return 2
		}
		raw = parsed
	} else {
		raw = jsonMap{
			"dry_run": o.dryRun, "acceptance_commands": stringsToAny(o.accept),
			"depends_on": stringsToAny(o.depends),
		}
		for k, v := range map[string]string{
			"title": o.title, "prompt": o.prompt, "agent": o.agent,
			"model": o.model, "effort": o.effort,
		} {
			if v != "" {
				raw[k] = v
			}
		}
	}
	task, err := normalizeTask(raw, project)
	if err != nil {
		fmt.Println(err)
		return 2
	}
	if deps, _ := toStringSlice(task["depends_on"]); len(deps) > 0 {
		if detectCycle(project, task["id"].(string), deps) {
			fmt.Println(tr("依赖关系存在循环，拒绝入队：") + strings.Join(deps, ", "))
			return 2
		}
		for _, dep := range deps {
			if taskStatusOf(project, dep) == "" {
				fmt.Printf(tr("提示：依赖任务 %s 尚不存在，将等待其出现并合并后才领取。\n"), dep)
			}
		}
	}
	task["created_at"] = now()
	// The one-time verification token is generated at dispatch and is
	// never exposed in the result JSON or task logs.
	task["callback_token"] = newCallbackToken()
	path := filepath.Join(dirs.queue, task["id"].(string)+".json")
	if err := writeJSON(path, task); err != nil {
		fmt.Println(err)
		return 1
	}
	registerProject(project)
	recordEvent(project, task["id"].(string), "", "queued", "enqueue")
	writePMStatus(project)
	fmt.Printf(tr("任务已入队：%s（%s / %s / %s）\n"), task["id"], task["agent"], task["model"], task["effort"])
	fmt.Println(path)
	return 0
}

func buildPrompt(task jsonMap) string {
	parts := []string{
		tr("你是 MuserQuest 的执行 Worker。只完成下面任务，不要扩大范围。"),
		tr("任务：") + getString(task, "title", ""),
		tr("要求：\n") + getString(task, "prompt", ""),
	}
	if allowed, _ := toStringSlice(task["allowed_paths"]); len(allowed) > 0 {
		parts = append(parts, tr("允许修改范围：\n- ")+strings.Join(allowed, "\n- "))
	}
	if forbidden, _ := toStringSlice(task["forbidden"]); len(forbidden) > 0 {
		parts = append(parts, tr("禁止事项：\n- ")+strings.Join(forbidden, "\n- "))
	}
	if acceptance, _ := toStringSlice(task["acceptance_commands"]); len(acceptance) > 0 {
		parts = append(parts, tr("验收命令（Bridge 会再次运行）：\n- ")+strings.Join(acceptance, "\n- "))
	}
	parts = append(parts, tr("完成后简要说明：改了什么、测试结果、未验证项和风险。不要自行 git commit，Bridge 会统一提交你的改动；不要改 main 分支，也不要提交密钥。"))
	return strings.Join(parts, "\n\n")
}

type acceptanceResult struct {
	Command    string `json:"command"`
	ExitCode   int    `json:"exit_code"`
	OutputTail string `json:"output_tail"`
}

type taskResult struct {
	ID              string             `json:"id"`
	Title           string             `json:"title"`
	Agent           string             `json:"agent"`
	Model           string             `json:"model"`
	Effort          string             `json:"effort"`
	Branch          string             `json:"branch"`
	BaseCommit      string             `json:"base_commit,omitempty"`
	Worktree        string             `json:"worktree"`
	StartedAt       string             `json:"started_at"`
	Status          string             `json:"status"`
	Acceptance      []acceptanceResult `json:"acceptance"`
	ChangedFiles    []string           `json:"changed_files"`
	DiffStat        string             `json:"diff_stat"`
	Log             string             `json:"log"`
	AgentExitCode   *int               `json:"agent_exit_code,omitempty"`
	AgentOutput     *string            `json:"agent_output,omitempty"`
	ScopeViolations *[]string          `json:"scope_violations,omitempty"`
	AllowedPaths    []string           `json:"allowed_paths,omitempty"`
	Forbidden       []string           `json:"forbidden,omitempty"`
	Error           string             `json:"error,omitempty"`
	FinishedAt      string             `json:"finished_at"`
	DurationSeconds int64              `json:"duration_seconds"`
	// Token usage parsed from worker output; nil = unknown, never guessed.
	TokenInput         *int     `json:"token_input,omitempty"`
	TokenOutput        *int     `json:"token_output,omitempty"`
	TokenTotal         *int     `json:"token_total,omitempty"`
	Prompt             string   `json:"prompt,omitempty"`
	AcceptanceCommands []string `json:"acceptance_commands,omitempty"`
	TimeoutSeconds     int      `json:"timeout_seconds,omitempty"`
	DependsOn          []string `json:"depends_on,omitempty"`
	ReworkOf           string   `json:"rework_of,omitempty"`
	ReworkRound        int      `json:"rework_round,omitempty"`
	Review             jsonMap  `json:"review,omitempty"`
	MergedCommit       string   `json:"merged_commit,omitempty"`
	MergedAt           string   `json:"merged_at,omitempty"`
}

func tail(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[len(r)-n:])
	}
	return s
}

func executeTask(project, claimed string) taskResult {
	dirs, stateErr := ensureProjectDirs(project)
	if stateErr != nil {
		id := strings.TrimSuffix(filepath.Base(claimed), ".json")
		if !validTaskID(id) {
			id = ""
		}
		return taskResult{
			ID: id, Status: "failed", StartedAt: now(), FinishedAt: now(),
			Acceptance: []acceptanceResult{}, ChangedFiles: []string{},
			Error: tr("拒绝在项目状态目录不安全时执行任务：") + stateErr.Error(),
		}
	}
	cfg := loadProjectConfigRaw(project)
	raw, _ := readJSON(claimed, jsonMap{}).(jsonMap)
	task, err := normalizeTask(raw, project)
	started := now()
	if err != nil {
		// Keep a structured failure result even for a malformed task file.
		id := strings.TrimSuffix(filepath.Base(claimed), ".json")
		result := taskResult{
			ID: id, Status: "failed", StartedAt: started, FinishedAt: now(),
			Acceptance: []acceptanceResult{}, ChangedFiles: []string{},
			Log: filepath.Join(dirs.logs, id+".log"), Error: err.Error(),
		}
		_ = writeStateFile(result.Log, []byte("ERROR: "+err.Error()), 0o644)
		_ = writeJSON(filepath.Join(dirs.results, id+".json"), result)
		recordEvent(project, id, "queued", "failed", err.Error())
		writeReviewPacket(project, raw, result)
		writePMStatus(project)
		_ = os.Remove(claimed)
		return result
	}
	branch := fmt.Sprintf("muserquest/%s-%s", task["id"], slugify(getString(task, "title", "task")))
	worktree := filepath.Join(dirs.worktrees, task["id"].(string))
	logPath := filepath.Join(dirs.logs, task["id"].(string)+".log")
	allowedPaths, _ := toStringSlice(task["allowed_paths"])
	result := taskResult{
		ID: task["id"].(string), Title: getString(task, "title", ""),
		Agent: task["agent"].(string), Model: task["model"].(string),
		Effort: task["effort"].(string), Branch: branch, Worktree: worktree,
		StartedAt: started, Status: "failed", Acceptance: []acceptanceResult{},
		ChangedFiles: []string{}, Log: logPath, AllowedPaths: orEmpty(allowedPaths),
		Prompt:   getString(task, "prompt", ""),
		ReworkOf: getString(task, "rework_of", ""),
	}
	if cmds, _ := toStringSlice(task["acceptance_commands"]); len(cmds) > 0 {
		result.AcceptanceCommands = cmds
	}
	if deps, _ := toStringSlice(task["depends_on"]); len(deps) > 0 {
		result.DependsOn = deps
	}
	if forbidden, _ := toStringSlice(task["forbidden"]); len(forbidden) > 0 {
		result.Forbidden = forbidden
	}
	result.ReworkRound, _ = toInt(task["rework_round"])
	result.TimeoutSeconds, _ = toInt(task["timeout_seconds"])
	logFile, logErr := openStateFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if logErr != nil {
		result.Error = tr("无法安全打开任务日志：") + logErr.Error()
		result.FinishedAt = now()
		_ = writeJSON(filepath.Join(dirs.results, result.ID+".json"), result)
		recordEvent(project, result.ID, "queued", "failed", result.Error)
		writeReviewPacket(project, task, result)
		writePMStatus(project)
		_ = os.Remove(claimed)
		return result
	}
	recordEvent(project, result.ID, "queued", "running", "claimed")
	writePMStatus(project)
	// Record the start time in the claimed file and stream the log to
	// disk live, so `monitor` can show elapsed time, the latest
	// log line, and stuck detection while the worker is still running.
	task["started_at"] = started
	task["bridge_pid"] = os.Getpid()
	_ = writeJSON(claimed, task)
	var logW io.Writer
	logW = logFile
	logLine := func(line string) {
		if logFile != nil {
			fmt.Fprintln(logFile, line)
		}
	}
	logLine(fmt.Sprintf("[%s] task %s %s", started, task["id"], task["title"]))
	timeoutSec, _ := toInt(task["timeout_seconds"])
	timeout := time.Duration(timeoutSec) * time.Second
	// Record the current worker/acceptance PID in the running file so
	// `cancel` can terminate exactly the process group we started.
	recordPID := func(pid int) {
		task["worker_pid"] = pid
		_ = writeJSON(claimed, task)
	}
	cancelled := func() bool { return isCancelRequested(project, task["id"].(string)) }

	runErr := func() error {
		if !fileExists(filepath.Join(project, ".git")) {
			return errors.New(tr("项目不是 Git 仓库，无法创建隔离 worktree"))
		}
		if fileExists(worktree) {
			return fmt.Errorf(tr("worktree 已存在：%s"), worktree)
		}
		base := getString(cfg, "base_branch", "main")
		p := git(project, 120*time.Second, "worktree", "add", "-b", branch, worktree, base)
		if p.code != 0 {
			return errors.New(tr("创建 worktree 失败：") + strings.TrimSpace(firstNonEmpty(p.stderr, p.stdout)))
		}
		baseCommit := strings.TrimSpace(git(worktree, 30*time.Second, "rev-parse", "HEAD").stdout)
		if baseCommit == "" {
			return errors.New(tr("无法确定任务起始提交"))
		}
		result.BaseCommit = baseCommit
		// Keep the starting commit in the running record for crash
		// recovery and crash-safe change reporting.
		task["base_commit"] = baseCommit
		_ = writeJSON(claimed, task)
		if cancelled() {
			return errCancelled
		}
		var sandbox *workerSandbox
		if dry, _ := task["dry_run"].(bool); dry {
			out := tr("dry_run: 未调用 Agent")
			result.AgentOutput = &out
			logLine("dry_run: skipped agent")
		} else {
			var err error
			sandbox, err = prepareWorkerSandbox(project, worktree, task["id"].(string), task["agent"].(string), cfg)
			if err != nil {
				return err
			}
			defer sandbox.cleanup()
			logLine("worker sandbox: " + sandbox.description())
			template, ok := agentCommand(cfg, task["agent"].(string))
			if !ok {
				return fmt.Errorf(tr("未找到 %s CLI，请先运行 muserquest setup / doctor"), task["agent"])
			}
			prompt := buildPrompt(task)
			cmd := make([]string, len(template))
			promptInArg := false
			for i, part := range template {
				if strings.Contains(part, "{prompt}") {
					promptInArg = true
				}
				part = strings.ReplaceAll(part, "{model}", task["model"].(string))
				part = strings.ReplaceAll(part, "{effort}", task["effort"].(string))
				part = strings.ReplaceAll(part, "{prompt}", prompt)
				cmd[i] = part
			}
			// CLI-only resolution. Argv execution keeps paths with spaces safe.
			exe, found := detectWorkerBinary(task["agent"].(string), cmd[0])
			if !found {
				return fmt.Errorf(tr("未找到 %s CLI，请先运行 muserquest setup / doctor"), task["agent"])
			}
			cmd[0] = exe
			logLine("worker binary: " + exe)
			launchExe, launchPrefix := sandbox.wrap(exe)
			if len(launchPrefix) > 0 && task["agent"] == "codex" {
				// Codex normally installs its own sandbox. Nested seatbelt
				// sandboxes fail inside the external MuserQuest sandbox, so
				// run Codex with its internal sandbox disabled and rely on
				// the outer write containment instead.
				cmd = codexExternalSandboxArgs(cmd)
				logLine("worker sandbox: codex internal sandbox disabled for external containment")
			}
			stdin := prompt
			if promptInArg {
				stdin = ""
			}
			// runExec is the standard, configured CLI path. It is also the
			// fallback when Codex's experimental app-server cannot start.
			runExec := func(execTimeout time.Duration) error {
				// Log the template, not the substituted prompt.
				logLine("command: " + strings.Join(template, " "))
				args := append(append([]string{}, launchPrefix...), cmd[1:]...)
				p := runCmdTeePID(execTimeout, worktree, stdin, logW, recordPID, launchExe, args...)
				code := p.code
				result.AgentExitCode = &code
				out := tail(p.stdout, 20000)
				result.AgentOutput = &out
				result.TokenInput, result.TokenOutput, result.TokenTotal = parseTokenUsage(p.stdout + "\n" + p.stderr)
				if cancelled() {
					return errCancelled
				}
				if p.err == context.DeadlineExceeded {
					return context.DeadlineExceeded
				}
				if p.code != 0 {
					return fmt.Errorf(tr("Agent 退出码 %d"), p.code)
				}
				return nil
			}
			if task["agent"] == "codex" && codexAppServerEnabled(cfg) {
				logLine("command: codex app-server --listen stdio:// (enhanced mode; exec is fallback)")
				workerStart := time.Now()
				as := runCodexAppServer(launchExe, launchPrefix, worktree, prompt,
					task["model"].(string), task["effort"].(string),
					timeout, logW, recordPID, cancelled)
				if cancelled() || as.cancelled {
					return errCancelled
				}
				if as.err == context.DeadlineExceeded {
					return context.DeadlineExceeded
				}
				if as.started {
					code := as.code
					result.AgentExitCode = &code
					out := tail(as.output, 20000)
					result.AgentOutput = &out
					result.TokenInput, result.TokenOutput, result.TokenTotal = as.tokenInput, as.tokenOutput, as.tokenTotal
					if result.TokenTotal == nil && result.TokenInput != nil && result.TokenOutput != nil {
						sum := *result.TokenInput + *result.TokenOutput
						result.TokenTotal = &sum
					}
					if as.diff != "" {
						logLine("[app-server] diff updated:\n" + tail(as.diff, 8000))
					}
					if as.code != 0 {
						return fmt.Errorf(tr("Agent 退出码 %d（app-server）"), as.code)
					}
				} else {
					reason := as.fallbackReason
					if reason == "" {
						reason = "unavailable"
					}
					logLine("codex app-server unavailable, falling back to exec: " + reason)
					remaining := timeout - time.Since(workerStart)
					if remaining <= 0 {
						return context.DeadlineExceeded
					}
					if err := runExec(remaining); err != nil {
						return err
					}
				}
			} else if task["agent"] == "opencode" && opencodeACPEnabled(cfg) {
				logLine("command: opencode acp (enhanced mode; exec is fallback)")
				workerStart := time.Now()
				acp := runOpenCodeACP(launchExe, launchPrefix, worktree, prompt,
					task["model"].(string), timeout, logW, recordPID, cancelled)
				if cancelled() || acp.cancelled {
					return errCancelled
				}
				if acp.err == context.DeadlineExceeded {
					return context.DeadlineExceeded
				}
				if acp.started {
					code := acp.code
					result.AgentExitCode = &code
					out := tail(acp.output, 20000)
					result.AgentOutput = &out
					result.TokenInput, result.TokenOutput, result.TokenTotal = acp.tokenInput, acp.tokenOutput, acp.tokenTotal
					if result.TokenTotal == nil && result.TokenInput != nil && result.TokenOutput != nil {
						sum := *result.TokenInput + *result.TokenOutput
						result.TokenTotal = &sum
					}
					if acp.code != 0 {
						msg := acp.failure
						if msg == "" {
							msg = fmt.Sprintf(tr("退出码 %d"), acp.code)
						}
						return fmt.Errorf(tr("Agent 失败（opencode acp）：%s"), msg)
					}
				} else {
					reason := acp.fallbackReason
					if reason == "" {
						reason = "unavailable"
					}
					logLine("opencode acp unavailable, falling back to exec: " + reason)
					remaining := timeout - time.Since(workerStart)
					if remaining <= 0 {
						return context.DeadlineExceeded
					}
					if err := runExec(remaining); err != nil {
						return err
					}
				}
			} else if err := runExec(timeout); err != nil {
				return err
			}
		}
		allowed, _ := toStringSlice(task["allowed_paths"])
		changed, changeErr := changedFilesFromBase(worktree, result.BaseCommit)
		if changeErr != nil {
			result.Status = "failed"
			logLine(tr("ERROR: 无法安全计算任务改动：") + changeErr.Error())
			return fmt.Errorf(tr("无法安全计算任务改动：%w"), changeErr)
		}
		violations := scopeViolations(changed, allowed)
		if violations == nil {
			violations = []string{}
		}
		result.ScopeViolations = &violations
		if len(violations) > 0 {
			result.ChangedFiles = orEmpty(changed)
			stat, statErr := diffStatFromBase(worktree, result.BaseCommit)
			if statErr != nil {
				result.Status = "failed"
				logLine(tr("ERROR: 无法安全生成改动摘要：") + statErr.Error())
				return fmt.Errorf(tr("无法安全生成改动摘要：%w"), statErr)
			}
			result.DiffStat = stat
			result.Status = "scope_violation"
			result.Error = tr("改动超出 allowed_paths：") + strings.Join(violations, ", ")
			logLine("ERROR: " + result.Error)
			return errScopeViolation
		}
		allOK := true
		acceptance, _ := toStringSlice(task["acceptance_commands"])
		for _, command := range acceptance {
			if cancelled() {
				return errCancelled
			}
			logLine("$ " + command)
			p := runShellTeePIDWithSandbox(timeout, worktree, command, logW, recordPID, sandbox)
			if p.code != 0 {
				allOK = false
			}
			result.Acceptance = append(result.Acceptance, acceptanceResult{
				Command: command, ExitCode: p.code,
				OutputTail: tail(p.stdout+p.stderr, 8000),
			})
			if p.err == context.DeadlineExceeded {
				return context.DeadlineExceeded
			}
		}
		changed, changeErr = changedFilesFromBase(worktree, result.BaseCommit)
		if changeErr != nil {
			result.Status = "failed"
			logLine(tr("ERROR: 无法安全计算任务改动：") + changeErr.Error())
			return fmt.Errorf(tr("无法安全计算任务改动：%w"), changeErr)
		}
		result.ChangedFiles = orEmpty(changed)
		stat, statErr := diffStatFromBase(worktree, result.BaseCommit)
		if statErr != nil {
			result.Status = "failed"
			logLine(tr("ERROR: 无法安全生成改动摘要：") + statErr.Error())
			return fmt.Errorf(tr("无法安全生成改动摘要：%w"), statErr)
		}
		result.DiffStat = stat
		if allOK {
			result.Status = "needs_review"
		} else {
			result.Status = "acceptance_failed"
		}
		return nil
	}()

	switch {
	case errors.Is(runErr, errCancelled) || cancelled():
		// Cancel wins over any other outcome; worktree and log are kept
		// for review, and merge refuses cancelled tasks.
		result.Status = "cancelled"
		result.Error = tr("已取消")
		if isRealDir(worktree) {
			if changeErr := fillResultChanges(&result, worktree, result.BaseCommit); changeErr != nil {
				result.Error += tr("；无法安全计算任务改动：") + changeErr.Error()
			}
		}
		logLine("CANCELLED")
	case runErr == nil || errors.Is(runErr, errScopeViolation):
		// status/error already recorded; worktree kept for review
	case errors.Is(runErr, context.DeadlineExceeded):
		result.Error = tr("任务超时")
		logLine("ERROR: timeout")
	default:
		result.Error = runErr.Error()
		logLine("ERROR: " + runErr.Error())
	}
	if isRealDir(worktree) {
		if changeErr := fillResultChanges(&result, worktree, result.BaseCommit); changeErr != nil {
			if result.Status == "needs_review" {
				result.Status = "failed"
				result.Error = tr("无法安全计算任务改动：") + changeErr.Error()
			} else if result.Error == "" {
				result.Error = tr("无法安全计算任务改动：") + changeErr.Error()
			} else if !strings.Contains(result.Error, tr("无法安全计算任务改动")) {
				result.Error += tr("；无法安全计算任务改动：") + changeErr.Error()
			}
		}
	}
	result.FinishedAt = now()
	if startT, ok := parseTimeValue(result.StartedAt); ok {
		if finishT, ok := parseTimeValue(result.FinishedAt); ok {
			result.DurationSeconds = int64(finishT.Sub(startT).Seconds())
		}
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	_ = writeJSON(filepath.Join(dirs.results, task["id"].(string)+".json"), result)
	recordEvent(project, result.ID, "running", result.Status, result.Error)
	writeReviewPacket(project, task, result)
	writePMStatus(project)
	// The result is already durable before best-effort mail delivery, so
	// a mail/SMTP failure can never change the task outcome.
	notifyCallback(project, task, result)
	_ = os.Remove(cancelFlagPath(project, task["id"].(string)))
	_ = os.Remove(claimed)
	return result
}

var errScopeViolation = errors.New("scope violation")
var errCancelled = errors.New("cancelled")

func orEmpty(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func claimNext(project string) string {
	dirs, err := ensureProjectDirs(project)
	if err != nil {
		fmt.Fprintf(os.Stderr, tr("无法检查项目状态目录 %s：%v\n"), project, err)
		return ""
	}
	queued, _ := filepath.Glob(filepath.Join(dirs.queue, "*.json"))
	sort.Strings(queued)
	for _, q := range queued {
		if isGitTracked(project, filepath.Join(".muserquest", "queue", filepath.Base(q))) {
			if dest, err := quarantineTrackedStateFile(project, q, "queue"); err == nil {
				fmt.Fprintln(os.Stderr, stateQuarantineNotice(tr("队列任务"), dest))
			} else {
				fmt.Fprintf(os.Stderr, tr("拒绝执行仓库跟踪的队列任务 %s（隔离失败：%v）\n"), q, err)
			}
			continue
		}
		task, _ := readJSON(q, jsonMap{}).(jsonMap)
		state := dependencyState(project, task)
		wasBlocked := getString(task, "status", "") == "blocked"
		if wasBlocked {
			// A blocked task is re-evaluated on every claim attempt: its
			// dependency may have gained a rework task or merged since.
			if strings.HasPrefix(state, "blocked:") {
				continue
			}
			id := getString(task, "id", "")
			delete(task, "status")
			delete(task, "blocked_reason")
			if err := writeJSON(q, task); err != nil {
				continue
			}
			recordEvent(project, id, "blocked", "queued", "dependency active or merged")
			writePMStatus(project)
		} else {
			switch {
			case state == "ready":
			case strings.HasPrefix(state, "blocked:"):
				markBlocked(project, q, task, strings.TrimPrefix(state, "blocked:"))
				continue
			default:
				continue
			}
		}
		if state != "ready" {
			continue
		}
		claimed := filepath.Join(dirs.running, filepath.Base(q))
		// Hard link is atomic and never overwrites a running task.
		if err := os.Link(q, claimed); err != nil {
			continue
		}
		task["bridge_pid"] = os.Getpid()
		_ = writeJSON(claimed, task)
		_ = os.Remove(q)
		return claimed
	}
	return ""
}

func cmdRunOnce(project string) int {
	project = absPath(project)
	if _, err := ensureProjectDirs(project); err != nil {
		fmt.Fprintln(os.Stderr, tr("无法准备项目状态目录："), err)
		return 1
	}
	recoverInterruptedTasks(project)
	pmProcessed := processPMRequests(project)
	claimed := claimNext(project)
	if claimed == "" {
		if queued := sortedQueueTasks(project); len(queued) > 0 {
			fmt.Printf(tr("队列中有 %d 个任务，但均在等待依赖合并或已被 blocked，未领取。\n"), len(queued))
			for _, task := range queued {
				fmt.Printf(tr("  - %s %s（依赖：%s，状态：%s）\n"), getString(task, "id", ""),
					getString(task, "title", ""), dependencyState(project, task),
					firstNonEmpty(getString(task, "status", ""), "queued"))
			}
			return 0
		}
		if pmProcessed > 0 {
			fmt.Printf(tr("已处理 %d 个 PM 请求；队列中没有可执行任务。\n"), pmProcessed)
			return 0
		}
		fmt.Println(tr("队列为空。"))
		return 0
	}
	result := executeTask(project, claimed)
	data, _ := marshalJSON(result)
	fmt.Print(string(data))
	if result.Status == "needs_review" {
		return 0
	}
	return 1
}

func cmdDaemon() int {
	cfg := loadGlobalConfig()
	maxWorkers, ok := toInt(cfg["max_workers"])
	if !ok || maxWorkers < 1 {
		maxWorkers = 1
	}
	poll := 3.0
	switch v := cfg["poll_seconds"].(type) {
	case float64:
		if v > 0 {
			poll = v
		}
	case int:
		if v > 0 {
			poll = float64(v)
		}
	}
	fmt.Printf(tr("MuserQuest Bridge 已启动；最大并行 %v；Ctrl+C 停止。\n"), cfg["max_workers"])
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	ticker := time.NewTicker(time.Duration(poll * float64(time.Second)))
	defer ticker.Stop()
	for {
		for _, raw := range loadProjects() {
			project := expandPath(raw)
			if !fileExists(project) {
				continue
			}
			if _, err := ensureProjectDirs(project); err != nil {
				fmt.Fprintf(os.Stderr, tr("[%s] 跳过状态目录不安全的项目 %s：%v\n"), now(), project, err)
				continue
			}
			recoverInterruptedTasks(project)
			if n := processPMRequests(project); n > 0 {
				fmt.Printf("[%s] processed %d PM request(s) for %s\n", now(), n, project)
			}
			// Only claim a task when a worker slot is actually free, so
			// queued work stays queued instead of piling up in goroutines.
			for {
				select {
				case sem <- struct{}{}:
				default:
					goto nextProject
				}
				claimed := claimNext(project)
				if claimed == "" {
					<-sem
					goto nextProject
				}
				wg.Add(1)
				go func(project, claimed string) {
					defer wg.Done()
					defer func() { <-sem }()
					result := executeTask(project, claimed)
					fmt.Printf("[%s] %s -> %s\n", now(), result.ID, result.Status)
				}(project, claimed)
			}
		nextProject:
		}
		select {
		case <-stop:
			fmt.Println(tr("Bridge 已停止。"))
			return 0
		case <-ticker.C:
		}
	}
}

// ---- cancel / merge / cost ----

func validTaskID(id string) bool {
	return taskIDRe.MatchString(id) && !strings.Contains(id, "..")
}

func cancelFlagPath(project, id string) string {
	return filepath.Join(dirsFor(project).running, id+".cancel")
}

func isCancelRequested(project, id string) bool {
	return fileExists(cancelFlagPath(project, id))
}

func loadResultMap(project, id string) (jsonMap, bool) {
	data, ok := readJSON(filepath.Join(dirsFor(project).results, id+".json"), nil).(jsonMap)
	return data, ok
}

// taskBaseCommit returns the commit the task worktree started from. New
// results record it explicitly; older results fall back to the merge-base
// between the configured base branch and the task branch.
func taskBaseCommit(project, baseBranch, branch string, data jsonMap) string {
	if data != nil {
		if s := getString(data, "base_commit", ""); s != "" {
			return s
		}
	}
	branch = strings.TrimSpace(branch)
	baseBranch = strings.TrimSpace(baseBranch)
	if branch == "" || baseBranch == "" {
		return ""
	}
	p := git(project, 30*time.Second, "merge-base", baseBranch, branch)
	if p.code == 0 {
		return strings.TrimSpace(p.stdout)
	}
	return ""
}

// cancelledResult builds the structured result for a task cancelled
// before executeTask could write one itself (queued, or worker gone).
func cancelledResult(project string, task jsonMap, note string) taskResult {
	dirs := dirsFor(project)
	id := getString(task, "id", "")
	branch := getString(task, "branch", "")
	if branch == "" {
		branch = fmt.Sprintf("muserquest/%s-%s", id, slugify(getString(task, "title", "task")))
	}
	baseBranch := getString(loadProjectConfigRaw(project), "base_branch", "main")
	allowed, _ := toStringSlice(task["allowed_paths"])
	forbidden, _ := toStringSlice(task["forbidden"])
	acceptance, _ := toStringSlice(task["acceptance_commands"])
	deps, _ := toStringSlice(task["depends_on"])
	result := taskResult{
		ID: id, Title: getString(task, "title", "Untitled task"),
		Agent: getString(task, "agent", ""), Model: getString(task, "model", ""),
		Effort: getString(task, "effort", ""), Branch: branch,
		BaseCommit: taskBaseCommit(project, baseBranch, branch, task),
		Worktree:   filepath.Join(dirs.worktrees, id),
		StartedAt:  getString(task, "started_at", ""), Status: "cancelled",
		Acceptance: []acceptanceResult{}, ChangedFiles: []string{},
		Log: filepath.Join(dirs.logs, id+".log"), AllowedPaths: orEmpty(allowed),
		Forbidden: orEmpty(forbidden), Prompt: getString(task, "prompt", ""),
		AcceptanceCommands: acceptance, DependsOn: deps,
		ReworkOf: getString(task, "rework_of", ""),
		Error:    tr("已取消") + note, FinishedAt: now(),
	}
	result.ReworkRound, _ = toInt(task["rework_round"])
	result.TimeoutSeconds, _ = toInt(task["timeout_seconds"])
	if isRealDir(result.Worktree) {
		if changeErr := fillResultChanges(&result, result.Worktree, result.BaseCommit); changeErr != nil {
			result.Error += tr("；无法安全计算任务改动：") + changeErr.Error()
		}
	}
	if startT, ok := parseTimeValue(result.StartedAt); ok {
		if finishT, ok := parseTimeValue(result.FinishedAt); ok {
			result.DurationSeconds = int64(finishT.Sub(startT).Seconds())
		}
	}
	if !fileExists(result.Log) {
		_ = writeStateFile(result.Log, []byte("CANCELLED"+note+"\n"), 0o644)
	}
	return result
}

type cancelOutcome struct {
	TaskID           string `json:"task_id"`
	Status           string `json:"status"`
	FromStatus       string `json:"from_status,omitempty"`
	AlreadyCancelled bool   `json:"already_cancelled,omitempty"`
}

// cancelTask performs cancellation without printing so the CLI and PM
// Coordinator can share the same state transition. It keeps worktrees and
// logs for inspection and returns a structured outcome on success.
func cancelTask(project, id string) (cancelOutcome, error) {
	var outcome cancelOutcome
	project = absPath(project)
	dirs, err := ensureProjectDirs(project)
	if err != nil {
		return outcome, fmt.Errorf(tr("项目状态目录不安全，拒绝取消：%w"), err)
	}
	if data, ok := loadResultMap(project, id); ok {
		if getString(data, "status", "") == "cancelled" {
			return cancelOutcome{TaskID: id, Status: "cancelled", AlreadyCancelled: true}, nil
		}
		return outcome, fmt.Errorf(tr("任务 %s 已完成（状态 %s），不能取消"),
			id, getString(data, "status", "?"))
	}
	queuePath := filepath.Join(dirs.queue, id+".json")
	runningPath := filepath.Join(dirs.running, id+".json")
	// Queued: rename out of the queue atomically. claimNext hard-links
	// from the queue path, so after the rename it can no longer claim
	// this task; if it linked first, the running file already exists
	// and we fall through to the running path below.
	if fileExists(queuePath) {
		tmp := filepath.Join(dirs.queue, ".cancel-"+id+".json")
		if err := os.Rename(queuePath, tmp); err == nil {
			if !fileExists(runningPath) {
				task, _ := readJSON(tmp, jsonMap{}).(jsonMap)
				if getString(task, "id", "") == "" {
					task["id"] = id
				}
				result := cancelledResult(project, task, tr("（排队中）"))
				_ = writeJSON(filepath.Join(dirs.results, id+".json"), result)
				from := "queued"
				if getString(task, "status", "") == "blocked" {
					from = "blocked"
				}
				recordEvent(project, id, from, "cancelled", "cancel")
				writeReviewPacket(project, task, result)
				writePMStatus(project)
				notifyCallback(project, task, result)
				_ = os.Remove(tmp)
				return cancelOutcome{TaskID: id, Status: "cancelled", FromStatus: from}, nil
			}
			_ = os.Remove(tmp) // claimed concurrently; running copy wins
		}
	}
	if !fileExists(runningPath) {
		return outcome, fmt.Errorf(tr("任务 %s 不存在（不在队列、运行中或结果中）"), id)
	}
	// Running: set the cancel flag first (executeTask checks it and
	// forces status=cancelled), then re-check state before killing so
	// we never signal a PID whose task already finished.
	flag := cancelFlagPath(project, id)
	if f, err := os.OpenFile(flag, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil {
		_ = f.Close()
	}
	if data, ok := loadResultMap(project, id); ok && getString(data, "status", "") != "cancelled" {
		_ = os.Remove(flag)
		return outcome, fmt.Errorf(tr("任务 %s 已完成（状态 %s），不能取消"),
			id, getString(data, "status", "?"))
	}
	task, _ := readJSON(runningPath, jsonMap{}).(jsonMap)
	pid, hasPID := toInt(task["worker_pid"])
	kill := func(force bool) {
		if hasPID && pid > 1 && pid != os.Getpid() {
			_ = killProcessGroup(pid, force)
		}
	}
	kill(false)
	// Wait for executeTask to write the cancelled result; escalate to a
	// forced kill after 5s. If nothing writes a result (bridge died),
	// write the cancelled result ourselves — the flag makes any late
	// executeTask write cancelled too, never needs_review.
	deadline := time.Now().Add(20 * time.Second)
	forced := false
	for time.Now().Before(deadline) {
		if data, ok := loadResultMap(project, id); ok {
			if getString(data, "status", "") == "cancelled" {
				return cancelOutcome{TaskID: id, Status: "cancelled", FromStatus: "running"}, nil
			}
			return outcome, fmt.Errorf(tr("任务 %s 已完成（状态 %s），不能取消"),
				id, getString(data, "status", "?"))
		}
		if !forced && time.Until(deadline) < 15*time.Second {
			kill(true)
			forced = true
		}
		time.Sleep(200 * time.Millisecond)
	}
	if getString(task, "id", "") == "" {
		task["id"] = id
	}
	result := cancelledResult(project, task, tr("（运行中终止）"))
	_ = writeJSON(filepath.Join(dirs.results, id+".json"), result)
	recordEvent(project, id, "running", "cancelled", "cancel")
	writeReviewPacket(project, task, result)
	writePMStatus(project)
	notifyCallback(project, task, result)
	_ = os.Remove(runningPath)
	return cancelOutcome{TaskID: id, Status: "cancelled", FromStatus: "running"}, nil
}

func cmdCancel(project, id string) int {
	if !validTaskID(id) {
		fmt.Println(tr("任务 id 格式不合法。"))
		return 2
	}
	outcome, err := cancelTask(project, id)
	if err != nil {
		fmt.Println(err)
		return 1
	}
	switch {
	case outcome.AlreadyCancelled:
		fmt.Printf(tr("任务 %s 已经是 cancelled 状态。\n"), id)
	case outcome.FromStatus == "running":
		fmt.Printf(tr("任务 %s 已取消（运行中已终止，worktree 与日志保留供审查）。\n"), id)
	default:
		fmt.Printf(tr("任务 %s 已取消（排队中，未执行）。\n"), id)
	}
	return 0
}

func gitIdentityArgs(project string) []string {
	if p := git(project, 30*time.Second, "config", "user.email"); strings.TrimSpace(p.stdout) == "" {
		return []string{"-c", "user.name=MuserQuest", "-c", "user.email=muserquest@localhost"}
	}
	return nil
}

type mergeOutcome struct {
	TaskID       string `json:"task_id"`
	BaseBranch   string `json:"base_branch"`
	MergedCommit string `json:"merged_commit"`
	Cleanup      bool   `json:"cleanup"`
	Status       string `json:"status"`
}

// mergeTask performs the deterministic merge after a recorded review
// approval and a matching code fingerprint. It never prints; CLI and PM
// Coordinator callers share the result/error.
func mergeTask(project, id string, cleanup bool) (mergeOutcome, error) {
	var outcome mergeOutcome
	project = absPath(project)
	if !validTaskID(id) {
		return outcome, fmt.Errorf(tr("任务 id 格式不合法"))
	}
	dirs, err := ensureProjectDirs(project)
	if err != nil {
		return outcome, fmt.Errorf(tr("项目状态目录不安全，拒绝合并：%w"), err)
	}
	data, ok := loadResultMap(project, id)
	if !ok {
		return outcome, fmt.Errorf(tr("任务 %s 没有结果记录，不能合并"), id)
	}
	status := getString(data, "status", "")
	switch status {
	case "approved":
	case "needs_review":
		return outcome, fmt.Errorf(tr("任务 %s 尚未审查，请先运行 muserquest review %s %s --approve 后再合并"), id, project, id)
	case "merged":
		return outcome, fmt.Errorf(tr("任务 %s 已合并（提交 %s），不能重复合并"), id, getString(data, "merged_commit", "?"))
	default:
		return outcome, fmt.Errorf(tr("任务 %s 状态为 %s，只有 approved 且验收通过的任务可合并"), id, status)
	}
	review, _ := data["review"].(jsonMap)
	if review == nil || getString(review, "decision", "") != "approved" {
		return outcome, fmt.Errorf(tr("任务 %s 没有有效的审查通过记录，拒绝合并"), id)
	}
	currentFingerprint, fpErr := codeFingerprint(project, data)
	if fpErr != nil {
		return outcome, fmt.Errorf(tr("无法安全校验代码指纹，拒绝合并：%w"), fpErr)
	}
	if getString(review, "fingerprint", "") != currentFingerprint {
		return outcome, fmt.Errorf(tr("任务 %s 代码在审查后已变更，审批失效，请重新 review 后再合并"), id)
	}
	if acceptanceSummary(data) == tr("验收：未通过") {
		return outcome, fmt.Errorf(tr("任务 %s 验收未通过，拒绝合并"), id)
	}
	if violations, _ := toStringSlice(data["scope_violations"]); len(violations) > 0 {
		return outcome, fmt.Errorf(tr("任务 %s 存在范围违规（%s），拒绝合并"), id, strings.Join(violations, ", "))
	}
	branch := getString(data, "branch", "")
	if !strings.HasPrefix(branch, "muserquest/"+id+"-") {
		return outcome, fmt.Errorf(tr("任务 %s 的分支记录不合法：%s"), id, branch)
	}
	if p := git(project, 30*time.Second, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); p.code != 0 {
		return outcome, fmt.Errorf(tr("任务分支 %s 不存在，不能合并"), branch)
	}
	cfg := loadProjectConfigRaw(project)
	base := getString(cfg, "base_branch", "main")
	if p := git(project, 30*time.Second, "symbolic-ref", "--short", "HEAD"); strings.TrimSpace(p.stdout) != base {
		return outcome, fmt.Errorf(tr("主工作区当前分支是 %s，不是默认分支 %s，请先切回再合并"),
			strings.TrimSpace(p.stdout), base)
	}
	// Main workspace must be clean (MuserQuest state dir excluded).
	mainEntries, statusErr := changedEntries(project)
	if statusErr != nil {
		return outcome, fmt.Errorf(tr("无法检查主工作区状态，拒绝合并：%w"), statusErr)
	}
	for _, e := range mainEntries {
		if !strings.HasPrefix(e.path, ".muserquest/") {
			return outcome, fmt.Errorf(tr("主工作区有未提交改动（%s），请先提交或暂存再合并"), e.path)
		}
	}
	taskBase := taskBaseCommit(project, base, branch, data)
	if taskBase == "" {
		return outcome, fmt.Errorf(tr("任务 %s 无法确定起始提交，拒绝合并"), id)
	}
	// A Worker may commit its own work. Compare the whole task (committed
	// and uncommitted changes) with the starting commit before committing
	// the remaining worktree changes or performing the merge.
	worktree := filepath.Join(dirs.worktrees, id)
	if isRealDir(worktree) {
		if p := git(worktree, 30*time.Second, "symbolic-ref", "--short", "HEAD"); strings.TrimSpace(p.stdout) != branch {
			return outcome, fmt.Errorf(tr("worktree 分支与任务分支不一致（%s），拒绝合并"), strings.TrimSpace(p.stdout))
		}
		changed, changeErr := changedFilesFromBase(worktree, taskBase)
		if changeErr != nil {
			return outcome, fmt.Errorf(tr("无法安全计算任务改动，拒绝合并：%w"), changeErr)
		}
		if allowed, _ := toStringSlice(data["allowed_paths"]); len(allowed) > 0 {
			if violations := scopeViolations(changed, allowed); len(violations) > 0 {
				return outcome, fmt.Errorf(tr("任务 %s 当前改动超出 allowed_paths（%s），拒绝合并"), id, strings.Join(violations, ", "))
			}
		}
		pending, pendingErr := changedFiles(worktree)
		if pendingErr != nil {
			return outcome, fmt.Errorf(tr("无法安全检查待提交改动，拒绝合并：%w"), pendingErr)
		}
		if len(pending) > 0 {
			args := append([]string{"add", "-A", "--"}, pending...)
			if p := git(worktree, 60*time.Second, args...); p.code != 0 {
				return outcome, fmt.Errorf(tr("暂存任务改动失败：%s"), strings.TrimSpace(firstNonEmpty(p.stderr, p.stdout)))
			}
			msg := fmt.Sprintf("MuserQuest task %s: %s", id, getString(data, "title", ""))
			commitArgs := append(gitIdentityArgs(project), "commit", "-m", msg)
			if p := git(worktree, 60*time.Second, commitArgs...); p.code != 0 {
				return outcome, fmt.Errorf(tr("提交任务改动失败：%s"), strings.TrimSpace(firstNonEmpty(p.stderr, p.stdout)))
			}
		}
	}
	// Re-check the complete base..branch range even when the worktree is
	// missing. This catches committed out-of-scope files at merge time.
	scopeFiles, scopeErr := changedFilesBetween(project, taskBase, branch)
	if scopeErr != nil {
		return outcome, fmt.Errorf(tr("无法安全复核已提交改动，拒绝合并：%w"), scopeErr)
	}
	if allowed, _ := toStringSlice(data["allowed_paths"]); len(allowed) > 0 {
		if violations := scopeViolations(scopeFiles, allowed); len(violations) > 0 {
			return outcome, fmt.Errorf(tr("任务 %s 的已提交改动超出 allowed_paths（%s），拒绝合并"), id, strings.Join(violations, ", "))
		}
	}
	if p := git(project, 30*time.Second, "rev-list", "--count", base+".."+branch); p.err != nil || p.code != 0 {
		return outcome, fmt.Errorf(tr("无法检查任务 %s 的分支提交，拒绝合并：%s"), id, gitFailure(p))
	} else if strings.TrimSpace(p.stdout) == "0" {
		return outcome, fmt.Errorf(tr("任务 %s 的分支没有可合并的提交"), id)
	}
	// Trial merge in a throwaway worktree: conflicts abort cleanly and
	// never leave the main workspace half-merged.
	checkWT := filepath.Join(dirs.worktrees, "merge-check-"+id)
	if fileExists(checkWT) {
		_ = git(project, 60*time.Second, "worktree", "remove", "--force", checkWT)
		_ = git(project, 60*time.Second, "worktree", "prune")
	}
	removeCheck := func() {
		_ = git(project, 60*time.Second, "worktree", "remove", "--force", checkWT)
		_ = git(project, 60*time.Second, "worktree", "prune")
	}
	if p := git(project, 120*time.Second, "worktree", "add", "--detach", checkWT, base); p.code != 0 {
		return outcome, fmt.Errorf(tr("创建试合并 worktree 失败：%s"), strings.TrimSpace(firstNonEmpty(p.stderr, p.stdout)))
	}
	trial := git(checkWT, 120*time.Second, "merge", "--no-commit", "--no-ff", branch)
	if trial.code != 0 {
		conflicts := git(checkWT, 30*time.Second, "diff", "--name-only", "--diff-filter=U")
		_ = git(checkWT, 30*time.Second, "merge", "--abort")
		removeCheck()
		files := strings.Fields(conflicts.stdout)
		if len(files) > 0 {
			return outcome, fmt.Errorf(tr("任务 %s 与 %s 有合并冲突（%s），已中止，未改动主工作区"),
				id, base, strings.Join(files, ", "))
		}
		return outcome, fmt.Errorf(tr("任务 %s 试合并失败，已中止：%s"), id,
			strings.TrimSpace(firstNonEmpty(trial.stderr, trial.stdout)))
	}
	_ = git(checkWT, 30*time.Second, "merge", "--abort")
	removeCheck()
	mergeMsg := fmt.Sprintf("Merge MuserQuest task %s: %s", id, getString(data, "title", ""))
	mergeArgs := append(gitIdentityArgs(project), "merge", "--no-ff", "-m", mergeMsg, branch)
	if p := git(project, 120*time.Second, mergeArgs...); p.code != 0 {
		_ = git(project, 30*time.Second, "merge", "--abort")
		return outcome, fmt.Errorf(tr("合并失败，已中止并恢复：%s"), strings.TrimSpace(firstNonEmpty(p.stderr, p.stdout)))
	}
	commitCmd := git(project, 30*time.Second, "rev-parse", "HEAD")
	if commitCmd.err != nil || commitCmd.code != 0 {
		return outcome, fmt.Errorf(tr("合并后无法读取提交：%s"), gitFailure(commitCmd))
	}
	commit := strings.TrimSpace(commitCmd.stdout)
	if commit == "" {
		return outcome, fmt.Errorf(tr("合并后提交为空，拒绝写入结果"))
	}
	data["status"] = "merged"
	data["merged_commit"] = commit
	data["merged_at"] = now()
	if err := writeJSON(filepath.Join(dirs.results, id+".json"), data); err != nil {
		return outcome, fmt.Errorf(tr("合并已完成但写入结果失败：%w"), err)
	}
	refreshReviewPacket(project, id)
	recordEvent(project, id, "approved", "merged", commit)
	writePMStatus(project)
	outcome = mergeOutcome{
		TaskID: id, BaseBranch: base, MergedCommit: commit,
		Cleanup: cleanup, Status: "merged",
	}
	if cleanup {
		if isRealDir(worktree) {
			_ = git(project, 60*time.Second, "worktree", "remove", "--force", worktree)
		}
		_ = git(project, 30*time.Second, "branch", "-d", branch)
	}
	return outcome, nil
}

func cmdMerge(project, id string, cleanup bool) int {
	project = absPath(project)
	if !validTaskID(id) {
		fmt.Println(tr("任务 id 格式不合法。"))
		return 2
	}
	outcome, err := mergeTask(project, id, cleanup)
	if err != nil {
		fmt.Println(err)
		return 1
	}
	fmt.Printf(tr("任务 %s 已合并到 %s（合并提交 %s）。\n"), id, outcome.BaseBranch, outcome.MergedCommit)
	if cleanup {
		fmt.Println(tr("已清理任务 worktree 与分支。"))
	}
	return 0
}

var (
	tokenTotalRe  = regexp.MustCompile(`(?i)(?:total[_ ]tokens|tokens used)["']?\s*[:=]?\s*([\d,]+)`)
	tokenInputRe  = regexp.MustCompile(`(?i)(?:input|prompt)[_ ]tokens["']?\s*[:=]\s*([\d,]+)`)
	tokenOutputRe = regexp.MustCompile(`(?i)(?:output|completion)[_ ]tokens["']?\s*[:=]\s*([\d,]+)`)
)

func parseTokenCount(s string) (int, bool) {
	n, err := strconv.Atoi(strings.ReplaceAll(s, ",", ""))
	return n, err == nil && n >= 0
}

// parseTokenUsage extracts token counts from worker output when the
// worker reports them (e.g. "tokens used: 12,345" or JSON usage fields).
// Anything not found stays nil (unknown) — never estimated.
func parseTokenUsage(output string) (input, outputTokens, total *int) {
	if m := tokenInputRe.FindStringSubmatch(output); m != nil {
		if n, ok := parseTokenCount(m[1]); ok {
			input = &n
		}
	}
	if m := tokenOutputRe.FindStringSubmatch(output); m != nil {
		if n, ok := parseTokenCount(m[1]); ok {
			outputTokens = &n
		}
	}
	if m := tokenTotalRe.FindStringSubmatch(output); m != nil {
		if n, ok := parseTokenCount(m[1]); ok {
			total = &n
		}
	}
	if total == nil && input != nil && outputTokens != nil {
		sum := *input + *outputTokens
		total = &sum
	}
	return input, outputTokens, total
}

func resultDurationSeconds(data jsonMap) int64 {
	if n, ok := toInt(data["duration_seconds"]); ok && n > 0 {
		return int64(n)
	}
	start, ok1 := parseTimeValue(data["started_at"])
	finish, ok2 := parseTimeValue(data["finished_at"])
	if ok1 && ok2 && finish.After(start) {
		return int64(finish.Sub(start).Seconds())
	}
	return 0
}

func renderCost(project string) string {
	dirs := dirsFor(project)
	files := listTaskFiles(dirs.results)
	var b strings.Builder
	fmt.Fprintf(&b, tr("MuserQuest 成本账本：%s\n"), project)
	if len(files) == 0 {
		b.WriteString(tr("暂无任务结果。\n"))
		return b.String()
	}
	type modelAgg struct {
		count, known int
		duration     int64
		tokens       int
	}
	models := map[string]*modelAgg{}
	var totalDuration int64
	totalTokens, knownTokens := 0, 0
	for _, f := range files {
		data, ok := readJSON(f, nil).(jsonMap)
		if !ok {
			continue
		}
		dur := resultDurationSeconds(data)
		totalDuration += dur
		model := getString(data, "model", "?")
		agg := models[model]
		if agg == nil {
			agg = &modelAgg{}
			models[model] = agg
		}
		agg.count++
		agg.duration += dur
		tokenText := tr("token 未知")
		if n, ok := toInt(data["token_total"]); ok {
			tokenText = fmt.Sprintf("token %d", n)
			totalTokens += n
			knownTokens++
			agg.tokens += n
			agg.known++
		}
		fmt.Fprintf(&b, tr("- %s %s（%s / %s / %s，耗时 %s，%s）\n"),
			taskIDOf(data, f), getString(data, "title", ""),
			getString(data, "agent", "?"), model, getString(data, "effort", "?"),
			formatDuration(time.Duration(dur)*time.Second), tokenText)
	}
	b.WriteString(tr("按模型汇总：\n"))
	names := make([]string, 0, len(models))
	for name := range models {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		agg := models[name]
		fmt.Fprintf(&b, tr("- %s：%d 个任务，总耗时 %s，token 合计 %d（%d/%d 个任务有记录）\n"),
			name, agg.count, formatDuration(time.Duration(agg.duration)*time.Second),
			agg.tokens, agg.known, agg.count)
	}
	fmt.Fprintf(&b, tr("总计：%d 个任务，总耗时 %s，token 合计 %d（仅统计有记录的 %d/%d 个任务，其余未知不估算）\n"),
		len(files), formatDuration(time.Duration(totalDuration)*time.Second),
		totalTokens, knownTokens, len(files))
	return b.String()
}

func cmdCost(project string) int {
	project = absPath(project)
	if err := validateProjectStateLayout(project); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(renderCost(project))
	return 0
}

// ---- monitor (replaces status / status --watch in v0.7) ----

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Seconds())
	switch {
	case sec < 60:
		return fmt.Sprintf(tr("%d秒"), sec)
	case sec < 3600:
		return fmt.Sprintf(tr("%d分%02d秒"), sec/60, sec%60)
	case sec < 86400:
		return fmt.Sprintf(tr("%d时%02d分"), sec/3600, (sec%3600)/60)
	default:
		return fmt.Sprintf(tr("%d天%d时"), sec/86400, (sec%86400)/3600)
	}
}

func parseTimeValue(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok || s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// lastLogLine returns the last non-empty line of a log file plus its
// modification time. It reads only the tail, tolerates missing/oversized/
// binary content, strips control characters, and truncates long lines.
func lastLogLine(path string) (string, time.Time, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", time.Time{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return "", time.Time{}, false
	}
	const tailBytes = 64 * 1024
	start := info.Size() - tailBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return "", info.ModTime(), false
	}
	data, err := io.ReadAll(io.LimitReader(f, tailBytes))
	if err != nil {
		return "", info.ModTime(), false
	}
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := sanitizeLogLine(lines[i])
		if line != "" {
			return truncateRunes(line, 120), info.ModTime(), true
		}
	}
	return "", info.ModTime(), false
}

func sanitizeLogLine(s string) string {
	s = strings.ToValidUTF8(s, "�")
	var b strings.Builder
	for _, r := range s {
		if r == '\t' {
			b.WriteRune(' ')
		} else if r >= 0x20 && r != 0x7f {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// stuckHint classifies a running task: overtime beats stuck. It only
// reports; watch never kills a worker.
func stuckHint(elapsed, sinceLog, timeout, stuckAfter time.Duration, hasLog bool) string {
	if timeout > 0 && elapsed > timeout {
		return tr("已超时")
	}
	if hasLog && stuckAfter > 0 && sinceLog > stuckAfter {
		return tr("疑似卡住")
	}
	return ""
}

func acceptanceSummary(data jsonMap) string {
	raw, ok := data["acceptance"].([]any)
	if !ok || len(raw) == 0 {
		return tr("验收：无")
	}
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if code, ok := toInt(m["exit_code"]); ok && code != 0 {
			return tr("验收：未通过")
		}
	}
	return tr("验收：通过")
}

func diffStatSummary(data jsonMap) string {
	stat := strings.TrimSpace(getString(data, "diff_stat", ""))
	if stat == "" {
		return ""
	}
	lines := strings.Split(stat, "\n")
	first := strings.TrimSpace(lines[0])
	if len(lines) > 1 {
		return fmt.Sprintf(tr("%s …（共%d行）"), truncateRunes(first, 80), len(lines))
	}
	return truncateRunes(first, 80)
}

func listTaskFiles(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files)
	return files
}

func taskIDOf(data jsonMap, path string) string {
	return getString(data, "id", strings.TrimSuffix(filepath.Base(path), ".json"))
}

// renderMonitor builds the unified monitor view. It only reads files;
// live mode re-renders it on an interval and never writes anything.
func renderMonitor(project string, stuckAfter time.Duration, resultLimit int, nowT time.Time) string {
	dirs := dirsFor(project)
	var b strings.Builder
	fmt.Fprintf(&b, tr("项目：%s\n"), project)
	if pending, err := filepath.Glob(filepath.Join(pmRequestsDir(project), "*.json")); err == nil {
		fmt.Fprintf(&b, "pm requests: %d\n", len(pending))
	}

	queue := listTaskFiles(dirs.queue)
	fmt.Fprintf(&b, "queue: %d\n", len(queue))
	for _, f := range queue {
		data, _ := readJSON(f, jsonMap{}).(jsonMap)
		waited := ""
		if created, ok := parseTimeValue(data["created_at"]); ok {
			waited = tr("，已排队 ") + formatDuration(nowT.Sub(created))
		}
		depNote := ""
		if getString(data, "status", "") == "blocked" {
			depNote = "，blocked：" + getString(data, "blocked_reason", "")
		} else if state := dependencyState(project, data); state != "ready" {
			depNote = tr("，等待依赖 ") + strings.TrimPrefix(strings.TrimPrefix(state, "waiting:"), "blocked:")
		}
		fmt.Fprintf(&b, "  - %s %s（%s / %s%s%s）\n",
			taskIDOf(data, f), getString(data, "title", ""),
			getString(data, "agent", ""), getString(data, "model", ""), waited, depNote)
	}

	running := listTaskFiles(dirs.running)
	fmt.Fprintf(&b, "running: %d\n", len(running))
	for _, f := range running {
		data, _ := readJSON(f, jsonMap{}).(jsonMap)
		id := taskIDOf(data, f)
		started, ok := parseTimeValue(data["started_at"])
		if !ok {
			if info, err := os.Stat(f); err == nil {
				started, ok = info.ModTime(), true
			}
		}
		elapsed := time.Duration(0)
		if ok {
			elapsed = nowT.Sub(started)
		}
		timeoutSec, _ := toInt(data["timeout_seconds"])
		timeout := time.Duration(timeoutSec) * time.Second
		// Log path is derived from the validated task id, never from
		// file contents, so a crafted JSON cannot point watch elsewhere.
		line, logMod, hasLog := "", time.Time{}, false
		if taskIDRe.MatchString(id) && !strings.Contains(id, "..") {
			line, logMod, hasLog = lastLogLine(filepath.Join(dirs.logs, id+".log"))
		}
		sinceLog := time.Duration(0)
		if hasLog {
			sinceLog = nowT.Sub(logMod)
		}
		hint := stuckHint(elapsed, sinceLog, timeout, stuckAfter, hasLog)
		timeoutText := ""
		if timeout > 0 {
			timeoutText = tr(" / 超时上限 ") + formatDuration(timeout)
		}
		hintText := ""
		if hint != "" {
			hintText = " ⚠ " + hint
			if hint == tr("疑似卡住") {
				hintText += fmt.Sprintf(tr("（日志 %s 无新输出）"), formatDuration(sinceLog))
			}
		}
		fmt.Fprintf(&b, tr("  - %s %s（%s / %s，已运行 %s%s）%s\n"),
			id, getString(data, "title", ""),
			getString(data, "agent", ""), getString(data, "model", ""),
			formatDuration(elapsed), timeoutText, hintText)
		if line != "" {
			fmt.Fprintf(&b, tr("      最近日志：%s\n"), line)
		}
	}

	results := listTaskFiles(dirs.results)
	fmt.Fprintf(&b, "results: %d\n", len(results))
	start := max(0, len(results)-resultLimit)
	for i := len(results) - 1; i >= start; i-- {
		f := results[i]
		data, _ := readJSON(f, jsonMap{}).(jsonMap)
		changed, _ := data["changed_files"].([]any)
		extra := acceptanceSummary(data) + fmt.Sprintf(tr("，改动 %d 个文件"), len(changed))
		if stat := diffStatSummary(data); stat != "" {
			extra += "，" + stat
		}
		fmt.Fprintf(&b, "  - %s %s %s（%s）\n",
			taskIDOf(data, f), getString(data, "status", ""),
			getString(data, "title", ""), extra)
	}
	return b.String()
}

type monitorOptions struct {
	once         bool
	intervalSec  int
	stuckMinutes int
}

// cmdMonitor is the unified real-time panel. Default: refresh until
// Ctrl+C. --once prints a single snapshot (the old plain status view).
// Read-only: monitor never creates or modifies project files.
func cmdMonitor(project string, o monitorOptions) int {
	project = absPath(project)
	if err := validateProjectStateLayout(project); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	stuckAfter := time.Duration(o.stuckMinutes) * time.Minute
	if o.once {
		fmt.Print(renderMonitor(project, stuckAfter, 10, time.Now()))
		return 0
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	defer signal.Stop(stop)
	interval := time.Duration(o.intervalSec) * time.Second
	for {
		fmt.Print("\033[H\033[2J")
		fmt.Printf(tr("MuserQuest monitor（每 %d 秒刷新，Ctrl+C 退出）%s\n"),
			o.intervalSec, time.Now().Format("15:04:05"))
		fmt.Print(renderMonitor(project, stuckAfter, 5, time.Now()))
		select {
		case <-stop:
			fmt.Println(tr("\n已退出 monitor。"))
			return 0
		case <-time.After(interval):
		}
	}
}

// ---- service ----

func systemdQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "%", "%%")
	return `"` + s + `"`
}

func launchdPlist(exe, home string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>quest.muser.bridge</string>
  <key>ProgramArguments</key><array><string>%s</string><string>bridge</string><string>daemon</string></array>
  <key>RunAtLoad</key><true/><key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict></plist>
`, html.EscapeString(exe),
		html.EscapeString(filepath.Join(home, "logs", "bridge.out.log")),
		html.EscapeString(filepath.Join(home, "logs", "bridge.err.log")))
}

func systemdUnit(exe string) string {
	return fmt.Sprintf(`[Unit]
Description=MuserQuest Bridge
After=network.target

[Service]
ExecStart=%s bridge daemon
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, systemdQuote(exe))
}

func cmdService(action string) int {
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	home, _ := os.UserHomeDir()
	if action == "status" {
		fmt.Printf(tr("平台：%s\n"), platformName())
		fmt.Println(tr("Bridge 命令：muserquest bridge daemon"))
		switch runtime.GOOS {
		case "darwin":
			fmt.Println(tr("服务文件：~/Library/LaunchAgents/quest.muser.bridge.plist"))
		case "linux":
			fmt.Println(tr("服务文件：~/.config/systemd/user/muserquest-bridge.service"))
		case "windows":
			fmt.Println(tr("计划任务：MuserQuestBridge"))
		}
		return 0
	}
	switch runtime.GOOS {
	case "darwin":
		plist := filepath.Join(home, "Library", "LaunchAgents", "quest.muser.bridge.plist")
		if action == "uninstall" {
			runCmd(30*time.Second, "", "", "launchctl", "unload", plist)
			_ = os.Remove(plist)
			fmt.Println(tr("已卸载 macOS Bridge 服务。"))
			return 0
		}
		_ = os.MkdirAll(filepath.Dir(plist), 0o755)
		_ = os.MkdirAll(filepath.Join(homeDir(), "logs"), 0o755)
		if err := os.WriteFile(plist, []byte(launchdPlist(exe, homeDir())), 0o644); err != nil {
			fmt.Println(err)
			return 1
		}
		runCmd(30*time.Second, "", "", "launchctl", "unload", plist)
		p := runCmd(30*time.Second, "", "", "launchctl", "load", plist)
		if p.code == 0 {
			fmt.Println(tr("Bridge 已设置为 macOS 登录后自动运行。"))
		} else {
			fmt.Println(firstNonEmpty(p.stderr, p.stdout))
		}
		return p.code
	case "linux":
		unit := filepath.Join(home, ".config", "systemd", "user", "muserquest-bridge.service")
		if action == "uninstall" {
			runCmd(30*time.Second, "", "", "systemctl", "--user", "disable", "--now", "muserquest-bridge.service")
			_ = os.Remove(unit)
			runCmd(30*time.Second, "", "", "systemctl", "--user", "daemon-reload")
			fmt.Println(tr("已卸载 Linux Bridge 服务。"))
			return 0
		}
		_ = os.MkdirAll(filepath.Dir(unit), 0o755)
		if err := os.WriteFile(unit, []byte(systemdUnit(exe)), 0o644); err != nil {
			fmt.Println(err)
			return 1
		}
		p1 := runCmd(30*time.Second, "", "", "systemctl", "--user", "daemon-reload")
		p2 := runCmd(30*time.Second, "", "", "systemctl", "--user", "enable", "--now", "muserquest-bridge.service")
		if p1.code == 0 && p2.code == 0 {
			fmt.Println(tr("Bridge 已设置为 Linux 用户服务并启动。"))
			return 0
		}
		fmt.Println(tr("systemd 用户服务不可用；可手动运行：muserquest bridge daemon"))
		fmt.Println(strings.TrimSpace(firstNonEmpty(p2.stderr, p2.stdout)))
		return 1
	case "windows":
		if action == "uninstall" {
			p := runCmd(30*time.Second, "", "", "schtasks", "/Delete", "/TN", "MuserQuestBridge", "/F")
			if p.code == 0 {
				fmt.Println(tr("已卸载 Windows Bridge 计划任务。"))
			} else {
				fmt.Println(firstNonEmpty(p.stderr, p.stdout))
			}
			return p.code
		}
		command := fmt.Sprintf(`"%s" bridge daemon`, exe)
		p := runCmd(30*time.Second, "", "", "schtasks", "/Create", "/TN", "MuserQuestBridge",
			"/TR", command, "/SC", "ONLOGON", "/F")
		if p.code == 0 {
			fmt.Println(tr("Bridge 已设置为 Windows 登录后自动运行。"))
		} else {
			fmt.Println(firstNonEmpty(p.stderr, p.stdout))
		}
		return p.code
	}
	fmt.Printf(tr("暂不支持在 %s 自动安装服务；可手动运行：muserquest bridge daemon\n"), platformName())
	return 1
}

// ---- CLI parsing ----

const mainHelpZH = `usage: muserquest [-h] [--version]
                  {setup,doctor,init,enqueue,run-once,bridge,service,monitor,models,review,cancel,merge,cost,callback,pm,quarantine}
                  ...

MuserQuest Bridge

positional arguments:
  {setup,doctor,init,enqueue,run-once,bridge,service,monitor,models,review,cancel,merge,cost,callback,pm,quarantine}
    setup               选择 Agent 并检查依赖
    doctor              检查 Git 与所选 Worker
    init                指定/创建本地项目目录并导入 MuserQuest
    enqueue             添加任务到队列
    run-once            执行队列中的一个任务
    bridge              Bridge 守护进程
    service             安装/卸载 Bridge 后台服务（macOS/Linux/Windows）
    monitor             统一实时面板：队列/运行/结果（--once 单次查看）
    models              刷新项目可用的 Worker 模型目录供 PM 侧聊读取
    review              审查任务：--approve 通过 / --reject 拒绝（可 --rework 自动返工）
    cancel              取消排队中或运行中的任务
    merge               审查通过后合并任务分支到默认分支
    cost                成本账本：按任务/模型汇总耗时与 token
    callback            任务完成邮件唤醒配置与测试
    pm                  管理 PM 请求认证令牌
    quarantine          查看、清理或恢复隔离的项目状态

options:
  -h, --help            show this help message and exit
  --version             show program's version number and exit

environment:
  MUSERQUEST_LANG       zh（默认）、en 或 auto；也可在全局 config.json 设置 language
`

var subHelpZH = map[string]string{
	"setup": `usage: muserquest setup [-h] [--agent <worker>] [--max-workers MAX_WORKERS]

options:
  -h, --help            show this help message and exit
  --agent <worker>
  --max-workers MAX_WORKERS
`,
	"doctor": `usage: muserquest doctor [-h] [--agent <worker>]

options:
  -h, --help            show this help message and exit
  --agent <worker>
`,
	"init": `usage: muserquest init [-h] [--name NAME] [--agent <worker>]
                       [--model MODEL] [--base-branch BASE_BRANCH]
                       [--no-git] [--trust-existing-state]
                       path

positional arguments:
  path

options:
  -h, --help            show this help message and exit
  --name NAME
  --agent <worker>      codex/claude/gemini/opencode 或自定义 CLI
  --model MODEL         项目默认模型；省略时交互选择（非交互创建必须指定）
  --base-branch BASE_BRANCH
  --no-git
  --trust-existing-state
                        显式信任并保留未注册目录里已有的 .muserquest 状态（默认隔离）
`,
	"enqueue": `usage: muserquest enqueue [-h] [--task-file TASK_FILE] [--title TITLE]
                          [--prompt PROMPT] [--agent <worker>]
                          [--model MODEL]
                          [--effort {low,medium,high,xhigh,max}]
                          [--accept ACCEPT] [--depends-on TASK_ID] [--dry-run]
                          project

positional arguments:
  project

options:
  -h, --help            show this help message and exit
  --task-file TASK_FILE
  --title TITLE
  --prompt PROMPT
  --agent <worker>
  --model MODEL
  --effort {low,medium,high,xhigh,max}
  --accept ACCEPT       验收命令，可重复
  --depends-on TASK_ID  依赖任务 id，可重复；依赖 merged 后才领取
  --dry-run
`,
	"run-once": `usage: muserquest run-once [-h] project

positional arguments:
  project

options:
  -h, --help            show this help message and exit
`,
	"bridge": `usage: muserquest bridge [-h] {daemon} ...

positional arguments:
  {daemon}
    daemon    持续监听已注册项目

options:
  -h, --help  show this help message and exit
`,
	"service": `usage: muserquest service [-h] {install,uninstall,status}

positional arguments:
  {install,uninstall,status}

options:
  -h, --help            show this help message and exit
`,
	"cancel": `usage: muserquest cancel [-h] project task_id

positional arguments:
  project
  task_id

options:
  -h, --help            show this help message and exit
`,
	"review": `usage: muserquest review [-h] (--approve | --reject) [--rework]
                          [--note NOTE] [--reviewer NAME] project task_id

options:
  -h, --help            show this help message and exit
  --approve             审查通过，记录代码指纹后可 merge
  --reject              审查拒绝
  --rework              拒绝时自动生成返工任务（上限 3 轮）
  --note NOTE           审查意见
  --reviewer NAME       审查者（默认 MuserQuest）
`,
	"merge": `usage: muserquest merge [-h] [--cleanup] project task_id

positional arguments:
  project
  task_id

options:
  -h, --help            show this help message and exit
  --cleanup             合并后删除任务 worktree 与分支（默认保留）
`,
	"cost": `usage: muserquest cost [-h] project

positional arguments:
  project

options:
  -h, --help            show this help message and exit
`,
	"monitor": `usage: muserquest monitor [-h] [--once] [--interval INTERVAL]
                          [--stuck-minutes STUCK_MINUTES]
                          project

positional arguments:
  project

options:
  -h, --help            show this help message and exit
  --once                只显示一次快照后退出
  --interval INTERVAL   刷新间隔秒数（默认 2）
  --stuck-minutes N     运行中任务日志超过 N 分钟无新输出标记疑似卡住（默认 5）
`,
	"callback": `usage: muserquest callback [-h] {setup,test,status,verify} ...

配置任务完成后的邮件唤醒：
  setup    保存 Muse 收件邮箱、发件邮箱与 SMTP 配置
  test     发送一封测试邮件
  status   查看配置（不显示密码）
  verify   核对邮件中的任务 id 与一次性令牌

options:
  -h, --help            show this help message and exit
`,
	"models": `usage: muserquest models [-h] [--json] project

探测已安装 Worker 的可用模型，并写入 .muserquest/pm/models.json：
  --json   同时在标准输出打印完整模型目录

positional arguments:
  project

options:
  -h, --help            show this help message and exit
`,
	"pm": `usage: muserquest pm [-h] {token,status} ...

PM 请求认证：
  token    生成并显示新的 PM 请求令牌（会立即轮换旧令牌）
  status   查看项目是否已配置 PM 请求认证

positional arguments:
  {token,status}

options:
  -h, --help            show this help message and exit

  pm token project
  pm status project
`,
	"quarantine": `usage: muserquest quarantine [-h] {list,clean,restore} ...

positional arguments:
  {list,clean,restore}
    list                列出项目的隔离状态
    clean               删除隔离状态（需要 --yes）
    restore             用完整导入状态替换当前项目状态（需要 --yes）

options:
  -h, --help            show this help message and exit

  quarantine list project
  quarantine clean project --yes
  quarantine restore project .muserquest.imported-<time> --yes
`,
}

type flagSpec struct {
	kind    string // "bool", "string", "repeat"
	choices []string
}

type parsedArgs struct {
	flags      map[string]string
	repeats    map[string][]string
	bools      map[string]bool
	positional []string
}

func parseFlags(args []string, specs map[string]flagSpec) (*parsedArgs, error) {
	p := &parsedArgs{flags: map[string]string{}, repeats: map[string][]string{}, bools: map[string]bool{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			p.positional = append(p.positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "--") {
			p.positional = append(p.positional, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg[2:], "=")
		spec, ok := specs[name]
		if !ok {
			return nil, fmt.Errorf(tr("未知参数：--%s"), name)
		}
		if spec.kind == "bool" {
			p.bools[name] = true
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				return nil, fmt.Errorf(tr("参数 --%s 需要一个值"), name)
			}
			i++
			value = args[i]
		}
		if len(spec.choices) > 0 {
			valid := false
			for _, c := range spec.choices {
				if value == c {
					valid = true
				}
			}
			if !valid {
				return nil, fmt.Errorf(tr("参数 --%s 只能是 %s"), name, strings.Join(spec.choices, "/"))
			}
		}
		if spec.kind == "repeat" {
			p.repeats[name] = append(p.repeats[name], value)
		} else {
			p.flags[name] = value
		}
	}
	return p, nil
}

func hasHelp(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, mainHelpText())
		return 2
	}
	switch args[0] {
	case "-h", "--help":
		fmt.Print(mainHelpText())
		return 0
	case "--version":
		fmt.Println(version)
		return 0
	}
	cmd, rest := args[0], args[1:]
	help := subHelpText(cmd)
	if !subHelpKnown(cmd) {
		fmt.Fprintf(os.Stderr, tr("未知命令：%s\n%s"), cmd, mainHelpText())
		return 2
	}
	if hasHelp(rest) {
		fmt.Print(help)
		return 0
	}
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	// Worker names are validated against the registry + user config,
	// so custom workers work without recompiling.
	agentChoice := flagSpec{kind: "string"}

	switch cmd {
	case "setup":
		p, err := parseFlags(rest, map[string]flagSpec{
			"agent": agentChoice, "max-workers": {kind: "string"},
		})
		if err != nil {
			return fail(err)
		}
		maxWorkers := 2
		if v, ok := p.flags["max-workers"]; ok {
			n, err := strconv.Atoi(v)
			if err != nil {
				return fail(fmt.Errorf(tr("--max-workers 必须是整数")))
			}
			maxWorkers = n
		}
		return cmdSetup(p.flags["agent"], maxWorkers)
	case "doctor":
		p, err := parseFlags(rest, map[string]flagSpec{"agent": agentChoice})
		if err != nil {
			return fail(err)
		}
		return printDoctor(p.flags["agent"])
	case "init":
		p, err := parseFlags(rest, map[string]flagSpec{
			"name": {kind: "string"}, "agent": agentChoice,
			"model": {kind: "string"}, "base-branch": {kind: "string"},
			"no-git": {kind: "bool"}, "trust-existing-state": {kind: "bool"},
		})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 1 {
			return fail(fmt.Errorf(tr("init 需要一个项目路径")))
		}
		o := initOptions{
			path: p.positional[0], name: p.flags["name"], agent: p.flags["agent"],
			model: p.flags["model"], baseBranch: "main", noGit: p.bools["no-git"],
			trustExistingState: p.bools["trust-existing-state"],
		}
		if v, ok := p.flags["base-branch"]; ok {
			o.baseBranch = v
		}
		return cmdInit(o)
	case "enqueue":
		p, err := parseFlags(rest, map[string]flagSpec{
			"task-file": {kind: "string"}, "title": {kind: "string"},
			"prompt": {kind: "string"}, "agent": agentChoice,
			"model":  {kind: "string"},
			"effort": {kind: "string", choices: []string{"low", "medium", "high", "xhigh", "max"}},
			"accept": {kind: "repeat"}, "depends-on": {kind: "repeat"},
			"dry-run": {kind: "bool"},
		})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 1 {
			return fail(fmt.Errorf(tr("enqueue 需要一个项目路径")))
		}
		return cmdEnqueue(enqueueOptions{
			project: p.positional[0], taskFile: p.flags["task-file"],
			title: p.flags["title"], prompt: p.flags["prompt"],
			agent: p.flags["agent"], model: p.flags["model"],
			effort: p.flags["effort"], accept: p.repeats["accept"],
			depends: p.repeats["depends-on"],
			dryRun:  p.bools["dry-run"],
		})
	case "run-once":
		p, err := parseFlags(rest, map[string]flagSpec{})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 1 {
			return fail(fmt.Errorf(tr("run-once 需要一个项目路径")))
		}
		return cmdRunOnce(p.positional[0])
	case "bridge":
		if len(rest) == 1 && rest[0] == "daemon" {
			return cmdDaemon()
		}
		fmt.Fprint(os.Stderr, subHelpText("bridge"))
		return 2
	case "service":
		if len(rest) == 1 {
			switch rest[0] {
			case "install", "uninstall", "status":
				return cmdService(rest[0])
			}
		}
		fmt.Fprint(os.Stderr, subHelpText("service"))
		return 2
	case "monitor":
		p, err := parseFlags(rest, map[string]flagSpec{
			"once": {kind: "bool"}, "interval": {kind: "string"},
			"stuck-minutes": {kind: "string"},
		})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 1 {
			return fail(fmt.Errorf(tr("monitor 需要一个项目路径")))
		}
		o := monitorOptions{once: p.bools["once"], intervalSec: 2, stuckMinutes: 5}
		if v, ok := p.flags["interval"]; ok {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 3600 {
				return fail(fmt.Errorf(tr("--interval 必须是 1 到 3600 的整数秒")))
			}
			o.intervalSec = n
		}
		if v, ok := p.flags["stuck-minutes"]; ok {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 1440 {
				return fail(fmt.Errorf(tr("--stuck-minutes 必须是 1 到 1440 的整数")))
			}
			o.stuckMinutes = n
		}
		return cmdMonitor(p.positional[0], o)
	case "models":
		p, err := parseFlags(rest, map[string]flagSpec{"json": {kind: "bool"}})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 1 {
			return fail(fmt.Errorf(tr("models 需要一个项目路径")))
		}
		return cmdModels(p.positional[0], p.bools["json"])
	case "pm":
		if len(rest) == 0 {
			fmt.Fprint(os.Stderr, subHelpText("pm"))
			return 2
		}
		action := rest[0]
		pmArgs := rest[1:]
		switch action {
		case "token":
			p, err := parseFlags(pmArgs, map[string]flagSpec{})
			if err != nil {
				return fail(err)
			}
			if len(p.positional) != 1 {
				return fail(fmt.Errorf(tr("pm token 需要一个项目路径")))
			}
			return cmdPMToken(p.positional[0])
		case "status":
			p, err := parseFlags(pmArgs, map[string]flagSpec{})
			if err != nil {
				return fail(err)
			}
			if len(p.positional) != 1 {
				return fail(fmt.Errorf(tr("pm status 需要一个项目路径")))
			}
			return cmdPMStatus(p.positional[0])
		default:
			fmt.Fprint(os.Stderr, subHelpText("pm"))
			return 2
		}
	case "quarantine":
		if len(rest) == 0 {
			fmt.Fprint(os.Stderr, subHelpText("quarantine"))
			return 2
		}
		action := rest[0]
		qargs := rest[1:]
		switch action {
		case "list":
			p, err := parseFlags(qargs, map[string]flagSpec{})
			if err != nil {
				return fail(err)
			}
			if len(p.positional) != 1 {
				return fail(fmt.Errorf(tr("quarantine list 需要一个项目路径")))
			}
			return cmdQuarantineList(p.positional[0])
		case "clean":
			p, err := parseFlags(qargs, map[string]flagSpec{"yes": {kind: "bool"}})
			if err != nil {
				return fail(err)
			}
			if len(p.positional) != 1 {
				return fail(fmt.Errorf(tr("quarantine clean 需要一个项目路径")))
			}
			return cmdQuarantineClean(p.positional[0], p.bools["yes"])
		case "restore":
			p, err := parseFlags(qargs, map[string]flagSpec{"yes": {kind: "bool"}})
			if err != nil {
				return fail(err)
			}
			if len(p.positional) != 2 {
				return fail(fmt.Errorf(tr("quarantine restore 需要项目路径和隔离目录名")))
			}
			return cmdQuarantineRestore(p.positional[0], p.positional[1], p.bools["yes"])
		default:
			fmt.Fprint(os.Stderr, subHelpText("quarantine"))
			return 2
		}
	case "callback":
		if len(rest) == 0 {
			fmt.Fprint(os.Stderr, subHelpText("callback"))
			return 2
		}
		action := rest[0]
		cbArgs := rest[1:]
		switch action {
		case "setup":
			p, err := parseFlags(cbArgs, map[string]flagSpec{
				"to": {kind: "string"}, "smtp-host": {kind: "string"},
				"smtp-user": {kind: "string"}, "smtp-port": {kind: "string"},
			})
			if err != nil {
				return fail(err)
			}
			if len(p.positional) != 0 {
				return fail(fmt.Errorf(tr("callback setup 不接受位置参数")))
			}
			o := callbackSetupOptions{
				to: p.flags["to"], smtpHost: p.flags["smtp-host"],
				smtpUser: p.flags["smtp-user"],
			}
			if v, ok := p.flags["smtp-port"]; ok {
				n, err := strconv.Atoi(v)
				if err != nil || n < 1 || n > 65535 {
					return fail(fmt.Errorf(tr("--smtp-port 必须是 1 到 65535 的整数")))
				}
				o.smtpPort = n
			}
			return cmdCallback("setup", o)
		case "test", "status":
			p, err := parseFlags(cbArgs, map[string]flagSpec{})
			if err != nil {
				return fail(err)
			}
			if len(p.positional) != 0 {
				return fail(fmt.Errorf(tr("callback %s 不接受位置参数"), action))
			}
			return cmdCallback(action, callbackSetupOptions{})
		case "verify":
			p, err := parseFlags(cbArgs, map[string]flagSpec{"token": {kind: "string"}})
			if err != nil {
				return fail(err)
			}
			if len(p.positional) == 3 && p.flags["token"] == "" {
				// Convenience form: <project> <task-id> <token>.
				p.flags["token"] = p.positional[2]
				p.positional = p.positional[:2]
			}
			if len(p.positional) != 2 {
				return fail(fmt.Errorf(tr("callback verify 需要项目路径和任务 id")))
			}
			if p.flags["token"] == "" {
				return fail(fmt.Errorf(tr("callback verify 需要 --token")))
			}
			return cmdCallback("verify", callbackSetupOptions{
				positional: p.positional, token: p.flags["token"],
			})
		default:
			return fail(fmt.Errorf(tr("callback 只支持 setup/test/status/verify")))
		}
	case "cancel":
		p, err := parseFlags(rest, map[string]flagSpec{})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 2 {
			return fail(fmt.Errorf(tr("cancel 需要项目路径和任务 id")))
		}
		return cmdCancel(p.positional[0], p.positional[1])
	case "review":
		p, err := parseFlags(rest, map[string]flagSpec{
			"approve": {kind: "bool"}, "reject": {kind: "bool"},
			"rework": {kind: "bool"}, "note": {kind: "string"},
			"reviewer": {kind: "string"},
		})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 2 {
			return fail(fmt.Errorf(tr("review 需要项目路径和任务 id")))
		}
		if p.bools["approve"] == p.bools["reject"] {
			return fail(fmt.Errorf(tr("review 需要 --approve 或 --reject 之一")))
		}
		if p.bools["rework"] && !p.bools["reject"] {
			return fail(fmt.Errorf(tr("--rework 只能与 --reject 一起使用")))
		}
		return cmdReview(p.positional[0], p.positional[1], reviewOptions{
			approve: p.bools["approve"], reject: p.bools["reject"],
			rework: p.bools["rework"], note: p.flags["note"],
			reviewer: p.flags["reviewer"],
		})
	case "merge":
		p, err := parseFlags(rest, map[string]flagSpec{"cleanup": {kind: "bool"}})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 2 {
			return fail(fmt.Errorf(tr("merge 需要项目路径和任务 id")))
		}
		return cmdMerge(p.positional[0], p.positional[1], p.bools["cleanup"])
	case "cost":
		p, err := parseFlags(rest, map[string]flagSpec{})
		if err != nil {
			return fail(err)
		}
		if len(p.positional) != 1 {
			return fail(fmt.Errorf(tr("cost 需要一个项目路径")))
		}
		return cmdCost(p.positional[0])
	}
	return 2
}

func main() {
	// Keep stdout usable when piped on Windows consoles etc.
	_ = io.Discard
	os.Exit(run(os.Args[1:]))
}
