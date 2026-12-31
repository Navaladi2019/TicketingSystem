package interp_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// aiVersion is an AI step "help", then a condition "acted" on what it did.
func aiVersion(t *testing.T) *interp.Version {
	t.Helper()
	d, err := def.Parse([]byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"help","steps":[
{"key":"help","type":"agent","agent":{"key":"triage","version":1},"apply":{"actions":["triage"]},"next":"done","on_rejected":"done","on_timeout":"done","on_error":"acted"},
{"key":"acted","type":"condition","applied":"help","then":"done","else":"fallback"},
{"key":"fallback","type":"update_record","set":{"priority":"low"},"next":"done"},{"key":"done","type":"end"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	ids, err := def.AssignStepIDs(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &interp.Version{Definition: d, StepIDs: ids}
}

// fakeApplied answers every step the same and records the calls.
type fakeApplied struct {
	ran   bool
	err   error
	calls [][2]uuid.UUID // tenant, step
}

func (f *fakeApplied) Applied(_ context.Context, tenant, step uuid.UUID) (bool, error) {
	f.calls = append(f.calls, [2]uuid.UUID{tenant, step})
	return f.ran, f.err
}

func nextStep(t *testing.T, v *interp.Version, from string, applied interp.AppliedSource) (workerguard.Directive, error) {
	t.Helper()
	a := &interp.Activities{Tenants: activeTenants{}, Definitions: versionStore{v: v}, Records: staticRecords{"priority": "high"}, Writer: noWrites{t}, Applied: applied}
	return a.NextStep(tenantCtx(), interp.StepRef{DefinitionVersionID: uuid.New(), RecordID: uuid.New(), Step: v.StepIDs[from]})
}

// NextStep at an AI step answers the step itself: it evaluates nothing and
// names no way out (ADR-012-A3 P9).
func TestADR012A3NextStepAtAnAIStep(t *testing.T) {
	v, applied := aiVersion(t), &fakeApplied{ran: true}
	d, err := nextStep(t, v, "help", applied)
	if want := (workerguard.Directive{Step: v.StepIDs["help"], Kind: workerguard.KindAgent}); err != nil || d != want {
		t.Errorf("directive %+v, %v; want %+v", d, err, want)
	}
	if len(applied.calls) != 0 {
		t.Errorf("it asked what the step did: %v", applied.calls)
	}
}

// ADR-012-A3 P15: the condition goes by what the AI step's run did, and asks
// for the step it names, in the run's tenant.
func TestADR012A3ConditionOnApplied(t *testing.T) {
	v := aiVersion(t)
	for ran, want := range map[bool]string{true: "done", false: "fallback"} {
		applied := &fakeApplied{ran: ran}
		d, err := nextStep(t, v, "acted", applied)
		if err != nil || d.Step != v.StepIDs[want] {
			t.Errorf("applied %v: stopped at %v, %v; want %s", ran, d.Step, err, want)
		}
		if len(applied.calls) != 1 || applied.calls[0] != [2]uuid.UUID{tenantA, v.StepIDs["help"]} {
			t.Errorf("asked for %v, want tenant A and the step help", applied.calls)
		}
	}
}

// Without an answer the run must not go on as if nothing had run: the fallback
// would do again what the AI did.
func TestADR012A3ConditionOnAppliedFailsClosed(t *testing.T) {
	v, boom := aiVersion(t), errors.New("connection reset")
	if d, err := nextStep(t, v, "acted", &fakeApplied{err: boom}); !errors.Is(err, boom) || d.Step != uuid.Nil {
		t.Errorf("directive %+v, %v; want the store's error, to be retried", d, err)
	}
	_, err := nextStep(t, v, "acted", nil)
	wantRejected(t, err, workerguard.RejectStep)
	delete(v.StepIDs, "help")
	_, err = nextStep(t, v, "acted", &fakeApplied{ran: true})
	wantRejected(t, err, workerguard.RejectNotFound)
}
