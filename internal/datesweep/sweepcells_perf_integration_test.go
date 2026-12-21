//go:build integration && perf

package datesweep_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// SP-2's remaining sweep cells (TICK-1583), on the shipped page and count SQL
// and the real Sweeper, run by `sh bench/adr019-sp2/run.sh sweepcells`:
//
//   - many records due on one day: index rows, fired probes and buffers per
//     page, for rfv_ts and px_ts_1, without and with sameDayIndex;
//   - the count and the first page with no lower date bound, past records that
//     have already fired.
//
// The default run counts only and asserts no speed. Environment:
//
//	SP2_CELLS_DUE    records due on the one day (10000)
//	SP2_CELLS_OTHER  records of the tenant due after it (10000)
//	SP2_CELLS_FIRED  already-fired records, one case each (2500,5000,9500)
//	SP2_CELLS_TIMED  1: also time a whole sweep and the reads (CPU slot only)

const (
	sameDayName  = "sp2_records_px_ts_1_id"
	sameDayIndex = `CREATE INDEX CONCURRENTLY ` + sameDayName + `
		ON records (tenant_id, entity_definition_id, px_ts_1, id) WHERE px_ts_1 IS NOT NULL`
	// cellsUnfired is more than the count's limit plus one.
	cellsUnfired = 10500
)

func cellInts(t *testing.T, name, def string) []int {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		v = def
	}
	var out []int
	for _, s := range strings.Split(v, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, n)
	}
	return out
}

func timed() bool { return os.Getenv("SP2_CELLS_TIMED") == "1" }

// seedCells loads n records of f whose date is the SQL expression date over
// g = 1..n, in both storages, with triggers off.
func seedCells(t *testing.T, e itEnv, f tenantFx, n int, date string) {
	t.Helper()
	for _, s := range []string{
		"SET session_replication_role = replica",
		fmt.Sprintf(`INSERT INTO records (tenant_id, id, entity_definition_id, schema_version, number, state, created_by, updated_at, px_ts_1, px_list_at, data)
			SELECT '%[1]s', md5('%[1]s/' || g)::uuid, '%[2]s', 1, 'CEL' || lpad(g::text, 7, '0'), 'open', '%[3]s', now(), d AT TIME ZONE 'UTC',
			       now() - (g %% 1000) * interval '1 hour',
			       jsonb_build_object('title', 'c ' || repeat('x', 200), 'end_date', to_char(d, 'YYYY-MM-DD'))
			FROM generate_series(1, %[4]d) g, LATERAL (SELECT (%[5]s)::date::timestamp AS d) x`,
			f.id, f.entity, f.principal.PrincipalID, n, date),
		fmt.Sprintf(`INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value)
			SELECT tenant_id, '%s', id, 0, px_ts_1 FROM records WHERE tenant_id = '%s'`, f.field, f.id),
		"RESET session_replication_role",
	} {
		mustExec(t, e.super, s)
	}
}

func vacuumCells(t *testing.T, e itEnv) {
	t.Helper()
	for _, s := range []string{"records", "rfv_ts", "date_trigger_fired"} {
		mustExec(t, e.super, "VACUUM (ANALYZE) "+s)
	}
}

// reads is what one EXPLAIN (ANALYZE, BUFFERS) says a page did.
type reads struct {
	index                                   string
	rows, indexRows, probes, buffers, fetch int
	sort                                    string
}

type planNode struct {
	Type    string     `json:"Node Type"`
	Index   string     `json:"Index Name"`
	Rows    int        `json:"Actual Rows"`
	Loops   int        `json:"Actual Loops"`
	Removed int        `json:"Rows Removed by Filter"`
	Fetches int        `json:"Heap Fetches"`
	Hit     int        `json:"Shared Hit Blocks"`
	Read    int        `json:"Shared Read Blocks"`
	Plans   []planNode `json:"Plans"`
}

func (r *reads) add(n planNode) {
	switch {
	case n.Index == "date_trigger_fired_pkey":
		r.probes += n.Loops
	case n.Index != "":
		r.index = n.Index
		r.indexRows += (n.Rows + n.Removed) * n.Loops
		r.fetch += n.Fetches
	case strings.Contains(n.Type, "Sort"):
		r.sort = n.Type
	case strings.Contains(n.Type, "Seq Scan"), strings.Contains(n.Type, "Bitmap"):
		r.index = n.Type
	}
	for _, p := range n.Plans {
		r.add(p)
	}
}

