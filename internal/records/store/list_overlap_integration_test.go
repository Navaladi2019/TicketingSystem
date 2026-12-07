//go:build integration

// TICK-1099: a budgeted count runs on a connection of its own, at the same
// time as the page, when the caller gives List a CountIn. The tracer below
// stamps each statement's start and end; nothing in production reads it.

package store_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// timedLog stamps the page and count statements, and holds the page back by
// pageHold before it is sent, so the count has time to start beside it.
type timedLog struct {
	mu                   sync.Mutex
	pageHold             time.Duration
	pageStart, pageEnd   time.Time
	countStart, countEnd time.Time
	countPID, pagePID    uint32
	counts               int
	sent                 []sentStmt
}

// sentStmt is one statement and the backend it went to.
type sentStmt struct {
	pid uint32
	sql string
}

type stmtKind struct{}

func (l *timedLog) TraceQueryStart(ctx context.Context, c *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sent = append(l.sent, sentStmt{c.PgConn().PID(), d.SQL})
	switch {
	case strings.Contains(d.SQL, "count(*) FROM (SELECT 1"):
		l.counts++
		l.countStart, l.countPID = time.Now(), c.PgConn().PID()
		return context.WithValue(ctx, stmtKind{}, "count")
	case strings.Contains(d.SQL, "ORDER BY r."):
		if l.pageHold > 0 {
			l.mu.Unlock()
			time.Sleep(l.pageHold)
			l.mu.Lock()
		}
		l.pageStart, l.pagePID = time.Now(), c.PgConn().PID()
		return context.WithValue(ctx, stmtKind{}, "page")
	}
	return ctx
}

func (l *timedLog) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch ctx.Value(stmtKind{}) {
	case "count":
		l.countEnd = time.Now()
	case "page":
		l.pageEnd = time.Now()
	}
}

func (l *timedLog) reset(hold time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pageHold, l.pageStart, l.pageEnd, l.countStart, l.countEnd = hold, time.Time{}, time.Time{}, time.Time{}, time.Time{}
	l.countPID, l.pagePID, l.counts, l.sent = 0, 0, 0, nil
}

func (l *timedLog) snapshot() *timedLog {
	l.mu.Lock()
	defer l.mu.Unlock()
	return &timedLog{pageStart: l.pageStart, pageEnd: l.pageEnd, countStart: l.countStart, countEnd: l.countEnd,
		countPID: l.countPID, pagePID: l.pagePID, counts: l.counts, sent: append([]sentStmt(nil), l.sent...)}
}

// on is every statement sent to backend pid, in order.
func (l *timedLog) on(pid uint32) []string {
	var out []string
	for _, s := range l.sent {
		if s.pid == pid {
			out = append(out, s.sql)
		}
	}
	return out
}

// overlapEnv is budgetEnv's cluster with a main pool of two connections and
// a count pool of countConns, both traced by tl.
type overlapEnv struct {
	*budgetEnv
	pool, countPool *pgxpool.Pool
	tl              *timedLog
}

