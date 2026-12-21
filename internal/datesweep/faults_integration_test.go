//go:build integration

package datesweep_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/recordports"
)

// faults cancels the run's context as its at-th statement starts, so that
// statement fails with context.Canceled before it is sent. COMMIT and
// ROLLBACK are not counted: a cancelled COMMIT may still have committed, and
// the tests below assert what an interrupted call left behind.
type faults struct {
	mu     sync.Mutex
	n, at  int
	cancel context.CancelFunc
}

func (f *faults) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	sql := strings.ToLower(strings.TrimSpace(d.SQL))
	if sql == "commit" || sql == "rollback" {
		return ctx
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	if f.n == f.at && f.cancel != nil {
		f.cancel()
	}
	return ctx
}

func (*faults) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// arm returns a context that the at-th statement cancels.
func (f *faults) arm(parent context.Context, at int) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	f.mu.Lock()
	f.n, f.at, f.cancel = 0, at, cancel
	f.mu.Unlock()
	return ctx, cancel
}

// faultPool is a pool of cfg's role whose statements f can fail.
func faultPool(t *testing.T, cfg *pgxpool.Config) (*pgxpool.Pool, *faults) {
	t.Helper()
	f := &faults{}
	c := cfg.Copy()
	c.ConnConfig.Tracer = f
	pool, err := pgxpool.NewWithConfig(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, f
}

// everyFault runs call with its at-th statement failing, for at = 1, 2, ...
// until a run succeeds. Each failed run must return an error and leave
// nothing behind (check). It fails if the call never succeeds or
// succeeds at once, which would mean no statement was interrupted.
func everyFault(t *testing.T, f *faults, call func(ctx context.Context) error, check func(at int)) int {
	t.Helper()
	for at := 1; at <= 400; at++ {
		ctx, cancel := f.arm(context.Background(), at)
		err := call(ctx)
		cancel()
		if err == nil {
			if at == 1 {
				t.Fatal("the first statement's failure was not reported")
			}
			return at - 1
		}
		check(at)
	}
	t.Fatal("the call never succeeded")
	return 0
}

// Book fails at any statement with an error and leaves the head as it was:
// the run stays the head's next, so the retry books it.
func TestBookFaultAtEveryStatement(t *testing.T) {
	e := migrated(t)
	pool, f := faultPool(t, e.workerCfg)
	for name, withTrigger := range map[string]bool{"books the next run": true, "ends the chain": false} {
		t.Run(name, func(t *testing.T) {
			ten := newTenant(t, e, "UTC")
			d := publishDue(t, e, ten, "P0D", "", nil)
			if err := ensureChain(e, ten.id); err != nil {
				t.Fatal(err)
			}
			if !withTrigger {
				mustExec(t, e.super, `UPDATE workflow_definition_versions SET trigger_on = 'record.created' WHERE id = $1`, d.version)
			}
			before := readHead(t, e, ten.id)
			self := *before.next
			n := everyFault(t, f, func(ctx context.Context) error {
				return datesweep.Book(workerContext(ctx, ten.id), pool, self)
			}, func(at int) {
				if h := readHead(t, e, ten.id); h.version != before.version || h.next == nil || *h.next != self {
					t.Fatalf("statement %d failed and the head moved: %+v, was %+v", at, h, before)
				}
			})
			h := readHead(t, e, ten.id)
			switch {
			case withTrigger && (h.next == nil || *h.next == self || h.version != before.version+1):
				t.Errorf("after %d failing statements Book left %+v, want the next run booked", n, h)
			case !withTrigger && h.next != nil:
				t.Errorf("after %d failing statements Book left %+v, want the chain ended", n, h)
			}
		})
	}
}

// EnsureChain and Restart, in a publish's or the restart route's
// transaction, fail at any statement with an error and commit nothing.
func TestChainFaultAtEveryStatement(t *testing.T) {
	e := migrated(t)
	pool, f := faultPool(t, e.appCfg)

	t.Run("EnsureChain", func(t *testing.T) {
		ten := newTenant(t, e, "UTC")
		publishDue(t, e, ten, "P0D", "", nil)
		everyFault(t, f, func(ctx context.Context) error {
			return tenancy.InTenantTx(ctx, pool, ten.id, func(tx pgx.Tx) error {
				return datesweep.EnsureChain(ctx, tx, ten.id)
			})
		}, func(at int) {
			if h := readHead(t, e, ten.id); h.exists || pending(t, e, ten.id) != 0 {
				t.Fatalf("statement %d failed and EnsureChain left head %+v, %d pending", at, h, pending(t, e, ten.id))
			}
		})
		if h := readHead(t, e, ten.id); h.next == nil || pending(t, e, ten.id) != 1 {
			t.Errorf("EnsureChain left head %+v, %d pending; want one run booked", h, pending(t, e, ten.id))
		}
	})

	t.Run("Restart", func(t *testing.T) {
		ten := newTenant(t, e, "UTC")
		publishDue(t, e, ten, "P0D", "", nil)
		if err := ensureChain(e, ten.id); err != nil {
			t.Fatal(err)
		}
		dispatch(t, e, *readHead(t, e, ten.id).next)
		mustExec(t, e.super, `UPDATE date_sweep_head SET next_at = now() - interval '1 hour' WHERE tenant_id = $1`, ten.id)
		before := readHead(t, e, ten.id)
		everyFault(t, f, func(ctx context.Context) error {
			return tenancy.InTenantTx(ctx, pool, ten.id, func(tx pgx.Tx) error {
				_, err := datesweep.Restart(ctx, tx, ten.id)
				return err
			})
		}, func(at int) {
			if h := readHead(t, e, ten.id); h.version != before.version || *h.next != *before.next {
				t.Fatalf("statement %d failed and Restart moved the head: %+v, was %+v", at, h, before)
			}
		})
		if h := readHead(t, e, ten.id); h.version != before.version+1 || *h.next == *before.next {
			t.Errorf("Restart left %+v, want a new run booked (was %+v)", h, before)
		}
	})
}

// A sweep interrupted at any statement never moves swept_through, and the
// runs that follow, each interrupted one statement later, still fire every
// due record exactly once (each record once, nothing missed).
func TestSweepFaultAtEveryStatement(t *testing.T) {
	e := migrated(t)
	pool, f := faultPool(t, e.workerCfg)
	ten := newTenant(t, e, "UTC")
	d := publishDue(t, e, ten, "P0D", "", nil)
	var records []uuid.UUID
	for range 2 {
		records = append(records, create(t, e, ten, map[string]any{"end_date": "2027-03-31"}))
	}
	now := at("2027-03-31")
	everyFault(t, f, func(ctx context.Context) error {
		s := &datesweep.Sweeper{Pool: pool, Records: recordports.DateSweepRecords{}, Now: func() time.Time { return now }}
		res, err := s.Sweep(workerContext(ctx, ten.id))
		if err == nil && res.Failed > 0 {
			return errFailedRecords
		}
		return err
	}, func(at int) {
		if got := sweptThrough(t, e, ten, d); got != "" {
			t.Fatalf("statement %d failed and swept_through moved to %q", at, got)
		}
	})
	for _, r := range records {
		if got := fired(t, e, r, d.id); len(got) != 1 || got[0] != "2027-03-31 started" {
			t.Errorf("record %s fired %v across the interrupted sweeps, want once", r, got)
		}
		if n := starts(t, e, d.version, r); n != 1 {
			t.Errorf("record %s has %d starts, want 1", r, n)
		}
	}
	if got := sweptThrough(t, e, ten, d); got != "2027-03-31" {
		t.Errorf("swept_through %q after the clean sweep, want 2027-03-31", got)
	}
}

// errFailedRecords is a sweep that returned no error but counted failed
// records: an interrupted run, for everyFault.
var errFailedRecords = errors.New("records failed")

// workerContext is ctx with tenant as the worker guard's verified tenant.
func workerContext(ctx context.Context, tenant uuid.UUID) context.Context {
	return workerguard.ContextWithTenant(ctx, tenant)
}
