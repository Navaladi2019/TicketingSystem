//go:build integration

// The causation resolver and the record_changed wait tracker (P3-42, D-3-29)
// against a real PostgreSQL, as the real nava_worker role under RLS. The
// Security condition on TICK-88: an interpreter write takes its causation
// only from the workflow_cause row of the delivery that resumed the run, and
// only if that row is the run's own.

package workerguard

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// seedCause writes a workflow_cause row as the enqueuing transaction does.
func seedCause(t *testing.T, conn *pgx.Conn, tenant, ref uuid.UUID, origin uuid.UUID, depth int16) uuid.UUID {
	t.Helper()
	id := uuid.New()
	mustExec(t, conn, `INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth)
		VALUES ($1, $2, $3, $4, $5)`, tenant, id, ref, origin, depth)
	return id
}

// resolveAs runs resolveCause for workflowID in a tenant transaction of the
// context's verified tenant, as nava_worker.
func resolveAs(ctx context.Context, pool *pgxpool.Pool, workflowID string, cause uuid.UUID) (outbox.Causation, error) {
	var c outbox.Causation
	err := InTenantTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		c, err = resolveCause(ctx, tx, workflowID, cause)
		return err
	})
	return c, err
}

// ResolveCause takes the context, the transaction and the cause id, and
// nothing else: no RunInput, Delivery or StepRef value can reach it.
func TestResolveCauseTakesNoWorkflowInput(t *testing.T) {
	ft := reflect.TypeOf(ResolveCause)
	want := []reflect.Type{reflect.TypeFor[context.Context](), reflect.TypeFor[pgx.Tx](), reflect.TypeFor[uuid.UUID]()}
	if ft.NumIn() != len(want) {
		t.Fatalf("ResolveCause takes %d arguments, want %d", ft.NumIn(), len(want))
	}
	for i, w := range want {
		if ft.In(i) != w {
			t.Errorf("argument %d is %s, want %s", i, ft.In(i), w)
		}
	}
}

// The resolver returns the origin and depth + 1 of the run's own cause row,
// whatever causation the run's input or its deliveries carry; it refuses a
// row of another run, of another tenant, an unknown id, and any workflow
// that is not this tenant's interpreter run.
func TestResolveCauseOnlyFromTheRunsOwnRow(t *testing.T) {
	conn, pool := migrated(t)
	xID, x := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	_, y := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	_, bRef := seedRef(t, conn, tenantB, outbox.InterpreterKind)
	origin := uuid.New()
	own := seedCause(t, conn, tenantA, x, origin, 3)
	foreign := seedCause(t, conn, tenantA, y, uuid.New(), 0)
	otherTenant := seedCause(t, conn, tenantB, bRef, uuid.New(), 0)
	ctx := ContextWithTenant(context.Background(), tenantA)

	// The run's input and its deliveries may carry any causation (a forged
	// RunInput, Delivery or StepRef): none of it is an argument
	// (TestResolveCauseTakesNoWorkflowInput), and the result is the row's.
	got, err := resolveAs(ctx, pool, xID, own)
	if err != nil {
		t.Fatalf("own cause: %v", err)
	}
	if got != (outbox.Causation{OriginID: origin, Depth: 4}) {
		t.Errorf("own cause resolved to %+v, want (%s, 4)", got, origin)
	}

	for name, c := range map[string]struct {
		workflowID string
		cause      uuid.UUID
		want       error
	}{
		"another run's row":       {xID, foreign, ErrForeignCause},
		"another tenant's row":    {xID, otherTenant, ErrCauseNotFound},
		"unknown id":              {xID, uuid.New(), ErrCauseNotFound},
		"no cause":                {xID, uuid.Nil, ErrCauseNotFound},
		"not an interpreter run":  {"t:" + tenantA.String() + ":approval:" + x.String(), own, ErrForeignCause},
		"workflow of tenant B":    {"t:" + tenantB.String() + ":" + outbox.InterpreterKind + ":" + x.String(), own, ErrForeignCause},
		"not a relay workflow id": {"interp-" + x.String(), own, ErrForeignCause},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := resolveAs(ctx, pool, c.workflowID, c.cause); !errors.Is(err, c.want) {
				t.Errorf("resolved %+v, %v; want %v", got, err, c.want)
			}
		})
	}

	// With no verified tenant nothing is read.
	if _, err := resolveCause(context.Background(), nil, xID, own); err == nil {
		t.Error("resolved with no verified tenant")
	}
}

// waitAt is the position of a walk that waits on signal, always of one and
// the same step.
func waitAt(signal *uuid.UUID, version int64) Position {
	step := uuid.MustParse("aaaaaaaa-0000-4000-8000-000000000001")
	return Position{
		Directive:     Directive{Kind: KindWaitSignal, Step: step, WaitSeconds: 60},
		RecordChanged: signal, RecordVersion: version, Cause: step, Version: step,
		Steps: []uuid.UUID{step},
		Walk:  Walk{Step: step, ScheduledAt: time.Unix(1_800_000_000, 0), Attempt: 1},
	}
}

