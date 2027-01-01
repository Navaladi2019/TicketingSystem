package oidc

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// link makes a symbolic link. Windows needs a privilege for it that a developer
// may lack; CI runs on Linux, where it never skips.
func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("no right to make links: %v", err)
		}
		t.Fatal(err)
	}
}

func opened(t *testing.T, dir string) Secrets {
	t.Helper()
	s, err := OpenSecrets(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSecretContent(t *testing.T) {
	t.Parallel()
	dir, a, b := t.TempDir(), uuid.New(), uuid.New()
	s := opened(t, dir)
	in := func(name string) string { return filepath.Join(dir, a.String(), name) }
	write(t, in("plain"), "one")
	write(t, in("lines"), " one two \r\n\n")
	write(t, in("longest"), strings.Repeat("x", maxSecretBytes))
	write(t, in("too-long"), strings.Repeat("x", maxSecretBytes+1))
	write(t, in("empty"), "")
	write(t, in("only-lines"), "\n\n")
	write(t, filepath.Join(dir, b.String(), "of-b"), "secret of b")
	if err := os.Mkdir(in("folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"plain": "one", "lines": " one two ", "longest": strings.Repeat("x", maxSecretBytes),
		"too-long": "", "empty": "", "only-lines": "", "folder": "", "missing": "", "of-b": "",
		"../" + b.String() + "/of-b": "", "..": "", ".": "",
	} {
		got, err := s.read(a, name)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "xxx") {
			t.Errorf("%s: the error holds the content", name)
		}
	}
	// A new file needs no restart.
	write(t, in("later"), "two")
	if got, err := s.read(a, "later"); err != nil || got != "two" {
		t.Errorf("later = %q, %v", got, err)
	}
}

// The API accepts names with dots, never one that leads elsewhere; a link must
// not either (decided by Security on TICK-1506).
func TestSecretOfAnotherTenant(t *testing.T) {
	t.Parallel()
	dir, a, b := t.TempDir(), uuid.New(), uuid.New()
	s := opened(t, dir)
	write(t, filepath.Join(dir, b.String(), "key"), "secret of b")
	write(t, filepath.Join(dir, a.String(), "own"), "secret of a")

	t.Run("a link to a file of B", func(t *testing.T) {
		link(t, filepath.Join("..", b.String(), "key"), filepath.Join(dir, a.String(), "key"))
		if got, err := s.read(a, "key"); err == nil {
			t.Errorf("read %q", got)
		}
	})
	t.Run("a folder that is a link to B's", func(t *testing.T) {
		c := uuid.New()
		link(t, b.String(), filepath.Join(dir, c.String()))
		if got, err := s.read(c, "key"); err == nil {
			t.Errorf("read %q", got)
		}
	})
	t.Run("a link inside the folder", func(t *testing.T) {
		link(t, "own", filepath.Join(dir, a.String(), "alias"))
		if got, err := s.read(a, "alias"); err != nil || got != "secret of a" {
			t.Errorf("read %q, %v", got, err)
		}
	})
}

func TestSecretsDirectory(t *testing.T) {
	t.Parallel()
	if _, err := OpenSecrets(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing directory was accepted")
	}
	file := filepath.Join(t.TempDir(), "file")
	write(t, file, "x")
	if _, err := OpenSecrets(file); err == nil {
		t.Error("a file was accepted")
	}
	if _, err := opened(t, "").read(uuid.New(), "key"); !errors.Is(err, errNoSecretsDir) {
		t.Errorf("no directory: %v", err)
	}
}
