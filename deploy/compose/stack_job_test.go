package compose

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TICK-1472: the stack job's builder uses the pinned BuildKit, pulled first,
// and a failed case leaves its Playwright traces.
func TestStackJobBuildKitAndTraces(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		Run  string            `yaml:"run"`
		Uses string            `yaml:"uses"`
		If   string            `yaml:"if"`
		With map[string]string `yaml:"with"`
	}
	var wf struct {
		Jobs map[string]struct {
			Steps []step `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	steps := wf.Jobs["stack"].Steps
	index := func(match func(step) bool) int { return slices.IndexFunc(steps, match) }
	run := func(cmd string) int {
		return index(func(s step) bool { return strings.TrimSpace(s.Run) == cmd })
	}

	pull := run("make buildkit-pull")
	buildx := index(func(s step) bool { return strings.HasPrefix(s.Uses, "docker/setup-buildx-action@") })
	if pull < 0 || buildx < pull || run("make ci-builder") < pull {
		t.Errorf("make buildkit-pull is step %d, want it before both builders", pull)
	}
	if buildx >= 0 && steps[buildx].With["driver-opts"] != "image=${{ env.BUILDKIT_IMAGE }}" {
		t.Errorf("setup-buildx-action driver-opts %q, want the pulled BuildKit", steps[buildx].With["driver-opts"])
	}

	traces := index(func(s step) bool { return s.With["name"] == "stack-playwright-report" })
	if traces < run("make stack-tests JOB=stack") || traces < 0 {
		t.Fatal("no stack-playwright-report upload after the stack cases")
	}
	if s := steps[traces]; !strings.Contains(s.If, "always()") || !strings.Contains(s.If, "steps.cases-stack.outcome == 'failure'") {
		t.Errorf("traces upload has if: %s; it must run when the cases failed", s.If)
	}
	paths := strings.Fields(steps[traces].With["path"])
	for _, p := range []string{"console/playwright-report", "console/test-results", "widget/playwright-report", "widget/test-results"} {
		if !slices.Contains(paths, p) {
			t.Errorf("traces upload leaves out %s", p)
		}
	}
}
