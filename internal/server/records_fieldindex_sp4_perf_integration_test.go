//go:build integration && perf

// Phase "sp4", TICK-1213 (ADR-006-A3 §3 SP-4, condition §9.1): the slot order
// key px_list_at (P-1), the plain partial index (P-2), the shape rule (P-3)
// and RFC-025 §7 lines 1a (insert, 1 promoted field) and 3 (delete), on the
// TICK-1205 harness (800k seed, 400k type, 8 clients, real handler, ACL and
// RLS, the churned heap). Scratch DDL only, dropped at the end; nothing here
// is a migration.
//
// The A3 form, mirrored in scratch DDL (A3-1 rev 3 plus P-1 and P-2):
//   - five slots px_num_1, px_num_2 (double precision), px_text_1, px_text_2
//     (text COLLATE "C"), px_ts_1 (timestamptz), plus px_list_at timestamptz;
//     CREATE STATISTICS (mcv) on (tenant_id, entity_definition_id, slot).
//   - per slot, the group index (tenant_id, entity_definition_id, px_<s>,
//     assignment_group_id, px_list_at DESC, id DESC) and the plain index
//     (tenant_id, entity_definition_id, px_<s>, px_list_at DESC, id DESC),
//     both WHERE px_<s> IS NOT NULL.
//   - the field-to-slot map is the scratch table sp4_slot_map; a BEFORE
//     INSERT OR UPDATE OF data, updated_at trigger fills each mapped slot in
//     backfilling or ready with record_field_coerce, then sets px_list_at :=
//     NEW.updated_at when any px_* is non-NULL, else NULL. The sweep (A3-5
//     step 3) sets px_list_at itself (its UPDATE names neither column).
//   - the list page orders by px_list_at for the updated_at sort
//     (store.ListQuery.OrderKey through WithListQuery; production never
//     sets it), the filter is the slot predicate (WithListIndexTerm), and the
//     per-group merge splits the ACL's group branch into one arm per group.
//
// Slots: score -> px_num_1, pk -> px_num_2, tier -> px_text_1, zone ->
// px_text_2, opened -> px_ts_1. For the read cells only (after the write
// run), age -> px_num_3: 10,000 x the percent rank of updated_at at the
// fixture, so age < 3000 is the oldest 30% (anti-correlated with the sort).
//
// Write cells (d): D7 n is n of (score, tier, opened, zone, b2) flagged with
// side rows and the slot trigger disabled; slot n is the same n flagged and
// mapped, the trigger on and px_list_at maintained, with the group index
// only ("group") or the group and plain indexes ("group + plain"). The
// delete runs as nava_app in the tenant transaction through a scratch
// DELETE grant and policy (the product has no delete path; the D4 BEFORE
// DELETE purge runs), on records that nothing else references.
//
// Env: NAVA_PERF_LIST_SECONDS (20) per list cell, NAVA_PERF_SLOT_WRITE_SECONDS
// (30) per write cell, NAVA_PERF_SLOT_LIVE_SECONDS (60) per live-mix window,
// NAVA_PERF_SP4_REPS (3) write repetitions, NAVA_PERF_SP4_DELETES (800)
// delete targets per client per delete cell, NAVA_PERF_SP4_AV_WAIT (300)
// seconds to wait for autovacuum after the promotion sweep,
// NAVA_PERF_SLOT_COPIES (4) copies for S-b3. NAVA_PERF_SP4_QUICK=1 is a
// harness smoke (short cells, one rep, fewer read cells): never scored.

package server_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// sp4Slots is A3-1's slot set.
func sp4Slots() []slCol {
	return []slCol{
		{"px_num_1", "double precision", "num"}, {"px_num_2", "double precision", "num"},
		{"px_text_1", `text COLLATE "C"`, "text"}, {"px_text_2", `text COLLATE "C"`, "text"},
		{"px_ts_1", "timestamptz", "ts"},
	}
}

// sp4Age is the read cells' extra slot (anti-correlated fixture).
func sp4Age() slCol { return slCol{"px_num_3", "double precision", "num"} }

func sp4Fields() map[string]string {
	return map[string]string{"score": "px_num_1", "pk": "px_num_2", "tier": "px_text_1", "zone": "px_text_2", "opened": "px_ts_1"}
}

func sp4VTs() map[string]string {
	return map[string]string{"score": "num", "pk": "num", "tier": "text", "zone": "text", "opened": "ts", "age": "num"}
}

func sp4Grp(col string) string   { return "sp4_" + col + "_grp" }
func sp4Plain(col string) string { return "sp4_" + col + "_plain" }

func sp4GrpDDL(col string, conc bool) string {
	c := ""
	if conc {
		c = "CONCURRENTLY "
	}
	return fmt.Sprintf("CREATE INDEX %s%s ON records (tenant_id, entity_definition_id, %s, assignment_group_id, px_list_at DESC, id DESC) WHERE %s IS NOT NULL", c, sp4Grp(col), col, col)
}

func sp4PlainDDL(col string, conc bool) string {
	c := ""
	if conc {
		c = "CONCURRENTLY "
	}
	return fmt.Sprintf("CREATE INDEX %s%s ON records (tenant_id, entity_definition_id, %s, px_list_at DESC, id DESC) WHERE %s IS NOT NULL", c, sp4Plain(col), col, col)
}

// sp4Any is "any px_* of the row is non-NULL" over cols, on prefix (NEW. or r.).
func sp4Any(cols []slCol, prefix string) string {
	var p []string
	for _, c := range cols {
		p = append(p, prefix+c.col+" IS NOT NULL")
	}
	return "(" + strings.Join(p, " OR ") + ")"
}

// sp4FuncSQL is the scratch A3-4 trigger function with P-1's order key.
func sp4FuncSQL(cols []slCol) string {
	var b strings.Builder
	b.WriteString(`CREATE OR REPLACE FUNCTION sp4_slot_sync() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER
    SET search_path = pg_catalog, public
AS $f$
DECLARE
    m record;
    v jsonb;
BEGIN
    FOR m IN
        SELECT s.col, s.field_key FROM sp4_slot_map s
        WHERE s.tenant_id = NEW.tenant_id AND s.entity_definition_id = NEW.entity_definition_id
          AND s.state IN ('backfilling', 'ready')
    LOOP
        v := NEW.data -> m.field_key;
        CASE m.col
`)
	for _, c := range cols {
		fmt.Fprintf(&b, "        WHEN '%s' THEN NEW.%s := (SELECT c.value_%s FROM record_field_coerce(v, '%s') c ORDER BY c.ord LIMIT 1);\n", c.col, c.col, c.vt, c.vt)
	}
	fmt.Fprintf(&b, `        ELSE NULL;
        END CASE;
    END LOOP;
    NEW.px_list_at := CASE WHEN %s THEN NEW.updated_at END;
    RETURN NEW;
END
$f$`, sp4Any(cols, "NEW."))
	return b.String()
}

