//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func processAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// killTree ends the process group the detached forward leads.
func killTree(pid int) { _ = syscall.Kill(-pid, syscall.SIGTERM) }
