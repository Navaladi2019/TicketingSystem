//go:build ignore

// SP-1 (TICK-2005, RFC-066 section 10): runs "Waiting for my approval" and its
// count as the product would: pgx in QueryExecModeExec, one transaction per
// request with a transaction-local app.tenant_id, as nava_app, with the access
// predicate of authz.CompileRead for each of the three record types. Bench only.
//
//	runner -mode explain|bench|cost|final|least|ids|check [-variant asis] [-dsn ...]
package main

import (
	"context"
	"crypto/md5" //nolint:gosec // the seed's ids are md5, no secret
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

func id(s string) uuid.UUID { return uuid.UUID(md5.Sum([]byte(s))) } //nolint:gosec // see the import

type reader struct {
	name   string
	person int
	teams  int    // in teams 1 to teams; team 1 holds most requests
	reads  string // team: the tickets of the reader's teams and their own; own: only their own; all: every ticket
}

// The three readers of SP-1, and one that is harder than RFC-066 asks for: it
// approves for the big team but can read almost no ticket, so neither query
// can stop early.
var readers = []reader{
	{"1 team", 1, 1, "team"},
	{"5 teams", 2, 5, "team"},
	{"20 teams", 3, 20, "team"},
	{"1 team, reads almost nothing", 4, 1, "own"},
}

// Reported only (-extra): readers who see every ticket. The second has no
// email, so the same-person rule refuses them nearly everywhere and the query
// runs it on every request of the team.
var extra = []reader{
	{"1 team, reads everything", 5, 1, "all"},
	{"1 team, reads everything, no email", 107, 1, "all"},
}

type variant struct {
	twins, lateral, array, accessFirst, keysFirst bool
	// At most this many requests are examined, nearest deadline first; 0: all.
	examine int
	// Ask one person first (04_asked.sql): the team sees a request from
	// share_at on, the asked person at once.
	asked bool
	// Same rows, less work: the teams' keys are cut to the cap before the
	// UNION, and logins are compared by containment instead of a join.
	tuned bool
}

var variants = map[string]variant{
	"asis":          {},
	"twins":         {twins: true},
	"twins-lateral": {twins: true, lateral: true},
	// The access check runs before the same-person check; OFFSET 0 keeps
	// PostgreSQL from reordering them. Needs lateral for the deadline order.
	"access-first": {lateral: true, accessFirst: true},
	// The candidates' keys of all the reader's teams are sorted by deadline
	// first; then access, decision and same person are checked in that order
	// until the page is full. The shown rows' details are read last.
	"keys-first": {keysFirst: true},
	// The same, but at most N requests are examined. Each team gives its N
	// nearest deadlines. The answer says whether there may be more, and the
	// list gives the last examined key, where the next page starts.
	"capped-500":    {keysFirst: true, examine: 500},
	"capped-1000":   {keysFirst: true, examine: 1000},
	"capped-2000":   {keysFirst: true, examine: 2000},
	"capped-3000":   {keysFirst: true, examine: 3000},
	"capped-100000": {keysFirst: true, examine: 100000}, // for -mode ids: examines everything
	"tuned-500":     {keysFirst: true, examine: 500, asked: true, tuned: true},
	"tuned-100000":  {keysFirst: true, examine: 100000, asked: true, tuned: true}, // for -mode ids
	"asked-300":     {keysFirst: true, examine: 300, asked: true},
	"asked-500":     {keysFirst: true, examine: 500, asked: true},
	"asked-100000":  {keysFirst: true, examine: 100000, asked: true}, // for -mode ids
	"asked-asis":    {asked: true},                                   // for -mode ids: the rule written out plainly
	"array":         {twins: true, array: true},
	"array-lateral": {twins: true, array: true, lateral: true},
}

func access(r reader, tenant string, base int) (string, []any) {
	group := func(g int) uuid.UUID { return id(tenant + "/g/" + strconv.Itoa(g)) }
	var all, mine []uuid.UUID
	for g := 1; g <= 50; g++ {
		all = append(all, group(g))
	}
	mine = all[:r.teams]
	rules := []authz.Rule{{ID: "own", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true, Assignee: true, Shared: true}}}
	if r.reads == "all" {
		rules = append(rules, authz.Rule{ID: "all", Ops: []string{authz.OpRead}, Who: authz.Subject{Groups: all}})
	}
	if r.reads == "team" {
		rules = append(rules, authz.Rule{ID: "team", Ops: []string{authz.OpRead}, Who: authz.Subject{Groups: all}, Where: []authz.Cond{
			{Column: "assignment_group_id", Op: authz.CondIn, Caller: authz.CallerMyGroups}}})
	}
	p := identity.Principal{TenantID: id("t" + tenant), PrincipalID: id(tenant + "/p/" + strconv.Itoa(r.person)), Kind: identity.PrincipalKindUser, Groups: mine}
	var ors []string
	var args []any
	for d := 1; d <= 3; d++ { // one policy per record type, as published
		pol := &authz.Policy{Version: 1, EntityType: fmt.Sprintf("type%d", d), Document: authz.ConvertFormat1(rules)}
		sql, a := authz.CompileRead(pol, p, "r", base+len(args)+1)
		args = append(append(args, id(tenant+"/ed/"+strconv.Itoa(d))), a...)
		ors = append(ors, fmt.Sprintf("(r.entity_definition_id = $%d AND %s)", base+len(args)-len(a), sql))
	}
	return "(" + strings.Join(ors, " OR ") + ")", args
}

