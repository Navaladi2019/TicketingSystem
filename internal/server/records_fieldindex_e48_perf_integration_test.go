//go:build integration && perf

// Phase "e48", TICK-1236 (ADR-006-E4 E4-8, Performance pending): the two
// equality cells E4-5 recorded but did not score, rerun on the slot indexes
// T1 shipped (20261202090100..0500: records_px_<s>_grp and _plain, key
// (..., px_<s>[, assignment_group_id], px_list_at DESC, id DESC), partial on
// px_<s> IS NOT NULL), read by main's own list path (slotTerm, A3-6), not a
// scratch hook. Plus TICK-1248's post-ready window. On the TICK-992 harness
// (TestFieldIndexPerf800k: 800k seed, 400k type, 8 clients,
// NAVA_PERF_LIST_SECONDS per cell, real handler, nava_app under forced RLS and
// force_custom_plan, EXPLAIN (ANALYZE, BUFFERS) of each cell's statements).
//
// Promotion. Three fields of the large type move to slots as A3-5's promote
// sweep does: a registry row with storage 'slot', then a keyset sweep of the
// type in batches of backfill.DefaultBatchSize (1,000) by id, one transaction
// a batch, each a column-list UPDATE naming only the px_* columns (so neither
// records trigger fires), then state 'ready':
//   - pk (num) -> slot 2, px_num_2: TICK-1039's fixture values (pkFixture
//     below; 40 = the 8,000 oldest records). pk is not in data, so the sweep
//     takes the value from the fixture, not record_field_coerce; the
//     column, index and list SQL are the shipped ones.
//   - tier (text) -> slot 3, px_text_1: record_field_coerce(data -> 'tier').
//   - priority (text, P3-01's 5 values, '3' = 50%) -> slot 4, px_text_2: the
//     analogue of the S21d kit's admin priority=3 cell. Swept last.
// autovacuum stays on (the kit's run had it on), so the heap is as a live
// promote leaves it.
//
// Item 3 (TICK-1248): the second priority's sweep reaches ready, the admin
// no-filter control and admin priority=3 run once each (no VACUUM, no
// ANALYZE), then VACUUM (ANALYZE) records and both again. n_dead_tup and the
// autovacuum / autoanalyze counts of records are printed at each point.
//
// Host gate (TICK-1205): on the settled table, the no-filter control as a6
// and as the admin (no ACL) each at p95 <= 80.3 ms. A failed gate prints the
// controls and does not score.
//
// Scored, line 150 ms (A3-7), within 10% provisional:
//  1. text eq 10% (tier v10), a26 (a25-1). T9: 168.9 ms on the old key.
//  2. pk anti-correlated 2% (pk 40), no ACL (admin-large). T9 cell 5: 155.4.
// Each cell's plans go to <NAVA_PERF_OUT>-e48-explain.md, with the rows each
// records_px_* scan read (rows x loops; SP-4's equality cells read 51, the
// expectation is <= 102).

package server_test

