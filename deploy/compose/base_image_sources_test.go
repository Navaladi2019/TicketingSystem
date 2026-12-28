package compose

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TICK-1854: when public.ecr.aws refuses a base image, make image-ci builds
// from Docker Hub's copy of the same digest (scripts/ci/base-sources.sh). The
// fake docker refuses the registries in $FAKE_REFUSE_BUILD.

// ecrImage is a Dockerfile base image that ECR Public serves.
var ecrImage = regexp.MustCompile(`public\.ecr\.aws/docker/(library/[a-z]+):[^@\s]+@(sha256:[0-9a-f]{64})`)

func imageCI(t *testing.T, refuse string, env ...string) fakeRun {
	t.Helper()
	return runFake(t, append(env, "FAKE_REFUSE_BUILD="+refuse, "PULL_ATTEMPTS=2"), "make", "--no-print-directory", "image-ci",
		"COMPOSE_PROFILES=", "IMAGE_CACHE=", "IMAGE_THIN=", "PREBUILT_SERVICES=")
}

// builds returns the buildx calls that build something.
func (r fakeRun) builds() []string {
	var out []string
	for _, c := range r.calls {
		if (strings.HasPrefix(c, "buildx bake ") || strings.HasPrefix(c, "buildx build ")) && !strings.Contains(c, "--print") {
			out = append(out, c)
		}
	}
	return out
}

func TestRefusedBaseImagesComeFromDockerHub(t *testing.T) {
	r := imageCI(t, "public.ecr.aws")
	if r.code != 0 {
		t.Fatalf("exit %d, want a build from Docker Hub\n%s", r.code, r.out)
	}
	// Every ECR base image of the two Dockerfiles the fake bake names.
	images := map[string]string{} // FROM ref -> the Docker Hub ref, by the same digest
	for _, f := range []string{"nava-core/Dockerfile", "../../temporal-server/Dockerfile"} {
		for _, s := range parseDockerfile(t, filepath.FromSlash(f)) {
			if m := ecrImage.FindStringSubmatch(s.from); m != nil {
				images[m[0]] = "docker.io/" + m[1] + "@" + m[2]
			}
		}
	}
	if len(images) != 5 {
		t.Fatalf("%d ECR base images, want 5 (alpine, two golang, node, debian): %v", len(images), images)
	}
	builds := r.builds()
	bake := slices.IndexFunc(builds, func(c string) bool { return strings.HasPrefix(c, "buildx bake ") })
	last := builds[len(builds)-1]
	if bake < 0 || !strings.HasPrefix(last, "buildx build ") || !strings.Contains(last, "nava-worker-interptest") {
		t.Fatalf("want a bake, then the interptest worker's build: %q", builds)
	}
	for from, hub := range images {
		if want := "--set *.contexts." + from + "=docker-image://" + hub; !strings.Contains(builds[bake], want) {
			t.Errorf("the bake lacks %q:\n%s", want, builds[bake])
		}
		if want := "--build-context " + from + "=docker-image://" + hub; !strings.Contains(last, want) {
			t.Errorf("the interptest build lacks %q:\n%s", want, last)
		}
		if want := "base-sources: " + from + " from " + hub; !strings.Contains(r.out, want) {
			t.Errorf("the log lacks %q:\n%s", want, r.out)
		}
	}
}

