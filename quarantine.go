package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type quarantineEntry struct {
	path    string
	name    string
	kind    string
	label   string
	modTime time.Time
}

func quarantineEntries(project string) []quarantineEntry {
	specs := []struct {
		prefix, kind, label string
	}{
		{".muserquest.imported-", "imported", "完整导入状态"},
		{".muserquest.quarantine-", "tracked", "仓库跟踪的运行时文件"},
		{".muserquest.replaced-", "replaced", "恢复前的当前状态"},
	}
	var out []quarantineEntry
	for _, spec := range specs {
		matches, _ := filepath.Glob(filepath.Join(project, spec.prefix+"*"))
		for _, path := range matches {
			info, err := os.Lstat(path)
			if err != nil {
				continue
			}
			out = append(out, quarantineEntry{
				path: path, name: filepath.Base(path), kind: spec.kind,
				label: spec.label, modTime: info.ModTime(),
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].modTime.Equal(out[j].modTime) {
			return out[i].name > out[j].name
		}
		return out[i].modTime.After(out[j].modTime)
	})
	return out
}

func cmdQuarantineList(project string) int {
	project = absPath(project)
	if info, err := os.Stat(project); err != nil || !info.IsDir() {
		fmt.Println("项目目录不存在：", project)
		return 1
	}
	entries := quarantineEntries(project)
	if len(entries) == 0 {
		fmt.Println("没有隔离项。")
		return 0
	}
	fmt.Printf("项目：%s\n隔离项：%d\n", project, len(entries))
	for _, entry := range entries {
		fmt.Printf("  %s  [%s]  %s\n", entry.name, entry.label,
			entry.modTime.Local().Format("2006-01-02 15:04:05"))
	}
	fmt.Println("隔离目录与当前 .muserquest 分开，Bridge 不会读取其中的任务或请求。")
	return 0
}

func cmdQuarantineClean(project string, yes bool) int {
	project = absPath(project)
	entries := quarantineEntries(project)
	if len(entries) == 0 {
		fmt.Println("没有隔离项。")
		return 0
	}
	if !yes {
		fmt.Printf("将删除 %d 个隔离项及其中的 worktree/日志。确认删除请加 --yes。\n", len(entries))
		return 2
	}
	failed := false
	for _, entry := range entries {
		if err := os.RemoveAll(entry.path); err != nil {
			fmt.Printf("删除失败：%s：%v\n", entry.path, err)
			failed = true
			continue
		}
		fmt.Println("已删除隔离项：", entry.name)
	}
	if failed {
		return 1
	}
	return 0
}

func cmdQuarantineRestore(project, name string, yes bool) int {
	project = absPath(project)
	if name == "" || filepath.Base(name) != name ||
		strings.ContainsAny(name, `/\`) || !strings.HasPrefix(name, ".muserquest.imported-") {
		fmt.Println("只能恢复 .muserquest.imported-<时间> 这种完整导入状态；仓库跟踪文件的隔离项请手动检查。")
		return 2
	}
	backup := filepath.Join(project, name)
	info, err := os.Lstat(backup)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		fmt.Println("找不到可恢复的完整导入状态：", backup)
		return 1
	}
	dirs := dirsFor(project)
	if running := listTaskFiles(dirs.running); len(running) > 0 {
		fmt.Println("项目中还有运行中的任务；请先停止 Bridge 并取消或等待任务结束，再恢复状态。")
		return 1
	}
	if processing := listTaskFiles(pmProcessingDir(project)); len(processing) > 0 {
		fmt.Println("项目中还有正在处理的 PM 请求；请先停止 Bridge 并等待处理完成，再恢复状态。")
		return 1
	}
	if !yes {
		fmt.Printf("将用 %s 替换当前 .muserquest；当前状态会另存为 .muserquest.replaced-<时间>。确认请加 --yes。\n", name)
		return 2
	}
	base := dirs.base
	replaced := ""
	if _, err := os.Lstat(base); err == nil {
		replaced, err = uniqueProjectSibling(project, ".muserquest.replaced-")
		if err != nil {
			fmt.Println(err)
			return 1
		}
		if err := os.Rename(base, replaced); err != nil {
			fmt.Println("无法移开当前状态：", err)
			return 1
		}
		writeQuarantineIgnore(replaced)
	} else if !os.IsNotExist(err) {
		fmt.Println("无法检查当前状态：", err)
		return 1
	}
	if err := os.Rename(backup, base); err != nil {
		if replaced != "" {
			_ = os.Rename(replaced, base)
		}
		fmt.Println("恢复失败：", err)
		return 1
	}
	ensureGitignore(project)
	ensureStateGitignore(project)
	registerProject(project)
	fmt.Printf("已恢复 %s 为当前项目状态。\n", name)
	if replaced != "" {
		fmt.Println("原状态已保留在：", replaced)
	}
	fmt.Println("恢复的状态会按当前安全规则加载；请确认来源可信，并检查其中的配置、队列和 PM 请求。")
	return 0
}
