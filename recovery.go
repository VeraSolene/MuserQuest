package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// recoverInterruptedTasks turns running/ records left by a dead Bridge into
// terminal results. It never kills a process and never requeues work
// automatically: worktrees and logs stay available for inspection.
//
// A task is skipped when its Bridge PID is alive (for example another
// daemon or a concurrent run-once) or when its Worker PID is still alive
// (marking it now would race with worktree writes).
func recoverInterruptedTasks(project string) int {
	dirs, err := ensureProjectDirs(project)
	if err != nil {
		fmt.Fprintf(os.Stderr, tr("无法检查项目状态目录 %s：%v\n"), project, err)
		return 0
	}
	running, _ := filepath.Glob(filepath.Join(dirs.running, "*.json"))
	sort.Strings(running)
	recovered := 0
	for _, path := range running {
		id := strings.TrimSuffix(filepath.Base(path), ".json")
		if !validTaskID(id) {
			continue
		}
		if _, ok := loadResultMap(project, id); ok {
			// The Bridge crashed after writing the result but before
			// removing the running record. The result is authoritative.
			_ = os.Remove(path)
			_ = os.Remove(cancelFlagPath(project, id))
			continue
		}
		task, _ := readJSON(path, jsonMap{}).(jsonMap)
		if getString(task, "id", "") == "" {
			task["id"] = id
		}
		bridgePID, _ := toInt(task["bridge_pid"])
		workerPID, _ := toInt(task["worker_pid"])
		if bridgePID > 0 && processAlive(bridgePID) {
			continue
		}
		// Older running records have no bridge_pid. Give a just-created
		// one a short grace period so a concurrent reader cannot mark a
		// task that its Bridge is only starting.
		if bridgePID <= 0 {
			if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) < 30*time.Second {
				continue
			}
		}
		if workerPID > 0 && processAlive(workerPID) {
			continue
		}
		status := "interrupted"
		note := tr("Bridge 在任务完成前退出或系统重启；任务未完成，工作树与日志已保留")
		if fileExists(cancelFlagPath(project, id)) {
			status = "cancelled"
			note = tr("已取消（Bridge 重启后恢复）")
		}
		result := interruptedResult(project, task, status, note)
		if err := writeJSON(filepath.Join(dirs.results, id+".json"), result); err != nil {
			fmt.Fprintf(os.Stderr, tr("无法写入中断任务结果 %s：%v\n"), id, err)
			continue
		}
		recordEvent(project, id, "running", status, note)
		writeReviewPacket(project, task, result)
		writePMStatus(project)
		notifyCallback(project, task, result)
		_ = os.Remove(path)
		_ = os.Remove(cancelFlagPath(project, id))
		fmt.Fprintf(os.Stderr, tr("任务 %s 已标记为 %s（Bridge 重启恢复）\n"), id, status)
		recovered++
	}
	return recovered
}

// interruptedResult builds the same result shape as executeTask for a
// task that no longer has a live owner.
func interruptedResult(project string, task jsonMap, status, note string) taskResult {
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
		StartedAt:  getString(task, "started_at", ""), Status: status,
		Acceptance: []acceptanceResult{}, ChangedFiles: []string{},
		Log: filepath.Join(dirs.logs, id+".log"), AllowedPaths: orEmpty(allowed),
		Forbidden: orEmpty(forbidden), Prompt: getString(task, "prompt", ""),
		AcceptanceCommands: acceptance, DependsOn: deps,
		ReworkOf: getString(task, "rework_of", ""),
		Error:    note, FinishedAt: now(),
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
		_ = writeStateFile(result.Log, []byte(note+"\n"), 0o644)
	}
	return result
}