// make image-ci tags every image compose.yaml and compose.test.yaml build, and
// ci-isolated.sh's teardown fails on a tag its list doesn't untag.
func TestCIIsolatedUntagsEveryBuiltImage(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "ci", "ci-isolated.sh"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^images="([^"]+)"`).FindSubmatch(script)
	if m == nil {
		t.Fatal("ci-isolated.sh has no images list")
	}
	listed, n := strings.Fields(string(m[1])), 0
	for _, f := range []string{"../../compose.yaml", "compose.test.yaml"} {
		b, err := os.ReadFile(filepath.FromSlash(f))
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Services map[string]struct {
				Image string `yaml:"image"`
				Build any    `yaml:"build"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		for name, s := range c.Services {
			if s.Build == nil {
				continue
			}
			n++
			if img, _, _ := strings.Cut(s.Image, ":"); !slices.Contains(listed, img) {
				t.Errorf("ci-isolated.sh doesn't untag %s, which %s builds for %s", img, f, name)
			}
		}
	}
	if n < 12 {
		t.Errorf("%d built services found; the test reads the compose files wrongly", n)
	}
}

// A refusal during the bake, when a layer is fetched: the next bake, with no
// wait, uses Docker Hub.
func TestRefusedLayerSwitchesTheBake(t *testing.T) {
	r, n := bakes(t, "ERROR: failed to solve: failed to compute cache key: failed to copy: httpReadSeeker: failed open: unexpected status from GET request to https://public.ecr.aws/v2/docker/library/node/blobs/sha256:0: 429 Too Many Requests\ntoomanyrequests: Data limit exceeded", "1", "PULL_ATTEMPTS=1")
	if r.code != 0 || n != 2 {
		t.Fatalf("exit %d after %d bakes, want 0 after 2\n%s", r.code, n, r.out)
	}
	var bake []string
	for _, c := range r.builds() {
		if strings.HasPrefix(c, "buildx bake ") {
			bake = append(bake, c)
		}
	}
	if strings.Contains(bake[0], "docker.io") || !strings.Contains(bake[1], "=docker-image://docker.io/library/node@sha256:") {
		t.Errorf("want the first bake from ECR Public and the second from Docker Hub:\n%s", strings.Join(bake, "\n"))
	}
}

func TestBothRegistriesRefusingFailsNamingBoth(t *testing.T) {
	r := imageCI(t, "public.ecr.aws docker.io", "GITHUB_ACTIONS=true")
	if r.code == 0 {
		t.Fatalf("exit 0, want a failure\n%s", r.out)
	}
	for _, want := range []string{
		"image build failed: registry public.ecr.aws, docker.io refused or did not answer after 2 tries",
		"::error title=Image build failed (public.ecr.aws, docker.io)::",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	if slices.ContainsFunc(r.builds(), func(c string) bool { return strings.HasPrefix(c, "buildx bake ") }) {
		t.Error("the bake ran though a base image has no source")
	}
}

func TestWorkingRegistryLeavesDockerHubAlone(t *testing.T) {
	r := imageCI(t, "")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, c := range r.builds() {
		if strings.Contains(c, "docker.io") || strings.Contains(c, "context") {
			t.Errorf("a build names another source: %s", c)
		}
	}
	if want := "from public.ecr.aws/docker/library/alpine@sha256:"; !strings.Contains(r.out, want) {
		t.Errorf("the log lacks %q:\n%s", want, r.out)
	}
}

// The second source is asked only for the digest the Dockerfile pins, and the
// two files must agree on it. BuildKit then refuses other bytes itself.
func TestAnotherDigestIsRefused(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "pins.md"))
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("(?m)^(\\| `alpine:[^`]+` \\| `)sha256:[0-9a-f]{64}")
	if !row.Match(b) {
		t.Fatal("docs/pins.md has no Image sources row for alpine")
	}
	pins := filepath.Join(t.TempDir(), "pins.md")
	if err := os.WriteFile(pins, row.ReplaceAll(b, []byte("${1}"+ooOther)), 0o600); err != nil {
		t.Fatal(err)
	}
	r := imageCI(t, "", "PINS_MD="+filepath.ToSlash(pins))
	if r.code == 0 || len(r.builds()) != 0 || !strings.Contains(r.out, "docs/pins.md pins "+ooOther) {
		t.Errorf("exit %d after %d builds, want a refusal before any build\n%s", r.code, len(r.builds()), r.out)
	}

	wrong := "ERROR: failed to solve: docker.io/library/alpine@sha256:0: failed commit on ref \"index-sha256:0\": unexpected commit digest sha256:1, expected sha256:0: failed precondition"
	if r, n := bakes(t, wrong, "99"); r.code == 0 || n != 1 {
		t.Errorf("other bytes: exit %d after %d bakes, want a failure after 1\n%s", r.code, n, r.out)
	}
}
