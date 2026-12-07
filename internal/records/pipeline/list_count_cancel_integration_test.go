//go:build integration

// ADR-006-A6 S9 (TICK-1099): a cancel reaches only the count it was sent for.
// Through the transaction-mode PgBouncer when the suite has one, as on the
// compose stack.

package pipeline_test

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// pageHold delays every page statement by d before it is sent, so a list's
// count is in flight when its page is read.
type pageHold struct{ d time.Duration }

func (h pageHold) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, " ORDER BY r.") {
		time.Sleep(h.d)
	}
	return ctx
}
func (pageHold) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// countPools are a page pool (two connections, page statements held back)
// and a one-connection count pool, through PgBouncer when
// NAVA_TEST_PGBOUNCER_URL is set, else straight to the cluster.
func countPools(t *testing.T, e env) (page, count *pgxpool.Pool, bouncer bool) {
	t.Helper()
	cfg := e.app.Config().Copy()
	if raw := os.Getenv("NAVA_TEST_PGBOUNCER_URL"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		pw, _ := testPassword("nava_app")
		u.User = url.UserPassword("nava_app", pw)
		u.Path = "/" + e.platform
		cfg = serverPoolConfig(t, u.String())
		bouncer = true
	}
	open := func(n int32, tracer pgx.QueryTracer) *pgxpool.Pool {
		c := cfg.Copy()
		c.MaxConns, c.ConnConfig.Tracer = n, tracer
		p, err := pgxpool.NewWithConfig(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	return open(2, pageHold{30 * time.Millisecond}), open(1, nil), bouncer
}

// seedRecords gives tenant f n records of the fixture type and returns its id.
func seedRecords(t *testing.T, e env, f tenantFixture, n int) uuid.UUID {
	t.Helper()
	var def uuid.UUID
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		var err error
		def, err = pipeline.DefinitionID(context.Background(), tx, f.id, entityKey)
		return err
	})
	ctx := context.Background()
	stx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stx.Rollback(ctx) }()
	if _, err := stx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	if _, err := stx.Exec(ctx, `INSERT INTO records (tenant_id, id, entity_definition_id, version, schema_version, number, state, created_at, updated_at, data)
		SELECT $1, gen_random_uuid(), $2, 1, 1, 'C-' || gen_random_uuid(), 'active', now() - (g || ' seconds')::interval, now(), '{}'
		FROM generate_series(1, $3::int) g`, f.id, def, n); err != nil {
		t.Fatal(err)
	}
	if err := stx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return def
}

// S9: tenant A's short first page cancels its count after the count has
// already returned (CountHold keeps it in flight). The cancel cannot be
// shown to have landed, so the leg's connection is closed, never handed to
// the next list. Tenant B's list, next on the same one-connection count
// pool, gets an exact count every time.
func TestSideCountLateCancelStaysWithItsList(t *testing.T) {
	e := migrated(t)
	a, b := seedTenant(t, e), seedTenant(t, e)
	defA, defB := seedRecords(t, e, a, 5), seedRecords(t, e, b, 40)
	pagePool, countPool, bouncer := countPools(t, e)
	t.Logf("through PgBouncer: %v", bouncer)
	ctx := context.Background()
	list := func(tenant, def uuid.UUID, limit int, hold time.Duration) *pipeline.ListPage {
		q := pipeline.ListQuery{TenantID: tenant, DefinitionID: def, Where: "true", SortColumn: "created_at", Desc: true,
			Limit: limit + 1, BudgetCount: true, CountHold: hold}
		q.CountIn = func(ctx, actx context.Context, fn func(pgx.Tx) error) error {
			return tenancy.InTenantTx(ctx, countPool, tenant, fn, tenancy.AcquireContext(actx))
		}
		var page *pipeline.ListPage
		if err := tenancy.InTenantTx(ctx, pagePool, tenant, func(tx pgx.Tx) error {
			var err error
			page, err = pipeline.List(ctx, tx, q)
			return err
		}); err != nil {
			t.Fatalf("list: %v", err)
		}
		return page
	}
	closed := int64(0)
	for i := range 20 {
		before := countPool.Stat().NewConnsCount()
		// A: 5 rows, a short first page; its count returns at once and then
		// stays in flight for 60 ms, so the page's cancel lands after it.
		if p := list(a.id, defA, 10, 60*time.Millisecond); p.TotalState != pipeline.TotalExact || p.Total != 5 || p.CountRan {
			t.Fatalf("iteration %d: A total %d %q, counted %v; want exact 5 from the page", i, p.Total, p.TotalState, p.CountRan)
		}
		// B: 40 rows, 10 a page, so its count runs, on the pool A just used.
		if p := list(b.id, defB, 10, 0); p.TotalState != pipeline.TotalExact || p.Total != 40 {
			t.Fatalf("iteration %d: B total %d %q; want exact 40 (a late cancel reached B's count)", i, p.Total, p.TotalState)
		}
		closed += countPool.Stat().NewConnsCount() - before
	}
	// Each A leg whose cancel was sent closed its connection, so B's list
	// dialled a new one: about one new connection an iteration.
	if closed < 10 {
		t.Errorf("%d new count connections over 20 iterations, want about 20 (late-cancelled legs are closed)", closed)
	}
}
