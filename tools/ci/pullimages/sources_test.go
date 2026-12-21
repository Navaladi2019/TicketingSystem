package pullimages

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TICK-1472: the images CI starts come by digest from the docs/pins.md "Image
// sources", so a Docker Hub refusal does not stop a run.

const repo = "../../.."

type row struct {
	digest  string
	sources []string
}

// sources reads the Image sources table: image:tag -> row.
func sources(t *testing.T) map[string]row {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repo, "docs", "pins.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(b), "\n## Image sources\n")
	if !ok {
		t.Fatal("docs/pins.md has no Image sources section")
	}
	table, _, _ = strings.Cut(table, "\n## ")
	code := regexp.MustCompile("`([^`]+)`")
	rows := map[string]row{}
	for _, m := range regexp.MustCompile("(?m)^\\| `([^`]+)` \\| `(sha256:[0-9a-f]{64})` \\| (.*) \\|$").FindAllStringSubmatch(table, -1) {
		r := row{digest: m[2]}
		for _, s := range code.FindAllStringSubmatch(m[3], -1) {
			r.sources = append(r.sources, s[1])
		}
		rows[m[1]] = r
	}
	return rows
}

// image returns the pinned ref and row of one image name.
func image(t *testing.T, name string) (string, row) {
	t.Helper()
	for ref, r := range sources(t) {
		if strings.HasPrefix(ref, name+":") {
			return ref, r
		}
	}
	t.Fatalf("no Image sources row for %s", name)
	return "", row{}
}

func (r result) pulled() []string {
	var refs []string
	for _, c := range r.calls {
		if f := strings.Fields(c); f[0] == "pull" {
			refs = append(refs, f[len(f)-1])
		}
	}
	return refs
}

// The run 49897058155 failure: Docker Hub refuses every pull. The image comes
// from its first source, by digest, and gets the name the suites use.
func TestDockerHubRefusalDoesNotStopThePull(t *testing.T) {
	ref, r := image(t, "postgres")
	res := run(t, []string{"FAKE_REFUSE=docker.io"}, pull, ref)
	first := r.sources[0] + "@" + r.digest
	if res.code != 0 || !slices.Equal(res.pulled(), []string{first}) {
		t.Fatalf("exit %d, pulled %v, want only %s\n%s", res.code, res.pulled(), first, res.out)
	}
	if !slices.Contains(res.calls, "tag "+first+" "+ref) {
		t.Errorf("%s is not tagged %s: %q", first, ref, res.calls)
	}
}

// A source that refuses costs nothing: the same try goes on to the next one.
func TestNextSourceIsTriedInTheSameTry(t *testing.T) {
	ref, r := image(t, "postgres")
	res := run(t, []string{"FAKE_REFUSE=public.ecr.aws", "PULL_ATTEMPTS=1"}, pull, ref)
	want := []string{r.sources[0] + "@" + r.digest, r.sources[1] + "@" + r.digest}
	if res.code != 0 || !slices.Equal(res.pulled(), want) {
		t.Fatalf("exit %d, pulled %v, want %v\n%s", res.code, res.pulled(), want, res.out)
	}
}

func TestAllSourcesRefusingIsRetriedAndNamed(t *testing.T) {
	ref, _ := image(t, "postgres")
	res := run(t, []string{"FAKE_REFUSE=docker.io public.ecr.aws", "PULL_ATTEMPTS=3", "GITHUB_ACTIONS=true"}, pull, ref)
	if res.code != 3 || res.count("pull") != 6 {
		t.Fatalf("exit %d after %d pulls, want 3 after 6 (3 tries, 2 sources)\n%s", res.code, res.count("pull"), res.out)
	}
	for _, want := range []string{
		"image pull failed: " + ref + " from registry public.ecr.aws, docker.io after 3 tries; last error: refused by docker.io",
		"::error title=Image pull failed (public.ecr.aws, docker.io)::",
	} {
		if !strings.Contains(res.out, want) {
			t.Errorf("output lacks %q:\n%s", want, res.out)
		}
	}
}

// A local image counts only at the pinned digest.
func TestLocalImageMustHaveThePinnedDigest(t *testing.T) {
	ref, r := image(t, "postgres")
	if res := run(t, []string{"FAKE_LOCAL=" + ref, "FAKE_DIGEST=" + r.digest}, pull, ref); res.code != 0 || res.count("pull") != 0 {
		t.Errorf("same digest: exit %d after %d pulls, want 0 after 0\n%s", res.code, res.count("pull"), res.out)
	}
	if res := run(t, []string{"FAKE_LOCAL=" + ref, "FAKE_DIGEST=sha256:0"}, pull, ref); res.code != 0 || res.count("pull") != 1 {
		t.Errorf("another digest: exit %d after %d pulls, want 0 after 1\n%s", res.code, res.count("pull"), res.out)
	}
}

