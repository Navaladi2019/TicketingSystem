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

// A refusal by a registry that is not a source of the base images (Keycloak's
// quay.io) has no other source: it is retried, then named.
func TestLastingRefusalFailsNamingTheRegistry(t *testing.T) {
	r, n := bakes(t, strings.ReplaceAll(refused, "public.ecr.aws", "quay.io"), "99", "PULL_ATTEMPTS=3", "GITHUB_ACTIONS=true")
	if r.code == 0 || n != 3 {
		t.Fatalf("exit %d after %d bakes, want a failure after 3\n%s", r.code, n, r.out)
	}
	for _, want := range []string{
		"image build failed: registry quay.io refused or did not answer after 3 tries",
		"::error title=Image build failed (quay.io)::",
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

// refusedCompose is the end of the failed docker compose build of run
// 51945798854: no "ERROR:" before the error, and progress lines after it.
const refusedCompose = `#18 ERROR: failed to copy: httpReadSeeker: failed open: unexpected status from GET request to https://public.ecr.aws/v2/docker/library/node/manifests/sha256:0: 429 Too Many Requests
target nava-core: failed to solve: public.ecr.aws/docker/library/node:1@sha256:0: failed to resolve source metadata for public.ecr.aws/docker/library/node:1@sha256:0: failed to copy: httpReadSeeker: failed open: unexpected status from GET request to https://public.ecr.aws/v2/docker/library/node/manifests/sha256:0: 429 Too Many Requests

toomanyrequests: Rate exceeded

#31 resolve ghcr.io/x/y:1@sha256:0 0.1s done
#31 CANCELED`

// freshStack runs fresh-stack.sh, with the portal overlay as the S71 kit does,
// in a copy of the files it reads, so the checkout needs no dev CA or keys. Its
// bake prints output and fails its first n times.
func freshStack(t *testing.T, output, n string, env ...string) fakeRun {
	t.Helper()
	root, dir := filepath.Join("..", ".."), t.TempDir()
	for _, p := range []string{"scripts", "compose.yaml", "docs/pins.md", "deploy/compose/nava-core/Dockerfile", "temporal-server/Dockerfile"} {
		src, dst := filepath.Join(root, filepath.FromSlash(p)), filepath.Join(dir, filepath.FromSlash(p))
		if p == "scripts" {
			if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
				t.Fatal(err)
			}
			continue
		}
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		writeUnder(t, dst, string(b))
	}
	writeUnder(t, filepath.Join(dir, "deploy", "compose", "certs", "ca.pem"), "test\n")
	for _, f := range []string{"inbound-public.pem", "inbound-private.pem", "outbound-public.pem", "outbound-private.pem", "fingerprint-pepper"} {
		writeUnder(t, filepath.Join(dir, filepath.FromSlash(keyDir), f), "test\n")
	}
	// The last step asks the running containers, which the fake has none of.
	writeUnder(t, filepath.Join(dir, "scripts", "acceptance", "check-images.sh"), "echo checked\n")
	count, text, script := filepath.ToSlash(filepath.Join(dir, "n")), filepath.ToSlash(filepath.Join(dir, "text")), filepath.Join(dir, "build.sh")
	writeUnder(t, filepath.FromSlash(text), output+"\n")
	writeUnder(t, script, "echo x >>'"+count+"'\n[ \"$(grep -c x '"+count+"')\" -gt "+n+" ] || { cat '"+text+"' >&2; exit 17; }\n")
	_, tag, _ := openobservePin(t)
	return runFake(t, append([]string{
		"FAKE_VERSION=" + strings.TrimSuffix(tag, "-debug"), "FAKE_BAKE=" + filepath.ToSlash(script), "NAVA_IMAGE_TAG=test", "COMPOSE_PATH_SEPARATOR=:",
		"COMPOSE_FILE=compose.yaml:deploy/compose/compose.portal.yaml",
	}, env...), "sh", "-c", `cd "$1" && exec sh scripts/acceptance/fresh-stack.sh`, "sh", filepath.ToSlash(dir))
}

func writeUnder(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// callsOf returns the positions of the docker calls that start with prefix.
func (r fakeRun) callsOf(prefix string) []int {
	var at []int
	for i, c := range r.calls {
		if strings.HasPrefix(c, prefix) {
			at = append(at, i)
		}
	}
	return at
}

// freshBakes returns the positions of the real bakes, the image builds of
// fresh-stack.sh.
func (r fakeRun) freshBakes() []int {
	return slices.DeleteFunc(r.callsOf("buildx bake "), func(i int) bool { return strings.Contains(r.calls[i], "--print") })
}

// TICK-1642: the acceptance kits' stack asks for the base images one at a time,
// builds again after a refusal, and has every registry image before it starts.
func TestFreshStackSurvivesARefusal(t *testing.T) {
	r := freshStack(t, refusedCompose, "1")
	builds, fetches := r.freshBakes(), r.callsOf("buildx build --quiet")
	pulls, down, up := r.callsOf("pull "), r.callsOf("compose down"), r.callsOf("compose up")
	if r.code != 0 || len(builds) != 2 || len(down) != 1 || len(up) != 1 {
		t.Fatalf("exit %d, docker calls %q; want 0, two builds, one down, one up\n%s", r.code, r.calls, r.out)
	}
	if want := "try 1 of 4: registry public.ecr.aws failed (toomanyrequests: Rate exceeded)"; !strings.Contains(r.out, want) {
		t.Errorf("output lacks %q:\n%s", want, r.out)
	}
	if len(fetches) < 4 || fetches[len(fetches)-1] > builds[0] {
		t.Errorf("base images fetched at %v, want each before the build at %d", fetches, builds[0])
	}
	if want := "buildx bake --print -f compose.yaml -f deploy/compose/compose.portal.yaml"; !slices.Contains(r.calls, want) {
		t.Errorf("no %q among %q", want, r.calls)
	}
	if want := "buildx bake -f compose.yaml -f deploy/compose/compose.portal.yaml --load"; !strings.HasPrefix(r.calls[builds[0]], want) {
		t.Errorf("the build is %q, want %q", r.calls[builds[0]], want)
	}
	if len(pulls) != 2 || pulls[1] > down[0] {
		t.Errorf("registry images pulled at %v, want the registry image and OpenObserve before the old stack goes at %d", pulls, down[0])
	}
}

// A build error ends the script at the first build, and a refusal that lasts
// ends it naming the registry. Neither touches the running stack.
func TestFreshStackFailureLeavesTheStack(t *testing.T) {
	compile := strings.ReplaceAll(compileError, "ERROR: target", "target") + "\n#21 CANCELED"
	for name, tc := range map[string]struct {
		output, want string
		builds       int
	}{
		"compile error": {compile, "building the images failed", 1},
		"missing image": {"target x: failed to solve: public.ecr.aws/x/y:1: not found\n#3 CANCELED", "building the images failed", 1},
		// Three tries, and the first one's second build, from Docker Hub.
		"lasting refusal": {refusedCompose, "registry public.ecr.aws refused or did not answer after 3 tries", 4},
	} {
		r := freshStack(t, tc.output, "99", "PULL_ATTEMPTS=3")
		if n := len(r.freshBakes()); r.code == 0 || n != tc.builds || !strings.Contains(r.out, tc.want) {
			t.Errorf("%s: exit %d after %d builds, want a failure after %d that says %q\n%s", name, r.code, n, tc.builds, tc.want, r.out)
		}
		if len(r.callsOf("compose down")) != 0 {
			t.Errorf("%s: the running stack was removed", name)
		}
	}
}

// TICK-1890: a base image that ECR Public refuses comes from Docker Hub by the
// same digest, as in make image-ci, at the fetch and at a layer of the bake.
func TestFreshStackBuildsFromTheSecondSource(t *testing.T) {
	const alpine = ".contexts.public.ecr.aws/docker/library/alpine:"
	for name, r := range map[string]fakeRun{
		"refused at the fetch": freshStack(t, "", "0", "FAKE_REFUSE_BUILD=public.ecr.aws", "PULL_ATTEMPTS=1"),
		"refused in the bake":  freshStack(t, refusedCompose, "1", "PULL_ATTEMPTS=1"),
	} {
		builds := r.freshBakes()
		if r.code != 0 || len(builds) == 0 || len(r.callsOf("compose up")) != 1 {
			t.Errorf("%s: exit %d after %d builds, want a started stack\n%s", name, r.code, len(builds), r.out)
			continue
		}
		if last := r.calls[builds[len(builds)-1]]; !strings.Contains(last, alpine) || !strings.Contains(last, "=docker-image://docker.io/library/alpine@sha256:") {
			t.Errorf("%s: the last build does not take alpine from Docker Hub: %s", name, last)
		}
		if want := " from docker.io/library/alpine@sha256:"; !strings.Contains(r.out, want) {
			t.Errorf("%s: the log lacks %q:\n%s", name, want, r.out)
		}
	}

	r := freshStack(t, "", "0", "FAKE_REFUSE_BUILD=public.ecr.aws docker.io", "PULL_ATTEMPTS=2")
	if want := "registry public.ecr.aws, docker.io refused"; r.code == 0 || !strings.Contains(r.out, want) || len(r.callsOf("compose down")) != 0 {
		t.Errorf("both refuse: exit %d, want a failure that says %q and leaves the stack\n%s", r.code, want, r.out)
	}

	for _, c := range freshStack(t, "", "0").calls {
		if strings.Contains(c, "docker-image://") {
			t.Errorf("ECR Public answers, but a build names another source: %s", c)
		}
	}
}

// TICK-1678: OpenObserve, which pull-stack-images.sh leaves out, comes from
// Docker Hub by the same digest when ECR Public refuses it, and the start is
// told which source served. Both refusing leaves the running stack alone, and
// a stack without the operator profile doesn't ask for it.
func TestFreshStackPullsOpenObserveFromTheSecondSource(t *testing.T) {
	_, _, digest := openobservePin(t)
	first, second := ooFirst+"@"+digest, ooSecond+"@"+digest
	for name, tc := range map[string]struct {
		env   []string
		pulls []string
		repo  string // what the stack start gets; "" when it must not start
	}{
		"the first serves":  {nil, []string{first}, ooFirst},
		"the first refuses": {[]string{"FAKE_REFUSE=" + ooFirst}, []string{first, second}, ooSecond},
		"both refuse":       {[]string{"FAKE_REFUSE=" + ooFirst + " " + ooSecond}, []string{first, second}, ""},
		"not in the stack":  {[]string{"FAKE_SERVICES=postgres"}, nil, "unset"},
	} {
		r := freshStack(t, "", "0", tc.env...)
		got := slices.DeleteFunc(r.pulls(), func(ref string) bool { return !strings.Contains(ref, "openobserve") })
		if !slices.Equal(got, tc.pulls) {
			t.Errorf("%s: pulled %v, want %v\n%s", name, got, tc.pulls, r.out)
		}
		if tc.repo == "" {
			if r.code == 0 || len(r.callsOf("compose down")) != 0 || !strings.Contains(r.out, "the stack was not touched") {
				t.Errorf("%s: exit %d, docker calls %q; want a failure that leaves the stack\n%s", name, r.code, r.calls, r.out)
			}
			continue
		}
		if up := r.callsOf("compose up"); r.code != 0 || len(up) != 1 || r.calls[up[0]+1] != "up with OPENOBSERVE_REPO="+tc.repo {
			t.Errorf("%s: exit %d, docker calls %q; want one start with OPENOBSERVE_REPO=%s\n%s", name, r.code, r.calls, tc.repo, r.out)
		}
	}
}

// The bake gets its compose files from the shell, docker compose also reads
// .env: with COMPOSE_FILE only there, an overlay's images would be missing once
// the old stack is gone. The script stops before any docker call.
func TestFreshStackWantsComposeFileExported(t *testing.T) {
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "acceptance", "fresh-stack.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		dotenv, shell string
		stops         bool
	}{
		"only in .env":          {"A=1\nCOMPOSE_FILE=compose.yaml:x.yaml\n", "unset COMPOSE_FILE", true},
		"only in .env, export":  {"  export COMPOSE_FILE = x.yaml\n", "unset COMPOSE_FILE", true},
		"exported as well":      {"COMPOSE_FILE=x.yaml\n", "export COMPOSE_FILE=compose.yaml", false},
		"commented out in .env": {"# COMPOSE_FILE=x.yaml\n", "unset COMPOSE_FILE", false},
		"no .env":               {"", "unset COMPOSE_FILE", false},
	} {
		dir := t.TempDir()
		if tc.dotenv != "" {
			writeUnder(t, filepath.Join(dir, ".env"), tc.dotenv)
		}
		// ca.pem as a directory is the next thing the script stops at.
		if err := os.MkdirAll(filepath.Join(dir, "deploy", "compose", "certs", "ca.pem"), 0o755); err != nil {
			t.Fatal(err)
		}
		r := runFake(t, []string{"NAVA_IMAGE_TAG=test"}, "sh", "-c", `cd "$1" && `+tc.shell+` && exec sh "$2"`,
			"sh", filepath.ToSlash(dir), filepath.ToSlash(script))
		if got := strings.Contains(r.out, "export COMPOSE_FILE"); r.code != 2 || got != tc.stops || len(r.calls) != 0 {
			t.Errorf("%s: exit %d, asks for the export %v, docker calls %q; want 2, %v, none\n%s", name, r.code, got, r.calls, tc.stops, r.out)
		}
	}
}
