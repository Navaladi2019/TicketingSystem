package stackcases

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// jobsRun returns the job= values the steps of ci.yml run, one entry per step.
func jobsRun(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, j := range wf.Jobs {
		for _, s := range j.Steps {
			if v, ok := strings.CutPrefix(strings.TrimSpace(s.Run), "make stack-tests JOB="); ok {
				out = append(out, v)
			}
		}
	}
	slices.Sort(out)
	return out
}

// jobViolations returns one message per case that a full run does not run
// exactly once (TICK-1979). healthy gates every stack that make stack-up
// starts, so it runs once on each; temporal_confinement has job=none because
// temporal_isolation runs it.
func jobViolations(cases map[string]stackCase, run []string) []string {
	var out []string
	for i, j := range run {
		if i > 0 && run[i-1] == j {
			out = append(out, "ci.yml runs JOB="+j+" twice")
		}
	}
	for name, c := range cases {
		switch {
		case name == "healthy":
			for _, j := range run {
				if j != "stack-internal" && !slices.Contains(c.jobs, j) {
					out = append(out, "healthy does not gate the stack of JOB="+j)
				}
			}
		case slices.Equal(c.jobs, []string{"none"}):
			if name != "temporal_confinement" {
				out = append(out, "case "+name+" has job=none: no CI job runs it")
			}
		case len(c.jobs) != 1:
			out = append(out, "case "+name+" runs in several jobs: "+strings.Join(c.jobs, ","))
		case !slices.Contains(run, c.jobs[0]):
			out = append(out, "case "+name+" has job="+c.jobs[0]+", which no step of ci.yml runs")
		}
		// stack-stories runs only on a full run, so a smoke case there would
		// leave the fast runs.
		if c.smoke && !slices.Contains(c.jobs, "stack") {
			out = append(out, "case "+name+" is tier=smoke but not in job=stack: a fast run would leave it out")
		}
	}
	return out
}

func TestEveryCaseRunsOnceInAFullRun(t *testing.T) {
	cases, jobs := registry(t), jobsRun(t)
	if want := []string{"stack", "stack-db", "stack-internal", "stack-stories"}; !slices.Equal(jobs, want) {
		t.Errorf("ci.yml runs the stack cases of %v, want %v", jobs, want)
	}
	for _, v := range jobViolations(cases, jobs) {
		t.Error(v)
	}

	// Mutation check: each way of losing or repeating a case is reported.
	for what, c := range map[string]stackCase{
		"no job":            {name: "x", jobs: []string{"none"}},
		"a job nobody runs": {name: "x", jobs: []string{"stack-gone"}},
		"two jobs":          {name: "x", jobs: []string{"stack", "stack-stories"}},
		"smoke, full only":  {name: "x", jobs: []string{"stack-stories"}, smoke: true},
	} {
		if got := jobViolations(map[string]stackCase{"x": c}, jobs); len(got) != 1 {
			t.Errorf("%s: got %v, want one violation", what, got)
		}
	}
}

// A laptop's `make stack-tests` and `task stack:test` run every case that
// needs the main stack: every job but stack-internal, which starts its own.
func TestLocalRunsCoverEveryJob(t *testing.T) {
	want := slices.DeleteFunc(jobsRun(t), func(j string) bool { return j == "stack-internal" })
	for file, re := range map[string]string{
		"make/stack.mk": `(?m)^JOB \?= (\S+)$`,
		"Taskfile.yml":  `run-cases\.sh run (\S+)`,
	} {
		b, err := os.ReadFile(filepath.Join(repoRoot, file))
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(re).FindSubmatch(b)
		if m == nil {
			t.Errorf("%s: no list of jobs", file)
			continue
		}
		got := strings.Split(string(m[1]), ",")
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s runs %v, want %v", file, got, want)
		}
	}
}
