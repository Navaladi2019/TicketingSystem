package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// forwarder runs `instabox port-forward` as a detached process that outlives
// this one; its pid goes into the lease and its output into a log file.
type forwarder struct {
	ib     *instabox
	logDir string
	net    NetOps
}

// Start implements Forwarder.
func (f forwarder) Start(ctx context.Context, account int, boxName string, pairs [][2]int, logName string) (int, string, error) {
	if err := os.MkdirAll(f.logDir, 0o700); err != nil {
		return 0, "", err
	}
	logf, err := os.OpenFile(filepath.Join(f.logDir, logName+"-forward.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 -- the developer's own log dir
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = logf.Close() }()
	args := []string{"port-forward", boxName}
	for _, p := range pairs {
		args = append(args, strconv.Itoa(p[0])+":"+strconv.Itoa(p[1]))
	}
	// WithoutCancel: the forward must outlive this run, not die with its context.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), f.ib.cli[0], append(append([]string{}, f.ib.cli[1:]...), args...)...) // #nosec G204 -- fixed subcommand
	cmd.Env = f.ib.childEnv(account)
	cmd.Stdout, cmd.Stderr = logf, logf
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return 0, "", err
	}
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }() // reap it: a zombie would still look alive
	start := processStart(pid)
	for _, p := range pairs {
		if err := f.waitListening(ctx, p[0]); err != nil {
			f.Stop(pid, start)
			return 0, "", fmt.Errorf("port-forward %s: %w (see %s)", boxName, err, filepath.Join(f.logDir, logName+"-forward.log"))
		}
	}
	return pid, start, nil
}

func (f forwarder) waitListening(ctx context.Context, port int) error {
	deadline := time.Now().Add(90 * time.Second)
	for !f.net.Listening(port) {
		if time.Now().After(deadline) {
			return fmt.Errorf("localhost:%d is not listening after 90s", port)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return nil
}

// Alive implements Forwarder.
func (forwarder) Alive(pid int, start string) bool {
	return pid > 0 && start != "" && processStart(pid) == start
}

// Stop implements Forwarder.
func (f forwarder) Stop(pid int, start string) {
	if f.Alive(pid, start) { // never a process that merely reuses the pid
		killTree(pid)
	}
}