// samePerson is RFC-066 section 5's condition: may e, an excluded account, be
// the reader me? It fails closed on a missing email or unknown links.
const samePerson = `(e.id = me.id OR CASE e.kind
  WHEN 'integration' THEN e.mail <> '' AND (me.mail = '' OR e.mail = me.mail)
  WHEN 'external' THEN e.mail = '' OR me.mail = '' OR e.mail = me.mail
  ELSE e.mail = '' OR me.mail = '' OR e.mail = me.mail OR e.federated_links IS NULL OR me.federated_links IS NULL
    OR EXISTS (SELECT 1 FROM jsonb_array_elements(e.federated_links) a JOIN jsonb_array_elements(me.federated_links) b
               ON a ->> 'identityProvider' = b ->> 'identityProvider'
              AND (a ->> 'userId' = b ->> 'userId' OR COALESCE(a ->> 'userId', '') = '' OR COALESCE(b ->> 'userId', '') = '')) END)`

// sharedLogin is samePerson's comparison of logins; fastLogin is the same rule
// without a join (same_login_check.sql compares them case by case).
const sharedLogin = `EXISTS (SELECT 1 FROM jsonb_array_elements(e.federated_links) a JOIN jsonb_array_elements(me.federated_links) b
               ON a ->> 'identityProvider' = b ->> 'identityProvider'
              AND (a ->> 'userId' = b ->> 'userId' OR COALESCE(a ->> 'userId', '') = '' OR COALESCE(b ->> 'userId', '') = ''))`

const fastLogin = `EXISTS (SELECT 1 FROM jsonb_array_elements(e.federated_links) a
               WHERE me.federated_links @> jsonb_build_array(jsonb_build_object('identityProvider', a -> 'identityProvider', 'userId', a -> 'userId'))
                  OR a ->> 'identityProvider' = ANY (me.blank)
                  OR COALESCE(a ->> 'userId', '') = '' AND me.federated_links @> jsonb_build_array(jsonb_build_object('identityProvider', a -> 'identityProvider')))`

const person = `SELECT p.id, p.kind, lower(btrim(COALESCE(p.email, ''))) AS mail, p.federated_links FROM principals p WHERE p.tenant_id = $1`

