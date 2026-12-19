//go:build integration && perf

// P22-00 (TICK-1604, ADR-022 D2, ADR-021 D7, RFC-047 S-TA-1): what the tenant
// fence costs on create-ticket p95, through the real HTTP handler
// (POST /api/v1/records/ticket). Pass: arm B (fence) p95 at most 5% above
// arm A (no fence).
//
// No production file changes. Arm B reaches the fence by search_path: its
// pools connect with search_path = fence, pg_catalog, public, and the harness
// creates fence.set_config(text, text, boolean), which calls
// pg_catalog.set_config and then, for app.tenant_id, public.tenant_fence. So
// every tenant transaction on arm B (both begin forms in internal/tenancy:
// the simple-protocol beginSQL and the first-batch firstTenantSQL, and the
// allocator's) runs the fence in the statement that sets the tenant, in the
// same round trip, as the real design would. The wrapper's own plpgsql call
// is extra cost arm B pays that the real design need not: the measured delta
// over-states the fence, never under-states it.
//
// Run with bench/fence/run.sh. Env: NAVA_FENCE_TENANTS (1000),
// NAVA_FENCE_RECORDS per tenant (1000), NAVA_FENCE_CLIENTS (32),
// NAVA_FENCE_RUNS per arm (5), NAVA_FENCE_SECONDS per run (60),
// NAVA_FENCE_WARMUP seconds per arm (30), NAVA_FENCE_OUT (report path).
// NAVA_FENCE_SECONDS=0 runs the functional checks and the plan only (no
// timing): the tiny-data proof that needs no CPU slot.

package server_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// fenceSetupSQL is the fence as ADR-021 D7 / ADR-022 D2 pin it, plus the
// arm-B wrapper. The state CHECK is widened to ADR-022's states so the
// functional check can close a tenant.
func fenceSetupSQL() []string {
	return []string{
		`ALTER TABLE tenants DROP CONSTRAINT tenants_state_check`,
		`ALTER TABLE tenants ADD CONSTRAINT tenants_state_check
	   CHECK (state IN ('provisioning', 'active', 'closing', 'deleting', 'deleted'))`,
		// The owner reads tenants under FORCE RLS only through its own policy;
		// no fenced role's read of tenants is widened.
		`CREATE POLICY tenants_fence_owner ON tenants FOR SELECT TO nava_migrator USING (true)`,
		`SET ROLE nava_migrator`,
		`CREATE FUNCTION public.tenant_fence(tenant uuid) RETURNS void
	   LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
	 DECLARE s text;
	 BEGIN
	   PERFORM pg_advisory_xact_lock_shared(hashtextextended('tenant_fence:' || tenant::text, 0));
	   SELECT t.state INTO s FROM public.tenants t WHERE t.id = tenant;
	   -- No row is not fenced: onboarding inserts its tenant inside its own
	   -- InTenantTx(newTenantID).
	   IF s IN ('closing', 'deleting', 'deleted') THEN
	     RAISE EXCEPTION 'tenant_fence: tenant is %', s USING ERRCODE = '42501';
	   END IF;
	 END $$`,
		`GRANT EXECUTE ON FUNCTION public.tenant_fence(uuid) TO nava_app`,
		`RESET ROLE`,
		`CREATE SCHEMA fence`,
		`CREATE FUNCTION fence.set_config(name text, value text, is_local boolean) RETURNS text
	   LANGUAGE plpgsql AS $$
	 DECLARE r text;
	 BEGIN
	   r := pg_catalog.set_config(name, value, is_local);
	   IF name = 'app.tenant_id' AND value <> '' THEN
	     PERFORM public.tenant_fence(value::uuid);
	   END IF;
	   RETURN r;
	 END $$`,
		`GRANT USAGE ON SCHEMA fence TO nava_app`,
		`GRANT EXECUTE ON FUNCTION fence.set_config(text, text, boolean) TO nava_app`,
	}
}

const fenceSearchPath = "fence, pg_catalog, public"

type fenceArm struct {
	name string
	h    http.Handler
	pool *pgxpool.Pool
}

type fenceRun struct {
	arm      string
	n        int
	lat      []time.Duration
	errs     map[string]int
	locksMax int
	locksAvg float64
}

func fenceEnvInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v >= 0 {
		return v
	}
	return def
}

