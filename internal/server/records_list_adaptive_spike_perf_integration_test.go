//go:build integration && perf

// TICK-1108 (R-006, ADR-006-A1-6): does option (a), the adaptive shape, bound
// the list page and the capped count with a row ACL? P7-07's 800k seed (400k
// records of one type in the large tenant), plus:
//
//   - assignment groups over the type, independent of updated_at:
//     g6 6%, g50 50%, g6b 6%, g6c 6%, the rest 32%;
//   - callers: open (the tenant admin, no narrowing ACL), a6 {g6}, a50 {g50},
//     m2 {g6, g6b} and m3 {g6, g6b, g6c}, each also in the agents group;
//   - num field pk, one side row per record:
//     50: the 8,000 oldest records by updated_at (2%, anti-correlated);
//     10: about 26k records in the 32% rest group (visible to no agent),
//     as TICK-1022's a50 page cell;
//     20: about 15k in the rest group plus about 500 of g6 (a6's count
//     stays below the cap);
//     2: about 2% of the others, independent;
//     3 / 4: every other record, half each (broad);
//   - num field pw: 2 on every g50 record, 1 on every other one (a broad
//     value wholly outside a50's ACL: the diagnostic worst case).
//
// For each cell the real handler renders the list once (WithListQuery hands
// over its ListQuery and filter term); the shapes are that query with only
// the data-filter term replaced (records_list_adaptive_shapes_perf_test.go):
//
//	page:  today (D7's EXISTS, planner's choice), walk (forced probe), side (forced side drive)
//	count: today, probe (forced per-record probe), side
//
// Every shape must return today's page ids in order and today's capped count,
// or the test fails. The chooser, fixed before the run: estimate the side rows
// of the value from the planner (EXPLAIN of the side-table read); at most
// NAVA_SPIKE_T (20,000) uses side + side, more uses walk + probe. The count
// runs only when the page is full (store.List's first-page shortcut), under
// store.CountBudget in a savepoint, as the handler runs it.
//
// Per cell and visibility-map state ("none": ANALYZE, no VACUUM; "vacuum"):
// EXPLAIN (ANALYZE, BUFFERS) of every statement, the median client time of
// NAVA_SPIKE_REPS (5) runs, and the request p50/p95 of the today and
// adaptive arms at NAVA_PERF_CLIENTS (8) clients for NAVA_PERF_LIST_SECONDS
// (20) each. Statements run as nava_app in tenancy.InTenantTx, so RLS holds.
//
//	sh scratch/tick-1108-adaptive-shape/run.sh
//
// Env: NAVA_SPIKE_STATES (none,vacuum), NAVA_SPIKE_CELLS (a regular
// expression over cell names; empty runs all), NAVA_SPIKE_T, NAVA_SPIKE_REPS,
// NAVA_PERF_CLIENTS, NAVA_PERF_LIST_SECONDS, NAVA_PERF_OUT.

package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const asSchemaExtra = `"pk": {"type": "number"}, "pw": {"type": "number"},
    `

// asStmt is one statement and its arguments.
type asStmt struct {
	sql  string
	args []any
}

// asCell is one caller and filter.
type asCell struct{ name, token, query, fixture string }

// asShapes are a cell's statements.
type asShapes struct {
	pages, counts map[string]asStmt // today, walk|probe, side
	estimate      asStmt
	trueS         float64 // the value's side rows, counted as the superuser
	limit         int     // the page's fetch size, limit+1
}

var (
	asPlanning  = regexp.MustCompile(`Planning Time: ([0-9.]+) ms`)
	asExecution = regexp.MustCompile(`Execution Time: ([0-9.]+) ms`)
)

func asServerMS(plan string) float64 {
	var p, x float64
	if m := asPlanning.FindStringSubmatch(plan); m != nil {
		p, _ = strconv.ParseFloat(m[1], 64)
	}
	if m := asExecution.FindStringSubmatch(plan); m != nil {
		x, _ = strconv.ParseFloat(m[1], 64)
	}
	return p + x
}

func asScalar(t *testing.T, c *pgx.Conn, sql string, args ...any) string {
	t.Helper()
	var s *string
	if err := c.QueryRow(t.Context(), "SELECT ("+sql+")::text", args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", firstLine(sql), err)
	}
	if s == nil {
		return "NULL"
	}
	return *s
}