func waitOf(t *testing.T, conn *pgx.Conn, tenant, ref uuid.UUID) *uuid.UUID {
	t.Helper()
	var s *uuid.UUID
	if err := conn.QueryRow(context.Background(), `SELECT record_changed_signal_id FROM workflow_ref
		WHERE tenant_id = $1 AND outbox_id = $2`, tenant, ref).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The wait tracker sets and clears the calling run's
// record_changed_signal_id as nava_worker, on its own row only; a closed run
// or a run of another kind fails non-retryably and changes nothing.
func TestWaitTrackerSetsAndClearsOnlyTheRunsRow(t *testing.T) {
	conn, pool := migrated(t)
	xID, x := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	_, y := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	ctx := ContextWithTenant(context.Background(), tenantA)
	w := WaitTracker{Pool: pool}
	sig := uuid.New()
	rec := func(ref uuid.UUID) uuid.UUID {
		var r uuid.UUID
		if err := conn.QueryRow(context.Background(), `SELECT record_id FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2`,
			tenantA, ref).Scan(&r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	// The version seedRef's record has: read, not assumed.
	ver := recordVersion(t, conn, tenantA, rec(x))

	if err := w.save(ctx, xID, tenantA, rec(x), waitAt(&sig, ver)); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got := waitOf(t, conn, tenantA, x); got == nil || *got != sig {
		t.Fatalf("wait %v, want %s", got, sig)
	}
	if got := waitOf(t, conn, tenantA, y); got != nil {
		t.Errorf("another run's wait was set: %v", got)
	}
	if err := w.save(ctx, xID, tenantA, rec(x), waitAt(nil, 0)); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if got := waitOf(t, conn, tenantA, x); got != nil {
		t.Errorf("wait %v after clearing, want NULL", got)
	}

	wantNonRetryable := func(name string, err error) {
		t.Helper()
		var app *temporal.ApplicationError
		if !errors.As(err, &app) || !app.NonRetryable() {
			t.Errorf("%s: %v, want a non-retryable ApplicationError", name, err)
		}
	}
	wantNonRetryable("header tenant differs", w.save(ctx, xID, tenantB, rec(x), waitAt(&sig, ver)))
	approvalID, approval := seedRef(t, conn, tenantA, "approval")
	wantNonRetryable("not an interpreter run", w.save(ctx, approvalID, tenantA, rec(approval), waitAt(&sig, recordVersion(t, conn, tenantA, rec(approval)))))
	if got := waitOf(t, conn, tenantA, approval); got != nil {
		t.Errorf("a non-interpreter run's wait was set: %v", got)
	}
	mustExec(t, conn, `UPDATE workflow_ref SET closed_at = now() WHERE tenant_id = $1 AND outbox_id = $2`, tenantA, x)
	wantNonRetryable("closed run", w.save(ctx, xID, tenantA, rec(x), waitAt(&sig, ver)))
	if got := waitOf(t, conn, tenantA, x); got != nil {
		t.Errorf("a closed run's wait was set: %v", got)
	}
}

// The wait is set only if the record is still at the version the walk read,
// checked under FOR SHARE in the same transaction; a record that moved (or is
// gone) is the retryable ErrRecordMoved and sets nothing.
func TestWaitTrackerRefusesAMovedRecord(t *testing.T) {
	conn, pool := migrated(t)
	xID, x := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	ctx := ContextWithTenant(context.Background(), tenantA)
	w := WaitTracker{Pool: pool}
	sig := uuid.New()
	var rec uuid.UUID
	if err := conn.QueryRow(ctx, `SELECT record_id FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2`, tenantA, x).Scan(&rec); err != nil {
		t.Fatal(err)
	}
	ver := recordVersion(t, conn, tenantA, rec)
	for name, c := range map[string]struct {
		record  uuid.UUID
		version int64
	}{"lower version": {rec, ver - 1}, "higher version": {rec, ver + 1}, "no such record": {uuid.New(), ver}} {
		mustExec(t, conn, `UPDATE workflow_ref SET record_changed_signal_id = NULL WHERE tenant_id = $1 AND outbox_id = $2`, tenantA, x)
		err := w.save(ctx, xID, tenantA, c.record, waitAt(&sig, c.version))
		if !errors.Is(err, ErrRecordMoved) {
			t.Errorf("%s: %v, want ErrRecordMoved", name, err)
		}
		var app *temporal.ApplicationError
		if errors.As(err, &app) {
			t.Errorf("%s: a %T would be classified by Temporal; want a plain retryable error", name, app)
		}
		if got := waitOf(t, conn, tenantA, x); got != nil {
			t.Errorf("%s: wait %v was set", name, got)
		}
	}
	// And the version itself is accepted.
	if err := w.save(ctx, xID, tenantA, rec, waitAt(&sig, ver)); err != nil {
		t.Errorf("the current version: %v", err)
	}
}

func recordVersion(t *testing.T, conn *pgx.Conn, tenant, record uuid.UUID) int64 {
	t.Helper()
	var v int64
	if err := conn.QueryRow(context.Background(), `SELECT version FROM records WHERE tenant_id = $1 AND id = $2`, tenant, record).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// A run's causation is refused when a newer workflow_cause row of the same
// run exists (Security review of P3-42, Low): a replayed old delivery id
// cannot reset the depth. The newest row resolves.
func TestResolveCauseRefusesAnOlderRow(t *testing.T) {
	conn, pool := migrated(t)
	xID, x := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	_, y := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	ctx := ContextWithTenant(context.Background(), tenantA)
	at := func(ref uuid.UUID, depth int16, ts string) uuid.UUID {
		id := uuid.New()
		mustExec(t, conn, `INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth, created_at)
			VALUES ($1, $2, $3, $4, $5, $6::timestamptz)`, tenantA, id, ref, uuid.New(), depth, ts)
		return id
	}
	old := at(x, 7, "2026-11-01 10:00:00+00")
	newest := at(x, 1, "2026-11-01 11:00:00+00")
	// Another run's later row does not make x's row stale.
	_ = at(y, 0, "2026-11-02 10:00:00+00")

	if got, err := resolveAs(ctx, pool, xID, old); !errors.Is(err, ErrStaleCause) {
		t.Errorf("older row resolved to %+v, %v; want ErrStaleCause", got, err)
	}
	if got, err := resolveAs(ctx, pool, xID, newest); err != nil || got.Depth != 2 {
		t.Errorf("newest row resolved to %+v, %v; want depth 2", got, err)
	}
}

// The newest-cause lookup (TICK-784) returns the calling run's newest row of
// the verified tenant only: never another run's, never another tenant's, and
// refuses any workflow that is not this tenant's interpreter run.
func TestCauseTrackerReturnsOnlyTheRunsNewestRow(t *testing.T) {
	conn, pool := migrated(t)
	xID, x := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	_, y := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	emptyID, _ := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	_, _ = seedRef(t, conn, tenantB, outbox.InterpreterKind) // seeds tenant B
	ctx := ContextWithTenant(context.Background(), tenantA)
	at := func(tenant, ref uuid.UUID, ts string) uuid.UUID {
		id := uuid.New()
		mustExec(t, conn, `INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth, created_at)
			VALUES ($1, $2, $3, $4, 0, $5::timestamptz)`, tenant, id, ref, uuid.New(), ts)
		return id
	}
	_ = at(tenantA, x, "2026-11-01 10:00:00+00")
	newest := at(tenantA, x, "2026-11-01 11:00:00+00")
	_ = at(tenantA, y, "2026-11-02 10:00:00+00")
	_ = at(tenantB, x, "2026-11-03 10:00:00+00") // tenant B, same ref

	c := CauseTracker{Pool: pool}
	if got, err := c.newestCause(ctx, xID, tenantA); err != nil || got != newest {
		t.Errorf("newest = %s, %v; want %s", got, err, newest)
	}
	for name, tc := range map[string]struct {
		ctx        context.Context
		workflowID string
		tenant     uuid.UUID
		want       error
	}{
		"run with no row":        {ctx, emptyID, tenantA, ErrCauseNotFound},
		"tenant not the guard's": {ctx, xID, tenantB, ErrForeignCause},
		"not an interpreter run": {ctx, "t:" + tenantA.String() + ":approval:" + x.String(), tenantA, ErrForeignCause},
		"workflow of tenant B":   {ctx, "t:" + tenantB.String() + ":" + outbox.InterpreterKind + ":" + x.String(), tenantA, ErrForeignCause},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := c.newestCause(tc.ctx, tc.workflowID, tc.tenant); !errors.Is(err, tc.want) {
				t.Errorf("newest = %s, %v; want %v", got, err, tc.want)
			}
		})
	}
	if _, err := c.newestCause(context.Background(), xID, tenantA); err == nil {
		t.Error("looked up with no verified tenant")
	}
}

// TICK-785: causeSQL's newest-cause check is index-backed. Planned as
// nava_worker under RLS with sequential and bitmap scans priced out, the
// EXISTS probe must be a range scan of workflow_cause_ref_newest
// (tenant_id, ref_outbox_id, created_at, outbox_id), not a walk of every
// cause row of the tenant through workflow_cause_pkey. Evidence at 2.1M rows:
// docs/data/workflow-definitions.md.
func TestCauseSQLNewestCheckUsesIndex(t *testing.T) {
	conn, pool := migrated(t)
	_, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	cause := seedCause(t, conn, tenantA, ref, uuid.New(), 0)
	ctx := ContextWithTenant(context.Background(), tenantA)
	var plan string
	err := InTenantTx(ctx, pool, func(tx pgx.Tx) error {
		for _, s := range []string{"SET LOCAL enable_seqscan = off", "SET LOCAL enable_bitmapscan = off"} {
			if _, err := tx.Exec(ctx, s); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, "EXPLAIN (COSTS OFF) "+causeSQL, tenantA, cause)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return err
			}
			plan += line + "\n"
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("EXPLAIN causeSQL: %v", err)
	}
	t.Logf("causeSQL plan:\n%s", plan)
	if !strings.Contains(plan, "workflow_cause_ref_newest on workflow_cause n") {
		t.Errorf("the newest-cause probe does not use workflow_cause_ref_newest:\n%s", plan)
	}
}
