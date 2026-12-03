//go:build integration

// TICK-1221 (S21d T5; ADR-006-A3 A3-6, A3-7, I5, P-1): a list filter on a
// promoted field (storage = 'slot') is a plain column predicate on records in the
// one list statement, through the real handler on real PostgreSQL as nava_app.
// The registry rows are written directly with storage = 'slot' before the
// records, so the T3 trigger fills px_<slot> as the records are written.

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

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

type slotEnv struct {
	*etEnv
	mu    sync.Mutex
	stmts []string
	args  [][]any
}

func newSlotEnv(t *testing.T) *slotEnv {
	t.Helper()
	s := &slotEnv{}
	s.etEnv = newETEnvWith(t, server.WithListStatement(func(sql string, args []any) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.stmts, s.args = append(s.stmts, sql), append(s.args, args)
	}))
	for _, c := range []struct{ tok, key string }{{"admin-a", "sa"}, {"admin-b", "sb"}} {
		if rec := s.do(t, http.MethodPost, "/api/v1/entity-types", c.tok, c.key, assetTypeBody("asset", "AST")); rec.Code != http.StatusCreated {
			t.Fatalf("seed asset = %d: %s", rec.Code, rec.Body)
		}
	}
	return s
}

// last is the newest page statement and its arguments.
func (s *slotEnv) last(t *testing.T) (string, []any) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.stmts) == 0 {
		t.Fatal("no list statement was captured")
	}
	return s.stmts[len(s.stmts)-1], s.args[len(s.args)-1]
}

// slotField registers a ready field that reads from slot (storage = 'slot'): a
// record written afterwards fills px_<slot> and no side row.
func (e *etEnv) slotField(t *testing.T, tenant uuid.UUID, entity, key, valueType string, slot int) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := e.super.Exec(t.Context(), `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version, storage, slot)
		SELECT d.tenant_id, $2, d.id, $4, $5, 'ready', 100, 1, 'slot', $6 FROM entity_definitions d WHERE d.tenant_id = $1 AND d.key = $3`,
		tenant, id, entity, key, valueType, slot); err != nil {
		t.Fatalf("slot field %s.%s: %v", entity, key, err)
	}
	return id
}

func noSlotLeak(t *testing.T, what, body string) {
	t.Helper()
	if strings.Contains(body, "px_") {
		t.Errorf("%s contains px_*: %s", what, body)
	}
}

// covers: listRecords 200
//
// The same filter returns the same records on side storage (tenant B) and on slot
// storage (tenant A) of one seeded type, for every operator and value type; the
// statement of the slot tenant has no EXISTS.
func TestListSlotFilterEqualsSideFilter(t *testing.T) {
	e := newSlotEnv(t)
	e.slotField(t, e.a.id, "asset", "qty", "num", 1)
	e.slotField(t, e.a.id, "asset", "name", "text", 3)
	e.slotField(t, e.a.id, "asset", "due", "ts", 5)
	for _, f := range []struct{ key, vt string }{{"qty", "num"}, {"name", "text"}, {"due", "ts"}} {
		e.flagField(t, e.b.id, "asset", f.key, f.vt, "ready", 100)
	}
	rowsA, rowsB := e.createAssets(t, "admin-a"), e.createAssets(t, "admin-b")
	index := func(rows []assetRow) map[string]int {
		m := map[string]int{}
		for i, r := range rows {
			m[r.rec.ID] = i
		}
		return m
	}
	ia, ib := index(rowsA), index(rowsB)
	positions := func(p listPage, ix map[string]int) []int {
		var out []int
		for _, it := range p.Items {
			out = append(out, ix[it.ID])
		}
		slices.Sort(out)
		return out
	}
	var queries []string
	for _, op := range []string{"eq", "lt", "lte", "gt", "gte"} {
		for _, v := range []string{"5", "2.5", "-3", "0"} {
			queries = append(queries, filterQuery("qty", op, v))
		}
		for _, v := range []string{"2026-03-05", "2026-03-01T10:00:00Z", "2026-03-01T04:30:00Z"} {
			queries = append(queries, filterQuery("due", op, v))
		}
	}
	queries = append(queries,
		filterQuery("qty", "in", "1", "5", "99"), filterQuery("name", "eq", "alpha"), filterQuery("name", "eq", "ALPHA"),
		filterQuery("name", "eq", ""), filterQuery("name", "in", "alpha", "Alpha", "nope"),
		"filter[qty][gte]=2&filter[qty][lt]=5", "filter[qty][lte]=5&filter[name]=gamma",
		filterQuery("qty", "gt", "0")+"&sort=created_at", filterQuery("qty", "gt", "0")+"&sort=-updated_at")
	for _, q := range queries {
		pa, pb := e.mustList(t, "admin-a", "asset", q+"&limit=200"), e.mustList(t, "admin-b", "asset", q+"&limit=200")
		if got, want := positions(pa, ia), positions(pb, ib); !slices.Equal(got, want) || pa.Total != pb.Total {
			t.Errorf("?%s: slot %v (total %d), side %v (total %d)", q, got, pa.Total, want, pb.Total)
		}
		sql, _ := e.last(t) // tenant B ran last: the side statement
		if !strings.Contains(sql, "EXISTS (SELECT 1 FROM rfv_") {
			t.Errorf("?%s: the side tenant's statement has no EXISTS: %s", q, sql)
		}
	}
	e.mustList(t, "admin-a", "asset", filterQuery("qty", "eq", "5"))
	sql, _ := e.last(t)
	if strings.Contains(sql, "rfv_") || strings.Contains(sql, "EXISTS (SELECT 1 FROM rfv") || !strings.Contains(sql, "r.px_num_1 = $") {
		t.Errorf("slot filter statement is not a column predicate: %s", sql)
	}
	for _, c := range []string{"SELECT r.tenant_id, r.id", "r.data"} {
		if !strings.Contains(sql, c) {
			t.Errorf("statement lacks %q: %s", c, sql)
		}
	}
	head := sql[:strings.Index(sql, "FROM records r")]
	if strings.Contains(head, "px_") {
		t.Errorf("a px_* column is in the select list: %s", head)
	}
}

