//go:build integration

// The chain of starters (ADR-024 D8, TICK-1946): which workflows led to a run,
// written with the run's row by every start.

package pipeline_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// starters is one run's chain; nil is "not recorded".
type starters struct{ versions, steps []uuid.UUID }

func (s starters) String() string {
	if s.versions == nil || s.steps == nil {
		return fmt.Sprintf("not recorded (nil %t, %t)", s.versions == nil, s.steps == nil)
	}
	return fmt.Sprintf("versions %s, steps %s", s.versions, s.steps)
}

// noStarters: no workflow started the run.
func noStarters() starters { return starters{[]uuid.UUID{}, []uuid.UUID{}} }

// startersOf is the chain of the one run of version on record.
func startersOf(t *testing.T, e env, tenant, record, version uuid.UUID) (run uuid.UUID, s starters) {
	t.Helper()
	if err := e.super.QueryRow(context.Background(), `SELECT r.outbox_id, r.starter_version_ids, r.starter_step_ids
		FROM workflow_ref r JOIN outbox o ON o.tenant_id = r.tenant_id AND o.id = r.outbox_id
		WHERE r.tenant_id = $1 AND r.record_id = $2 AND o.payload ->> 'definition_version_id' = $3::text`,
		tenant, record, version.String()).Scan(&run, &s.versions, &s.steps); err != nil {
		t.Fatalf("the run of version %s on %s: %v", version, record, err)
	}
	return run, s
}

func wantStarters(t *testing.T, what string, got, want starters) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: starters: %s; want %s", what, got, want)
	}
}

// standAt puts run at step of version, as its last NextStep saved it.
func standAt(t *testing.T, e env, tenant, run uuid.UUID, version, step *uuid.UUID) {
	t.Helper()
	mustExec(t, e.super, "UPDATE workflow_ref SET definition_version_id = $3, step_id = $4 WHERE tenant_id = $1 AND outbox_id = $2",
		tenant, run, version, step)
}

// runWrite is a write of the run by to r, under the run's own cause.
func runWrite(t *testing.T, e env, p *pipeline.Pipeline, f tenantFixture, r pipeline.Result, by uuid.UUID, c outbox.Causation, patch map[string]any) pipeline.Result {
	t.Helper()
	cmd := wfUpdate(f, r, c, uuid.NewString(), patch)
	cmd.WorkflowRef = by
	res, err := write(context.Background(), e, p, f.id, cmd)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// A person's save starts A; A's write starts B; B's write starts C. C has A's
// step first and B's, its direct starter's, last.
func TestTICK1946_StartersOfAChainOfRuns(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	_, va := publishRecord(t, e, f, "record.created", "")
	_, vb := publishRecord(t, e, f, "record.updated", eqWhen("/summary", "by A"))
	_, vc := publishRecord(t, e, f, "record.updated", eqWhen("/summary", "by B"))
	stepA, stepB := uuid.New(), uuid.New()

	r := mustCreate(t, e, p, f, map[string]any{"title": "printer"})
	a, got := startersOf(t, e, f.id, r.RecordID, va)
	wantStarters(t, "A, from a person's save", got, noStarters())
	standAt(t, e, f.id, a, &va, &stepA)

	c := recordCause(t, e, r.RecordID)
	c.Depth++
	r = runWrite(t, e, p, f, r, a, c, map[string]any{"summary": "by A"})
	b, got := startersOf(t, e, f.id, r.RecordID, vb)
	wantStarters(t, "B, from A's write", got, starters{[]uuid.UUID{va}, []uuid.UUID{stepA}})
	standAt(t, e, f.id, b, &vb, &stepB)

	c.Depth++
	r = runWrite(t, e, p, f, r, b, c, map[string]any{"summary": "by B"})
	_, got = startersOf(t, e, f.id, r.RecordID, vc)
	wantStarters(t, "C, from B's write", got, starters{[]uuid.UUID{va, vb}, []uuid.UUID{stepA, stepB}})
}

// What the chain is when it cannot be told: NULL, never a shorter one.
// array_append(NULL, x) is {x}, so every part is missing once on its own.
func TestTICK1946_StartersThatAreNotKnown(t *testing.T) {
	e := migrated(t)
	f, other := seedDueTenant(t, e), seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	_, v := publishRecord(t, e, f, "record.updated", "")
	v0, s0, version, step := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	chain, none := starters{[]uuid.UUID{v0}, []uuid.UUID{s0}}, noStarters()
	for _, c := range []struct {
		name          string
		tenant        tenantFixture
		parent        starters
		version, step *uuid.UUID
		want          starters
	}{
		{"parent started by a workflow", f, chain, &version, &step, starters{[]uuid.UUID{v0, version}, []uuid.UUID{s0, step}}},
		{"parent started by a person", f, none, &version, &step, starters{[]uuid.UUID{version}, []uuid.UUID{step}}},
		{"parent without a chain", f, starters{}, &version, &step, starters{}},
		{"parent without a version", f, chain, nil, &step, starters{}},
		{"parent without a step", f, chain, &version, nil, starters{}},
		{"another tenant's run", other, chain, &version, &step, starters{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := mustCreate(t, e, p, f, map[string]any{"title": "printer"})
			on := r.RecordID
			if c.tenant.id != f.id {
				on = mustCreate(t, e, p, c.tenant, map[string]any{"title": "theirs"}).RecordID
			}
			parent := uuid.New()
			mustExec(t, e.super, `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_version_id, step_id, starter_version_ids, starter_step_ids)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, c.tenant.id, parent, on, outbox.InterpreterKind, c.version, c.step, c.parent.versions, c.parent.steps)
			runWrite(t, e, p, f, r, parent, workflowCausation(), map[string]any{"summary": "x"})
			_, got := startersOf(t, e, f.id, r.RecordID, v)
			wantStarters(t, "the child", got, c.want)
		})
	}
	// A deeper save that names no run: an AI's, or a workflow kind's of its own.
	r := mustCreate(t, e, p, f, map[string]any{"title": "printer"})
	runWrite(t, e, p, f, r, uuid.Nil, workflowCausation(), map[string]any{"summary": "x"})
	_, got := startersOf(t, e, f.id, r.RecordID, v)
	wantStarters(t, "a deeper save that names no run", got, starters{})
}

// A date trigger fired by a save: of a person, none; of a run, the run's chain.
func TestTICK1946_StartersOfADateAlreadyDue(t *testing.T) {
	e := migrated(t)
	f := seedDueTenant(t, e)
	p := newPipeline(e, dueSink(dueNow()))
	_, v := publishDue(t, e, f, "P0D", "")

	person := mustCreate(t, e, p, f, map[string]any{"title": "printer", "end_date": dueToday})
	_, got := startersOf(t, e, f.id, person.RecordID, v)
	wantStarters(t, "a date a person set", got, noStarters())

	r := mustCreate(t, e, p, f, map[string]any{"title": "printer"})
	parent, version, step := uuid.New(), uuid.New(), uuid.New()
	mustExec(t, e.super, `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_version_id, step_id, starter_version_ids, starter_step_ids)
		VALUES ($1, $2, $3, $4, $5, $6, '{}', '{}')`, f.id, parent, r.RecordID, outbox.InterpreterKind, version, step)
	runWrite(t, e, p, f, r, parent, workflowCausation(), map[string]any{"end_date": dueToday})
	_, got = startersOf(t, e, f.id, r.RecordID, v)
	wantStarters(t, "a date a run set", got, starters{[]uuid.UUID{version}, []uuid.UUID{step}})
}
