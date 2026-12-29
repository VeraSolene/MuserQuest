package main

// Worker and acceptance-command isolation.
//
// macOS uses sandbox-exec with write containment and read protection for
// MuserQuest state, project state (except the task worktree), registered
// projects and common credential directories. Linux uses bubblewrap to
// expose a read-only host root and writable worktree/worker state only.
// Other platforms must provide an external container/VM wrapper through
// worker_sandbox_command. None of these are a complete system sandbox:
// network access remains available and platform-specific kernel boundaries
// are outside this file.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type workerSandbox struct {
	Mode           string
	Launcher       string
	PrefixArgs     []string
	ProfilePath    string
	DisabledReason string
	Description    string
}

func (s *workerSandbox) wrap(exe string) (string, []string) {
	if s == nil || s.Launcher == "" {
		return exe, nil
	}
	args := append([]string{}, s.PrefixArgs...)
	args = append(args, exe)
	return s.Launcher, args
}

func (s *workerSandbox) description() string {
	if s == nil || s.Launcher == "" {
		reason := "disabled"
		if s != nil && s.DisabledReason != "" {
			reason += " (" + s.DisabledReason + ")"
		}
		return reason
	}
	if s.Description != "" {
		return s.Description
	}
	return s.Mode + " enabled"
}

func (s *workerSandbox) cleanup() {
	if s != nil && s.ProfilePath != "" {
		_ = os.Remove(s.ProfilePath)
	}
}

func canonicalWorkerPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

