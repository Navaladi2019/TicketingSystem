//go:build integration

package backfill_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/backfill"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The TICK-1220 integration tests (ADR-006-A3 A3-5, I4, I6, I7) run the
// real coordinator, FieldIndexPromote, FieldIndexDemote and their activities
// against a real PostgreSQL, behind the worker guard, as the backfill tests
// do. The field is f_num, a num field, on slot 1 (px_num_1). Step 1 of each
// transition is the operator route's (T2b); the tests do it as the
// superuser, with the same UPDATE.

// slotDiff compares px_num_1 of every record of the type with the value the
// BEFORE trigger derives from data: missing (a value with no slot value) and
// stale (a slot value that is not data's).
const slotDiff = `
SELECT count(*) FILTER (WHERE want IS NOT NULL AND got IS NULL) || ' missing, ' ||
       count(*) FILTER (WHERE got IS NOT NULL AND got IS DISTINCT FROM want) || ' stale'
FROM (SELECT r.px_num_1 AS got,
             (SELECT c.value_num FROM record_field_coerce(r.data -> $3::text, 'num') c
              WHERE jsonb_typeof(r.data -> $3::text) NOT IN ('null', 'array')) AS want
      FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2) x`

const noSlotDiff = "0 missing, 0 stale"

// listAtDiff is CI-A3-7: px_list_at is updated_at exactly where a slot is set.
const listAtDiff = `SELECT count(*)::text FROM records WHERE tenant_id = $1 AND px_list_at IS DISTINCT FROM
	CASE WHEN px_num_1 IS NOT NULL OR px_num_2 IS NOT NULL OR px_text_1 IS NOT NULL OR px_text_2 IS NOT NULL
	     OR px_ts_1 IS NOT NULL THEN updated_at END`

func slotDiffOf(t testing.TB, e itEnv, f fixture) string {
	t.Helper()
	return queryString(t, e.super, slotDiff, f.tenant, f.def, f.key)
}

func requireListAt(t testing.TB, e itEnv, f fixture) {
	t.Helper()
	if n := queryString(t, e.super, listAtDiff, f.tenant); n != "0" {
		t.Errorf("%s records with px_list_at out of step with updated_at and the slots (CI-A3-7)", n)
	}
}

// slotValues counts the type's records holding a value in px_num_1.
func slotValues(t testing.TB, e itEnv, f fixture) string {
	t.Helper()
	return queryString(t, e.super, `SELECT count(*)::text FROM records WHERE tenant_id = $1 AND px_num_1 IS NOT NULL`, f.tenant)
}

type slotState struct {
	state, storage string
	slot           *int16
}

func slotRegistry(t testing.TB, e itEnv, f fixture) slotState {
	t.Helper()
	var s slotState
	if err := e.super.QueryRow(context.Background(), `SELECT state, storage, slot FROM record_index_fields WHERE tenant_id = $1 AND id = $2`,
		f.tenant, f.field).Scan(&s.state, &s.storage, &s.slot); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s slotState) String() string {
	slot := "NULL"
	if s.slot != nil {
		slot = fmt.Sprint(*s.slot)
	}
	return s.state + "/" + s.storage + "/" + slot
}

// rowBytes is CI-A3-3's fingerprint of a tenant: every record's id, data,
// version and updated_at, and every audit entry, byte for byte.
func rowBytes(t testing.TB, e itEnv, tenant uuid.UUID) string {
	t.Helper()
	return queryString(t, e.super, `SELECT
		(SELECT count(*) || ':' || coalesce(md5(string_agg(id::text || data::text || version::text || updated_at::text, ',' ORDER BY id)), '')
		 FROM records WHERE tenant_id = $1) || ' / ' ||
		(SELECT count(*) || ':' || coalesce(md5(string_agg(a::text, ',' ORDER BY a.id)), '') FROM audit_log a WHERE a.tenant_id = $1)`, tenant)
}

// readyField seeds a tenant with n records of a ready, side-stored num field
// (the trigger writes its side rows as the records are inserted).
func readyField(t *testing.T, e itEnv, n int) (fixture, []uuid.UUID) {
	t.Helper()
	f := newFixture(t, e, "num", fieldindex.StateReady)
	ids := insertRecords(t, e, f, n)
	if got := diffOf(t, e, f); got != noDiff {
		t.Fatalf("seed side rows: %s", got)
	}
	return f, ids
}

