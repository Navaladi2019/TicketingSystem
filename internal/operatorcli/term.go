package operatorcli

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
)

// readLineRaw reads bytes up to a newline, one at a time, so nothing past the
// line is consumed from the terminal.
func readLineRaw(r io.Reader) (string, error) {
	var sb strings.Builder
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				break
			}
			sb.WriteByte(b[0])
		}
		if err != nil {
			if errors.Is(err, io.EOF) && sb.Len() > 0 {
				break
			}
			return "", err
		}
	}
	return strings.TrimRight(sb.String(), "\r"), nil
}

// readLineCtx is readLineRaw that returns when ctx ends. The read itself
// cannot be interrupted, so it is left to the exit of the process.
func readLineCtx(ctx context.Context, r io.Reader) (string, error) {
	type res struct {
		s   string
		err error
	}
	ch := make(chan res, 1)
	go func() {
		s, err := readLineRaw(r)
		ch <- res{s, err}
	}()
	select {
	case v := <-ch:
		return v.s, v.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// osTerminal is the real terminal: standard input.
type osTerminal struct{}

func (osTerminal) Interactive() bool { return isTerminal(os.Stdin) }

// ReadSecret reads a line with echo off. When ctx ends (Ctrl-C) it returns at
// once and turns echo back on, without waiting for Enter.
func (osTerminal) ReadSecret(ctx context.Context) (string, error) {
	restore, err := noEcho(os.Stdin)
	if err != nil {
		return "", err
	}
	defer restore()
	return readLineCtx(ctx, os.Stdin)
}