func TestFenceOverheadCreate(t *testing.T) {
	nTenants := fenceEnvInt("NAVA_FENCE_TENANTS", 1000)
	nRecords := fenceEnvInt("NAVA_FENCE_RECORDS", 1000)
	clients := fenceEnvInt("NAVA_FENCE_CLIENTS", 32)
	runs := fenceEnvInt("NAVA_FENCE_RUNS", 5)
	secs := fenceEnvInt("NAVA_FENCE_SECONDS", 60)
	warm := fenceEnvInt("NAVA_FENCE_WARMUP", 30)
	out := os.Getenv("NAVA_FENCE_OUT")
	if out == "" {
		out = "bin/fence-raw.md"
	}
	ctx := t.Context()
	var rep strings.Builder
	logf := func(format string, a ...any) {
		s := fmt.Sprintf(format, a...)
		t.Log(s)
		rep.WriteString(s + "\n")
	}
	defer func() {
		if err := os.WriteFile(out, []byte(rep.String()), 0o644); err != nil {
			t.Error(err)
		}
	}()

	super, base := etCluster(t)
	for _, q := range fenceSetupSQL() {
		if _, err := super.Exec(ctx, q); err != nil {
			t.Fatalf("fence setup %s: %v", firstLine(q), err)
		}
	}
	var pgv string
	if err := super.QueryRow(ctx, "SELECT version()").Scan(&pgv); err != nil {
		t.Fatal(err)
	}
	logf("## P22-00 fence overhead (TICK-1604)\n\n%s; %d tenants x %d records; %d clients; %d runs x %d s per arm, %d s warm-up per arm",
		pgv, nTenants, nRecords, clients, runs, secs, warm)

	// The two arms: the same handler options over their own pools. The
	// tenant transaction holds an app connection while the allocator takes
	// the number on its own pool (etAllocPool), so app gets clients+2.
	tokens := etTokens{}
	mkArm := func(name, searchPath string) fenceArm {
		pc := base.Config().Copy()
		pc.MaxConns = int32(clients + 2)
		if searchPath != "" {
			pc.ConnConfig.RuntimeParams["search_path"] = searchPath
		}
		pool, err := pgxpool.NewWithConfig(ctx, pc)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		ac := pc.Copy()
		ac.MaxConns = 4
		if err := tenancy.AllocPoolConfig(ac); err != nil {
			t.Fatal(err)
		}
		alloc, err := pgxpool.NewWithConfig(ctx, ac)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(alloc.Close)
		e := newPerfEnvOn(t, tokens, pool, alloc)
		return fenceArm{name: name, h: e.h, pool: pool}
	}
	armA := mkArm("A no fence", "")
	armB := mkArm("B fence", fenceSearchPath)

	// Seed: nTenants tenants, each with its ticket type and ACL through the
	// API, then nRecords records each in P3-01's shape (perfSeedSQLWith).
	e := newPerfEnvOn(t, tokens, armA.pool, nil)
	e.super = super
	e.exec(t, `CREATE TABLE perf_tenant (tn int PRIMARY KEY, tenant_id uuid NOT NULL, nrec int NOT NULL, nusers int NOT NULL,
		agents uuid NOT NULL, admins uuid NOT NULL)`)
	start := time.Now()
	for i := range nTenants {
		tn := etSeedTenant(t, super, "f"+strconv.Itoa(i))
		admin := "admin-f" + strconv.Itoa(i)
		tokens[admin] = tn.admin
		agents := uuid.NewMD5(uuid.NameSpaceOID, []byte(fmt.Sprintf("agents/%d", i)))
		e.exec(t, "INSERT INTO groups (tenant_id, id, keycloak_group_id, path) VALUES ($1, $2, $3, $4)",
			tn.id, agents, fmt.Sprintf("perf-agents-%d", i), "/t/"+tn.id.String()+"/agents")
		e.exec(t, "INSERT INTO perf_tenant VALUES ($1, $2, $3, $4, $5, $6)", i, tn.id, nRecords, perfSmallUsers, agents, tn.adminGroup)
		e.defineType(t, tn.id, admin, agents, tn.adminGroup)
	}
	for _, q := range perfSeedSQLWith("") {
		if _, err := super.Exec(ctx, q); err != nil {
			t.Fatalf("seed %s: %v", firstLine(q), err)
		}
	}
	e.exec(t, "VACUUM (ANALYZE) tenants")
	var nrec int64
	if err := super.QueryRow(ctx, "SELECT count(*) FROM records").Scan(&nrec); err != nil {
		t.Fatal(err)
	}
	logf("seeded %d tenants, %d records in %s", nTenants, nrec, time.Since(start).Round(time.Second))

	// One agent per tenant (as actors() does for the small tenants).
	var agents []string
	rows, err := super.Query(ctx, `SELECT tn, tenant_id, agents, md5('u' || tn || '/' || (tn % 20))::uuid,
		md5('g' || tn || '/' || (tn % 20) % 50)::uuid, md5('g' || tn || '/' || (tn % 20 + 17) % 50)::uuid,
		md5('g' || tn || '/' || (tn % 20 + 34) % 50)::uuid FROM perf_tenant ORDER BY tn`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tn int
		var tenant, ag, pid, g0, g1, g2 uuid.UUID
		if err := rows.Scan(&tn, &tenant, &ag, &pid, &g0, &g1, &g2); err != nil {
			t.Fatal(err)
		}
		tok := "agent-f" + strconv.Itoa(tn)
		tokens[tok] = identity.Principal{TenantID: tenant, PrincipalID: pid, Groups: []uuid.UUID{ag, g0, g1, g2}}
		e.agentGroups[tok] = []uuid.UUID{g0, g1, g2}
		agents = append(agents, tok)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	e.tokens = tokens
	reqs := e.createReqs(t, agents)

	fenceFunctional(t, super, armA, armB, reqs[0], tokens[agents[0]].TenantID, logf)
	fencePlan(t, super, tokens[agents[len(agents)/2]].TenantID, logf)
	if secs == 0 {
		logf("\nNAVA_FENCE_SECONDS=0: functional checks and plan only, no timing")
		return
	}

	// Timing: warm each arm, then A B A B ... so drift falls on both.
	mon, err := pgx.ConnectConfig(ctx, super.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer mon.Close(context.Background())
	for _, a := range []fenceArm{armA, armB} {
		r := fenceLoad(t, a, reqs, clients, time.Duration(warm)*time.Second, nil)
		logf("warm-up %s: %d creates, errors %v", a.name, len(r.lat), r.errs)
	}
	var res []fenceRun
	for i := 1; i <= runs; i++ {
		for _, a := range []fenceArm{armA, armB} {
			r := fenceLoad(t, a, reqs, clients, time.Duration(secs)*time.Second, mon)
			r.n = i
			res = append(res, r)
		}
	}
	fenceReport(res, logf)
}

// newPerfEnvOn is newPerfEnv's handler over the given pools, with no tracer
// (alloc nil: an allocator pool of its own, for seeding).
func newPerfEnvOn(t *testing.T, tokens etTokens, pool, alloc *pgxpool.Pool) *perfEnv {
	t.Helper()
	if alloc == nil {
		alloc = etAllocPool(t, pool)
	}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	kr, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: bytes.Repeat([]byte("s"), 32)})
	if err != nil {
		t.Fatal(err)
	}
	opts := []server.Option{server.WithLimiter(perfAllow{}), server.WithPool(pool), server.WithAllocatorPool(alloc),
		server.WithAuditReader(etAuditReader(t, pool)), server.WithCursors(kr)}
	log := slog.New(slog.NewTextHandler(testLogWriter{t, nil}, &slog.HandlerOptions{Level: slog.LevelError}))
	h, err := newTestHandler(log, tel, tokens, stubPaths{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return &perfEnv{h: h, pool: pool, tokens: tokens, tel: tel, agentGroups: map[string][]uuid.UUID{}, pairBase: map[string]bool{}, log: log, opts: opts}
}

// fenceLoad runs clients closed-loop creates for d over reqs, round robin
// (so over every tenant), and samples the advisory locks every second when
// mon is set.
func fenceLoad(t *testing.T, a fenceArm, reqs []perfReq, clients int, d time.Duration, mon *pgx.Conn) fenceRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()
	var next atomic.Int64
	var mu sync.Mutex
	r := fenceRun{arm: a.name, errs: map[string]int{}}
	var wg sync.WaitGroup
	for range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var lat []time.Duration
			errs := map[string]int{}
			for ctx.Err() == nil {
				q := reqs[int(next.Add(1)-1)%len(reqs)]
				t0 := time.Now()
				rec := serveOn(context.WithoutCancel(ctx), a.h, http.MethodPost, q.path, q.token, uuid.NewString(), q.body)
				el := time.Since(t0)
				if rec.Code == http.StatusCreated {
					if ctx.Err() == nil {
						lat = append(lat, el)
					}
				} else {
					errs[strconv.Itoa(rec.Code)+" "+firstLine(rec.Body.String())]++
				}
			}
			mu.Lock()
			r.lat = append(r.lat, lat...)
			for k, v := range errs {
				r.errs[k] += v
			}
			mu.Unlock()
		}()
	}
	if mon != nil {
		tick := time.NewTicker(time.Second)
		var sum, n int
	loop:
		for {
			select {
			case <-ctx.Done():
				break loop
			case <-tick.C:
				var c int
				if err := mon.QueryRow(context.WithoutCancel(ctx), "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory'").Scan(&c); err == nil {
					sum += c
					n++
					r.locksMax = max(r.locksMax, c)
				}
			}
		}
		tick.Stop()
		if n > 0 {
			r.locksAvg = float64(sum) / float64(n)
		}
	}
	wg.Wait()
	return r
}

