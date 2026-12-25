package compose

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TICK-1472: make image-ci fetches the base images one at a time before the
// bake, and retries the bake only when a registry refused or the network failed.

// refused is the end of the failed bake of run 49925044236.
const refused = `ERROR: target nava-core: failed to solve: public.ecr.aws/docker/library/node:1@sha256:0: failed to resolve source metadata for public.ecr.aws/docker/library/node:1@sha256:0: failed to copy: httpReadSeeker: failed open: unexpected status from GET request to https://public.ecr.aws/v2/docker/library/node/manifests/sha256:0: 429 Too Many Requests
toomanyrequests: Rate exceeded

View build details: docker-desktop://dashboard/build/x`

// A failed go build whose own output, and a cache warning, talk about a 429.
const compileError = `WARNING: cache export: 429 Too Many Requests
#20 12.3 internal/x/x.go:4:2: undefined: tooManyRequests // toomanyrequests: i/o timeout
ERROR: target nava-core: failed to solve: process "/bin/sh -c go build ./cmd/nava-core" did not complete successfully: exit code: 1`

// bakes runs image-ci with a bake that prints output and fails its first n
// times, and returns the run and the number of real bakes.
func bakes(t *testing.T, output string, n string, env ...string) (fakeRun, int) {
	t.Helper()
	dir := t.TempDir()
	count, text, script := filepath.ToSlash(filepath.Join(dir, "n")), filepath.ToSlash(filepath.Join(dir, "text")), filepath.Join(dir, "bake.sh")
	if err := os.WriteFile(filepath.FromSlash(text), []byte(output+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	body := "echo x >>'" + count + "'\n[ \"$(grep -c x '" + count + "')\" -gt " + n + " ] || { cat '" + text + "' >&2; exit 17; }\n"
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	r := runFake(t, append(env, "FAKE_BAKE="+filepath.ToSlash(script)), "make", "--no-print-directory", "image-ci",
		"COMPOSE_PROFILES=", "IMAGE_CACHE=", "IMAGE_THIN=", "PREBUILT_SERVICES=")
	got := 0
	for _, c := range r.calls {
		if strings.HasPrefix(c, "buildx bake ") && !strings.Contains(c, "--print") {
			got++
		}
	}
	return r, got
}

func TestRefusedBakeIsRetried(t *testing.T) {
	r, n := bakes(t, refused, "1")
	if r.code != 0 || n != 2 {
		t.Fatalf("exit %d after %d bakes, want 0 after 2\n%s", r.code, n, r.out)
	}
	if want := "try 1 of 4: registry public.ecr.aws failed (toomanyrequests: Rate exceeded)"; !strings.Contains(r.out, want) {
		t.Errorf("output lacks %q:\n%s", want, r.out)
	}
}

func TestLastingRefusalFailsNamingTheRegistry(t *testing.T) {
	r, n := bakes(t, refused, "99", "PULL_ATTEMPTS=3", "GITHUB_ACTIONS=true")
	if r.code == 0 || n != 3 {
		t.Fatalf("exit %d after %d bakes, want a failure after 3\n%s", r.code, n, r.out)
	}
	for _, want := range []string{
		"image build failed: registry public.ecr.aws refused or did not answer after 3 tries",
		"::error title=Image build failed (public.ecr.aws)::",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
}

func TestBuildErrorIsNotRetried(t *testing.T) {
	for name, output := range map[string]string{
		"compile error": compileError,
		"missing image": "ERROR: failed to solve: public.ecr.aws/x/y:1: public.ecr.aws/x/y:1: not found",
		"no ERROR line": "toomanyrequests: Rate exceeded",
	} {
		r, n := bakes(t, output, "99")
		if r.code == 0 || n != 1 || strings.Contains(r.out, "retry-registry:") {
			t.Errorf("%s: exit %d after %d bakes, want a failure after 1\n%s", name, r.code, n, r.out)
		}
	}
}

// Every digest-pinned base image of the Dockerfiles the bake builds, each in a
// call of its own, all before the bake.
func TestBaseImagesAreFetchedOneAtATimeFirst(t *testing.T) {
	r, _ := bakes(t, "", "0")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	var want []string
	for _, f := range []string{"nava-core/Dockerfile", "../../temporal-server/Dockerfile"} {
		for _, s := range parseDockerfile(t, filepath.FromSlash(f)) {
			if strings.Contains(s.from, "@sha256:") {
				want = append(want, s.from)
			}
		}
	}
	slices.Sort(want)
	want = slices.Compact(want)
	var got []string
	for l := range strings.Lines(r.out) {
		if img, ok := strings.CutPrefix(strings.TrimSpace(l), "fetch-base-images: "); ok {
			got = append(got, img)
		}
	}
	if len(want) < 5 || !slices.Equal(got, want) {
		t.Errorf("fetched %v, want %v", got, want)
	}
	fetches, baked := 0, false
	for _, c := range r.calls {
		switch {
		case strings.HasPrefix(c, "buildx build --quiet"):
			fetches++
			if baked {
				t.Error("a base image is fetched after the bake started")
			}
		case strings.HasPrefix(c, "buildx bake ") && !strings.Contains(c, "--print"):
			baked = true
		}
	}
	if fetches != len(want) || !baked {
		t.Errorf("%d fetches, want %d; baked %v", fetches, len(want), baked)
	}
}

// The publish build reads the same registry (make prebuilt-publish).
func TestPublishBuildIsRetried(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(prebuiltScript)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "sh scripts/ci/retry-registry.sh docker build ") {
		t.Errorf("%s builds without retry-registry.sh", prebuiltScript)
	}
}