func workerPathWithin(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

func sbplString(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	value = strings.ReplaceAll(value, "\r", `\r`)
	return `"` + value + `"`
}

func workerGitDir(worktree string) (string, error) {
	p := git(worktree, 30*time.Second, "rev-parse", "--absolute-git-dir")
	dir := strings.TrimSpace(p.stdout)
	if p.code != 0 || dir == "" {
		return "", fmt.Errorf(tr("无法确定任务 worktree 的 Git 目录"))
	}
	return canonicalWorkerPath(dir), nil
}

// codexExternalSandboxArgs makes MuserQuest's outer sandbox the sole
// sandbox policy for a Codex Worker. Codex's own read-only or
// workspace-write sandbox must not nest inside sandbox-exec/bwrap or an
// external wrapper, so every explicit sandbox mode is replaced with
// danger-full-access. If the command has no sandbox flag, inject one
// after the exec subcommand (or after the executable for a top-level
// invocation). An explicit bypass flag already disables Codex's sandbox.
func codexExternalSandboxArgs(cmd []string) []string {
	out := append([]string{}, cmd...)
	found := false
	bypass := false
	for i := 1; i < len(out); i++ {
		switch {
		case out[i] == "--sandbox" || out[i] == "-s":
			found = true
			if i+1 < len(out) {
				out[i+1] = "danger-full-access"
				i++
			}
		case strings.HasPrefix(out[i], "--sandbox="):
			out[i] = "--sandbox=danger-full-access"
			found = true
		case strings.HasPrefix(out[i], "-s="):
			out[i] = "-s=danger-full-access"
			found = true
		case out[i] == "--dangerously-bypass-approvals-and-sandbox":
			bypass = true
		}
	}
	if found || bypass {
		return out
	}
	insertAt := 1
	for i := 1; i < len(out); i++ {
		if out[i] == "exec" {
			insertAt = i + 1
			break
		}
	}
	withFlag := make([]string, 0, len(out)+2)
	withFlag = append(withFlag, out[:insertAt]...)
	withFlag = append(withFlag, "--sandbox", "danger-full-access")
	withFlag = append(withFlag, out[insertAt:]...)
	return withFlag
}

func workerSandboxCommand(cfg jsonMap) ([]string, bool) {
	parts, ok := toStringSlice(cfg["worker_sandbox_command"])
	if !ok || len(parts) == 0 {
		return nil, false
	}
	out := make([]string, len(parts))
	for i, part := range parts {
		out[i] = strings.TrimSpace(part)
	}
	if out[0] == "" {
		return nil, false
	}
	return out, true
}

func workerIsolationSummary(cfg jsonMap) string {
	mode := strings.ToLower(strings.TrimSpace(getString(cfg, "worker_sandbox", "auto")))
	if mode == "" {
		mode = "auto"
	}
	if _, ok := workerSandboxCommand(cfg); ok && (mode == "required" || mode == "external") {
		return "external sandbox command"
	}
	switch mode {
	case "required":
		switch runtime.GOOS {
		case "darwin":
			return "macOS sandbox-exec（required）"
		case "linux":
			if _, err := exec.LookPath("bwrap"); err == nil {
				return "Linux bubblewrap（required）"
			}
			return tr("required，但未找到 bubblewrap；请安装 bubblewrap 或配置 worker_sandbox_command")
		default:
			return tr("required，但需要配置 worker_sandbox_command（容器/VM）")
		}
	case "auto":
		return tr("auto（macOS 上仅 Codex/OpenCode）")
	case "macos-sandbox-exec":
		return "macOS sandbox-exec"
	case "bwrap", "linux-bwrap":
		return "Linux bubblewrap"
	case "external":
		return "external sandbox command"
	}
	return mode
}

func prepareWorkerSandbox(project, worktree, id, agent string, cfg jsonMap) (*workerSandbox, error) {
	mode := strings.ToLower(strings.TrimSpace(getString(cfg, "worker_sandbox", "auto")))
	if mode == "" {
		mode = "auto"
	}
	switch mode {
	case "off":
		return &workerSandbox{Mode: "off", DisabledReason: "worker_sandbox=off"}, nil
	case "auto", "macos-sandbox-exec", "bwrap", "linux-bwrap", "external", "required":
	default:
		return nil, fmt.Errorf(tr("worker_sandbox 只能是 auto、off、macos-sandbox-exec、bwrap、external 或 required，当前为 %q"), mode)
	}
	if mode == "auto" {
		if runtime.GOOS != "darwin" {
			return &workerSandbox{Mode: "off", DisabledReason: "auto isolation only available on macOS, use required with bwrap/external"}, nil
		}
		switch agent {
		case "codex", "opencode":
			// These built-in Workers have been verified with external
			// macOS containment. Other integrations can opt in explicitly.
		default:
			return &workerSandbox{
				Mode: "off", DisabledReason: "auto containment only for codex/opencode",
			}, nil
		}
		return prepareMacSandbox(project, worktree, id, false)
	}
	if mode == "external" {
		return prepareExternalSandbox(project, worktree, cfg)
	}
	if mode == "required" {
		if _, ok := workerSandboxCommand(cfg); ok {
			return prepareExternalSandbox(project, worktree, cfg)
		}
		switch runtime.GOOS {
		case "darwin":
			return prepareMacSandbox(project, worktree, id, true)
		case "linux":
			return prepareBwrapSandbox(project, worktree, agent)
		default:
			return nil, fmt.Errorf(tr("worker_sandbox=required 在 %s 上需要配置 worker_sandbox_command（外部容器/VM 隔离）"), platformName())
		}
	}
	if mode == "macos-sandbox-exec" {
		if runtime.GOOS != "darwin" {
			return nil, fmt.Errorf(tr("worker_sandbox=macos-sandbox-exec 只在 macOS 可用"))
		}
		return prepareMacSandbox(project, worktree, id, true)
	}
	// bwrap / linux-bwrap
	if runtime.GOOS != "linux" {
		return nil, fmt.Errorf(tr("worker_sandbox=%s 只在 Linux 可用"), mode)
	}
	return prepareBwrapSandbox(project, worktree, agent)
}

func prepareMacSandbox(project, worktree, id string, strict bool) (*workerSandbox, error) {
	launcher, err := exec.LookPath("sandbox-exec")
	if err != nil {
		if strict {
			return nil, fmt.Errorf(tr("找不到 sandbox-exec，无法启用严格 Worker 隔离"))
		}
		return &workerSandbox{Mode: "off", DisabledReason: "sandbox-exec unavailable"}, nil
	}
	profilePath, err := writeWorkerSandboxProfile(project, worktree, id)
	if err != nil {
		return nil, err
	}
	return &workerSandbox{
		Mode: "macos-sandbox-exec", Launcher: launcher,
		PrefixArgs: []string{"-f", profilePath}, ProfilePath: profilePath,
		Description: "macos-sandbox-exec enabled",
	}, nil
}

func prepareExternalSandbox(project, worktree string, cfg jsonMap) (*workerSandbox, error) {
	parts, ok := workerSandboxCommand(cfg)
	if !ok {
		return nil, fmt.Errorf(tr("worker_sandbox=external/required 需要非空 worker_sandbox_command"))
	}
	gitDir, err := workerGitDir(worktree)
	if err != nil {
		return nil, err
	}
	userHome, _ := os.UserHomeDir()
	replacer := strings.NewReplacer(
		"{worktree}", canonicalWorkerPath(worktree),
		"{project}", canonicalWorkerPath(absPath(project)),
		"{gitdir}", gitDir,
		"{muserquest_home}", canonicalWorkerPath(homeDir()),
		"{user_home}", canonicalWorkerPath(userHome),
	)
	for i := range parts {
		parts[i] = replacer.Replace(parts[i])
	}
	if strings.TrimSpace(parts[0]) == "" {
		return nil, fmt.Errorf(tr("worker_sandbox_command 的第一个元素不能为空"))
	}
	return &workerSandbox{
		Mode: "external", Launcher: parts[0], PrefixArgs: parts[1:],
		Description: "external sandbox command",
	}, nil
}

func prepareBwrapSandbox(project, worktree, agent string) (*workerSandbox, error) {
	launcher, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, fmt.Errorf(tr("找不到 bubblewrap (bwrap)，无法启用严格 Worker 隔离；请安装 bubblewrap 或配置 worker_sandbox_command"))
	}
	project = canonicalWorkerPath(absPath(project))
	worktree = canonicalWorkerPath(worktree)
	gitDir, err := workerGitDir(worktree)
	if err != nil {
		return nil, err
	}
	mqHome := canonicalWorkerPath(homeDir())
	if mqHome != "" && workerPathWithin(worktree, mqHome) {
		return nil, fmt.Errorf(tr("任务 worktree 位于 MUSERQUEST_HOME 内，严格 bwrap 隔离无法同时隐藏该目录"))
	}
	hiddenDirs := map[string]bool{}
	hiddenFiles := map[string]bool{}
	addHiddenDir := func(path string) {
		if path == "" || path == string(filepath.Separator) {
			return
		}
		path = canonicalWorkerPath(path)
		if path == project || path == worktree || path == gitDir {
			return
		}
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			hiddenDirs[path] = true
		}
	}
	addHiddenFile := func(path string) {
		path = canonicalWorkerPath(path)
		info, err := os.Lstat(path)
		if err == nil && info.Mode().IsRegular() {
			hiddenFiles[path] = true
		}
	}
	if mqHome != "" {
		addHiddenDir(mqHome)
	}
	base := canonicalWorkerPath(filepath.Join(project, ".muserquest"))
	for _, sub := range []string{"queue", "running", "results", "logs", "callbacks", "pm", "sandbox"} {
		addHiddenDir(filepath.Join(base, sub))
	}
	for _, file := range []string{"config.json", "events.jsonl"} {
		addHiddenFile(filepath.Join(base, file))
	}
	// Hide the other task worktrees; keep only this task's worktree.
	if siblings, err := filepath.Glob(filepath.Join(base, "worktrees", "*")); err == nil {
		for _, sibling := range siblings {
			if canonicalWorkerPath(sibling) != worktree {
				addHiddenDir(sibling)
			}
		}
	}
	// Other registered projects are not part of this task.
	for _, raw := range loadProjects() {
		p := canonicalWorkerPath(expandPath(raw))
		if p == "" || p == project {
			continue
		}
		addHiddenDir(p)
	}
	// Common local credential locations are not needed by a coding task.
	if userHome, err := os.UserHomeDir(); err == nil && userHome != "" {
		userHome = canonicalWorkerPath(userHome)
		for _, rel := range []string{".ssh", ".aws", ".config/gcloud", ".azure", ".docker", ".kube", ".gnupg", ".config/gh", ".config/hub"} {
			addHiddenDir(filepath.Join(userHome, rel))
		}
		for _, rel := range []string{".netrc", ".npmrc", ".pypirc", ".git-credentials"} {
			addHiddenFile(filepath.Join(userHome, rel))
		}
	}
	hiddenDirList := make([]string, 0, len(hiddenDirs))
	for path := range hiddenDirs {
		hiddenDirList = append(hiddenDirList, path)
	}
	sort.Slice(hiddenDirList, func(i, j int) bool { return len(hiddenDirList[i]) < len(hiddenDirList[j]) })
	// A tmpfs over a parent already hides its children; mounting those
	// children again would target paths that no longer exist in the
	// sandbox. Keep only the outermost hidden directories.
	selectedHidden := make([]string, 0, len(hiddenDirList))
	for _, path := range hiddenDirList {
		covered := false
		for _, parent := range selectedHidden {
			if workerPathWithin(path, parent) {
				covered = true
				break
			}
		}
		if !covered {
			selectedHidden = append(selectedHidden, path)
		}
	}
	hiddenFileList := make([]string, 0, len(hiddenFiles))
	for path := range hiddenFiles {
		covered := false
		for _, parent := range selectedHidden {
			if workerPathWithin(path, parent) {
				covered = true
				break
			}
		}
		if !covered {
			hiddenFileList = append(hiddenFileList, path)
		}
	}
	sort.Strings(hiddenFileList)

	userHome, _ := os.UserHomeDir()
	if userHome != "" {
		userHome = canonicalWorkerPath(userHome)
	}
	stateDirs := workerStateDirs(agent)
	stateFiles := workerStateFiles(agent)
	// Every writable bind target must still be visible after the hidden
	// directories are covered. Otherwise the bind would fail or, worse,
	// recreate a path inside a hidden tmpfs.
	required := append([]string{worktree, gitDir}, stateDirs...)
	required = append(required, stateFiles...)
	for _, path := range required {
		for _, parent := range selectedHidden {
			if workerPathWithin(canonicalWorkerPath(path), parent) {
				return nil, fmt.Errorf(tr("严格 bwrap 隔离无法同时隐藏 %s 并允许写入 %s；请把项目或 Worker 状态移出该目录"), parent, path)
			}
		}
	}

	// /tmp is normally replaced by a fresh tmpfs. If any path needed by
	// this task lives in /tmp (including test projects and CI homes), a
	// fresh tmpfs would hide the bind sources. In that case expose /tmp
	// writable, but mount the project root and user home read-only again
	// so the Worker still cannot modify them; only the worktree, its Git
	// directory and Worker state directories are rebound writable below.
	args := []string{"--die-with-parent", "--new-session", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
	tmpDir := canonicalWorkerPath("/tmp")
	preserveTmp := false
	anchors := append([]string{worktree, gitDir, project, mqHome, userHome}, stateDirs...)
	anchors = append(anchors, stateFiles...)
	anchors = append(anchors, selectedHidden...)
	anchors = append(anchors, hiddenFileList...)
	for _, path := range anchors {
		if workerPathWithin(canonicalWorkerPath(path), tmpDir) {
			preserveTmp = true
			break
		}
	}
	if preserveTmp {
		if info, err := os.Stat(tmpDir); err == nil && info.IsDir() {
			args = append(args, "--bind", tmpDir, tmpDir)
		}
		if userHome != "" && userHome != project && workerPathWithin(userHome, tmpDir) {
			args = append(args, "--ro-bind", userHome, userHome)
		}
		if project != "" && workerPathWithin(project, tmpDir) {
			args = append(args, "--ro-bind", project, project)
		}
	} else {
		args = append(args, "--tmpfs", tmpDir)
	}
	for _, path := range selectedHidden {
		args = append(args, "--tmpfs", path)
	}
	for _, path := range hiddenFileList {
		args = append(args, "--ro-bind", "/dev/null", path)
	}
	for _, dir := range stateDirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf(tr("无法准备 Worker 状态目录 %s：%w"), dir, err)
		}
		args = append(args, "--bind", dir, dir)
	}
	for _, file := range stateFiles {
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			args = append(args, "--bind", file, file)
		}
	}
	args = append(args,
		"--bind", worktree, worktree,
		"--bind", gitDir, gitDir,
		"--chdir", worktree,
		"--",
	)
	return &workerSandbox{
		Mode: "linux-bwrap", Launcher: launcher, PrefixArgs: args,
		Description: "linux-bwrap enabled",
	}, nil
}

