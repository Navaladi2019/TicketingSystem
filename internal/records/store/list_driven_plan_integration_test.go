//go:build integration

// ADR-006-A4 A4-6 (2): the plan of the statement CountStatement emits, on a
// fixture big enough for the planner to have a real choice, in three states of
// the table. It runs under the integration tag because the fixture needs a
// cluster; it needs no CPU slot.

package store_test

import (
	"context"
	"encoding/json"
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

const (
	rangeCmp = "v.value >= $4::double precision AND v.value < $5::double precision"
	inCmp    = "v.value = ANY($4::double precision[])"
)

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
		name  string
		cmp   string
		args  []any
		shape store.DrivenShape
		// seqScanOK is ADR-006-A5 R-A4-3 (a): the driver may be a Seq Scan.
		seqScanOK bool
	}{
		{"priority=1 (band i)", eqCmp, []any{1.0}, store.DrivenEq, false},
		{"priority=3 (band ii)", eqCmp, []any{3.0}, store.DrivenEq, false},
		// TICK-1299: a selective range, a range over a third of the field (which
		// walked rfv_num_pkey before) and one over all of it; in over two values,
		// one dense, and over a selective one.
		{"range 1..<3", rangeCmp, []any{1.0, 3.0}, store.DrivenRange, false},
		{"range 5..<8", rangeCmp, []any{5.0, 8.0}, store.DrivenRange, false},
		{"range >=0", "v.value >= $4::double precision", []any{0.0}, store.DrivenRange, false},
		{"in 1,3", inCmp, []any{[]float64{1, 3}}, store.DrivenIn, false},
		{"in 1,99", inCmp, []any{[]float64{1, 99}}, store.DrivenIn, false},
		// ADR-006-A5 R-A4-3 (a): in over every value of the field. The planner
		// picks a Seq Scan or rfv_num_value from one ANALYZE sample to the next,
		// so neither is asserted; the Limit and the row bound hold for both.
		{"in every value (R-A4-3)", inCmp, []any{[]float64{1, 3, 5, 6, 7, 8, 9, 10, 11}}, store.DrivenIn, true},
	}
	for _, st := range states {
		st.prep()
		for _, c := range cases {
			t.Run(st.name+"/"+c.name, func(t *testing.T) {
				q := drivenQuery(tenant, def, field, c.cmp, "", c.args[0], true)
				q.Args = append([]any{field}, c.args...)
				q.CountDriven.Shape = c.shape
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
					case strings.Contains(p.NodeType, "Bitmap") || p.NodeType == "Seq Scan" && !c.seqScanOK:
						bad = append(bad, p.NodeType+" on "+p.Relation)
					case strings.HasPrefix(p.Alias, "v") && p.Relation == "rfv_num":
						driver = p
					}
				})
				if len(bad) > 0 {
					t.Errorf("under the CTE: %v", bad)
				}
				onIndex := (driver.NodeType == "Index Scan" || driver.NodeType == "Index Only Scan") && driver.IndexName == "rfv_num_value"
				if !onIndex && (!c.seqScanOK || driver.NodeType != "Seq Scan") {
					t.Errorf("driver is %q using %q, want an index scan using rfv_num_value", driver.NodeType, driver.IndexName)
				}
				if rows := driver.ActualRows * driver.ActualLoops; rows > store.TotalCap+1 {
					t.Errorf("the driver returned %v rows, want at most %d", rows, store.TotalCap+1)
				}
			})
		}
	}
}
