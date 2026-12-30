//go:build integration

// The saved position of a run (TICK-1589, ADR-021 "Saving workflow positions",
// ADR-021-E1) against a real PostgreSQL, as nava_worker under RLS. The whole
// interpreter over it, with an attempt that really commits late, is CI-11 in
// internal/records/pipeline/position_integration_test.go.

package workerguard

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// rowOf is every column of a run's workflow_ref row, by name.
func rowOf(t *testing.T, conn *pgx.Conn, tenant, ref uuid.UUID) map[string]any {
	t.Helper()
	var raw []byte
	if err := conn.QueryRow(context.Background(), "SELECT to_jsonb(r) FROM workflow_ref r WHERE tenant_id = $1 AND outbox_id = $2", tenant, ref).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// seedSignalRow is a dispatched signal numbered seq to the run ref of tenant.
func seedSignalRow(t *testing.T, conn *pgx.Conn, tenant, ref uuid.UUID, seq int64) uuid.UUID {
	t.Helper()
	id := uuid.New()
	mustExec(t, conn, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, dispatched_at)
		VALUES ($1, $2, $3, gen_random_uuid()::text, $4, $5, now())`, id, tenant, outbox.InterpreterSignalKind, outbox.InterpreterKind+":"+ref.String(), seq)
	return id
}

// at is the scheduled time n seconds after a fixed instant.
func at(n int) time.Time { return time.Unix(1_800_000_000+int64(n), 0) }

// timerAt is the position of a walk from walk to step, a timer of an hour.
func timerAt(from *uuid.UUID, walk, step uuid.UUID, scheduled, attempt int) Position {
	return Position{
		Directive: Directive{Kind: KindTimer, Step: step, WaitSeconds: 3600},
		Cause:     uuid.New(), Version: uuid.New(), From: from,
		Walk:  Walk{Step: walk, ScheduledAt: at(scheduled), Attempt: int32(attempt)},
		Steps: []uuid.UUID{walk},
	}
}

// The eleven cases ADR-021-E1's rule was checked on, against the real
// statement, and its known exception (TICK-1589). saved is the step the run is
// on and walked the step the last accepted walk began at, both nil at first. A
// refused attempt changes nothing, signal_taken_seq included.
func TestCI11_FenceCases(t *testing.T) {
	conn, pool := migrated(t)
	steps := map[string]uuid.UUID{"S": uuid.New(), "P": uuid.New(), "Q": uuid.New(), "R": uuid.New(), "R2": uuid.New(), "T": uuid.New(), "new": uuid.New()}
	step := func(k string) *uuid.UUID {
		if k == "" {
			return nil
		}
		id := steps[k]
		return &id
	}
	w := WaitTracker{Pool: pool}
	ctx := ContextWithTenant(context.Background(), tenantA)
	for _, c := range []struct {
		name               string
		saved, walked      string
		scheduled, attempt int
		// the attempt that comes now
		from, walk  string
		s, a        int
		to          string
		wantRefused bool
	}{
		{"first walk, nothing saved", "", "", 0, 0, "", "S", 10, 1, "new", false},
		{"next walk, later clock", "P", "S", 10, 1, "P", "Q", 20, 1, "new", false},
		{"next walk, clock went backwards", "P", "S", 10, 1, "P", "Q", 5, 1, "new", false},
		{"continue-as-new, clock went backwards", "P", "S", 10, 1, "", "P", 5, 1, "P", false},
		{"repeat of the same walk, higher attempt", "R", "Q", 20, 1, "P", "Q", 20, 2, "R", false},
		{"same walk scheduled again after a suspension", "R", "Q", 20, 3, "P", "Q", 90, 1, "R", false},
		{"late attempt 1 after attempt 2 of the same walk", "R", "Q", 20, 2, "P", "Q", 20, 1, "R", true},
		{"late attempt after the next walk", "T", "R2", 30, 1, "P", "Q", 20, 1, "R", true},
		{"late attempt after the next walk, clock went backwards", "T", "R2", 5, 1, "P", "Q", 20, 1, "R", true},
		{"late attempt from before the suspension", "R", "Q", 90, 1, "P", "Q", 20, 3, "R", true},
		{"late attempt 1 of a walk that ends where it began", "S", "S", 10, 2, "", "S", 10, 1, "S", true},
		// Not one of the eleven: the walk that already saved, sent once more
		// (its result was lost), writes the same again.
		{"the same attempt again", "R", "Q", 20, 1, "P", "Q", 20, 1, "R", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
			if c.saved != "" {
				mustExec(t, conn, `UPDATE workflow_ref SET step_id = $3, cause = $3, walk_step_id = $4, walk_scheduled_at = $5, walk_attempt = $6,
					wait_until = now(), signal_taken_seq = 1 WHERE tenant_id = $1 AND outbox_id = $2`,
					tenantA, ref, step(c.saved), step(c.walked), at(c.scheduled), c.attempt)
			}
			p := timerAt(step(c.from), steps[c.walk], steps[c.to], c.s, c.a)
			signal := seedSignalRow(t, conn, tenantA, ref, 5)
			p.Taken = &signal
			before := rowOf(t, conn, tenantA, ref)
			err := w.save(ctx, id, tenantA, uuid.New(), p)
			after := rowOf(t, conn, tenantA, ref)
			if c.wantRefused {
				if !errors.Is(err, ErrLateAttempt) {
					t.Errorf("error %v, want ErrLateAttempt", err)
				}
				if app, ok := errors.AsType[*temporal.ApplicationError](err); !ok || app.Type() != ErrTypePositionRefused || app.NonRetryable() {
					t.Errorf("error %#v, want a retryable %s", err, ErrTypePositionRefused)
				}
				if !reflect.DeepEqual(before, after) {
					t.Errorf("a refused attempt changed the row\nbefore %v\nafter  %v", before, after)
				}
				return
			}
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if after["step_id"] != steps[c.to].String() || after["walk_step_id"] != steps[c.walk].String() || after["walk_attempt"] != float64(c.a) || after["signal_taken_seq"] != 5.0 {
				t.Errorf("row %v, want step %s, walk %s, attempt %d and 5 signals taken", after, steps[c.to], steps[c.walk], c.a)
			}
		})
	}
}

// wait_until is the database's clock plus the step's wait, set when the step
// changes and kept by a retry and by the first walk of a run that continued as
// new; a step with no wait has none.
func TestPosition_WaitEnd(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	w := WaitTracker{Pool: pool}
	ctx := ContextWithTenant(context.Background(), tenantA)
	first, second, last := uuid.New(), uuid.New(), uuid.New()
	save := func(p Position) *time.Time {
		t.Helper()
		if err := w.save(ctx, id, tenantA, uuid.New(), p); err != nil {
			t.Fatal(err)
		}
		var until *time.Time
		if err := conn.QueryRow(ctx, "SELECT wait_until FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2", tenantA, ref).Scan(&until); err != nil {
			t.Fatal(err)
		}
		return until
	}
	var now time.Time
	if err := conn.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	began := save(timerAt(nil, first, first, 10, 1))
	if began == nil || began.Before(now.Add(time.Hour)) || began.After(now.Add(time.Hour+time.Minute)) {
		t.Fatalf("wait ends at %v, want an hour after %v", began, now)
	}
	if again := save(timerAt(nil, first, first, 10, 2)); again == nil || !again.Equal(*began) {
		t.Errorf("a retry moved the end of the wait from %v to %v", began, again)
	}
	if again := save(timerAt(nil, first, first, 500, 1)); again == nil || !again.Equal(*began) {
		t.Errorf("the first walk after a continue-as-new moved the end of the wait from %v to %v", began, again)
	}
	next := timerAt(&first, second, second, 600, 1)
	next.Directive.Kind, next.Directive.WaitSeconds = KindWaitSignal, 7200
	if got := save(next); got == nil || got.Sub(*began) < 50*time.Minute {
		t.Errorf("the next step's wait ends at %v, want about two hours from now", got)
	}
	for _, k := range []Kind{KindUpdateRecord, KindEnd} {
		p := timerAt(&second, last, last, 700, 1)
		p.Directive = Directive{Kind: k, Step: last}
		if got := save(p); got != nil {
			t.Errorf("%v: wait ends at %v, want none", k, got)
		}
		second, last = last, uuid.New()
	}
}

// signal_taken_seq is the number of the run's own signal that Taken names, and
// never goes down; an id of another run, of another tenant or of nothing
// leaves it, and the step goes on.
func TestPosition_SignalTaken(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	_, other := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	_, _ = seedRef(t, conn, tenantB, outbox.InterpreterKind) // seeds tenant B
	w := WaitTracker{Pool: pool}
	ctx := ContextWithTenant(context.Background(), tenantA)
	low, high := seedSignalRow(t, conn, tenantA, ref, 3), seedSignalRow(t, conn, tenantA, ref, 7)
	unknown := uuid.New()
	foreignRun := seedSignalRow(t, conn, tenantA, other, 50)
	foreignTenant := seedSignalRow(t, conn, tenantB, ref, 60) // tenant B, the same run id
	step := uuid.New()
	var from *uuid.UUID
	for i, c := range []struct {
		name  string
		taken *uuid.UUID
		want  float64
	}{
		{"none", nil, 0},
		{"the run's own", &low, 3},
		{"none after one", nil, 3},
		{"another run's", &foreignRun, 3},
		{"another tenant's", &foreignTenant, 3},
		{"unknown", &unknown, 3},
		{"a higher one", &high, 7},
		{"a lower one", &low, 7},
	} {
		p := timerAt(from, step, step, 10*i, 1)
		p.Taken = c.taken
		if err := w.save(ctx, id, tenantA, uuid.New(), p); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		row := rowOf(t, conn, tenantA, ref)
		if row["signal_taken_seq"] != c.want {
			t.Errorf("%s: signal_taken_seq %v, want %v", c.name, row["signal_taken_seq"], c.want)
		}
		if row["step_id"] != step.String() {
			t.Errorf("%s: the run is at %v, want %s", c.name, row["step_id"], step)
		}
		left := step
		from, step = &left, uuid.New()
	}
	if got := rowOf(t, conn, tenantA, other)["signal_taken_seq"]; got != 0.0 {
		t.Errorf("the other run's signal_taken_seq is %v, want 0", got)
	}
}

// ADR-024-E2 D5 (E2-4): only the hourly check writes needs_attention_at. A walk
// that saves its position leaves it as it is.
func TestPosition_LeavesTheAttentionFlagAlone(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	mustExec(t, conn, "UPDATE workflow_ref SET needs_attention_at = '2026-12-30T01:02:03Z' WHERE tenant_id = $1 AND outbox_id = $2", tenantA, ref)
	before := rowOf(t, conn, tenantA, ref)["needs_attention_at"]
	step := uuid.New()
	if err := (WaitTracker{Pool: pool}).save(ContextWithTenant(context.Background(), tenantA), id, tenantA, uuid.New(), timerAt(nil, step, step, 10, 1)); err != nil {
		t.Fatal(err)
	}
	row := rowOf(t, conn, tenantA, ref)
	if before == nil || row["needs_attention_at"] != before || row["step_id"] != step.String() {
		t.Errorf("flag %v, then %v at step %v; want it kept", before, row["needs_attention_at"], row["step_id"])
	}
}

// A closed run's position is not written: RejectRunClosed, which Temporal does
// not retry, whether the walk is late or not.
func TestPosition_ClosedRun(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	w := WaitTracker{Pool: pool}
	ctx := ContextWithTenant(context.Background(), tenantA)
	step := uuid.New()
	if err := w.save(ctx, id, tenantA, uuid.New(), timerAt(nil, step, step, 10, 2)); err != nil {
		t.Fatal(err)
	}
	mustExec(t, conn, "UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE tenant_id = $1 AND outbox_id = $2", tenantA, ref)
	before := rowOf(t, conn, tenantA, ref)
	for name, p := range map[string]Position{
		"the next walk":  timerAt(&step, uuid.New(), uuid.New(), 20, 1),
		"a late attempt": timerAt(nil, step, step, 10, 1),
	} {
		err := w.save(ctx, id, tenantA, uuid.New(), p)
		app, ok := errors.AsType[*temporal.ApplicationError](err)
		if !ok || !app.NonRetryable() || app.Error() != Rejected(RejectRunClosed).Error() {
			t.Errorf("%s: %v, want the non-retryable RejectRunClosed", name, err)
		}
	}
	if after := rowOf(t, conn, tenantA, ref); !reflect.DeepEqual(before, after) {
		t.Errorf("a closed run's row changed\nbefore %v\nafter  %v", before, after)
	}
	// With no row at all it stays the error it was.
	gone := "t:" + tenantA.String() + ":" + outbox.InterpreterKind + ":" + uuid.NewString()
	if app, ok := errors.AsType[*temporal.ApplicationError](w.save(ctx, gone, tenantA, uuid.New(), timerAt(nil, step, step, 10, 1))); !ok || app.Type() != ErrTypeWorkflowRef || !app.NonRetryable() {
		t.Errorf("no row: want a non-retryable %s", ErrTypeWorkflowRef)
	}
}

// rollbackSQL is the block of docs/architecture/workflow-interpreter.md that
// clears the saved positions before a second upgrade.
func rollbackSQL(t *testing.T) string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/architecture/workflow-interpreter.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(doc), "### Upgrade and rollback of the position")
	_, rest, ok2 := strings.Cut(rest, "```sql")
	block, _, ok3 := strings.Cut(rest, "```")
	if !ok || !ok2 || !ok3 {
		t.Fatal("the document has no SQL block under \"Upgrade and rollback of the position\"")
	}
	return block
}

// After a rollback the saved positions are stale: old workers move runs without
// saving. The documented SQL, run as nava_migrator, clears those of every open
// run of every tenant, and the next walk of a run that moved is accepted.
func TestPosition_ClearedAfterARollback(t *testing.T) {
	conn, pool := migrated(t)
	w := WaitTracker{Pool: pool}
	type run struct {
		tenant  uuid.UUID
		id      string
		ref     uuid.UUID
		saved   uuid.UUID
		stalled map[string]any
	}
	start := func(tenant uuid.UUID) run {
		id, ref := seedRef(t, conn, tenant, outbox.InterpreterKind)
		r := run{tenant: tenant, id: id, ref: ref, saved: uuid.New()}
		mustExec(t, conn, "UPDATE workflow_ref SET position_tracked = true WHERE tenant_id = $1 AND outbox_id = $2", tenant, ref)
		if err := w.save(ContextWithTenant(context.Background(), tenant), id, tenant, uuid.New(), timerAt(nil, r.saved, r.saved, 10, 1)); err != nil {
			t.Fatal(err)
		}
		return r
	}
	open := []run{start(tenantA), start(tenantB)}
	closed := start(tenantA)
	mustExec(t, conn, "UPDATE workflow_ref SET closed_at = now(), outcome = 'completed' WHERE tenant_id = $1 AND outbox_id = $2", closed.tenant, closed.ref)
	for i := range open {
		open[i].stalled = rowOf(t, conn, open[i].tenant, open[i].ref)
	}
	closed.stalled = rowOf(t, conn, closed.tenant, closed.ref)

	// Meanwhile each open run moved from saved to moved under an old worker,
	// which saved nothing. This is its next walk.
	moved := uuid.New()
	next := func(r run) error {
		to := uuid.New()
		return w.save(ContextWithTenant(context.Background(), r.tenant), r.id, r.tenant, uuid.New(), timerAt(&moved, to, to, 100, 1))
	}
	for _, r := range open {
		if err := next(r); !errors.Is(err, ErrLateAttempt) {
			t.Fatalf("before the clear: %v, want ErrLateAttempt; the test proves nothing", err)
		}
	}

	m, err := grants.Parse(db.Grants())
	if err != nil {
		t.Fatal(err)
	}
	owner, err := pgx.ConnectConfig(context.Background(), roleConfig(t, m.Owner(), m.PlatformDatabase))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close(context.Background()) })
	mustExec(t, owner, rollbackSQL(t))

	var enabled, forced bool
	if err := conn.QueryRow(context.Background(), "SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = 'workflow_ref'::regclass").Scan(&enabled, &forced); err != nil || !enabled || !forced {
		t.Errorf("row security enabled %v, forced %v, %v; want both", enabled, forced, err)
	}
	for _, r := range open {
		want := maps.Clone(r.stalled)
		for _, k := range []string{"step_id", "walk_step_id", "walk_scheduled_at", "walk_attempt"} {
			want[k] = nil
		}
		want["position_tracked"] = false
		if got := rowOf(t, conn, r.tenant, r.ref); !reflect.DeepEqual(got, want) {
			t.Errorf("open run of tenant %s\ngot  %v\nwant %v", r.tenant, got, want)
		}
		if err := next(r); err != nil {
			t.Errorf("the next walk after the clear, tenant %s: %v", r.tenant, err)
		}
	}
	if got := rowOf(t, conn, closed.tenant, closed.ref); !reflect.DeepEqual(got, closed.stalled) {
		t.Errorf("the closed run changed\nfrom %v\nto   %v", closed.stalled, got)
	}
}