// readCell runs sql as the sweep does (nava_worker, RLS, pageOrderOnSQL, a
// read-only snapshot), once for its rows and once explained. A count's rows
// are nil. took is the first run's time.
func readCell(t *testing.T, e itEnv, f tenantFx, sql string, args ...any) (r reads, ids []uuid.UUID, last time.Time, took time.Duration) {
	t.Helper()
	ctx := context.Background()
	err := tenancy.InTenantTx(ctx, e.worker, f.id, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, datesweep.PageOrderOnSQL); err != nil {
			return err
		}
		start := time.Now()
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			if len(rows.FieldDescriptions()) < 2 {
				continue
			}
			var id uuid.UUID
			if err := rows.Scan(&last, &id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		took = time.Since(start)
		var raw []byte
		if err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) "+sql, args...).Scan(&raw); err != nil {
			return err
		}
		var plan []struct{ Plan planNode }
		if err := json.Unmarshal(raw, &plan); err != nil {
			return err
		}
		r = reads{rows: plan[0].Plan.Rows, buffers: plan[0].Plan.Hit + plan[0].Plan.Read}
		r.add(plan[0].Plan)
		return nil
	}, tenancy.ReadOnlySnapshot())
	if err != nil {
		t.Fatal(err)
	}
	return r, ids, last, took
}

func cellKey(f tenantFx, storage string) uuid.UUID {
	if storage == "slot" {
		return f.entity
	}
	return f.field
}

