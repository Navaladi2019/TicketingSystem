//go:build integration

package backfill_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/backfill"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// TICK-1222 (S21d T6, S22 rework; ADR-006-A3 A3-5 unflag, TA re-check fix 3;
// PLAN-007-A3 D-7A3-5): unflagging a promoted field runs FieldIndexRemove,
// which flips storage to side, runs the barrier, NULLs px_<s> for every
// record of the type with T4's ClearSlot, and frees the slot (FreeSlot) only
// then, before the side rows go and the registry row is deleted.

// slotAtFree is what the FreeSlot hook saw, in the transaction that cleared
// the slot: the records of the type still holding a value in px_num_1.
type slotAtFree struct {
	mu   sync.Mutex
	seen []string
}

func (s *slotAtFree) hook(t *testing.T, f fixture) func(context.Context, pgx.Tx) {
	return func(ctx context.Context, tx pgx.Tx) {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND px_num_1 IS NOT NULL`,
			f.tenant, f.def).Scan(&n); err != nil {
			t.Error(err)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.seen = append(s.seen, fmt.Sprint(n))
	}
}

func (s *slotAtFree) get() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

// unflag is the publish's flip (TestPublishUnflagFlipsToRemoving) followed
// by a removal run of the coordinator with acts and remover.
func unflag(t *testing.T, e itEnv, f fixture, o runOptions) *run {
	t.Helper()
	flipRemoving(t, e, f, 2)
	r := newRun(t, f.tenant, o)
	r.signal(removeItem(f, 2), 0)
	if err := r.coordinate(workerguard.RunInput{}); err != nil {
		t.Fatal(err)
	}
	r.requireGuardClean()
	return r
}

// The A3-5 test. A promoted field is unflagged while writers keep changing,
// clearing and inserting records of the type, both between the NULL sweep's
// batches (deterministically, after each ClearSlot) and throughout the run
// (a writer goroutine). At the moment the slot is cleared, in the same
// transaction, px_<s> IS NULL for every record of the type; a write landing
// during the sweep does not fill px_<s> again; and the run ends with no
// slot value, no side row and no registry row. The run continues as new
// mid-sweep (BatchSize 5, two steps a run).
func TestUnflagPromotedNullsEverySlotValueBeforeTheSlotIsFreed(t *testing.T) {
	e := migrated(t)
	f, ids := promoted(t, e, 40)
	if got := slotValues(t, e, f); got != "40" {
		t.Fatalf("%s records hold a slot value after the promotion, want 40", got)
	}

	acts := &backfill.Activities{Pool: e.worker, BatchSize: 5}
	freed := &slotAtFree{}
	backfill.SetSlotFreed(acts, freed.hook(t, f))

	// During step 3: after each NULL-sweep batch, one record gets a new value
	// and one new record is inserted; neither may hold a slot value.
	var during atomic.Int64
	onActivity := func(name string, _ converter.EncodedValue) {
		if name != backfill.ClearSlotActivity {
			return
		}
		ctx := context.Background()
		i := int(during.Add(1))
		changed, inserted := ids[i%len(ids)], uuid.Must(uuid.NewV7())
		if err := setValue(ctx, e, f, changed, fmt.Sprint(90_000+i)); err != nil {
			t.Error(err)
		}
		if err := writeRecord(ctx, e, f, inserted, 80_000+i); err != nil {
			t.Error(err)
		}
		var n int
		if err := e.super.QueryRow(ctx, `SELECT count(*) FROM records WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND px_num_1 IS NOT NULL`,
			f.tenant, []uuid.UUID{changed, inserted}).Scan(&n); err != nil {
			t.Error(err)
		} else if n != 0 {
			t.Errorf("a write during the NULL sweep filled px_num_1 on %d of its 2 records", n)
		}
	}

	// Throughout the run: a writer keeps updating records of the type.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var background atomic.Int64
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if err := setValue(context.Background(), e, f, ids[(7*i)%len(ids)], fmt.Sprint(70_000+i)); err != nil {
				t.Error(err)
				return
			}
			background.Add(1)
		}
	}()

	r := unflag(t, e, f, runOptions{acts: acts, remover: &backfill.Remove{MaxBatchesPerRun: 2}, onActivity: onActivity})
	close(stop)
	wg.Wait()

	if during.Load() == 0 {
		t.Fatal("no write landed during the NULL sweep: step 3 was not exercised")
	}
	if background.Load() == 0 {
		t.Error("the background writer never wrote")
	}
	if got := freed.get(); len(got) != 1 || got[0] != "0" {
		t.Fatalf("FreeSlot saw %v records with px_num_1 set when it freed the slot, want exactly one release seeing 0", got)
	}
	if got := slotValues(t, e, f); got != "0" {
		t.Errorf("%s records hold a slot value after the unflag, want 0", got)
	}
	requireRemoved(t, e, f)
	requireListAt(t, e, f)
	if log := r.childLog(); len(log) < 2 || log[len(log)-1] != "done "+removeChild(f, 2) {
		t.Errorf("children %v, want the removal, continued as new, then done", log)
	}
}

// Then a different field of the same value type is promoted into the freed
// slot: its slot holds exactly its own values, and no record matches one of
// the old field's values through it (the A3-5 stale-match the TA re-check
// fix 3 closes).
func TestFreedSlotNeverMatchesTheOldFieldsValues(t *testing.T) {
	e := migrated(t)
	f, ids := promoted(t, e, 30)
	unflag(t, e, f, runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 7}})
	requireRemoved(t, e, f)

	// g, another num field of the type: values 1000+i on the same records.
	g := fixture{tenant: f.tenant, def: f.def, field: uuid.New(), key: "f_num_b"}
	g.register(t, e, "num", fieldindex.StateReady)
	for i, id := range ids {
		if err := setValue(context.Background(), e, g, id, fmt.Sprint(1000+i)); err != nil {
			t.Fatal(err)
		}
	}
	startPromote(t, e, g)
	// Before the sweep has run, the slot is empty: nothing stale for the
	// partial index to return.
	if got := slotValues(t, e, g); got != "0" {
		t.Fatalf("%s records hold a value in slot 1 when it is given to g, want 0", got)
	}
	transition(t, e, g, promoteItem(g), runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 7}})
	requirePromoted(t, e, g)
	// The old field's values were 0..29: a filter on g's slot for any of
	// them matches nothing.
	if n := queryString(t, e.super, `SELECT count(*)::text FROM records WHERE tenant_id = $1 AND entity_definition_id = $2
		AND px_num_1 = ANY(ARRAY(SELECT generate_series(0, 29))::numeric[])`, f.tenant, f.def); n != "0" {
		t.Errorf("%s records match an old f_num value through g's slot, want 0", n)
	}
}

// A field unflagged mid-promotion (TestPromoteStopsWhenTheFieldIsRemoved
// leaves it removing/side/1 with part of the sweep written) is removed the
// same way: the slot values the sweep wrote are NULLed before the slot and
// the row go.
func TestUnflagMidPromotionClearsThePartialSweep(t *testing.T) {
	e := migrated(t)
	f, _ := readyField(t, e, 30)
	startPromote(t, e, f)
	var once sync.Once
	transition(t, e, f, promoteItem(f), runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 10},
		onActivity: func(name string, _ converter.EncodedValue) {
			if name == backfill.PromoteSweepActivity {
				once.Do(func() { flipRemoving(t, e, f, 2) })
			}
		}})
	if got := slotRegistry(t, e, f); got.String() != "removing/side/1" {
		t.Fatalf("registry %s, want removing/side/1", got)
	}
	if got := slotValues(t, e, f); got == "0" {
		t.Fatal("the partial sweep wrote no slot value: nothing to clear")
	}
	r := newRun(t, f.tenant, runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 4}})
	r.signal(removeItem(f, 2), 0)
	if err := r.coordinate(workerguard.RunInput{}); err != nil {
		t.Fatal(err)
	}
	r.requireGuardClean()
	if got := slotValues(t, e, f); got != "0" {
		t.Errorf("%s records hold a slot value after the unflag, want 0", got)
	}
	requireRemoved(t, e, f)
	requireListAt(t, e, f)
}

// A replay of the remove outbox row, after the removal and while another
// field holds the slot, is a no-op: the row is gone, so the storage flip,
// the NULL sweep and the release change nothing, and the other field's slot
// values stay.
func TestUnflagPromotedReplayIsANoOp(t *testing.T) {
	e := migrated(t)
	f, ids := promoted(t, e, 12)
	unflag(t, e, f, runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 5}})
	requireRemoved(t, e, f)

	g := fixture{tenant: f.tenant, def: f.def, field: uuid.New(), key: "f_num_b"}
	g.register(t, e, "num", fieldindex.StateReady)
	for i, id := range ids {
		if err := setValue(context.Background(), e, g, id, fmt.Sprint(500+i)); err != nil {
			t.Fatal(err)
		}
	}
	startPromote(t, e, g)
	transition(t, e, g, promoteItem(g), runOptions{})
	requirePromoted(t, e, g)
	before := rowBytes(t, e, f.tenant)
	slotBefore := slotDiffOf(t, e, g)

	acts := &backfill.Activities{Pool: e.worker, BatchSize: 5}
	freed := &slotAtFree{}
	backfill.SetSlotFreed(acts, freed.hook(t, g))
	r := newRun(t, f.tenant, runOptions{acts: acts})
	r.signal(removeItem(f, 2), 0)
	if err := r.coordinate(workerguard.RunInput{}); err != nil {
		t.Fatal(err)
	}
	r.requireGuardClean()
	if got := freed.get(); len(got) != 0 {
		t.Errorf("the replay released a slot %d times, want none", len(got))
	}
	if got := slotRegistry(t, e, g); got.String() != "ready/slot/1" {
		t.Errorf("g's registry %s after the replay, want ready/slot/1", got)
	}
	if got := slotDiffOf(t, e, g); got != slotBefore || got != noSlotDiff {
		t.Errorf("g's slot after the replay: %s, want %s", got, noSlotDiff)
	}
	if got := rowBytes(t, e, f.tenant); got != before {
		t.Error("the replay changed records or audit bytes")
	}
	requireRemoved(t, e, f)
}

// The TICK-1222 versioning gate against PostgreSQL: a removal that replays
// on workflow.DefaultVersion (started before the S21d upgrade) still removes
// a field that was never promoted, through S22's barrier, batches and
// Retire, and runs no RemoveStorage.
func TestRemoveOnTheDefaultVersionStillRemovesAnUnpromotedField(t *testing.T) {
	e := migrated(t)
	f := newFixture(t, e, "num", fieldindex.StateReady)
	insertRecords(t, e, f, 15)
	flipRemoving(t, e, f, 2)
	var storageRuns atomic.Int64
	r := newRun(t, f.tenant, runOptions{acts: &backfill.Activities{Pool: e.worker, BatchSize: 4},
		onActivity: func(name string, _ converter.EncodedValue) {
			if name == backfill.RemoveStorageActivity {
				storageRuns.Add(1)
			}
		}})
	r.env.OnGetVersion(backfill.UnflagSlotChange, workflow.DefaultVersion, backfill.UnflagSlotVersion).Return(workflow.DefaultVersion)
	r.signal(removeItem(f, 2), 0)
	if err := r.coordinate(workerguard.RunInput{}); err != nil {
		t.Fatal(err)
	}
	r.requireGuardClean()
	if n := storageRuns.Load(); n != 0 {
		t.Errorf("RemoveStorage ran %d times on the default version, want 0", n)
	}
	requireRemoved(t, e, f)
}