// startPromote is the operator route's step 1: slot 1, promoting.
func startPromote(t testing.TB, e itEnv, f fixture) {
	t.Helper()
	mustExec(t, e.super, `UPDATE record_index_fields SET slot = 1, state = 'promoting' WHERE tenant_id = $1 AND id = $2`, f.tenant, f.field)
}

// startDemote is the operator route's demote step 1.
func startDemote(t testing.TB, e itEnv, f fixture) {
	t.Helper()
	mustExec(t, e.super, `UPDATE record_index_fields SET state = 'demoting' WHERE tenant_id = $1 AND id = $2`, f.tenant, f.field)
}

func promoteItem(f fixture) fieldindex.EnqueueItem {
	it := item(f, 1)
	it.Op = fieldindex.OpPromote
	return it
}

func demoteItem(f fixture) fieldindex.EnqueueItem {
	it := item(f, 1)
	it.Op = fieldindex.OpDemote
	return it
}

func promoteChild(f fixture) string {
	return backfill.ChildID(f.tenant, fieldindex.PromoteWorkflowType, f.field, 1)
}

func demoteChild(f fixture) string {
	return backfill.ChildID(f.tenant, fieldindex.DemoteWorkflowType, f.field, 1)
}

// transition runs one coordinator with it and fails the test on an error or
// a guard deny.
func transition(t *testing.T, e itEnv, f fixture, it fieldindex.EnqueueItem, o runOptions) *run {
	t.Helper()
	if o.acts == nil {
		o.acts = &backfill.Activities{Pool: e.worker}
	}
	r := newRun(t, f.tenant, o)
	r.signal(it, 0)
	if err := r.coordinate(workerguard.RunInput{}); err != nil {
		t.Fatal(err)
	}
	r.requireGuardClean()
	return r
}

// requirePromoted checks the end of a promotion: ready on slot 1, every
// record's slot equal to its data, no side row left.
func requirePromoted(t *testing.T, e itEnv, f fixture) {
	t.Helper()
	if got := slotRegistry(t, e, f); got.String() != "ready/slot/1" {
		t.Fatalf("registry %s, want ready/slot/1", got)
	}
	if got := slotDiffOf(t, e, f); got != noSlotDiff {
		t.Errorf("slot after promote: %s", got)
	}
	if got := sideRows(t, e, f); got != "0" {
		t.Errorf("%s side rows after promote, want 0 (purged)", got)
	}
	requireListAt(t, e, f)
}

// requireDemoted checks the end of a demotion: ready on the side table with
// no slot, side rows equal to a recompute, no slot value left.
func requireDemoted(t *testing.T, e itEnv, f fixture) {
	t.Helper()
	if got := slotRegistry(t, e, f); got.String() != "ready/side/NULL" {
		t.Fatalf("registry %s, want ready/side/NULL", got)
	}
	if got := diffOf(t, e, f); got != noDiff {
		t.Errorf("side rows after demote: %s", got)
	}
	if got := slotValues(t, e, f); got != "0" {
		t.Errorf("%s records still hold a slot value after demote, want 0", got)
	}
	requireListAt(t, e, f)
}

func promoted(t *testing.T, e itEnv, n int) (fixture, []uuid.UUID) {
	t.Helper()
	f, ids := readyField(t, e, n)
	startPromote(t, e, f)
	transition(t, e, f, promoteItem(f), runOptions{})
	requirePromoted(t, e, f)
	return f, ids
}

func setValue(ctx context.Context, e itEnv, f fixture, id uuid.UUID, value string) error {
	return tenancy.InTenantTx(ctx, e.app, f.tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, updateRecordSQL, f.tenant, id, value, f.key)
		return err
	})
}