// A run that was open before the upgrade gets its definition_id from its next
// walk's version, once; position_tracked stays false.
func TestPosition_DefinitionOfARunFromBefore(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	version := func(tenant uuid.UUID) (def, v uuid.UUID) {
		def, v = uuid.New(), uuid.New()
		// Without its definition, entity type and audit entry: this test needs
		// the version row only.
		mustExec(t, conn, "SET session_replication_role = replica")
		mustExec(t, conn, `INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256,
			step_ids, trigger_on, trigger_entity_definition_id, published_by)
			VALUES ($1, $2, $3, 1, '{}'::json, sha256(convert_to('{}', 'UTF8')), '{}', 'record.created', $3, $3)`, tenant, v, def)
		mustExec(t, conn, "RESET session_replication_role")
		return def, v
	}
	def, v := version(tenantA)
	_, second := version(tenantA)
	_, foreign := version(tenantB)
	w := WaitTracker{Pool: pool}
	ctx := ContextWithTenant(context.Background(), tenantA)
	step := uuid.New()
	var from *uuid.UUID
	for i, c := range []struct {
		name    string
		version uuid.UUID
		want    any
	}{
		{"another tenant's version", foreign, nil},
		{"the next walk", v, def.String()},
		{"a later walk of another version", second, def.String()},
	} {
		p := timerAt(from, step, step, i, 1)
		p.Version = c.version
		if err := w.save(ctx, id, tenantA, uuid.New(), p); err != nil {
			t.Fatal(err)
		}
		row := rowOf(t, conn, tenantA, ref)
		if row["definition_id"] != c.want || row["definition_version_id"] != c.version.String() || row["position_tracked"] != false {
			t.Errorf("%s: definition %v, version %v, tracked %v; want %v, %s, false", c.name,
				row["definition_id"], row["definition_version_id"], row["position_tracked"], c.want, c.version)
		}
		left := step
		from, step = &left, uuid.New()
	}
}

