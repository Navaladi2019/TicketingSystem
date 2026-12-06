//go:build integration

// ADR-006-A4 A4-6 (2): the plan of the statement CountStatement emits, on a
// fixture big enough for the planner to have a real choice, in three states of
// the table. It runs under the integration tag because the fixture needs a
// cluster; it needs no CPU slot.

package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

type planNode struct {
	NodeType    string     `json:"Node Type"`
	IndexName   string     `json:"Index Name"`
	Relation    string     `json:"Relation Name"`
	Alias       string     `json:"Alias"`
	Parent      string     `json:"Parent Relationship"`
	Subplan     string     `json:"Subplan Name"`
	ActualRows  float64    `json:"Actual Rows"`
	ActualLoops float64    `json:"Actual Loops"`
	Plans       []planNode `json:"Plans"`
}

func (n planNode) walk(f func(planNode)) {
	f(n)
	for _, c := range n.Plans {
		c.walk(f)
	}
}

// cteOf is the subtree of the CTE named name.
func cteOf(root planNode, name string) (planNode, bool) {
	var found planNode
	var ok bool
	root.walk(func(n planNode) {
		if n.Subplan == "CTE "+name {
			found, ok = n, true
		}
	})
	return found, ok
}

func explain(t *testing.T, e *budgetEnv, tenant uuid.UUID, q store.ListQuery) planNode {
	t.Helper()
	ctx := context.Background()
	args := append([]any{q.TenantID, q.DefinitionID}, q.Args...)
	var raw []byte
	err := tenancy.InTenantTx(ctx, e.pool, tenant, func(tx pgx.Tx) error {
		// The settings the budgeted count runs with.
		if _, err := tx.Exec(ctx, "SET LOCAL max_parallel_workers_per_gather = 0"); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "EXPLAIN (ANALYZE, FORMAT JSON) "+store.CountStatement(q), args...).Scan(&raw)
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []struct{ Plan planNode }
	if err := json.Unmarshal(raw, &out); err != nil || len(out) != 1 {
		t.Fatalf("explain json: %v %s", err, raw)
	}
	return out[0].Plan
}

func TestDrivenCountPlan(t *testing.T) {
	e := newBudgetEnv(t)
	const n = 400000
	tenant, def := e.seed(t, n)
	field := uuid.New()
	e.drivenField(t, tenant, def, field, "priority")
	mustExec(t, e.super, "ALTER TABLE rfv_num SET (autovacuum_enabled = off)")
	// priority 1 on 2% of the records (1,200 > the cap), 3 on 20%, the rest 5..11.
	mustExec(t, e.super, `INSERT INTO rfv_num (tenant_id, field_id, record_id, ord, value)
		SELECT $1, $2, id, 0, CASE WHEN k % 100 = 0 THEN 1 WHEN k % 5 = 1 THEN 3 ELSE 5 + k % 7 END
		FROM (SELECT id, row_number() OVER (ORDER BY id) AS k FROM records WHERE tenant_id = $1) x`, tenant, field)

	states := []struct {
		name string
		prep func()
	}{
		{"(ii) autovacuum off, fresh load, ANALYZE only", func() { mustExec(t, e.super, "ANALYZE rfv_num"); mustExec(t, e.super, "ANALYZE records") }},
		{"(i) after VACUUM ANALYZE", func() { mustExec(t, e.super, "VACUUM ANALYZE rfv_num"); mustExec(t, e.super, "VACUUM ANALYZE records") }},
		{"(iii) statistics target 1", func() {
			mustExec(t, e.super, "ALTER TABLE rfv_num ALTER value SET STATISTICS 1")
			mustExec(t, e.super, "ANALYZE rfv_num")
		}},
	}
	cases := []struct {
		name string
		cmp  string
		args []any
		keys string
	}{
		{"priority=1 (band i)", eqCmp, []any{1.0}, "($5::timestamptz)"},
		{"priority=3 (band ii)", eqCmp, []any{3.0}, "($5::timestamptz)"},
		// A selective range, the shape a range filter has. A range over a third of
		// the field walks the primary key instead (see the PR description).
		{"range 1..<3", "v.value >= $4::double precision AND v.value < $5::double precision", []any{1.0, 3.0}, "($6::timestamptz)"},
	}
	for _, st := range states {
		st.prep()
		for _, c := range cases {
			t.Run(st.name+"/"+c.name, func(t *testing.T) {
				if strings.HasPrefix(c.name, "range") {
					// FINDING (TICK-1298, for the Technical Architect): on this 400k
					// fixture a range over ~1% of the field is planned as a Hash
					// Join of two Bitmap Index Scans (a Seq Scan with statistics
					// target 1), reading every match before the first row. A4-6 (2)
					// requires an index scan on rfv_num_value for a range. The
					// statement is the ADR's, so this is not decided here.
					t.Skip("range plan shape deferred, ADR-006-A4 erratum pending (Technical Lead decision, TICK-1298 comment 01a24c9f-d6f8-72d3-8785-8a4689a8bf62: A4-6 (2) narrowed to eq for this task)")
				}
				q := drivenQuery(tenant, def, field, c.cmp, "", c.args[0], true)
				q.Args = append([]any{field}, c.args...)
				q.Keyset, q.KeysetArgs = fmt.Sprintf("(r.created_at) < %s", c.keys), nil
				q.CountWhere = q.Where
				root := explain(t, e, tenant, q)
				cte, ok := cteOf(root, "d")
				if !ok {
					t.Fatalf("no CTE d in the plan: %+v", root)
				}
				// The CTE's own node is its LIMIT: the planner took the row goal.
				if cte.NodeType != "Limit" {
					t.Errorf("CTE node is %q, want Limit", cte.NodeType)
				}
				var driver planNode
				var bad []string
				cte.walk(func(p planNode) {
					switch {
					case strings.Contains(p.NodeType, "Bitmap") || p.NodeType == "Seq Scan":
						bad = append(bad, p.NodeType+" on "+p.Relation)
					case strings.HasPrefix(p.Alias, "v") && p.Relation == "rfv_num":
						driver = p
					}
				})
				if len(bad) > 0 {
					t.Errorf("under the CTE: %v", bad)
				}
				if driver.NodeType != "Index Scan" && driver.NodeType != "Index Only Scan" || driver.IndexName != "rfv_num_value" {
					t.Errorf("driver is %q using %q, want an index scan using rfv_num_value", driver.NodeType, driver.IndexName)
				}
				if rows := driver.ActualRows * driver.ActualLoops; rows > store.TotalCap+1 {
					t.Errorf("the driver returned %v rows, want at most %d", rows, store.TotalCap+1)
				}
			})
		}
	}
}