// The happy paths, with several batches and continue-as-new mid-sweep and
// mid-tail: the slot, then the side table, hold exactly what data gives, and
// CI-A3-3: data, version, updated_at and every audit byte are unchanged by
// both transitions.
func TestPromoteThenDemote(t *testing.T) {
	e := migrated(t)
	f, _ := readyField(t, e, 47)
	before := rowBytes(t, e, f.tenant)
	acts := &backfill.Activities{Pool: e.worker, BatchSize: 10}

	startPromote(t, e, f)
	r := transition(t, e, f, promoteItem(f), runOptions{acts: acts, promote: &backfill.Promote{MaxBatchesPerRun: 2}})
	requirePromoted(t, e, f)
	if got := r.childLog(); !slices.Contains(got, "start "+promoteChild(f)) {
		t.Errorf("children %v, want the promote child", got)
	}
	if got := rowBytes(t, e, f.tenant); got != before {
		t.Fatalf("CI-A3-3: promote changed records or audit bytes:\n got %s\nwant %s", got, before)
	}

	startDemote(t, e, f)
	r = transition(t, e, f, demoteItem(f), runOptions{acts: acts, demote: &backfill.Demote{MaxBatchesPerRun: 2}})
	requireDemoted(t, e, f)
	if got := r.childLog(); !slices.Contains(got, "start "+demoteChild(f)) {
		t.Errorf("children %v, want the demote child", got)
	}
	if got := rowBytes(t, e, f.tenant); got != before {
		t.Fatalf("CI-A3-3: demote changed records or audit bytes:\n got %s\nwant %s", got, before)
	}
}

// hookWrites is one schedule of CI-A3-5: when the named activity completes,
// a writer updates one record to a new value, clears another's value and
// inserts a record, each committed before the workflow's next step.
type hookWrites struct {
	t     *testing.T
	e     itEnv
	f     fixture
	ids   []uuid.UUID
	fired atomic.Int64
}

func (h *hookWrites) write(n int) {
	ctx := context.Background()
	i := int(h.fired.Add(1))
	if err := setValue(ctx, h.e, h.f, h.ids[(2*i)%len(h.ids)], fmt.Sprint(90_000+n*100+i)); err != nil {
		h.t.Error(err)
	}
	if err := setValue(ctx, h.e, h.f, h.ids[(2*i+1)%len(h.ids)], "null"); err != nil {
		h.t.Error(err)
	}
	if err := writeRecord(ctx, h.e, h.f, uuid.Must(uuid.NewV7()), 80_000+n*100+i); err != nil {
		h.t.Error(err)
	}
}

// on returns an onActivity hook that writes after each completion of any of
// names.
func (h *hookWrites) on(names ...string) func(string, converter.EncodedValue) {
	return func(name string, _ converter.EncodedValue) {
		if slices.Contains(names, name) {
			h.write(slices.Index(names, name))
		}
	}
}

// CI-A3-5, promote: writes landing (a) between sweep batches and the flip to
// storage slot, and (b) between that flip and state ready, give no missing
// and no stale slot value after the promotion, and leave the side table
// purged.
func TestPromoteRaceAcrossBothFlips(t *testing.T) {
	e := migrated(t)
	for _, c := range []struct {
		name  string
		after []string
	}{
		{"a: between a sweep batch and the storage flip", []string{backfill.PromoteSweepActivity}},
		{"b: between the storage flip and ready", []string{backfill.PromoteStorageActivity}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, ids := readyField(t, e, 25)
			startPromote(t, e, f)
			h := &hookWrites{t: t, e: e, f: f, ids: ids}
			transition(t, e, f, promoteItem(f), runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 10}, onActivity: h.on(c.after...)})
			if h.fired.Load() == 0 {
				t.Fatal("the hook never wrote: the race was not exercised")
			}
			requirePromoted(t, e, f)
		})
	}
}

// CI-A3-5, demote: the same two schedules, for the rebuild and the flip to
// storage side: no missing and no extra side row after the demotion, and no
// slot value left.
func TestDemoteRaceAcrossBothFlips(t *testing.T) {
	e := migrated(t)
	for _, c := range []struct {
		name  string
		after []string
	}{
		{"a: between a rebuild batch and the storage flip", []string{backfill.DemoteRebuildActivity}},
		{"b: between the storage flip and ready", []string{backfill.DemoteStorageActivity}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, ids := promoted(t, e, 25)
			startDemote(t, e, f)
			h := &hookWrites{t: t, e: e, f: f, ids: ids}
			transition(t, e, f, demoteItem(f), runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 10}, onActivity: h.on(c.after...)})
			if h.fired.Load() == 0 {
				t.Fatal("the hook never wrote: the race was not exercised")
			}
			requireDemoted(t, e, f)
		})
	}
}

