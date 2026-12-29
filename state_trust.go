package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// isRegisteredProject reports whether project is already in this
// installation's project registry. A registered project is allowed to
// keep its local runtime state on re-init; an unknown directory with an
// existing .muserquest tree is treated as an untrusted import.
func isRegisteredProject(project string) bool {
	want := absPath(project)
	for _, raw := range loadProjects() {
		if absPath(raw) == want {
			return true
		}
	}
	return false
}

// isGitTracked reports whether rel is present in the project's Git index.
// Runtime state and project config that are tracked by a repository are
// repository-controlled input, not local user state.
func isGitTracked(project, rel string) bool {
	if !fileExists(filepath.Join(project, ".git")) {
		return false
	}
	rel = filepath.ToSlash(rel)
	p := git(project, 30*time.Second, "ls-files", "--error-unmatch", "--", rel)
	if p.code == 0 {
		return true
	}
	if p.err == nil && p.code == 1 {
		// git uses exit status 1 for "path is not in the index".
		return false
	}
	// Any other failure is ambiguous. Fail closed: treat the path as
	// repository-controlled rather than executing it or trusting config.
	return true
}

func projectConfigTracked(project string) bool {
	return isGitTracked(project, filepath.Join(".muserquest", "config.json"))
}

// quarantineImportedState moves a pre-existing .muserquest directory out
// of the way when importing a directory that this installation has never
// registered. The quarantine is a sibling directory so the old state is
// preserved for inspection but none of its config, tasks, results or PM
// requests can be consumed by the new project.
func quarantineImportedState(project string, trust bool) (string, error) {
	if trust || isRegisteredProject(project) {
		return "", nil
	}
	base := filepath.Join(project, ".muserquest")
	if _, err := os.Lstat(base); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	dest, err := uniqueProjectSibling(project, ".muserquest.imported-")
	if err != nil {
		return "", err
	}
	if err := os.Rename(base, dest); err != nil {
		return "", err
	}
	if info, err := os.Lstat(dest); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		_ = os.Chmod(dest, 0o700)
	}
	writeQuarantineIgnore(dest)
	return dest, nil
}

func uniqueProjectSibling(project, prefix string) (string, error) {
	stamp := time.Now().UTC().Format("20060102T150405Z")
	for i := 0; i < 1000; i++ {
		suffix := stamp
		if i > 0 {
			suffix = fmt.Sprintf("%s-%d", stamp, i)
		}
		candidate := filepath.Join(project, prefix+suffix)
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf(tr("无法为隔离目录生成唯一名称"))
}

// quarantineTrackedStateFile moves one repository-controlled runtime file
// into a local quarantine directory. It is used for queue tasks and PM
// requests that a repository force-added despite the generated ignore
// rules.
func quarantineTrackedStateFile(project, path, kind string) (string, error) {
	// Use a fresh sibling directory rather than a subdirectory of
	// .muserquest: a repository can commit .muserquest/quarantine as a
	// symlink and otherwise turn the move into an out-of-project write.
	root, err := uniqueProjectSibling(project, ".muserquest.quarantine-")
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, kind)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	writeQuarantineIgnore(root)
	name := filepath.Base(path)
	dest := filepath.Join(dir, name)
	for i := 1; ; i++ {
		if _, err := os.Lstat(dest); os.IsNotExist(err) {
			break
		}
		dest = filepath.Join(dir, fmt.Sprintf("%d-%s", i, name))
	}
	if err := os.Rename(path, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func stateQuarantineNotice(kind, dest string) string {
	return fmt.Sprintf(tr("已隔离仓库跟踪的%s：%s（不会执行）"), kind, dest)
}

// writeQuarantineIgnore keeps quarantined content out of Git even for
// projects whose root .gitignore predates these sibling directories.
// Only real directories are touched; a quarantined symlink is left alone.
func writeQuarantineIgnore(root string) {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	target := filepath.Join(root, ".gitignore")
	if existing, err := os.Lstat(target); err == nil && !existing.Mode().IsRegular() {
		return
	}
	_ = os.WriteFile(target, []byte("*\n"), 0o600)
}
