//go:build integration

package schemabackfill_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/schemabackfill"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The pool-wide job cap (ADR-009 D7, TICK-1208) against a real PostgreSQL:
// each run is a replica's worker on the SDK test environment behind the
// worker guard, and the slots are the cluster's advisory locks, shared by
// every run whatever its pool.

// heldSlots counts the slot locks granted now, across every session.
func heldSlots(t testing.TB, e itEnv) int {
	t.Helper()
	return count(t, e.super, `SELECT count(*) FROM pg_locks
		WHERE locktype = 'advisory' AND classid = ($1::bigint)::oid AND objsubid = 2 AND granted`, schemabackfill.SlotLockClass)
}

// noSlotsHeld waits up to 10 s for every slot to be free: a released or
// ended Slot closes its connection within a beat. It fails on a leak.
func noSlotsHeld(t testing.TB, e itEnv) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for heldSlots(t, e) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d slots still held 10 s after every run ended: a slot leaked", heldSlots(t, e))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// capped is a run of f's job with the pool-wide cap at slots and a 1 s
// admit wait.
func capped(t *testing.T, e itEnv, j schemabackfill.Job, slots int) *run {
	t.Helper()
	r := newRun(t, e, j, &schemabackfill.Workflow{AdmitWait: time.Second, AdmitWaitMax: time.Second})
	r.acts.Slots = slots
	return r
}

// replicaPool is a second nava_worker pool: another replica's.
func replicaPool(t *testing.T, e itEnv) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.NewWithConfig(context.Background(), e.worker.Config().Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func slowRecords(d time.Duration) func(context.Context, uuid.UUID) error {
	return func(context.Context, uuid.UUID) error { time.Sleep(d); return nil }
}

// AC 1: with the cap at 1, two tenants publish a default 1 s apart. The
// second job stays pending while the first runs, and starts no earlier than
// the first finishes.
func TestBackfillCapOneRunsTenantsOneAfterAnother(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	fa, fb := newFixture(t, e), newFixture(t, e)
	fa.insertRecords(t, e, 120, plain)
	fb.insertRecords(t, e, 120, plain)
	ca := fa.publish(t, e, schemaV2)
	ja := fa.queueJob(t, e, 2, &ca, "channel", "priority")
	jb := schemabackfill.Job{Tenant: fb.tenant, Definition: fb.def, Version: 2}

	ra, rb := capped(t, e, ja, 1), capped(t, e, jb, 1)
	var bQueued atomic.Bool
	var seenWhileA sync.Map // B's states seen during A's records
	schemabackfill.SetAfterRecord(ra.acts, func(context.Context, uuid.UUID) error {
		time.Sleep(10 * time.Millisecond)
		if bQueued.Load() {
			var s string
			if err := e.super.QueryRow(context.Background(), `SELECT state FROM schema_backfills
				WHERE tenant_id = $1 AND entity_definition_id = $2 AND target_version = 2`, fb.tenant, fb.def).Scan(&s); err == nil {
				seenWhileA.Store(s, true)
			}
		}
		return nil
	})

	errs := make(chan error, 2)
	go func() { errs <- ra.start(ja) }()
	time.Sleep(time.Second)
	cb := fb.publish(t, e, schemaV2)
	jb = fb.queueJob(t, e, 2, &cb, "channel", "priority")
	bQueued.Store(true)
	go func() { errs <- rb.start(jb) }()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("workflow: %v", err)
		}
	}
	sa, sb := job(t, e, ja), job(t, e, jb)
	if sa.state != "done" || sb.state != "done" {
		t.Fatalf("jobs = %+v, %+v; want both done", sa, sb)
	}
	if sb.started.Before(*sa.finished) {
		t.Errorf("tenant B's job started %v before tenant A's finished %v: the cap of 1 let two run", sb.started, sa.finished)
	}
	var states []string
	seenWhileA.Range(func(k, _ any) bool { states = append(states, k.(string)); return true })
	if len(states) != 1 || states[0] != "pending" {
		t.Errorf("tenant B's job states while A ran = %v, want only pending", states)
	}
	if n := rb.counter("nava_schema_backfill_admit_waits", "reason", "slot"); n == 0 {
		t.Error("tenant B's waits were not counted as slot waits")
	}
	noSlotsHeld(t, e)
}

