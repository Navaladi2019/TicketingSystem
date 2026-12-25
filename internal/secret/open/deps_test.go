package open_test

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

const (
	repoRoot    = "../../.."
	modulePath  = "github.com/Navaladi2019/TicketingSystem"
	openPackage = modulePath + "/internal/secret/open"
)

// checkDeps applies ADR-023 D9 to one program and everything it links.
func checkDeps(program string, deps []string) error {
	return nil
}

// checkBuildTags reports a Dockerfile that builds with tags, so that the plain
// go list below would no longer describe what ships.
func checkBuildTags(dockerfile string) error {
	return nil
}

func TestCheckDeps(t *testing.T) {
	const wrapper = modulePath + "/internal/script"
	refused := map[string]struct {
		program string
		deps    []string
	}{
		"nava-core with open":                 {"nava-core", []string{"fmt", openPackage}},
		"a new program with open":             {"nava-other", []string{openPackage}},
		"a package below open":                {"nava-core", []string{openPackage + "/x"}},
		"an engine reached through a wrapper": {"nava-worker", []string{"fmt", wrapper, "github.com/dop251/goja", openPackage}},
	}
	for _, engine := range []string{
		"plugin", "github.com/dop251/goja", "rogchap.com/v8go", "github.com/tetratelabs/wazero",
		"github.com/bytecodealliance/wasmtime-go", "modernc.org/quickjs", "github.com/robertkrimen/otto",
		"github.com/yuin/gopher-lua", "go.starlark.net",
	} {
		refused[engine] = struct {
			program string
			deps    []string
		}{"nava-inbound", []string{openPackage, engine}}
		refused["below "+engine] = struct {
			program string
			deps    []string
		}{"nava-secrets", []string{engine + "/v2/sub", openPackage}}
	}
	for name, tc := range refused {
		if err := checkDeps(tc.program, tc.deps); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, tc := range map[string]struct {
		program string
		deps    []string
	}{
		"nava-inbound with open":             {"nava-inbound", []string{"fmt", openPackage}},
		"nava-worker with open":              {"nava-worker", []string{"fmt", openPackage}},
		"nava-secrets with open":             {"nava-secrets", []string{"fmt", openPackage}},
		"nava-core that only locks":          {"nava-core", []string{modulePath + "/internal/secret"}},
		"an engine without open":             {"nava-script", []string{"github.com/dop251/goja"}},
		"a package that only starts like it": {"nava-worker", []string{openPackage, "plugins", "github.com/dop251/gojax", "go.starlark.network"}},
	} {
		if err := checkDeps(tc.program, tc.deps); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckBuildTags(t *testing.T) {
	for name, dockerfile := range map[string]string{
		"literal":                  "RUN go build -tags netgo ./cmd/x",
		"literal with =":           "RUN go build -tags=netgo ./cmd/x",
		"two dashes":               "RUN go build --tags=netgo ./cmd/x",
		"quoted literal":           `RUN go build -tags "netgo" ./cmd/x`,
		"literal beside the ARG":   `RUN go build -tags "${NAVA_BUILD_TAGS},netgo" ./cmd/x`,
		"other variable":           `RUN go build -tags "$TAGS" ./cmd/x`,
		"default in the expansion": `RUN go build -tags "${NAVA_BUILD_TAGS:-netgo}" ./cmd/x`,
		"continued line":           "RUN CGO_ENABLED=0 go build \\\n  -tags \\\n  netgo ./cmd/x",
		"second build":             "RUN go build -tags \"\" ./cmd/x && go build -tags netgo ./cmd/y",
		"through GOFLAGS":          "ENV GOFLAGS=-tags=netgo\nRUN go build ./cmd/x",
		"ARG default":              "ARG NAVA_BUILD_TAGS=netgo\nRUN go build -tags \"${NAVA_BUILD_TAGS}\" ./cmd/x",
		"quoted ARG default":       "ARG NAVA_BUILD_TAGS=\"netgo\"",
		"ENV":                      "ENV NAVA_BUILD_TAGS netgo",
	} {
		if err := checkBuildTags(dockerfile); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, dockerfile := range map[string]string{
		"no tags":           "RUN CGO_ENABLED=0 go build -trimpath -o /out/x ./cmd/x",
		"empty ARG":         "ARG NAVA_BUILD_TAGS=\"\"\nRUN go build -trimpath -tags \"${NAVA_BUILD_TAGS}\" -o /out/x ./cmd/x",
		"ARG with no value": "ARG NAVA_BUILD_TAGS\nRUN go build -tags=$NAVA_BUILD_TAGS ./cmd/x",
		"comment":           "# build with -tags interptest for tests\nRUN go build ./cmd/x",
	} {
		if err := checkBuildTags(dockerfile); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// ADR-023 D9, check 1, on the programs as they ship: linux/amd64, no cgo, no
// build tags (deploy/compose/<program>/Dockerfile).
func TestOnlyListedProgramsUnlock(t *testing.T) {
	if got := reflect.TypeFor[open.Opener]().PkgPath(); got != openPackage {
		t.Fatalf("package open moved to %s: change openPackage", got)
	}
	dockerfiles, err := filepath.Glob(repoRoot + "/deploy/compose/*/Dockerfile")
	if err != nil || len(dockerfiles) == 0 {
		t.Fatalf("no Dockerfiles found: %v", err)
	}
	for _, f := range dockerfiles {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkBuildTags(string(b)); err != nil {
			t.Errorf("%s: %v; this test lists dependencies without tags, so it no longer checks what ships", f, err)
		}
	}

	entries, err := os.ReadDir(repoRoot + "/cmd")
	if err != nil {
		t.Fatal(err)
	}
	roots := []string{"cmd", "internal"} // directories that the programs are built from
	programs := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		programs++
		deps := listDeps(t, e.Name())
		if err := checkDeps(e.Name(), deps); err != nil {
			t.Error(err)
		}
		for _, d := range deps {
			if rel, ok := strings.CutPrefix(d, modulePath+"/"); ok {
				if top, _, _ := strings.Cut(rel, "/"); !slices.Contains(roots, top) {
					roots = append(roots, top)
				}
			}
		}
	}
	if programs == 0 {
		t.Fatal("no programs in cmd")
	}
	touchSources(t, roots)
}

func listDeps(t *testing.T, program string) []string {
	t.Helper()
	// -tags= also overrides a -tags in the caller's GOFLAGS.
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-tags=", "./cmd/"+program)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			t.Fatalf("go list ./cmd/%s: %v\n%s", program, err, exit.Stderr)
		}
		t.Fatalf("go list ./cmd/%s: %v", program, err)
	}
	deps := strings.Fields(string(out))
	if !slices.Contains(deps, path.Join(modulePath, "cmd", program)) {
		t.Fatalf("go list ./cmd/%s didn't list the program itself", program)
	}
	return deps
}

// touchSources opens what go list read. Go's test cache only sees files that
// the test itself opens; without this, a cached pass would hide a new import.
func touchSources(t *testing.T, roots []string) {
	t.Helper()
	touch := func(name string) error {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		return f.Close()
	}
	if err := touch(repoRoot + "/go.mod"); err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		err := filepath.WalkDir(filepath.Join(repoRoot, root), func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return err
			}
			return touch(name)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

var _ = []any{bufio.ScanLines, fmt.Sprint, regexp.MustCompile} // red commit only