func workerStateDirs(agent string) []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	home = canonicalWorkerPath(home)
	dirs := []string{
		filepath.Join(home, ".cache"),
		filepath.Join(home, ".npm"),
	}
	switch agent {
	case "codex":
		dirs = append(dirs, filepath.Join(home, ".codex"))
	case "claude":
		dirs = append(dirs, filepath.Join(home, ".claude"))
	case "gemini":
		dirs = append(dirs, filepath.Join(home, ".gemini"))
	case "opencode":
		dirs = append(dirs,
			filepath.Join(home, ".opencode"),
			filepath.Join(home, ".config", "opencode"),
			filepath.Join(home, ".local", "share", "opencode"),
			filepath.Join(home, ".local", "state", "opencode"),
		)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if !seen[dir] {
			seen[dir] = true
			out = append(out, dir)
		}
	}
	return out
}

func workerStateFiles(agent string) []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	home = canonicalWorkerPath(home)
	switch agent {
	case "claude":
		return []string{filepath.Join(home, ".claude.json")}
	}
	return nil
}

func writeWorkerSandboxProfile(project, worktree, id string) (string, error) {
	project = canonicalWorkerPath(absPath(project))
	worktree = canonicalWorkerPath(worktree)
	gitDir, err := workerGitDir(worktree)
	if err != nil {
		return "", err
	}
	home := canonicalWorkerPath(homeDir())

	denied := map[string]bool{project: true, home: true}
	for _, raw := range loadProjects() {
		if resolved := canonicalWorkerPath(expandPath(raw)); resolved != "" {
			denied[resolved] = true
		}
	}
	roots := make([]string, 0, len(denied))
	for root := range denied {
		if root != "" {
			roots = append(roots, root)
		}
	}
	sort.Strings(roots)

	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n")
	for _, root := range roots {
		fmt.Fprintf(&b, "(deny file-write* (subpath %s))\n", sbplString(root))
	}
	// The Worker must never be able to add persistence points that run
	// outside the task sandbox.
	if userHome, err := os.UserHomeDir(); err == nil && userHome != "" {
		userHome = canonicalWorkerPath(userHome)
		shellFiles := []string{
			".zshrc", ".zshenv", ".zprofile", ".zlogin",
			".bashrc", ".bash_profile", ".bash_login", ".profile",
			".config/fish/config.fish",
		}
		for _, rel := range shellFiles {
			fmt.Fprintf(&b, "(deny file-write* (literal %s))\n",
				sbplString(filepath.Join(userHome, rel)))
		}
		for _, rel := range []string{".local/bin", "Library/LaunchAgents"} {
			fmt.Fprintf(&b, "(deny file-write* (subpath %s))\n",
				sbplString(filepath.Join(userHome, rel)))
		}
		// Local credentials are not part of a coding task.
		for _, rel := range []string{".ssh", ".aws", ".config/gcloud", ".azure", ".docker", ".kube", ".gnupg", ".config/gh", ".config/hub"} {
			fmt.Fprintf(&b, "(deny file-read* (subpath %s))\n",
				sbplString(filepath.Join(userHome, rel)))
		}
		for _, rel := range []string{".netrc", ".npmrc", ".pypirc", ".git-credentials"} {
			fmt.Fprintf(&b, "(deny file-read* (literal %s))\n",
				sbplString(filepath.Join(userHome, rel)))
		}
	}
	// MuserQuest state, project state and other registered projects are
	// not readable by Workers. The task worktree and its Git directory
	// are restored below.
	for _, root := range roots {
		fmt.Fprintf(&b, "(deny file-read* (subpath %s))\n", sbplString(root))
	}
	// More specific allow rules must follow deny rules.
	fmt.Fprintf(&b, "(allow file-read* (subpath %s))\n", sbplString(filepath.Join(project, ".git")))
	fmt.Fprintf(&b, "(allow file-read* (subpath %s))\n", sbplString(worktree))
	fmt.Fprintf(&b, "(allow file-read* (subpath %s))\n", sbplString(gitDir))
	fmt.Fprintf(&b, "(allow file-write* (subpath %s))\n", sbplString(worktree))
	fmt.Fprintf(&b, "(allow file-write* (subpath %s))\n", sbplString(gitDir))

	dir := filepath.Join(dirsFor(project).base, "sandbox")
	if err := ensureStateBase(project); err != nil {
		return "", err
	}
	if err := ensureStateDir(dir, 0o700, true); err != nil {
		return "", err
	}
	path := filepath.Join(dir, id+".sb")
	if err := writeStateFile(path, []byte(b.String()), 0o600); err != nil {
		return "", err
	}
	return path, nil
}