// asPage runs a page statement and returns the record ids in order.
func asPage(ctx context.Context, tx pgx.Tx, s asStmt) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, s.sql, s.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		vs, err := rows.Values()
		if err != nil {
			return nil, err
		}
		b, ok := vs[1].([16]byte)
		if !ok {
			return nil, fmt.Errorf("page column 2 is %T", vs[1])
		}
		ids = append(ids, uuid.UUID(b))
	}
	return ids, rows.Err()
}

// asCount runs a count statement, under the budget when budget is set, as
// store.countInto does. timedOut reports a 57014 under the budget.
func asCount(ctx context.Context, tx pgx.Tx, s asStmt, budget bool) (n int64, timedOut bool, err error) {
	if !budget {
		err = tx.QueryRow(ctx, s.sql, s.args...).Scan(&n)
		return n, false, err
	}
	if _, err := tx.Exec(ctx, "SAVEPOINT list_count; SET LOCAL statement_timeout = '"+
		strconv.FormatInt(store.CountBudget.Milliseconds(), 10)+"'"); err != nil {
		return 0, false, err
	}
	cerr := tx.QueryRow(ctx, s.sql, s.args...).Scan(&n)
	if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT list_count"); err != nil {
		return 0, false, err
	}
	var pe *pgconn.PgError
	if errors.As(cerr, &pe) && pe.Code == "57014" {
		return 0, true, nil
	}
	return n, false, cerr
}

