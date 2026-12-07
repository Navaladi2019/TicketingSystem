//go:build integration

// TICK-1303 (ADR-010-A5) against a real PostgreSQL as nava_app, under RLS:
// count driver F counts exactly the rows Allows admits among the filter's
// matches, the probe returns f and m' as A5-4 and A5-5 say, and F's plan on
// the pinned PostgreSQL drives from rfv_text_value.
package pipeline_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
)

// replicaExec runs sql as the superuser past triggers and checks.
func replicaExec(t *testing.T, e env, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// textField registers a ready text field of the world's type.
func (w *shapeWorld) textField(t *testing.T, e env, key string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	replicaExec(t, e, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, requested_version)
		VALUES ($1, $2, $3, $4, 'text', 'ready', 1)`, w.tenant, id, w.def, key)
	return id
}

// hold gives value at array position ord to the first n records of the type,
// in id order, that match where.
func (w *shapeWorld) hold(t *testing.T, e env, field uuid.UUID, value string, ord, n int, where string) {
	t.Helper()
	replicaExec(t, e, `INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value)
		SELECT tenant_id, $3, id, $4, $5 FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND `+where+`
		ORDER BY id LIMIT $6`, w.tenant, w.def, field, ord, value, n)
}

// filterTerm is the list route's EXISTS for one text equality, bound after
// args.
func filterTerm(args []any, m authz.MatchFilter) (string, []any) {
	n := 2 + len(args)
	return "EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $" +
		strconv.Itoa(n+1) + `::uuid AND v.value = $` + strconv.Itoa(n+2) + `::text COLLATE "C")`, append(slices.Clone(args), m.FieldID, m.Value)
}

// filteredQuery is the store query the list route builds from read and the
// equality filters, F's arguments bound last.
func (w *shapeWorld) filteredQuery(read authz.ListRead, limit int, filters ...authz.MatchFilter) pipeline.ListQuery {
	args, terms := read.Args, []string{}
	for _, m := range filters {
		var term string
		term, args = filterTerm(args, m)
		terms = append(terms, term)
	}
	filt := strings.Join(terms, " AND ")
	q := listQuery(w.tenant, w.def, read, "updated_at", limit)
	q.Args = args
	if read.Branches == nil {
		q.Where, q.CountWhere = read.Where+" AND "+filt, read.CountWhere+" AND "+filt
	} else {
		q.Where = filt
	}
	q.CountArgs = read.BindCountDrivers(2 + len(args))
	q.CountDrivers = nil
	for _, d := range read.Drivers {
		q.CountDrivers = append(q.CountDrivers, pipeline.CountDriver{From: d.From, Key: d.Key, Col: d.Col})
	}
	return q
}

func countArgs(q pipeline.ListQuery) []any {
	return append(append([]any{q.TenantID, q.DefinitionID}, q.Args...), q.CountArgs...)
}

func countOf(ctx context.Context, t *testing.T, tx pgx.Tx, q pipeline.ListQuery) int64 {
	t.Helper()
	var n int64
	if err := tx.QueryRow(ctx, pipeline.CountStatement(q), countArgs(q)...).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", pipeline.CountStatement(q), err)
	}
	return n
}

// matching are the ids of want that hold every filter's value.
func matching(ctx context.Context, t *testing.T, tx pgx.Tx, want []uuid.UUID, filters ...authz.MatchFilter) []uuid.UUID {
	t.Helper()
	out := want
	for _, m := range filters {
		rows, err := tx.Query(ctx, `SELECT DISTINCT record_id FROM rfv_text WHERE field_id = $1 AND value = $2`, m.FieldID, m.Value)
		if err != nil {
			t.Fatal(err)
		}
		held, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			t.Fatal(err)
		}
		out = slices.DeleteFunc(slices.Clone(out), func(id uuid.UUID) bool { return !slices.Contains(held, id) })
	}
	return out
}

// The agreement suite with F forced (A5-8): a value at two array positions, a
// NULL org_unit_id, F in the first and in a later negated arm, an empty U, and
// F driven by one filter while another renders the UNION ALL second arm.
// Mutants driver_without_distinct and driver_drops_filter_from_term.
func TestUnderListFilterDriverAgrees(t *testing.T) {
	e := migrated(t)
	w := seedShapeWorld(t, e, 40)
	ctx := context.Background()
	a := authz.MatchFilter{FieldID: w.textField(t, e, "branch"), Value: "ou-9103"}
	b := authz.MatchFilter{FieldID: w.textField(t, e, "queue"), Value: "net"}
	w.hold(t, e, a.FieldID, a.Value, 0, 1000, `state = 'open'`)
	w.hold(t, e, a.FieldID, a.Value, 0, 3, `org_unit_id IS NULL AND state = 'closed'`)
	w.hold(t, e, a.FieldID, a.Value, 1, 10, `state = 'open'`) // a second array position
	w.hold(t, e, b.FieldID, b.Value, 0, 12, `true`)
	open := `{"cmp":{"column":"state","op":"eq","values":["open"]}}`
	self := `{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}`
	caller := `{"under":{"of":"caller"}}`
	split := func(leaf string) string {
		return `{"any":[{"all":[` + open + `,` + leaf + `]},{"all":[{"not":` + leaf + `},` + open + `]}]}`
	}
	cases := []string{
		w.of("R"), caller, split(w.of("R")), split(caller), w.of("H"),
		`{"any":[` + w.of("H") + `,` + self + `]}`, `{"any":[` + self + `,` + w.of("R") + `]}`,
	}
	for _, when := range cases {
		inTx(t, e, w.tenant, func(tx pgx.Tx) error {
			pol := underDoc(t, when)
			allowed, err := w.allowed(ctx, tx, pol, w.u1)
			if err != nil {
				return err
			}
			bound, err := authz.ResolveUnder(ctx, tx, pol, w.u1)
			if err != nil {
				return err
			}
			for _, shape := range []authz.ListShape{authz.ShapeC3, authz.ShapeWalk, authz.ShapeRecords} {
				read := authz.ReadListShaped(bound, w.u1, "r", 2, authz.FixedListShapes(shape).WithFilterCount(a))
				if !slices.ContainsFunc(read.Drivers, func(d authz.RegionDriver) bool { return d.Col == "id" }) {
					t.Fatalf("%s: no F driver", when)
				}
				for _, filters := range [][]authz.MatchFilter{{a}, {a, b}} {
					want := matching(ctx, t, tx, allowed, filters...)
					q := w.filteredQuery(read, 100000, filters...)
					page, err := pipeline.List(ctx, tx, q)
					if err != nil {
						return err
					}
					ids := make([]uuid.UUID, 0, len(page.Records))
					for _, r := range page.Records {
						ids = append(ids, r.ID)
					}
					if !slices.Equal(sortedUUIDs(ids), want) {
						t.Errorf("%s, shape %d: %d rows, Allows and the filters admit %d", when, shape, len(ids), len(want))
					}
					if n := countOf(ctx, t, tx, q); n != int64(len(want)) {
						t.Errorf("%s, shape %d, %d filters: F counts %d, want %d", when, shape, len(filters), n, len(want))
					}
				}
				// An empty U, bound past the planner: the leaf is false.
				if when == w.of("H") {
					eq := w.filteredQuery(read, 100000, a)
					eq.Args = emptyU(eq.Args, w.unit["H"])
					if n := countOf(ctx, t, tx, eq); n != 0 {
						t.Errorf("empty U: F counts %d", n)
					}
				}
			}

			// F by a while b is in an open window: the second arm holds the
			// records that lack b in storage.
			read := authz.ReadListShaped(bound, w.u1, "r", 2, authz.FixedListShapes(authz.ShapeWalk).WithFilterCount(a))
			q := w.filteredQuery(read, 100000, a, b)
			termA, args := filterTerm(read.Args, a)
			termB, args := filterTerm(args, b)
			absent := "NOT EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $" +
				strconv.Itoa(2+len(args)-1) + "::uuid)"
			second := termA + " AND " + absent + " AND (" + termB + ") IS NOT TRUE"
			q.UnionWhere = second
			if read.Branches == nil {
				q.UnionWhere, q.UnionCountWhere = read.Where+" AND "+second, read.CountWhere+" AND "+second
			}
			var queued []uuid.UUID
			for _, id := range matching(ctx, t, tx, allowed, a) {
				var has bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rfv_text WHERE field_id = $1 AND record_id = $2)`, b.FieldID, id).Scan(&has); err != nil {
					return err
				}
				if !has {
					queued = append(queued, id)
				}
			}
			want := min(int64(len(matching(ctx, t, tx, allowed, a, b))+len(queued)), store.TotalCap)
			if n := countOf(ctx, t, tx, q); n != want {
				t.Errorf("%s, UNION ALL: F counts %d, want %d", when, n, want)
			}
			return nil
		})
	}

	// Mutant driver_without_distinct: the two array positions count twice.
	inTx(t, e, w.tenant, func(tx pgx.Tx) error {
		bound, err := authz.ResolveUnder(ctx, tx, underDoc(t, w.of("R")), w.u1)
		if err != nil {
			return err
		}
		read := authz.ReadListShaped(bound, w.u1, "r", 2, authz.FixedListShapes(authz.ShapeWalk).WithFilterCount(a))
		q := w.filteredQuery(read, 100000, a)
		good := countOf(ctx, t, tx, q)
		q.CountDrivers[0].From = strings.Replace(q.CountDrivers[0].From, "DISTINCT ", "", 1)
		if bad := countOf(ctx, t, tx, q); bad <= good {
			t.Errorf("mutant driver_without_distinct counts %d, F %d: not caught", bad, good)
		}
		return nil
	})
}

