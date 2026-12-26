package open_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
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

// checkDeps applies ADR-023 D9 to one program, named by its path below cmd/, and
// everything it links.
func checkDeps(program string, deps []string) error {
	contains := func(module string) bool {
		return slices.ContainsFunc(deps, func(d string) bool {
			return d == module || strings.HasPrefix(d, module+"/")
		})
	}
	if !contains(openPackage) {
		return nil
	}
	if !slices.Contains([]string{"nava-inbound", "nava-worker", "nava-secrets"}, program) {
		return fmt.Errorf("%s contains %s, but may not unlock secrets (ADR-023 D3, D9)", program, openPackage)
	}
	for _, engine := range []string{ // TICK-705's choice joins this list
		"plugin",
		"github.com/dop251/goja",
		"rogchap.com/v8go",
		"github.com/tetratelabs/wazero",
		"github.com/bytecodealliance/wasmtime-go",
		"modernc.org/quickjs",
		"github.com/robertkrimen/otto",
		"github.com/yuin/gopher-lua",
		"go.starlark.net",
	} {
		if contains(engine) {
			return fmt.Errorf("%s contains both %s and the engine %s: tenant code would run beside a private key (ADR-023 D9)", program, openPackage, engine)
		}
	}
	return nil
}

// checkBuildTags reports a Dockerfile that may build with tags, so that the
// plain go list below would no longer describe what ships. It knows the two
// forms in use, an empty ARG and a flag that passes it on, and refuses any
// other mention.
func checkBuildTags(dockerfile string) error {
	text := regexp.MustCompile(`(?m)^[ \t]*#.*\n?`).ReplaceAllString(strings.ReplaceAll(dockerfile, "\r\n", "\n"), "")
	text = regexp.MustCompile(`\\[ \t]*\n`).ReplaceAllString(text, "") // joined as Docker does
	text = regexp.MustCompile(`(?m)^ARG NAVA_BUILD_TAGS=""$`).ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, ` -tags "${NAVA_BUILD_TAGS}" `, " ")
	for line := range strings.Lines(text) {
		if strings.Contains(line, "-tags") || strings.Contains(line, "NAVA_BUILD_TAGS") {
			return fmt.Errorf("may build with tags: %s", strings.TrimSpace(line))
		}
	}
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
		"a program below an allowed one":      {"nava-worker/x", []string{openPackage}},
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
		"literal":                   "RUN go build -tags netgo ./cmd/x",
		"literal with =":            "RUN go build -tags=netgo ./cmd/x",
		"two dashes":                "RUN go build --tags=netgo ./cmd/x",
		"quoted literal":            `RUN go build -tags "netgo" ./cmd/x`,
		"literal beside the ARG":    `RUN go build -tags "${NAVA_BUILD_TAGS},netgo" ./cmd/x`,
		"other variable":            `RUN go build -tags "$TAGS" ./cmd/x`,
		"default in the expansion":  `RUN go build -tags "${NAVA_BUILD_TAGS:-netgo}" ./cmd/x`,
		"continued line":            "RUN CGO_ENABLED=0 go build \\\n  -tags \\\n  netgo ./cmd/x",
		"second build":              "RUN go build -tags \"\" ./cmd/x && go build -tags netgo ./cmd/y",
		"through GOFLAGS":           "ENV GOFLAGS=-tags=netgo\nRUN go build ./cmd/x",
		"ARG default":               "ARG NAVA_BUILD_TAGS=netgo\nRUN go build -tags \"${NAVA_BUILD_TAGS}\" ./cmd/x",
		"quoted ARG default":        "ARG NAVA_BUILD_TAGS=\"netgo\"",
		"ENV":                       "ENV NAVA_BUILD_TAGS netgo",
		"quoted flag":               `RUN go build "-tags" netgo ./cmd/x`,
		"exec form":                 `RUN ["go","build","-tags","netgo","./cmd/x"]`,
		"set in the RUN line":       `RUN NAVA_BUILD_TAGS=netgo go build -tags "${NAVA_BUILD_TAGS}" ./cmd/x`,
		"exported in the RUN line":  `RUN export NAVA_BUILD_TAGS=netgo && go build -tags "${NAVA_BUILD_TAGS}" ./cmd/x`,
		"flag cut by a line break":  "RUN go build -ta\\\ngs netgo ./cmd/x",
		"space after the backslash": "RUN go build -ta\\ \ngs netgo ./cmd/x",
		"ARG with two names":        `ARG NAVA_BUILD_TAGS="" X=1`,
		"ARG with no value":         "ARG NAVA_BUILD_TAGS\nRUN go build ./cmd/x",
	} {
		if err := checkBuildTags(dockerfile); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, dockerfile := range map[string]string{
		"no tags":   "RUN CGO_ENABLED=0 go build -trimpath -o /out/x ./cmd/x",
		"empty ARG": "ARG NAVA_BUILD_TAGS=\"\"\nRUN go build -trimpath -tags \"${NAVA_BUILD_TAGS}\" -o /out/x ./cmd/x",
		"comment":   "# build with -tags interptest for tests\nRUN go build ./cmd/x",
	} {
		if err := checkBuildTags(dockerfile); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// ADR-023 D9, check 1, on the programs as they ship: linux, no cgo, no build
// tags (deploy/compose/<program>/Dockerfile).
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

	errs, roots := checkPrograms(t, repoRoot)
	for _, err := range errs {
		t.Error(err)
	}
	touchSources(t, roots)
}

// The programs that only a full listing finds: one below another program, and
// one that imports package open on one architecture.
func TestCheckProgramsFindsHiddenOnes(t *testing.T) {
	root := t.TempDir()
	const main = "package main\n\nfunc main() {}\n"
	const importOpen = "package main\n\nimport _ \"" + openPackage + "\"\n"
	for name, content := range map[string]string{
		"go.mod":                          "module " + modulePath + "\n\ngo 1.27.0\n",
		"internal/secret/open/open.go":    "package open\n",
		"cmd/nava-core/main.go":           main,
		"cmd/nava-worker/main.go":         importOpen + "\nfunc main() {}\n",
		"cmd/nava-worker/unlock/main.go":  importOpen + "\nfunc main() {}\n",
		"cmd/nava-relay/main.go":          main,
		"cmd/nava-relay/zz_arm64.go":      importOpen,
		"cmd/nava-purge/main.go":          main,
		"cmd/nava-purge/zz_amd64.go":      importOpen,
		"cmd/nava-db/main.go":             main,
		"cmd/nava-db/zz_windows.go":       importOpen,
		"cmd/nava-core/helper/library.go": "package helper\n\nimport _ \"" + openPackage + "\"\n",
	} {
		name = filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	errs, _ := checkPrograms(t, root)
	var got []string
	for _, err := range errs {
		got = append(got, strings.Fields(err.Error())[0])
	}
	slices.Sort(got)
	got = slices.Compact(got) // once per architecture
	if want := []string{"nava-purge", "nava-relay", "nava-worker/unlock"}; !slices.Equal(got, want) {
		t.Errorf("refused %v, want %v", got, want)
	}
}

// checkPrograms applies checkDeps to every program of the module at root, for
// both architectures: the Dockerfiles set none, so an image gets the one it is
// built on. It also returns the directories that the programs are built from.
func checkPrograms(t *testing.T, root string) (errs []error, roots []string) {
	t.Helper()
	roots = []string{"cmd", "internal"}
	for _, arch := range []string{"amd64", "arm64"} {
		for program, deps := range listPrograms(t, root, arch) {
			if err := checkDeps(program, deps); err != nil {
				errs = append(errs, fmt.Errorf("%w (linux/%s)", err, arch))
			}
			for _, d := range deps {
				if rel, ok := strings.CutPrefix(d, modulePath+"/"); ok {
					if top, _, _ := strings.Cut(rel, "/"); !slices.Contains(roots, top) {
						roots = append(roots, top)
					}
				}
			}
		}
	}
	return errs, roots
}

// listPrograms returns what each main package below cmd/ links, by its path
// there: what go list -deps prints for it, but from one call for all of them,
// which is many times faster.
func listPrograms(t *testing.T, root, arch string) map[string][]string {
	t.Helper()
	// -tags= also overrides a -tags in the caller's GOFLAGS.
	cmd := exec.CommandContext(t.Context(), "go", "list", "-tags=",
		"-f", `{{if eq .Name "main"}}{{.ImportPath}}{{range .Deps}} {{.}}{{end}}{{end}}`, "./cmd/...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			t.Fatalf("go list: %v\n%s", err, exit.Stderr)
		}
		t.Fatalf("go list: %v", err)
	}
	programs := map[string][]string{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		program, ok := strings.CutPrefix(f[0], modulePath+"/cmd/")
		if !ok || !slices.Contains(f, "runtime") {
			t.Fatalf("go list gave an unexpected path or no dependencies for %s", f[0])
		}
		programs[program] = f[1:]
	}
	if _, ok := programs["nava-core"]; !ok {
		t.Fatal("go list didn't list nava-core")
	}
	return programs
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
