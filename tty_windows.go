//go:build windows

package main

import (
	"os"
	"syscall"
)

func stdinIsTTY() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	var mode uint32
	return syscall.GetConsoleMode(syscall.Stdin, &mode) == nil
}
