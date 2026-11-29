//go:build integration && perf

// Phase "t9", TICK-1214 (ADR-006-A3 §8 T9, design spike): the A3-7 band
// reruns and the 11 pk fixtures on A3-1's partial slot index, on the
// TICK-992 harness (800k seed, 400k type, 8 clients, NAVA_PERF_LIST_SECONDS
// per cell, real handler, ACL and RLS as nava_app, EXPLAIN (ANALYZE,
// BUFFERS) of each cell's statements). Scratch DDL only, dropped at the end.
//
// On side tables (D7), the heap as seeded, before any scratch DDL:
//   - cell 1, band (i″): S1 5% no ACL, num lt (score < 500) and text eq
//     (tier v5): the idle rerun of A1-8's provisional cells, line 350 ms. A
//     miss moves 2–5% no-ACL under band (iii); it never gets a higher line.
//   - cell 2, band (i′): S1 5% with the ACL at a26 and a50 (num lt, text eq).
//   - cell 3, band (i): 0.5% at a26 and a50: num lt (score < 50, 0.5%) and,
//     as the seed has no 0.5% text value, text in (tier o1, o2: 0.47%).
//     Cells 2 and 3 are scored at 350 ms (A3-7's line for bands (i) and (i′))
//     and the 150 ms result is printed beside it.
//
// On A3-1's slot shape (scratch): px_num_1 <- score, px_num_2 <- pk,
// px_text_1 <- tier (COLLATE "C"), each with the partial index
//   (tenant_id, entity_definition_id, px_<s>, assignment_group_id,
//    updated_at DESC, id DESC) WHERE px_<s> IS NOT NULL
// and the list term the slot predicate (WithListIndexTerm), line 150 ms:
//   - cell 4, U2: arm (b)+group at 10% and 20% with the ACL (score < 1000 /
//     2000, tier v10 / v20) for a6, a26 and a50.
//   - cell 5, U1: TICK-1039's 11 pk fixtures (arms phase) on px_num_2's
//     partial index. U1 holds when every page plan reads the partial index
//     wherever the same fixture under a full (non-partial) index of the same
//     key reads that one; the full index is then built in its place and each
//     fixture's plan captured in a short unscored cell. If the partial index
//     is not chosen, the report says STOP (ADR-006-A3 §9, CTO window rule).
//   - cell 6, U5: the fixture's only ACL shape beyond groups is P3-36's
//     "mine" policy (requester / assignee / shared subjects). One cell per
//     pk 40 and pk 3 for the heavy requesters, whose rows come only through
//     that branch. ADR-010's region shape (TICK-1037) is not in this fixture.
//
// Env: NAVA_PERF_LIST_SECONDS (20); NAVA_PERF_T9_PLAN_SECONDS (2) per
// full-index plan capture.

package server_test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// t9Slots is the handler's IndexTermFunc: a field mapped to a slot reads the
// slot column; every other field keeps D7.
type t9Slots struct {
	mu   sync.Mutex
	cols map[uuid.UUID]string
}

func (s *t9Slots) term(_ context.Context, _ pgx.Tx, in server.IndexTerm) string {
	s.mu.Lock()
	col := s.cols[in.FieldID]
	s.mu.Unlock()
	if col == "" {
		return in.D7
	}
	// As the arms phase: the field placeholder stays bound and folds to
	// true under force_custom_plan.
	return "(" + strings.ReplaceAll(in.Cmp, "v.value", "r."+col) + " AND " + in.FieldArg + " IS NOT NULL)"
}

func t9Idx(col string) string { return "t9_" + col + "_grp" }

// t9Reads reports whether plan reads index idx, by an index scan ("using
// idx") or a bitmap index scan ("Bitmap Index Scan on idx").
func t9Reads(plan, idx string) bool {
	return regexp.MustCompile(`(?:using|Bitmap Index Scan on) ` + regexp.QuoteMeta(idx) + `(?:\s|$)`).MatchString(plan)
}

// t9Index is A3-1's index on col, partial unless full.
func t9Index(col string, full bool) string {
	name, where := t9Idx(col), " WHERE "+col+" IS NOT NULL"
	if full {
		name, where = t9Idx(col)+"_full", ""
	}
	return fmt.Sprintf("CREATE INDEX %s ON records (tenant_id, entity_definition_id, %s, assignment_group_id, updated_at DESC, id DESC)%s", name, col, where)
}

// t9Score is one scored cell's verdict line.
type t9Score struct {
	label string
	p95   float64
	line  float64
}

func (s t9Score) String() string {
	return fmt.Sprintf("%s %.1f vs %.0f: %s", s.label, s.p95, s.line, spVerdict(s.p95, s.line))
}