import (
	"cmp"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/backfill"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// e48ControlGateMS is TICK-1205's no-filter control gate.
const e48ControlGateMS = 80.3

// The group offsets of each breadth, nested: 6% within 26% within 50%
// (TICK-1009's agents).
func e48K6() []int  { return []int{0, 17, 34} }
func e48K25() []int { return []int{0, 4, 8, 12, 16, 17, 20, 24, 28, 32, 34, 36, 40} }
func e48K50() []int {
	return []int{0, 2, 4, 6, 8, 10, 12, 14, 16, 17, 18, 20, 22, 24, 26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46}
}

// e48Visible is the ACL's visible set of principal $3 with groups $4 on
// records r (group, requester, assignee, share). Superuser only: a fixture
// check, not the ACL.
const e48Visible = `(r.assignment_group_id = ANY($4::uuid[]) OR r.requester_id = $3 OR r.assignee_id = $3
	OR EXISTS (SELECT 1 FROM record_shares s WHERE s.tenant_id = r.tenant_id AND s.record_id = r.id
		AND ((s.principal_kind = 'user' AND s.principal_id = $3) OR (s.principal_kind = 'group' AND s.principal_id = ANY($4::uuid[])))))`

// broadAgents registers a25-N and a50-N on agent-N's principal with 13 and
// 25 of the 50 groups (TICK-1009). a25 sees 26%.
func (e *fiEnv) e48BroadAgents(t *testing.T) {
	t.Helper()
	var agents uuid.UUID
	if err := e.super.QueryRow(t.Context(), `SELECT agents FROM perf_tenant WHERE tn = 0`).Scan(&agents); err != nil {
		t.Fatal(err)
	}
	gid := func(g int) uuid.UUID { return uuid.UUID(md5.Sum([]byte(fmt.Sprintf("g0/%d", g)))) }
	for n := 1; n <= perfLargeActors; n++ {
		base := e.tokens["agent-"+strconv.Itoa(n)]
		u := (n*24 + 7) % perfLargeUsers
		for i, k := range e48K6() {
			if base.Groups[i+1] != gid((u+k)%perfGroups) {
				t.Fatalf("agent-%d group %d is not g0/%d", n, i, (u+k)%perfGroups)
			}
		}
		for _, b := range []struct {
			pre string
			ks  []int
		}{{"a25-", e48K25()}, {"a50-", e48K50()}} {
			g := []uuid.UUID{agents}
			for _, k := range b.ks {
				g = append(g, gid((u+k)%perfGroups))
			}
			tok := b.pre + strconv.Itoa(n)
			e.tokens[tok] = identity.Principal{TenantID: base.TenantID, PrincipalID: base.PrincipalID, Kind: identity.PrincipalKindUser, Groups: g}
			e.agentGroups[tok] = g[1:]
		}
	}
	e.w("- breadth agents (agent-1's principal), records of the large type each sees:")
	for _, tok := range []string{"agent-1", "a25-1", "a50-1"} {
		p := e.tokens[tok]
		var n int64
		if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND `+e48Visible,
			e.large.id, e.largeDef, p.PrincipalID, p.Groups).Scan(&n); err != nil {
			t.Fatal(err)
		}
		e.w("  - %s: %d groups, %d records (%.1f%%)", tok, len(p.Groups)-1, n, 100*float64(n)/perfLargeRecords)
	}
}

// e48PKFixture is TICK-1039's pk fixture (the arms and t9 phases'): e48_pk
// holds every large-type record's pk value. 40 is the 8,000 oldest records.
func (e *fiEnv) e48PKFixture(t *testing.T) {
	t.Helper()
	a6, a50 := e.tokens["agent-1"], e.tokens["a50-1"]
	e.exec(t, `CREATE TEMP TABLE e48_pk AS SELECT r.id, r.updated_at,
			`+e48Visible+` AS v6,
			`+strings.NewReplacer("$3", "$5", "$4", "$6").Replace(e48Visible)+` AS v50,
			(('x' || substr(md5(r.id::text || 'sp'), 1, 7))::bit(28)::int) AS k,
			NULL::float8 AS v
		FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2`,
		e.large.id, e.largeDef, a6.PrincipalID, a6.Groups, a50.PrincipalID, a50.Groups)
	e.exec(t, `UPDATE e48_pk SET v = 40 WHERE id IN (SELECT id FROM e48_pk ORDER BY updated_at, id LIMIT 8000)`)
	e.exec(t, `UPDATE e48_pk s SET v = CASE WHEN x.rn <= 26593 THEN 10 WHEN x.rn <= 26593 + 20993 THEN 20 ELSE 30 END
		FROM (SELECT id, row_number() OVER (ORDER BY k, id) AS rn FROM e48_pk WHERE v IS NULL AND NOT v6 AND NOT v50) x
		WHERE s.id = x.id AND x.rn <= 26593 + 20993 + 19999`)
	e.exec(t, `UPDATE e48_pk s SET v = 20 FROM (SELECT id, row_number() OVER (ORDER BY k, id) AS rn FROM e48_pk WHERE v IS NULL AND v6) x
		WHERE s.id = x.id AND x.rn <= 494`)
	e.exec(t, `UPDATE e48_pk s SET v = CASE WHEN x.rn <= 200000 THEN 3 ELSE 4 END
		FROM (SELECT id, row_number() OVER (ORDER BY k, id) AS rn FROM e48_pk WHERE v IS NULL) x WHERE s.id = x.id`)
	e.exec(t, `CREATE UNIQUE INDEX ON e48_pk (id)`)
	e.exec(t, `ANALYZE e48_pk`)
	e.w("- pk fixture (value: records, visible to a6 / a50): %s", e.scalar(t, `SELECT string_agg(v || ': ' || n || ', ' || n6 || ' / ' || n50, '; ' ORDER BY v)
		FROM (SELECT v, count(*) n, count(*) FILTER (WHERE v6) n6, count(*) FILTER (WHERE v50) n50 FROM e48_pk GROUP BY v) x`))
}

// e48Promote moves one field of the large type to slot n the way A3-5's
// promote sweep does (see the header) and flips it to ready. value is the
// SQL the slot gets for record r.
func (e *fiEnv) e48Promote(t *testing.T, key, vt string, slot int16, col, value string) {
	t.Helper()
	ctx := t.Context()
	e.exec(t, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version)
		VALUES ($1, gen_random_uuid(), $2, $3, $4, 'ready', 100, 1) ON CONFLICT DO NOTHING`, e.large.id, e.largeDef, key, vt)
	e.exec(t, `UPDATE record_index_fields SET state = 'promoting', storage = 'side', slot = $4
		WHERE tenant_id = $1 AND entity_definition_id = $2 AND field_key = $3`, e.large.id, e.largeDef, key, slot)
	t0 := time.Now()
	var cursor uuid.UUID
	batches := 0
	for {
		var last *uuid.UUID
		err := e.super.QueryRow(ctx, `WITH ids AS (
				SELECT id FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND id > $3 ORDER BY id LIMIT $4),
			u AS (UPDATE records r SET `+col+` = `+value+`, px_list_at = r.updated_at
				FROM ids WHERE r.tenant_id = $1 AND r.id = ids.id RETURNING r.id)
			SELECT max(id::text)::uuid FROM u`, e.large.id, e.largeDef, cursor, backfill.DefaultBatchSize).Scan(&last)
		if err != nil {
			t.Fatalf("promote %s batch %d: %v", key, batches, err)
		}
		batches++
		if last == nil {
			break
		}
		cursor = *last
	}
	e.exec(t, `UPDATE record_index_fields SET storage = 'slot', state = 'ready'
		WHERE tenant_id = $1 AND entity_definition_id = $2 AND field_key = $3`, e.large.id, e.largeDef, key)
	e.w("- promoted %s -> slot %d (%s): %d batches of %d in %s; %s set: %s", key, slot, col, batches-1, backfill.DefaultBatchSize,
		time.Since(t0).Round(time.Second), col, e.scalar(t, `SELECT count(`+col+`) FROM records WHERE tenant_id = $1 AND entity_definition_id = $2`, e.large.id, e.largeDef))
}

// e48Stat is records' dead tuples and vacuum counts.
func (e *fiEnv) e48Stat(t *testing.T) string {
	return e.scalar(t, `SELECT 'n_live_tup ' || n_live_tup || ', n_dead_tup ' || n_dead_tup || ', autovacuum_count ' || autovacuum_count
		|| ', autoanalyze_count ' || autoanalyze_count || ', last_autoanalyze ' || coalesce(last_autoanalyze::text, '-')
		|| ', last_analyze ' || coalesce(last_analyze::text, '-') FROM pg_stat_user_tables WHERE relname = 'records'`)
}

type e48Cell struct {
	label    string
	p95, p50 float64
	n        int
	errs     int64
	timeouts int64
	server   float64 // the page statement's planning + execution, ms
	shape    string
	slotRows map[string]int64
}

var (
	e48Scan = regexp.MustCompile(`(Index Only Scan|Index Scan Backward|Index Scan|Bitmap Heap Scan|Bitmap Index Scan|Seq Scan)(?: using (\S+))? on (\S+)[^\n]*?actual time=[0-9.]+\.\.[0-9.]+ rows=(\d+) loops=(\d+)`)
	e48Buf  = regexp.MustCompile(`Buffers: shared hit=(\d+)(?: read=(\d+))?`)
)

// e48Shape summarises a plan: its three most-read relations (rows x loops),
// the top node's buffers, and the rows each records_px_* index returned.
func e48Shape(plan string) (string, map[string]int64) {
	rows, slot := map[string]int64{}, map[string]int64{}
	for _, m := range e48Scan.FindAllStringSubmatch(plan, -1) {
		name := m[2]
		if name == "" {
			name = m[3]
		}
		r, _ := strconv.ParseInt(m[4], 10, 64)
		l, _ := strconv.ParseInt(m[5], 10, 64)
		rows[name] += r * l
		if strings.HasPrefix(name, "records_px_") {
			slot[name] += r * l
		}
	}
	names := make([]string, 0, len(rows))
	for k := range rows {
		names = append(names, k)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(rows[b], rows[a]), cmp.Compare(a, b)) })
	var parts []string
	for i, k := range names {
		if i == 3 {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d", k, rows[k]))
	}
	buf := ""
	if m := e48Buf.FindStringSubmatch(plan); m != nil {
		buf = ", buffers " + m[1]
		if m[2] != "" {
			buf += "+" + m[2] + " read"
		}
	}
	return strings.Join(parts, ", ") + buf, slot
}