// CI-5 R1 for both transitions (the D9 pattern of TestR1WriterAcrossTheFlip):
// a record inserted before step 1 and committed only after the sweep (or the
// rebuild) has passed its id ends up in the new storage, because the first
// barrier waits for its transaction. With the barrier replaced by a no-op
// (the seam), the same schedule leaves it missing: the test bites.
func TestWriterOpenAcrossTheStartFlip(t *testing.T) {
	e := migrated(t)
	for _, dir := range []string{"promote", "demote"} {
		for _, barrierOn := range []bool{true, false} {
			name := dir + map[bool]string{true: "/barrier", false: "/no barrier"}[barrierOn]
			t.Run(name, func(t *testing.T) {
				var f fixture
				it := promoteItem
				if dir == "promote" {
					f, _ = readyField(t, e, 5)
				} else {
					f, _ = promoted(t, e, 5)
					it = demoteItem
				}
				w := beginWriter(t, e, f) // its trigger saw the row before step 1
				if dir == "promote" {
					startPromote(t, e, f)
				} else {
					startDemote(t, e, f)
				}
				var committed atomic.Bool
				commit := func() {
					if committed.CompareAndSwap(false, true) {
						w.commit(t)
					}
				}
				o := runOptions{acts: &backfill.Activities{Pool: e.worker}}
				if barrierOn {
					go func() { time.Sleep(1500 * time.Millisecond); commit() }()
				} else {
					o.barrier = func(context.Context) error { return nil }
				}
				transition(t, e, f, it(f), o)
				commit()

				var got, clean string
				if dir == "promote" {
					got, clean = slotDiffOf(t, e, f), noSlotDiff
				} else {
					got, clean = diffOf(t, e, f), noDiff
				}
				switch {
				case barrierOn && got != clean:
					t.Fatalf("with the barrier: %s, want %s", got, clean)
				case !barrierOn && !strings.HasPrefix(got, "1 missing, 0 "):
					t.Fatalf("without the barrier: %s, want the open writer's record missing: the test does not bite", got)
				}
			})
		}
	}
}

// CI-A3-5 under load: writers insert, update and clear values continuously
// across every step of a promotion and then a demotion. Each ends with no
// missing and no stale value in the storage it moved to. This also runs the
// sweeps' UPDATE against rows a writer changes concurrently (READ COMMITTED
// re-reads the row before the SET).
func TestWritersAcrossPromoteAndDemote(t *testing.T) {
	e := migrated(t)
	f, ids := readyField(t, e, 120)

	ctx, stop := context.WithCancel(context.Background())
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		live   = slices.Clone(ids)
		writes atomic.Int64
		errs   = make(chan error, 4)
	)
	for wi := range 3 {
		wg.Go(func() {
			for n := 0; ctx.Err() == nil; n++ {
				var err error
				switch n % 3 {
				case 0:
					id := uuid.Must(uuid.NewV7())
					if err = writeRecord(ctx, e, f, id, 10_000*(wi+1)+n); err == nil {
						mu.Lock()
						live = append(live, id)
						mu.Unlock()
					}
				case 1:
					mu.Lock()
					id := live[(n*7+wi)%len(live)]
					mu.Unlock()
					err = setValue(ctx, e, f, id, fmt.Sprint(n))
				default:
					mu.Lock()
					id := live[(n*11+wi)%len(live)]
					mu.Unlock()
					err = setValue(ctx, e, f, id, "null")
				}
				if err != nil && ctx.Err() == nil {
					errs <- err
					return
				}
				writes.Add(1)
			}
		})
	}
	acts := &backfill.Activities{Pool: e.worker, BatchSize: 20}
	time.Sleep(200 * time.Millisecond)
	startPromote(t, e, f)
	before := writes.Load()
	pr := newRun(t, f.tenant, runOptions{acts: acts})
	pr.signal(promoteItem(f), 0)
	perr := pr.coordinate(workerguard.RunInput{})
	duringPromote := writes.Load() - before

	time.Sleep(200 * time.Millisecond)
	startDemote(t, e, f)
	before = writes.Load()
	dr := newRun(t, f.tenant, runOptions{acts: acts})
	dr.signal(demoteItem(f), 0)
	derr := dr.coordinate(workerguard.RunInput{})
	duringDemote := writes.Load() - before
	time.Sleep(200 * time.Millisecond)
	stop()
	wg.Wait()
	close(errs)
	for werr := range errs {
		t.Fatalf("writer: %v", werr)
	}
	if perr != nil || derr != nil {
		t.Fatalf("promote: %v, demote: %v", perr, derr)
	}
	pr.requireGuardClean()
	dr.requireGuardClean()
	if duringPromote < 10 || duringDemote < 10 {
		t.Fatalf("%d writes overlapped the promotion and %d the demotion: the race was not exercised", duringPromote, duringDemote)
	}
	requireDemoted(t, e, f)
}