func t9Worst(scores []t9Score) (pass bool, worst t9Score) {
	pass = true
	for _, s := range scores {
		if s.p95 > s.line {
			pass = false
		}
		if s.p95-s.line > worst.p95-worst.line || worst.label == "" {
			worst = s
		}
	}
	return pass, worst
}

func t9Band(name string, scores []t9Score, pass, fail string) string {
	ok, w := t9Worst(scores)
	v := pass
	if !ok {
		v = fail
	}
	provisional := ""
	if w.p95 >= 0.9*w.line && w.p95 <= 1.1*w.line {
		provisional = " (provisional: within 10% of the line)"
	}
	return fmt.Sprintf("- **%s:** %s. Worst cell: %s%s.", name, v, w, provisional)
}

func (e *fiEnv) t9(t *testing.T, clients int) {
	t.Helper()
	d := time.Duration(perfEnvInt("NAVA_PERF_LIST_SECONDS", 20)) * time.Second
	planD := time.Duration(perfEnvInt("NAVA_PERF_T9_PLAN_SECONDS", 2)) * time.Second
	admin := []string{"admin-large"}
	var a26, a50 []string
	for n := 1; n <= perfLargeActors; n++ {
		a26, a50 = append(a26, "a25-"+strconv.Itoa(n)), append(a50, "a50-"+strconv.Itoa(n))
	}
	type q struct{ op, sel, q string }
	var plans []string
	var verdicts []string

	e.w("")
	e.w("## TICK-1214 (T9): A3-7 band reruns and the pk fixtures on A3-1's partial slot index, %d clients, %s per cell", clients, d)
	e.w("")
	e.w("- large type matches: %s", e.scalar(t, `SELECT string_agg(k || ' ' || n, ', ' ORDER BY k) FROM (
		SELECT 'score<' || c AS k, (SELECT count(*) FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND (data->>'score')::float8 < c) AS n FROM unnest(ARRAY[50, 500, 1000, 2000]) c
		UNION ALL SELECT 'tier=' || v, (SELECT count(*) FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND data->>'tier' = v) FROM unnest(ARRAY['v5', 'v10', 'v20', 'o1', 'o2']) v) x`, e.large.id, e.largeDef))
	e.floorGate(t, clients, "before")
	ctlA := e.cell(t, clients, d, "control: agent list (6%), no filter", e.agents, "", &plans)
	ctlN := e.cell(t, clients, d, "control: admin list, no filter", admin, "", &plans)
	e.w("")
	e.w("Control before: ACL p95 %.1f (p50 %.1f, n %d) / no ACL p95 %.1f (p50 %.1f, n %d)", ctlA.p95, ctlA.p50, ctlA.n, ctlN.p95, ctlN.p50, ctlN.n)

	// ---- side tables: cells 1 to 3 ----
	side := func(title string, cells []q, groups []struct {
		name string
		toks []string
	}) []t9Score {
		e.w("")
		e.w("### %s", title)
		e.w("")
		e.w("%s", spHead)
		var out []t9Score
		for _, c := range cells {
			for _, g := range groups {
				r := e.cell(t, clients, d, fmt.Sprintf("%s %s, %s", c.op, c.sel, g.name), g.toks, c.q, &plans)
				e.w("%s", r.row(fiListACL2TargetMS))
				out = append(out, t9Score{r.label, r.p95, fiListACL2TargetMS})
			}
		}
		return out
	}
	type grp = struct {
		name string
		toks []string
	}
	c1 := side("Cell 1, band (i″): S1 5% no ACL on side tables (line 350 ms, provisional; a miss moves the range under (iii))",
		[]q{{"S1 num lt", "5%", "filter%5Bscore%5D%5Blt%5D=500"}, {"S1 text eq", "5%", "filter%5Btier%5D=v5"}},
		[]grp{{"no ACL", admin}})
	c2 := side("Cell 2, band (i′): S1 5% with the ACL at 26% and 50% visible (line 350 ms)",
		[]q{{"S1 num lt", "5%", "filter%5Bscore%5D%5Blt%5D=500"}, {"S1 text eq", "5%", "filter%5Btier%5D=v5"}},
		[]grp{{"agents seeing 26%", a26}, {"agents seeing 50%", a50}})
	c3 := side("Cell 3, band (i): 0.5% with the ACL at 26% and 50% visible (line 350 ms)",
		[]q{{"S2 num lt", "0.5%", "filter%5Bscore%5D%5Blt%5D=50"}, {"S2 text in (o1, o2)", "0.47%", "filter%5Btier%5D%5Bin%5D=o1,o2"}},
		[]grp{{"agents seeing 26%", a26}, {"agents seeing 50%", a50}})
	at150 := func(s []t9Score) string {
		var p []string
		for _, x := range s {
			p = append(p, fmt.Sprintf("%s %s", x.label, spVerdict(x.p95, fiListTargetMS)))
		}
		return strings.Join(p, "; ")
	}
	e.w("")
	e.w("Against 150 ms (for the record): cell 2: %s. Cell 3: %s.", at150(c2), at150(c3))
	verdicts = append(verdicts,
		t9Band("Band (i″), 2–5% without an ACL", c1, "holds at 350 ms", "**miss: 2–5% no-ACL moves under band (iii)** (no higher line)"),
		t9Band("Band (i′), 5% with the ACL at 26% / 50% visible", c2, "holds at 350 ms at broader visibility", "**miss at broader visibility**"),
		t9Band("Band (i), 0.5% with the ACL at 26% / 50% visible", c3, "holds at 350 ms", "**miss**"))

	// ---- the slot shape ----
	t0 := time.Now()
	pkField := uuid.New()
	e.pkFixture(t, pkField)
	fields := map[string]uuid.UUID{}
	rows, err := e.super.Query(t.Context(), `SELECT field_key, id FROM record_index_fields
		WHERE tenant_id = $1 AND entity_definition_id = $2 AND field_key IN ('score', 'tier')`, e.large.id, e.largeDef)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		var id uuid.UUID
		if err := rows.Scan(&k, &id); err != nil {
			t.Fatal(err)
		}
		fields[k] = id
	}
	rows.Close()
	if len(fields) != 2 {
		t.Fatalf("score and tier registry rows: %v", fields)
	}
	e.exec(t, "SET session_replication_role = replica")
	e.exec(t, `ALTER TABLE records ADD COLUMN px_num_1 double precision, ADD COLUMN px_num_2 double precision, ADD COLUMN px_text_1 text COLLATE "C"`)
	t.Cleanup(func() {
		_, _ = e.super.Exec(context.Background(), "ALTER TABLE records DROP COLUMN IF EXISTS px_num_1, DROP COLUMN IF EXISTS px_num_2, DROP COLUMN IF EXISTS px_text_1")
	})
	e.exec(t, `UPDATE records r SET px_num_1 = (r.data->>'score')::float8, px_text_1 = r.data->>'tier', px_num_2 = s.v
		FROM sp_rec s WHERE r.tenant_id = $1 AND r.id = s.id`, e.large.id)
	e.exec(t, "SET session_replication_role = origin")
	e.exec(t, "VACUUM FULL records")
	for _, c := range []string{"px_num_1", "px_num_2", "px_text_1"} {
		e.exec(t, t9Index(c, false))
	}
	e.exec(t, "VACUUM (ANALYZE) records, rfv_num, rfv_text, record_index_fields")
	e.exec(t, "CHECKPOINT")
	e.exec(t, `SELECT pg_prewarm(c.oid) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'i') AND (c.relname LIKE 'records%' OR c.relname LIKE 't9\_%' OR c.relname LIKE 'record\_shares%')`)
	e.w("")
	e.w("- slot shape (pk fixture, px_num_1 / px_num_2 / px_text_1, VACUUM FULL, partial indexes, prewarm) in %s; records: %s; partial indexes: %s",
		time.Since(t0).Round(time.Second),
		e.scalar(t, `SELECT pg_size_pretty(pg_table_size('records')) || ' heap, ' || pg_size_pretty(pg_indexes_size('records')) || ' indexes'`),
		e.scalar(t, `SELECT string_agg(c.relname || ' ' || pg_size_pretty(pg_relation_size(c.oid)), ', ' ORDER BY c.relname) FROM pg_class c WHERE c.relname LIKE 't9\_%'`))
	sl := &t9Slots{cols: map[uuid.UUID]string{fields["score"]: "px_num_1", fields["tier"]: "px_text_1", pkField: "px_num_2"}}
	e.h = e.handlerWith(t, server.WithListIndexTerm(sl.term))

	// ---- cell 4, U2 ----
	e.w("")
	e.w("### Cell 4, U2: arm (b)+group, 10%% and 20%% with the ACL, partial slot index (line 150 ms)")
	e.w("")
	e.w("%s", spHead)
	var c4 []t9Score
	for _, c := range []q{
		{"num lt", "10%", "filter%5Bscore%5D%5Blt%5D=1000"}, {"num lt", "20%", "filter%5Bscore%5D%5Blt%5D=2000"},
		{"text eq", "10%", "filter%5Btier%5D=v10"}, {"text eq", "20%", "filter%5Btier%5D=v20"},
	} {
		for _, g := range []grp{{"agents seeing 6%", e.agents}, {"agents seeing 26%", a26}, {"agents seeing 50%", a50}} {
			r := e.cell(t, clients, d, fmt.Sprintf("slot %s %s, %s", c.op, c.sel, g.name), g.toks, c.q, &plans)
			e.w("%s", r.row(fiListTargetMS))
			c4 = append(c4, t9Score{r.label, r.p95, fiListTargetMS})
		}
	}
	verdicts = append(verdicts, t9Band("U2, arm (b)+group at 10% / 20% with the ACL", c4, "holds at 150 ms", "**miss**"))

	// ---- cell 5, U1 ----
	fixtures := spPKFixtures()
	e.w("")
	e.w("### Cell 5, U1: the 11 pk fixtures on px_num_2's partial index (line 150 ms)")
	e.w("")
	e.w("%s", spHead)
	part := make([]spCell, len(fixtures))
	var c5 []t9Score
	for i, f := range fixtures {
		part[i] = e.cell(t, clients, d, "partial "+f.name, f.toks, spPK(f.val), &plans)
		e.w("%s", part[i].row(fiListTargetMS))
		c5 = append(c5, t9Score{part[i].label, part[i].p95, fiListTargetMS})
	}
	// The same key, not partial, in its place: plan capture only.
	e.exec(t, "DROP INDEX "+t9Idx("px_num_2"))
	e.exec(t, t9Index("px_num_2", true))
	e.exec(t, "ANALYZE records")
	var fullPlans []string
	full := make([]spCell, len(fixtures))
	for i, f := range fixtures {
		full[i] = e.cell(t, clients, planD, "full (plan only) "+f.name, f.toks, spPK(f.val), &fullPlans)
	}
	e.exec(t, "DROP INDEX "+t9Idx("px_num_2")+"_full")
	e.exec(t, t9Index("px_num_2", false))
	e.exec(t, "ANALYZE records")
	e.w("")
	e.w("| Fixture | Partial: reads %s | Full: reads %s_full | Partial page plan | Full page plan | Same index choice |", t9Idx("px_num_2"), t9Idx("px_num_2"))
	e.w("| --- | --- | --- | --- | --- | --- |")
	notChosen := 0
	for i, f := range fixtures {
		p := t9Reads(part[i].pagePlan, t9Idx("px_num_2"))
		fl := t9Reads(full[i].pagePlan, t9Idx("px_num_2")+"_full")
		ps := part[i].pageShape
		fs := strings.ReplaceAll(full[i].pageShape, t9Idx("px_num_2")+"_full", t9Idx("px_num_2"))
		sameChoice := p == fl
		if fl && !p {
			notChosen++
		}
		e.w("| %s | %v | %v | %s | %s | %v |", f.name, p, fl, ps, fs, sameChoice)
	}
	plans = append(plans, fullPlans...)
	if notChosen == 0 {
		verdicts = append(verdicts, "- **U1 (partial index matched as the full one):** holds: the partial index is read wherever the full index is.")
	} else {
		verdicts = append(verdicts, fmt.Sprintf("- **U1: STOP. The partial index is not chosen in %d of %d fixtures where the full index is.** A3-1 changes; send to the Solution Architect.", notChosen, len(fixtures)))
		t.Errorf("U1: partial slot index not chosen in %d fixtures", notChosen)
	}
	verdicts = append(verdicts, t9Band("Cell 5, the 11 pk fixtures on the partial slot index", c5, "11 / 11 at 150 ms", "**miss**"))

	// ---- cell 6, U5 ----
	e.w("")
	e.w("### Cell 6, U5: the requester / assignee / shared branch only (heavy requesters), partial slot index (line 150 ms)")
	e.w("")
	e.w("%s", spHead)
	var c6 []t9Score
	for _, f := range []struct{ name, v string }{{"anti-correlated 2% (pk 40)", "40"}, {"broad 50% (pk 3)", "3"}} {
		r := e.cell(t, clients, d, "requesters "+f.name, e.requesters, spPK(f.v), &plans)
		e.w("%s", r.row(fiListTargetMS))
		c6 = append(c6, t9Score{r.label, r.p95, fiListTargetMS})
	}
	verdicts = append(verdicts, t9Band("U5, non-group ACL branch (P3-36 \"mine\"; ADR-010's region shape is not in this fixture)", c6, "holds at 150 ms", "**miss**"))

	ctlA2 := e.cell(t, clients, d, "control after: agent list, no filter", e.agents, "", &plans)
	ctlN2 := e.cell(t, clients, d, "control after: admin list, no filter", admin, "", &plans)
	e.w("")
	e.w("Control after: ACL p95 %.1f / no ACL p95 %.1f", ctlA2.p95, ctlN2.p95)
	e.floorGate(t, clients, "after")
	e.w("")
	e.w("### Verdicts (A1-8 rule: within 10%% of the line is provisional)")
	e.w("")
	for _, v := range verdicts {
		e.w("%s", v)
	}
	e.writePlans(t, "t9", "TICK-1214 T9 plans", plans)
}