// sp4Sweep is A3-5 step 3 (promote) or demote step 5 for one type: batches of
// 1,000 by id keyset, each its own transaction on conn, pausing between
// batches. value is the slot's new value expression over r (NULL to demote);
// px_list_at follows the row's slots after the SET. It returns each batch's
// duration.
func (e *fiEnv) sp4Sweep(t *testing.T, conn *pgx.Conn, cols []slCol, col, value string, pause time.Duration) []time.Duration {
	t.Helper()
	ctx := t.Context()
	var others []slCol
	for _, c := range cols {
		if c.col != col {
			others = append(others, c)
		}
	}
	filled := "(" + value + ") IS NOT NULL"
	if len(others) > 0 {
		filled += " OR " + sp4Any(others, "r.")
	}
	upd := fmt.Sprintf(`UPDATE records r SET %s = %s, px_list_at = CASE WHEN %s THEN r.updated_at END WHERE r.tenant_id = $1 AND r.id = ANY($2)`, col, value, filled)
	var out []time.Duration
	last := uuid.Nil
	for {
		t0 := time.Now()
		rows, err := conn.Query(ctx, `SELECT id FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND id > $3 ORDER BY id LIMIT 1000`, e.large.id, e.largeDef, last)
		if err != nil {
			t.Fatal(err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) == 0 {
			return out
		}
		if _, err := conn.Exec(ctx, upd, e.large.id, ids); err != nil {
			t.Fatalf("sweep %s: %v", col, err)
		}
		out = append(out, time.Since(t0))
		last = ids[len(ids)-1]
		time.Sleep(pause)
	}
}

func sp4Coerce(f string) string {
	vt := sp4VTs()[f]
	return fmt.Sprintf("(SELECT c.value_%s FROM record_field_coerce(r.data -> '%s', '%s') c ORDER BY c.ord LIMIT 1)", vt, f, vt)
}

// sp4Sampled runs fn while sampling, every 2 ms, the relation locks conn's
// backend holds on records (not its tuple locks: a row lock waited on is a
// tuple ExclusiveLock with relation set) and the backends waiting on a lock.
func (e *fiEnv) sp4Sampled(t *testing.T, label string, conn *pgx.Conn, fn func()) slDDL {
	t.Helper()
	ctx := t.Context()
	smp := e.superConn(t)
	var pid int
	if err := conn.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	r := slDDL{label: label, modes: map[string][2]time.Time{}}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		last := time.Now()
		for {
			select {
			case <-stop:
				return
			default:
			}
			var modes string
			var waiting bool
			var blocked int
			if err := smp.QueryRow(ctx, `SELECT coalesce((SELECT string_agg(DISTINCT mode, ',') FROM pg_locks WHERE pid = $1 AND locktype = 'relation' AND relation = 'records'::regclass AND granted), ''),
				EXISTS (SELECT 1 FROM pg_locks WHERE pid = $1 AND NOT granted),
				(SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND pid <> $1)::int`, pid).Scan(&modes, &waiting, &blocked); err != nil {
				return
			}
			now := time.Now()
			r.samples++
			for _, m := range strings.Split(modes, ",") {
				if m == "" {
					continue
				}
				sp, ok := r.modes[m]
				if !ok {
					sp[0] = now
				}
				sp[1] = now
				r.modes[m] = sp
			}
			if waiting {
				r.waited += now.Sub(last)
			}
			if blocked > 0 {
				r.blockedTime += now.Sub(last)
				r.blockedMax = max(r.blockedMax, blocked)
			}
			last = now
			time.Sleep(2 * time.Millisecond)
		}
	}()
	time.Sleep(20 * time.Millisecond)
	r.start = time.Now()
	fn()
	r.end = time.Now()
	close(stop)
	wg.Wait()
	return r
}

// sp4StrongestLock is the strongest lock mode d held, for the ROW EXCLUSIVE line.
func sp4StrongestLock(d slDDL) string {
	order := []string{"AccessShareLock", "RowShareLock", "RowExclusiveLock", "ShareUpdateExclusiveLock", "ShareLock", "ShareRowExclusiveLock", "ExclusiveLock", "AccessExclusiveLock"}
	best := -1
	for m := range d.modes {
		if i := slices.Index(order, m); i > best {
			best = i
		}
	}
	if best < 0 {
		return "none sampled"
	}
	return order[best]
}

// sp4DeleteRun deletes ids (one slice per client) as nava_app, one record per
// tenant transaction, until each client's slice is used up or d passes.
func (e *fiEnv) sp4DeleteRun(t *testing.T, d time.Duration, ids [][]uuid.UUID) ([]time.Duration, int64) {
	return e.sp4DeleteRunLog(t, d, ids, nil)
}