// The same under load for the promotion alone, ending promoted.
func TestWritersAcrossPromote(t *testing.T) {
	e := migrated(t)
	f, ids := readyField(t, e, 80)
	ctx, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var writes atomic.Int64
	errs := make(chan error, 2)
	for wi := range 2 {
		wg.Go(func() {
			for n := 0; ctx.Err() == nil; n++ {
				var err error
				if n%2 == 0 {
					err = writeRecord(ctx, e, f, uuid.Must(uuid.NewV7()), 50_000*(wi+1)+n)
				} else {
					err = setValue(ctx, e, f, ids[(n*5+wi)%len(ids)], fmt.Sprint(n))
				}
				if err != nil && ctx.Err() == nil {
					errs <- err
					return
				}
				writes.Add(1)
			}
		})
	}
	time.Sleep(200 * time.Millisecond)
	startPromote(t, e, f)
	before := writes.Load()
	r := newRun(t, f.tenant, runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 15}})
	r.signal(promoteItem(f), 0)
	err := r.coordinate(workerguard.RunInput{})
	during := writes.Load() - before
	time.Sleep(200 * time.Millisecond)
	stop()
	wg.Wait()
	close(errs)
	for werr := range errs {
		t.Fatalf("writer: %v", werr)
	}
	if err != nil {
		t.Fatal(err)
	}
	r.requireGuardClean()
	if during < 10 {
		t.Fatalf("only %d writes overlapped the promotion", during)
	}
	requirePromoted(t, e, f)
}

// I7: a replay of the outbox row starts no second child. The same item
// twice in one run is deduplicated; a second row for the same transition
// after it finished classifies the ready row as nothing; the child started
// directly on the finished row changes nothing.
func TestTransitionReplayIsANoOp(t *testing.T) {
	e := migrated(t)
	f, _ := readyField(t, e, 12)
	startPromote(t, e, f)
	it := promoteItem(f)
	r := newRun(t, f.tenant, runOptions{acts: &backfill.Activities{Pool: e.worker}})
	r.signal(it, 0)
	r.signal(it, time.Second)
	if err := r.coordinate(workerguard.RunInput{}); err != nil {
		t.Fatal(err)
	}
	r.requireGuardClean()
	if got := r.childLog(); len(got) != 2 {
		t.Fatalf("children %v, want one promote child started and done", got)
	}
	requirePromoted(t, e, f)
	bytesBefore := rowBytes(t, e, f.tenant)
	ctids := queryString(t, e.super, `SELECT string_agg(ctid::text, ',' ORDER BY id) FROM records WHERE tenant_id = $1`, f.tenant)

	replay := transition(t, e, f, promoteItem(f), runOptions{})
	if got := replay.childLog(); len(got) != 0 {
		t.Errorf("the replay started children %v, want none", got)
	}

	direct := newRun(t, f.tenant, runOptions{acts: &backfill.Activities{Pool: e.worker}, workflowID: promoteChild(f)})
	direct.env.ExecuteWorkflow(fieldindex.PromoteWorkflowType, backfill.SlotInput{FieldID: f.field})
	if err := direct.env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	direct.requireGuardClean()
	requirePromoted(t, e, f)
	if got := queryString(t, e.super, `SELECT string_agg(ctid::text, ',' ORDER BY id) FROM records WHERE tenant_id = $1`, f.tenant); got != ctids {
		t.Error("the replayed promote rewrote records")
	}
	if got := rowBytes(t, e, f.tenant); got != bytesBefore {
		t.Error("the replayed promote changed records or audit bytes")
	}
}

