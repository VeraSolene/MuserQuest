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

// processAlive reports whether a PID currently exists. The limited-info
// access right is enough to query the exit code without changing the
// process. GetExitCodeProcess returns STILL_ACTIVE while it is running.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	const (
		processQueryLimitedInformation = 0x1000
		stillActive                    = 259
	)
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}
