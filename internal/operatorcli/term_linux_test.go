package operatorcli

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// openPTY opens a pseudo-terminal and makes its terminal end the process's
// standard input for the test. It returns both ends.
func openPTY(t *testing.T) (keyboard, tty *os.File) {
	t.Helper()
	keyboard, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}
	fd := int(keyboard.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatalf("unlock the pty: %v", err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatalf("pty number: %v", err)
	}
	tty, err = os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open the pty: %v", err)
	}
	old := os.Stdin
	os.Stdin = tty
	t.Cleanup(func() { os.Stdin = old; _ = keyboard.Close(); _ = tty.Close() })
	return keyboard, tty
}

func echoOn(t *testing.T, tty *os.File) bool {
	t.Helper()
	s, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatalf("read the terminal's mode: %v", err)
	}
	return s.Lflag&unix.ECHO != 0
}

func waitEchoOff(t *testing.T, tty *os.File) {
	t.Helper()
	for range 500 {
		if !echoOn(t, tty) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("echo was never turned off")
}

type secretResult struct {
	s   string
	err error
}

func readSecretAsync(ctx context.Context) <-chan secretResult {
	ch := make(chan secretResult, 1)
	go func() {
		s, err := osTerminal{}.ReadSecret(ctx)
		ch <- secretResult{s, err}
	}()
	return ch
}

func waitSecret(t *testing.T, ch <-chan secretResult) secretResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("ReadSecret did not return")
		return secretResult{}
	}
}

// On a real terminal a secret is read with echo off, and echo comes back.
func TestHiddenInputOnATerminal(t *testing.T) {
	keyboard, tty := openPTY(t)
	if !(osTerminal{}).Interactive() || !echoOn(t, tty) {
		t.Fatal("the pty is not an interactive terminal with echo on")
	}
	ch := readSecretAsync(t.Context())
	waitEchoOff(t, tty)
	if _, err := keyboard.WriteString(testPassword + "\n"); err != nil {
		t.Fatal(err)
	}
	if r := waitSecret(t, ch); r.err != nil || r.s != testPassword {
		t.Errorf("ReadSecret = %q, %v", r.s, r.err)
	}
	if !echoOn(t, tty) {
		t.Error("echo was left off")
	}
}

// Ctrl-C at a hidden prompt returns at once and leaves echo on.
func TestHiddenInputInterrupted(t *testing.T) {
	keyboard, tty := openPTY(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ch := readSecretAsync(ctx)
	waitEchoOff(t, tty)
	cancel()
	if r := waitSecret(t, ch); r.err == nil || r.s != "" {
		t.Errorf("ReadSecret = %q, %v; want an error", r.s, r.err)
	}
	if !echoOn(t, tty) {
		t.Error("echo was left off")
	}
	_, _ = keyboard.WriteString("\n") // ends the read left behind
}
