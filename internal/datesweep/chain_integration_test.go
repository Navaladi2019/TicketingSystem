//go:build integration

package datesweep_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// head is a tenant's date_sweep_head as the superuser reads it.
type head struct {
	exists  bool
	version int64
	next    *uuid.UUID
	nextAt  *time.Time
}

func readHead(t *testing.T, e itEnv, tenant uuid.UUID) head {
	t.Helper()
	h := head{exists: true}
	err := e.super.QueryRow(context.Background(), `SELECT version, next_outbox_id, next_at FROM date_sweep_head WHERE tenant_id = $1`,
		tenant).Scan(&h.version, &h.next, &h.nextAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return head{}
	}
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// pending counts the tenant's date.sweep rows the relay has not dispatched.
func pending(t *testing.T, e itEnv, tenant uuid.UUID) int {
	t.Helper()
	return count(t, e.super, `SELECT count(*) FROM outbox WHERE tenant_id = $1 AND kind = $2 AND dispatched_at IS NULL`,
		tenant, outbox.DateSweepKind)
}

// dispatch marks run o dispatched, as the relay does when it starts it.
func dispatch(t *testing.T, e itEnv, o uuid.UUID) {
	t.Helper()
	mustExec(t, e.super, `UPDATE outbox SET dispatched_at = now() WHERE id = $1`, o)
}

func ensureChain(e itEnv, tenant uuid.UUID) error {
	return tenancy.InTenantTx(context.Background(), e.app, tenant, func(tx pgx.Tx) error {
		return datesweep.EnsureChain(context.Background(), tx, tenant)
	})
}

func restart(e itEnv, tenant uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tenancy.InTenantTx(context.Background(), e.app, tenant, func(tx pgx.Tx) error {
		var err error
		id, err = datesweep.Restart(context.Background(), tx, tenant)
		return err
	})
	return id, err
}

// EnsureChain creates the head and books the first run for now, through
// EnqueueDateSweep: kind date.sweep, payload {}, target_key
// date.sweep:<id>, target_seq the head's version, dedupe date.sweep:<version>,
// its own id as origin at depth 0, no workflow_ref.
func TestEnsureChainBooksTheFirstRun(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	publishDue(t, e, f, "P0D", "", nil)
	if err := ensureChain(e, f.id); err != nil {
		t.Fatal(err)
	}
	h := readHead(t, e, f.id)
	if !h.exists || h.next == nil || h.nextAt == nil || h.version != 1 {
		t.Fatalf("head %+v, want version 1 naming the first run", h)
	}
	var (
		kind, dedupe, targetKey, payload string
		seq                              int64
		cause                            uuid.UUID
		depth                            int16
		availableIn                      float64
	)
	if err := e.super.QueryRow(context.Background(), `SELECT kind, dedupe_key, target_key, target_seq, payload::text,
		causation_id, causation_depth, extract(epoch FROM available_at - now()) FROM outbox WHERE id = $1`, *h.next).
		Scan(&kind, &dedupe, &targetKey, &seq, &payload, &cause, &depth, &availableIn); err != nil {
		t.Fatal(err)
	}
	if kind != outbox.DateSweepKind || dedupe != "date.sweep:1" || targetKey != "date.sweep:"+h.next.String() ||
		seq != 1 || payload != "{}" || cause != *h.next || depth != 0 || availableIn > 1 {
		t.Errorf("row: kind %s dedupe %s target %s seq %d payload %s cause %s depth %d available in %.0fs",
			kind, dedupe, targetKey, seq, payload, cause, depth, availableIn)
	}
	if n := count(t, e.super, `SELECT count(*) FROM workflow_ref WHERE outbox_id = $1`, *h.next); n != 0 {
		t.Errorf("%d workflow_ref rows for a sweep run, want 0", n)
	}
	// A second publish books nothing.
	if err := ensureChain(e, f.id); err != nil {
		t.Fatal(err)
	}
	if got := readHead(t, e, f.id); got.version != 1 || *got.next != *h.next || pending(t, e, f.id) != 1 {
		t.Errorf("after a second EnsureChain: head %+v, %d pending; want unchanged, 1", got, pending(t, e, f.id))
	}
}

// CI-13: Book retried after its commit, two EnsureChain at once, and a
// duplicate start each leave exactly one pending row. With no date trigger
// left the chain ends; an EnsureChain racing that end leaves one chain.
func TestCI13OneChain(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)

	// Two publishes at once.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { errs[i] = ensureChain(e, f.id) })
	}
	wg.Wait()
	if errors.Join(errs...) != nil {
		t.Fatal(errors.Join(errs...))
	}
	if n := pending(t, e, f.id); n != 1 {
		t.Fatalf("two EnsureChain at once: %d pending rows, want 1", n)
	}
	first := *readHead(t, e, f.id).next
	dispatch(t, e, first)

	// The run books the next one an interval later; a retry after its commit,
	// and a duplicate start of the same run, book nothing.
	for range 2 {
		wg.Go(func() {
			if err := datesweep.Book(asTenant(f.id), e.worker, first, datesweep.Every(15*time.Minute)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := datesweep.Book(asTenant(f.id), e.worker, first); err != nil {
		t.Fatal(err)
	}
	h := readHead(t, e, f.id)
	if n := pending(t, e, f.id); n != 1 || h.next == nil || *h.next == first || h.version != 2 {
		t.Fatalf("after Book, its retry and a duplicate: %d pending, head %+v; want 1 and version 2", n, h)
	}
	if in := time.Until(*h.nextAt); in < 14*time.Minute || in > 16*time.Minute {
		t.Errorf("next run due in %v, want the 15 minute interval", in)
	}
	var availableAt time.Time
	if err := e.super.QueryRow(context.Background(), `SELECT available_at FROM outbox WHERE id = $1`, *h.next).Scan(&availableAt); err != nil {
		t.Fatal(err)
	}
	if !availableAt.Equal(*h.nextAt) {
		t.Errorf("row available at %v, head next_at %v; want equal", availableAt, *h.nextAt)
	}

	// No date trigger left: the next run ends the chain and books nothing.
	second := *h.next
	dispatch(t, e, second)
	publishVersion(t, superExec{e.super}, f, d.id, 2, def.OnRecordCreated, `{"on": "record.created", "entity": "`+entityKey+`"}`)
	if err := datesweep.Book(asTenant(f.id), e.worker, second); err != nil {
		t.Fatal(err)
	}
	if h := readHead(t, e, f.id); h.next != nil || h.nextAt != nil || pending(t, e, f.id) != 0 {
		t.Fatalf("no trigger left: head %+v, %d pending; want an ended chain", h, pending(t, e, f.id))
	}

	// A publish racing the last run: it holds the head lock with its new
	// date trigger uncommitted while the run waits; whichever order the two
	// take, one chain is left.
	if err := ensureChain(e, f.id); err != nil {
		t.Fatal(err)
	}
	third := *readHead(t, e, f.id).next
	dispatch(t, e, third)
	publishVersion(t, superExec{e.super}, f, d.id, 3, def.OnRecordCreated, `{"on": "record.created", "entity": "`+entityKey+`"}`)
	ctx := context.Background()
	tx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", f.id.String()); err != nil {
		t.Fatal(err)
	}
	publishVersion(t, txExec{tx}, f, d.id, 4, "date.due", dueTrigger("P0D", ""))
	if err := datesweep.EnsureChain(ctx, tx, f.id); err != nil {
		t.Fatal(err)
	}
	booked := make(chan error, 1)
	go func() { booked <- datesweep.Book(asTenant(f.id), e.worker, third) }()
	time.Sleep(300 * time.Millisecond)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-booked; err != nil {
		t.Fatal(err)
	}
	if h := readHead(t, e, f.id); h.next == nil || pending(t, e, f.id) != 1 {
		t.Errorf("publish racing the end: head %+v, %d pending; want one live chain", h, pending(t, e, f.id))
	}
}

// Book from a run that is not the head's books nothing; a tenant with no
// head is ErrHeadNotFound; Book never touches another tenant's head.
func TestBookIsFenced(t *testing.T) {
	e := migrated(t)
	a, b := newTenant(t, e, "UTC"), newTenant(t, e, "UTC")
	publishDue(t, e, a, "P0D", "", nil)
	publishDue(t, e, b, "P0D", "", nil)
	if err := datesweep.Book(asTenant(a.id), e.worker, uuid.Must(uuid.NewV7())); !errors.Is(err, datesweep.ErrHeadNotFound) {
		t.Fatalf("Book with no head = %v, want ErrHeadNotFound", err)
	}
	for _, f := range []tenantFx{a, b} {
		if err := ensureChain(e, f.id); err != nil {
			t.Fatal(err)
		}
	}
	hb := readHead(t, e, b.id)
	// A's worker names B's run: A's head does not name it, so nothing moves.
	if err := datesweep.Book(asTenant(a.id), e.worker, *hb.next); err != nil {
		t.Fatal(err)
	}
	if got := readHead(t, e, b.id); got.version != hb.version || *got.next != *hb.next {
		t.Errorf("tenant B's head moved: %+v, was %+v", got, hb)
	}
	if n := pending(t, e, a.id); n != 1 {
		t.Errorf("tenant A: %d pending, want 1", n)
	}
	if err := tenancy.InTenantTx(context.Background(), e.app, a.id, func(tx pgx.Tx) error {
		return datesweep.EnsureChain(context.Background(), tx, b.id)
	}); !errors.Is(err, datesweep.ErrTenantMismatch) {
		t.Errorf("EnsureChain naming another tenant = %v, want ErrTenantMismatch", err)
	}
}

// CI-14, restart half, and Restart: a live chain is ErrAlive, no head or an
// ended chain ErrNoChain, and none of them writes anything. A dead chain
// gets a new run for now; the late old run then books nothing, and the
// restarted chain misses nothing. Tenant B's head never changes.
func TestCI14Restart(t *testing.T) {
	e := migrated(t)
	a, b := newTenant(t, e, "UTC"), newTenant(t, e, "UTC")
	d := publishDue(t, e, a, "P0D", "", nil)
	publishDue(t, e, b, "P0D", "", nil)
	if _, err := restart(e, a.id); !errors.Is(err, datesweep.ErrNoChain) {
		t.Fatalf("Restart with no head = %v, want ErrNoChain", err)
	}
	if h := readHead(t, e, a.id); h.exists {
		t.Fatalf("Restart with no head wrote one: %+v", h)
	}
	for _, f := range []tenantFx{a, b} {
		if err := ensureChain(e, f.id); err != nil {
			t.Fatal(err)
		}
	}
	hb := readHead(t, e, b.id)
	live := readHead(t, e, a.id)
	if _, err := restart(e, a.id); !errors.Is(err, datesweep.ErrAlive) {
		t.Fatalf("Restart of a live chain = %v, want ErrAlive", err)
	}
	if got := readHead(t, e, a.id); got.version != live.version || pending(t, e, a.id) != 1 {
		t.Errorf("Restart of a live chain wrote: head %+v, %d pending", got, pending(t, e, a.id))
	}
	// Dead: the run is 11 minutes overdue and never ran. A record fell due
	// meanwhile.
	old := *live.next
	mustExec(t, e.super, `UPDATE date_sweep_head SET next_at = now() - interval '11 minutes' WHERE tenant_id = $1`, a.id)
	mustExec(t, e.super, `UPDATE date_sweep_state SET swept_through = '2027-03-28' WHERE definition_id = $1`, d.id)
	r := create(t, e, a, map[string]any{"end_date": "2027-03-30"})
	id, err := restart(e, a.id)
	if err != nil {
		t.Fatal(err)
	}
	h := readHead(t, e, a.id)
	if h.next == nil || *h.next != id || id == old || h.version != live.version+1 || time.Until(*h.nextAt) > time.Second {
		t.Fatalf("after Restart: head %+v, returned %s; want the new run, due now", h, id)
	}
	dispatch(t, e, old)
	if err := datesweep.Book(asTenant(a.id), e.worker, old); err != nil {
		t.Fatal(err)
	}
	if got := readHead(t, e, a.id); *got.next != id || got.version != h.version {
		t.Errorf("the late old run booked: head %+v", got)
	}
	sweep(t, e, a, at("2027-03-31"))
	if n := starts(t, e, d.version, r); n != 1 {
		t.Errorf("the restarted chain's sweep: %d starts of the record due while it was dead, want 1", n)
	}
	// Ended: ErrNoChain, nothing written.
	mustExec(t, e.super, `UPDATE date_sweep_head SET next_outbox_id = NULL, next_at = NULL WHERE tenant_id = $1`, a.id)
	before := pending(t, e, a.id)
	if _, err := restart(e, a.id); !errors.Is(err, datesweep.ErrNoChain) {
		t.Errorf("Restart of an ended chain = %v, want ErrNoChain", err)
	}
	if got := readHead(t, e, a.id); got.next != nil || pending(t, e, a.id) != before {
		t.Errorf("Restart of an ended chain wrote: head %+v", got)
	}
	if got := readHead(t, e, b.id); got.version != hb.version || *got.next != *hb.next {
		t.Errorf("tenant B's head changed: %+v, was %+v", got, hb)
	}
	if err := tenancy.InTenantTx(context.Background(), e.app, a.id, func(tx pgx.Tx) error {
		_, err := datesweep.Restart(context.Background(), tx, b.id)
		return err
	}); !errors.Is(err, datesweep.ErrTenantMismatch) {
		t.Errorf("Restart naming another tenant = %v, want ErrTenantMismatch", err)
	}
}
