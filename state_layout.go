package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// ensureStateBase verifies that the project's .muserquest directory is a
// real directory, not a symlink or another non-directory object. A
// repository or an unsandboxed Worker must never be able to turn writes
// to local MuserQuest state into writes outside the project.
func ensureStateBase(project string) error {
	base := dirsFor(project).base
	info, err := os.Lstat(base)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf(tr("拒绝使用符号链接状态目录：%s"), base)
		}
		if !info.IsDir() {
			return fmt.Errorf(tr("状态路径不是目录：%s"), base)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf(tr("无法检查状态目录 %s：%w"), base, err)
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return fmt.Errorf(tr("无法创建状态目录 %s：%w"), base, err)
	}
	return nil
}

// ensureStateDir checks one state subdirectory. The parent must already
// have been verified. Creating a missing directory is a single Mkdir so
// no unverified path component is traversed.
func ensureStateDir(path string, perm os.FileMode, create bool) error {
	info, err := os.Lstat(path)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf(tr("拒绝使用符号链接状态目录：%s"), path)
		}
		if !info.IsDir() {
			return fmt.Errorf(tr("状态路径不是目录：%s"), path)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf(tr("无法检查状态目录 %s：%w"), path, err)
	}
	if !create {
		return nil
	}
	if err := os.Mkdir(path, perm); err != nil {
		return fmt.Errorf(tr("无法创建状态目录 %s：%w"), path, err)
	}
	return nil
}

// isRealDir reports whether path is an existing directory and not a
// symlink. Callers use it before treating a worktree/state path as
// something that may be inspected.
func isRealDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

// validateProjectStateLayout is the read-only counterpart used by
// commands such as monitor. Missing directories are fine; existing
// symlinked or non-directory state paths are rejected.
func validateProjectStateLayout(project string) error {
	base := dirsFor(project).base
	info, err := os.Lstat(base)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf(tr("无法检查状态目录 %s：%w"), base, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf(tr("拒绝使用符号链接状态目录：%s"), base)
	}
	if !info.IsDir() {
		return fmt.Errorf(tr("状态路径不是目录：%s"), base)
	}
	for _, rel := range []string{
		"queue", "running", "results", "logs", "worktrees", "callbacks",
		"sandbox", "pm",
		"pm/requests", "pm/processing", "pm/processed", "pm/responses", "pm/reviews",
	} {
		if err := ensureStateDir(filepath.Join(base, rel), 0o755, false); err != nil {
			return err
		}
	}
	for _, rel := range []string{
		"config.json", "events.jsonl", "pm/status.json", "pm/models.json",
	} {
		if err := ensureStateFile(filepath.Join(base, rel)); err != nil {
			return err
		}
	}
	return nil
}

// ensureStateFile rejects a symlink or other non-regular object before a
// state file is opened for append/truncate. Atomic writeJSON callers
// replace the final path by rename and do not need this check for the
// target file itself, but their parent directory is still validated.
func ensureStateFile(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf(tr("无法检查状态文件 %s：%w"), path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf(tr("拒绝使用符号链接状态文件：%s"), path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf(tr("状态文件不是普通文件：%s"), path)
	}
	return nil
}

func writeStateFile(path string, data []byte, perm os.FileMode) error {
	if err := ensureStateFile(path); err != nil {
		return err
	}
	return os.WriteFile(path, data, perm)
}

func openStateFile(path string, flag int, perm os.FileMode) (*os.File, error) {
	if err := ensureStateFile(path); err != nil {
		return nil, err
	}
	return os.OpenFile(path, flag, perm)
}