// sp4DeleteRunLog is sp4DeleteRun that also records each op's start and
// duration in log when log is not nil (the E3-2 diagnostic).
func (e *fiEnv) sp4DeleteRunLog(t *testing.T, d time.Duration, ids [][]uuid.UUID, log *sp4OpLog) ([]time.Duration, int64) {
	t.Helper()
	var (
		mu   sync.Mutex
		lat  []time.Duration
		errs atomic.Int64
		wg   sync.WaitGroup
	)
	deadline := time.Now().Add(d)
	actor := e.tokens["admin-large"].PrincipalID
	for c := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var local []time.Duration
			for _, id := range ids[c] {
				if !time.Now().Before(deadline) {
					break
				}
				t0 := time.Now()
				err := tenancy.InTenantTx(t.Context(), e.pool, e.large.id, func(tx pgx.Tx) error {
					var v int64
					if err := tx.QueryRow(t.Context(), `DELETE FROM records WHERE tenant_id = $1 AND id = $2 RETURNING version`, e.large.id, id).Scan(&v); err != nil {
						return err
					}
					// The audit commit check (CI-A2) holds every records write
					// to an entry in its transaction: a delete path would
					// write this one through audit.Append, as the pipeline does.
					_, err := audit.Append(t.Context(), tx, audit.Entry{Domain: audit.DomainRecord, Action: audit.ActionDelete, SubjectType: audit.SubjectRecord,
						SubjectID: id, EntityDefinitionID: &e.largeDef, VersionBefore: &v, Actor: audit.Actor{PrincipalID: &actor}, Source: audit.SourceUser})
					return err
				})
				el := time.Since(t0)
				if err != nil {
					if errs.Add(1) == 1 {
						t.Logf("sp4 delete: %v", err)
					}
					continue
				}
				local = append(local, el)
				log.add(t0, el)
			}
			mu.Lock()
			lat = append(lat, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return lat, errs.Load()
}

// sp4Line scores v against a line: a ratio that must be >= line (ge) or <=
// line. Within 10% of the line either way is provisional (A1-8).
func sp4Line(v, line float64, ge bool) string {
	ok := v <= line
	if ge {
		ok = v >= line
	}
	s := "pass"
	if !ok {
		s = "**fail**"
	}
	if v >= 0.9*line && v <= 1.1*line {
		s += " (provisional)"
	}
	return s
}

// sp4Shape reads a page plan: slot-index scans, the most rows one of them
// read, the most rows any other records index or seq scan read, and the
// largest full-Sort input.
func sp4Shape(plan string, slotIdx []string) (scans int, maxSlot, maxOther, maxSort int64) {
	ns := slNodes(plan)
	for i, n := range ns {
		switch {
		case slices.Contains(slotIdx, n.index):
			scans++
			maxSlot = max(maxSlot, n.rows)
		case strings.HasPrefix(n.index, "records_") || (n.index == "" && n.kind == "Seq Scan"):
			maxOther = max(maxOther, n.rows)
		}
		if n.kind == "Sort" {
			for _, c := range ns[i+1:] {
				if c.depth > n.depth {
					maxSort = max(maxSort, c.rows)
					break
				}
			}
		}
	}
	return scans, maxSlot, maxOther, maxSort
}

// sp4Read is one scored read cell pair (compiled and per-group merge) or a
// single no-ACL cell.
type sp4Read struct {
	set, name, agent string
	groups           int
	equality         bool
	est              int64 // planner rows for the slot predicate in the visible groups
	compiled, merge  *spCell
	cShape, mShape   [4]int64
}

func (e *fiEnv) sp4(t *testing.T, clients int) {
	t.Helper()
	ctx := t.Context()
	quick := os.Getenv("NAVA_PERF_SP4_QUICK") == "1"
	listD := time.Duration(perfEnvInt("NAVA_PERF_LIST_SECONDS", 20)) * time.Second
	writeD := time.Duration(perfEnvInt("NAVA_PERF_SLOT_WRITE_SECONDS", 30)) * time.Second
	liveD := time.Duration(perfEnvInt("NAVA_PERF_SLOT_LIVE_SECONDS", 60)) * time.Second
	// NAVA_PERF_SP4_DIAG=1 is ADR-006-E3 E3-2's diagnostic window: after the
	// fixture and (a), only the delete and the promoted-field update (2a),
	// 5 alternating reps per arm by default, every op timestamped, a 250 ms
	// server sampler; then the phase ends (no (b), (c) or (e)). Recorded,
	// never scored.
	diag := os.Getenv("NAVA_PERF_SP4_DIAG") == "1"
	defReps := 3
	if diag {
		defReps = 5
	}
	reps := perfEnvInt("NAVA_PERF_SP4_REPS", defReps)
	perDel := perfEnvInt("NAVA_PERF_SP4_DELETES", 800)
	avWait := time.Duration(perfEnvInt("NAVA_PERF_SP4_AV_WAIT", 300)) * time.Second
	if quick {
		listD, writeD, liveD, reps, perDel, avWait = 3*time.Second, 3*time.Second, 5*time.Second, 1, 50, 5*time.Second
	}
	a6, a50 := e.tokens["agent-1"], e.tokens["a50-1"]
	e.w("")
	e.w("## TICK-1213 SP-4: slot order key (P-1), plain index (P-2), shape rule (P-3), §7 lines 1a and 3; %d clients, lists %s per cell, writes %s per cell, %d reps, work_mem %s",
		clients, listD, writeD, reps, e.scalar(t, "current_setting('work_mem')"))
	if diag {
		e.w("")
		e.w("**NAVA_PERF_SP4_DIAG=1: ADR-006-E3 E3-2 diagnostic window (delete and 2a only). Recorded, never scored.**")
	}
	if quick {
		e.w("")
		e.w("**NAVA_PERF_SP4_QUICK=1: harness smoke, never scored.**")
	}
	e.w("")
	e.w("- autovacuum: %s", e.scalar(t, `SELECT string_agg(name || '=' || setting, ', ' ORDER BY name) FROM pg_settings WHERE name IN ('autovacuum', 'autovacuum_naptime', 'autovacuum_vacuum_scale_factor', 'checkpoint_timeout', 'max_wal_size', 'full_page_writes', 'wal_compression')`))
	t0 := time.Now()

	// ---- fixture: TICK-1205's pk, plus age, written into data ----
	e.largeFieldsTo(t, fiWriteFields())
	e.exec(t, `CREATE TABLE sp4_rec AS SELECT r.id, r.updated_at,
			`+spVisible+` AS v6,
			`+strings.NewReplacer("$3", "$5", "$4", "$6").Replace(spVisible)+` AS v50,
			(('x' || substr(md5(r.id::text || 'sp'), 1, 7))::bit(28)::int) AS k,
			NULL::float8 AS v,
			round((10000 * percent_rank() OVER (ORDER BY r.updated_at, r.id))::numeric, 2)::float8 AS age,
			false AS referenced
		FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2`,
		e.large.id, e.largeDef, a6.PrincipalID, a6.Groups, a50.PrincipalID, a50.Groups)
	t.Cleanup(func() { _, _ = e.super.Exec(context.Background(), "DROP TABLE IF EXISTS sp4_rec") })
	e.exec(t, `UPDATE sp4_rec SET v = 40 WHERE id IN (SELECT id FROM sp4_rec ORDER BY updated_at, id LIMIT 8000)`)
	e.exec(t, `UPDATE sp4_rec s SET v = CASE WHEN x.rn <= 26593 THEN 10 WHEN x.rn <= 26593 + 20993 THEN 20 ELSE 30 END
		FROM (SELECT id, row_number() OVER (ORDER BY k, id) AS rn FROM sp4_rec WHERE v IS NULL AND NOT v6 AND NOT v50) x
		WHERE s.id = x.id AND x.rn <= 26593 + 20993 + 19999`)
	e.exec(t, `UPDATE sp4_rec s SET v = 20 FROM (SELECT id, row_number() OVER (ORDER BY k, id) AS rn FROM sp4_rec WHERE v IS NULL AND v6) x
		WHERE s.id = x.id AND x.rn <= 494`)
	e.exec(t, `UPDATE sp4_rec s SET v = CASE WHEN x.rn <= 200000 THEN 3 ELSE 4 END
		FROM (SELECT id, row_number() OVER (ORDER BY k, id) AS rn FROM sp4_rec WHERE v IS NULL) x WHERE s.id = x.id`)
	e.exec(t, "CREATE INDEX ON sp4_rec (id)")
	// Delete targets must be referenced by nothing but the side tables (the
	// D4 purge clears those).
	frows, err := e.super.Query(ctx, `SELECT c.conrelid::regclass::text, a.attname FROM pg_constraint c
		CROSS JOIN LATERAL unnest(c.conkey, c.confkey) AS k(ck, fk)
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.ck
		JOIN pg_attribute f ON f.attrelid = c.confrelid AND f.attnum = k.fk
		WHERE c.contype = 'f' AND c.confrelid = 'records'::regclass AND f.attname = 'id' AND c.conrelid::regclass::text NOT LIKE 'rfv\_%'`)
	if err != nil {
		t.Fatal(err)
	}
	type fk struct{ tbl, col string }
	fks, err := pgx.CollectRows(frows, func(r pgx.CollectableRow) (fk, error) {
		var x fk
		return x, r.Scan(&x.tbl, &x.col)
	})
	if err != nil {
		t.Fatal(err)
	}
	var fkNames []string
	for _, f := range fks {
		fkNames = append(fkNames, f.tbl+"."+f.col)
		e.exec(t, fmt.Sprintf(`UPDATE sp4_rec s SET referenced = true WHERE EXISTS (SELECT 1 FROM %s x WHERE x.%s = s.id)`, pgx.Identifier{f.tbl}.Sanitize(), pgx.Identifier{f.col}.Sanitize()))
	}
	e.exec(t, "ANALYZE sp4_rec")
	e.w("- pk fixture (value: records, visible to a6 / a50): %s", e.scalar(t, `SELECT string_agg(v || ': ' || n || ', ' || n6 || ' / ' || n50, '; ' ORDER BY v)
		FROM (SELECT v, count(*) n, count(*) FILTER (WHERE v6) n6, count(*) FILTER (WHERE v50) n50 FROM sp4_rec GROUP BY v) x`))
	e.w("- foreign keys to records.id outside the side tables: %v; large-type records referenced by one: %s", fkNames, e.scalar(t, `SELECT count(*) FROM sp4_rec WHERE referenced`))
	e.exec(t, "SET session_replication_role = replica")
	e.exec(t, `UPDATE records r SET data = r.data || jsonb_build_object('pk', s.v, 'age', s.age) FROM sp4_rec s WHERE r.tenant_id = $1 AND r.id = s.id`, e.large.id)
	e.exec(t, "SET session_replication_role = origin")
	for _, f := range []string{"pk", "age"} {
		e.exec(t, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version)
			VALUES ($1, gen_random_uuid(), $2, $3, 'num', 'ready', 100, 1)`, e.large.id, e.largeDef, f)
	}
	e.exec(t, "VACUUM FULL records")
	e.exec(t, "VACUUM (ANALYZE) records")
	e.exec(t, "CHECKPOINT")

	// Targets, all pk 4 (no read cell filters on it) and unreferenced.
	rows, err := e.super.Query(ctx, `SELECT id FROM sp4_rec WHERE v = 4 AND NOT referenced ORDER BY md5(id::text || 'sp4')`)
	if err != nil {
		t.Fatal(err)
	}
	pool4, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	take := func(per int) [][]uuid.UUID {
		var out [][]uuid.UUID
		for c := 0; c < clients; c++ {
			if len(pool4) < per {
				t.Fatalf("sp4: target pool exhausted (%d left, %d wanted)", len(pool4), per)
			}
			out = append(out, pool4[:per])
			pool4 = pool4[per:]
		}
		return out
	}
	flat := func(s [][]uuid.UUID) []uuid.UUID { return slices.Concat(s...) }
	live := [3][][]uuid.UUID{take(500), take(500), take(500)}
	tD7, tSlot := take(200), take(200)
	type armKey struct {
		arm string
		rep int
	}
	arms := []string{"D7", "group", "group + plain"}
	del := map[armKey][][]uuid.UUID{}
	for r := 1; r <= reps; r++ {
		for _, a := range arms {
			del[armKey{a, r}] = take(perDel)
		}
	}
	ver := &slVer{v: map[uuid.UUID]int64{}}
	creates := e.fiCreateReqs(t)
	sl := &slState{}
	e.h = e.handlerWith(t, server.WithListIndexTerm(sl.term), server.WithListQuery(sl.query))
	e.w("- fixture (pk and age into data, VACUUM FULL, targets) in %s; records: %s; %d unreferenced pk-4 records left over", time.Since(t0).Round(time.Second),
		e.scalar(t, `SELECT pg_size_pretty(pg_table_size('records')) || ' heap, ' || pg_size_pretty(pg_indexes_size('records')) || ' indexes, ' || (SELECT count(*) FROM pg_indexes WHERE tablename = 'records') || ' indexes'`), len(pool4))
	e.floorGate(t, clients, "before")
	ctlA := e.cell(t, clients, listD, "control: a6, no filter", []string{"agent-1"}, "", new([]string))
	ctlN := e.cell(t, clients, listD, "control: admin, no filter", []string{"admin-large"}, "", new([]string))
	e.w("- no-filter control before: a6 p95 %.1f ms, admin p95 %.1f ms (P3-36 gate: <= 1.1 x 73 = 80.3 ms)", ctlA.p95, ctlN.p95)

	// ---- (a) DDL ----
	e.w("")
	e.w("### (a) DDL: five slots and px_list_at, the BEFORE trigger, group and plain index per slot (alone, no live mix)")
	e.w("")
	cols := sp4Slots()
	var add []string
	for _, c := range cols {
		add = append(add, "ADD COLUMN "+c.col+" "+c.sqlType)
	}
	add = append(add, "ADD COLUMN px_list_at timestamptz")
	e.exec(t, `CREATE TABLE sp4_slot_map (tenant_id uuid NOT NULL, entity_definition_id uuid NOT NULL, col text NOT NULL,
		field_key text NOT NULL, value_type text NOT NULL, state text NOT NULL, PRIMARY KEY (tenant_id, entity_definition_id, col))`)
	e.exec(t, "GRANT SELECT ON sp4_slot_map TO nava_app, nava_worker")
	t.Cleanup(func() {
		c := context.Background()
		_, _ = e.super.Exec(c, "DROP POLICY IF EXISTS sp4_records_delete ON records")
		_, _ = e.super.Exec(c, "REVOKE DELETE ON records FROM nava_app")
		_, _ = e.super.Exec(c, "DROP TRIGGER IF EXISTS sp4_slot_sync ON records")
		_, _ = e.super.Exec(c, "DROP FUNCTION IF EXISTS sp4_slot_sync()")
		_, _ = e.super.Exec(c, "DROP TABLE IF EXISTS sp4_slot_map")
		for _, s := range append(sp4Slots(), sp4Age()) {
			_, _ = e.super.Exec(c, "ALTER TABLE records DROP COLUMN IF EXISTS "+s.col)
		}
		_, _ = e.super.Exec(c, "ALTER TABLE records DROP COLUMN IF EXISTS px_list_at")
	})
	var ddls []slDDL
	ddls = append(ddls, e.ddl(t, "ALTER TABLE records ADD COLUMN x 6 (five slots and px_list_at, one statement)", "ALTER TABLE records "+strings.Join(add, ", ")))
	for _, c := range cols {
		ddls = append(ddls, e.ddl(t, "CREATE STATISTICS (mcv) "+c.col, fmt.Sprintf("CREATE STATISTICS sp4_%s_stx (mcv) ON tenant_id, entity_definition_id, %s FROM records", c.col, c.col)))
	}
	e.exec(t, sp4FuncSQL(cols))
	ddls = append(ddls, e.ddl(t, "CREATE TRIGGER sp4_slot_sync (BEFORE INSERT OR UPDATE OF data, updated_at)",
		"CREATE TRIGGER sp4_slot_sync BEFORE INSERT OR UPDATE OF data, updated_at ON records FOR EACH ROW EXECUTE FUNCTION sp4_slot_sync()"))
	for _, c := range cols {
		ddls = append(ddls, e.ddl(t, "CREATE INDEX CONCURRENTLY "+sp4Grp(c.col)+" (all NULL)", sp4GrpDDL(c.col, true)))
		ddls = append(ddls, e.ddl(t, "CREATE INDEX CONCURRENTLY "+sp4Plain(c.col)+" (all NULL)", sp4PlainDDL(c.col, true)))
	}
	e.w("%s", slDDLHead)
	for _, d := range ddls {
		e.w("%s", e.ddlRow(d, nil))
	}
	// Promote all five (the sweep, alone, no pause): the heap churns as A3-5
	// churns it.
	sw := e.superConn(t)
	e.w("")
	e.w("| Promotion sweep (alone, no pause) | Duration | Batches | Batch p50 / p95 ms | WAL | n_dead_tup after |\n| --- | --- | --- | --- | --- | --- |")
	for _, f := range []string{"score", "pk", "tier", "zone", "opened"} {
		col := sp4Fields()[f]
		e.exec(t, `INSERT INTO sp4_slot_map VALUES ($1, $2, $3, $4, $5, 'backfilling')`, e.large.id, e.largeDef, col, f, sp4VTs()[f])
		s0 := e.slStats(t)
		bs := time.Now()
		b := e.sp4Sweep(t, sw, cols, col, sp4Coerce(f), 0)
		e.exec(t, `UPDATE sp4_slot_map SET state = 'ready' WHERE entity_definition_id = $1 AND col = $2`, e.largeDef, col)
		e.w("| %s -> %s | %s | %d | %.0f / %.0f | %s | %s |", f, col, time.Since(bs).Round(time.Second), len(b), pct(b, .5), pct(b, .95), slBytes(e.walSince(t, s0.lsn)),
			e.scalar(t, `SELECT n_dead_tup FROM pg_stat_user_tables WHERE relid = 'records'::regclass`))
	}
	vac := e.timed(t, "VACUUM (ANALYZE) records")
	e.w("")
	e.w("- VACUUM (ANALYZE) after the sweeps (what autovacuum would do; no VACUUM FULL): %s", vac.Round(time.Second))
	e.w("- sizes: records %s; slot indexes: %s", e.scalar(t, `SELECT pg_size_pretty(pg_table_size('records')) || ' heap, ' || pg_size_pretty(pg_indexes_size('records')) || ' indexes'`),
		e.scalar(t, `SELECT string_agg(c.relname || ' ' || pg_size_pretty(pg_relation_size(c.oid)), ', ' ORDER BY c.relname) FROM pg_class c WHERE c.relname LIKE 'sp4\_px\_%'`))
	e.w("- px_list_at check after the sweeps (CI-4 style, want 0): %s", e.scalar(t,
		`SELECT count(*) FROM records r WHERE r.px_list_at IS DISTINCT FROM CASE WHEN `+sp4Any(cols, "r.")+` THEN r.updated_at END`))

	// ---- (d) the ABAB write run ----
	e.w("")
	e.w("### (d) ABAB write run: D7 vs slot (group only) vs slot (group + plain), %d reps, %s per cell, %d clients", reps, writeD, clients)
	e.w("")
	e.w("D7 n: n of (score, tier, opened, zone, b2) flagged with side rows, no slot, slot trigger disabled. Slot n: the same n flagged and mapped, trigger on, px_list_at maintained. Updates and the delete run with n = 1 (score), the same as line 1a. Update and delete targets of a slot arm carry exactly their n slot values and px_list_at; D7 targets carry none. The delete is as nava_app, one record per tenant transaction (scratch grant and policy), on %d targets per client per cell (the cell ends when they run out).", perDel)
	e.w("")
	e.exec(t, "GRANT DELETE ON records TO nava_app")
	e.exec(t, `CREATE POLICY sp4_records_delete ON records FOR DELETE TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)`)
	// Target slot values: D7 none; slot arms score only.
	var nulls []string
	for _, c := range cols {
		nulls = append(nulls, c.col+" = NULL")
	}
	var slotTargets, d7Targets []uuid.UUID
	slotTargets = append(slotTargets, flat(tSlot)...)
	d7Targets = append(d7Targets, flat(tD7)...)
	for r := 1; r <= reps; r++ {
		d7Targets = append(d7Targets, flat(del[armKey{"D7", r}])...)
		slotTargets = append(slotTargets, flat(del[armKey{"group", r}])...)
		slotTargets = append(slotTargets, flat(del[armKey{"group + plain", r}])...)
	}
	e.exec(t, `UPDATE records SET `+strings.Join(nulls, ", ")+`, px_list_at = NULL WHERE tenant_id = $1 AND id = ANY($2)`, e.large.id, slices.Concat(d7Targets, slotTargets))
	e.exec(t, `UPDATE records r SET px_num_1 = `+sp4Coerce("score")+`, px_list_at = r.updated_at WHERE r.tenant_id = $1 AND r.id = ANY($2)`, e.large.id, slotTargets)
	e.exec(t, "VACUUM (ANALYZE) records")
	plainBuilt := true
	setPlain := func(want bool) {
		if want == plainBuilt {
			return
		}
		for _, c := range cols {
			if want {
				e.exec(t, sp4PlainDDL(c.col, false))
			} else {
				e.exec(t, "DROP INDEX "+sp4Plain(c.col))
			}
		}
		plainBuilt = want
		e.exec(t, "ANALYZE records")
	}
	type wKey struct {
		arm, op string
	}
	res := map[wKey][]slWrite{}
	sets := map[int][]string{1: {"score"}, 3: {"score", "tier", "opened"}}
	config := func(arm string, n int) {
		e.exec(t, `UPDATE record_index_fields SET state = CASE WHEN field_key = ANY($2) THEN 'ready' ELSE 'removing' END
			WHERE entity_definition_id = $1 AND field_key = ANY($3)`, e.largeDef, sets[n], fiWriteFields())
		var mapped []string
		if arm != "D7" {
			for _, f := range sets[n] {
				mapped = append(mapped, sp4Fields()[f])
			}
		}
		e.exec(t, `UPDATE sp4_slot_map SET state = CASE WHEN col = ANY($2) THEN 'ready' ELSE 'removing' END WHERE entity_definition_id = $1`, e.largeDef, mapped)
		if arm == "D7" {
			e.exec(t, "ALTER TABLE records DISABLE TRIGGER sp4_slot_sync")
		} else {
			e.exec(t, "ALTER TABLE records ENABLE TRIGGER sp4_slot_sync")
		}
	}
	measure := func(arm string, rep int, op string, fn func() ([]time.Duration, int64, int)) {
		w := e.slMeasure(t, fmt.Sprintf("%s (rep %d)", arm, rep), op, writeD, fn)
		res[wKey{arm, op}] = append(res[wKey{arm, op}], w)
		e.w("%s", w.row())
	}
	insert := func(arm string, rep, n int) {
		config(arm, n)
		sc := perfScenario{name: fmt.Sprintf("create, %s %d", arm, n), kind: "create", tenant: "large", reqs: creates}
		measure(arm, rep, fmt.Sprintf("insert, %d promoted", n), func() ([]time.Duration, int64, int) {
			r := e.run(t, sc, clients, writeD)
			return r.lat, r.errs, min(50, len(creates)) + 1
		})
	}
	var dg *sp4Diag
	if diag {
		dg = e.sp4DiagStart(t)
	}
	runArm := func(arm string, rep int) {
		setPlain(arm == "group + plain")
		if diag {
			time.Sleep(slStatsWait)
			targets := tSlot
			if arm == "D7" {
				targets = tD7
			}
			config(arm, 1)
			dg.cell(t, e, arm, rep, "delete", writeD, func(log *sp4OpLog) ([]time.Duration, int64, int) {
				l, er := e.sp4DeleteRunLog(t, writeD, del[armKey{arm, rep}], log)
				return l, er, 0
			})
			dg.cell(t, e, arm, rep, "update promoted field (score)", writeD, func(log *sp4OpLog) ([]time.Duration, int64, int) {
				l, er := e.sp4PatchRunLog(t, writeD, targets, ver, func(v int) string { return fmt.Sprintf(`{"data": {"score": %d.75}}`, (v*7919)%10000) }, log)
				return l, er, 0
			})
			return
		}
		time.Sleep(slStatsWait)
		targets := tSlot
		if arm == "D7" {
			targets = tD7
		}
		insert(arm, rep, 1)
		measure(arm, rep, "update promoted field (score)", func() ([]time.Duration, int64, int) {
			l, er := e.patchRun(t, writeD, targets, ver, func(v int) string { return fmt.Sprintf(`{"data": {"score": %d.75}}`, (v*7919)%10000) })
			return l, er, 0
		})
		measure(arm, rep, "update unrelated field (b001)", func() ([]time.Duration, int64, int) {
			l, er := e.patchRun(t, writeD, targets, ver, func(v int) string { return fmt.Sprintf(`{"data": {"b001": %t}}`, v%2 == 0) })
			return l, er, 0
		})
		measure(arm, rep, "delete", func() ([]time.Duration, int64, int) {
			l, er := e.sp4DeleteRun(t, writeD, del[armKey{arm, rep}])
			return l, er, 0
		})
		insert(arm, rep, 3)
	}
	e.w("%s", slWriteHead)
	for r := 1; r <= reps; r++ {
		order := arms
		if r%2 == 0 {
			order = []string{"group + plain", "group", "D7"}
		}
		for _, a := range order {
			runArm(a, r)
		}
	}
	e.exec(t, "ALTER TABLE records ENABLE TRIGGER sp4_slot_sync")
	setPlain(true)
	if diag {
		dg.report(t, e, arms, reps)
		e.exec(t, "DROP POLICY sp4_records_delete ON records")
		e.exec(t, "REVOKE DELETE ON records FROM nava_app")
		e.floorGate(t, clients, "after")
		return
	}
	// Lines: tps for inserts, p95 for updates and the delete, mean over reps.
	mean := func(ws []slWrite, f func(slWrite) float64) (m, lo, hi float64) {
		lo, hi = 1e18, 0
		for _, w := range ws {
			v := f(w)
			m += v
			lo, hi = min(lo, v), max(hi, v)
		}
		return m / float64(max(len(ws), 1)), lo, hi
	}
	tps := func(w slWrite) float64 { return w.tps }
	p95 := func(w slWrite) float64 { return w.p95 }
	e.w("")
	e.w("#### (d) lines against D7 (mean of %d reps; range in brackets)", reps)
	e.w("")
	e.w("| Line | Op | Metric | D7 | group only | ratio | score | group + plain | ratio | score |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, l := range []struct {
		line, op string
		insert   bool
		bound    float64
	}{
		{"1a", "insert, 1 promoted", true, 0.90},
		{"1b", "insert, 3 promoted", true, 0.90},
		{"2a", "update promoted field (score)", false, 1.15},
		{"2b", "update unrelated field (b001)", false, 1.15},
		{"3", "delete", false, 1.15},
	} {
		f, metric := p95, "p95 ms"
		if l.insert {
			f, metric = tps, "ops/s"
		}
		d, dlo, dhi := mean(res[wKey{"D7", l.op}], f)
		row := fmt.Sprintf("| %s | %s | %s | %.1f [%.1f-%.1f] |", l.line, l.op, metric, d, dlo, dhi)
		for _, a := range arms[1:] {
			v, lo, hi := mean(res[wKey{a, l.op}], f)
			ratio := v / d
			row += fmt.Sprintf(" %.1f [%.1f-%.1f] | %.3f | %s |", v, lo, hi, ratio, sp4Line(ratio, l.bound, l.insert))
		}
		e.w("%s", row)
	}
	e.w("- WAL B/op (mean): %s", func() string {
		var out []string
		for _, op := range []string{"insert, 1 promoted", "insert, 3 promoted", "update promoted field (score)", "update unrelated field (b001)", "delete"} {
			var p []string
			for _, a := range arms {
				m, _, _ := mean(res[wKey{a, op}], func(w slWrite) float64 { return w.walPerOp })
				p = append(p, fmt.Sprintf("%s %.0f", a, m))
			}
			out = append(out, op+": "+strings.Join(p, ", "))
		}
		return strings.Join(out, "; ")
	}())
	e.w("- px_list_at check after (d) (CI-4 style, `count(*) WHERE px_list_at IS DISTINCT FROM CASE WHEN <any px_* non-null> THEN updated_at END`, want 0): **%s** of %s records",
		e.scalar(t, `SELECT count(*) FROM records r WHERE r.px_list_at IS DISTINCT FROM CASE WHEN `+sp4Any(cols, "r.")+` THEN r.updated_at END`),
		e.scalar(t, `SELECT count(*) FROM records`))
	e.exec(t, "DROP POLICY sp4_records_delete ON records")
	e.exec(t, "REVOKE DELETE ON records FROM nava_app")

	// ---- the read fixture: every field ready and mapped, age on px_num_3 ----
	e.exec(t, `UPDATE record_index_fields SET state = 'ready' WHERE entity_definition_id = $1`, e.largeDef)
	e.exec(t, `UPDATE sp4_slot_map SET state = 'ready' WHERE entity_definition_id = $1`, e.largeDef)
	age := sp4Age()
	e.exec(t, "ALTER TABLE records ADD COLUMN "+age.col+" "+age.sqlType)
	e.exec(t, fmt.Sprintf("CREATE STATISTICS sp4_%s_stx (mcv) ON tenant_id, entity_definition_id, %s FROM records", age.col, age.col))
	cols = append(cols, age)
	e.exec(t, sp4FuncSQL(cols))
	e.exec(t, `INSERT INTO sp4_slot_map VALUES ($1, $2, $3, 'age', 'num', 'ready')`, e.large.id, e.largeDef, age.col)
	e.sp4Sweep(t, sw, cols, age.col, sp4Coerce("age"), 0)
	e.exec(t, sp4GrpDDL(age.col, false))
	e.exec(t, sp4PlainDDL(age.col, false))
	e.exec(t, "VACUUM (ANALYZE) records")
	fieldIDs := map[string]uuid.UUID{}
	frs, err := e.super.Query(ctx, `SELECT field_key, id FROM record_index_fields WHERE entity_definition_id = $1`, e.largeDef)
	if err != nil {
		t.Fatal(err)
	}
	for frs.Next() {
		var k string
		var id uuid.UUID
		if err := frs.Scan(&k, &id); err != nil {
			t.Fatal(err)
		}
		fieldIDs[k] = id
	}
	frs.Close()
	slotCols := map[uuid.UUID]string{}
	fieldOf := map[string]string{"age": age.col}
	for f, c := range sp4Fields() {
		fieldOf[f] = c
	}
	for f, c := range fieldOf {
		if id, ok := fieldIDs[f]; ok {
			slotCols[id] = c
		}
	}
	e.w("")
	e.w("- read fixture: age -> %s swept and indexed; churn before the read cells: %s", age.col, e.churn(t))
	e.w("- age < 3000: %s records of the type; median updated_at rank of those rows %s (0 = oldest); score < 3000: %s records",
		e.scalar(t, `SELECT count(*) FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND px_num_3 < 3000`, e.large.id, e.largeDef),
		e.scalar(t, `SELECT round(percentile_cont(0.5) WITHIN GROUP (ORDER BY age)::numeric, 0) FROM sp4_rec WHERE age < 3000`),
		e.scalar(t, `SELECT count(*) FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND px_num_1 < 3000`, e.large.id, e.largeDef))

	var plans []string
	defer func() { e.writePlans(t, "sp4", "TICK-1213 SP-4 plans", plans) }()
	sl.setOrder("px_list_at")
	agents := map[string]string{"a6": "agent-1", "a25": "a25-1", "a50": "a50-1"}
	groupsOf := func(ag string) int {
		if ag == "" {
			return 0
		}
		return len(e.tokens[agents[ag]].Groups) - 1
	}
	slotIdx := func(col string) []string { return []string{sp4Grp(col), sp4Plain(col)} }
	var reads []*sp4Read
	// one runs a cell (both shapes with an ACL, one without) and its estimate.
	one := func(set, name, ag, q, col, pred string, equality bool) *sp4Read {
		r := &sp4Read{set: set, name: name, agent: ag, groups: groupsOf(ag), equality: equality}
		label := fmt.Sprintf("%s %s, %s", set, name, ag)
		if ag == "" {
			label = fmt.Sprintf("%s %s, no ACL", set, name)
			sl.set(slotCols, false)
			c := e.cell(t, clients, listD, label+", plain index", []string{"admin-large"}, q, &plans)
			r.compiled = &c
			s, ms, mo, so := sp4Shape(c.pagePlan, slotIdx(col))
			r.cShape = [4]int64{int64(s), ms, mo, so}
			e.w("%s", c.row(fiListTargetMS))
			reads = append(reads, r)
			return r
		}
		tok := e.tokens[agents[ag]]
		var gs []string
		for _, g := range tok.Groups {
			gs = append(gs, "'"+g.String()+"'")
		}
		r.est, _ = e.slEstimate(t, fmt.Sprintf("tenant_id = '%s' AND entity_definition_id = '%s' AND %s AND assignment_group_id IN (%s)", e.large.id, e.largeDef, pred, strings.Join(gs, ", ")))
		for _, split := range []bool{false, true} {
			sl.set(slotCols, split)
			shape := "compiled"
			if split {
				shape = "per-group merge"
			}
			c := e.cell(t, clients, listD, label+", "+shape, []string{agents[ag]}, q, &plans)
			s, ms, mo, so := sp4Shape(c.pagePlan, slotIdx(col))
			if split {
				sl.mu.Lock()
				if sl.splits == 0 {
					c.label += " (**not split**)"
				}
				sl.mu.Unlock()
				r.merge, r.mShape = &c, [4]int64{int64(s), ms, mo, so}
			} else {
				r.compiled, r.cShape = &c, [4]int64{int64(s), ms, mo, so}
			}
			e.w("%s", c.row(fiListTargetMS))
		}
		sl.set(slotCols, false)
		reads = append(reads, r)
		return r
	}
	f := func(k, v string) string { return "filter%5B" + k + "%5D" + v }

	// ---- (b) ----
	e.w("")
	e.w("### (b) read cells on the P-1/P-2 shapes (order key px_list_at, group + plain index per slot), line 150 ms")
	e.w("")
	e.w("%s", spHead)
	for _, fx := range []struct{ name, v string }{{"broad 50% (pk 3)", "3"}, {"anti-correlated 2% (pk 40)", "40"}} {
		for _, ag := range []string{"a6", "a25", "a50"} {
			if quick && ag == "a25" {
				continue
			}
			one("S-b1", fx.name, ag, f("pk", "=")+fx.v, "px_num_2", "px_num_2 = "+fx.v, true)
		}
	}
	one("S-b2", "broad 50% (pk 3)", "", f("pk", "=3"), "px_num_2", "px_num_2 = 3", true)
	one("S-b2", "in 17% (pk 10, 20, 30)", "", f("pk", "%5Bin%5D=10,20,30"), "px_num_2", "px_num_2 IN (10, 20, 30)", false)
	sc2 := []struct {
		name, q, col, pred string
		eq                 bool
	}{
		{"num lt 2% (score < 200)", f("score", "%5Blt%5D=200"), "px_num_1", "px_num_1 < 200", false},
		{"num gte 2% (score >= 9800)", f("score", "%5Bgte%5D=9800"), "px_num_1", "px_num_1 >= 9800", false},
		{"num range 2% (2000 <= score < 2200)", f("score", "%5Bgte%5D=2000&") + f("score", "%5Blt%5D=2200"), "px_num_1", "px_num_1 >= 2000 AND px_num_1 < 2200", false},
		{"text eq 2% (tier v2)", f("tier", "=v2"), "px_text_1", "px_text_1 = 'v2'", true},
		{"text in 3 values 2.26% (tier v2, v025, v001)", f("tier", "%5Bin%5D=v2,v025,v001"), "px_text_1", "px_text_1 IN ('v2', 'v025', 'v001')", false},
		{"num in 3 values 17% (pk 10, 20, 30)", f("pk", "%5Bin%5D=10,20,30"), "px_num_2", "px_num_2 IN (10, 20, 30)", false},
	}
	for i, c := range sc2 {
		if quick && i > 0 {
			break
		}
		one("S-c2", c.name, "a50", c.q, c.col, c.pred, c.eq)
	}
	sc3 := []struct {
		name, q, col, pred string
		eq                 bool
	}{
		{"num lt 10% (score < 1000)", f("score", "%5Blt%5D=1000"), "px_num_1", "px_num_1 < 1000", false},
		{"num lt 20% (score < 2000)", f("score", "%5Blt%5D=2000"), "px_num_1", "px_num_1 < 2000", false},
		{"text eq 10% (tier v10)", f("tier", "=v10"), "px_text_1", "px_text_1 = 'v10'", true},
		{"text eq 20% (tier v20)", f("tier", "=v20"), "px_text_1", "px_text_1 = 'v20'", true},
	}
	for i, c := range sc3 {
		if quick && i > 0 {
			break
		}
		one("S-c3", c.name, "a50", c.q, c.col, c.pred, c.eq)
	}
	for _, fx := range []struct{ name, q, pred string }{
		{"num lt 30%, spread evenly (score < 3000)", f("score", "%5Blt%5D=3000"), "px_num_1 < 3000"},
		{"num lt 30%, anti-correlated (age < 3000)", f("age", "%5Blt%5D=3000"), "px_num_3 < 3000"},
	} {
		col := "px_num_1"
		if strings.Contains(fx.pred, "px_num_3") {
			col = "px_num_3"
		}
		one("range", fx.name, "", fx.q, col, fx.pred, false)
		one("range", fx.name, "a6", fx.q, col, fx.pred, false)
	}
	// R-e's remaining scope: the created_at sort is not steered.
	sl.setOrder("")
	one("R-e", "num lt 30%, anti-correlated (age < 3000), sort -created_at (not steered)", "", f("age", "%5Blt%5D=3000")+"&sort=-created_at", "px_num_3", "px_num_3 < 3000", false)
	sl.setOrder("px_list_at")

	// ---- (e) promotion sweep, demote, REINDEX CONCURRENTLY under the live mix ----
	e.w("")
	e.w("### (e) demote and promote sweeps of zone -> px_text_2 (1,000-record batches, 500 ms pause) and REINDEX CONCURRENTLY, under the live mix (D10: live p95 within +25%%, lock <= ROW EXCLUSIVE)")
	e.w("")
	pause := 500 * time.Millisecond
	if quick {
		pause = 0
	}
	type sweepRow struct {
		label   string
		d       slDDL
		batches []time.Duration
		wal     int64
		fpi     int64
		dead    string
	}
	var sweeps []sweepRow
	lv := e.startLive(t, clients, creates, live[0])
	time.Sleep(liveD + 10*time.Second)
	doSweep := func(label, state, value string) {
		e.exec(t, `UPDATE sp4_slot_map SET state = $3 WHERE entity_definition_id = $1 AND col = $2`, e.largeDef, "px_text_2", state)
		time.Sleep(slStatsWait)
		s0 := e.slStats(t)
		var b []time.Duration
		d := e.sp4Sampled(t, label, sw, func() { b = e.sp4Sweep(t, sw, cols, "px_text_2", value, pause) })
		wal := e.walSince(t, s0.lsn)
		time.Sleep(slStatsWait)
		s1 := e.slStats(t)
		sweeps = append(sweeps, sweepRow{label, d, b, wal, s1.fpi - s0.fpi, e.scalar(t, `SELECT n_dead_tup FROM pg_stat_user_tables WHERE relid = 'records'::regclass`)})
		time.Sleep(liveD)
	}
	doSweep("demote sweep (px_text_2 := NULL, state removing)", "removing", "NULL::text")
	avBefore := e.scalar(t, `SELECT autovacuum_count FROM pg_stat_user_tables WHERE relid = 'records'::regclass`)
	doSweep("promote sweep (px_text_2 := coerce(zone), state backfilling)", "backfilling", sp4Coerce("zone"))
	promoteEnd := sweeps[len(sweeps)-1].d.end
	e.exec(t, `UPDATE sp4_slot_map SET state = 'ready' WHERE entity_definition_id = $1 AND col = 'px_text_2'`, e.largeDef)
	rx := e.ddl(t, "REINDEX INDEX CONCURRENTLY "+sp4Grp("px_text_2"), "REINDEX INDEX CONCURRENTLY "+sp4Grp("px_text_2"))
	time.Sleep(liveD)
	lv.stop()
	base := fiSummarize(lv.ops, lv.start.Add(10*time.Second), lv.start.Add(10*time.Second+liveD))
	e.w("| Step | Duration | Batches | Batch p50 / p95 / max ms | Strongest relation lock on records (sampled every 2 ms) | Writers waiting: max / time | WAL | FPI | n_dead_tup after | live p95 during | D10 delta |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, s := range sweeps {
		dur := fiSummarize(lv.ops, s.d.start, s.d.end)
		bms := slices.Clone(s.batches)
		slices.Sort(bms)
		mx := 0.0
		if len(bms) > 0 {
			mx = fiMS(slices.Max(bms))
		}
		e.w("| %s | %s | %d | %.0f / %.0f / %.0f | %s | %d / %s | %s | %d | %s | %.1f | %+.1f%% (%s) |", s.label, s.d.end.Sub(s.d.start).Round(time.Second), len(bms), pct(bms, .5), pct(bms, .95), mx,
			sp4StrongestLock(s.d), s.d.blockedMax, s.d.blockedTime.Round(time.Millisecond), slBytes(s.wal), s.fpi, s.dead, dur.p95, 100*(dur.p95/base.p95-1), sp4Line(dur.p95/base.p95, 1+fiLiveP95DeltaBudget, false))
	}
	rxMix := fiSummarize(lv.ops, rx.start, rx.end)
	e.w("| %s | %s | - | - | %s | %d / %s | - | - | - | %.1f | %+.1f%% |", rx.label, rx.end.Sub(rx.start).Round(time.Millisecond), rx.modesText(), rx.blockedMax, rx.blockedTime.Round(time.Millisecond), rxMix.p95, 100*(rxMix.p95/base.p95-1))
	e.w("")
	e.w("| Live mix window | Length | ops/s | p50 ms | **p95 ms** | p99 ms | create p95 | patch p95 |\n| --- | --- | --- | --- | --- | --- | --- | --- |")
	e.w("%s", base.row("before the sweeps"))
	for _, s := range sweeps {
		e.w("%s", fiSummarize(lv.ops, s.d.start, s.d.end).row("during the "+s.label))
	}
	e.w("%s", fiSummarize(lv.ops, rx.start, rx.end).row("during the REINDEX CONCURRENTLY"))
	e.w("- live errors: %v", lv.errs)
	// Autovacuum catch-up after the promote sweep.
	avStart := time.Now()
	avDone := ""
	for time.Since(avStart) < avWait {
		if e.scalar(t, `SELECT autovacuum_count FROM pg_stat_user_tables WHERE relid = 'records'::regclass`) != avBefore {
			avDone = time.Since(promoteEnd).Round(time.Second).String()
			break
		}
		time.Sleep(5 * time.Second)
	}
	if avDone == "" {
		avDone = fmt.Sprintf("none finished within %s of the wait", avWait)
	}
	e.w("- autovacuum catch-up: first autovacuum of records to finish after the promote sweep: %s after the sweep ended; now %s", avDone, e.churn(t))
	e.w("- px_list_at check after (e) (want 0): %s", e.scalar(t, `SELECT count(*) FROM records r WHERE r.px_list_at IS DISTINCT FROM CASE WHEN `+sp4Any(cols, "r.")+` THEN r.updated_at END`))

	// ---- S-b3: 2M records of one type ----
	copies := perfEnvInt("NAVA_PERF_SLOT_COPIES", 4)
	if quick {
		copies = 1
	}
	e.w("")
	e.w("### S-b3: the large type with %d copies of its 400k (same values, ACL, groups, slots and px_list_at), line 150 ms", copies)
	e.w("")
	t1 := time.Now()
	e.exec(t, "SET session_replication_role = replica")
	for k := 1; k <= copies; k++ {
		colList, sel := e.copyColumns(t, map[string]string{
			"id":     fmt.Sprintf("md5('c%d/' || r.id::text)::uuid", k),
			"number": fmt.Sprintf("'C%d' || r.number", k),
		})
		e.exec(t, `INSERT INTO records (`+colList+`) SELECT `+sel+` FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND r.number LIKE 'TKT%'`, e.large.id, e.largeDef)
	}
	e.exec(t, "SET session_replication_role = origin")
	e.exec(t, "VACUUM (ANALYZE) records")
	e.w("- %s records of the type after the copies (%s); records %s", e.scalar(t, `SELECT count(*) FROM records WHERE tenant_id = $1 AND entity_definition_id = $2`, e.large.id, e.largeDef),
		time.Since(t1).Round(time.Second), e.scalar(t, `SELECT pg_size_pretty(pg_table_size('records')) || ' heap, ' || pg_size_pretty(pg_indexes_size('records')) || ' indexes'`))
	e.w("")
	e.w("%s", spHead)
	one("S-b3", "2M+, broad 50% (pk 3)", "", f("pk", "=3"), "px_num_2", "px_num_2 = 3", true)
	one("S-b3", "2M+, broad 50% (pk 3)", "a6", f("pk", "=3"), "px_num_2", "px_num_2 = 3", true)
	sl.setOrder("")
	sl.set(slotCols, false)

	// ---- summaries: (b) pass conditions and (c) the P-3 rule ----
	e.w("")
	e.w("### (b) pass conditions per cell (equality cells: every slot arm reads <= 51 + epsilon rows, taken as 102, and p95 <= 150 ms; range and in cells recorded)")
	e.w("")
	e.w("| Set | Cell | Agent (groups) | Shape | p95 ms | slot-index scans | max rows per slot scan | max rows other records scan | max full-Sort input | (b) |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	bRow := func(r *sp4Read, shape string, c *spCell, s [4]int64) {
		if c == nil {
			return
		}
		v := "pass"
		switch {
		case !r.equality:
			v = "recorded (range/in)"
			if c.p95 > fiListTargetMS {
				v = "recorded: **miss**"
			}
		case s[0] == 0 || s[1] > 102 || c.p95 > fiListTargetMS:
			v = "**fail**"
		}
		ag := "none"
		if r.agent != "" {
			ag = fmt.Sprintf("%s (%d)", r.agent, r.groups)
		}
		e.w("| %s | %s | %s | %s | %.1f | %d | %d | %d | %d | %s |", r.set, r.name, ag, shape, c.p95, s[0], s[1], s[2], s[3], v)
	}
	for _, r := range reads {
		if r.agent == "" {
			bRow(r, "single scan (no ACL)", r.compiled, r.cShape)
			continue
		}
		bRow(r, "compiled", r.compiled, r.cShape)
		bRow(r, "per-group merge", r.merge, r.mShape)
	}
	e.w("")
	e.w("### (c) P-3 shape rule: no ACL -> one scan; ACL -> per-group merge iff the group branch has <= G = 8 groups (rule A); rule B adds the slot MCV: merge iff groups x 51 < estimated matches in the visible groups (and groups <= 16). Pass: the chosen shape p95 <= 150 ms or within 10%% of the faster shape")
	e.w("")
	e.w("| Set | Cell | Agent (groups) | est. matches in visible groups | compiled p95 | merge p95 | rule A picks | A | rule B picks | B |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	score := func(pick string, r *sp4Read) string {
		chosen, other := r.compiled.p95, r.merge.p95
		if pick == "merge" {
			chosen, other = other, chosen
		}
		if chosen <= fiListTargetMS || chosen <= 1.1*min(chosen, other) {
			return "pass"
		}
		return "**fail**"
	}
	for _, r := range reads {
		if r.agent == "" || r.merge == nil || (r.set != "S-b1" && r.set != "S-b3" && r.set != "S-c2" && r.set != "S-c3") {
			continue
		}
		a := "compiled"
		if r.groups <= 8 {
			a = "merge"
		}
		b := "compiled"
		if r.groups <= 16 && float64(r.groups*51) < float64(r.est) {
			b = "merge"
		}
		e.w("| %s | %s | %s (%d) | %d | %.1f | %.1f | %s | %s | %s | %s |", r.set, r.name, r.agent, r.groups, r.est, r.compiled.p95, r.merge.p95, a, score(a, r), b, score(b, r))
	}

	ctlA2 := e.cell(t, clients, listD, "control after: a6, no filter", []string{"agent-1"}, "", new([]string))
	ctlN2 := e.cell(t, clients, listD, "control after: admin, no filter", []string{"admin-large"}, "", new([]string))
	e.w("")
	e.w("- no-filter control after (2M+ type, churned): a6 p95 %.1f ms, admin p95 %.1f ms", ctlA2.p95, ctlN2.p95)
	e.floorGate(t, clients, "after")
}
