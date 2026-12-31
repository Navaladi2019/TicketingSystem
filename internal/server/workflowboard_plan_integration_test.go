//go:build integration

package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// runQueries keeps the statements that read workflow_ref.
type runQueries struct {
	mu   sync.Mutex
	seen []pgx.TraceQueryStartData
}

func (q *runQueries) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q.mu.Lock()
	defer q.mu.Unlock()
	if strings.Contains(d.SQL, "workflow_ref") {
		q.seen = append(q.seen, d)
	}
	return ctx
}

func (*runQueries) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (q *runQueries) take() []pgx.TraceQueryStartData {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.seen
	q.seen = nil
	return out
}

// planNode is the part of EXPLAIN's JSON that the test looks at.
type planNode struct {
	Type     string     `json:"Node Type"`
	Relation string     `json:"Relation Name"`
	Index    string     `json:"Index Name"`
	Rows     float64    `json:"Actual Rows"` // of one loop, on average
	Filtered float64    `json:"Rows Removed by Filter"`
	Recheck  float64    `json:"Rows Removed by Index Recheck"`
	Loops    float64    `json:"Actual Loops"`
	Plans    []planNode `json:"Plans"`
}

// runReads lists the nodes that read workflow_ref.
func (n *planNode) runReads() []planNode {
	var out []planNode
	if n.Relation == "workflow_ref" {
		out = append(out, *n)
	}
	for i := range n.Plans {
		out = append(out, n.Plans[i].runReads()...)
	}
	return out
}

