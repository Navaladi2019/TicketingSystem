//go:build integration

// ADR-013-A2 A2-2 (TICK-1531): filter[<property>][empty]=true on the list,
// through the real handler on real PostgreSQL, and test 6: the plans of the
// "No group" page and count.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// nullColumns sets the given fixed columns of a record to NULL and, with state
// non-empty, its state, past the pipeline (the audit commit check and the
// triggers are off in this transaction).
func (e *etEnv) nullColumns(t *testing.T, id string, state string, cols ...string) {
	t.Helper()
	ctx := t.Context()
	tx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	for _, c := range cols {
		if _, err := tx.Exec(ctx, "UPDATE records SET "+c+" = NULL WHERE tenant_id = $1 AND id = $2", e.a.id, id); err != nil {
			t.Fatal(err)
		}
	}
	if state != "" {
		if _, err := tx.Exec(ctx, "UPDATE records SET state = $3 WHERE tenant_id = $1 AND id = $2", e.a.id, id, state); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func pageIDs(p listPage) []string {
	out := make([]string, len(p.Items))
	for i, it := range p.Items {
		out[i] = it.ID
	}
	slices.Sort(out)
	return out
}

func sortedIDs(s ...string) []string { slices.Sort(s); return s }

// covers: listRecords 200
// covers: listRecords 400
// covers: listRecords 401
// covers: listRecords 404
func TestListRecordsEmptyFilter(t *testing.T) {
	e := newRecEnv(t)
	grp, asg, req := e.a.adminGroup.String(), e.a.user.PrincipalID.String(), e.a.admin.PrincipalID.String()
	mk := func(key string) string {
		return e.mustCreateRec(t, "admin-a", "ticket", key, fmt.Sprintf(`{"short_description": %q, "group": %q, "assignee": %q, "requester": %q}`, key, grp, asg, req)).ID
	}
	_ = mk("all") // every column set: in no [empty] list
	noGroup, noAssignee, noRequester, none := mk("ng"), mk("na"), mk("nr"), mk("none")
	e.nullColumns(t, noGroup, "closed", "assignment_group_id")
	e.nullColumns(t, noAssignee, "", "assignee_id")
	e.nullColumns(t, noRequester, "", "requester_id")
	e.nullColumns(t, none, "", "assignment_group_id", "assignee_id", "requester_id")
	// A record of tenant B with no group: never in tenant A's list or count.
	if rec := e.do(t, http.MethodPost, "/api/v1/records/incident", "admin-b", "b-empty", `{"data": {"short_description": "b"}}`); rec.Code != http.StatusCreated {
		t.Fatalf("tenant B create = %d: %s", rec.Code, rec.Body)
	}
	audits := func() (n int) {
		if err := e.super.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM audit_log) + (SELECT count(*) FROM outbox)").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := audits()

	for name, c := range map[string]struct {
		q    string
		want []string
	}{
		"group":                    {"filter[group][empty]=true", sortedIDs(noGroup, none)},
		"assignee":                 {"filter[assignee][empty]=true", sortedIDs(noAssignee, none)},
		"requester":                {"filter[requester][empty]=true", sortedIDs(noRequester, none)},
		"group and state":          {"filter[group][empty]=true&filter[state]=new", sortedIDs(none)},
		"group and closed":         {"filter[group][empty]=true&filter[state]=closed", sortedIDs(noGroup)},
		"group, sorted by state":   {"filter[group][empty]=true&sort=state", sortedIDs(noGroup, none)},
		"two columns":              {"filter[group][empty]=true&filter[assignee][empty]=true", sortedIDs(none)},
		"empty and eq, same field": {"filter[group][empty]=true&filter[group]=" + grp, nil},
		"empty and in, same field": {"filter[group][empty]=true&filter[group][in]=" + grp, nil},
	} {
		p := e.mustList(t, "admin-a", "ticket", c.q)
		if got := pageIDs(p); !slices.Equal(got, c.want) && (len(got) != 0 || len(c.want) != 0) {
			t.Errorf("%s: items %v, want %v", name, got, c.want)
		}
		if p.Total != len(c.want) {
			t.Errorf("%s: total %d, want %d", name, p.Total, len(c.want))
		}
	}

	// 400 validation_failed, with the pointer and rule of the ADR.
	for name, c := range map[string]struct{ q, pointer, rule string }{
		"state":      {"filter[state][empty]=true", "/filter/state", "operator"},
		"data field": {"filter[short_description][empty]=true", "/filter/short_description", "operator"},
		"unknown":    {"filter[nope][empty]=true", "/filter/nope", "unknown"},
		"false":      {"filter[group][empty]=false", "/filter/group", "type"},
		"no value":   {"filter[group][empty]=", "/filter/group", "type"},
		"repeated":   {"filter[group][empty]=true&filter[group][empty]=true", "/filter/group", "repeated"},
	} {
		rec := e.do(t, http.MethodGet, "/api/v1/records/ticket?"+c.q, "admin-a", "", "")
		p := wantProblem(t, rec, http.StatusBadRequest, problem.ValidationFailed)
		if len(p.Errors) == 0 || p.Errors[0].Pointer != c.pointer || p.Errors[0].Rule != c.rule {
			t.Errorf("%s: errors = %+v, want pointer %s rule %s", name, p.Errors, c.pointer, c.rule)
		}
		if strings.Contains(rec.Body.String(), `"total"`) {
			t.Errorf("%s: the 400 carries a total", name)
		}
	}
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/records/ticket?filter[group][empty]=true", "", "", ""), http.StatusUnauthorized, problem.InvalidToken)
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/records/no_such_type?filter[group][empty]=true", "admin-a", "", ""), http.StatusNotFound, problem.NotFound)
	// Tenant B's admin sees and counts none of tenant A's tickets.
	rec := e.do(t, http.MethodGet, "/api/v1/records/ticket?filter[group][empty]=true", "admin-b", "", "")
	wantProblem(t, rec, http.StatusNotFound, problem.NotFound)
	// A cursor of the unfiltered list does not fit the filtered one.
	first := e.mustList(t, "admin-a", "ticket", "limit=2")
	if first.Next == nil {
		t.Fatal("control: the unfiltered list has no next page")
	}
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/records/ticket?limit=2&filter[group][empty]=true&cursor="+*first.Next, "admin-a", "", ""),
		http.StatusBadRequest, problem.InvalidCursor)
	if after := audits(); after != before {
		t.Errorf("lists wrote %d audit or outbox rows", after-before)
	}
}

// ADR-013-A2 test 5: cursor paging over several pages, sorted by updated_at
// both ways, and by state, loses and repeats no row.
func TestListRecordsEmptyFilterPaging(t *testing.T) {
	e := newRecEnv(t)
	grp := e.a.adminGroup.String()
	var want []string
	for i := range 11 {
		withGroup := i%4 == 3
		data := fmt.Sprintf(`{"short_description": "p%d"}`, i)
		if withGroup {
			data = fmt.Sprintf(`{"short_description": "p%d", "group": %q}`, i, grp)
		}
		id := e.mustCreateRec(t, "admin-a", "ticket", fmt.Sprintf("pg%d", i), data).ID
		if !withGroup {
			want = append(want, id)
		}
	}
	for _, sort := range []string{"-updated_at", "updated_at", "state", "-state"} {
		var got []string
		cursor := ""
		for pages := 0; ; pages++ {
			q := "filter[group][empty]=true&limit=3&sort=" + sort
			if cursor != "" {
				q += "&cursor=" + cursor
			}
			p := e.mustList(t, "admin-a", "ticket", q)
			if p.Total != len(want) {
				t.Errorf("sort %s page %d: total %d, want %d", sort, pages, p.Total, len(want))
			}
			for _, it := range p.Items {
				got = append(got, it.ID)
			}
			if p.Next == nil {
				break
			}
			cursor = *p.Next
			if pages > 10 {
				t.Fatalf("sort %s: no end", sort)
			}
		}
		if len(got) != len(want) {
			t.Errorf("sort %s: %d rows over the pages, want %d", sort, len(got), len(want))
		}
		seen := map[string]bool{}
		for _, id := range got {
			if seen[id] {
				t.Errorf("sort %s: %s twice", sort, id)
			}
			seen[id] = true
		}
		if !slices.Equal(sortedIDs(got...), sortedIDs(want...)) {
			t.Errorf("sort %s: rows %v, want %v", sort, sortedIDs(got...), sortedIDs(want...))
		}
	}
}

// Test 6 (ADR-013-A2): the page and the count of the "No group" view are
// answered by records_list_group or records_list_group_state with no Sort node,
// for an all-rows reader when the tickets with no group are the oldest. It
// asserts no timing. The statements are the ones the handler runs (WithListStatement,
// WithListQuery), run as nava_app with the tenant set and the route's own
// planner setting (SET LOCAL max_parallel_workers_per_gather = 0) and no other.
func TestListRecordsEmptyGroupPlans(t *testing.T) {
	var (
		mu    sync.Mutex
		page  string
		pargs []any
		count string
		cargs []any
	)
	e := newRecEnvWith(t,
		server.WithListStatement(func(sql string, args []any) {
			mu.Lock()
			defer mu.Unlock()
			page, pargs = sql, args
		}),
		server.WithListQuery(func(lq pipeline.ListQuery, _ string) {
			mu.Lock()
			defer mu.Unlock()
			count = pipeline.CountStatement(lq)
			cargs = append(append([]any{lq.TenantID, lq.DefinitionID}, lq.Args...), lq.CountArgs...)
		}))
	ctx := t.Context()
	var def uuid.UUID
	if err := e.super.QueryRow(ctx, "SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = 'ticket'", e.a.id).Scan(&def); err != nil {
		t.Fatal(err)
	}
	tx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	// 20,000 tickets; the oldest 2% (400) have no group.
	if _, err := tx.Exec(ctx, `INSERT INTO records (tenant_id, id, entity_definition_id, version, schema_version, number, state, assignment_group_id, created_at, updated_at, data)
		SELECT $1, gen_random_uuid(), $2, 1, 1, 'NG-' || g, CASE WHEN g % 3 = 0 THEN 'closed' ELSE 'new' END,
		       CASE WHEN g > 19600 THEN NULL ELSE $3::uuid END,
		       now() - (g || ' seconds')::interval, now() - (g || ' seconds')::interval, '{}'
		FROM generate_series(1, 20000) g`, e.a.id, def, e.a.adminGroup); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(ctx, "VACUUM ANALYZE records"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, q string }{
		{"updated_at desc", "filter[group][empty]=true&sort=-updated_at"},
		{"updated_at asc", "filter[group][empty]=true&sort=updated_at"},
		{"updated_at desc, state filter", "filter[group][empty]=true&filter[state]=new&sort=-updated_at"},
		{"updated_at asc, state filter", "filter[group][empty]=true&filter[state]=new&sort=updated_at"},
		{"state desc", "filter[group][empty]=true&sort=-state"},
		{"state asc", "filter[group][empty]=true&sort=state"},
		{"state desc, state filter", "filter[group][empty]=true&filter[state]=new&sort=-state"},
		{"state asc, state filter", "filter[group][empty]=true&filter[state]=new&sort=state"},
	} {
		mu.Lock()
		page, count = "", ""
		mu.Unlock()
		p := e.mustList(t, "admin-a", "ticket", c.q+"&limit=20")
		if len(p.Items) != 20 {
			t.Fatalf("%s: %d items, want 20 (the view holds at least 266)", c.name, len(p.Items))
		}
		mu.Lock()
		stmts := map[string]struct {
			sql  string
			args []any
		}{"page": {page, pargs}, "count": {count, cargs}}
		mu.Unlock()
		for kind, s := range stmts {
			if s.sql == "" {
				t.Fatalf("%s: no %s statement was captured", c.name, kind)
			}
			plan := explainAsApp(t, e, s.sql, s.args)
			if hasNode(plan, "Sort") || hasNode(plan, "Incremental Sort") {
				t.Errorf("%s %s: plan has a Sort node:\n%s", c.name, kind, plan)
			}
			if !usesIndex(plan, "records_list_group", "records_list_group_state") {
				t.Errorf("%s %s: plan uses neither records_list_group nor records_list_group_state:\n%s", c.name, kind, plan)
			}
		}
	}
}

// explainAsApp is EXPLAIN (FORMAT JSON) of sql as nava_app in tenant A's
// transaction with the list route's own planner setting and no other.
func explainAsApp(t *testing.T, e *etEnv, sql string, args []any) string {
	t.Helper()
	ctx := t.Context()
	var plan string
	err := tenancy.InTenantTx(ctx, e.pool, e.a.id, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL max_parallel_workers_per_gather = 0"); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+sql, args...).Scan(&plan)
	})
	if err != nil {
		t.Fatalf("explain: %v\n%s", err, sql)
	}
	return plan
}

// usesIndex reports whether the JSON plan has an index scan node of records on
// one of the named indexes.
func usesIndex(plan string, names ...string) bool {
	var doc []struct{ Plan map[string]any }
	if err := json.Unmarshal([]byte(plan), &doc); err != nil || len(doc) == 0 {
		return false
	}
	var walk func(n map[string]any) bool
	walk = func(n map[string]any) bool {
		if name, _ := n["Index Name"].(string); slices.Contains(names, name) {
			return true
		}
		kids, _ := n["Plans"].([]any)
		for _, k := range kids {
			if m, ok := k.(map[string]any); ok && walk(m) {
				return true
			}
		}
		return false
	}
	return walk(doc[0].Plan)
}
