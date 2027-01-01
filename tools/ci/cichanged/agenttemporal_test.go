package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TICK-1354: the agent-temporal job runs when the agent host, the interpreter,
// the worker guard, the outbox, go.mod, the server's version in docs/pins.md or
// the job itself changed. The other rules are the sdk job's (TestSDKChanged).
func TestAgentTemporalChanged(t *testing.T) {
	t.Parallel()
	dir, base := stagesClone(t)
	const yes, no = "agent_temporal=true", "agent_temporal=false"
	push := []string{"CI_ALL=1", "PUSH_BEFORE=" + base}
	for file, want := range map[string]string{
		"internal/ai/agent/adkhost/workflow.go": yes,
		"internal/workflow/interp/workflow.go":  yes,
		"internal/workerguard/guard.go":         yes,
		"internal/outbox/outbox.go":             yes,
		"go.mod":                                yes,
		"docs/pins.md":                          yes,
		"scripts/ci/agent-temporal-test.sh":     yes,
		".github/workflows/ci.yml":              yes,
		"internal/ai/settings/store.go":         no,
		"temporal-server/go.mod":                no,
	} {
		stagesChange(t, dir, base, func(dir string) { appendLine(t, filepath.Join(dir, filepath.FromSlash(file)), "// TICK-1354") })
		for _, env := range [][]string{nil, push} {
			if got := jobChanged(t, "agent-temporal-changed.sh", dir, base, env...); got != want {
				t.Errorf("%s %v: %s, want %s", file, env, got, want)
			}
		}
	}
	// HEAD is now whichever change came last; these two don't look at it.
	if got := jobChanged(t, "agent-temporal-changed.sh", dir, base, "CI_FULL=1", "CI_LINT_ONLY=1"); got != yes {
		t.Errorf("a full run: %s, want %s", got, yes)
	}
	if got := jobChanged(t, "agent-temporal-changed.sh", dir, base, "CI_LINT_ONLY=1"); got != no {
		t.Errorf("without ci:run: %s, want %s", got, no)
	}
}

// TICK-1354: agent-temporal may be skipped only when the changes job found no
// input of it changed (AGENT_TEMPORAL=false); that never excuses another job.
func TestFullSuiteAgentTemporal(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatal(err)
	}
	const green = "changes=success lint=success unit=success temporal-server=success agent-temporal=success integration=success integration-solo=success isolation=success commit-check-budget=success stack=success stack-stories=success coverage=success sdk=success widget=success console=success"
	for _, c := range []struct {
		job, result, changed string
		ok                   bool
	}{
		{"agent-temporal", "success", "true", true},
		{"agent-temporal", "skipped", "false", true},
		{"agent-temporal", "skipped", "true", false},
		{"agent-temporal", "skipped", "", false},
		{"agent-temporal", "failure", "false", false},
		{"temporal-server", "skipped", "false", false},
	} {
		cmd := exec.CommandContext(context.Background(), sh, filepath.Join(strings.TrimSpace(root), "scripts", "ci", "full-suite.sh"))
		cmd.Env = append(os.Environ(), "RESULTS="+strings.Replace(green, " "+c.job+"=success", " "+c.job+"="+c.result, 1),
			"AGENT_TEMPORAL="+c.changed, "TEMPORAL_SERVER=true", "SDK=true", "WIDGET=true", "FULL=true", "STACK_STORIES=true")
		if out, err := cmd.CombinedOutput(); (err == nil) != c.ok {
			t.Errorf("%s %s with %q: %v, want success %v\n%s", c.job, c.result, c.changed, err, c.ok, out)
		}
	}
}
