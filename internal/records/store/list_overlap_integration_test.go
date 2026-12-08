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

// backendGone waits for backend pid to leave pg_stat_activity: its client
// connection was closed, not returned to a pool.
func (e *overlapEnv) backendGone(t *testing.T, pid uint32) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var n int
		if err := e.super.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE pid = $1`, int64(pid)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("backend %d is still connected: the cancelled leg's connection went back to the pool", pid)
			return
		}
		time.Sleep(20 * time.Millisecond)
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
		if page.CountPath != store.CountPathLeg {
			t.Errorf("CountPath %q, want %q (A6-7)", page.CountPath, store.CountPathLeg)
		}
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
		// The count gets its connection first, as in the tenant subtest above:
		// with no hold a slow runner can read the page before the leg has a
		// connection, and List then counts on the page's transaction (serial).
		e.tl.reset(200 * time.Millisecond)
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

	t.Run("a short first page cancels the count and closes its connection", func(t *testing.T) {
		tn, df := e.seed(t, 7)
		e.tl.reset(100 * time.Millisecond) // the count starts before the page
		q := query(tn, df, 10)
		// A 3 s budget, so only the cancel can end the count early.
		q.CountDelay, q.CountBudgetOverride, q.CountIn = 2*time.Second, 3*time.Second, e.countIn(tn)
		start := time.Now()
		page, err := e.list(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if page.TotalState != store.TotalExact || page.Total != 7 || page.CountRan {
			t.Errorf("total %d %q CountRan %v; want exact 7 from the page, no count", page.Total, page.TotalState, page.CountRan)
		}
		if page.CountPath != store.CountPathCancelled {
			t.Errorf("CountPath %q, want %q: the page stopped its leg (A6-7)", page.CountPath, store.CountPathCancelled)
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
		// S9 (3) after M1: a leg a cancel was sent to never goes back to the
		// pool; its backend ends.
		e.backendGone(t, s.countPID)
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
		// A6-7: one path per list, fallback exactly when the count ran serially.
		if want := map[bool]store.CountPath{true: store.CountPathFallback, false: store.CountPathLeg}[p.CountSerial]; p.CountPath != want {
			t.Errorf("list %d: CountPath %q, serial %v; want %q", i, p.CountPath, p.CountSerial, want)
		}
	}
	if serial != 1 {
		t.Errorf("%d lists counted after their page, want exactly 1", serial)
	}
	e.idle(t)
}

// A2-8 (3c) on the count leg (TICK-1099 security test 2): a count connection
// that goes back to the pool carries nothing into the next transaction on
// it. Width 1, so every step runs on the same backend: an unknown leg (its
// count timed out), then a short page whose leg had ended (no cancel sent,
// so the connection is kept), then a plain transaction and another tenant's.
func TestOverlappedCountLeavesNothingOnItsConnection(t *testing.T) {
	e := newOverlapEnv(t, 1)
	ctx := context.Background()
	tenantA, defA := e.seed(t, 300)
	tenantS, defS := e.seed(t, 7)
	tenantB, _ := e.seed(t, 20)

	type sess struct {
		timeout, workers string
		// rows is what the session may read outside any transaction: with no
		// tenant set RLS lets nothing through.
		rows int
		pid  uint32
	}
	read := func() sess {
		var s sess
		if err := e.countPool.QueryRow(ctx, `SELECT current_setting('statement_timeout'), current_setting('max_parallel_workers_per_gather'),
			(SELECT count(*) FROM records), pg_backend_pid()`).Scan(&s.timeout, &s.workers, &s.rows, &s.pid); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := read()
	if before.rows != 0 {
		t.Fatalf("%d rows readable with no tenant set; the check proves nothing", before.rows)
	}

	// An unknown leg: the count times out on its own 20 ms budget while the
	// page is held.
	e.tl.reset(150 * time.Millisecond)
	q := query(tenantA, defA, 10)
	q.CountDelay, q.CountBudgetOverride, q.CountIn = 2*time.Second, 20*time.Millisecond, e.countIn(tenantA)
	page, err := e.list(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalState != store.TotalUnknown || page.CountSerial {
		t.Fatalf("total %q, serial %v; want unknown from the leg", page.TotalState, page.CountSerial)
	}
	if s := e.tl.snapshot(); s.countPID != before.pid {
		t.Fatalf("the leg ran on backend %d, want %d", s.countPID, before.pid)
	}

	// A short page whose leg has ended: no cancel is sent, the connection is
	// kept.
	e.tl.reset(300 * time.Millisecond)
	q = query(tenantS, defS, 10)
	q.CountIn = e.countIn(tenantS)
	page, err = e.list(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalState != store.TotalExact || page.Total != 7 || page.CountRan {
		t.Fatalf("total %d %q, CountRan %v; want exact 7 from the page", page.Total, page.TotalState, page.CountRan)
	}
	if s := e.tl.snapshot(); s.counts != 1 || s.countPID != before.pid {
		t.Fatalf("count statements %d on backend %d; want 1 on %d (the leg ran and ended before the page)", s.counts, s.countPID, before.pid)
	}
	e.idle(t)

	// The next plain transaction on that backend: default settings, no tenant.
	if after := read(); after != before {
		t.Errorf("session after an unknown leg and a short page = %+v, before = %+v", after, before)
	}
	// Tenant B, same backend: the default timeout and its own rows only.
	err = tenancy.InTenantTx(ctx, e.countPool, tenantB, func(tx pgx.Tx) error {
		var timeout string
		var pid uint32
		var foreign, own int
		if err := tx.QueryRow(ctx, `SELECT current_setting('statement_timeout'), pg_backend_pid(),
			(SELECT count(*) FROM records WHERE tenant_id <> $1::uuid), (SELECT count(*) FROM records)`, tenantB.String()).Scan(&timeout, &pid, &foreign, &own); err != nil {
			return err
		}
		if pid != before.pid || timeout != before.timeout || foreign != 0 || own != 20 {
			t.Errorf("tenant B tx: pid %d (want %d), timeout %q (want %q), foreign rows %d, own rows %d (want 0 and 20)",
				pid, before.pid, timeout, before.timeout, foreign, own)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