// make buildkit-pull hands the builder the ref that served.
func TestBuildKitRefIsExported(t *testing.T) {
	_, r := image(t, "moby/buildkit")
	env := filepath.Join(t.TempDir(), "env")
	res := run(t, []string{"FAKE_REFUSE=public.ecr.aws", "GITHUB_ENV=" + filepath.ToSlash(env)}, "scripts/ci/pull-buildkit.sh")
	got, _ := os.ReadFile(env)
	if want := "BUILDKIT_IMAGE=" + r.sources[1] + "@" + r.digest + "\n"; res.code != 0 || string(got) != want {
		t.Errorf("exit %d, GITHUB_ENV %q, want %q\n%s", res.code, got, want, res.out)
	}
	// Already local (a laptop, the self-hosted runner): still the digest, not
	// the tag, which buildx would ask the registry for (Security, PR #1334).
	ref, _ := image(t, "moby/buildkit")
	env = filepath.Join(t.TempDir(), "env")
	res = run(t, []string{"FAKE_LOCAL=" + ref, "FAKE_DIGEST=" + r.digest, "GITHUB_ENV=" + filepath.ToSlash(env)}, "scripts/ci/pull-buildkit.sh")
	got, _ = os.ReadFile(env)
	if want := "BUILDKIT_IMAGE=some.example.test/x@" + r.digest + "\n"; res.code != 0 || res.count("pull") != 0 || string(got) != want {
		t.Errorf("already local: exit %d, %d pulls, GITHUB_ENV %q, want %q\n%s", res.code, res.count("pull"), got, want, res.out)
	}
	if res := run(t, []string{"FAKE_FAIL=always", "PULL_ATTEMPTS=1"}, "scripts/ci/pull-buildkit.sh"); res.code != 3 {
		t.Errorf("every source down: exit %d, want 3\n%s", res.code, res.out)
	}
}

func dockerHub(ref string) bool {
	host, _, found := strings.Cut(ref, "/")
	return !found || host == "docker.io" || (!strings.ContainsAny(host, ".:") && host != "localhost")
}

// Every Docker Hub image compose.yaml starts has a source that is not Docker
// Hub, tried first; every source is fully spelled. dockerHubOnly is the
// accepted exception: the Technical Lead decided on TICK-1472 to keep no copies.
func TestComposeImagesHaveAnotherSource(t *testing.T) {
	dockerHubOnly := []string{"edoburu/pgbouncer", "temporalio/ui"}
	b, err := os.ReadFile(filepath.Join(repo, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	rows, n := sources(t), 0
	for name, s := range c.Services {
		if s.Image == "" || strings.HasPrefix(s.Image, "nava/") || strings.HasPrefix(s.Image, "${") || !dockerHub(s.Image) {
			continue
		}
		n++
		img, _, _ := strings.Cut(s.Image, ":")
		if r, ok := rows[s.Image]; !ok || dockerHub(r.sources[0]) != slices.Contains(dockerHubOnly, img) {
			t.Errorf("service %s: %s needs an Image sources row in docs/pins.md whose first source is not Docker Hub (or is, for dockerHubOnly)", name, s.Image)
		}
	}
	if n == 0 {
		t.Error("compose.yaml names no Docker Hub image; the test reads it wrongly")
	}
}

// No tracked Dockerfile under deploy/ or temporal-server/ builds FROM Docker Hub.
func TestDockerfilesDoNotBuildFromDockerHub(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "git", "ls-files", "--", "deploy", "temporal-server")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		t.Skip("git ls-files:", err)
	}
	from := regexp.MustCompile(`(?mi)^FROM\s+(?:--\S+\s+)*(\S+)(?:\s+AS\s+(\S+))?`)
	n := 0
	for f := range strings.SplitSeq(string(out), "\n") {
		if !strings.HasPrefix(filepath.Base(f), "Dockerfile") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(repo, f))
		if err != nil {
			t.Fatal(err)
		}
		stages := map[string]bool{"scratch": true}
		for _, m := range from.FindAllStringSubmatch(string(b), -1) {
			n++
			if !stages[m[1]] && dockerHub(m[1]) {
				t.Errorf("%s: FROM %s is pulled from Docker Hub", f, m[1])
			}
			stages[m[2]] = true
		}
	}
	if n == 0 {
		t.Error("no FROM line found")
	}
}
