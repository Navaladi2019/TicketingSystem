package compose

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// TICK-1472, TICK-1979: the builder of both stack jobs uses the pinned BuildKit, pulled first,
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
	for _, job := range []string{"stack", "stack-stories"} {
		t.Run(job, func(t *testing.T) {
			steps := wf.Jobs[job].Steps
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

			traces := index(func(s step) bool { return s.With["name"] == job+"-playwright-report" })
			if traces < run("make stack-tests JOB="+job) || traces < 0 {
				t.Fatalf("no %s-playwright-report upload after the stack cases", job)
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
		})
	}
}

// TICK-1979: main requires the check named stack. That check is the
// stack-verdict job, which reads the result of both stack jobs, so a red,
// cancelled or wrongly skipped one blocks a merge.
func TestStackVerdictGatesBothStackJobs(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Name    string `yaml:"name"`
			If      string `yaml:"if"`
			Needs   any    `yaml:"needs"`
			Timeout string `yaml:"timeout-minutes"`
			Steps   []struct {
				Run string            `yaml:"run"`
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	needs := func(job, on string) bool {
		l, _ := wf.Jobs[job].Needs.([]any)
		return slices.Contains(l, any(on))
	}
	for _, job := range []string{"stack-verdict", "full-suite", "main-red", "self-hosted-cleanup"} {
		for _, on := range []string{"stack", "stack-stories"} {
			if !needs(job, on) {
				t.Errorf("%s does not wait for %s", job, on)
			}
		}
	}
	verdict := wf.Jobs["stack-verdict"]
	// The computed name (TICK-1146): a run that skips the verdict must not report "stack".
	if name := "${{ github.event_name && 'stack' || 'stack' }}"; verdict.Name != name || wf.Jobs["stack"].Name != "stack-platform" {
		t.Errorf("stack-verdict reports check %q and stack %q, want %q and stack-platform", verdict.Name, wf.Jobs["stack"].Name, name)
	}
	// Without always() a failed stack job skips the verdict, and GitHub shows a skipped check as passed.
	// A pull request into main without ci:run or ci:full runs lint only: a green "stack" from it would open the merge while
	// a labelled run on the same commit is going, or hide that run's red one. A docs-only diff needs no stack.
	const tested = " && (github.event_name != 'pull_request' || startsWith(github.base_ref, 'TICK-')" +
		" || contains(github.event.pull_request.labels.*.name, 'ci:run') || contains(github.event.pull_request.labels.*.name, 'ci:full')" +
		" || needs.changes.outputs.docs_only == 'true')"
	if want := "always() && " + wf.Jobs["changes"].If + tested; verdict.If != want {
		t.Errorf("stack-verdict if: %s, want %s", verdict.If, want)
	}
	if len(verdict.Steps) == 0 {
		t.Fatal("no stack-verdict job")
	}
	last := verdict.Steps[len(verdict.Steps)-1]
	if strings.TrimSpace(last.Run) != "make check-stack-verdict" {
		t.Errorf("stack-verdict runs %q", last.Run)
	}
	for k, want := range map[string]string{
		"CHANGES":      "${{ needs.changes.result }}",
		"NEED_STACK":   "${{ needs.changes.outputs.stack }}",
		"NEED_STORIES": "${{ needs.changes.outputs.stack_stories }}",
		"STACK":        "${{ needs.stack.result }}",
		"STORIES":      "${{ needs.stack-stories.result }}",
	} {
		if last.Env[k] != want {
			t.Errorf("stack-verdict %s = %q, want %q", k, last.Env[k], want)
		}
	}
	if got := wf.Jobs["stack-stories"].If; got != "needs.changes.outputs.stack_stories == 'true'" {
		t.Errorf("stack-stories if: %s", got)
	}
	// Time saved goes to the margin, not to a higher or lower limit.
	for _, job := range []string{"stack", "stack-stories"} {
		if got := wf.Jobs[job].Timeout; got != "60" {
			t.Errorf("%s timeout-minutes %s, want 60", job, got)
		}
	}
}

// TICK-1472: the go test limit of integration-solo ends a hung test, with its
// goroutine dump, at least 6 minutes before GitHub cancels the job (about 1.5
// to start, 4.5 for the dump and teardown).
func TestSoloGoLimitLeavesRoomForTheDump(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Timeout string `yaml:"timeout-minutes"`
			Steps   []struct {
				Run string            `yaml:"run"`
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	solo := wf.Jobs["integration-solo"]
	m := regexp.MustCompile(`\|\| (\d+) }}$`).FindStringSubmatch(solo.Timeout)
	if m == nil {
		t.Fatalf("timeout-minutes %q", solo.Timeout)
	}
	job, _ := strconv.Atoi(m[1])
	for _, s := range solo.Steps {
		if strings.TrimSpace(s.Run) != "make test-integration" {
			continue
		}
		limit, err := time.ParseDuration(s.Env["NAVA_IT_GO_TIMEOUT"])
		if err != nil {
			t.Fatal("NAVA_IT_GO_TIMEOUT:", err)
		}
		// 840 s was not enough on a slow runner (run 49932345125).
		if limit < 18*time.Minute || limit+6*time.Minute > time.Duration(job)*time.Minute {
			t.Errorf("go test limit %s in a job of %d min", limit, job)
		}
		return
	}
	t.Error("integration-solo does not run make test-integration")
}
