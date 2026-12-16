package pullimages

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// fakeRegistry is a docker whose `imagetools create` writes the copied digest
// to a file per tag ($FAKE_WRONG instead, when set) and whose `imagetools
// inspect` reads it back.
const fakeRegistry = `#!/bin/sh
printf '%s\n' "$*" >>"$FAKE_LOG"
for ref; do :; done
case "$1 $2 $3" in
"login "*) cat >/dev/null ;;
"buildx imagetools inspect")
    cat "$FAKE_LOG.$(printf '%s' "$ref" | tr '/:' '__')" 2>/dev/null || exit 1 ;;
"buildx imagetools create")
    for r in $FAKE_REFUSE; do
        case $ref in *"$r"*) echo "refused by $r" >&2; exit 1 ;; esac
    done
    printf '%s' "${FAKE_WRONG:-${ref#*@}}" >"$FAKE_LOG.$(printf '%s' "$5" | tr '/:' '__')" ;;
esac
`

const mirrorPrefix = "ghcr.io/navaladi2019/nava-mirror-"

// mirrored returns the images with a copy of ours.
func mirrored(t *testing.T) map[string]row {
	t.Helper()
	m := map[string]row{}
	for ref, r := range sources(t) {
		if slices.ContainsFunc(r.sources, func(s string) bool { return strings.HasPrefix(s, mirrorPrefix) }) {
			m[ref] = r
		}
	}
	if len(m) == 0 {
		t.Fatal("docs/pins.md lists no nava-mirror source")
	}
	return m
}

func TestMirrorCopiesEachImageByDigest(t *testing.T) {
	env := []string{"GH_TOKEN=not-a-token", "GH_ACTOR=nobody"}
	res := runWith(t, fakeRegistry, env, "scripts/ci/mirror-images.sh")
	if res.code != 0 {
		t.Fatalf("exit %d, want 0\n%s", res.code, res.out)
	}
	var want []string
	for ref, r := range mirrored(t) {
		want = append(want, "buildx imagetools create --tag "+r.sources[0]+ref[strings.LastIndex(ref, ":"):]+" "+r.sources[1]+"@"+r.digest)
	}
	var got []string
	for _, c := range res.calls {
		if strings.Contains(c, "imagetools create") {
			got = append(got, c)
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("copies:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if res := runWith(t, fakeRegistry, append(env, "FAKE_WRONG=sha256:0"), "scripts/ci/mirror-images.sh"); res.code == 0 {
		t.Errorf("a copy with another digest passes\n%s", res.out)
	}
	if res := runWith(t, fakeRegistry, append(env, "FAKE_REFUSE=@"), "scripts/ci/mirror-images.sh"); res.code == 0 {
		t.Errorf("a copy no source served passes\n%s", res.out)
	}
}

// packages: write stays with jobs that run on main only.
func TestOnlyMainPublishes(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(repo, ".github", "workflows", "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatal("no workflows:", err)
	}
	var writers []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var wf struct {
			Jobs map[string]struct {
				If          string `yaml:"if"`
				Permissions any    `yaml:"permissions"`
			} `yaml:"jobs"`
		}
		if err := yaml.Unmarshal(b, &wf); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, name := range slices.Sorted(maps.Keys(wf.Jobs)) {
			p, _ := wf.Jobs[name].Permissions.(map[string]any)
			if p["packages"] != "write" {
				continue
			}
			writers = append(writers, filepath.Base(f)+":"+name)
			if wf.Jobs[name].If != "github.ref == 'refs/heads/main'" {
				t.Errorf("%s: job %s has packages: write and if: %q", f, name, wf.Jobs[name].If)
			}
		}
	}
	if want := []string{"prebuilt-images.yml:mirror", "prebuilt-images.yml:publish"}; !slices.Equal(writers, want) {
		t.Errorf("jobs with packages: write: %v, want %v", writers, want)
	}
}
