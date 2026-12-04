//go:build windows

package main

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
)

const (
	detachedProcess     = 0x00000008
	createNewProcGroup  = 0x00000200
	stillActive         = 259
	processQueryLimited = 0x1000
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | createNewProcGroup, HideWindow: true}
}

// processStart is the creation time of a running process, "" when there is none.
func processStart(pid int) string {
	h, err := syscall.OpenProcess(processQueryLimited, false, uint32(pid)) // #nosec G115 -- a pid
	if err != nil {
		return ""
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil || code != stillActive {
		return ""
	}
	var creation, exit, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return ""
	}
	return strconv.FormatInt(creation.Nanoseconds(), 10)
}

// killTree ends the process and its children (npx starts the CLI, which
// starts ssh).
func killTree(pid int) {
	_ = exec.CommandContext(context.Background(), "taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run() // #nosec G204 -- a pid
}