// build returns the SQL of op ("list" or "count") and its arguments.
func build(op string, r reader, v variant, tenant string) (string, []any) {
	groups := make([]string, 0, r.teams)
	for g := 1; g <= r.teams; g++ {
		groups = append(groups, id(tenant+"/g/"+strconv.Itoa(g)).String())
	}
	args := []any{id("t" + tenant), id(tenant + "/p/" + strconv.Itoa(r.person)), groups}
	pred, a := access(r, tenant, len(args))
	args = append(args, a...)

	with := "WITH me AS MATERIALIZED (" + person + " AND p.id = $2)"
	excluded := `NOT EXISTS (SELECT 1 FROM approval_excluded x JOIN LATERAL (` + person + ` AND p.id = x.principal_id) e ON true, me
      WHERE x.tenant_id = $1 AND x.request_id = q.id AND ` + samePerson + `)`
	if v.tuned {
		with = `WITH me AS MATERIALIZED (SELECT m.*, ARRAY(SELECT b ->> 'identityProvider' FROM jsonb_array_elements(m.federated_links) b
      WHERE COALESCE(b ->> 'userId', '') = '') AS blank FROM (` + person + ` AND p.id = $2) m)`
		if !strings.Contains(excluded, sharedLogin) {
			panic("samePerson no longer has sharedLogin's text")
		}
		excluded = strings.Replace(excluded, sharedLogin, fastLogin, 1)
	}
	if v.twins {
		with += `, twin AS MATERIALIZED (SELECT e.id FROM (` + person + `) e, me WHERE ` + samePerson + `)`
		excluded = `NOT EXISTS (SELECT 1 FROM approval_excluded x WHERE x.tenant_id = $1 AND x.request_id = q.id AND x.principal_id IN (SELECT id FROM twin))`
	}
	if v.array {
		excluded = `NOT (q.excluded && ARRAY(SELECT id FROM twin))`
	}
	match := func(group string) string {
		visible := ""
		if v.asked {
			visible = ` AND (q.share_at <= now() OR EXISTS (SELECT 1 FROM approval_asked a WHERE a.tenant_id = $1 AND a.request_id = q.id
       AND a.stage = q.current_stage AND a.principal_id = $2 AND a.ended_at IS NULL AND a.expires_at > now()))`
		}
		return `
    FROM approval_request q JOIN records r ON r.tenant_id = q.tenant_id AND r.id = q.record_id
   WHERE q.tenant_id = $1 AND q.state = 'pending' AND q.current_group_id = ` + group + ` AND q.expires_at > now()` + visible + `
     AND NOT EXISTS (SELECT 1 FROM approval_decision d WHERE d.tenant_id = $1 AND d.request_id = q.id AND d.principal_id = $2)
     AND ` + excluded + `
     AND ` + pred
	}
	source := func(cols, tail string) string {
		if v.keysFirst {
			keys := `(
      SELECT q.id, q.record_id, q.expires_at FROM approval_request q
       WHERE q.tenant_id = $1 AND q.state = 'pending' AND q.current_group_id = ANY ($3::uuid[]) AND q.expires_at > now()
       ORDER BY q.expires_at, q.id OFFSET 0)`
			if v.examine > 0 {
				keys = "(SELECT * FROM cand ORDER BY expires_at, id OFFSET 0)"
			}
			return `SELECT q.id, q.expires_at FROM (
    SELECT q.id, q.expires_at FROM ` + keys + ` q
      JOIN records r ON r.tenant_id = $1 AND r.id = q.record_id
     WHERE ` + pred + ` ORDER BY q.expires_at, q.id OFFSET 0) q
   WHERE NOT EXISTS (SELECT 1 FROM approval_decision d WHERE d.tenant_id = $1 AND d.request_id = q.id AND d.principal_id = $2)
     AND ` + excluded + tail
		}
		if v.accessFirst {
			inner, order := "q.id", ""
			if op == "list" {
				inner, order = cols, " ORDER BY q.expires_at, q.id"
			}
			return "SELECT m.* FROM unnest($3::uuid[]) g(id), LATERAL (SELECT " + map[bool]string{true: "q.*", false: "1"}[op == "list"] + ` FROM (SELECT ` + inner + `
    FROM approval_request q JOIN records r ON r.tenant_id = q.tenant_id AND r.id = q.record_id
   WHERE q.tenant_id = $1 AND q.state = 'pending' AND q.current_group_id = g.id AND q.expires_at > now()
     AND ` + pred + order + ` OFFSET 0) q
   WHERE NOT EXISTS (SELECT 1 FROM approval_decision d WHERE d.tenant_id = $1 AND d.request_id = q.id AND d.principal_id = $2)
     AND ` + excluded + tail + ") m" + tail2(tail)
		}
		if v.lateral {
			return "SELECT m.* FROM unnest($3::uuid[]) g(id), LATERAL (SELECT " + cols + match("g.id") + tail + ") m" + tail2(tail)
		}
		return "SELECT " + cols + match("ANY ($3::uuid[])") + tail
	}
	if v.examine > 0 {
		n := strconv.Itoa(v.examine)
		cut := ""
		if v.tuned {
			cut = " ORDER BY q.expires_at, q.id LIMIT " + n
		}
		if v.asked { // the Solution Architect's text, TICK-2005
			with += `, cand AS MATERIALIZED (
  SELECT c.* FROM (
    (SELECT q.* FROM unnest($3::uuid[]) g(id), LATERAL (
       SELECT q.id, q.record_id, q.expires_at FROM approval_request q
        WHERE q.tenant_id = $1 AND q.state = 'pending' AND q.current_group_id = g.id
          AND q.expires_at > now() AND q.share_at <= now()
        ORDER BY q.expires_at, q.id LIMIT ` + n + `) q` + cut + `)
    UNION
    (SELECT q.id, q.record_id, q.expires_at FROM (
       SELECT a.request_id, a.stage FROM approval_asked a
        WHERE a.tenant_id = $1 AND a.principal_id = $2 AND a.ended_at IS NULL AND a.expires_at > now()
        ORDER BY a.expires_at, a.request_id LIMIT ` + n + `) a
       JOIN approval_request q ON q.tenant_id = $1 AND q.id = a.request_id
        AND q.state = 'pending' AND q.current_stage = a.stage AND q.current_group_id = ANY ($3::uuid[]))
  ) c ORDER BY c.expires_at, c.id LIMIT ` + n + ")"
		} else {
			with += `, cand AS MATERIALIZED (SELECT c.* FROM unnest($3::uuid[]) g(id), LATERAL (
      SELECT q.id, q.record_id, q.expires_at FROM approval_request q
       WHERE q.tenant_id = $1 AND q.state = 'pending' AND q.current_group_id = g.id AND q.expires_at > now()
       ORDER BY q.expires_at, q.id LIMIT ` + n + `) c ORDER BY c.expires_at, c.id LIMIT ` + n + ")"
		}
		if op == "count" {
			return with + "\nSELECT count(*), (SELECT count(*) FROM cand) = " + n + " AS more FROM (" + source("1", " LIMIT 100") + ") c", args
		}
	}
	if op == "count" {
		return with + "\nSELECT count(*) FROM (" + source("1", " LIMIT 100") + ") c", args
	}
	cols := `q.id, q.expires_at, q.created_at, q.opened_by, q.to_state, q.current_stage, q.content_sha256, q.from_state, q.workflow_ref_id,
         r.id AS rid, r.number, r.state, r.requester_id, r.data`
	page := source(cols, " ORDER BY expires_at, id LIMIT 51")
	if v.keysFirst {
		with += ", found AS MATERIALIZED (" + source("", " ORDER BY q.expires_at, q.id LIMIT 51") + ")"
		page = "SELECT " + cols + `
    FROM found f JOIN approval_request q ON q.tenant_id = $1 AND q.id = f.id JOIN records r ON r.tenant_id = $1 AND r.id = q.record_id`
	}
	// The page, then the checks RFC-066 does for the shown rows only: is the
	// request outdated (hash, state), has its run ended.
	sql := with + ", page AS MATERIALIZED (" + page + `)
SELECT p.id, p.expires_at, p.created_at, p.opened_by, p.to_state, p.current_stage, p.rid, p.number, p.state, p.data ->> 'title' AS title,
       p.state <> p.from_state OR p.content_sha256 <> sp1_hash(p.id, p.requester_id, p.data) AS outdated,
       p.workflow_ref_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM workflow_ref w WHERE w.tenant_id = $1 AND w.outbox_id = p.workflow_ref_id AND w.closed_at IS NULL) AS run_ended
  FROM page p ORDER BY p.expires_at, p.id`
	if v.examine > 0 { // one row with no request when the page is empty
		sql = strings.Replace(sql, "AS run_ended\n  FROM page p", `AS run_ended, s.examined, s.last_expires_at, s.last_id
  FROM (SELECT (SELECT count(*) FROM cand) AS examined, c.expires_at AS last_expires_at, c.id AS last_id FROM cand c ORDER BY c.expires_at DESC, c.id DESC LIMIT 1) s
  LEFT JOIN page p ON true`, 1)
	}
	return sql, args
}

