//go:build !windows

package main

import "os"

// stdinIsTTY rejects /dev/null as well as pipes and regular files.
// exec.Command uses /dev/null when Stdin is nil; /dev/null is a character
// device, so ModeCharDevice alone would incorrectly enable prompts in
// scripts and tests.
func stdinIsTTY() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if nullInfo, err := os.Stat(os.DevNull); err == nil && os.SameFile(info, nullInfo) {
		return false
	}
	return true
}