// A crash mid-sweep resumes and finishes with the same result: a batch whose
// transaction committed but whose worker was lost is retried, from the
// cursor it was given, for the promote sweep, the purge, the rebuild and the
// NULL sweep.
func TestTransitionBatchRetriedAfterCommit(t *testing.T) {
	e := migrated(t)
	f, _ := readyField(t, e, 35)
	acts := &backfill.Activities{Pool: e.worker, BatchSize: 10}
	calls := map[string]*atomic.Int64{}
	for _, n := range []string{backfill.PromoteSweepActivity, backfill.PurgeSideActivity, backfill.DemoteRebuildActivity, backfill.ClearSlotActivity} {
		calls[n] = &atomic.Int64{}
	}
	lost := errors.New("worker lost after the batch committed")
	crashSecond := func(name string) bool { return calls[name].Add(1) == 2 }
	register := func(r *run) {
		r.env.RegisterActivityWithOptions(func(ctx context.Context, in backfill.Cursor) (backfill.Cursor, error) {
			out, err := acts.PromoteSweep(ctx, in)
			if err == nil && crashSecond(backfill.PromoteSweepActivity) {
				return backfill.Cursor{}, lost
			}
			return out, err
		}, activity.RegisterOptions{Name: backfill.PromoteSweepActivity})
		r.env.RegisterActivityWithOptions(func(ctx context.Context) (backfill.Pending, error) {
			out, err := acts.PurgeSide(ctx)
			if err == nil && crashSecond(backfill.PurgeSideActivity) {
				return backfill.Pending{}, lost
			}
			return out, err
		}, activity.RegisterOptions{Name: backfill.PurgeSideActivity})
		r.env.RegisterActivityWithOptions(func(ctx context.Context, in backfill.Cursor) (backfill.Cursor, error) {
			out, err := acts.DemoteRebuild(ctx, in)
			if err == nil && crashSecond(backfill.DemoteRebuildActivity) {
				return backfill.Cursor{}, lost
			}
			return out, err
		}, activity.RegisterOptions{Name: backfill.DemoteRebuildActivity})
		r.env.RegisterActivityWithOptions(func(ctx context.Context) (backfill.Pending, error) {
			out, err := acts.ClearSlot(ctx)
			if err == nil && crashSecond(backfill.ClearSlotActivity) {
				return backfill.Pending{}, lost
			}
			return out, err
		}, activity.RegisterOptions{Name: backfill.ClearSlotActivity})
	}

	startPromote(t, e, f)
	r := newRun(t, f.tenant, runOptions{acts: acts})
	register(r)
	r.signal(promoteItem(f), 0)
	if err := r.coordinate(workerguard.RunInput{}); err != nil {
		t.Fatal(err)
	}
	requirePromoted(t, e, f)

	startDemote(t, e, f)
	r = newRun(t, f.tenant, runOptions{acts: acts})
	register(r)
	r.signal(demoteItem(f), 0)
	if err := r.coordinate(workerguard.RunInput{}); err != nil {
		t.Fatal(err)
	}
	requireDemoted(t, e, f)
	for n, c := range calls {
		if c.Load() < 3 {
			t.Errorf("%s: %d calls, want the lost one retried", n, c.Load())
		}
	}
}

