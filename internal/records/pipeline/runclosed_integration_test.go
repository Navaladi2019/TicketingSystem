//go:build integration

// An ApplyStep of a run that is closed writes nothing (TICK-1676, ADR-024
// "Stop and retry"; CI-13, the write half): the worker's RecordWriter through
// the real pipeline, as nava_worker under RLS.

package pipeline_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// closingRun is a run of f on a new record, with a cause, and its step write.
type closingRun struct {
	f                tenantFixture
	record, run, key uuid.UUID
	cause            uuid.UUID
}

func newClosingRun(t *testing.T, e env, f tenantFixture) closingRun {
	t.Helper()
	r := closingRun{f: f, record: mustCreate(t, e, newPipeline(e, nil), f, map[string]any{"title": "printer"}).RecordID, key: uuid.New()}
	r.run, _ = openRun(t, e, f, r.record, false)
	r.cause = seedCauseRow(t, e, f.id, r.run, uuid.New(), 0, time.Now())
	return r
}

func (r closingRun) apply(t *testing.T, w worker) error {
	t.Helper()
	return asRun(t, r.f.id, r.run, func(ctx context.Context) error {
		return w.writer.Write(ctx, r.f.id, r.record, uuid.New(), r.cause, r.key.String(), map[string]any{"summary": "stepped"})
	})
}

func waitForWorkerLockWait(t *testing.T, e env, sessions int64) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for int64(count(t, e.super, `SELECT count(*) FROM pg_stat_activity WHERE usename = 'nava_worker' AND wait_event_type = 'Lock'`)) < sessions {
		if time.Now().After(deadline) {
			t.Fatalf("fewer than %d nava_worker sessions wait for a lock", sessions)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// holder is a superuser transaction on a connection of its own.
func holder(t *testing.T, e env) pgx.Tx {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.ConnectConfig(ctx, e.super.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

// CI-13: the run ends while its ApplyStep waits for the record. The step then
// writes nothing.
func TestApplyStepWritesNothingOnceItsRunIsClosed(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	w := newWorker(t, e)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		during string // $1 is the run
		want   error
	}{
		"stopped":    {`UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1`, interp.ErrRunClosed},
		"purged":     {`DELETE FROM workflow_ref WHERE outbox_id = $1`, interp.ErrRunClosed},
		"still open": {`SELECT 1 FROM workflow_ref WHERE outbox_id = $1`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := newClosingRun(t, e, f)
			before := footprintOf(t, e, f.id, r.record)
			tx := holder(t, e)
			if _, err := tx.Exec(ctx, `SELECT 1 FROM records WHERE id = $1 FOR UPDATE`, r.record); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- r.apply(t, w) }()
			waitForWorkerLockWait(t, e, 1)
			if _, err := tx.Exec(ctx, tc.during, r.run); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, tc.want) {
				t.Errorf("ApplyStep = %v, want %v", err, tc.want)
			}
			got := footprintOf(t, e, f.id, r.record)
			if tc.want != nil && got != before {
				t.Errorf("after the refusal %+v, want %+v", got, before)
			}
			if tc.want == nil && got.version != before.version+1 {
				t.Errorf("record at version %d, want the write", got.version)
			}
		})
	}
}

// CI-13, the other order: once the step holds its run's row, a close waits for
// it, and the write stands.
func TestCloseWaitsForAWriteThatCameFirst(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	w := newWorker(t, e)
	ctx := context.Background()
	r := newClosingRun(t, e, f)

	// The holder takes the step's write key, so the step stops after it locked
	// its run and before it commits.
	tx := holder(t, e)
	if _, err := tx.Exec(ctx, `INSERT INTO record_write_keys (tenant_id, idempotency_key, definition_id, action, record_id, number, version, schema_version, audit_entry_id)
		SELECT r.tenant_id, $2, r.entity_definition_id, 'update', r.id, '', 2, 1, gen_random_uuid() FROM records r WHERE r.id = $1`, r.record, r.key.String()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.apply(t, w) }()
	waitForWorkerLockWait(t, e, 1)

	_, err := e.super.Exec(ctx, `SELECT 1 FROM workflow_ref WHERE outbox_id = $1 FOR NO KEY UPDATE NOWAIT`, r.run)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "55P03" {
		t.Errorf("locking the run's row as a close does: %v, want 55P03: the step does not hold it", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("ApplyStep: %v", err)
	}
	mustExec(t, e.super, `UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1`, r.run)
	if got := footprintOf(t, e, f.id, r.record); got.version != 2 || got.summary != "stepped" {
		t.Errorf("record %+v, want the step's write", got)
	}
}

// A repeat of a step that was saved before its run closed still succeeds, and
// writes nothing again.
func TestSavedStepRepeatsAfterItsRunClosed(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	w := newWorker(t, e)
	r := newClosingRun(t, e, f)
	if err := r.apply(t, w); err != nil {
		t.Fatal(err)
	}
	saved := footprintOf(t, e, f.id, r.record)
	mustExec(t, e.super, `UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1`, r.run)
	if err := r.apply(t, w); err != nil {
		t.Errorf("repeat = %v, want the saved success", err)
	}
	if got := footprintOf(t, e, f.id, r.record); got != saved {
		t.Errorf("after the repeat %+v, want %+v", got, saved)
	}
}

// A tenant A run whose workflow id names tenant B's open run finds no row of
// its own: it is refused, and does not lock B's row.
func TestApplyStepDoesNotTakeAnotherTenantsRunForItsOwn(t *testing.T) {
	e := migrated(t)
	a, b := seedTenant(t, e), seedTenant(t, e)
	w := newWorker(t, e)
	ctx := context.Background()
	r, ofB := newClosingRun(t, e, a), newClosingRun(t, e, b)
	before := footprintOf(t, e, a.id, r.record)
	r.run = ofB.run
	r.cause = seedCauseRow(t, e, a.id, r.run, uuid.New(), 0, time.Now())

	// B's row stays locked throughout: a step that reached it would wait.
	tx := holder(t, e)
	if _, err := tx.Exec(ctx, `SELECT 1 FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2 FOR UPDATE`, b.id, ofB.run); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.apply(t, w) }()
	select {
	case err := <-done:
		if !errors.Is(err, interp.ErrRunClosed) {
			t.Errorf("ApplyStep = %v, want ErrRunClosed", err)
		}
	case <-time.After(30 * time.Second):
		t.Error("ApplyStep waits for tenant B's row")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if got := footprintOf(t, e, a.id, r.record); got != before {
		t.Errorf("tenant A's record %+v, want %+v", got, before)
	}
}
