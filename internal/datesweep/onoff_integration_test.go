//go:build integration

// TICK-1883 (ADR-024 D5, PLAN-024 D-24-13) against a real PostgreSQL: a
// date.due workflow that is switched off is not swept, does not keep the chain
// going and does not age the oldest completed sweep. The switch itself and
// what starts after it is switched on again are in onoff_switch_integration_test.go.

package datesweep_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
)

// switchOffAt switches def off as of at (an SQL expression), with the audit
// entry the commit check wants.
func switchOffAt(t *testing.T, e itEnv, def uuid.UUID, at string) {
	t.Helper()
	mustExec(t, e.super, `WITH r AS (UPDATE workflow_definitions SET enabled = false, switched_off_at = `+at+` WHERE id = $1 RETURNING tenant_id, id)
		INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		SELECT tenant_id, gen_random_uuid(), 'config', 'disable', 'workflow_definition', id, 'system', 'system', sha256(''::bytea) FROM r`, def)
}

func TestSwitchedOffIsNotSwept(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	off, on := publishDue(t, e, f, "P0D", "", nil), publishDue(t, e, f, "P0D", "", nil)
	r := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	switchOffAt(t, e, off.id, "now()")
	sweep(t, e, f, at("2027-03-31"))
	if n := starts(t, e, off.version, r); n != 0 {
		t.Errorf("%d starts of the workflow that is off, want 0", n)
	}
	if got := sweptThrough(t, e, f, off); got != "" {
		t.Errorf("swept_through %q of the workflow that is off, want it unchanged", got)
	}
	if n := starts(t, e, on.version, r); n != 1 {
		t.Errorf("%d starts of the workflow that is on, want 1", n)
	}
}

// Switched off between two records of one sweep: nothing more starts, and the
// sweep does not move its state.
func TestSwitchedOffDuringASweepStopsTheDefinition(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	for range 3 {
		create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	}
	s := sweeper(e, at("2027-03-31"), nil)
	done := false
	datesweep.SetAfterPage(s, func(uuid.UUID) {
		if !done {
			done = true
			switchOffAt(t, e, d.id, "now()")
		}
	})
	if _, err := s.Sweep(asTenant(f.id)); err != nil {
		t.Fatal(err)
	}
	if n := starts(t, e, d.version, uuid.Nil); !done || n != 0 {
		t.Errorf("switched off %v, then %d starts, want 0", done, n)
	}
	if got := sweptThrough(t, e, f, d); got != "" {
		t.Errorf("swept_through %q, want unchanged", got)
	}
}

func TestChainEndsWhenEveryDateWorkflowIsOff(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d1, d2 := publishDue(t, e, f, "P0D", "", nil), publishDue(t, e, f, "P0D", "", nil)
	if err := ensureChain(e, f.id); err != nil {
		t.Fatal(err)
	}
	run := func() head {
		t.Helper()
		self := *readHead(t, e, f.id).next
		dispatch(t, e, self)
		if err := datesweep.Book(asTenant(f.id), e.worker, self); err != nil {
			t.Fatal(err)
		}
		return readHead(t, e, f.id)
	}
	switchOffAt(t, e, d1.id, "now()")
	if run().next == nil {
		t.Fatal("the chain ended with one date workflow still on")
	}
	switchOffAt(t, e, d2.id, "now()")
	if h := run(); h.next != nil {
		t.Errorf("head %+v with every date workflow off, want the chain ended", h)
	}
}

// A workflow that has been off for days is no longer swept; it must not set
// off the "sweep stuck" alert.
func TestOldestCompletedLeavesOutSwitchedOffWorkflows(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	off, on := publishDue(t, e, f, "P0D", "", nil), publishDue(t, e, f, "P0D", "", nil)
	mustExec(t, e.super, `UPDATE date_sweep_state SET last_completed_at = now() - interval '5 days' WHERE definition_id = $1`, off.id)
	mustExec(t, e.super, `UPDATE date_sweep_state SET last_completed_at = now() - interval '1 hour' WHERE definition_id = $1`, on.id)
	switchOffAt(t, e, off.id, "now() - interval '5 days'")
	oldest, ok, err := datesweep.OldestCompleted(asTenant(f.id), e.worker)
	if err != nil || !ok {
		t.Fatalf("oldest completed: %v, %v", ok, err)
	}
	if age := time.Since(oldest); age > 2*time.Hour {
		t.Errorf("oldest completed sweep is %s old, want the hour of the workflow that is on", age)
	}
	switchOffAt(t, e, on.id, "now()")
	if _, ok, err := datesweep.OldestCompleted(asTenant(f.id), e.worker); err != nil || ok {
		t.Errorf("with every workflow off: found %v (%v), want none", ok, err)
	}
}
