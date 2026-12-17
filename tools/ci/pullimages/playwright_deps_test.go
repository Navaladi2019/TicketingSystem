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
	// The fakes: npx lists the missing packages as Playwright 1.65 does, with the
	// one that only needs an upgrade (libglib2.0-0t64) once apt-get update has
	// finished; sudo runs its arguments; apt-get update and install hang the
	// first $FAKE_HANG_UPDATE and $FAKE_HANG times.
	fakes := map[string]string{
		"npx": `#!/bin/sh
printf 'npx %s\n' "$*" >>"$FAKE_LOG"
[ -z "$FAKE_NONE" ] || { echo "All system dependencies are installed."; exit 0; }
echo 'Missing system dependencies (3):'
[ ! -e "$FAKE_LOG.updated" ] || echo '  libglib2.0-0t64'
printf '  libgtk-4-1\n  libstdc++6\n'
exit 1
`,
		"sudo": "#!/bin/sh\nexec \"$@\"\n",
		"apt-get": `#!/bin/sh
printf 'apt-get %s\n' "$*" >>"$FAKE_LOG"
hang=$FAKE_HANG
[ "$1" = install ] || hang=$FAKE_HANG_UPDATE
n=$(grep -c "^apt-get $1" "$FAKE_LOG")
[ "$n" -gt "$hang" ] || exec sleep 30
[ "$1" = install ] || : >"$FAKE_LOG.updated"
`,
	}
	for _, c := range []struct {
		name, hangUpdate, hang, none string
		updates, installs            int
		says                         string
	}{
		{"first try", "0", "0", "", 1, 1, "packages downloaded (try 1 of 2)"},
		{"one slow try", "0", "1", "", 1, 2, "packages downloaded (try 2 of 2)"},
		{"always slow", "0", "9", "", 1, 2, "the browser install downloads the rest"},
		{"one slow update", "1", "0", "", 2, 1, "packages downloaded (try 2 of 2)"},
		{"update always slow", "9", "0", "", 2, 0, "the browser install downloads the rest"},
		{"nothing missing", "0", "0", "1", 1, 0, "no missing package listed"},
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
				"FAKE_LOG="+filepath.ToSlash(log), "FAKE_HANG="+c.hang, "FAKE_HANG_UPDATE="+c.hangUpdate, "FAKE_NONE="+c.none,
				"PW_DEPS_ATTEMPTS=2", "PW_DEPS_TIMEOUT=2")
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), c.says) {
				t.Errorf("%v, want exit 0 and %q\n%s", err, c.says, out)
			}
			b, _ := os.ReadFile(log)
			if n := strings.Count(string(b), "apt-get update"); n != c.updates {
				t.Errorf("%d updates, want %d\n%s", n, c.updates, b)
			}
			listed := strings.Contains(string(b), "npx playwright install-deps --dry-run firefox webkit\n")
			if listed != (c.name != "update always slow") {
				t.Errorf("packages not read from Playwright:\n%s", b)
			}
			const want = "apt-get install -y -qq --no-install-recommends --download-only libglib2.0-0t64 libgtk-4-1 libstdc++6\n"
			if n := strings.Count(string(b), want); n != c.installs || strings.Count(string(b), "apt-get install") != n {
				t.Errorf("%d download-only installs, want %d and no other\n%s", n, c.installs, b)
			}
		})
	}
}