// A worker in tenant A neither reads nor writes the position of tenant B's
// run, not even when its workflow id names that run.
func TestPosition_IsTenantScoped(t *testing.T) {
	conn, pool := migrated(t)
	_, _ = seedRef(t, conn, tenantA, outbox.InterpreterKind) // seeds tenant A
	bID, b := seedRef(t, conn, tenantB, outbox.InterpreterKind)
	w := WaitTracker{Pool: pool}
	step := uuid.New()
	if err := w.save(ContextWithTenant(context.Background(), tenantB), bID, tenantB, uuid.New(), timerAt(nil, step, step, 10, 1)); err != nil {
		t.Fatal(err)
	}
	before := rowOf(t, conn, tenantB, b)
	ctx := ContextWithTenant(context.Background(), tenantA)
	forged := "t:" + tenantA.String() + ":" + outbox.InterpreterKind + ":" + b.String()
	for name, workflowID := range map[string]string{"tenant B's workflow id": bID, "tenant B's run under tenant A": forged} {
		if err := w.save(ctx, workflowID, tenantA, uuid.New(), timerAt(&step, uuid.New(), uuid.New(), 20, 1)); err == nil {
			t.Errorf("%s: saved", name)
		}
	}
	if after := rowOf(t, conn, tenantB, b); !reflect.DeepEqual(before, after) {
		t.Errorf("tenant B's row changed\nbefore %v\nafter  %v", before, after)
	}
	var seen int
	if err := InTenantTx(ctx, pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM workflow_ref WHERE step_id = $1", step).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Errorf("tenant A reads %d of tenant B's positions (%v), want 0", seen, err)
	}
}