// A5-4 and A5-5 on real data: the probe's f and m', m' = min(tickets, 12,501)
// for a one-unit U, an R path that still returns m' when f ≤ F*, and the
// selector's choice at γ·f = m'.
func TestUnderListFilterProbe(t *testing.T) {
	e := migrated(t)
	w := seedShapeWorld(t, e, 13_000) // H holds more than 12,501
	ctx := context.Background()
	field := w.textField(t, e, "branch")
	w.hold(t, e, field, "few", 0, 215, `true`)
	w.hold(t, e, field, "many", 1, 3000, `true`)
	mustExec(t, e.super, `ANALYZE rfv_text`)
	w.setEstimate(t, e, -1) // K* = 1,000
	inTx(t, e, w.tenant, func(tx pgx.Tx) error {
		for _, tc := range []struct {
			unit, value string
			f, m        int64
		}{{"H", "few", 215, 12_501}, {"H", "many", authz.FStar + 1, authz.KStarMin + 1}, {"Th", "few", -1, 3}} {
			var f, m int64
			if err := tx.QueryRow(ctx, authz.FilterProbeStatement(authz.KStarMin, 1), w.tenant, []string{w.unit[tc.unit].String()}, w.def, field, tc.value).Scan(&f, &m); err != nil {
				return err
			}
			if (tc.f >= 0 && f != tc.f) || m != tc.m {
				t.Errorf("%s, %s: f %d, m' %d; want %d, %d", tc.unit, tc.value, f, m, tc.f, tc.m)
			}
		}
		for value, runs := range map[string]bool{"few": true, "many": false} {
			var n, f int64
			var m *int64
			if err := tx.QueryRow(ctx, authz.FilterFoldedStatement(authz.KStarMin, 1), w.tenant, []string{w.unit["H"].String()}, w.def,
				int64(1), int64(20_222), field, value).Scan(&n, &f, &m); err != nil {
				return err
			}
			if n != 1 || (m != nil) != runs {
				t.Errorf("folded, %s: n %d, m' %v; want m' present = %v", value, n, m, runs)
			}
		}
		for value, want := range map[string]bool{"few": true, "many": false} {
			bound, err := authz.ResolveUnder(ctx, tx, underDoc(t, w.of("H")), w.u1)
			if err != nil {
				return err
			}
			shapes, err := authz.ChooseListShapes(ctx, tx, bound, w.u1, w.def, 51, authz.MatchFilter{FieldID: field, Value: value})
			if err != nil {
				return err
			}
			read := authz.ReadListShaped(bound, w.u1, "r", 2, shapes)
			if got := read.Drivers[0].Col == "id"; got != want {
				t.Errorf("%s: F = %v, want %v", value, got, want)
			}
		}
		return nil
	})
}

