package interp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp/interptest"
)

// rejectable is a harness on testdata/rejected.json: resolve has on_rejected,
// flag, the step it leads to, has not.
func rejectable(t *testing.T) (h *harness, f fixture, version, record uuid.UUID) {
	t.Helper()
	h = newHarness(t, tenantA)
	f = loadFixture(t, "testdata/rejected")
	version, record = uuid.New(), uuid.New()
	h.install(tenantA, version, f)
	h.putRecord(tenantA, record, map[string]any{})
	return h, f, version, record
}

// stepsWritten is the step of every write, in order.
func (h *harness) stepsWritten() []uuid.UUID {
	h.t.Helper()
	var out []uuid.UUID
	for _, c := range h.calls() {
		out = append(out, c.Step)
	}
	return out
}

// ADR-024 D14: a refused change goes on at on_rejected, a saved one at next.
// The next NextStep is told which way the run left the step, and ApplyStep's
// result is the only one that says so.
func TestApplyGoesWhereTheWriteWent(t *testing.T) {
	next, onRejected := exitID("next"), exitID("on_rejected")
	t.Run("saved", func(t *testing.T) {
		h, f, version, record := rejectable(t)
		h.start(version, record)
		h.wantCompleted()
		h.wantSaid(said{}, said{from: f.id(t, "pause"), exit: next}, said{from: f.id(t, "resolve"), exit: next})
		if refs := h.nextRefs(); refs[2].Step != f.id(t, "resolved") {
			t.Errorf("went on at %s, want resolved", refs[2].Step)
		}
		if got := h.stepsWritten(); len(got) != 1 || got[0] != f.id(t, "resolve") {
			t.Errorf("wrote steps %v, want resolve once", got)
		}
	})
	t.Run("refused", func(t *testing.T) {
		h, f, version, record := rejectable(t)
		h.writer.Refuse = true
		h.start(version, record)
		h.wantCompleted()
		h.wantSaid(said{}, said{from: f.id(t, "pause"), exit: next},
			said{from: f.id(t, "resolve"), exit: onRejected}, said{from: f.id(t, "flag"), exit: next})
		refs := h.nextRefs()
		if refs[2].Step != f.id(t, "flag") || refs[3].Step != f.id(t, "refused") {
			t.Errorf("went on at %s then %s, want flag then refused", refs[2].Step, refs[3].Step)
		}
		want := `{"next":"` + f.id(t, "flag").String() + `","exit":"` + onRejected.String() + `"}`
		results := 0
		for _, p := range h.dc.recorded() {
			if strings.HasPrefix(string(p), `{"next":`) {
				results++
				if string(p) != want {
					t.Errorf("ApplyStep recorded %s, want %s", p, want)
				}
			}
		}
		if results == 0 {
			t.Error("no ApplyStep result was recorded")
		}
	})
}

// Every other refusal fails the run, with on_rejected as without it.
func TestApplyFailsOnWhatIsNoRefusalOfTheChange(t *testing.T) {
	for word, tc := range map[string]struct {
		err  error
		want workerguard.Rejection
	}{
		"loop_limit": {interp.ErrLoopLimit, workerguard.RejectLoopLimit},
		"forbidden":  {interp.ErrForbidden, workerguard.RejectForbidden},
		"run_closed": {interp.ErrRunClosed, workerguard.RejectRunClosed},
		"not_found":  {interp.ErrNotFound, workerguard.RejectNotFound},
		"validation": {interp.ErrValidation, workerguard.RejectValidation},
	} {
		t.Run(word, func(t *testing.T) {
			h, f, version, record := rejectable(t)
			h.writer.Fail = tc.err
			h.start(version, record)
			wantRejected(t, h.env.GetWorkflowError(), tc.want)
			h.wantClosedAsFailed(f.id(t, "resolve"), word, version)
		})
	}
}

// What ApplyStep returns: the way out for a step with on_rejected, nothing at
// all for one without, as before ADR-024.
func TestApplyStepResult(t *testing.T) {
	f := loadFixture(t, "testdata/rejected")
	run := func(t *testing.T, w *interptest.FileWriter, step string) *interp.ApplyResult {
		t.Helper()
		root, version := t.TempDir(), uuid.New()
		if err := interptest.PutDefinition(root, tenantA, version, f.def, f.ids); err != nil {
			t.Fatal(err)
		}
		w.Root = root
		a := &interp.Activities{Tenants: activeTenants{}, Definitions: interptest.FixtureStore{Root: root}, Records: staticRecords{}, Writer: w}
		var suite testsuite.WorkflowTestSuite
		env := suite.NewTestActivityEnvironment()
		env.SetWorkerOptions(worker.Options{BackgroundActivityContext: tenantCtx()})
		env.RegisterActivityWithOptions(a.ApplyStep, activity.RegisterOptions{Name: interp.ApplyStepActivity})
		v, err := env.ExecuteActivity(interp.ApplyStepActivity, interp.StepRef{DefinitionVersionID: version, RecordID: uuid.New(), Step: f.id(t, step)})
		if err != nil {
			t.Fatal(err)
		}
		if !v.HasValue() {
			return nil
		}
		var raw json.RawMessage
		if err := v.Get(&raw); err != nil {
			t.Fatal(err)
		}
		var out *interp.ApplyResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := run(t, &interptest.FileWriter{}, "flag"); got != nil {
		t.Errorf("a step without on_rejected returned %+v, want nothing", got)
	}
	if got := run(t, &interptest.FileWriter{}, "resolve"); got == nil || got.Next != f.id(t, "resolved") || got.Exit != exitID("next") {
		t.Errorf("a saved change returned %+v, want resolved by next", got)
	}
	if got := run(t, &interptest.FileWriter{Refuse: true}, "resolve"); got == nil || got.Next != f.id(t, "flag") || got.Exit != exitID("on_rejected") {
		t.Errorf("a refused change returned %+v, want flag by on_rejected", got)
	}
}
