package pullimages

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocker logs every call to $FAKE_LOG. `image inspect` succeeds only for a
// ref listed in $FAKE_LOCAL. `pull` fails with Docker Hub's reset error the
// first $FAKE_FAIL times (a count kept in $FAKE_LOG.n), or every time when
// $FAKE_FAIL is "always". Every other call succeeds and prints nothing.
const fakeDocker = `#!/bin/sh
printf '%s\n' "$*" >>"$FAKE_LOG"
for ref; do :; done
case $1 in
image)
    for l in $FAKE_LOCAL; do [ "$l" = "$ref" ] && exit 0; done
    echo "Error: No such image: $ref" >&2; exit 1 ;;
pull)
    n=$(cat "$FAKE_LOG.n" 2>/dev/null || echo 0)
    n=$((n + 1)); echo "$n" >"$FAKE_LOG.n"
    if [ "$FAKE_FAIL" = always ] || [ "$n" -le "${FAKE_FAIL:-0}" ]; then
        echo "failed to copy: httpReadSeeker: failed open: read tcp 10.1.0.167:41698->13.227.87.106:443: read: connection reset by peer" >&2
        exit 1
    fi
    echo "$ref" ;;
esac
`

type result struct {
	out   string
	code  int
	calls []string
}

func (r result) count(verb string) int {
	n := 0
	for _, c := range r.calls {
		if strings.HasPrefix(c, verb+" ") {
			n++
		}
	}
	return n
}

// run runs a repository script with sh, from the repo root, with the fake
// docker first on PATH and no waits between tries.
func run(t *testing.T, env []string, script string, args ...string) result {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "calls")
	cmd := exec.CommandContext(t.Context(), sh, append([]string{script}, args...)...)
	cmd.Dir = filepath.Join("..", "..", "..")
	cmd.Env = append(os.Environ(),
		"PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE_LOG="+filepath.ToSlash(log), "FAKE_LOCAL=", "FAKE_FAIL=",
		"PULL_ATTEMPTS=", "PULL_TIMEOUT=", "PULL_BACKOFF=0", "GITHUB_ACTIONS=")
	cmd.Env = append(cmd.Env, env...)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err = cmd.Run()
	r := result{out: buf.String()}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		r.code = ee.ExitCode()
	default:
		t.Fatal(err)
	}
	if b, err := os.ReadFile(log); err == nil {
		r.calls = strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	return r
}

const pull = "scripts/ci/pull-images.sh"

// The failure on run 46254684660: one reset connection during the pull.
func TestOneResetIsRetried(t *testing.T) {
	r := run(t, []string{"FAKE_FAIL=1"}, pull, "postgres:16.10", "edoburu/pgbouncer:v1.24.1-p1")
	if r.code != 0 {
		t.Fatalf("exit %d, want 0:\n%s", r.code, r.out)
	}
	if got := r.count("pull"); got != 3 {
		t.Errorf("%d pulls, want 3 (postgres twice, pgbouncer once):\n%s", got, r.out)
	}
	for _, want := range []string{
		"postgres:16.10: try 1 of 4 from docker.io failed (failed to copy:",
		"postgres:16.10: pulled from docker.io (try 2 of 4)",
		"edoburu/pgbouncer:v1.24.1-p1: pulled from docker.io (try 1 of 4)",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
}

// A registry that stays down fails with exit 3, naming registry and image.
func TestPersistentOutageFailsNamingRegistryAndImage(t *testing.T) {
	r := run(t, []string{"FAKE_FAIL=always", "GITHUB_ACTIONS=true"}, pull, "edoburu/pgbouncer:v1.24.1-p1", "postgres:16.10")
	if r.code != 3 {
		t.Fatalf("exit %d, want 3:\n%s", r.code, r.out)
	}
	if got := r.count("pull"); got != 4 {
		t.Errorf("%d pulls, want 4 (PULL_ATTEMPTS default), and none for the second image:\n%s", got, r.out)
	}
	for _, want := range []string{
		"image pull failed: edoburu/pgbouncer:v1.24.1-p1 from registry docker.io after 4 tries; last error: failed to copy:",
		"not a test failure",
		"::error title=Image pull failed (docker.io)::image pull failed: edoburu/pgbouncer:v1.24.1-p1",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
}

func TestAttemptsAreBounded(t *testing.T) {
	r := run(t, []string{"FAKE_FAIL=always", "PULL_ATTEMPTS=2"}, pull, "quay.io/keycloak/keycloak:26.8.1")
	if r.code != 3 || r.count("pull") != 2 {
		t.Fatalf("exit %d after %d pulls, want 3 after 2:\n%s", r.code, r.count("pull"), r.out)
	}
	if !strings.Contains(r.out, "from registry quay.io after 2 tries") {
		t.Errorf("output does not name quay.io:\n%s", r.out)
	}
	if strings.Contains(r.out, "::error") {
		t.Errorf("annotation printed outside GitHub Actions:\n%s", r.out)
	}
}

func TestLocalImageIsNotPulled(t *testing.T) {
	r := run(t, []string{"FAKE_LOCAL=postgres:16.10", "FAKE_FAIL=always"}, pull, "postgres:16.10")
	if r.code != 0 || r.count("pull") != 0 {
		t.Fatalf("exit %d after %d pulls, want 0 after 0:\n%s", r.code, r.count("pull"), r.out)
	}
}

func TestBadSettingsAreRefused(t *testing.T) {
	for _, env := range []string{"PULL_ATTEMPTS=0", "PULL_ATTEMPTS=x", "PULL_BACKOFF=-1"} {
		if r := run(t, []string{env}, pull, "postgres:16.10"); r.code != 2 {
			t.Errorf("%s: exit %d, want 2:\n%s", env, r.code, r.out)
		}
	}
	if r := run(t, nil, pull); r.code != 2 {
		t.Errorf("no images: exit %d, want 2:\n%s", r.code, r.out)
	}
}

// test-integration.sh pulls before it creates anything, and a pull outage
// ends it with exit 3 before any container or network exists.
func TestIntegrationScriptStopsOnPullOutage(t *testing.T) {
	r := run(t, []string{"FAKE_FAIL=always", "PULL_ATTEMPTS=1"}, "scripts/ci/test-integration.sh")
	if r.code != 3 {
		t.Fatalf("exit %d, want 3:\n%s", r.code, r.out)
	}
	for _, c := range r.calls {
		if strings.HasPrefix(c, "network create") || strings.HasPrefix(c, "run ") {
			t.Errorf("docker %s ran after the pull failed", c)
		}
	}
	if !strings.Contains(r.out, "image pull failed: postgres:") {
		t.Errorf("output does not name the postgres image:\n%s", r.out)
	}
}
