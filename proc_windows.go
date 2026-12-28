//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"syscall"
)

// Workers get their own process group so `cancel` can terminate the tree.
// NOTE: Windows paths are CI-compiled/tested only, not yet verified on a
// real Windows machine.
func setProcessGroup(cmd *exec.Cmd) {
	const createNewProcessGroup = 0x00000200
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup}
}

// killProcessGroup terminates the worker tree via taskkill /T. Only ever
// called with a PID MuserQuest itself recorded for a running task.
func killProcessGroup(pid int, force bool) error {
	args := []string{"/PID", strconv.Itoa(pid), "/T"}
	if force {
		args = append(args, "/F")
	}
	return exec.Command("taskkill", args...).Run()
}