// filterPlanFaults is what F's count plan gets wrong (A5-2, A5-7): a nested
// loop whose outer side is a range of rfv_text_value and whose inner side
// reads records by records_pkey, the closure probed by its primary key, and
// no more records read than the distinct matches.
func filterPlanFaults(plan planNode, matches float64) []string {
	var faults []string
	has := func(n planNode, index string) bool {
		found := false
		n.walk(nil, func(k planNode, _ []planNode) { found = found || k.Index == index })
		return found
	}
	driven, closure, rows := false, false, 0.0
	plan.walk(nil, func(n planNode, _ []planNode) {
		if n.Type == "Nested Loop" && len(n.Plans) >= 2 {
			outer, inner := n.Plans[len(n.Plans)-2], n.Plans[len(n.Plans)-1]
			driven = driven || (has(outer, "rfv_text_value") && has(inner, "records_pkey"))
		}
		closure = closure || n.Index == "org_unit_closure_pkey"
		if n.Relation == "records" {
			if n.Index != "records_pkey" {
				faults = append(faults, "records read by "+n.Type+" "+n.Index)
			}
			if n.Loops != nil {
				rows += (n.ActualRows + n.Removed) * *n.Loops
			}
		}
	})
	if !driven {
		faults = append(faults, "no nested loop from rfv_text_value into records_pkey")
	}
	if !closure {
		faults = append(faults, "no org_unit_closure_pkey probe")
	}
	if rows > matches {
		faults = append(faults, fmt.Sprintf("%.0f records rows for %.0f matches", rows, matches))
	}
	return faults
}