// e48Run runs one list cell for d and keeps every statement's plan; the page
// is the slowest non-count statement on records.
func (e *fiEnv) e48Run(t *testing.T, clients int, d time.Duration, label, tok, q string, plans *[]string) e48Cell {
	t.Helper()
	sc := perfScenario{name: label, kind: "data", tenant: "large", reqs: listReqs([]string{tok}, q)}
	r := e.run(t, sc, clients, d)
	c := e48Cell{label: label, p95: pct(r.lat, .95), p50: pct(r.lat, .5), n: len(r.lat), errs: r.errs, timeouts: r.timeouts, shape: "-"}
	for i, s := range r.stmtSQL {
		if i >= len(r.explains) || r.explains[i] == "" {
			continue
		}
		sql, plan := s.SQL, r.explains[i]
		if !strings.Contains(sql, "records") {
			continue
		}
		*plans = append(*plans, "### "+label+"\n\n```sql\n"+strings.TrimSpace(sql)+"\n```\n\n```\n"+plan+"\n```")
		if strings.Contains(sql, "count(") {
			continue
		}
		ms := 0.0
		if m := fiPlanning.FindStringSubmatch(plan); m != nil {
			p, _ := strconv.ParseFloat(m[1], 64)
			ms = p
		}
		if m := fiExecution.FindStringSubmatch(plan); m != nil {
			x, _ := strconv.ParseFloat(m[1], 64)
			ms += x
		}
		if ms >= c.server {
			c.server = ms
			c.shape, c.slotRows = e48Shape(plan)
		}
	}
	return c
}