// On 20,000 open and 3,000 failed runs of a workflow with 20 steps, no statement
// of the board or of the list of workflows scans workflow_ref sequentially, and
// a count reads at most 1,001 runs of a step or of the failed ones. The
// statements are those the handler sent, explained as nava_app with row security
// on.
// covers: getWorkflowBoard 200
func TestWorkflowBoardPlans(t *testing.T) {
	e := newRunEnv(t)
	const hotSteps, hotRuns, restRuns, failedRuns = 2, 5500, 500, 3000
	var steps strings.Builder
	for i := range 18 {
		next := fmt.Sprintf("s%d", i+1)
		if i == 17 {
			next = "pick"
		}
		fmt.Fprintf(&steps, `{"key": %q, "type": "timer", "duration": "PT1H", "next": %q}, `, map[bool]string{true: "a", false: fmt.Sprintf("s%d", i)}[i == 0], next)
	}
	v := e.publish(t, "admin-a", "big", steps.String()+
		`{"key": "pick", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "z", "else": "z"}, {"key": "z", "type": "end"}`)
	auditor := e.tokens["auditor-a"].PrincipalID
	seed := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.super.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	// The first two have the most runs.
	ids := []uuid.UUID{e.ids[v]["a"]}
	for i := 1; i < 18; i++ {
		ids = append(ids, e.ids[v][fmt.Sprintf("s%d", i)])
	}
	ids = append(ids, e.ids[v]["pick"], e.ids[v]["z"])
	seed("SET session_replication_role = replica")
	// Every 40th record is the auditor's.
	seed(`INSERT INTO records (tenant_id, id, entity_definition_id, version, schema_version, number, state, requester_id, created_at, updated_at, data)
SELECT r.tenant_id, gen_random_uuid(), r.entity_definition_id, 1, r.schema_version, 'BIG-' || g, r.state, CASE WHEN g % 40 = 0 THEN $2::uuid ELSE r.requester_id END,
    now() - make_interval(secs => g), now() - make_interval(secs => g), r.data
FROM records r, generate_series(1, 23000) g WHERE r.id = $1`, e.record, auditor)
	seed(`INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at, definition_version_id, definition_id, step_id, closed_at, outcome,
    failed_step_id, failure_code, starter_version_ids, starter_step_ids, retry_of, write_key_run_id, start_step_id)
SELECT r.tenant_id, gen_random_uuid(), r.id, 'nava.interpreter', now(), v.id, v.definition_id, s.id, x.closed, x.outcome,
    CASE WHEN x.outcome IS NOT NULL THEN s.id END, CASE WHEN x.outcome IS NOT NULL THEN 'timeout' END, '{}', '{}', x.retry, x.retry, CASE WHEN x.retry IS NOT NULL THEN s.id END
FROM (SELECT *, substr(number, 5)::int AS g FROM records WHERE number LIKE 'BIG-%') r
JOIN workflow_definition_versions v ON v.id = $1,
LATERAL (SELECT CASE WHEN g <= $3::int THEN now() END AS closed, CASE WHEN g <= $3::int THEN 'failed' END AS outcome, CASE WHEN g % 50 = 0 THEN gen_random_uuid() END AS retry) x,
LATERAL (SELECT ($2::uuid[])[CASE WHEN g > $3::int AND g <= $3::int + $4::int * $5::int THEN 1 + g % $4::int ELSE 1 + $4::int + g % (20 - $4::int) END] AS id) s`,
		v, ids, failedRuns, hotSteps, hotRuns)
	// Another workflow's runs, and closed ones.
	seed(`INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at, definition_version_id, definition_id, step_id, closed_at, outcome, starter_version_ids, starter_step_ids)
SELECT w.tenant_id, gen_random_uuid(), w.record_id, w.kind, now(), v.id, v.definition_id, $2::uuid, x.closed, CASE WHEN x.closed IS NOT NULL THEN 'completed' END, '{}', '{}'
FROM workflow_ref w JOIN workflow_definition_versions v ON v.id = $1, LATERAL (SELECT CASE WHEN w.outcome IS NULL THEN now() END AS closed) x`, e.open, e.ids[e.open]["a"])
	seed("RESET session_replication_role")
	seed("VACUUM (ANALYZE) workflow_ref")
	seed("VACUUM (ANALYZE) records")

	queries := &runQueries{}
	h := e.traced(t, queries)
	get := func(token, path string) []pgx.TraceQueryStartData {
		t.Helper()
		plain := *e.etEnv
		plain.h = h
		queries.take()
		if rec := plain.do(t, http.MethodGet, path, token, "", ""); rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body)
		}
		return queries.take()
	}
	const (
		cards = 51 // a page and one more
		// A count reads the runs of each step, or the failed ones, up to 1,001.
		perStep = hotSteps*1001 + (20-hotSteps)*restRuns
		failed  = 1001
	)
	check := func(name, token, path string, want func(sql string) planWant) {
		t.Helper()
		sent := get(token, path)
		if len(sent) == 0 {
			t.Errorf("%s: GET %s reads no runs", name, path)
		}
		for _, q := range sent {
			e.checkPlan(t, name+": GET "+path, token, q, want(q.SQL))
		}
	}
	exact := func(string) planWant { return planWant{exact: true} }
	limited := func(sql string) planWant {
		if strings.Contains(sql, "outcome = 'failed'") {
			return planWant{most: failed}
		}
		return planWant{most: perStep}
	}
	page := func(most float64) func(string) planWant {
		return func(string) planWant { return planWant{most: most} }
	}
	everyRecord := []authz.Rule{own(), acltest.AllowUsers(e.a.admin.PrincipalID)}
	for _, r := range []struct {
		name, token string
		hidden      []string
		rules       []authz.Rule
		counts      func(string) planWant
		page        func(string) planWant
	}{
		{"every record", "admin-a", nil, everyRecord, exact, page(cards)},
		{"every record, note hidden", "admin-a", []string{"note"}, everyRecord, limited, page(1001)},
		{"by a condition", "admin-a", nil, []authz.Rule{own(), e.byState()}, limited, page(cards)},
		// For a reader of few records, a page of cards may take all runs of the
		// entry from the index at once.
		{"one record in 40", "auditor-a", nil, everyRecord, limited, func(string) planWant { return planWant{bitmap: true} }},
	} {
		e.rules(t, r.hidden, r.rules...)
		check(r.name, r.token, boardPath("big", ""), r.counts)
		check(r.name, r.token, wfPath, r.counts)
		check(r.name, r.token, boardPath("big", "?runs="+e.ids[v]["a"].String()), r.page)
		check(r.name, r.token, boardPath("big", "?runs=failed"), r.page)
		hidden := r.page
		if len(r.hidden) > 0 {
			hidden = func(sql string) planWant {
				w := r.page(sql)
				if strings.Contains(sql, "AND w.retry_of IS NOT NULL") {
					w.index = "workflow_ref_open_retry"
				}
				return w
			}
		}
		check(r.name, r.token, boardPath("big", "?runs=hidden"), hidden)
	}

	// Failed runs that are a large part of the table are still counted from their
	// index, also when the planner knows that some pages changed since the last
	// vacuum.
	seed("SET session_replication_role = replica")
	seed(`INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at, definition_version_id, definition_id, step_id, closed_at, outcome, failed_step_id, failure_code, starter_version_ids, starter_step_ids)
SELECT tenant_id, gen_random_uuid(), record_id, kind, created_at, definition_version_id, definition_id, step_id, closed_at, outcome, failed_step_id, failure_code, '{}', '{}'
FROM workflow_ref, generate_series(1, 19) WHERE definition_version_id = $1 AND outcome = 'failed'`, v)
	seed("RESET session_replication_role")
	seed("VACUUM (ANALYZE) workflow_ref")
	seed("UPDATE pg_class SET relallvisible = relpages * 0.55 WHERE oid = 'workflow_ref'::regclass")
	e.rules(t, nil, everyRecord...)
	check("many failed runs", "admin-a", boardPath("big", ""), exact)
	check("many failed runs", "admin-a", wfPath, exact)
	check("many failed runs, one record in 40", "auditor-a", boardPath("big", ""), limited)

	// Version 2 has three of the steps. The runs at the others can't be its own,
	// so its hidden cards don't read them.
	e.publish(t, "admin-a", "big", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "pick"},
  {"key": "pick", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "z", "else": "z"}, {"key": "z", "type": "end"}`)
	hidden2 := boardPath("big", "?runs=hidden&version=2")
	check("nothing hidden in version 2", "admin-a", hidden2, page(20)) // which steps have runs, and no more
	e.rules(t, []string{"note"}, everyRecord...)
	const retried = (hotSteps*hotRuns + (20-hotSteps)*restRuns) / 50
	check("note hidden in version 2", "admin-a", hidden2, page(2*restRuns+retried))
}

// traced is the handler on a pool that reports its statements to q.
func (e *runEnv) traced(t *testing.T, q *runQueries) http.Handler {
	t.Helper()
	cfg := e.pool.Config()
	cfg.ConnConfig.Tracer = q
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	kr, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	h, err := newTestHandler(slog.New(slog.DiscardHandler), e.tel, e.tokens, stubPaths{},
		server.WithLimiter(e.lim), server.WithPool(pool), server.WithAllocatorPool(etAllocPool(t, pool)), server.WithAuditReader(etAuditReader(t, pool)), server.WithCursors(kr))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// planWant is what a statement's plan must be like. Whatever else, workflow_ref
// is read through an index.
type planWant struct {
	most   float64 // the most runs read; 0 is no limit
	exact  bool    // from the index alone
	bitmap bool    // a bitmap scan will do
	index  string  // is used
}

func (e *runEnv) checkPlan(t *testing.T, name, token string, q pgx.TraceQueryStartData, want planWant) {
	t.Helper()
	var plan string
	var root []struct {
		Plan planNode `json:"Plan"`
	}
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.tokens[token].TenantID, func(tx pgx.Tx) error {
		var raw []byte
		if err := tx.QueryRow(t.Context(), "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) "+q.SQL, q.Args...).Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &root); err != nil {
			return err
		}
		rows, err := tx.Query(t.Context(), "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) "+q.SQL, q.Args...)
		if err != nil {
			return err
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		plan = strings.Join(lines, "\n")
		return err
	}); err != nil {
		t.Fatalf("%s: explain: %v\n%s", name, err, q.SQL)
	}
	t.Logf("%s:\n%s\n%s", name, q.SQL, plan)
	read, most, used := 0.0, want.most, want.index == ""
	nodes := root[0].Plan.runReads()
	if len(nodes) == 0 {
		t.Errorf("%s: the plan has no read of workflow_ref", name)
	}
	for _, n := range nodes {
		if ok := n.Type == "Index Only Scan" || (!want.exact && n.Type == "Index Scan") || (want.bitmap && n.Type == "Bitmap Heap Scan"); !ok {
			t.Errorf("%s: %s of workflow_ref:\n%s", name, n.Type, plan)
		}
		used = used || n.Index == want.index
		if n.Index != "workflow_ref_pkey" { // the page's own runs, by id
			read += (n.Rows + n.Filtered + n.Recheck) * n.Loops
		}
		most += n.Loops / 2 // Actual Rows is rounded, by up to a half for each loop
	}
	if want.most > 0 && read > most {
		t.Errorf("%s reads %.0f runs, want at most %.0f:\n%s", name, read, most, plan)
	}
	if !used {
		t.Errorf("%s doesn't use %s:\n%s", name, want.index, plan)
	}
}