// The CI plan test (A5, A5-R2): as nava_app with db/grants.yaml's live role
// settings and no session override, F alone and as a later negated arm, at
// f = 215 and f = 2,500. The generic plan is reported.
func TestUnderListFilterDriverPlans(t *testing.T) {
	e := migrated(t)
	w := seedShapeWorld(t, e, 40_000)
	ctx := context.Background()
	field := w.textField(t, e, "branch")
	w.hold(t, e, field, "v215", 0, 215, `true`)
	w.hold(t, e, field, "v2500", 1, 2500, `true`)
	// The field's other values, one per ticket over 500 values: without them
	// rfv_text holds only the two values above, v2500 is 92% of it and a
	// sequential scan of rfv_text is the right plan, not a rfv_text_value
	// range. With them v2500 is about 6% of the field's rows.
	replicaExec(t, e, `INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value)
		SELECT tenant_id, $3, id, 2, 'other-' || (row_number() OVER (ORDER BY id) % 500)
		FROM records WHERE tenant_id = $1 AND entity_definition_id = $2`, w.tenant, w.def, field)
	// A closure large enough that its primary key beats a sequential scan.
	w.addUnits(t, e, "a5", "O", 2000)
	mustExec(t, e.super, `CHECKPOINT`)
	mustExec(t, e.super, `VACUUM ANALYZE org_unit_closure`)
	mustExec(t, e.super, `VACUUM ANALYZE rfv_text`)
	mustExec(t, e.super, `VACUUM ANALYZE records`)
	self := `{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}`
	inTx(t, e, w.tenant, func(tx pgx.Tx) error {
		var mode string
		if err := tx.QueryRow(ctx, `SHOW plan_cache_mode`).Scan(&mode); err != nil {
			return err
		}
		if mode != "force_custom_plan" {
			t.Fatalf("plan_cache_mode = %q, want force_custom_plan", mode)
		}
		name := 0
		var generic []string
		for _, f := range []int{215, 2500} {
			m := authz.MatchFilter{FieldID: field, Value: "v" + strconv.Itoa(f)}
			for label, when := range map[string]string{"alone": w.of("R"), "negated": `{"any":[` + self + `,` + w.of("R") + `]}`} {
				bound, err := authz.ResolveUnder(ctx, tx, underDoc(t, when), w.u1)
				if err != nil {
					return err
				}
				read := authz.ReadListShaped(bound, w.u1, "r", 2, authz.FixedListShapes(authz.ShapeWalk).WithFilterCount(m))
				q := w.filteredQuery(read, 51, m)
				// The F arm on its own, with the negations it carries.
				if q.Branches != nil {
					i := len(q.Branches) - 1
					q.CountWhere = q.Where + " AND " + q.CountBranches[i]
					q.CountDrivers = []pipeline.CountDriver{q.CountDrivers[i]}
					q.Branches, q.CountBranches = nil, nil
				}
				name++
				stmt := "a5_" + strconv.Itoa(name)
				if _, err := tx.Exec(ctx, "PREPARE "+stmt+" AS "+pipeline.CountStatement(q)); err != nil {
					return fmt.Errorf("prepare: %w", err)
				}
				run := "EXECUTE " + stmt + literals(countArgs(q))
				plan, raw := explain(ctx, t, tx, "ANALYZE "+run, nil)
				if faults := filterPlanFaults(plan, float64(f)); len(faults) > 0 {
					t.Errorf("F %s at f = %d: %v\n%s", label, f, faults, raw)
				}
				generic = append(generic, run)
			}
		}
		if _, err := tx.Exec(ctx, `SET LOCAL plan_cache_mode = force_generic_plan`); err != nil {
			return err
		}
		for _, run := range generic {
			_, raw := explain(ctx, t, tx, run, nil)
			t.Logf("GENERIC PLAN, %s:\n%s", run[:12], raw)
		}
		return nil
	})
}