// fenceFunctional proves arm B runs the fence on the create path and arm A
// does not, and that the lock is the pinned key, on both begin forms.
func fenceFunctional(t *testing.T, super *pgx.Conn, armA, armB fenceArm, q perfReq, tenant uuid.UUID, logf func(string, ...any)) {
	t.Helper()
	ctx := t.Context()
	post := func(a fenceArm) (int, string) {
		rec := serveOn(ctx, a.h, http.MethodPost, q.path, q.token, uuid.NewString(), q.body)
		return rec.Code, firstLine(rec.Body.String())
	}
	setState := func(s string) {
		execTenant(t, super, platformtest.Update, tenant, "UPDATE tenants SET state = $2 WHERE id = $1", tenant, s)
	}
	logf("\n### Functional checks (tenant %s)", tenant)
	for _, a := range []fenceArm{armA, armB} {
		if c, b := post(a); c != http.StatusCreated {
			t.Fatalf("%s, active tenant: create = %d %s", a.name, c, b)
		}
	}
	logf("- active tenant: create 201 on both arms")
	for _, s := range []string{"closing", "deleting", "deleted"} {
		setState(s)
		cA, bA := post(armA)
		cB, bB := post(armB)
		if cA != http.StatusCreated {
			t.Fatalf("arm A, %s tenant: create = %d %s (arm A must not fence)", s, cA, bA)
		}
		if cB == http.StatusCreated {
			t.Fatalf("arm B, %s tenant: create = 201, the fence did not run", s)
		}
		logf("- %s tenant: arm A 201, arm B %d %s", s, cB, bB)
	}
	setState("active")

	// The pinned key, read back from pg_locks on arm B's own connection, for
	// the first-batch form (extended protocol, bind parameter) and the
	// simple-protocol beginSQL form (literal).
	key := func(c *pgx.Conn) (int64, error) {
		var k int64
		err := c.QueryRow(ctx, "SELECT hashtextextended('tenant_fence:' || $1::text, 0)", tenant.String()).Scan(&k)
		return k, err
	}
	conn, err := armB.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	want, err := key(conn.Conn())
	if err != nil {
		t.Fatal(err)
	}
	const lockQ = `SELECT ((classid::int8 << 32) | objid::int8), objsubid, mode, granted FROM pg_locks
		WHERE locktype = 'advisory' AND pid = pg_backend_pid()`
	for _, form := range []string{"first batch", "simple protocol"} {
		c := conn.Conn()
		if form == "first batch" {
			b := &pgx.Batch{}
			b.Queue("BEGIN")
			b.Queue("SELECT set_config('app.tenant_id', $1, true)", tenant.String())
			if err := c.SendBatch(ctx, b).Close(); err != nil {
				t.Fatalf("%s: %v", form, err)
			}
		} else if _, err := c.Exec(ctx, "BEGIN; SELECT set_config('app.tenant_id', '"+tenant.String()+"', true)", pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		var got int64
		var sub int
		var mode string
		var granted bool
		err := c.QueryRow(ctx, lockQ).Scan(&got, &sub, &mode, &granted)
		if _, rerr := c.Exec(ctx, "ROLLBACK"); rerr != nil {
			t.Fatal(rerr)
		}
		if err != nil {
			t.Fatalf("%s: no advisory lock held: %v", form, err)
		}
		if got != want || sub != 1 || mode != "ShareLock" || !granted {
			t.Fatalf("%s: lock (%d, objsubid %d, %s, granted %v), want (%d, 1, ShareLock, true)", form, got, sub, mode, granted, want)
		}
		logf("- %s: advisory key %d (hashtextextended pinned key), objsubid 1, ShareLock, granted", form, got)
	}
	// Arm A takes no lock.
	ca, err := armA.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer ca.Release()
	b := &pgx.Batch{}
	b.Queue("BEGIN")
	b.Queue("SELECT set_config('app.tenant_id', $1, true)", tenant.String())
	if err := ca.Conn().SendBatch(ctx, b).Close(); err != nil {
		t.Fatal(err)
	}
	var n int
	err = ca.Conn().QueryRow(ctx, "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND pid = pg_backend_pid()").Scan(&n)
	if _, rerr := ca.Conn().Exec(ctx, "ROLLBACK"); rerr != nil {
		t.Fatal(rerr)
	}
	if err != nil || n != 0 {
		t.Fatalf("arm A holds %d advisory locks (%v)", n, err)
	}
	logf("- arm A: no advisory lock")
}

// fencePlan reads the plan of the fence's one query as its owner sees it
// (owner policy, FORCE RLS), and the whole call's time.
func fencePlan(t *testing.T, super *pgx.Conn, tenant uuid.UUID, logf func(string, ...any)) {
	t.Helper()
	ctx := t.Context()
	logf("\n### Plan of the fence (tenant %s)\n```", tenant)
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, q := range []string{
		"SET LOCAL ROLE nava_migrator",
		"SET LOCAL search_path = pg_catalog, public",
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		"EXPLAIN (ANALYZE, BUFFERS) SELECT t.state FROM public.tenants t WHERE t.id = '" + tenant.String() + "'",
		"EXPLAIN (ANALYZE, BUFFERS) SELECT pg_advisory_xact_lock_shared(hashtextextended('tenant_fence:' || '" + tenant.String() + "', 0))",
		"EXPLAIN (ANALYZE, BUFFERS) SELECT public.tenant_fence('" + tenant.String() + "')",
	} {
		logf("%s", q)
		rows, err := tx.Query(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				t.Fatal(err)
			}
			logf("  %s", l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	logf("```")
}

func fenceReport(res []fenceRun, logf func(string, ...any)) {
	logf("\n### Per run\n\n| run | arm | creates | p50 ms | p95 ms | p99 ms | errors | advisory locks avg / max |\n|---|---|---|---|---|---|---|---|")
	all := map[string][]time.Duration{}
	p95 := map[string][]float64{}
	for _, r := range res {
		flag := ""
		if len(r.errs) > 0 {
			flag = " FLAGGED"
		}
		logf("| %d | %s | %d | %.2f | %.2f | %.2f | %v%s | %.1f / %d |", r.n, r.arm, len(r.lat), pct(r.lat, .5), pct(r.lat, .95), pct(r.lat, .99), r.errs, flag, r.locksAvg, r.locksMax)
		all[r.arm] = append(all[r.arm], r.lat...)
		p95[r.arm] = append(p95[r.arm], pct(r.lat, .95))
	}
	logf("\n### Per arm (all runs pooled)\n\n| arm | creates | p50 ms | p95 ms | p99 ms | run p95 min..max |\n|---|---|---|---|---|---|")
	arms := []string{}
	for _, r := range res {
		if !slices.Contains(arms, r.arm) {
			arms = append(arms, r.arm)
		}
	}
	for _, a := range arms {
		logf("| %s | %d | %.2f | %.2f | %.2f | %.2f..%.2f |", a, len(all[a]), pct(all[a], .5), pct(all[a], .95), pct(all[a], .99), slices.Min(p95[a]), slices.Max(p95[a]))
	}
	if len(arms) != 2 {
		return
	}
	a, b := arms[0], arms[1]
	var deltas []float64
	for i := range p95[a] {
		if i < len(p95[b]) && p95[a][i] > 0 {
			deltas = append(deltas, (p95[b][i]/p95[a][i]-1)*100)
		}
	}
	pooled := (pct(all[b], .95)/pct(all[a], .95) - 1) * 100
	verdict := "PASS"
	if pooled > 5 {
		verdict = "FAIL"
	}
	logf("\np95 delta B vs A: pooled %+.1f%%; per pair (run i) %s; spread %+.1f%%..%+.1f%%",
		pooled, fmtPcts(deltas), slices.Min(deltas), slices.Max(deltas))
	logf("\n**%s** (pass: pooled p95 delta <= 5%%)", verdict)
}

func fmtPcts(v []float64) string {
	s := make([]string, len(v))
	for i, x := range v {
		s[i] = fmt.Sprintf("%+.1f%%", x)
	}
	return strings.Join(s, ", ")
}
