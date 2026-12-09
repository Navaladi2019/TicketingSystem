package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const good = `<meta property="csp-nonce">`

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCopiesDistReplacingTheEmbedDir(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dist, out := filepath.Join(root, "dist"), filepath.Join(root, "out")
	write(t, dist, "index.html", good)
	write(t, dist, "assets/app-12345678.js", "js")
	write(t, out, "index.html", "<old>")
	write(t, out, "stale.js", "old")
	if err := run(dist, out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "assets/app-12345678.js")); string(b) != "js" {
		t.Errorf("asset not copied: %q", b)
	}
	if _, err := os.Stat(filepath.Join(out, "stale.js")); err == nil {
		t.Error("stale file kept")
	}
}

func TestNoDistKeepsThePlaceholderAndStillChecks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	out := filepath.Join(root, "out")
	write(t, out, "index.html", good)
	if err := run(filepath.Join(root, "nodist"), out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	// No dist and no valid placeholder: a build error, not an empty site.
	write(t, out, "index.html", "<html></html>")
	if err := run(filepath.Join(root, "nodist"), out, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "csp-nonce") {
		t.Errorf("missing meta: err = %v", err)
	}
	empty := filepath.Join(root, "empty")
	if err := os.Mkdir(empty, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := run(filepath.Join(root, "nodist"), empty, &bytes.Buffer{}); err == nil {
		t.Error("empty embed dir: err = nil")
	}
}

func TestInvalidDistIsRefusedBeforeAnythingIsRemoved(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]map[string]string{
		"empty dist":    {},
		"no meta":       {"index.html": "<html></html>"},
		"no index.html": {"a.js": "x"},
	} {
		root := t.TempDir()
		dist, out := filepath.Join(root, "dist"), filepath.Join(root, "out")
		if err := os.Mkdir(dist, 0o750); err != nil {
			t.Fatal(err)
		}
		for n, b := range files {
			write(t, dist, n, b)
		}
		write(t, out, "index.html", good)
		if err := run(dist, out, &bytes.Buffer{}); err == nil {
			t.Errorf("%s: err = nil", name)
		}
		if _, err := os.Stat(filepath.Join(out, "index.html")); err != nil {
			t.Errorf("%s: the embed dir was emptied", name)
		}
	}
}
