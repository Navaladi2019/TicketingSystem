//go:build integration

// When a walk is logged (ADR-024 D6, TICK-1946), against a real PostgreSQL as
// nava_worker under RLS. The whole interpreter over it is in
// internal/records/pipeline/position_integration_test.go.

package workerguard

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// logOf is a run's log rows, by walk_step_id.
func logOf(t *testing.T, conn *pgx.Conn, tenant, ref uuid.UUID) map[string]map[string]any {
	t.Helper()
	rows, err := conn.Query(context.Background(), "SELECT to_jsonb(l) FROM workflow_walk_log l WHERE tenant_id = $1 AND run_id = $2", tenant, ref)
	if err != nil {
		t.Fatal(err)
	}
	raws, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, raw := range raws {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		out[m["walk_step_id"].(string)] = m
	}
	return out
}

func ids(us ...uuid.UUID) []any {
	out := make([]any, 0, len(us))
	for _, u := range us {
		out = append(out, u.String())
	}
	return out
}

func TestWalkLog_WhenARowIsWritten(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	w := WaitTracker{Pool: pool}
	ctx := ContextWithTenant(context.Background(), tenantA)
	next := ExitID(ExitNext)
	start, check, ask, apply := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	save := func(p Position) map[string]map[string]any {
		t.Helper()
		if err := w.save(ctx, id, tenantA, uuid.New(), p); err != nil {
			t.Fatal(err)
		}
		return logOf(t, conn, tenantA, ref)
	}
	walk := func(from *uuid.UUID, scheduled, attempt int, steps ...uuid.UUID) Position {
		p := timerAt(from, steps[0], steps[len(steps)-1], scheduled, attempt)
		p.Steps = steps
		if from != nil {
			p.FromExit = &next
		}
		return p
	}

	// No step before it and no row yet: the run's first walk.
	first := save(walk(nil, 10, 1, start))
	if r := first[start.String()]; len(first) != 1 || r["from_step_id"] != nil || r["from_exit"] != nil || !reflect.DeepEqual(r["steps"], ids(start)) {
		t.Fatalf("the first walk: %v", first)
	}
	// The same walk again: its steps, and no more.
	if again := save(walk(nil, 10, 2, start)); !reflect.DeepEqual(again, first) {
		t.Errorf("a repeat of the first walk: %v, want %v", again, first)
	}

	// A walk that comes from a step.
	second := save(walk(&start, 20, 1, check, ask))
	r := second[check.String()]
	if len(second) != 2 || r["from_step_id"] != start.String() || r["from_exit"] != next.String() || !reflect.DeepEqual(r["steps"], ids(check, ask)) {
		t.Fatalf("the second walk: %v", second)
	}
	// Its repeat found another way through: the steps are corrected, the time stays.
	elsewhere := save(walk(&start, 20, 2, check, apply))[check.String()]
	want := map[string]any{}
	for k, v := range r {
		want[k] = v
	}
	want["steps"] = ids(check, apply)
	if !reflect.DeepEqual(elsewhere, want) {
		t.Errorf("a repeat that went elsewhere: %v, want %v", elsewhere, want)
	}

	// A continue-as-new walks from where the run stands and comes from no step:
	// that step has no row, and gets none.
	before := logOf(t, conn, tenantA, ref)
	if after := save(walk(nil, 30, 1, apply)); !reflect.DeepEqual(after, before) {
		t.Errorf("a continue-as-new: %v, want %v", after, before)
	}

	// A from without its way out, as an older worker sends it, is no from.
	half := walk(&apply, 40, 1, ask)
	half.FromExit = nil
	if after := save(half); !reflect.DeepEqual(after, before) {
		t.Errorf("a walk with no way out: %v, want %v", after, before)
	}
}

// A position that is not saved is not logged.
func TestWalkLog_ARefusedSaveLogsNothing(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	w := WaitTracker{Pool: pool}
	ctx := ContextWithTenant(context.Background(), tenantA)
	next := ExitID(ExitNext)
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	walk := func(from *uuid.UUID, step uuid.UUID, scheduled int) Position {
		p := timerAt(from, step, step, scheduled, 1)
		p.Steps = []uuid.UUID{step}
		if from != nil {
			p.FromExit = &next
		}
		return p
	}
	for _, p := range []Position{walk(nil, a, 10), walk(&a, b, 20)} {
		if err := w.save(ctx, id, tenantA, uuid.New(), p); err != nil {
			t.Fatal(err)
		}
	}
	before := logOf(t, conn, tenantA, ref)
	if len(before) != 2 {
		t.Fatalf("%d entries, want 2", len(before))
	}
	if err := w.save(ctx, id, tenantA, uuid.New(), walk(&a, c, 15)); !errors.Is(err, ErrLateAttempt) {
		t.Errorf("a late attempt: %v, want ErrLateAttempt", err)
	}
	mustExec(t, conn, "UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE tenant_id = $1 AND outbox_id = $2", tenantA, ref)
	if err := w.save(ctx, id, tenantA, uuid.New(), walk(&b, c, 30)); err == nil {
		t.Error("a closed run was saved")
	}
	if after := logOf(t, conn, tenantA, ref); !reflect.DeepEqual(after, before) {
		t.Errorf("the log changed from %v to %v", before, after)
	}
}