// TestSP2SameDayPages walks every page of one day's due records as Sweep
// does, writing each page's fired rows before the next, and prints what each
// page read. The plan is the cell's result; only that every record comes once
// is asserted.
func TestSP2SameDayPages(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	due, other := cellInts(t, "SP2_CELLS_DUE", "10000")[0], cellInts(t, "SP2_CELLS_OTHER", "10000")[0]
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	seedCells(t, e, f, due+other, fmt.Sprintf("CASE WHEN g <= %d THEN date '2026-06-15' ELSE date '2026-06-16' + g %% 700 END", due))
	// One past fired date per record, so the probe reads a populated key.
	mustExec(t, e.super, `INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
		SELECT tenant_id, id, $2, date '2025-06-15', 'started' FROM records WHERE tenant_id = $1`, f.id, d.id)
	from, to := time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC), time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)

	walk := func(name, storage string) {
		vacuumCells(t, e)
		seen := map[uuid.UUID]bool{}
		after, afterID := from, uuid.Nil
		var sum reads
		for page := 1; ; page++ {
			r, ids, last, took := readCell(t, e, f, datesweep.PageSQL(storage), f.id, cellKey(f, storage), from, to, after, afterID, d.id,
				pgtype.Date{Time: from, Valid: true}, pgtype.Date{Time: to, Valid: true}, datesweep.DefaultPageSize)
			line := fmt.Sprintf("RESULT sameday %s page=%d rows=%d index_rows=%d fired_probes=%d buffers=%d heap_fetches=%d index=%s sort=%q",
				name, page, r.rows, r.indexRows, r.probes, r.buffers, r.fetch, r.index, r.sort)
			if timed() {
				line += fmt.Sprintf(" ms=%.1f", float64(took.Microseconds())/1000)
			}
			t.Log(line)
			sum.indexRows += r.indexRows
			sum.probes += r.probes
			sum.buffers += r.buffers
			for _, id := range ids {
				if seen[id] {
					t.Errorf("%s: record %s in two pages", name, id)
				}
				seen[id] = true
			}
			if len(ids) < datesweep.DefaultPageSize {
				t.Logf("RESULT sameday %s TOTAL pages=%d index_rows=%d fired_probes=%d buffers=%d", name, page, sum.indexRows, sum.probes, sum.buffers)
				break
			}
			after, afterID = last, ids[len(ids)-1]
			mustExec(t, e.super, `INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
				SELECT $1, unnest($2::uuid[]), $3, '2026-06-15', 'started'`, f.id, ids, d.id)
		}
		if len(seen) != due {
			t.Errorf("%s: %d records, want %d", name, len(seen), due)
		}
		// The next hourly run re-reads the day, every record fired.
		r, _, _, _ := readCell(t, e, f, datesweep.PageSQL(storage), f.id, cellKey(f, storage), from, to, from, uuid.Nil, d.id,
			pgtype.Date{Time: from, Valid: true}, pgtype.Date{Time: to, Valid: true}, datesweep.DefaultPageSize)
		t.Logf("RESULT sameday %s next_run rows=%d index_rows=%d fired_probes=%d buffers=%d", name, r.rows, r.indexRows, r.probes, r.buffers)
		mustExec(t, e.super, "DELETE FROM date_trigger_fired WHERE tenant_id = $1 AND due_value = '2026-06-15'", f.id)
	}
	walk("side", "side")
	walk("slot", "slot")
	settleCells(t, e, f, "side", due)
	settleCells(t, e, f, "slot", due)
	writeCells(t, e, f, "without")
	mustExec(t, e.super, sameDayIndex)
	t.Cleanup(func() { mustExec(t, e.super, "DROP INDEX IF EXISTS "+sameDayName) })
	walk("slot+index", "slot")
	settleCells(t, e, f, "slot", due)
	writeCells(t, e, f, "with")
	rows, err := e.super.Query(ctx, `SELECT c.relname || ' bytes=' || pg_relation_size(c.oid) FROM pg_class c JOIN pg_index i ON i.indexrelid = c.oid
		WHERE i.indrelid = 'records'::regclass AND (c.relname LIKE '%px_ts_1%') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	sizes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sizes {
		t.Logf("RESULT size records=%d %s", due+other, s)
	}
}

// settleCells runs the real Sweeper over the day: one page's worth of
// records, or all of them when timed, then undoes it. Its buffers come from
// pg_stat_database: the pool is closed first, so its sessions have reported.
func settleCells(t *testing.T, e itEnv, f tenantFx, storage string, due int) {
	t.Helper()
	ctx := context.Background()
	setIndex(t, e, f, "ready", storage)
	vacuumCells(t, e)
	pool, err := pgxpool.NewWithConfig(ctx, e.workerCfg.Copy())
	if err != nil {
		t.Fatal(err)
	}
	blocks := func() int {
		// This session reports its own reads at once, not within a second.
		mustExec(t, e.super, "SELECT pg_stat_force_next_flush()")
		mustExec(t, e.super, "SELECT pg_stat_clear_snapshot()")
		return count(t, e.super, "SELECT blks_hit + blks_read FROM pg_stat_database WHERE datname = current_database()")
	}
	limit := datesweep.DefaultPageSize
	if timed() {
		limit = due
	}
	s := sweeper(e, at("2026-06-15"), nil)
	s.Pool = pool
	datesweep.SetLimit(s, limit)
	e.worker.Reset() // the page walk's sessions exit, so their reads count now
	time.Sleep(500 * time.Millisecond)
	before, start := blocks(), time.Now()
	res, err := s.Sweep(asTenant(f.id))
	took := time.Since(start)
	pool.Close()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond) // the sessions exit and report
	if res.Started != limit || res.Failed != 0 {
		t.Errorf("sweep %s: %+v, want %d started", storage, res, limit)
	}
	used := blocks() - before
	line := fmt.Sprintf("RESULT settle %s records=%d buffers=%d per_record=%d", storage, limit, used, used/limit)
	if timed() {
		line += fmt.Sprintf(" total_s=%.1f", took.Seconds())
	}
	t.Log(line)
	mustExec(t, e.super, "DELETE FROM date_trigger_fired WHERE tenant_id = $1 AND due_value = '2026-06-15'", f.id)
	mustExec(t, e.super, "DELETE FROM cascade_start WHERE tenant_id = $1", f.id)
	mustExec(t, e.super, "DELETE FROM outbox WHERE tenant_id = $1", f.id)
	mustExec(t, e.super, "UPDATE date_sweep_state SET swept_through = NULL WHERE tenant_id = $1", f.id)
}

// writeCells counts what 1,000 updates cost (rolled back, triggers off): a
// new date in the slot, and an edit that leaves it alone but moves
// px_list_at, an indexed column, so the update is not heap-only and adds an
// entry to every index. The second of two runs is the one to read.
func writeCells(t *testing.T, e itEnv, f tenantFx, name string) {
	t.Helper()
	ctx := context.Background()
	for _, w := range []struct{ name, set string }{
		{"date_changed", "px_ts_1 = px_ts_1 + interval '1 day'"},
		{"list_at_changed", "px_list_at = px_list_at + interval '1 minute'"},
	} {
		// A run of its own first: it fills the free space the counted one uses.
		for range 2 {
			vacuumCells(t, e)
			tx, err := e.super.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var raw []byte
			if _, err = tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err == nil {
				err = tx.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, WAL, TIMING OFF, FORMAT JSON) UPDATE records SET `+w.set+`
				WHERE tenant_id = $1 AND number BETWEEN 'CEL0000001' AND 'CEL0001000'`, f.id).Scan(&raw)
			}
			_ = tx.Rollback(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var plan []struct {
				Plan struct {
					Hit     int `json:"Shared Hit Blocks"`
					Read    int `json:"Shared Read Blocks"`
					Records int `json:"WAL Records"`
					Bytes   int `json:"WAL Bytes"`
				}
			}
			if err := json.Unmarshal(raw, &plan); err != nil {
				t.Fatal(err)
			}
			p := plan[0].Plan
			t.Logf("RESULT write %s index=%s updates=1000 buffers=%d wal_records=%d wal_bytes=%d", w.name, name, p.Hit+p.Read, p.Records, p.Bytes)
		}
	}
}