// Cross-tenant: a promotion and a demotion in tenant A leave tenant B's rows
// of the same slot, type key and field key untouched, and a child of A
// started with B's field id finds no registry row and writes nothing.
func TestTransitionsLeaveOtherTenantsSlot(t *testing.T) {
	e := migrated(t)
	b, _ := promoted(t, e, 15)
	bRows := queryString(t, e.super, `SELECT md5(string_agg(id::text || coalesce(px_num_1::text, '-') || coalesce(px_list_at::text, '-'), ',' ORDER BY id)) FROM records WHERE tenant_id = $1`, b.tenant)
	bSide := sideRows(t, e, b)
	bReg := slotRegistry(t, e, b)
	bBytes := rowBytes(t, e, b.tenant)
	check := func(when string) {
		t.Helper()
		if got := queryString(t, e.super, `SELECT md5(string_agg(id::text || coalesce(px_num_1::text, '-') || coalesce(px_list_at::text, '-'), ',' ORDER BY id)) FROM records WHERE tenant_id = $1`, b.tenant); got != bRows {
			t.Errorf("%s: tenant B's slot values changed", when)
		}
		if got := sideRows(t, e, b); got != bSide {
			t.Errorf("%s: tenant B has %s side rows, was %s", when, got, bSide)
		}
		if got := slotRegistry(t, e, b); got.String() != bReg.String() {
			t.Errorf("%s: tenant B's registry %s, was %s", when, got, bReg)
		}
		if got := rowBytes(t, e, b.tenant); got != bBytes {
			t.Errorf("%s: tenant B's records or audit bytes changed", when)
		}
	}

	a, _ := promoted(t, e, 20)
	check("after A's promote")
	startDemote(t, e, a)
	transition(t, e, a, demoteItem(a), runOptions{})
	requireDemoted(t, e, a)
	check("after A's demote")

	// B's own demote, then a forged child: A's ids, B's field.
	startDemote(t, e, b)
	bReg = slotRegistry(t, e, b)
	for _, wt := range []string{fieldindex.PromoteWorkflowType, fieldindex.DemoteWorkflowType} {
		direct := newRun(t, a.tenant, runOptions{acts: &backfill.Activities{Pool: e.worker}, workflowID: backfill.ChildID(a.tenant, wt, b.field, 1)})
		direct.env.ExecuteWorkflow(wt, backfill.SlotInput{FieldID: b.field})
		if err := direct.env.GetWorkflowError(); err != nil {
			t.Fatal(err)
		}
		direct.requireGuardClean()
	}
	check("after A's children named B's field")
}

// A step acts only from the state it expects: a promotion whose field is
// unflagged (removing) mid-sweep stops writing slots, and leaves the row
// removing for FieldIndexRemove.
func TestPromoteStopsWhenTheFieldIsRemoved(t *testing.T) {
	e := migrated(t)
	f, _ := readyField(t, e, 40)
	startPromote(t, e, f)
	var once sync.Once
	transition(t, e, f, promoteItem(f), runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 10},
		onActivity: func(name string, _ converter.EncodedValue) {
			if name == backfill.PromoteSweepActivity {
				once.Do(func() {
					mustExec(t, e.super, `UPDATE record_index_fields SET state = 'removing' WHERE tenant_id = $1 AND id = $2`, f.tenant, f.field)
				})
			}
		}})
	if got := slotRegistry(t, e, f); got.String() != "removing/side/1" {
		t.Fatalf("registry %s, want removing/side/1 (left for FieldIndexRemove)", got)
	}
	if got := slotValues(t, e, f); got != "10" {
		t.Errorf("%s records hold a slot value, want the first batch's 10 only", got)
	}
	if got := diffOf(t, e, f); got != noDiff {
		t.Errorf("side rows: %s, want them untouched", got)
	}
}