func newOverlapEnv(t *testing.T, countConns int32) *overlapEnv {
	t.Helper()
	be := newBudgetEnv(t)
	tl := &timedLog{}
	open := func(n int32) *pgxpool.Pool {
		cfg := be.app.Config().Copy()
		cfg.MaxConns = n
		cfg.ConnConfig.Tracer = tl
		p, err := pgxpool.NewWithConfig(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	return &overlapEnv{budgetEnv: be, pool: open(2), countPool: open(countConns), tl: tl}
}

// countIn opens the count's transaction the way the handler does: the count
// pool and the tenant the page's transaction was opened for.
func (e *overlapEnv) countIn(tenant uuid.UUID) store.CountRunner {
	return func(ctx, actx context.Context, fn func(pgx.Tx) error) error {
		return tenancy.InTenantTx(ctx, e.countPool, tenant, fn, tenancy.AcquireContext(actx))
	}
}

func (e *overlapEnv) list(ctx context.Context, q store.ListQuery) (*store.ListPage, error) {
	var page *store.ListPage
	err := tenancy.InTenantTx(ctx, e.pool, q.TenantID, func(tx pgx.Tx) error {
		var err error
		page, err = store.List(ctx, tx, q)
		return err
	})
	return page, err
}

// idle checks both pools get every connection back: no count outlives List.
// A connection a cancelled context broke is destroyed by pgxpool in the
// background, so it is given a moment.
func (e *overlapEnv) idle(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for _, p := range []*pgxpool.Pool{e.pool, e.countPool} {
		for p.Stat().AcquiredConns() != 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if n := p.Stat().AcquiredConns(); n != 0 {
			t.Errorf("%d connections still acquired 2 s after List returned", n)
		}
	}
}

func TestOverlappedCount(t *testing.T) {
	e := newOverlapEnv(t, 2)
	ctx := context.Background()
	tenantA, defA := e.seed(t, 300)
	tenantB, _ := e.seed(t, 50) // another tenant's rows, which a count without RLS would add

	t.Run("count runs beside the page in a transaction of its own", func(t *testing.T) {
		const hold, delay = 300 * time.Millisecond, 150 * time.Millisecond
		e.tl.reset(hold)
		q := query(tenantA, defA, 10)
		q.CountDelay, q.CountIn = delay, e.countIn(tenantA)
		start := time.Now()
		page, err := e.list(ctx, q)
		took := time.Since(start)
		if err != nil {
			t.Fatal(err)
		}
		// Where is "true": RLS on the count's own connection is all that keeps
		// the other tenant's 50 rows out of the total.
		if page.TotalState != store.TotalExact || page.Total != 300 || len(page.Records) != 11 {
			t.Errorf("page = %d records, total %d %q; want 11 records, exact 300", len(page.Records), page.Total, page.TotalState)
		}
		s := e.tl.snapshot()
		if s.counts != 1 {
			t.Fatalf("count statements = %d, want 1", s.counts)
		}
		if s.countPID == s.pagePID {
			t.Errorf("count ran on the page's backend %d", s.pagePID)
		}
		if !s.countStart.Before(s.pageEnd) {
			t.Errorf("count started %v after the page ended: serial", s.countStart.Sub(s.pageEnd))
		}
		// Serial is at least hold + delay; overlapped is about the hold. The
		// wall time is logged, not asserted: a loaded host (the race
		// detector, other suites) moves it. The count starting before the
		// page was read, on another backend, is what serial cannot do.
		t.Logf("list took %v (serial would be at least %v)", took, hold+delay)
		if !page.CountRan || page.CountSerial || page.CountDuration < delay || page.CountAcquire <= 0 {
			t.Errorf("CountRan %v, CountSerial %v, CountDuration %v, CountAcquire %v; want ran beside the page for at least %v",
				page.CountRan, page.CountSerial, page.CountDuration, page.CountAcquire, delay)
		}
		// C3: BEGIN with the tenant, the budget's SET LOCALs with no savepoint,
		// the count, ROLLBACK; nothing else on that backend.
		stmts := s.on(s.countPID)
		if len(stmts) == 0 {
			t.Fatal("nothing traced on the count's backend")
		}
		if tn, ok := tenancy.BeginTenant(stmts[0]); !ok || tn != tenantA {
			t.Errorf("count's transaction began with %q, want InTenantTx's BEGIN for tenant %s", stmts[0], tenantA)
		}
		leg := strings.ToLower(strings.Join(stmts, "\n"))
		for _, want := range []string{"set local statement_timeout = '170'; set local max_parallel_workers_per_gather = 0", "rollback"} {
			if !strings.Contains(leg, want) {
				t.Errorf("count's backend never got %q:\n%s", want, leg)
			}
		}
		for _, never := range []string{"savepoint", "commit", "order by"} {
			if strings.Contains(leg, never) {
				t.Errorf("count's backend got %q:\n%s", never, leg)
			}
		}
		e.idle(t)
	})

	// ADR-006-A6 S8: the count's tenant is the one CountIn was built with
	// (the handler passes the resolved principal's), never read back from the
	// page's transaction. A runner built for tenant B counts, under B's RLS,
	// none of tenant A's type's rows: 0, where A's tenant would give 300.
	t.Run("the count's tenant is CountIn's, not the page transaction's", func(t *testing.T) {
		e.tl.reset(200 * time.Millisecond) // the count gets its connection first
		q := query(tenantA, defA, 10)
		q.CountIn = e.countIn(tenantB)
		page, err := e.list(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Records) != 11 || page.CountSerial || page.TotalState != store.TotalExact || page.Total != 0 {
			t.Errorf("%d records, total %d %q, serial %v; want tenant A's page and an exact 0 under the runner's tenant B",
				len(page.Records), page.Total, page.TotalState, page.CountSerial)
		}
		e.idle(t)
	})

	t.Run("a count over budget is unknown", func(t *testing.T) {
		e.tl.reset(0)
		q := query(tenantA, defA, 10)
		q.CountDelay, q.CountIn = 300*time.Millisecond, e.countIn(tenantA)
		page, err := e.list(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if page.TotalState != store.TotalUnknown || page.Total != 0 || len(page.Records) != 11 || page.CountSerial {
			t.Errorf("page = %d records, total %d %q, serial %v; want 11 records, unknown, beside the page",
				len(page.Records), page.Total, page.TotalState, page.CountSerial)
		}
		e.idle(t)
	})

	t.Run("a short first page cancels the count and keeps its connection", func(t *testing.T) {
		tn, df := e.seed(t, 7)
		e.tl.reset(100 * time.Millisecond) // the count starts before the page
		q := query(tn, df, 10)
		// A 3 s budget, so only the cancel can end the count early.
		q.CountDelay, q.CountBudgetOverride, q.CountIn = 2*time.Second, 3*time.Second, e.countIn(tn)
		conns := e.countPool.Stat().TotalConns()
		start := time.Now()
		page, err := e.list(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if page.TotalState != store.TotalExact || page.Total != 7 || page.CountRan {
			t.Errorf("total %d %q CountRan %v; want exact 7 from the page, no count", page.Total, page.TotalState, page.CountRan)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("list took %v: the short page waited for the count", took)
		}
		e.idle(t)
		s := e.tl.snapshot()
		if s.counts != 1 {
			t.Fatalf("count statements = %d, want 1 started beside the held page", s.counts)
		}
		if ran := s.countEnd.Sub(s.countStart); ran > time.Second {
			t.Errorf("the count ran %v: it was not cancelled", ran)
		}
		// C2: a cancel request, not a cancelled context, which would have
		// closed the connection.
		if after := e.countPool.Stat().TotalConns(); after < conns || after == 0 {
			t.Errorf("count pool has %d connections after the cancel, %d before: the cancel closed one", after, conns)
		}
	})

	t.Run("a cancelled request stops both statements", func(t *testing.T) {
		e.tl.reset(0)
		cctx, cancel := context.WithTimeout(ctx, 60*time.Millisecond)
		defer cancel()
		q := query(tenantA, defA, 10)
		q.CountDelay, q.CountIn = 3*time.Second, e.countIn(tenantA)
		start := time.Now()
		if _, err := e.list(cctx, q); err == nil {
			t.Fatal("a cancelled request returned a page")
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("cancelled list took %v: the count was not stopped", took)
		}
		e.idle(t)
	})
}

// C1: a full count pool never deadlocks. With one count connection and two
// lists at once, both complete: one counts beside its page, the other, which
// gets no connection before its page is read, counts after it on its own
// transaction, as before TICK-1099.
func TestOverlappedCountFullPool(t *testing.T) {
	e := newOverlapEnv(t, 1)
	ctx := context.Background()
	tenant, def := e.seed(t, 300)
	// Wide margins, so a loaded host (the race detector, other tests) cannot
	// make the first list miss its connection before its page is read.
	e.tl.reset(300 * time.Millisecond)
	pages := make([]*store.ListPage, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range pages {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := query(tenant, def, 10)
			// The count holds the one count connection longer than a page
			// takes, under a budget it cannot reach.
			q.CountDelay, q.CountBudgetOverride, q.CountIn = 600*time.Millisecond, 5*time.Second, e.countIn(tenant)
			pages[i], errs[i] = e.list(ctx, q)
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("two lists on a one-connection count pool did not return: deadlock")
	}
	serial := 0
	for i, p := range pages {
		if errs[i] != nil {
			t.Fatalf("list %d: %v", i, errs[i])
		}
		if p.TotalState != store.TotalExact || p.Total != 300 || !p.CountRan {
			t.Errorf("list %d: total %d %q, counted %v; want exact 300", i, p.Total, p.TotalState, p.CountRan)
		}
		if p.CountSerial {
			serial++
		}
	}
	if serial != 1 {
		t.Errorf("%d lists counted after their page, want exactly 1", serial)
	}
	e.idle(t)
}