// covers: listRecords 200
//
// CI-A3-1: slot 1 of tenant A holds qty and slot 1 of tenant B holds priority; a
// filter of one tenant never matches the other's values, and the other tenant's
// field stays not filterable.
func TestListSlotFilterIsTenantScoped(t *testing.T) {
	e := newSlotEnv(t)
	e.slotField(t, e.a.id, "asset", "qty", "num", 1)
	e.slotField(t, e.b.id, "asset", "priority", "num", 1)
	var a, b []recBody
	for i := range 3 {
		a = append(a, e.mustCreateRec(t, "admin-a", "asset", fmt.Sprintf("a-%d", i), fmt.Sprintf(`{"short_description": "a%d", "qty": 5}`, i)))
		b = append(b, e.mustCreateRec(t, "admin-b", "asset", fmt.Sprintf("b-%d", i), fmt.Sprintf(`{"short_description": "b%d", "priority": 5}`, i)))
	}
	wantIDs(t, "A qty=5", e.mustList(t, "admin-a", "asset", "filter[qty]=5").Items, a...)
	wantIDs(t, "B priority=5", e.mustList(t, "admin-b", "asset", "filter[priority]=5").Items, b...)
	wantIDs(t, "A qty=6", e.mustList(t, "admin-a", "asset", "filter[qty]=6").Items)
	wantIDs(t, "B priority in", e.mustList(t, "admin-b", "asset", "filter[priority][in]=4,5").Items, b...)
	// A's priority and B's qty are not flagged: 400 whatever the other tenant holds in slot 1.
	for tok, q := range map[string]string{"admin-a": "filter[priority]=5", "admin-b": "filter[qty]=5"} {
		rec, _ := e.list(t, tok, "asset", q)
		listCode(t, rec, http.StatusBadRequest, "field_not_filterable")
	}
	// px_num_1 holds one value per record, and only the owner's.
	var n int
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM records WHERE px_num_1 = 5 AND tenant_id = $1`, e.a.id).Scan(&n); err != nil || n != 3 {
		t.Errorf("tenant A slot rows = %d, %v", n, err)
	}
}

// covers: listRecords 400
//
// The field-ACL existence oracle and CI-A3-2: a caller who cannot read a
// promoted field gets the same refusal whether or not a row matches, on a
// filter, and no response, error or log line carries a slot column.
func TestListSlotFilterOnAMaskedFieldIsRefusedAlike(t *testing.T) {
	e := newSlotEnv(t)
	e.slotField(t, e.a.id, "asset", "qty", "num", 1)
	e.createAssets(t, "admin-a")
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "asset",
			[]authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID)},
			[]authz.Mask{{Field: "qty", Read: authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID}}, Write: authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID}}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, q := range []string{"filter[qty]=5", "filter[qty]=424242", "filter[qty][in]=1,5", "filter[qty][gt]=-100", "filter[qty][lt]=-100"} {
		rec, _ := e.list(t, "user-a", "asset", q)
		listCode(t, rec, http.StatusBadRequest, "masked_field")
		p := decodeFilterProblem(t, rec)
		bodies = append(bodies, fmt.Sprintf("%s %v", p.Code, p.Errors))
		noSlotLeak(t, "masked refusal ?"+q, rec.Body.String())
	}
	for _, b := range bodies[1:] {
		if b != bodies[0] {
			t.Errorf("refusals differ with the data: %q vs %q", b, bodies[0])
		}
	}
	// The admin the mask admits is answered, and no payload carries a slot.
	for _, q := range []string{"filter[qty]=5", "filter[qty][gt]=0&sort=-updated_at", "limit=2"} {
		rec, p := e.list(t, "admin-a", "asset", q)
		if rec.Code != http.StatusOK {
			t.Fatalf("admin ?%s = %d: %s", q, rec.Code, rec.Body)
		}
		noSlotLeak(t, "list ?"+q, rec.Body.String())
		for _, it := range p.Items {
			if rec := e.do(t, http.MethodGet, "/api/v1/records/asset/"+it.ID, "admin-a", "", ""); rec.Code == http.StatusOK {
				noSlotLeak(t, "record "+it.ID, rec.Body.String())
			}
		}
	}
	// Errors: bad value, bad operator, bad cursor.
	for _, q := range []string{"filter[qty]=abc", "filter[qty][like]=1", "cursor=garbage", "filter[nope]=1"} {
		rec, _ := e.list(t, "admin-a", "asset", q)
		noSlotLeak(t, "error ?"+q, rec.Body.String())
	}
	noSlotLeak(t, "the logs", e.logs.String())
}

// covers: listRecords 200
//
// P-1: the updated_at sort of a list with a promoted-field filter orders by
// (px_list_at, id) and pages by that pair: three or more pages, ties on px_list_at
// included, with no duplicate and no gap, ascending and descending.
func TestListSlotFilterPagesOnPxListAtAndID(t *testing.T) {
	e := newSlotEnv(t)
	e.slotField(t, e.a.id, "asset", "qty", "num", 1)
	var all []recBody
	for i := range 7 {
		all = append(all, e.mustCreateRec(t, "admin-a", "asset", fmt.Sprintf("p-%d", i), fmt.Sprintf(`{"short_description": "p%d", "qty": 5}`, i)))
	}
	e.mustCreateRec(t, "admin-a", "asset", "other", `{"short_description": "other", "qty": 6}`)
	// Ties: groups of 3, 2 and 2 records share one updated_at (and px_list_at).
	ctx := t.Context()
	tx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	for i, r := range all {
		day := []int{1, 1, 1, 2, 2, 3, 3}[i]
		if _, err := tx.Exec(ctx, `UPDATE records SET updated_at = make_timestamptz(2026, 3, $3, 0, 0, 0, 'UTC'), px_list_at = make_timestamptz(2026, 3, $3, 0, 0, 0, 'UTC')
			WHERE tenant_id = $1 AND id = $2`, e.a.id, r.ID, day); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"DESC", "ASC"} {
		sort := "-updated_at"
		if dir == "ASC" {
			sort = "updated_at"
		}
		var want []string
		rows, err := e.super.Query(ctx, `SELECT id::text FROM records WHERE tenant_id = $1 AND px_num_1 = 5 ORDER BY px_list_at `+dir+`, id `+dir, e.a.id)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			want = append(want, id)
		}
		rows.Close()
		var got []string
		q, pages := "filter[qty]=5&limit=3&sort="+sort, 0
		for {
			p := e.mustList(t, "admin-a", "asset", q)
			sql, _ := e.last(t)
			if !strings.Contains(sql, "ORDER BY r.px_list_at "+dir) {
				t.Errorf("%s: page %d is not ordered by px_list_at: %s", dir, pages, sql)
			}
			for _, it := range p.Items {
				got = append(got, it.ID)
			}
			pages++
			if p.Next == nil {
				break
			}
			q = "filter[qty]=5&limit=3&sort=" + sort + "&cursor=" + *p.Next
		}
		if pages < 3 || !slices.Equal(got, want) {
			t.Errorf("%s: %d pages, got %v, want %v", dir, pages, got, want)
		}
	}
	// A side filter and a created_at sort are unchanged: they do not order by px_list_at.
	e.mustList(t, "admin-a", "asset", "filter[qty]=5&sort=-created_at")
	if sql, _ := e.last(t); strings.Contains(sql, "ORDER BY r.px_list_at") {
		t.Errorf("created_at sort ordered by px_list_at: %s", sql)
	}
	e.mustList(t, "admin-a", "asset", "sort=-updated_at")
	if sql, _ := e.last(t); strings.Contains(sql, "px_list_at") {
		t.Errorf("a list with no promoted filter reads px_list_at: %s", sql)
	}
}

// planRead is the rows the records scans of a plan read: returned plus removed
// by a filter, over their loops.
func planRead(n map[string]any, filterOK bool) (read float64, usesSlot bool, idx []string) {
	var walk func(n map[string]any)
	walk = func(n map[string]any) {
		// The slot predicate may sit on any node: a Bitmap Index Scan has no
		// Relation Name, its Bitmap Heap Scan parent has no Index Name.
		name, _ := n["Index Name"].(string)
		if name != "" {
			idx = append(idx, name)
		}
		if strings.HasPrefix(name, "records_px_num_1_") {
			usesSlot = true
		}
		if ic, ok := n["Index Cond"].(string); ok && strings.Contains(ic, "px_num_1") {
			usesSlot = true
		}
		if rel, _ := n["Relation Name"].(string); rel == "records" {
			rows, _ := n["Actual Rows"].(float64)
			loops, _ := n["Actual Loops"].(float64)
			removed, _ := n["Rows Removed by Filter"].(float64)
			if f, ok := n["Filter"].(string); filterOK && ok && strings.Contains(f, "px_num_1") {
				usesSlot = true // an equality read bound is the assertion, not the plan choice
			}
			read += (rows + removed) * max(loops, 1)
		}
		for _, k := range sgKids(n) {
			walk(k)
		}
	}
	walk(n)
	return
}

// covers: listRecords 200
//
// CI-1 per operator (E4-2): on the shipped indexes, as nava_app under forced
// RLS and force_custom_plan, an equality filter reads at most 102 rows for a
// page of 50 (the planner may pick the _grp, _plain or list index: none is
// asserted); a range filter uses the slot predicate, with no row bound (R-e).
func TestListSlotFilterPlanReadsOnlyThePage(t *testing.T) {
	e := newSlotEnv(t)
	e.slotField(t, e.a.id, "asset", "qty", "num", 1)
	ctx := t.Context()
	tx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	// 20,000 records over 200 values (qty = g % 200, 100 records each, 0.5% selectivity: a
	// planner picks an index at that selectivity, not at 20% (written as the
	// bulk seeds are: no triggers, so px_num_1 and px_list_at are set here).
	if _, err := tx.Exec(ctx, `INSERT INTO records (tenant_id, id, entity_definition_id, version, schema_version, number, state, created_at, updated_at, data, px_num_1, px_list_at)
		SELECT d.tenant_id, gen_random_uuid(), d.id, 1, 1, 'SL-' || g, 'new', now() - make_interval(secs => g), now() - make_interval(secs => g),
			jsonb_build_object('short_description', 'sl', 'qty', g % 200),
			g % 200, now() - make_interval(secs => g)
		FROM entity_definitions d, generate_series(1, 20000) g WHERE d.tenant_id = $1 AND d.key = 'asset'`, e.a.id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(ctx, "VACUUM (ANALYZE) records"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, q string
		bound   bool
	}{
		{"eq", "filter[qty]=7&limit=50&sort=-updated_at", true},
		{"in", "filter[qty][in]=7&limit=50&sort=-updated_at", true},
		// A two-value IN is under R-e (ADR-006-E4 E4-6 (1)): no row bound, but the slot predicate is used (1% in all).
		{"in2", "filter[qty][in]=7,6&limit=50&sort=-updated_at", false},
		{"gt", "filter[qty][gt]=198&limit=50&sort=-updated_at", false},
		{"gte", "filter[qty][gte]=199&limit=50&sort=-updated_at", false},
		{"lt", "filter[qty][lt]=1&limit=50&sort=-updated_at", false},
		{"lte", "filter[qty][lte]=0&limit=50&sort=-updated_at", false},
	} {
		if p := e.mustList(t, "admin-a", "asset", c.q); len(p.Items) != 50 {
			t.Fatalf("%s: %d items", c.name, len(p.Items))
		}
		sql, args := e.last(t)
		var raw string
		if err := tenancy.InTenantTx(ctx, e.pool, e.a.id, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL plan_cache_mode = force_custom_plan"); err != nil {
				return err
			}
			return tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+sql, args...).Scan(&raw)
		}); err != nil {
			t.Fatalf("%s: explain: %v\n%s", c.name, err, sql)
		}
		var doc []map[string]any
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatal(err)
		}
		read, usesSlot, idx := planRead(doc[0]["Plan"].(map[string]any), c.bound)
		if !usesSlot {
			t.Errorf("%s: no slot predicate in the plan (indexes %v): %s", c.name, idx, raw)
		}
		if c.bound && read > 102 {
			t.Errorf("%s: the plan read %.0f records, want at most 102 (indexes %v)\n%s", c.name, read, idx, raw)
		}
	}
}

// covers: listRecords 200
//
// P-1 inside a schema backfill window (review B1): a filter on a promoted field
// whose default satisfies it also returns the records that lack the field, whose
// px_list_at is NULL. The page then orders by updated_at, and three pages
// return every matching record once.
func TestListSlotFilterPagesInsideABackfillWindow(t *testing.T) {
	e := newSlotEnv(t)
	e.slotField(t, e.a.id, "asset", "qty", "num", 1)
	// Fifteen records written under v1, which has no default for qty.
	for i := range 15 {
		e.mustCreateRec(t, "admin-a", "asset", fmt.Sprintf("old-%d", i), fmt.Sprintf(`{"short_description": "old%d"}`, i))
	}
	// v2 gives qty the default 5: the window is open for the newest job.
	var def map[string]any
	if err := json.Unmarshal([]byte(strings.Replace(assetTypeBody("asset", "AST"), `"qty": {"type": "number"}`, `"qty": {"type": "number", "default": 5}`, 1)), &def); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"definition": def["definition"]})
	if err != nil {
		t.Fatal(err)
	}
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types/asset/versions", "admin-a", "slot-v2", string(body)); rec.Code != http.StatusCreated {
		t.Fatalf("publish v2 = %d: %s", rec.Code, rec.Body)
	}
	for i := range 3 {
		e.mustCreateRec(t, "admin-a", "asset", fmt.Sprintf("new-%d", i), fmt.Sprintf(`{"short_description": "new%d", "qty": 5}`, i))
	}
	e.mustCreateRec(t, "admin-a", "asset", "six", `{"short_description": "six", "qty": 6}`)
	for _, dir := range []string{"DESC", "ASC"} {
		sort := "-updated_at"
		if dir == "ASC" {
			sort = "updated_at"
		}
		rows, err := e.super.Query(t.Context(), `SELECT id::text FROM records WHERE tenant_id = $1 AND (px_num_1 = 5 OR NOT data ? 'qty') ORDER BY updated_at `+dir+`, id `+dir, e.a.id)
		if err != nil {
			t.Fatal(err)
		}
		var want, got []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			want = append(want, id)
		}
		rows.Close()
		q, pages := "filter[qty]=5&limit=6&sort="+sort, 0
		for {
			p := e.mustList(t, "admin-a", "asset", q)
			for _, it := range p.Items {
				got = append(got, it.ID)
			}
			pages++
			if p.Next == nil {
				break
			}
			q = "filter[qty]=5&limit=6&sort=" + sort + "&cursor=" + *p.Next
		}
		if pages < 3 || !slices.Equal(got, want) {
			t.Errorf("%s: %d pages, got %d ids %v, want %d %v", dir, pages, len(got), got, len(want), want)
		}
	}
}
