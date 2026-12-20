//go:build integration

package datesweep_test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The sweep's page query under RLS, as nava_worker, on 20,000 records (20 a
// day for 1,000 days) with two fired dates each: both the window on the field
// and the due-date bound on date_trigger_fired are index conditions. P19-02 found due_value applied as a filter, because timezone()
// is not leakproof; the sweep passes the due-date bounds as computed
// parameters, so the fired probe descends to the window's dates (P19-02 note,
// PR #1360). Plan shapes and buffers only; no timing is asserted (SP-2,
// TICK-1583, measures speed).
func TestSweepPagePlans(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	ctx := context.Background()
	for _, s := range []string{
		"SET session_replication_role = replica",
		fmt.Sprintf(`INSERT INTO records (tenant_id, id, entity_definition_id, schema_version, number, state, created_by, updated_at, px_ts_1, px_list_at)
			SELECT '%[1]s', md5('%[1]s/' || g)::uuid, '%[2]s', 1, 'PLN' || lpad(g::text, 7, '0'), 'open', '%[1]s', now(),
			       timestamptz '2026-01-01 00:00:00+00' + (g %% 1000) * interval '1 day', now()
			FROM generate_series(1, 20000) g`, f.id, f.entity),
		fmt.Sprintf(`INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value)
			SELECT tenant_id, '%s', id, 0, px_ts_1 FROM records WHERE tenant_id = '%s' AND px_ts_1 IS NOT NULL`, f.field, f.id),
		fmt.Sprintf(`INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
			SELECT r.tenant_id, r.id, '%s', (r.px_ts_1 AT TIME ZONE 'UTC')::date - y * 365, 'started'
			FROM records r, generate_series(1, 2) y WHERE r.tenant_id = '%s' AND r.px_ts_1 IS NOT NULL`, d.id, f.id),
		"RESET session_replication_role",
		// No VACUUM: with 20,000 due and the planner's guess that half have
		// fired, it expects the count's LIMIT to cut nothing, and on a table
		// VACUUM has not caught up with it picks a full scan and a sort,
		// which read all 20,000. pageOrderOnSQL rules that out.
		"ANALYZE records", "ANALYZE rfv_ts", "ANALYZE date_trigger_fired",
	} {
		mustExec(t, e.super, s)
	}
	from, to := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC)
	args := func(key uuid.UUID) []any {
		return []any{f.id, key, from, to, from, uuid.Nil, d.id,
			pgtype.Date{Time: from, Valid: true}, pgtype.Date{Time: to, Valid: true}, 500}
	}
	for _, c := range []struct {
		storage, index string
		key            uuid.UUID
	}{{"side", "rfv_ts_value", f.field}, {"slot", "records_px_ts_1_", f.entity}} {
		var plan []string
		err := tenancy.InTenantTx(ctx, e.worker, f.id, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, datesweep.PageOrderOnSQL); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) "+datesweep.PageSQL(c.storage), args(c.key)...)
			if err != nil {
				return err
			}
			plan, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil {
			t.Fatalf("%s: %v", c.storage, err)
		}
		text := strings.Join(plan, "\n")
		t.Logf("%s page plan:\n%s", c.storage, text)
		// Either of the slot's two indexes will do: both start with tenant,
		// entity type and date.
		if !strings.Contains(text, "using "+c.index) {
			t.Errorf("%s: the window is not read through %s", c.storage, c.index)
		}
		probe := ""
		for i, l := range plan {
			if strings.Contains(l, "using date_trigger_fired_pkey") && i+1 < len(plan) {
				probe = plan[i+1]
			}
		}
		if !strings.Contains(probe, "Index Cond:") || !strings.Contains(probe, "due_value >") || !strings.Contains(probe, "due_value <=") {
			t.Errorf("%s: the fired probe's due-date bound is not an index condition: %q", c.storage, probe)
		}
		if !strings.Contains(text, "SubPlan") {
			t.Errorf("%s: fired records are not left out by a per-row SubPlan (OFFSET 0)", c.storage)
		}
		if strings.Contains(text, "Seq Scan") {
			t.Errorf("%s: a sequential scan", c.storage)
		}
	}

	// The unbounded window (lo and $5 -infinity) with all 20,000 records due,
	// more than either limit: the trial run's count (CountDue, 10,001) and
	// a page of an "include already due" first sweep (500), with a real
	// definition and with none (uuid.Nil), for both storages. The window index
	// is read in order and the read stops near the limit. A bitmap scan reads
	// and probes every due record before the LIMIT, so it is refused here.
	end := time.Date(2028, 9, 27, 0, 0, 0, 0, time.UTC)
	negTS := pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	negDate := pgtype.Date{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	for _, c := range []struct {
		storage, index string
		key            uuid.UUID
	}{{"side", "rfv_ts_value", f.field}, {"slot", "records_px_ts_1_", f.entity}} {
		for _, q := range []struct {
			name, sql string
			limit     int
		}{{"count", datesweep.CountSQL(c.storage), datesweep.DefaultCountLimit + 1}, {"page", datesweep.PageSQL(c.storage), datesweep.DefaultPageSize}} {
			for _, def := range []struct {
				name string
				id   uuid.UUID
			}{{"real definition", d.id}, {"no definition", uuid.Nil}} {
				name := fmt.Sprintf("%s unbounded %s, %s", c.storage, q.name, def.name)
				var plan []string
				err := tenancy.InTenantTx(ctx, e.worker, f.id, func(tx pgx.Tx) error {
					if _, err := tx.Exec(ctx, datesweep.PageOrderOnSQL); err != nil {
						return err
					}
					rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) "+q.sql,
						f.id, c.key, negTS, end, negTS, uuid.Nil, def.id, negDate, pgtype.Date{Time: end, Valid: true}, q.limit)
					if err != nil {
						return err
					}
					plan, err = pgx.CollectRows(rows, pgx.RowTo[string])
					return err
				})
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				text := strings.Join(plan, "\n")
				t.Logf("%s plan:\n%s", name, text)
				if !strings.Contains(text, "using "+c.index) {
					t.Errorf("%s: the window is not read in order through %s", name, c.index)
				}
				for _, bad := range []string{"Seq Scan", "Bitmap"} {
					if strings.Contains(text, bad) {
						t.Errorf("%s: the plan has a %s", name, bad)
					}
				}
				if !strings.Contains(text, "SubPlan") {
					t.Errorf("%s: the probe is not a per-row SubPlan", name)
				}
				// One probe per record read, so the probes say how much of the
				// window was read.
				m := firedProbe.FindStringSubmatch(text)
				if m == nil {
					t.Errorf("%s: the fired probe does not go through date_trigger_fired_pkey", name)
					continue
				}
				if n, err := strconv.Atoi(m[1]); err != nil || n < q.limit || n > q.limit+q.limit/2 {
					t.Errorf("%s: %s records probed for a limit of %d", name, m[1], q.limit)
				}
			}
		}
	}
}

// firedProbe is the fired probe's plan line; its loops are the records probed.
var firedProbe = regexp.MustCompile(`using date_trigger_fired_pkey on .*loops=(\d+)\)`)
