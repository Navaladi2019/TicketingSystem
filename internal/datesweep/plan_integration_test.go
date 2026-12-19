//go:build integration

package datesweep_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The sweep's page query under RLS, as nava_worker, on 10,000 records with
// five fired dates each (P19-02's shape, TestP1902SweepPlans): both the window
// on the field and the due-date bound on date_trigger_fired are index
// conditions. P19-02 found due_value applied as a filter, because timezone()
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
			FROM generate_series(1, 10000) g`, f.id, f.entity),
		fmt.Sprintf(`INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value)
			SELECT tenant_id, '%s', id, 0, px_ts_1 FROM records WHERE tenant_id = '%s' AND px_ts_1 IS NOT NULL`, f.field, f.id),
		fmt.Sprintf(`INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
			SELECT r.tenant_id, r.id, '%s', (r.px_ts_1 AT TIME ZONE 'UTC')::date - y * 365, 'started'
			FROM records r, generate_series(1, 5) y WHERE r.tenant_id = '%s' AND r.px_ts_1 IS NOT NULL`, d.id, f.id),
		"RESET session_replication_role",
		"VACUUM (ANALYZE) records", "VACUUM (ANALYZE) rfv_ts", "VACUUM (ANALYZE) date_trigger_fired",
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
	}{{"side", "rfv_ts_value", f.field}, {"slot", "records_px_ts_1_plain", f.entity}} {
		var plan []string
		err := tenancy.InTenantTx(ctx, e.worker, f.id, func(tx pgx.Tx) error {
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
		if !strings.Contains(text, "Index Only Scan using "+c.index) && !strings.Contains(text, "Index Scan using "+c.index) {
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

	// The unbounded window (lo and $5 -infinity, limit 10,001), the query of
	// the trial run's count (CountDue) and of an "include already due" first
	// sweep: once with a real definition and once with none (uuid.Nil), for
	// both storages. The window index is used, the fired probe goes through
	// date_trigger_fired_pkey, and nothing reads a table in full.
	negTS := pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	negDate := pgtype.Date{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	for _, c := range []struct {
		storage, index string
		key            uuid.UUID
	}{{"side", "rfv_ts_value", f.field}, {"slot", "records_px_ts_1_plain", f.entity}} {
		for _, def := range []struct {
			name string
			id   uuid.UUID
		}{{"real definition", d.id}, {"no definition", uuid.Nil}} {
			var plan []string
			err := tenancy.InTenantTx(ctx, e.worker, f.id, func(tx pgx.Tx) error {
				rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) "+datesweep.CountSQL(c.storage),
					f.id, c.key, negTS, to, negTS, uuid.Nil, def.id, negDate, pgtype.Date{Time: to, Valid: true}, 10001)
				if err != nil {
					return err
				}
				plan, err = pgx.CollectRows(rows, pgx.RowTo[string])
				return err
			})
			if err != nil {
				t.Fatalf("%s unbounded, %s: %v", c.storage, def.name, err)
			}
			text := strings.Join(plan, "\n")
			t.Logf("%s unbounded count plan, %s:\n%s", c.storage, def.name, text)
			if !strings.Contains(text, "Index Only Scan using "+c.index) && !strings.Contains(text, "Index Scan using "+c.index) {
				t.Errorf("%s unbounded, %s: the window is not read through %s", c.storage, def.name, c.index)
			}
			if !strings.Contains(text, "using date_trigger_fired_pkey") {
				t.Errorf("%s unbounded, %s: the fired probe does not go through date_trigger_fired_pkey", c.storage, def.name)
			}
			if !strings.Contains(text, "SubPlan") {
				t.Errorf("%s unbounded, %s: the probe is not a per-row SubPlan", c.storage, def.name)
			}
			if strings.Contains(text, "Seq Scan") {
				t.Errorf("%s unbounded, %s: a sequential scan", c.storage, def.name)
			}
		}
	}
}
