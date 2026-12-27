//go:build unix

package oidc

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Opening a named pipe with no writer never returns, so it is never opened.
func TestSecretNamedPipe(t *testing.T) {
	t.Parallel()
	dir, a := t.TempDir(), uuid.New()
	write(t, filepath.Join(dir, a.String(), "plain"), "one")
	if err := syscall.Mkfifo(filepath.Join(dir, a.String(), "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := opened(t, dir)
	done := make(chan error, 1)
	go func() { _, err := s.read(a, "pipe"); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a named pipe was read")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the read hangs")
	}
}
