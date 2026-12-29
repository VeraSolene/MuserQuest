//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// Workers run in their own process group so `cancel` (and timeouts) can
// terminate the whole tree the agent spawned, not just the leader.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup signals the worker's process group. force=false sends
// SIGTERM (graceful), force=true sends SIGKILL. Only ever called with a
// PID MuserQuest itself recorded for a running task.
func killProcessGroup(pid int, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if err := syscall.Kill(-pid, sig); err != nil {
		// Group may already be gone; try the leader directly.
		return syscall.Kill(pid, sig)
	}
	return nil
}

// processAlive reports whether a PID currently exists. Signal 0 performs
// the permission/ existence check without delivering a signal.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
