package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os/exec"
	"strconv"
	"time"
)

// local is the Machine for this computer's Docker.
type local struct {
	root    string
	environ []string
}

// Dir implements Machine.
func (l local) Dir() string { return l.root }

// Sync implements Machine: the files are already here.
func (local) Sync(context.Context, string, []string) error { return nil }

// Run implements Machine.
func (l local) Run(ctx context.Context, c Cmd) (string, error) {
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...) // #nosec G204 -- fixed docker subcommands
	cmd.Dir = l.root
	cmd.Env = append(append([]string{}, l.environ...), c.Env...)
	var buf bytes.Buffer
	var w io.Writer = &buf
	if c.Stream != nil {
		w = io.MultiWriter(&buf, c.Stream)
	}
	cmd.Stdout, cmd.Stderr = w, w
	err := cmd.Run()
	return buf.String(), err
}

// hostMachines hands out the machine for a lease.
type hostMachines struct {
	ib   *instabox
	root string
	env  []string
}

// Machine implements Host.
func (h hostMachines) Machine(account int, name string) Machine {
	if account == 0 {
		return local{root: h.root, environ: h.env}
	}
	return box{ib: h.ib, account: account, name: name}
}

// netOps looks at local ports.
type netOps struct{}

// Free implements NetOps: nothing listens on the loopback port.
func (netOps) Free(port int) bool {
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

// Listening implements NetOps.
func (netOps) Listening(port int) bool {
	c, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(context.Background(), "tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