// leastBusy counts the open asks of n people: the big team's members first,
// who have most of them.
func leastBusy(n int) (string, []any) {
	var people []string
	for step := range 20 { // the 100 members of team 1 (04_asked.sql), then other teams
		for j := 30 + step; j <= 5000 && len(people) < n; j += 50 {
			people = append(people, id("1/p/"+strconv.Itoa(j)).String())
		}
	}
	return `SELECT p.id, w.waiting
  FROM unnest($2::uuid[]) p(id), LATERAL (
    SELECT count(*) AS waiting FROM (
      SELECT 1 FROM approval_asked a
       WHERE a.tenant_id = $1 AND a.principal_id = p.id AND a.ended_at IS NULL AND a.expires_at > now()
       LIMIT 1000) x) w
 ORDER BY w.waiting, md5(p.id::text || $3::text)
 LIMIT 10`, []any{id("t1"), people, id("request").String()}
}

// tail2 repeats the order and limit over the teams' partial results.
func tail2(tail string) string {
	if strings.Contains(tail, "ORDER") {
		return " ORDER BY m.expires_at, m.id LIMIT 51"
	}
	return " LIMIT 100"
}

func inTenant(ctx context.Context, c *pgxpool.Conn, tenant string, f func(pgx.Tx) error) error {
	tx, err := c.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // bench
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", id("t"+tenant).String()); err != nil {
		return err
	}
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// column runs sql and returns its first column as text, one per row.
func column(ctx context.Context, tx pgx.Tx, sql string, args []any) ([]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		if vals[0] == nil { // a capped page without a request
			continue
		}
		s := fmt.Sprint(vals[0])
		if b, ok := vals[0].([16]byte); ok {
			s = uuid.UUID(b).String()
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

type stats struct {
	n             int
	p50, p95, p99 time.Duration
	perSecond     float64
}

func bench(ctx context.Context, pool *pgxpool.Pool, clients int, warm, run time.Duration, sql string, args []any) (stats, error) {
	var mu sync.Mutex
	var all []time.Duration
	var first error
	start := time.Now()
	var wg sync.WaitGroup
	for range clients {
		wg.Go(func() {
			conn, err := pool.Acquire(ctx)
			if err != nil {
				mu.Lock()
				first = err
				mu.Unlock()
				return
			}
			defer conn.Release()
			var mine []time.Duration
			for time.Since(start) < warm+run {
				t := time.Now()
				if err = inTenant(ctx, conn, "1", func(tx pgx.Tx) error { _, err := column(ctx, tx, sql, args); return err }); err != nil {
					break
				}
				if t.Sub(start) >= warm {
					mine = append(mine, time.Since(t))
				}
			}
			mu.Lock()
			defer mu.Unlock()
			all = append(all, mine...)
			if err != nil {
				first = err
			}
		})
	}
	wg.Wait()
	if first != nil || len(all) == 0 {
		return stats{}, fmt.Errorf("bench: %d requests: %w", len(all), first)
	}
	slices.Sort(all)
	at := func(q float64) time.Duration { return all[int(q*float64(len(all)-1))] }
	return stats{len(all), at(.5), at(.95), at(.99), float64(len(all)) / run.Seconds()}, nil
}

func ms(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d.Microseconds())/1000) }

