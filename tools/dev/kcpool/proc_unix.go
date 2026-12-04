//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// processStart is the start time of a running process, "" when there is none
// or it is a zombie (which kill(pid, 0) would report as alive).
func processStart(pid int) string {
	p := strconv.Itoa(pid)
	if b, err := os.ReadFile("/proc/" + p + "/stat"); err == nil { // #nosec G304 -- /proc/<pid>/stat of a pid // Linux, with or without procps
		_, rest, ok := strings.Cut(string(b), ") ")
		if f := strings.Fields(rest); ok && len(f) > 19 && f[0] != "Z" && f[0] != "X" {
			return f[19] // field 22: start time in ticks since boot
		}
		return ""
	}
	stat, err := exec.CommandContext(context.Background(), "ps", "-o", "stat=", "-p", p).Output() // #nosec G204 -- a pid
	if err != nil || strings.TrimSpace(string(stat)) == "" || strings.HasPrefix(strings.TrimSpace(string(stat)), "Z") {
		return ""
	}
	start, err := exec.CommandContext(context.Background(), "ps", "-o", "lstart=", "-p", p).Output() // #nosec G204 -- a pid
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(start))
}

// killTree ends the process group the detached forward leads.
func killTree(pid int) { _ = syscall.Kill(-pid, syscall.SIGTERM) }
