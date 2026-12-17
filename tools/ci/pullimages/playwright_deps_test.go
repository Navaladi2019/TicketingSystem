package pullimages

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TICK-1472: a slow Ubuntu download is stopped and tried again, only ever as a
// download, and never fails the run.
func TestPlaywrightDepsDownloadIsBounded(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	// The fakes: npx lists two missing packages as Playwright 1.65 does, sudo runs
	// its arguments, and apt-get install hangs the first $FAKE_HANG times.
	fakes := map[string]string{
		"npx": `#!/bin/sh
printf 'npx %s\n' "$*" >>"$FAKE_LOG"
[ -z "$FAKE_NONE" ] || { echo "All system dependencies are installed."; exit 0; }
printf 'Missing system dependencies (2):\n  libgtk-4-1\n  libstdc++6\n'
exit 1
`,
		"sudo": "#!/bin/sh\nexec \"$@\"\n",
		"apt-get": `#!/bin/sh
printf 'apt-get %s\n' "$*" >>"$FAKE_LOG"
[ "$1" = install ] || exit 0
n=$(grep -c '^apt-get install' "$FAKE_LOG")
[ "$n" -gt "$FAKE_HANG" ] || exec sleep 30
`,
	}
	for _, c := range []struct {
		name, hang, none string
		installs         int
		says             string
	}{
		{"first try", "0", "", 1, "packages downloaded (try 1 of 2)"},
		{"one slow try", "1", "", 2, "packages downloaded (try 2 of 2)"},
		{"always slow", "9", "", 2, "the browser install downloads the rest"},
		{"nothing missing", "0", "1", 0, "no missing package listed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range fakes {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			log := filepath.Join(dir, "calls")
			cmd := exec.CommandContext(t.Context(), sh, "scripts/ci/playwright-deps.sh", "firefox", "webkit")
			cmd.Dir = repo
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"FAKE_LOG="+filepath.ToSlash(log), "FAKE_HANG="+c.hang, "FAKE_NONE="+c.none,
				"PW_DEPS_ATTEMPTS=2", "PW_DEPS_TIMEOUT=2")
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), c.says) {
				t.Errorf("%v, want exit 0 and %q\n%s", err, c.says, out)
			}
			b, _ := os.ReadFile(log)
			if !strings.Contains(string(b), "npx playwright install-deps --dry-run firefox webkit\n") {
				t.Errorf("packages not read from Playwright:\n%s", b)
			}
			const want = "apt-get install -y -qq --no-install-recommends --download-only libgtk-4-1 libstdc++6\n"
			if n := strings.Count(string(b), want); n != c.installs || strings.Count(string(b), "apt-get install") != n {
				t.Errorf("%d download-only installs, want %d and no other\n%s", n, c.installs, b)
			}
		})
	}
}