// AC 2: with the cap at 2 and two worker replicas, three tenants' jobs
// never have more than 2 filling or running at once, and do use both slots.
func TestBackfillCapTwoAcrossTwoReplicas(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	second := replicaPool(t, e)
	var runs []*run
	var jobs []schemabackfill.Job
	var tenants []uuid.UUID
	for i := range 3 {
		f := newFixture(t, e)
		f.insertRecords(t, e, 80, plain)
		c := f.publish(t, e, schemaV2)
		j := f.queueJob(t, e, 2, &c, "channel", "priority")
		r := capped(t, e, j, 2)
		if i > 0 {
			r.acts.Pool = second // replica 2 runs two of the three
		}
		schemabackfill.SetAfterRecord(r.acts, slowRecords(10*time.Millisecond))
		runs, jobs, tenants = append(runs, r), append(jobs, j), append(tenants, f.tenant)
	}

	stop := make(chan struct{})
	var most atomic.Int32
	sampled := make(chan struct{})
	go func() {
		defer close(sampled)
		for {
			select {
			case <-stop:
				return
			default:
			}
			var n int32
			if err := e.super.QueryRow(context.Background(), `SELECT count(*) FROM schema_backfills
				WHERE tenant_id = ANY($1) AND state IN ('filling', 'running')`, tenants).Scan(&n); err == nil && n > most.Load() {
				most.Store(n)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	errs := make(chan error, 3)
	for i, r := range runs {
		go func() { errs <- r.start(jobs[i]) }()
	}
	for range runs {
		if err := <-errs; err != nil {
			t.Fatalf("workflow: %v", err)
		}
	}
	close(stop)
	<-sampled
	for _, j := range jobs {
		if s := job(t, e, j); s.state != "done" {
			t.Fatalf("job %+v, want done", s)
		}
	}
	if m := most.Load(); m != 2 {
		t.Errorf("at most %d jobs filling or running at once, want exactly 2 (the cap, used)", m)
	}
	noSlotsHeld(t, e)
}

// AC 3: a job that ends superseded frees its slot, and the waiting job of
// another tenant starts.
func TestBackfillSupersededFreesTheSlot(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	fa, fb := newFixture(t, e), newFixture(t, e)
	fa.insertRecords(t, e, 200, plain)
	fb.insertRecords(t, e, 20, plain)
	ca := fa.publish(t, e, schemaV2)
	ja := fa.queueJob(t, e, 2, &ca, "channel", "priority")
	cb := fb.publish(t, e, schemaV2)
	jb := fb.queueJob(t, e, 2, &cb, "channel", "priority")

	ra, rb := capped(t, e, ja, 1), capped(t, e, jb, 1)
	var n atomic.Int32
	started := make(chan struct{})
	schemabackfill.SetAfterRecord(ra.acts, func(context.Context, uuid.UUID) error {
		switch n.Add(1) {
		case 1:
			close(started)
		case 60: // tenant B has waited a while: supersede A's job
			c3 := fa.publish(t, e, schemaV3)
			fa.queueJob(t, e, 3, &c3, "channel", "priority", "source")
		}
		time.Sleep(10 * time.Millisecond)
		return nil
	})
	errs := make(chan error, 2)
	go func() { errs <- ra.start(ja) }()
	<-started
	go func() { errs <- rb.start(jb) }()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("workflow: %v", err)
		}
	}
	sa, sb := job(t, e, ja), job(t, e, jb)
	if sa.state != "superseded" || sb.state != "done" {
		t.Fatalf("jobs = %+v, %+v; want A superseded and B done", sa, sb)
	}
	if sb.started.Before(*sa.finished) {
		t.Errorf("tenant B's job started %v before A's was superseded %v", sb.started, sa.finished)
	}
	noSlotsHeld(t, e)
}

// AC 3: a job whose workflow is cancelled frees its slot, and the waiting
// job of another tenant starts. The cancelled job stays running: nothing
// ends it, as before the cap; it holds no slot.
func TestBackfillCancelledFreesTheSlot(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	fa, fb := newFixture(t, e), newFixture(t, e)
	fa.insertRecords(t, e, 400, plain)
	fb.insertRecords(t, e, 20, plain)
	ca := fa.publish(t, e, schemaV2)
	ja := fa.queueJob(t, e, 2, &ca, "channel", "priority")
	cb := fb.publish(t, e, schemaV2)
	jb := fb.queueJob(t, e, 2, &cb, "channel", "priority")

	ra, rb := capped(t, e, ja, 1), capped(t, e, jb, 1)
	started := make(chan struct{})
	var once sync.Once
	schemabackfill.SetAfterRecord(ra.acts, func(context.Context, uuid.UUID) error {
		once.Do(func() { close(started) })
		time.Sleep(10 * time.Millisecond)
		return nil
	})
	ra.env.RegisterDelayedCallback(ra.env.CancelWorkflow, 4*time.Second)
	errA := make(chan error, 1)
	go func() { errA <- ra.start(ja) }()
	<-started
	errB := make(chan error, 1)
	go func() { errB <- rb.start(jb) }()
	if err := <-errA; !temporal.IsCanceledError(err) {
		t.Fatalf("tenant A's run = %v, want cancelled", err)
	}
	cancelled := time.Now()
	if err := <-errB; err != nil {
		t.Fatalf("tenant B's run: %v", err)
	}
	sa, sb := job(t, e, ja), job(t, e, jb)
	if sa.state != "running" || sb.state != "done" {
		t.Fatalf("jobs = %+v, %+v; want A left running and B done", sa, sb)
	}
	if sb.started.Before(cancelled.Add(-time.Second)) {
		t.Errorf("tenant B's job started %v, before A's run was cancelled at %v", sb.started, cancelled)
	}
	noSlotsHeld(t, e)
}

// Security (TICK-1208): a tenant-A job that finds every slot taken by a
// tenant-B job learns only that a slot is taken. The lock key is the class
// and a slot number; the holder's session names no tenant, job or type; A's
// run carries none of B's ids in any payload or log line; and under RLS A
// still sees none of B's job rows.
func TestBackfillSlotStateNamesNoTenant(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	fa, fb := newFixture(t, e), newFixture(t, e)
	fa.insertRecords(t, e, 10, plain)
	fb.insertRecords(t, e, 200, plain)
	cb := fb.publish(t, e, schemaV2)
	jb := fb.queueJob(t, e, 2, &cb, "channel", "priority")
	ca := fa.publish(t, e, schemaV2)
	ja := fa.queueJob(t, e, 2, &ca, "channel", "priority")

	rb, ra := capped(t, e, jb, 1), capped(t, e, ja, 1)
	held := make(chan struct{})
	probed := make(chan struct{})
	var closeProbed sync.Once
	t.Cleanup(func() { closeProbed.Do(func() { close(probed) }) })
	var once sync.Once
	schemabackfill.SetAfterRecord(rb.acts, func(context.Context, uuid.UUID) error {
		once.Do(func() { close(held); <-probed })
		return nil
	})
	errB := make(chan error, 1)
	go func() { errB <- rb.start(jb) }()
	<-held

	secrets := []string{fb.tenant.String(), fb.def.String(), jb.Definition.String()}
	// 1. The lock: one slot, class and number only.
	rows, err := e.worker.Query(context.Background(), `SELECT classid::bigint, objid::bigint, objsubid FROM pg_locks
		WHERE locktype = 'advisory' AND classid = ($1::bigint)::oid AND granted`, schemabackfill.SlotLockClass)
	if err != nil {
		t.Fatal(err)
	}
	type key struct{ Class, Obj, Sub int64 }
	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[key])
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != (key{int64(schemabackfill.SlotLockClass), 0, 2}) {
		t.Errorf("slot locks = %+v, want exactly {class, slot 0, two-int key}", keys)
	}
	// 2. The holder's session, as nava_worker sees it (same role: query
	// text visible): no tenant, job or type.
	rows, err = e.worker.Query(context.Background(), `SELECT coalesce(a.application_name, ''), coalesce(a.query, '')
		FROM pg_stat_activity a JOIN pg_locks l ON l.pid = a.pid
		WHERE l.locktype = 'advisory' AND l.classid = ($1::bigint)::oid AND l.granted`, schemabackfill.SlotLockClass)
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (string, error) {
		var app, q string
		err := r.Scan(&app, &q)
		return app + " " + q, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 {
		t.Fatalf("holder sessions = %d, want 1", len(sessions))
	}
	for _, s := range secrets {
		if strings.Contains(sessions[0], s) {
			t.Errorf("the slot holder's session shows tenant B's id %s: %q", s, sessions[0])
		}
	}
	// 3. Tenant A's run while B holds the slot: it waits, and its
	// payloads and log lines carry nothing of B's.
	errA := make(chan error, 1)
	go func() { errA <- ra.start(ja) }()
	deadline := time.Now().Add(15 * time.Second)
	for ra.counter("nava_schema_backfill_admit_waits", "reason", "slot") < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if s := job(t, e, ja); s.state != "pending" {
		t.Errorf("tenant A's job = %s while B holds the only slot, want pending", s.state)
	}
	// 4. Under RLS, as tenant A, none of B's job rows.
	var visible int
	if err := tenancy.InTenantTx(context.Background(), e.worker, fa.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM schema_backfills WHERE tenant_id = $1`, fb.tenant).Scan(&visible)
	}); err != nil {
		t.Fatal(err)
	}
	if visible != 0 {
		t.Errorf("tenant A sees %d of tenant B's job rows", visible)
	}
	closeProbed.Do(func() { close(probed) })
	if err := <-errB; err != nil {
		t.Fatalf("tenant B's run: %v", err)
	}
	if err := <-errA; err != nil {
		t.Fatalf("tenant A's run: %v", err)
	}
	if s := job(t, e, ja); s.state != "done" {
		t.Errorf("tenant A's job = %s after B's ended, want done", s.state)
	}
	ra.mu.Lock()
	ledger := append([]json.RawMessage(nil), ra.ledger...)
	ra.mu.Unlock()
	for _, raw := range ledger {
		for _, s := range secrets {
			if strings.Contains(string(raw), s) {
				t.Errorf("tenant A's run carries tenant B's id %s in a payload: %s", s, raw)
			}
		}
	}
	for _, s := range secrets {
		if strings.Contains(ra.logs.String(), s) {
			t.Errorf("tenant A's log carries tenant B's id %s", s)
		}
	}
	ra.requireGuardClean()
	rb.requireGuardClean()
	noSlotsHeld(t, e)
}
