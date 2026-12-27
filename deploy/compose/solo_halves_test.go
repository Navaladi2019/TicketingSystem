package compose

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TICK-1890: integration-solo runs on two runners, and internal/server is
// split between them. Every shard of every solo package runs on exactly one
// of the two, and the packages are the ones the integration job leaves out;
// otherwise tests are dropped, or run twice, with every job green.
func TestSoloHalvesRunEveryShardOnce(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "ci", "test-integration.sh"))
	if err != nil {
		t.Fatal(err)
	}
	entries := func(name string) []string {
		m := regexp.MustCompile(`(?m)^` + name + `="([^"]+)"$`).FindSubmatch(script)
		if m == nil {
			t.Fatalf("test-integration.sh does not set %s", name)
		}
		return strings.Fields(string(m[1]))
	}
	num := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	runs := map[string][]int{} // package: how often each of its shards runs
	for _, half := range []string{"solo_half_1", "solo_half_2"} {
		for _, e := range entries(half) {
			f := strings.Split(e, ":")
			if len(f) < 2 {
				t.Fatalf("%s: %q has no shard count", half, e)
			}
			n := num(f[1])
			from, to := 1, n
			if len(f) == 3 {
				a, b, _ := strings.Cut(f[2], "-")
				from, to = num(a), num(b)
			}
			if runs[f[0]] == nil {
				runs[f[0]] = make([]int, n)
			}
			if len(runs[f[0]]) != n || from < 1 || to > n || from > to {
				t.Fatalf("%s: %q does not fit %d shards", half, e, len(runs[f[0]]))
			}
			for i := from; i <= to; i++ {
				runs[f[0]][i-1]++
			}
		}
	}
	var left []string
	for _, e := range entries("solo_all") {
		p, _, _ := strings.Cut(e, ":")
		left = append(left, p)
		if len(runs[p]) == 0 {
			t.Errorf("%s runs in neither half", p)
		}
	}
	for p, shards := range runs {
		if !slices.Contains(left, p) {
			t.Errorf("%s runs in the integration job too", p)
		}
		for i, c := range shards {
			if c != 1 {
				t.Errorf("%s shard %d runs %d times, want once", p, i+1, c)
			}
		}
	}

	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Strategy struct {
				Matrix map[string]any `yaml:"matrix"`
			} `yaml:"strategy"`
			Steps []struct {
				Run string            `yaml:"run"`
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	solo := wf.Jobs["integration-solo"]
	if got := solo.Strategy.Matrix["half"]; !reflect.DeepEqual(got, []any{1, 2}) || len(solo.Strategy.Matrix) != 1 {
		t.Errorf("integration-solo matrix %v, want half: [1, 2]", solo.Strategy.Matrix)
	}
	for _, s := range solo.Steps {
		if strings.TrimSpace(s.Run) == "make test-integration" {
			if got := s.Env["NAVA_IT_PART"]; got != "solo-${{ matrix.half }}" {
				t.Errorf("NAVA_IT_PART %q does not follow the matrix", got)
			}
			return
		}
	}
	t.Error("integration-solo does not run make test-integration")
}

// TICK-1890: a half tells suiteran which tests the other half runs (-skip),
// never which tests it runs itself (-run). The tests to run come from go test
// -list, so with -run a suite missing from that list would be expected by
// neither half and lost with CI green. Runs the script with a stand-in docker
// and go.
func TestSoloHalvesExpectEveryTestNotInTheOtherHalf(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("needs a POSIX sh and its tools; minutes long in Git Bash")
	}
	bin := t.TempDir()
	stubs := map[string]string{
		"docker": `case $1 in inspect) echo running healthy ;; port) echo 127.0.0.1:5432 ;; esac
`,
		"go": `case "$*" in
*" -list "*) for i in 1 2 3 4 5 6 7 8 9 10 11 12 13; do echo "Test${i}x"; done ;;
*suiteran*) echo "$*" >"$STUB_OUT" ;;
*testlog*) cat >/dev/null ;;
*" -json "*)
    while [ $# -gt 0 ]; do [ "$1" != -run ] || re=$2; shift; done
    echo "$re" | tr -d '^()$' | tr '|' '\n' | sed 's/.*/{"Action":"run","Test":"&"}/' ;;
esac
`,
	}
	for name, body := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil { //nolint:gosec // a stub the test runs
			t.Fatal(err)
		}
	}
	// internal/server has six shards, dealt round-robin: 1 to 4 run in half 1.
	for half, other := range map[string]string{
		"solo-1": "Test5x|Test11x|Test6x|Test12x",
		"solo-2": "Test1x|Test7x|Test13x|Test2x|Test8x|Test3x|Test9x|Test4x|Test10x",
	} {
		t.Run(half, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "suiteran")
			cmd := exec.CommandContext(t.Context(), sh, filepath.Join("..", "..", "scripts", "ci", "test-integration.sh"))
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"STUB_OUT="+out, "NAVA_IT_PART="+half, "NAVA_IT_SOLO=", "NAVA_IT_COVERAGE=")
			if log, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, log)
			}
			got, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			if want := " -tags integration -skip ^(" + other + ")$ -in "; !strings.Contains(string(got), want) {
				t.Errorf("suiteran was called with\n%s\nwant%s", got, want)
			}
		})
	}
}