func e48Verdict(p95, line float64) string {
	v := "pass"
	if p95 > line {
		v = "**miss**"
	}
	if p95 >= 0.9*line && p95 <= 1.1*line {
		v += " (provisional)"
	}
	return v
}

func (c e48Cell) row(line float64) string {
	score := "unscored"
	if line > 0 {
		score = e48Verdict(c.p95, line)
	}
	var sr []string
	for k, v := range c.slotRows {
		sr = append(sr, fmt.Sprintf("%s %d", k, v))
	}
	slices.Sort(sr)
	slot := "-"
	if len(sr) > 0 {
		slot = strings.Join(sr, ", ")
	}
	return fmt.Sprintf("| %s | **%.1f** | %.1f | %d | %s | %.1f | %s | %s | %d / %d |",
		c.label, c.p95, c.p50, c.n, score, c.server, slot, c.shape, c.errs, c.timeouts)
}

const e48Head = "| Cell | p95 ms | p50 ms | n | Score | Page server ms | Slot index rows | Page plan (rows x loops) | errors / timeouts |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |"

func (e *fiEnv) e48(t *testing.T, clients int) {
	t.Helper()
	d := time.Duration(perfEnvInt("NAVA_PERF_LIST_SECONDS", 20)) * time.Second
	e.w("")
	e.w("## TICK-1236: E4-8 equality cells and the post-ready window, on the shipped slot indexes, %d clients, %s per cell", clients, d)
	e.w("")
	e.w("- slot indexes: %s", e.scalar(t, `SELECT string_agg(indexname, ', ' ORDER BY indexname) FROM pg_indexes WHERE tablename = 'records' AND indexname LIKE 'records\_px\_%'`))
	e.w("- autovacuum: %s", e.scalar(t, `SELECT string_agg(name || '=' || setting, ', ' ORDER BY name) FROM pg_settings WHERE name IN ('autovacuum', 'autovacuum_naptime', 'autovacuum_vacuum_scale_factor', 'autovacuum_analyze_scale_factor')`))
	e.w("- tier on the large type: %s", e.scalar(t, `SELECT string_agg(v || ' ' || n, ', ' ORDER BY v) FROM (SELECT data->>'tier' v, count(*) n FROM records
		WHERE tenant_id = $1 AND entity_definition_id = $2 AND data->>'tier' IN ('v10', 'v20', 'v5') GROUP BY 1) x`, e.large.id, e.largeDef))
	e.w("- priority on the large type: %s", e.scalar(t, `SELECT string_agg(v || ' ' || n, ', ' ORDER BY v) FROM (SELECT data->>'priority' v, count(*) n FROM records
		WHERE tenant_id = $1 AND entity_definition_id = $2 GROUP BY 1) x`, e.large.id, e.largeDef))
	e.e48BroadAgents(t)
	e.e48PKFixture(t)
	e.w("- records before the sweeps: %s", e.e48Stat(t))

	var plans []string
	ctl := func(when, tok, name string) e48Cell {
		return e.e48Run(t, clients, d, when+": no filter, "+name, tok, "", &plans)
	}
	pri := "filter%5Bpriority%5D=3"

	// Side-table twin of the post-ready cells: priority on its side table
	// (registry row ready, storage side), before any sweep.
	e.w("")
	e.w("### Before the sweeps (priority on its side table)")
	e.w("")
	e.exec(t, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version)
		VALUES ($1, gen_random_uuid(), $2, 'priority', 'text', 'ready', 100, 1)`, e.large.id, e.largeDef)
	e.exec(t, "SET session_replication_role = replica")
	e.exec(t, `INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value)
		SELECT r.tenant_id, f.id, r.id, c.ord, c.value_text
		FROM record_index_fields f JOIN records r ON r.tenant_id = f.tenant_id AND r.entity_definition_id = f.entity_definition_id,
		LATERAL record_field_coerce(r.data -> f.field_key, f.value_type) c
		WHERE f.tenant_id = $1 AND f.entity_definition_id = $2 AND f.field_key = 'priority' ORDER BY r.updated_at`, e.large.id, e.largeDef)
	e.exec(t, "SET session_replication_role = origin")
	e.exec(t, "VACUUM (ANALYZE) rfv_text")
	e.w("%s", e48Head)
	e.w("%s", ctl("side", "admin-large", "admin").row(0))
	e.w("%s", e.e48Run(t, clients, d, "side: priority=3, admin", "admin-large", pri, &plans).row(0))

	e.w("")
	e.w("### Promote sweeps")
	e.w("")
	e.e48Promote(t, "pk", "num", 2, "px_num_2", `(SELECT p.v FROM e48_pk p WHERE p.id = r.id)`)
	e.e48Promote(t, "tier", "text", 3, "px_text_1", `(SELECT c.value_text FROM record_field_coerce(r.data -> 'tier', 'text') c)`)
	e.e48Promote(t, "priority", "text", 4, "px_text_2", `(SELECT c.value_text FROM record_field_coerce(r.data -> 'priority', 'text') c)`)
	// The real promote purges the side rows after ready (PurgeSide); they are
	// left in place here, so the at-ready cells see no purge in flight.

	// ---- item 3: the second priority reaches ready ----
	e.w("")
	e.w("### Item 3: right after priority's sweep reaches ready (no VACUUM, no ANALYZE)")
	e.w("")
	e.w("- records at ready: %s", e.e48Stat(t))
	e.w("")
	e.w("%s", e48Head)
	e.w("%s", ctl("at ready", "admin-large", "admin").row(0))
	e.w("%s", e.e48Run(t, clients, d, "at ready: priority=3, admin", "admin-large", pri, &plans).row(0))
	e.w("")
	e.w("- records after the at-ready cells: %s", e.e48Stat(t))
	t0 := time.Now()
	e.exec(t, "VACUUM (ANALYZE) records")
	e.w("- VACUUM (ANALYZE) records in %s: %s", time.Since(t0).Round(time.Second), e.e48Stat(t))
	e.w("")
	e.w("%s", e48Head)
	e.w("%s", ctl("settled", "admin-large", "admin").row(0))
	e.w("%s", e.e48Run(t, clients, d, "settled: priority=3, admin", "admin-large", pri, &plans).row(0))

	// ---- host gate ----
	e.w("")
	e.w("### Host gate (no-filter control p95 <= %.1f ms, TICK-1205), settled table", e48ControlGateMS)
	e.w("")
	e.w("- other containers: %v", foreignContainers(t.Context()))
	e.w("")
	e.w("%s", e48Head)
	gate := true
	for _, c := range []struct{ tok, name string }{{"agent-1", "a6"}, {"a25-1", "a26"}, {"admin-large", "no ACL"}} {
		r := ctl("gate", c.tok, c.name)
		e.w("%s", r.row(0))
		if c.name != "a26" && r.p95 > e48ControlGateMS {
			gate = false
		}
	}
	e.w("")
	if !gate {
		e.w("- **host gate fails: the cells below are recorded, not scored. Retry on a quieter host.**")
	} else {
		e.w("- host gate passes (a6 and no-ACL controls).")
	}

	// ---- the two E4-8 cells ----
	line := fiListTargetMS
	if !gate {
		line = 0
	}
	e.w("")
	e.w("### E4-8 cells (A3-7 line %.0f ms for a promoted field)", fiListTargetMS)
	e.w("")
	e.w("%s", e48Head)
	c1 := e.e48Run(t, clients, d, "text eq 10% (tier v10), a26", "a25-1", "filter%5Btier%5D=v10", &plans)
	e.w("%s", c1.row(line))
	c2 := e.e48Run(t, clients, d, "pk anti-correlated 2% (pk 40, 8,000 oldest), no ACL", "admin-large", "filter%5Bpk%5D=40", &plans)
	e.w("%s", c2.row(line))
	e.w("")
	e.w("- other containers after: %v; records: %s", foreignContainers(t.Context()), e.e48Stat(t))
	e.w("- records: %s", e.scalar(t, `SELECT pg_size_pretty(pg_table_size('records')) || ' heap, ' || pg_size_pretty(pg_indexes_size('records')) || ' indexes'`))
	e.w("- slot index sizes: %s", e.scalar(t, `SELECT string_agg(c.relname || ' ' || pg_size_pretty(pg_relation_size(c.oid)), ', ' ORDER BY c.relname)
		FROM pg_class c WHERE c.relname LIKE 'records\_px\_%' AND c.relkind = 'i' AND pg_relation_size(c.oid) > 8192`))

	out := os.Getenv("NAVA_PERF_OUT")
	if out == "" {
		out = filepath.Join("..", "..", "bin", "field-index-perf-raw.md")
	}
	p := strings.TrimSuffix(out, ".md") + "-e48-explain.md"
	if err := os.WriteFile(p, []byte("# TICK-1236 plans (EXPLAIN (ANALYZE, BUFFERS) as nava_app, one run per cell)\n\n"+strings.Join(plans, "\n\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