func main() {
	mode := flag.String("mode", "", "")
	names := flag.String("variant", "asis", "comma-separated")
	dsn := flag.String("dsn", "postgres://nava_app:bench@127.0.0.1:5432/nava?sslmode=disable", "")
	clients := flag.Int("clients", 8, "")
	warm := flag.Duration("warm", 10*time.Second, "")
	run := flag.Duration("run", 20*time.Second, "")
	repeats := flag.Int("repeats", 3, "")
	dbs := flag.String("dbs", "half,worst", "the databases of -mode final")
	counts := flag.Bool("counts", false, "-mode final: only the count, and the tuned count and list")
	more := flag.Bool("extra", false, "only the readers that are reported, not scored")
	only := flag.Int("only", -1, "bench one cell, without headings: 0 the control, then the readers' list and count in order")
	flag.Parse()
	if *more {
		readers = extra
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(*dsn)
	die(err)
	cfg.MaxConns = int32(*clients) //nolint:gosec // bench
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	die(err)
	defer pool.Close()
	conn, err := pool.Acquire(ctx)
	die(err)
	one := func(tenant, sql string, args []any) (out []string) {
		die(inTenant(ctx, conn, tenant, func(tx pgx.Tx) (err error) { out, err = column(ctx, tx, sql, args); return err }))
		return out
	}
	vs := strings.Split(*names, ",")
	for _, n := range vs {
		if _, ok := variants[n]; !ok {
			die(fmt.Errorf("unknown variant %q", n))
		}
	}
	switch *mode {
	case "explain":
		for _, n := range vs {
			for _, r := range readers {
				for _, op := range []string{"list", "count"} {
					sql, args := build(op, r, variants[n], "1")
					fmt.Printf("\n=== %s | %s | %s\n", n, r.name, op)
					if r.person == 1 {
						fmt.Println(sql)
						fmt.Println("---")
					}
					one("1", sql, args) // warm
					fmt.Println(strings.Join(one("1", "EXPLAIN (ANALYZE, BUFFERS) "+sql, args), "\n"))
				}
			}
		}
	case "cost": // one client, 200 runs each: the fastest and the median, in ms
		fmt.Println("| variant | reader | query | fastest planning | fastest execution | median planning + execution | buffers |")
		fmt.Println("|---|---|---|---|---|---|---|")
		for _, n := range vs {
			for _, r := range readers {
				for _, op := range []string{"list", "count"} {
					sql, args := build(op, r, variants[n], "1")
					var plan, exec, sum []float64
					buffers := ""
					for range 200 {
						var p, e float64
						for _, l := range one("1", "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) "+sql, args) {
							_, _ = fmt.Sscanf(l, "Planning Time: %f", &p)
							_, _ = fmt.Sscanf(l, "Execution Time: %f", &e)
							if t := strings.TrimSpace(l); buffers == "" && strings.HasPrefix(t, "Buffers: ") {
								buffers = strings.TrimPrefix(t, "Buffers: ")
							}
						}
						plan, exec, sum = append(plan, p), append(exec, e), append(sum, p+e)
					}
					slices.Sort(sum)
					fmt.Printf("| %s | %s | %s | %.1f | %.1f | %.1f | %s |\n", n, r.name, op, slices.Min(plan), slices.Min(exec), sum[100], buffers)
				}
			}
		}
	case "final": // one repeat of the deciding cells: nava_half, then nava_worst
		conn.Release()
		for _, db := range strings.Split(*dbs, ",") {
			c := cfg.Copy()
			c.ConnConfig.Database = "nava_" + db
			pl, err := pgxpool.NewWithConfig(ctx, c)
			die(err)
			line := func(what, reader string, sql string, args []any) {
				s, err := bench(ctx, pl, *clients, *warm, *run, sql, args)
				die(err)
				fmt.Printf("| %s | %s | %s | %d | %s | %s | %s | %.0f | %s |\n", db, what, reader, s.n, ms(s.p50), ms(s.p95), ms(s.p99), s.perSecond,
					time.Now().UTC().Add(-*run).Format(time.TimeOnly))
			}
			line("control: one ticket by id", "-", "SELECT number FROM records WHERE tenant_id = $1 AND id = (SELECT record_id FROM approval_request WHERE tenant_id = $1 LIMIT 1)", []any{id("t1")})
			for _, q := range []struct{ name, op, v string }{{"count", "count", "asked-500"}, {"list", "list", "asked-500"}, {"my teams", "list", "capped-500"}, {"count, tuned", "count", "tuned-500"}, {"list, tuned", "list", "tuned-500"}} {
				if *counts != (q.v == "tuned-500") && !(*counts && q.name == "count") {
					continue
				}
				for _, r := range readers {
					if db == "half" || q.name != "my teams" {
						sql, args := build(q.op, r, variants[q.v], "1")
						line(q.name, r.name, sql, args)
					}
				}
			}
			for _, n := range []int{50, 500} {
				if *counts {
					break
				}
				sql, args := leastBusy(n)
				line("least busy of "+strconv.Itoa(n), "-", sql, args)
			}
			pl.Close()
		}
		return
	case "least": // plan and answer of "least busy"
		for _, n := range []int{50, 500} {
			sql, args := leastBusy(n)
			fmt.Printf("\n=== least busy of %d: %d answers\n%s\n---\n", n, len(one("1", sql, args)), sql)
			fmt.Println(strings.Join(one("1", "EXPLAIN (ANALYZE, BUFFERS) "+sql, args), "\n"))
		}
	case "ids": // every variant must return what the first returns
		for _, r := range readers {
			for _, op := range []string{"list", "count"} {
				var want []string
				for i, n := range vs {
					sql, args := build(op, r, variants[n], "1")
					got := one("1", sql, args)
					if i == 0 {
						want = got
						fmt.Printf("%-30s %-5s %d rows, first %s\n", r.name, op, len(got), got[:min(1, len(got))])
					} else if !slices.Equal(want, got) {
						die(fmt.Errorf("%s %s: %s differs from %s: %v, want %v", r.name, op, n, vs[0], got, want))
					}
				}
			}
		}
		fmt.Println("all variants agree:", *names)
	case "check": // tenant 2's setting with tenant 1's arguments returns nothing
		for _, n := range vs {
			for _, r := range readers {
				sql, args := build("list", r, variants[n], "1")
				if got := one("2", sql, args); len(got) != 0 {
					die(fmt.Errorf("%s %s: another tenant's rows: %v", n, r.name, got))
				}
				sql, args = build("count", r, variants[n], "1")
				if got := one("2", sql, args); got[0] != "0" {
					die(fmt.Errorf("%s %s: another tenant's count: %v", n, r.name, got))
				}
			}
		}
		fmt.Println("row security: nothing returned under another tenant's setting")
	case "bench":
		conn.Release()
		if *only >= 0 {
			*repeats = 1
		} else {
			fmt.Println("| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) |")
			fmt.Println("|---|---|---|---|---|---|---|---|---|---|")
		}
		cell := 0
		line := func(v, r, op string, i int, sql string, args []any) {
			cell++
			if *only >= 0 && cell-1 != *only {
				return
			}
			s, err := bench(ctx, pool, *clients, *warm, *run, sql, args)
			die(err)
			fmt.Printf("| %s | %s | %s | %d | %d | %s | %s | %s | %.0f | %s |\n", v, r, op, i, s.n, ms(s.p50), ms(s.p95), ms(s.p99), s.perSecond,
				time.Now().UTC().Add(-*run).Format(time.TimeOnly))
		}
		for i := 1; i <= *repeats; i++ {
			line("-", "-", "control: one ticket by id", i, "SELECT number FROM records WHERE tenant_id = $1 AND id = (SELECT record_id FROM approval_request WHERE tenant_id = $1 LIMIT 1)", []any{id("t1")})
			for _, n := range vs {
				for _, r := range readers {
					for _, op := range []string{"list", "count"} {
						sql, args := build(op, r, variants[n], "1")
						line(n, r.name, op, i, sql, args)
					}
				}
			}
		}
		return
	default:
		die(fmt.Errorf("unknown mode %q", *mode))
	}
	conn.Release()
}

func die(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "runner:", err)
		os.Exit(1)
	}
}
