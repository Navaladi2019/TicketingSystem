package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
)

// TestRegisterRunCheck: the worker registers run.check beside date.sweep,
// and exactly its two activities under their fixed names; with workflows
// off, the activities only.
func TestRegisterRunCheck(t *testing.T) {
	for _, workflows := range []bool{true, false} {
		r := &recordingRegistry{}
		registerRunCheck(r, &runcheck.Activities{}, workflows)
		want := []string{}
		if workflows {
			want = []string{runcheck.WorkflowType}
		}
		if !slices.Equal(r.workflows, want) && (len(want) != 0 || len(r.workflows) != 0) {
			t.Errorf("workflows on %v: %v, want %v", workflows, r.workflows, want)
		}
		if a := []string{runcheck.BookActivity, runcheck.CheckActivity}; !slices.Equal(r.activities, a) {
			t.Errorf("activities %v, want %v", r.activities, a)
		}
	}
	if runcheck.WorkflowType != "run.check" {
		t.Errorf("workflow type %q, want run.check (the Authorizer's)", runcheck.WorkflowType)
	}
}

// NAVA_RUN_CHECK_INTERVAL outside 1 minute to 1 hour stops the worker at
// start, naming the variable and not echoing the value.
func TestRunRefusesABadRunCheckInterval(t *testing.T) {
	for _, v := range []string{"59s", "61m", "soon"} {
		env := map[string]string{
			"NAVA_TEMPORAL_ADDRESS": "127.0.0.1:1",
			"NAVA_DATABASE_URL":     "postgres://nava_worker@127.0.0.1:1/nava",
			runcheck.IntervalEnv:    v,
		}
		err := run(t.Context(), lookup(env), &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), runcheck.IntervalEnv) || strings.Contains(err.Error(), v) {
			t.Errorf("%s=%s: run = %v, want an error naming the variable, not the value", runcheck.IntervalEnv, v, err)
		}
	}
}
