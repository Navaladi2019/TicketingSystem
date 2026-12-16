package isolation

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The console reads stay registered (CI-C9, CI-C13), and so does the browser
// canary with both red paths and the bundle check (CI-C5, TICK-1379).
func TestConsolePathsRegistered(t *testing.T) {
	paths := Paths()
	for _, name := range []string{PathPrincipals, PathCapabilities, PathGroups, PathCanaryWalk, PathCanaryMaskRemoved, PathCanaryNotLoaded, PathCanaryRecordFails, PathCanaryBundle, PathCanaryRealWalk, PathCanaryRealMaskRemoved, PathCanaryRoutes, PathCanaryRoutesRed, PathCanaryDownloads} {
		if !slices.ContainsFunc(paths, func(p Path) bool { return p.Name == name }) {
			t.Errorf("isolation registry has no path %q", name)
		}
	}
}

// TestBrowserPathsExist: every Browser path names a test("<title>", ...) of
// console/e2e/canary/*.spec.ts, the files the Playwright project canary runs.
// Renaming or deleting the test fails here (ci-unit) instead of leaving a
// registration that proves nothing.
var skipOrOnly = regexp.MustCompile(`\.(skip|fixme|only|fail)\s*\(`)

func TestBrowserPathsExist(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "console", "e2e", "canary", "*.spec.ts"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no spec in console/e2e/canary: %v", err)
	}
	var src strings.Builder
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	n := 0
	for _, p := range Paths() {
		if p.Browser == "" {
			continue
		}
		n++
		if p.Case != "CI-C5" {
			t.Errorf("path %q: a Browser path proves CI-C5, not %q", p.Name, p.Case)
		}
		if !strings.Contains(src.String(), "test("+strconv.Quote(p.Browser)+",") {
			t.Errorf("path %q: no test(%q, ...) in console/e2e/canary/*.spec.ts", p.Name, p.Browser)
		}
	}
	// No skip or focus anywhere in the canary specs: test.skip / test.fixme
	// (by title or conditional in a body), test.describe.skip / .fixme, and a
	// .only that would leave the other tests out of the run (CTO, TICK-1379).
	if m := skipOrOnly.FindAllString(src.String(), -1); len(m) > 0 {
		t.Errorf("console/e2e/canary/*.spec.ts skips or focuses tests: %q", m)
	}
	if n < 7 {
		t.Errorf("%d Browser paths, want the stub walk, its three red paths, the bundle check and the two real-stack tests", n)
	}
}
