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

func TestRealMain(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	out := filepath.Join(root, "out")
	write(t, out, "index.html", good)
	var so, se bytes.Buffer
	if c := realMain([]string{"-dist", filepath.Join(root, "none"), "-out", out}, &so, &se); c != 0 {
		t.Errorf("placeholder only: exit %d, %s", c, se.String())
	}
	se.Reset()
	if c := realMain([]string{"-out", filepath.Join(root, "empty-out")}, &so, &se); c != 1 || !strings.Contains(se.String(), "console:embed:") {
		t.Errorf("missing bundle: exit %d, %q", c, se.String())
	}
	if c := realMain([]string{"-nope"}, &so, &se); c != 2 {
		t.Errorf("bad flag: exit %d", c)
	}
}

func TestUnreadableOutAndDistFail(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dist := filepath.Join(root, "dist")
	write(t, dist, "index.html", good)
	// out does not exist: nothing to empty, a clear error.
	if err := run(dist, filepath.Join(root, "missing-out"), &bytes.Buffer{}); err == nil {
		t.Error("missing out dir: err = nil")
	}
	// out is a file: it cannot be listed.
	f := filepath.Join(root, "file")
	write(t, root, "file", "x")
	if err := run(dist, f, &bytes.Buffer{}); err == nil {
		t.Error("out is a file: err = nil")
	}
	// dist is a file, not a directory: Stat succeeds, the check refuses it.
	if err := run(f, filepath.Join(root, "o"), &bytes.Buffer{}); err == nil {
		t.Error("dist is a file: err = nil")
	}
	// A name inside dist the OS refuses to create under out.
	out := filepath.Join(root, "out2")
	write(t, out, "index.html", good)
	write(t, dist, "sub/a.js", "x")
	write(t, out, "sub", "a file where a directory must go") // removed first, so this is fine
	if err := run(dist, out, &bytes.Buffer{}); err != nil {
		t.Errorf("a stale file in the way is replaced: %v", err)
	}
}

// TICK-1378: -check-hashed turns red on an asset whose name lost its content hash.
func TestCheckHashed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		files []string
		code  int
	}{
		{"every asset hashed", []string{"assets/index-AbC_12-x.js", "assets/inter-12345678.woff2"}, 0},
		{"an unhashed asset", []string{"assets/index-AbC_12-x.js", "assets/index.js"}, 1},
		{"a nine-character hash (another hash shape)", []string{"assets/index-123456789.js"}, 1},
		{"a nested asset", []string{"assets/fonts/inter-12345678.woff2"}, 1},
		{"no assets directory", nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dist := t.TempDir()
			write(t, dist, "index.html", good)
			for _, f := range tc.files {
				write(t, dist, f, "x")
			}
			var stderr bytes.Buffer
			if code := realMain([]string{"-check-hashed", "-dist", dist}, &bytes.Buffer{}, &stderr); code != tc.code {
				t.Errorf("exit %d, want %d (%s)", code, tc.code, stderr.String())
			}
		})
	}
}
