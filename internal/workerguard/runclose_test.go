package workerguard

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// TestCloseCodesAreFixed pins every word and the UUID it has in histories: a
// change to either breaks runs in flight and stored rows. The words are the
// contract's (TICK-1676; position_refused is ADR-024-E2's).
func TestCloseCodesAreFixed(t *testing.T) {
	space := uuid.MustParse("8f1d3c2a-6b5e-4f70-9a81-0c2d3e4f5a6b")
	want := []string{
		"not_found", "bad_input", "step_invalid", "directive_invalid", "validation", "illegal_transition",
		"forbidden", "loop_limit", "run_closed", "position_refused", "timeout", "canceled", "other",
	}
	if len(closeCodes) != len(want) {
		t.Fatalf("%d codes, want %d", len(closeCodes), len(want))
	}
	for i, w := range want {
		c := closeCodes[i]
		if c.word != w || c.id != uuid.NewSHA1(space, []byte(w)) {
			t.Errorf("code %d is %s %s, want %s", i, c.word, c.id, w)
		}
		if got := codeWord(c.id); got != w {
			t.Errorf("codeWord(%s) = %s, want %s", c.id, got, w)
		}
	}
	if got := codeWord(uuid.New()); got != "other" {
		t.Errorf("codeWord of an unknown UUID = %s, want other", got)
	}
}

func TestFailureCode(t *testing.T) {
	timeout := temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_START_TO_CLOSE, errors.New("late"))
	cases := map[string]struct {
		err  error
		want string
	}{
		"timeout":                 {timeout, "timeout"},
		"canceled":                {temporal.NewCanceledError(), "canceled"},
		"withheld":                {temporal.NewApplicationError(opaqueMessage, ErrTypeOpaque), "other"},
		"plain":                   {errors.New("boom"), "other"},
		"guard":                   {guardError(guardContinueAsNew, outcomeMismatch), "other"},
		"a refused save":          {ErrLateAttempt, "position_refused"},
		"a rejection's type only": {temporal.NewApplicationError("workflow rejected: "+recordData, ErrTypeWorkflowRejected), "other"},
		"a rejection's text only": {temporal.NewApplicationError(rejectionPrefix+string(RejectNotFound), "x"), "other"},
	}
	words := []string{"not_found", "bad_input", "step_invalid", "directive_invalid", "validation", "illegal_transition",
		"forbidden", "loop_limit", "run_closed"}
	for i, r := range allRejections() {
		cases[string(r)] = struct {
			err  error
			want string
		}{Rejected(r), words[i]}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := codeWord(FailureCode(c.err)); got != c.want {
				t.Errorf("FailureCode = %s, want %s", got, c.want)
			}
		})
	}
}

// CI-5: the guard lets the close's three UUIDs into the history, and refuses a
// code sent as text, even one of the fixed words.
func TestCloseInputPassesTheGuardOnlyAsUUIDs(t *testing.T) {
	run := func(t *testing.T, arg any) (*harness, bool) {
		h := newHarness(t, idOf(tenantA))
		ran := false
		h.env.RegisterActivityWithOptions(func(context.Context, *CloseInput) error { ran = true; return nil },
			activity.RegisterOptions{Name: CloseWorkflowRefActivity})
		h.env.ExecuteWorkflow(func(ctx workflow.Context) error {
			ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute})
			return workflow.ExecuteActivity(ctx, CloseWorkflowRefActivity, arg).Get(ctx, nil)
		})
		return h, ran
	}
	h, ran := run(t, CloseInput{Code: FailureCode(Rejected(RejectValidation))}) // step and version empty
	if err := h.env.GetWorkflowError(); err != nil || !ran {
		t.Fatalf("UUIDs: %v, ran %v; want the activity to run", err, ran)
	}
	h.wantNoAlerts()

	h, ran = run(t, map[string]string{"step": uuid.NewString(), "code": "validation", "version": uuid.NewString()})
	wantGuardError(t, h.env.GetWorkflowError(), guardActivityArgs, outcomeRecordData)
	if ran {
		t.Error("the close ran with a code sent as text")
	}
}
