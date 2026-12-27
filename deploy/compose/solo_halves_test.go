package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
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