// Demote step 6 frees the slot only once no record of the type holds a value
// in it: a value found after the NULL sweep's last batch (here a superuser
// write, standing in for any path the barrier would not cover) sends the
// workflow back to the sweep, and the slot is freed after it.
func TestFreeSlotWaitsForTheLastValue(t *testing.T) {
	e := migrated(t)
	f, ids := promoted(t, e, 12)
	startDemote(t, e, f)
	var once sync.Once
	var freeCalls atomic.Int64
	transition(t, e, f, demoteItem(f), runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 5},
		onActivity: func(name string, result converter.EncodedValue) {
			switch name {
			case backfill.ClearSlotActivity:
				var p backfill.Pending
				if result != nil && result.HasValue() {
					_ = result.Get(&p)
				}
				if p.Field == nil {
					once.Do(func() {
						mustExec(t, e.super, `UPDATE records SET px_num_1 = 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, ids[0])
					})
				}
			case backfill.FreeSlotActivity:
				freeCalls.Add(1)
			}
		}})
	if freeCalls.Load() < 2 {
		t.Fatalf("FreeSlot ran %d times, want it to find the value and run again after the sweep", freeCalls.Load())
	}
	requireDemoted(t, e, f)
}

// I4 and the column grants (TICK-1216, TICK-1217): only nava_worker may run
// the transitions' writes. Each step run once as nava_app, the API role,
// fails, and the field's rows are as they were: nava_app has no UPDATE on
// px_* or on storage, and the slot guard refuses it a slot release.
func TestOnlyTheWorkerRoleRunsTheTransitions(t *testing.T) {
	e := migrated(t)
	f, _ := readyField(t, e, 6)
	startPromote(t, e, f)
	g, _ := promoted(t, e, 6)
	mustExec(t, e.super, `UPDATE record_index_fields SET state = 'ready', storage = 'side' WHERE tenant_id = $1 AND id = $2`, g.tenant, g.field)
	// The NULL sweep's end state, so FreeSlot reaches the slot release.
	mustExec(t, e.super, `UPDATE records SET px_num_1 = NULL, px_list_at = NULL WHERE tenant_id = $1`, g.tenant)
	app := &backfill.Activities{Pool: e.app}
	for _, c := range []struct {
		f    fixture
		wt   string
		name string
	}{
		{f, fieldindex.PromoteWorkflowType, backfill.PromoteSweepActivity},
		{f, fieldindex.PromoteWorkflowType, backfill.PromoteStorageActivity},
		{g, fieldindex.DemoteWorkflowType, backfill.FreeSlotActivity},
	} {
		t.Run(c.name, func(t *testing.T) {
			reg, vals, bytes := slotRegistry(t, e, c.f), slotValues(t, e, c.f), rowBytes(t, e, c.f.tenant)
			r := newRun(t, c.f.tenant, runOptions{acts: app, workflowID: backfill.ChildID(c.f.tenant, c.wt, c.f.field, 1)})
			r.env.RegisterWorkflowWithOptions(func(ctx workflow.Context) error {
				ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute,
					RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}})
				var args []any
				if c.name == backfill.PromoteSweepActivity {
					args = []any{backfill.Cursor{}}
				}
				return workflow.ExecuteActivity(ctx, c.name, args...).Get(ctx, nil)
			}, workflow.RegisterOptions{Name: "test.one"})
			r.env.ExecuteWorkflow("test.one")
			if err := r.env.GetWorkflowError(); err == nil {
				t.Fatalf("%s ran as nava_app", c.name)
			}
			if got := slotRegistry(t, e, c.f); got.String() != reg.String() {
				t.Errorf("registry %s, was %s", got, reg)
			}
			if got := slotValues(t, e, c.f); got != vals {
				t.Errorf("%s slot values, were %s", got, vals)
			}
			if got := rowBytes(t, e, c.f.tenant); got != bytes {
				t.Error("records or audit bytes changed")
			}
		})
	}
}

// Two promoted fields of one type: promoting and demoting f_num on slot 1
// leaves f_text's slot 3 as it is, and px_list_at stays updated_at on every
// record that still holds a slot value (CI-A3-7): the sweeps set it from all
// five slots, not from their own alone.
func TestTransitionsKeepAnotherFieldsSlot(t *testing.T) {
	e := migrated(t)
	f, _ := readyField(t, e, 22)
	g := fixture{tenant: f.tenant, def: f.def, field: uuid.New(), key: "f_text"}
	mustExec(t, e.super, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, requested_version, storage, slot)
		VALUES ($1, $2, $3, 'f_text', 'text', 'promoting', 1, 'side', 3)`, g.tenant, g.field, g.def)
	transition(t, e, g, promoteItem(g), runOptions{})
	textSlot := `SELECT count(*) FILTER (WHERE px_text_1 IS NOT DISTINCT FROM data ->> 'f_text')::text FROM records WHERE tenant_id = $1`
	if got := queryString(t, e.super, textSlot, f.tenant); got != "22" {
		t.Fatalf("%s of 22 records hold f_text in slot 3 after its promotion", got)
	}
	requireListAt(t, e, f)

	startPromote(t, e, f)
	transition(t, e, f, promoteItem(f), runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 5}})
	requirePromoted(t, e, f)
	startDemote(t, e, f)
	transition(t, e, f, demoteItem(f), runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 5}})
	requireDemoted(t, e, f)
	if got := queryString(t, e.super, textSlot, f.tenant); got != "22" {
		t.Errorf("%s of 22 records hold f_text in slot 3 after f_num's promote and demote", got)
	}
	if n := queryString(t, e.super, `SELECT count(*)::text FROM records WHERE tenant_id = $1 AND px_list_at IS NULL`, f.tenant); n != "0" {
		t.Errorf("%s records lost px_list_at while f_text's slot is set", n)
	}
}