// TestSP2PastFiredReads reads the count and a first page with no lower date
// bound when the earliest due records have already fired: both must walk past
// every one of them.
func TestSP2PastFiredReads(t *testing.T) {
	e := migrated(t)
	hi := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	negTS := pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	negDate := pgtype.Date{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	for _, n := range cellInts(t, "SP2_CELLS_FIRED", "2500,5000,9500") {
		f := newTenant(t, e, "UTC")
		d := publishDue(t, e, f, "P0D", "", nil)
		seedCells(t, e, f, n+cellsUnfired, fmt.Sprintf("CASE WHEN g <= %d THEN date '2024-01-01' + g %% 700 ELSE date '2026-01-01' + g %% 100 END", n))
		mustExec(t, e.super, `INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
			SELECT tenant_id, id, $2, (px_ts_1 AT TIME ZONE 'UTC')::date, 'started' FROM records WHERE tenant_id = $1 AND px_ts_1 < '2026-01-01Z'`, f.id, d.id)
		vacuumCells(t, e)
		for _, storage := range []string{"side", "slot"} {
			for _, q := range []struct {
				name, sql string
				limit     int
			}{{"count", datesweep.CountSQL(storage), datesweep.DefaultCountLimit + 1}, {"page", datesweep.PageSQL(storage), datesweep.DefaultPageSize}} {
				args := []any{f.id, cellKey(f, storage), negTS, hi, negTS, uuid.Nil, d.id, negDate, pgtype.Date{Time: hi, Valid: true}, q.limit}
				r, _, _, first := readCell(t, e, f, q.sql, args...)
				line := fmt.Sprintf("RESULT pastfired %s %s fired=%d index_rows=%d fired_probes=%d buffers=%d heap_fetches=%d index=%s sort=%q",
					storage, q.name, n, r.indexRows, r.probes, r.buffers, r.fetch, r.index, r.sort)
				if timed() {
					took := []time.Duration{}
					for range 5 {
						_, _, _, d := readCell(t, e, f, q.sql, args...)
						took = append(took, d)
					}
					slices.Sort(took)
					line += fmt.Sprintf(" first_ms=%.1f median_ms=%.1f max_ms=%.1f", ms(first), ms(took[2]), ms(took[4]))
				}
				t.Log(line)
				if r.probes < n {
					t.Errorf("%s %s: %d probes, fewer than the %d fired records before the first due one", storage, q.name, r.probes, n)
				}
			}
		}
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
