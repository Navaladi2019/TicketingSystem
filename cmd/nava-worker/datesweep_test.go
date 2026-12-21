package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
)

// TestRegisterDateSweep: the worker registers date.sweep beside the sealer,
// and exactly its two activities under their fixed names; with workflows
// off, the activities only.
func TestRegisterDateSweep(t *testing.T) {
	for _, workflows := range []bool{true, false} {
		r := &recordingRegistry{}
		registerDateSweep(r, &datesweep.Activities{}, workflows)
		want := []string{}
		if workflows {
			want = []string{datesweep.WorkflowType}
		}
		if !slices.Equal(r.workflows, want) && (len(want) != 0 || len(r.workflows) != 0) {
			t.Errorf("workflows on %v: %v, want %v", workflows, r.workflows, want)
		}
		if a := []string{datesweep.BookActivity, datesweep.SweepActivity}; !slices.Equal(r.activities, a) {
			t.Errorf("activities %v, want %v", r.activities, a)
		}
	}
	if datesweep.WorkflowType != "date.sweep" {
		t.Errorf("workflow type %q, want date.sweep (the Authorizer's)", datesweep.WorkflowType)
	}
}

// NAVA_DATE_SWEEP_INTERVAL outside 1 minute to 1 hour stops the worker at
// start, naming the variable and not echoing the value.
func TestRunRefusesABadDateSweepInterval(t *testing.T) {
	for _, v := range []string{"59s", "61m", "soon"} {
		env := map[string]string{
			"NAVA_TEMPORAL_ADDRESS": "127.0.0.1:1",
			"NAVA_DATABASE_URL":     "postgres://nava_worker@127.0.0.1:1/nava",
			datesweep.IntervalEnv:   v,
		}
		err := run(t.Context(), lookup(env), &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), datesweep.IntervalEnv) || strings.Contains(err.Error(), v) {
			t.Errorf("%s=%s: run = %v, want an error naming the variable, not the value", datesweep.IntervalEnv, v, err)
		}
	}
}