// asEstimate is the planner's row estimate of the side-table read.
func asEstimate(ctx context.Context, tx pgx.Tx, s asStmt) (float64, error) {
	var raw []byte
	if err := tx.QueryRow(ctx, s.sql, s.args...).Scan(&raw); err != nil {
		return 0, err
	}
	var plan []struct {
		Plan struct {
			Rows float64 `json:"Plan Rows"`
		} `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		return 0, fmt.Errorf("estimate: %w", err)
	}
	if len(plan) == 0 {
		return 0, fmt.Errorf("estimate: empty plan %s", raw)
	}
	return plan[0].Plan.Rows, nil
}

func asExplain(ctx context.Context, tx pgx.Tx, s asStmt) (string, error) {
	rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, SETTINGS) "+s.sql, s.args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return "", err
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, "\n"), rows.Err()
}

// asChoice is the pre-stated chooser: side + side at or below threshold side
// rows, walk + probe above it.
func asChoice(est float64, threshold int) (page, count string) {
	if est <= float64(threshold) {
		return "side", "side"
	}
	return "walk", "probe"
}

// asRequest is one list request's database work: [estimate,] page, and the
// budgeted count when the page is full. mode is "today", "adaptive" (the
// pre-stated chooser on the planner's estimate) or "true-s" (the same rule on
// the true side-row count, given as trueS: an oracle for the estimate, not a
// shape that could ship as is). It returns whether the count ran and timed out.
func asRequest(ctx context.Context, pool *pgxpool.Pool, tenant uuid.UUID, sh *asShapes, mode string, threshold int, trueS float64) (counted, timedOut bool, err error) {
	err = tenancy.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		page, count := "today", "today"
		switch mode {
		case "adaptive":
			est, err := asEstimate(ctx, tx, sh.estimate)
			if err != nil {
				return err
			}
			page, count = asChoice(est, threshold)
		case "true-s":
			page, count = asChoice(trueS, threshold)
		}
		ids, err := asPage(ctx, tx, sh.pages[page])
		if err != nil {
			return fmt.Errorf("page %s: %w", page, err)
		}
		if len(ids) < sh.limit {
			return nil
		}
		counted = true
		_, timedOut, err = asCount(ctx, tx, sh.counts[count], true)
		return err
	})
	return counted, timedOut, err
}

func TestAdaptiveShapeSpike(t *testing.T) {
	clients := perfEnvInt("NAVA_PERF_CLIENTS", 8)
	threshold := perfEnvInt("NAVA_SPIKE_T", 20000)
	reps := perfEnvInt("NAVA_SPIKE_REPS", 5)
	d := time.Duration(perfEnvInt("NAVA_PERF_LIST_SECONDS", 20)) * time.Second
	states := strings.Split(os.Getenv("NAVA_SPIKE_STATES"), ",")
	if os.Getenv("NAVA_SPIKE_STATES") == "" {
		states = []string{"none", "vacuum"}
	}
	only, err := regexp.Compile(os.Getenv("NAVA_SPIKE_CELLS"))
	if err != nil {
		t.Fatalf("NAVA_SPIKE_CELLS: %v", err)
	}
	out := os.Getenv("NAVA_PERF_OUT")
	if out == "" {
		out = filepath.Join("..", "..", "bin", "tick-1108-adaptive-shape.md")
	}
	var buf strings.Builder
	w := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		buf.WriteString(line + "\n")
		t.Log(line)
		_ = os.MkdirAll(filepath.Dir(out), 0o750)
		_ = os.WriteFile(out, []byte(buf.String()), 0o600)
	}
	ctx := t.Context()
	e := newPerfEnv(t, clients)
	e.schemaExtra = asSchemaExtra
	w("# TICK-1108 adaptive shape spike, raw (%s)", time.Now().UTC().Format(time.RFC3339))
	w("")
	t0 := time.Now()
	e.seed(t)
	w("- seed: 800k records in %s", time.Since(t0).Round(time.Second))
	w("- %s", asScalar(t, e.super, "SELECT version()"))
	w("- settings: %s", asScalar(t, e.super, `SELECT string_agg(name || '=' || setting || coalesce(unit, ''), ', ' ORDER BY name) FROM pg_settings
		WHERE name IN ('shared_buffers','effective_cache_size','work_mem','random_page_cost','max_parallel_workers_per_gather','jit','default_statistics_target')`))
	w("- nava_app: %s", asScalar(t, e.super, `SELECT coalesce((SELECT array_to_string(setconfig, ',') FROM pg_db_role_setting s JOIN pg_roles r ON r.oid = s.setrole WHERE r.rolname = 'nava_app'), 'default')`))
	w("- other containers at start: %v", foreignContainers(ctx))
	w("- chooser threshold T = %d side rows; count budget %s; %d clients, %s per arm, %d reps", threshold, store.CountBudget, clients, d, reps)

	large := e.large.id
	var def, agents uuid.UUID
	if err := e.super.QueryRow(ctx, `SELECT d.id, p.agents FROM entity_definitions d JOIN perf_tenant p ON p.tenant_id = d.tenant_id
		WHERE p.tn = 0 AND d.key = 'ticket'`).Scan(&def, &agents); err != nil {
		t.Fatal(err)
	}
	g := map[string]uuid.UUID{}
	for _, n := range []string{"g6", "g50", "g6b", "g6c", "rest"} {
		g[n] = uuid.New()
		e.exec(t, "INSERT INTO groups (tenant_id, id, keycloak_group_id, path) VALUES ($1, $2, $3, $4)", large, g[n], "as-"+n, "/t/"+large.String()+"/as-"+n)
	}
	callers := map[string][]uuid.UUID{
		"a6": {agents, g["g6"]}, "a50": {agents, g["g50"]},
		"m2": {agents, g["g6"], g["g6b"]}, "m3": {agents, g["g6"], g["g6b"], g["g6c"]},
	}
	for name, groups := range callers {
		e.tokens[name] = identity.Principal{TenantID: large, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser, Groups: groups}
	}

	t1 := time.Now()
	e.exec(t, "SET session_replication_role = replica")
	e.exec(t, `CREATE TEMP TABLE as_rec AS SELECT id, updated_at,
			(('x' || substr(md5(id::text || 'b'), 1, 7))::bit(28)::int) % 1000 AS b,
			(('x' || substr(md5(id::text || 'h'), 1, 7))::bit(28)::int) % 100 AS h,
			(('x' || substr(md5(id::text || 'u'), 1, 7))::bit(28)::int) % 1000 AS u,
			(('x' || substr(md5(id::text || 'k'), 1, 7))::bit(28)::int) AS k
		FROM records WHERE tenant_id = $1 AND entity_definition_id = $2`, large, def)
	e.exec(t, `UPDATE records r SET assignment_group_id = CASE WHEN a.b < 60 THEN $2::uuid WHEN a.b < 560 THEN $3::uuid
			WHEN a.b < 620 THEN $4::uuid WHEN a.b < 680 THEN $5::uuid ELSE $6::uuid END
		FROM as_rec a WHERE r.tenant_id = $1 AND r.id = a.id`, large, g["g6"], g["g50"], g["g6b"], g["g6c"], g["rest"])
	e.exec(t, `CREATE TEMP TABLE as_val AS
		WITH o AS (SELECT a.*, row_number() OVER (ORDER BY a.updated_at, a.id) AS age_rn FROM as_rec a)
		SELECT id, b, CASE
			WHEN age_rn <= 8000 THEN 50
			WHEN b >= 680 AND h < 21 THEN 10
			WHEN b >= 680 AND h BETWEEN 21 AND 32 THEN 20
			WHEN b < 60 AND k % 48 = 0 THEN 20
			WHEN u < 20 THEN 2
			WHEN k % 2 = 0 THEN 3 ELSE 4 END::float8 AS pk,
			CASE WHEN b >= 60 AND b < 560 THEN 2 ELSE 1 END::float8 AS pw
		FROM o`)
	fields := map[string]uuid.UUID{}
	for _, f := range []string{"pk", "pw"} {
		fields[f] = uuid.New()
		e.exec(t, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version)
			VALUES ($1, $2, $3, $4, 'num', 'ready', 100, 1)`, large, fields[f], def, f)
		e.exec(t, `INSERT INTO rfv_num (tenant_id, field_id, record_id, ord, value) SELECT $1, $2, id, 0, `+f+` FROM as_val ORDER BY id`, large, fields[f])
	}
	e.exec(t, "SET session_replication_role = origin")
	e.exec(t, "ALTER TABLE rfv_num SET (autovacuum_enabled = false)")
	e.exec(t, "VACUUM (ANALYZE) records, groups")
	w("- fixtures in %s: pk values %s", time.Since(t1).Round(time.Second),
		asScalar(t, e.super, `SELECT string_agg(pk || ':' || n, ' ' ORDER BY pk) FROM (SELECT pk, count(*) n FROM as_val GROUP BY pk) x`))
	w("- groups: %s", asScalar(t, e.super, `SELECT string_agg(k || ':' || n, ' ' ORDER BY k) FROM (SELECT CASE WHEN b < 60 THEN 'g6' WHEN b < 560 THEN 'g50'
		WHEN b < 620 THEN 'g6b' WHEN b < 680 THEN 'g6c' ELSE 'rest' END k, count(*) n FROM as_val GROUP BY 1) x`))
	w("- pk=20 on g6 (a6 visible): %s; pk=50 on g6 / g50: %s / %s",
		asScalar(t, e.super, `SELECT count(*) FROM as_val WHERE pk = 20 AND b < 60`),
		asScalar(t, e.super, `SELECT count(*) FROM as_val WHERE pk = 50 AND b < 60`),
		asScalar(t, e.super, `SELECT count(*) FROM as_val WHERE pk = 50 AND b >= 60 AND b < 560`))

	var cells []asCell
	add := func(token, q, fixture string) {
		name := token + " " + q
		if only.MatchString(name) {
			cells = append(cells, asCell{name, token, q, fixture})
		}
	}
	for _, tok := range []string{"admin-large", "a6", "a50", "m2", "m3"} {
		add(tok, "pk=2", "2% independent (band i)")
		add(tok, "pk=50", "2% anti-correlated with updated_at")
		add(tok, "pk=3", "about 49% independent (band ii)")
		if tok != "admin-large" {
			add(tok, "pk=10", "value only on records no agent sees")
		}
	}
	add("a6", "pk=20", "narrow ACL, count below the cap")
	add("a50", "pw=1", "diagnostic: broad value wholly outside the ACL")
	if len(cells) == 0 {
		t.Fatalf("NAVA_SPIKE_CELLS=%q selects no cell", only)
	}

	// The list's real query, once per cell, from the handler.
	var (
		capMu   sync.Mutex
		capLQ   pipeline.ListQuery
		capFilt string
	)
	hq := e.handlerWith(t, server.WithListQuery(func(lq pipeline.ListQuery, filt string) {
		capMu.Lock()
		capLQ, capFilt = lq, filt
		capMu.Unlock()
	}))
	shapes := map[string]*asShapes{}
	for _, c := range cells {
		path := "/api/v1/records/ticket?filter%5B" + strings.Replace(c.query, "=", "%5D=", 1)
		if rec := serveOn(ctx, hq, http.MethodGet, path, c.token, "", ""); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		capMu.Lock()
		lq, filt := capLQ, capFilt
		capMu.Unlock()
		tr, err := asRewrite(filt)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		walk, err := asWithTerm(lq, filt, tr.probe)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		side, err := asSideQuery(lq, filt, tr.side)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		sh := &asShapes{pages: map[string]asStmt{}, counts: map[string]asStmt{}, limit: lq.Limit}
		for name, q := range map[string]pipeline.ListQuery{"today": lq, "walk": walk, "side": side} {
			sql, args, err := pipeline.PageStatement(q)
			if err != nil {
				t.Fatalf("%s %s: %v", c.name, name, err)
			}
			sh.pages[name] = asStmt{sql, args}
			cname := map[string]string{"today": "today", "walk": "probe", "side": "side"}[name]
			sh.counts[cname] = asStmt{pipeline.CountStatement(q), append([]any{q.TenantID, q.DefinitionID}, q.Args...)}
		}
		full := append([]any{lq.TenantID, lq.DefinitionID}, lq.Args...)
		est := asStmt{sql: tr.estimate}
		for _, p := range tr.estimateArgPositions {
			est.args = append(est.args, full[p-1])
		}
		sh.estimate = est
		var n int64
		if err := e.super.QueryRow(ctx, "SELECT count(*) FROM ("+strings.TrimPrefix(est.sql, "EXPLAIN (FORMAT JSON) ")+") x", est.args...).Scan(&n); err != nil {
			t.Fatalf("%s: side rows: %v", c.name, err)
		}
		sh.trueS = float64(n)
		shapes[c.name] = sh
	}
	w("- branched pages: %s", func() string {
		var bs []string
		for _, c := range cells {
			if strings.Contains(shapes[c.name].pages["today"].sql, "UNION ALL") {
				bs = append(bs, c.name)
			}
		}
		return strings.Join(bs, ", ")
	}())

	var explains []string
	for _, st := range states {
		switch st {
		case "none":
			e.exec(t, "ANALYZE rfv_num")
		case "vacuum":
			e.exec(t, "VACUUM (ANALYZE) rfv_num")
		default:
			t.Fatalf("NAVA_SPIKE_STATES: unknown state %q", st)
		}
		e.exec(t, "CHECKPOINT")
		e.exec(t, `SELECT pg_prewarm(c.oid) FROM pg_class c WHERE c.relname LIKE 'rfv\_num%' AND c.relkind IN ('r', 'i')`)
		e.exec(t, `SELECT pg_prewarm(c.oid) FROM pg_class c WHERE (c.relname = 'records' OR c.relname LIKE 'records\_%') AND c.relkind IN ('r', 'i')`)
		w("")
		w("## State %s: %s", st, asScalar(t, e.super, `SELECT relname || ' ' || round(100.0 * relallvisible / nullif(relpages, 0)) || '% all-visible' FROM pg_class WHERE relname = 'rfv_num'`))
		w("")
		w("Single-client server time (planning + execution, EXPLAIN ANALYZE) / median client time of %d runs, ms. Matches = today's capped count.", reps)
		w("")
		w("| Cell | Fixture | Matches | S est / true | Page today | Page walk | Page side | Count today | Count probe | Count side | Choice est / true S | Oracle page + count | Adaptive 1c est / true S |")
		w("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
		type timing struct{ server, client float64 }
		for _, c := range cells {
			sh := shapes[c.name]
			pt, ct := map[string]timing{}, map[string]timing{}
			var (
				est      float64
				refIDs   []uuid.UUID
				refCount int64
				full     bool
			)
			measure := func(kind, shape string, s asStmt) timing {
				var tm timing
				var cl []time.Duration
				if err := tenancy.InTenantTx(ctx, e.pool, large, func(tx pgx.Tx) error {
					if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '30s'"); err != nil {
						return err
					}
					plan, err := asExplain(ctx, tx, s)
					if err != nil {
						return err
					}
					tm.server = asServerMS(plan)
					explains = append(explains, "### "+st+" / "+c.name+" / "+kind+" "+shape+"\n\n```sql\n"+strings.TrimSpace(s.sql)+"\n```\n\n```\n"+plan+"\n```")
					for i := 0; i < reps; i++ {
						t0 := time.Now()
						if kind == "page" {
							ids, err := asPage(ctx, tx, s)
							if err != nil {
								return err
							}
							if shape == "today" && i == 0 {
								refIDs, full = ids, len(ids) >= sh.limit
							} else if !slices.Equal(ids, refIDs) {
								return fmt.Errorf("page %s returns %d ids that differ from today's %d", shape, len(ids), len(refIDs))
							}
						} else {
							n, _, err := asCount(ctx, tx, s, false)
							if err != nil {
								return err
							}
							if shape == "today" && i == 0 {
								refCount = n
							} else if n != refCount {
								return fmt.Errorf("count %s = %d, today's %d", shape, n, refCount)
							}
						}
						cl = append(cl, time.Since(t0))
					}
					return nil
				}); err != nil {
					t.Fatalf("%s %s %s %s: %v", st, c.name, kind, shape, err)
				}
				tm.client = pct(cl, .5)
				return tm
			}
			for _, s := range []string{"today", "walk", "side"} {
				pt[s] = measure("page", s, sh.pages[s])
			}
			for _, s := range []string{"today", "probe", "side"} {
				ct[s] = measure("count", s, sh.counts[s])
			}
			if err := tenancy.InTenantTx(ctx, e.pool, large, func(tx pgx.Tx) error {
				var err error
				est, err = asEstimate(ctx, tx, sh.estimate)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			pc, cc := asChoice(est, threshold)
			tpc, tcc := asChoice(sh.trueS, threshold)
			oracle := min(pt["walk"].client, pt["side"].client, pt["today"].client)
			adapt, adaptTrue := pt[pc].client, pt[tpc].client
			if full {
				oracle += min(ct["today"].client, ct["probe"].client, ct["side"].client)
				adapt += ct[cc].client
				adaptTrue += ct[tcc].client
			}
			f := func(m map[string]timing, s string) string {
				return fmt.Sprintf("%.1f / %.1f", m[s].server, m[s].client)
			}
			countCol := func(s string) string {
				if !full {
					return "(" + f(ct, s) + ")"
				}
				return f(ct, s)
			}
			w("| %s | %s | %d | %.0f / %.0f | %s | %s | %s | %s | %s | %s | %s+%s / %s+%s | %.1f | %.1f / %.1f |", c.name, c.fixture, refCount, est, sh.trueS,
				f(pt, "today"), f(pt, "walk"), f(pt, "side"), countCol("today"), countCol("probe"), countCol("side"), pc, cc, tpc, tcc, oracle, adapt, adaptTrue)
		}
		w("")
		w("Counts in parentheses do not run in a request: the page is not full (first-page shortcut).")
		w("")
		w("### %d-client request latency, %s per arm (ms)", clients, d)
		w("")
		w("| Cell | today p50 / p95 (count timeouts) | adaptive p50 / p95 (count timeouts) | adaptive ≤ 150 | true-S p50 / p95 (count timeouts) | true-S ≤ 150 |")
		w("| --- | --- | --- | --- | --- | --- |")
		for _, c := range cells {
			sh := shapes[c.name]
			var cols []string
			p95 := map[string]float64{}
			for _, mode := range []string{"today", "adaptive", "true-s"} {
				var (
					mu       sync.Mutex
					lat      []time.Duration
					n, to    int
					wg       sync.WaitGroup
					deadline = time.Now().Add(d)
					firstErr error
				)
				for i := 0; i < clients; i++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						for time.Now().Before(deadline) {
							t0 := time.Now()
							counted, timedOut, err := asRequest(ctx, e.pool, large, sh, mode, threshold, sh.trueS)
							el := time.Since(t0)
							mu.Lock()
							if err != nil && firstErr == nil {
								firstErr = err
							}
							lat = append(lat, el)
							if counted {
								n++
							}
							if timedOut {
								to++
							}
							mu.Unlock()
							if err != nil {
								return
							}
						}
					}()
				}
				wg.Wait()
				if firstErr != nil {
					t.Fatalf("%s %s %s: %v", st, c.name, mode, firstErr)
				}
				cols = append(cols, fmt.Sprintf("%.1f / %.1f (%d of %d)", pct(lat, .5), pct(lat, .95), to, n))
				p95[mode] = pct(lat, .95)
			}
			verdict := func(p float64) string {
				if p > 150 {
					return fmt.Sprintf("**no, +%.1f**", p-150)
				}
				return "yes"
			}
			w("| %s | %s | %s | %s | %s | %s |", c.name, cols[0], cols[1], verdict(p95["adaptive"]), cols[2], verdict(p95["true-s"]))
		}
	}
	p := strings.TrimSuffix(out, ".md") + "-explain.md"
	if err := os.WriteFile(p, []byte("# TICK-1108 adaptive shape spike plans (as nava_app)\n\n"+strings.Join(explains, "\n\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s and %s", out, p)
}
