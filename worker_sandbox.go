package main

// macOS Worker and acceptance-command write containment.
//
// Workers and their acceptance commands are not trusted PM writers. On
// macOS sandbox-exec can enforce that neither may write to MuserQuest
// project state, another registered project, or the global MuserQuest
// home. Both keep normal write access to the worktree and its private
// Git dir, and otherwise inherit the user's normal environment. This is
// targeted containment, not a complete desktop sandbox: non-MuserQuest
// files outside these roots remain writable.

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
	ProfilePath    string
	DisabledReason string
}

func (s *workerSandbox) wrap(exe string) (string, []string) {
	if s == nil || s.ProfilePath == "" {
		return exe, nil
	}
	return s.Launcher, []string{"-f", s.ProfilePath, exe}
}

func (s *workerSandbox) description() string {
	if s == nil || s.ProfilePath == "" {
		reason := "disabled"
		if s != nil && s.DisabledReason != "" {
			reason += " (" + s.DisabledReason + ")"
		}
		return reason
	}
	return "macos-sandbox-exec enabled"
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

func sbplString(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	value = strings.ReplaceAll(value, "\r", `\r`)
	return `"` + value + `"`
}

// codexExternalSandboxArgs disables Codex's own workspace-write sandbox
// when MuserQuest has already wrapped the process with macOS containment.
// Nested seatbelt sandboxes fail, and Codex explicitly supports running
// under an external sandbox.
func codexExternalSandboxArgs(cmd []string) []string {
	out := append([]string{}, cmd...)
	for i := 1; i+1 < len(out); i++ {
		if (out[i] == "--sandbox" || out[i] == "-s") && out[i+1] == "workspace-write" {
			out[i+1] = "danger-full-access"
		}
	}
	return out
}

func prepareWorkerSandbox(project, worktree, id, agent string, cfg jsonMap) (*workerSandbox, error) {
	mode := strings.ToLower(strings.TrimSpace(getString(cfg, "worker_sandbox", "auto")))
	if mode == "" {
		mode = "auto"
	}
	switch mode {
	case "off":
		return &workerSandbox{Mode: "off", DisabledReason: "worker_sandbox=off"}, nil
	case "auto", "macos-sandbox-exec":
	default:
		return nil, fmt.Errorf("worker_sandbox 只能是 auto、off 或 macos-sandbox-exec，当前为 %q", mode)
	}
	if mode == "auto" {
		switch agent {
		case "codex", "opencode":
			// These built-in Workers have been verified with external
			// macOS containment. Other integrations can opt in explicitly.
		default:
			return &workerSandbox{
				Mode: "off", DisabledReason: "auto containment only for codex/opencode",
			}, nil
		}
	}
	if runtime.GOOS != "darwin" {
		if mode == "macos-sandbox-exec" {
			return nil, fmt.Errorf("worker_sandbox=macos-sandbox-exec 只在 macOS 可用")
		}
		return &workerSandbox{Mode: "off", DisabledReason: "not macOS"}, nil
	}
	launcher, err := exec.LookPath("sandbox-exec")
	if err != nil {
		if mode == "macos-sandbox-exec" {
			return nil, fmt.Errorf("找不到 sandbox-exec，无法启用 worker_sandbox=macos-sandbox-exec")
		}
		return &workerSandbox{Mode: "off", DisabledReason: "sandbox-exec unavailable"}, nil
	}
	profilePath, err := writeWorkerSandboxProfile(project, worktree, id)
	if err != nil {
		return nil, err
	}
	return &workerSandbox{
		Mode: "macos-sandbox-exec", Launcher: launcher, ProfilePath: profilePath,
	}, nil
}

func writeWorkerSandboxProfile(project, worktree, id string) (string, error) {
	project = canonicalWorkerPath(absPath(project))
	worktree = canonicalWorkerPath(worktree)
	gitDir := strings.TrimSpace(git(worktree, 30*time.Second, "rev-parse", "--absolute-git-dir").stdout)
	if gitDir == "" {
		return "", fmt.Errorf("无法确定任务 worktree 的 Git 目录")
	}
	gitDir = canonicalWorkerPath(gitDir)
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
	// outside the task sandbox. Keep normal caches/config writable, but
	// protect shell startup files and the per-user executable directory.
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
	}
	// MuserQuest's own home contains API/SMTP credentials and project
	// registries. Keep reads of that tree out of the Worker.
	fmt.Fprintf(&b, "(deny file-read* (subpath %s))\n", sbplString(home))
	// More specific allow rules must follow deny rules. The Worker must
	// still read and write its task worktree and private Git directory
	// even when the project lives below MUSERQUEST_HOME.
	fmt.Fprintf(&b, "(allow file-read* (subpath %s))\n", sbplString(worktree))
	fmt.Fprintf(&b, "(allow file-read* (subpath %s))\n", sbplString(gitDir))
	// More specific allow rules must follow the broad deny rules: the
	// sandbox language uses the last matching rule for these paths.
	fmt.Fprintf(&b, "(allow file-write* (subpath %s))\n", sbplString(worktree))
	fmt.Fprintf(&b, "(allow file-write* (subpath %s))\n", sbplString(gitDir))

	dir := filepath.Join(dirsFor(project).base, "sandbox")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, id+".sb")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return "", err
	}
	return path, nil
}
