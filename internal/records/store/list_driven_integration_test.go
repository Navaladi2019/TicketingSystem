//go:build integration

// ADR-006-A4 A4-2 and S6 (a)-(d) (TICK-1298): the driven count of an all-rows
// caller on real PostgreSQL. A keyset page keeps the first-page shortcut out of
// the way, so every list here runs its count.

package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
)

// drivenField registers a ready num field of the type in the tenant and returns
// its id. id may be a fixed uuid (S6 (c)).
func (e *budgetEnv) drivenField(t *testing.T, tenant, def, id uuid.UUID, key string) {
	t.Helper()
	mustExec(t, e.super, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, requested_version)
		VALUES ($1, $2, $3, $4, 'num', 'ready', 1)`, tenant, id, def, key)
}

// side writes one rfv_num row per (record index, ord, value) of the tenant's
// records, taken in id order: vals[i] are the elements of the i-th record.
func (e *budgetEnv) side(t *testing.T, tenant, field uuid.UUID, vals [][]float64) []uuid.UUID {
	t.Helper()
	rows, err := e.super.Query(context.Background(), `SELECT id FROM records WHERE tenant_id = $1 ORDER BY id`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(vals) > len(ids) {
		t.Fatalf("%d value sets for %d records", len(vals), len(ids))
	}
	var sb strings.Builder
	sb.WriteString("INSERT INTO rfv_num (tenant_id, field_id, record_id, ord, value) VALUES ")
	first := true
	for i, vs := range vals {
		for ord, v := range vs {
			if !first {
				sb.WriteString(",")
			}
			first = false
			fmt.Fprintf(&sb, "('%s','%s','%s',%d,%v)", tenant, field, ids[i], ord, v)
		}
	}
	mustExec(t, e.super, sb.String())
	// The planner reads fresh statistics, as it does on a tenant that has run
	// autovacuum; without them a 170 ms budget measures a cold catalogue.
	mustExec(t, e.super, "ANALYZE rfv_num")
	mustExec(t, e.super, "ANALYZE records")
	return ids
}

// drivenQuery is a list filtered by cmp on the field (D7's shape), with the
// driven arm when driven is true and today's EXISTS count otherwise.
// extra is ANDed to the predicate on records (the count's and the page's).
func drivenQuery(tenant, def, field uuid.UUID, cmp, extra string, arg any, driven bool) store.ListQuery {
	q := query(tenant, def, 10)
	where := `EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $3::uuid AND ` + cmp + `)`
	if extra != "" {
		where += " AND " + extra
	}
	q.Where, q.Args = where, []any{field, arg}
	q.Keyset, q.KeysetArgs = "(r.created_at) < ($5::timestamptz)", []any{time.Now().Add(time.Hour)}
	if driven {
		q.CountDriven = &store.DrivenCount{Table: "rfv_num", FieldArg: "$3::uuid",
			Cmp: strings.ReplaceAll(cmp, "w.value", "v.value"), DedupeCmp: strings.ReplaceAll(cmp, "v.value", "w.value")}
	}
	return q
}

const eqCmp = "v.value = $4::double precision"

func repeat(n int, v ...float64) [][]float64 {
	out := make([][]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

// A4-2: exact below the cap, capped at and above it, unknown on a stale row.
func TestDrivenCountStates(t *testing.T) {
	e := newBudgetEnv(t)
	for _, tc := range []struct {
		name    string
		records int
		match   int
		extra   string
		stale   int // records that fail the count's predicate on records
		state   store.TotalState
		total   int64
	}{
		{"exact", 60, 40, "", 0, store.TotalExact, 40},
		{"exact at 1000", 1100, 1000, "", 0, store.TotalExact, 1000},
		{"capped", 1100, 1050, "", 0, store.TotalCapped, 1000},
		// A stale side row: its record no longer passes the count's predicate
		// (here r.number, as a soft delete would). 1,001 driver rows, fewer
		// passed: unknown, never a wrong exact total.
		{"unknown", 1100, 1100, "r.number NOT LIKE 'X-%'", 150, store.TotalUnknown, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tenant, def := e.seed(t, tc.records)
			field := uuid.New()
			e.drivenField(t, tenant, def, field, "priority")
			ids := e.side(t, tenant, field, repeat(tc.match, 1))
			for i := 0; i < tc.stale; i++ {
				mustExec(t, e.super, `UPDATE records SET number = 'X-' || number WHERE tenant_id = $1 AND id = $2`, tenant, ids[i])
			}
			e.log.reset()
			q := drivenQuery(tenant, def, field, eqCmp, tc.extra, 1.0, true)
			p := e.list(t, q)
			if p.TotalState != tc.state || p.Total != tc.total || !p.CountRan {
				t.Errorf("total %d %q ran=%v, want %d %q", p.Total, p.TotalState, p.CountRan, tc.total, tc.state)
			}
			if n := e.log.matching("AS driven"); n != 1 {
				t.Errorf("driven statements = %d, want exactly one (no probe, no second statement)", n)
			}
			if p.PageDuration <= 0 || p.CountDuration <= 0 {
				t.Errorf("phase durations page %v count %v, want both > 0", p.PageDuration, p.CountDuration)
			}
			// The same list through today's count agrees wherever it is exact.
			if tc.state != store.TotalUnknown {
				w := e.list(t, drivenQuery(tenant, def, field, eqCmp, tc.extra, 1.0, false))
				if w.Total != p.Total || w.TotalState != p.TotalState {
					t.Errorf("walked count %d %q, driven %d %q", w.Total, w.TotalState, p.Total, p.TotalState)
				}
			}
		})
	}
}

// S6 (a)-(d) run on both the serial count and the count leg (ADR-006-A6,
// TICK-1099 security test 1): the leg's own transaction keeps every rule.

// S6 (a): a caller whose read is narrowed is counted by today's statement, and
// their total holds only readable rows.
func TestDrivenCountNarrowingCallerKeepsTodaysStatement(t *testing.T) {
	bothPaths(t, newBudgetEnv(t), func(t *testing.T, e *budgetEnv) {
		tenant, def := e.seed(t, 60)
		field := uuid.New()
		e.drivenField(t, tenant, def, field, "priority")
		ids := e.side(t, tenant, field, repeat(60, 1))
		principal := uuid.New()
		mustExec(t, e.super, `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at) VALUES ($1, $2, $3, true, now())`,
			tenant, principal, "kc-"+principal.String())
		// session_replication_role = replica, as seed does: the audit commit check is not under test.
		stx, err := e.super.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stx.Exec(context.Background(), "SET LOCAL session_replication_role = replica"); err != nil {
			t.Fatal(err)
		}
		for _, id := range ids[:7] {
			if _, err := stx.Exec(context.Background(), `UPDATE records SET requester_id = $3 WHERE tenant_id = $1 AND id = $2`, tenant, id, principal); err != nil {
				t.Fatal(err)
			}
		}
		if err := stx.Commit(context.Background()); err != nil {
			t.Fatal(err)
		}
		e.log.reset()
		q := drivenQuery(tenant, def, field, eqCmp, "r.requester_id = $5", 1.0, false)
		q.Args = append(q.Args, principal)
		q.Keyset, q.KeysetArgs = "(r.created_at) < ($6::timestamptz)", []any{time.Now().Add(time.Hour)}
		p := e.list(t, q)
		if p.Total != 7 || p.TotalState != store.TotalExact || len(p.Records) != 7 {
			t.Errorf("narrowed list: %d records, total %d %q; want 7, 7 exact", len(p.Records), p.Total, p.TotalState)
		}
		if n := e.log.matching("MATERIALIZED"); n != 0 {
			t.Errorf("%d driven statements for a caller with no CountDriven, want none", n)
		}
	})
}

// S6 (b) and (c): the driver reads the request's tenant only.
func TestDrivenCountTenantIsolation(t *testing.T) {
	bothPaths(t, newBudgetEnv(t), func(t *testing.T, e *budgetEnv) {
		tenantA, defA := e.seed(t, 60)
		tenantB, defB := e.seed(t, 80)

		t.Run("(b) a value held only by tenant B counts 0 for tenant A", func(t *testing.T) {
			fieldB := uuid.New()
			e.drivenField(t, tenantB, defB, fieldB, "priority")
			e.side(t, tenantB, fieldB, repeat(80, 77))
			fieldA := uuid.New()
			e.drivenField(t, tenantA, defA, fieldA, "priority")
			e.side(t, tenantA, fieldA, repeat(60, 1))
			// A's own field id, B's value; and B's field id as a hostile client would name it.
			for _, f := range []uuid.UUID{fieldA, fieldB} {
				p := e.list(t, drivenQuery(tenantA, defA, f, eqCmp, "", 77.0, true))
				if p.Total != 0 || p.TotalState != store.TotalExact || !p.CountRan {
					t.Errorf("field %s: total %d %q, want exact 0", f, p.Total, p.TotalState)
				}
			}
		})

		t.Run("(c) the same field id in both tenants", func(t *testing.T) {
			same := uuid.New()
			e.drivenField(t, tenantA, defA, same, "severity")
			e.drivenField(t, tenantB, defB, same, "severity")
			e.side(t, tenantA, same, repeat(10, 5))
			e.side(t, tenantB, same, repeat(70, 5))
			p := e.list(t, drivenQuery(tenantA, defA, same, eqCmp, "", 5.0, true))
			if p.Total != 10 || p.TotalState != store.TotalExact {
				t.Errorf("A's total %d %q, want exact 10 (B holds 70 of that value)", p.Total, p.TotalState)
			}
			p = e.list(t, drivenQuery(tenantB, defB, same, eqCmp, "", 5.0, true))
			if p.Total != 70 {
				t.Errorf("B's total %d, want 70", p.Total)
			}
		})
	})
}

// S6 (d): arrays with duplicate and overlapping elements. The driven total
// equals today's EXISTS total under eq, in and a range.
func TestDrivenCountArrays(t *testing.T) {
	bothPaths(t, newBudgetEnv(t), func(t *testing.T, e *budgetEnv) {
		for _, size := range []int{600, 1300} { // below and above the cap
			tenant, def := e.seed(t, size)
			field := uuid.New()
			e.drivenField(t, tenant, def, field, "tags")
			vals := make([][]float64, size)
			for i := range vals {
				switch i % 4 {
				case 0:
					vals[i] = []float64{1, 1, 2} // duplicate and overlapping
				case 1:
					vals[i] = []float64{2, 3, 1}
				case 2:
					vals[i] = []float64{1, 2}
				default:
					vals[i] = []float64{9}
				}
			}
			e.side(t, tenant, field, vals)
			for _, tc := range []struct {
				name, cmp string
				arg       any
				shape     store.DrivenShape
			}{
				{"eq", eqCmp, 1.0, store.DrivenEq},
				{"in", inCmp, []float64{1, 2}, store.DrivenIn},
				{"range", rangeCmp, 1.0, store.DrivenRange},
			} {
				t.Run(fmt.Sprintf("%d %s", size, tc.name), func(t *testing.T) {
					mk := func(driven bool) store.ListQuery {
						q := drivenQuery(tenant, def, field, tc.cmp, "", tc.arg, driven)
						if tc.name == "range" {
							q.Args = append(q.Args, 3.0)
							q.Keyset, q.KeysetArgs = "(r.created_at) < ($6::timestamptz)", []any{time.Now().Add(time.Hour)}
						}
						if driven {
							q.CountDriven.Shape = tc.shape
						}
						return q
					}
					got, want := e.list(t, mk(true)), e.list(t, mk(false))
					if got.Total != want.Total || got.TotalState != want.TotalState {
						t.Errorf("driven %d %q, EXISTS walk %d %q", got.Total, got.TotalState, want.Total, want.TotalState)
					}
					if size == 600 && got.Total != 450 {
						t.Errorf("total %d, want 450 records (3 of every 4)", got.Total)
					}
				})
			}
		}
	})
}
