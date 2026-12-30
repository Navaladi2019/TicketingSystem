package interp_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// said is what a NextStep call says about the step the run just left
// (TICK-1589).
type said struct{ from, exit, taken uuid.UUID }

func saidBy(refs []interp.StepRef) []said {
	id := func(p *uuid.UUID) uuid.UUID {
		if p == nil {
			return uuid.Nil
		}
		return *p
	}
	out := make([]said, 0, len(refs))
	for _, r := range refs {
		out = append(out, said{id(r.From), id(r.FromExit), id(r.Taken)})
	}
	return out
}

// exitID is the UUID of a way out as the contract states it, not as the code
// under test computes it.
func exitID(word string) uuid.UUID { return closeCodeID("exit:" + word) }

func (h *harness) wantSaid(want ...said) {
	h.t.Helper()
	got := saidBy(h.nextRefs())
	if len(got) != len(want) {
		h.t.Fatalf("%d NextStep calls %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			h.t.Errorf("NextStep %d says %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestExitIDs(t *testing.T) {
	for word, e := range map[string]workerguard.Exit{"next": workerguard.ExitNext, "on_timeout": workerguard.ExitOnTimeout, "on_rejected": workerguard.ExitOnRejected} {
		if got := workerguard.ExitID(e); got != exitID(word) {
			t.Errorf("ExitID(%s) = %s, want %s", word, got, exitID(word))
		}
	}
	if got := workerguard.ExitID("sideways"); got != uuid.Nil {
		t.Errorf("an unknown exit has id %s, want none", got)
	}
}

// Each NextStep names the step the run left and how, and the last delivery it
// received since the one before: used, dropped, or dropped before a timeout.
// The first call names none, and no ApplyStep call names any.
func TestNextStepIsToldWhatTheRunLeftAndTook(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	other := uuid.New() // no signal of the definition
	next, onTimeout := exitID("next"), exitID("on_timeout")

	t.Run("signal used", func(t *testing.T) {
		h, f, version, record := v1(t, "high")
		h.signalAt(time.Hour, first, f.id(t, def.SignalKey("approve")))
		h.start(version, record)
		h.wantCompleted()
		h.wantSaid(said{},
			said{from: f.id(t, "cool_off"), exit: next},
			said{from: f.id(t, "await_approval"), exit: next, taken: first},
			said{from: f.id(t, "mark_approved"), exit: next})
		told := 0
		for _, p := range h.dc.recorded() {
			if bytes.Contains(p, []byte("from_step_id")) || bytes.Contains(p, []byte("from_exit")) || bytes.Contains(p, []byte(`"taken"`)) {
				told++
			}
		}
		if told != 3 {
			t.Errorf("%d recorded inputs name a step left or a signal taken, want the 3 of NextStep", told)
		}
	})
	t.Run("another signal dropped, then the one awaited", func(t *testing.T) {
		h, f, version, record := v1(t, "high")
		h.signalAt(time.Hour, first, other)
		h.signalAt(2*time.Hour, second, f.id(t, def.SignalKey("approve")))
		h.start(version, record)
		h.wantCompleted()
		h.wantSaid(said{},
			said{from: f.id(t, "cool_off"), exit: next},
			said{from: f.id(t, "await_approval"), exit: next, taken: second},
			said{from: f.id(t, "mark_approved"), exit: next})
	})
	t.Run("signals dropped, then the timeout", func(t *testing.T) {
		h, f, version, record := v1(t, "high")
		h.signalAt(time.Hour, first, other)
		h.signalPayloadAt(2*time.Hour, second, `{"signal":"`+uuid.Nil.String()+`"}`)
		h.start(version, record)
		h.wantCompleted()
		h.wantSaid(said{},
			said{from: f.id(t, "cool_off"), exit: next},
			said{from: f.id(t, "await_approval"), exit: onTimeout, taken: second})
	})
}

// A run that continued as new says nothing on its first NextStep, and a
// delivery it carried counts only once a wait takes it, used or dropped.
func TestACarriedDeliveryCountsWhenItIsTaken(t *testing.T) {
	next, onTimeout := exitID("next"), exitID("on_timeout")
	for name, dropped := range map[string]bool{"used": false, "dropped, then the timeout": true} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, tenantA)
			f := loadFixture(t, "testdata/twowaits")
			version, record := uuid.New(), uuid.New()
			h.install(tenantA, version, f)
			h.putRecord(tenantA, record, map[string]any{})
			sig, first, carried := f.id(t, def.SignalKey("approve")), uuid.New(), uuid.New()
			carriedSignal := sig
			if dropped {
				carriedSignal = uuid.New()
			}
			h.env.RegisterDelayedCallback(func() { h.env.SetContinueAsNewSuggested(true) }, time.Hour)
			h.signalAt(2*time.Hour, first, sig)
			h.signalAt(2*time.Hour, carried, carriedSignal)
			h.start(version, record)
			in := h.continued()
			h.wantSaid(said{}, said{from: f.id(t, "first_wait"), exit: next, taken: first})

			after := newHarness(t, tenantA, sameStore(h))
			after.env.SetStartTime(t0.Add(2 * time.Hour))
			after.env.ExecuteWorkflow(interp.WorkflowType, in)
			after.wantCompleted()
			if dropped {
				after.wantSaid(said{}, said{from: f.id(t, "second_wait"), exit: onTimeout, taken: carried})
				return
			}
			after.wantSaid(said{},
				said{from: f.id(t, "second_wait"), exit: next, taken: carried},
				said{from: f.id(t, "apply"), exit: next})
		})
	}
}

// NextStep hands the tracker the whole position: the directive, the cause, the
// version, what the workflow said, and the walk by the start step's real id.
func TestNextStepSavesThePosition(t *testing.T) {
	v, f := fixtureVersion(t)
	for name, step := range map[string]string{"start step": "", "later step": "is_high"} {
		t.Run(name, func(t *testing.T) {
			w := &waits{}
			a := &interp.Activities{Tenants: activeTenants{}, Definitions: versionStore{v}, Records: staticRecords{"priority": "high"}, Writer: noWrites{t}, Waits: w}
			from, exit, taken := uuid.New(), uuid.New(), uuid.New()
			ref := interp.StepRef{DefinitionVersionID: uuid.New(), RecordID: uuid.New(), Cause: uuid.New(), From: &from, FromExit: &exit, Taken: &taken}
			walk, at := f.id(t, "cool_off"), f.id(t, "cool_off")
			steps := []uuid.UUID{at}
			if step != "" {
				ref.Step = f.id(t, step)
				walk, at = ref.Step, f.id(t, "await_approval")
				steps = []uuid.UUID{walk, at}
			}
			if err := runActivity(t, a, interp.NextStepActivity, ref); err != nil {
				t.Fatal(err)
			}
			p := w.positions[0]
			if p.Directive.Step != at || p.Cause != ref.Cause || p.Version != ref.DefinitionVersionID || *p.From != from || *p.Taken != taken {
				t.Errorf("position %+v of call %+v, want step %s", p, ref, at)
			}
			if p.FromExit == nil || *p.FromExit != exit || !slices.Equal(p.Steps, steps) {
				t.Errorf("way out %v and steps %v, want %s and %v", p.FromExit, p.Steps, exit, steps)
			}
			if p.Walk.Step != walk || p.Walk.Attempt != 1 || p.Walk.ScheduledAt.IsZero() {
				t.Errorf("walk %+v, want step %s, attempt 1 and a scheduled time", p.Walk, walk)
			}
		})
	}
}
