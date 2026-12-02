//go:build integration

package dbtest

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
)

// TICK-1219 (S21d T3; ADR-006-A3 A3-4, ADR-006-E3 E3-4 (a)): the BEFORE
// trigger that keeps records.px_* in step with data, and D4's AFTER trigger
// keyed on storage and state, so a field in promoting or demoting is written
// to both storages. Migration 20261202093000_records_px_slots_trigger.sql.

const pxTriggerMigration = 20261202093000

// slotField is one registry row of the slot fixtures.
type slotField struct {
	id, key, vt    string
	slot           int
	storage, state string
}

// slotFieldID is a registry id unique to tenant and n.
func slotFieldID(tenant string, n int) string {
	return fmt.Sprintf("0e000000-0000-4000-8121-9000000%s%03d", tenant[len(tenant)-2:], n)
}

// registerSlotField writes f as the superuser: a registry row with its slot,
// then storage and state, the way T2b and the A3-5 workflows leave them.
func registerSlotField(t *testing.T, super *pgx.Conn, tenant, typ string, f slotField) {
	t.Helper()
	var slot any
	if f.slot != 0 {
		slot = f.slot
	}
	exec(t, super, insertSlotField, tenant, f.id, typ, f.key, f.vt, slot)
	exec(t, super, `UPDATE record_index_fields SET storage = $2, state = $3 WHERE id = $1`, f.id, f.storage, f.state)
}

// pxSlotFields is the CI-4 fixture for slots on one tenant's type: every
// slot in a different (storage, state), plus a side-only text field and an
// unflagged key.
//
//	slot 1 num  slot/ready      fills px_num_1 only
//	slot 2 num  side/promoting  fills px_num_2 and side rows
//	slot 3 text slot/demoting   fills px_text_1 and side rows
//	slot 4 text slot/ready      fills px_text_2 only
//	slot 5 ts   side/ready      slot not yet cleared after a demote: px_ts_1 NULL, side rows
//	- text      side/ready      side rows only
func pxSlotFields(tenant string) []slotField {
	return []slotField{
		{slotFieldID(tenant, 1), "p_n1", "num", 1, "slot", "ready"},
		{slotFieldID(tenant, 2), "p_n2", "num", 2, "side", "promoting"},
		{slotFieldID(tenant, 3), "p_t1", "text", 3, "slot", "demoting"},
		{slotFieldID(tenant, 4), "p_t2", "text", 4, "slot", "ready"},
		{slotFieldID(tenant, 5), "p_ts", "ts", 5, "side", "ready"},
		{slotFieldID(tenant, 6), "s_text", "text", 0, "side", "ready"},
	}
}

// slotDiff lists every record whose px_* is not what the A3-4 rule derives
// from data and updated_at: for each slot, record_field_coerce of the field
// that holds it with storage 'slot' or state 'promoting'/'demoting' (scalars
// only), else NULL; px_list_at = updated_at when any slot is set, else NULL
// (CI-4 for slots, CI-A3-7). Read as the superuser, who sees every tenant.
const slotDiff = `
WITH f AS (
    SELECT tenant_id, entity_definition_id, field_key, value_type, slot FROM record_index_fields
    WHERE slot IS NOT NULL AND (storage = 'slot' OR state IN ('promoting', 'demoting'))
), w AS (
    SELECT r.id, r.updated_at, r.px_num_1, r.px_num_2, r.px_text_1, r.px_text_2, r.px_ts_1, r.px_list_at,
        (SELECT c.value_num FROM f CROSS JOIN LATERAL record_field_coerce(r.data -> f.field_key, f.value_type) c
         WHERE f.tenant_id = r.tenant_id AND f.entity_definition_id = r.entity_definition_id AND f.slot = 1
           AND jsonb_typeof(r.data -> f.field_key) <> 'array') AS n1,
        (SELECT c.value_num FROM f CROSS JOIN LATERAL record_field_coerce(r.data -> f.field_key, f.value_type) c
         WHERE f.tenant_id = r.tenant_id AND f.entity_definition_id = r.entity_definition_id AND f.slot = 2
           AND jsonb_typeof(r.data -> f.field_key) <> 'array') AS n2,
        (SELECT c.value_text FROM f CROSS JOIN LATERAL record_field_coerce(r.data -> f.field_key, f.value_type) c
         WHERE f.tenant_id = r.tenant_id AND f.entity_definition_id = r.entity_definition_id AND f.slot = 3
           AND jsonb_typeof(r.data -> f.field_key) <> 'array') AS t1,
        (SELECT c.value_text FROM f CROSS JOIN LATERAL record_field_coerce(r.data -> f.field_key, f.value_type) c
         WHERE f.tenant_id = r.tenant_id AND f.entity_definition_id = r.entity_definition_id AND f.slot = 4
           AND jsonb_typeof(r.data -> f.field_key) <> 'array') AS t2,
        (SELECT c.value_ts FROM f CROSS JOIN LATERAL record_field_coerce(r.data -> f.field_key, f.value_type) c
         WHERE f.tenant_id = r.tenant_id AND f.entity_definition_id = r.entity_definition_id AND f.slot = 5
           AND jsonb_typeof(r.data -> f.field_key) <> 'array') AS ts
    FROM records r
)
SELECT coalesce(string_agg(id::text, ', ' ORDER BY id), '') FROM w
WHERE px_num_1 IS DISTINCT FROM n1 OR px_num_2 IS DISTINCT FROM n2
   OR px_text_1 IS DISTINCT FROM t1 OR px_text_2 IS DISTINCT FROM t2 OR px_ts_1 IS DISTINCT FROM ts
   OR px_list_at IS DISTINCT FROM CASE WHEN coalesce(px_num_1::text, px_num_2::text, px_text_1, px_text_2, px_ts_1::text) IS NOT NULL
                                       THEN updated_at END`

// sideDiffA3 is sideDiff (P7-02's recompute) for A3-4's AFTER predicate:
// side-stored fields in backfilling or ready, and any field in a transition.
func sideDiffA3() string {
	return strings.Replace(sideDiff, "WHERE state IN ('backfilling', 'ready')",
		"WHERE (storage = 'side' AND state IN ('backfilling', 'ready')) OR state IN ('promoting', 'demoting')", 1)
}

// slotData is a record's data over fields: usually a value that coerces,
// sometimes one that does not, an array, null or absent; plus an unflagged
// key.
func slotData(r *rand.Rand, fields []slotField) string {
	parts := []string{fmt.Sprintf(`"other": %d`, r.IntN(100))}
	for _, f := range fields {
		if v, ok := randomValue(r, f.vt); ok {
			parts = append(parts, fmt.Sprintf("%q: %s", f.key, v))
		}
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// Acceptance (CI-4 for slots, CI-A3-7, dual write under load): as nava_app
// and as nava_worker, random inserts, updates of a promoted field, updates of
// another field, updates of updated_at alone, rolled-back writes and deletes,
// over two tenants and a second type of tenant A that holds no slot, leave
// px_* equal to the A3-4 recompute from data for every row (and NULL on rows
// of other types), px_list_at equal to updated_at exactly when a slot is set,
// and the side tables equal to the recompute under the A3-4 AFTER predicate.
func TestTICK1219SlotsMatchRecompute(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	typeA2 := seedSecondType(t, super, tenantA)

	type target struct{ tenant, typ string }
	targets := []target{{tenantA, tenantA}, {tenantA, typeA2}, {tenantB, tenantB}}
	fields := map[target][]slotField{}
	for _, tg := range []target{{tenantA, tenantA}, {tenantB, tenantB}} {
		fields[tg] = pxSlotFields(tg.tenant)
		for _, f := range fields[tg] {
			registerSlotField(t, super, tg.tenant, tg.typ, f)
		}
	}
	// Type A2 has the same keys flagged on side tables only, so its slots
	// must stay NULL whatever its data holds.
	for i, f := range pxSlotFields(tenantA) {
		f.id, f.slot, f.storage, f.state = slotFieldID(tenantA, 20+i), 0, "side", "ready"
		registerSlotField(t, super, tenantA, typeA2, f)
		fields[target{tenantA, typeA2}] = append(fields[target{tenantA, typeA2}], f)
	}

	if sideDiffA3() == sideDiff {
		t.Fatal("sideDiffA3: the registry predicate of sideDiff was not replaced")
	}
	ctx := context.Background()
	type rec struct {
		target
		id string
	}
	for wi, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		r := rand.New(rand.NewPCG(1219, uint64(wi)))
		var live []rec
		n := 0
		for op := range 400 {
			switch k := r.IntN(12); {
			case k < 4 || len(live) == 0: // INSERT
				tg := targets[r.IntN(len(targets))]
				n++
				id := fmt.Sprintf("0190c000-0000-7000-9%03d-%012d", wi, n)
				if _, err := execIn(conn, tg.tenant, recordWrite(t, super, insertTypedRecord), tg.tenant, id, tg.typ,
					fmt.Sprintf("S%d-%d", wi, n), slotData(r, fields[tg])); err != nil {
					t.Fatalf("%s op %d insert: %v", role, op, err)
				}
				live = append(live, rec{tg, id})
			case k < 6: // UPDATE of one field: promoted or not
				x := live[r.IntN(len(live))]
				f := fields[x.target][r.IntN(len(fields[x.target]))]
				sql := `UPDATE records SET data = data - $3::text, version = version + 1 WHERE tenant_id = $1 AND id = $2`
				args := []any{x.tenant, x.id, f.key}
				if v, ok := randomValue(r, f.vt); ok {
					sql = `UPDATE records SET data = jsonb_set(data, ARRAY[$4::text], $3::jsonb), version = version + 1 WHERE tenant_id = $1 AND id = $2`
					args = []any{x.tenant, x.id, v, f.key}
				}
				if _, err := execIn(conn, x.tenant, recordWrite(t, super, sql), args...); err != nil {
					t.Fatalf("%s op %d update field: %v", role, op, err)
				}
			case k < 8: // UPDATE of data as a whole
				x := live[r.IntN(len(live))]
				if _, err := execIn(conn, x.tenant, recordWrite(t, super, `UPDATE records SET data = $3::jsonb, version = version + 1 WHERE tenant_id = $1 AND id = $2`),
					x.tenant, x.id, slotData(r, fields[x.target])); err != nil {
					t.Fatalf("%s op %d update data: %v", role, op, err)
				}
			case k < 10: // UPDATE of updated_at alone (CI-A3-7)
				x := live[r.IntN(len(live))]
				if _, err := execIn(conn, x.tenant, recordWrite(t, super, `UPDATE records SET updated_at = updated_at + interval '1 second', version = version + 1 WHERE tenant_id = $1 AND id = $2`),
					x.tenant, x.id); err != nil {
					t.Fatalf("%s op %d update updated_at: %v", role, op, err)
				}
			case k == 10: // a rolled-back write leaves nothing behind
				x := live[r.IntN(len(live))]
				_ = inTenantTx(conn, x.tenant, func(tx pgx.Tx) error {
					if _, err := tx.Exec(ctx, recordWrite(t, super, `UPDATE records SET data = $3::jsonb, version = version + 1 WHERE tenant_id = $1 AND id = $2`),
						x.tenant, x.id, slotData(r, fields[x.target])); err != nil {
						t.Fatalf("%s op %d update before rollback: %v", role, op, err)
					}
					return fmt.Errorf("roll back")
				})
			default: // DELETE, as the superuser (no runtime role may delete)
				i := r.IntN(len(live))
				exec(t, super, deleteRecord, live[i].tenant, live[i].id)
				live = slices.Delete(live, i, i+1)
			}
		}
		if d := queryString(t, super, slotDiff); d != "" {
			t.Fatalf("%s: px_* differs from the recompute on records %s", role, d)
		}
		if d := queryString(t, super, sideDiffA3()); d != "" {
			t.Fatalf("%s: side tables differ from the A3-4 recompute: %s", role, d)
		}
	}

	// The fixture filled every slot it routes to a slot, and left the rest
	// NULL: slot 5 (storage side, state ready) and every row of type A2.
	for _, c := range []struct{ col, want string }{
		{"px_num_1", "set"}, {"px_num_2", "set"}, {"px_text_1", "set"}, {"px_text_2", "set"},
		{"px_list_at", "set"}, {"px_ts_1", "none"},
	} {
		got := "none"
		if queryString(t, super, "SELECT count(*)::text FROM records WHERE "+c.col+" IS NOT NULL") != "0" {
			got = "set"
		}
		if got != c.want {
			t.Errorf("%s: %s rows, want %s", c.col, got, c.want)
		}
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM records WHERE entity_definition_id = $1
		AND num_nonnulls(px_num_1, px_num_2, px_text_1, px_text_2, px_ts_1, px_list_at) > 0`, typeA2); got != "0" {
		t.Errorf("%s rows of a type with no slot have a px_* value", got)
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM records WHERE entity_definition_id = $1`, typeA2); got == "0" {
		t.Error("the fixture never wrote a record of type A2")
	}
	// Dual write: the promoting and demoting fields have side rows, the
	// slot/ready ones have none.
	for _, c := range []struct {
		n    int
		tbl  string
		some bool
	}{{1, "rfv_num", false}, {2, "rfv_num", true}, {3, "rfv_text", true}, {4, "rfv_text", false}, {5, "rfv_ts", true}} {
		got := queryString(t, super, "SELECT count(*)::text FROM "+c.tbl+" WHERE field_id = $1", slotFieldID(tenantA, c.n))
		if (got != "0") != c.some {
			t.Errorf("slot %d field: %s side rows in %s, want some = %v", c.n, got, c.tbl, c.some)
		}
	}
}

// Acceptance (dual write): one write to a field fills px_<s> and its side
// row while the field is promoting or demoting; only px_<s> when it is
// ready on its slot; only the side row when it is ready on a side table,
// whether or not the slot is still set.
func TestTICK1219DualWriteByState(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	f := slotField{fieldA, "score", "num", 1, "side", "promoting"}
	registerSlotField(t, super, tenantA, tenantA, f)
	app := asRole(t, "nava_app")

	for i, c := range []struct {
		storage, state string
		slot           any
		px             string
		side           string
	}{
		{"side", "promoting", 1, "7", "1"},
		{"slot", "promoting", 1, "7", "1"},
		{"slot", "ready", 1, "7", "0"},
		{"slot", "demoting", 1, "7", "1"},
		{"side", "demoting", 1, "7", "1"},
		{"side", "ready", 1, "null", "1"},
		{"side", "ready", nil, "null", "1"},
		{"side", "backfilling", nil, "null", "1"},
		{"side", "removing", 1, "null", "0"},
	} {
		exec(t, super, `UPDATE record_index_fields SET storage = $2, state = $3, slot = $4 WHERE id = $1`, fieldA, c.storage, c.state, c.slot)
		id := fmt.Sprintf("0190c000-0000-7000-9219-%012d", i)
		if _, err := execIn(app, tenantA, recordWrite(t, super, insertTypedRecord), tenantA, id, tenantA, fmt.Sprintf("D-%d", i), `{"score": 7}`); err != nil {
			t.Fatalf("%s/%s: insert: %v", c.storage, c.state, err)
		}
		got := queryString(t, super, `SELECT coalesce(px_num_1::text, 'null') || ' ' || (SELECT count(*) FROM rfv_num WHERE record_id = $1)
			|| ' ' || (px_list_at IS NOT DISTINCT FROM CASE WHEN px_num_1 IS NOT NULL THEN updated_at END)::text FROM records WHERE id = $1`, id)
		if want := c.px + " " + c.side + " true"; got != want {
			t.Errorf("%s/%s slot %v: px_num_1, side rows, px_list_at ok = %q, want %q", c.storage, c.state, c.slot, got, want)
		}
	}
}

// Security condition 1 and 2 (TICK-1216 / PR #1015): an INSERT naming forged
// px_* values, as nava_app and as nava_worker, stores what data gives; an
// UPDATE OF data that sets no slot recomputes all six columns; an UPDATE OF
// data that names px_* (nava_worker may) still stores the derived values. A
// column-list UPDATE that names neither data nor updated_at fires no trigger,
// so the A3-5 sweep's value stays.
func TestTICK1219ForgedSlotValuesAreRecomputed(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	registerSlotField(t, super, tenantA, tenantA, slotField{fieldA, "score", "num", 1, "slot", "ready"})

	const forged = `INSERT INTO records (tenant_id, id, entity_definition_id, schema_version, number, state, data,
			px_num_1, px_num_2, px_text_1, px_text_2, px_ts_1, px_list_at)
		VALUES ($1, $2, $1, 1, $3, 'open', $4, 999, 999, 'forged', 'forged', '2000-01-01 00:00:00+00', '2000-01-01 00:00:00+00')`
	const state = `SELECT coalesce(px_num_1::text, '-') || ' ' || coalesce(px_num_2::text, '-') || ' ' || coalesce(px_text_1, '-')
		|| ' ' || coalesce(px_text_2, '-') || ' ' || coalesce(px_ts_1::text, '-') || ' '
		|| CASE WHEN px_list_at IS NULL THEN '-' WHEN px_list_at = updated_at THEN 'updated_at'
		        WHEN px_list_at = '2000-01-01 00:00:00+00' THEN 'y2k' ELSE 'other' END
		FROM records WHERE id = $1`

	for i, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		with := fmt.Sprintf("0190c000-0000-7000-9219-1%011d", i)
		without := fmt.Sprintf("0190c000-0000-7000-9219-2%011d", i)
		if _, err := execIn(conn, tenantA, recordWrite(t, super, forged), tenantA, with, "F1-"+role, `{"score": 3}`); err != nil {
			t.Fatalf("%s: forged insert: %v", role, err)
		}
		if _, err := execIn(conn, tenantA, recordWrite(t, super, forged), tenantA, without, "F2-"+role, `{"other": 3}`); err != nil {
			t.Fatalf("%s: forged insert without the field: %v", role, err)
		}
		if got := queryString(t, super, state, with); got != "3 - - - - updated_at" {
			t.Errorf("%s: forged insert stored %q, want the derived %q", role, got, "3 - - - - updated_at")
		}
		if got := queryString(t, super, state, without); got != "- - - - - -" {
			t.Errorf("%s: forged insert without the field stored %q, want all NULL", role, got)
		}
	}

	// The sweep's column-list UPDATE fires no trigger: its values stay.
	worker := asRole(t, "nava_worker")
	const id = "0190c000-0000-7000-9219-100000000000"
	if _, err := execIn(worker, tenantA, `UPDATE records SET px_num_2 = 5, px_text_1 = 'stale', px_list_at = '2000-01-01 00:00:00+00' WHERE tenant_id = $1 AND id = $2`, tenantA, id); err != nil {
		t.Fatalf("sweep-style update: %v", err)
	}
	if got := queryString(t, super, state, id); got != "3 5 stale - - y2k" {
		t.Errorf("after a column-list UPDATE of px_*: %q, want the swept values kept", got)
	}
	// An UPDATE OF data that sets no slot recomputes all six.
	app := asRole(t, "nava_app")
	if _, err := execIn(app, tenantA, recordWrite(t, super, `UPDATE records SET data = data || '{"other": 1}', version = version + 1 WHERE tenant_id = $1 AND id = $2`), tenantA, id); err != nil {
		t.Fatalf("update of data: %v", err)
	}
	if got := queryString(t, super, state, id); got != "3 - - - - updated_at" {
		t.Errorf("after UPDATE OF data: %q, want %q", got, "3 - - - - updated_at")
	}
	// An UPDATE OF data that also names px_* keeps none of them.
	if _, err := execIn(worker, tenantA, recordWrite(t, super, `UPDATE records SET data = '{"score": 4}', px_num_1 = 999, px_num_2 = 999, px_list_at = '2000-01-01 00:00:00+00',
		version = version + 1 WHERE tenant_id = $1 AND id = $2`), tenantA, id); err != nil {
		t.Fatalf("update of data naming px_*: %v", err)
	}
	if got := queryString(t, super, state, id); got != "4 - - - - updated_at" {
		t.Errorf("after UPDATE OF data naming px_*: %q, want %q", got, "4 - - - - updated_at")
	}
}

// D5: a value of a slot-only field that does not coerce stores NULL, never
// fails the write, and is counted once. A field in a transition is counted
// once too (by the AFTER trigger), and an UPDATE of updated_at alone counts
// nothing.
func TestTICK1219UncoercedSlotValuesAreCounted(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	registerSlotField(t, super, tenantA, tenantA, slotField{slotFieldID(tenantA, 1), "n", "num", 1, "slot", "ready"})
	registerSlotField(t, super, tenantA, tenantA, slotField{slotFieldID(tenantA, 2), "m", "num", 2, "side", "promoting"})
	registerSlotField(t, super, tenantA, tenantA, slotField{slotFieldID(tenantA, 3), "a", "text", 3, "slot", "ready"})
	ctx := context.Background()
	const id = "0190c000-0000-7000-9219-300000000000"

	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		exec(t, super, deleteRecord, tenantA, id)
		err := inTenantTx(conn, tenantA, func(tx pgx.Tx) error {
			// n "x": 1 (BEFORE); m "y": 1 (AFTER only); a [1, null, "b"]: 2
			// (an array is never a slot value).
			if _, err := tx.Exec(ctx, recordWrite(t, super, insertTypedRecord), tenantA, id, tenantA, "U-"+role,
				`{"n": "x", "m": "y", "a": [1, null, "b"]}`); err != nil {
				return fmt.Errorf("insert: %w", err)
			}
			if m, err := uncounted(ctx, tx); err != nil || m[tenantA] != 4 {
				t.Errorf("%s after insert: counter = %v (%v), want {%s: 4}", role, m, err, tenantA)
			}
			if _, err := tx.Exec(ctx, recordWrite(t, super, `UPDATE records SET updated_at = updated_at + interval '1 second', version = version + 1 WHERE tenant_id = $1 AND id = $2`), tenantA, id); err != nil {
				return fmt.Errorf("update updated_at: %w", err)
			}
			if _, err := tx.Exec(ctx, recordWrite(t, super, `UPDATE records SET data = data || '{"other": 1}', version = version + 1 WHERE tenant_id = $1 AND id = $2`), tenantA, id); err != nil {
				return fmt.Errorf("update another key: %w", err)
			}
			if m, _ := uncounted(ctx, tx); m[tenantA] != 4 {
				t.Errorf("%s after updates that change no flagged value: counter = %v, want 4", role, m)
			}
			if _, err := tx.Exec(ctx, recordWrite(t, super, `UPDATE records SET data = data || '{"n": "z"}', version = version + 1 WHERE tenant_id = $1 AND id = $2`), tenantA, id); err != nil {
				return fmt.Errorf("update n: %w", err)
			}
			if m, _ := uncounted(ctx, tx); m[tenantA] != 5 {
				t.Errorf("%s after a new bad n: counter = %v, want 5", role, m)
			}
			var px string
			if err := tx.QueryRow(ctx, `SELECT num_nulls(px_num_1, px_num_2, px_text_1, px_list_at)::text FROM records WHERE id = $1`, id).Scan(&px); err != nil {
				return err
			}
			if px != "4" {
				t.Errorf("%s: %s of px_num_1, px_num_2, px_text_1, px_list_at are NULL, want 4", role, px)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("%s: %v", role, err)
		}
	}
}

// Acceptance (A3-4, E1-5, CI-A3-5): each trigger raises 25000 on its own
// under REPEATABLE READ and SERIALIZABLE, with the other one disabled in the
// same rolled-back transaction; and a write that fires only the BEFORE
// trigger (updated_at alone) is refused as nava_app and nava_worker.
func TestTICK1219BothTriggersRequireReadCommitted(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	registerSlotField(t, super, tenantA, tenantA, slotField{fieldA, "score", "num", 1, "side", "promoting"})
	const id = "0190c000-0000-7000-9219-400000000000"
	if _, err := execIn(asRole(t, "nava_app"), tenantA, recordWrite(t, super, insertTypedRecord), tenantA, id, tenantA, "R-1", `{"score": 1}`); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	for _, iso := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable} {
		for _, disabled := range []string{"records_px_slots_sync", "records_field_values_sync"} {
			for _, write := range []string{
				`INSERT INTO records (tenant_id, id, entity_definition_id, schema_version, number, state, data)
					VALUES ($1, gen_random_uuid(), $1, 1, 'R-2', 'open', '{"score": 2}')`,
				`UPDATE records SET data = '{"score": 3}' WHERE tenant_id = $1`,
			} {
				tx, err := super.BeginTx(ctx, pgx.TxOptions{IsoLevel: iso})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := tx.Exec(ctx, "ALTER TABLE records DISABLE TRIGGER "+disabled); err != nil {
					_ = tx.Rollback(ctx)
					t.Fatal(err)
				}
				_, err = tx.Exec(ctx, write, tenantA)
				_ = tx.Rollback(ctx)
				wantRCGuard(t, fmt.Sprintf("%s with %s disabled: %.30s", iso, disabled, strings.TrimSpace(write)), err)
			}
		}
		for _, role := range []string{"nava_app", "nava_worker"} {
			err := writeAt(asRole(t, role), iso, tenantA, `UPDATE records SET updated_at = updated_at + interval '1 second' WHERE tenant_id = $1 AND id = $2`, tenantA, id)
			wantRCGuard(t, fmt.Sprintf("%s update of updated_at at %s", role, iso), err)
		}
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_trigger WHERE tgrelid = 'records'::regclass AND tgenabled = 'D'`); got != "0" {
		t.Errorf("%s records triggers left disabled", got)
	}
}

// The function is SECURITY INVOKER with D4's SET list, the trigger fires
// BEFORE INSERT OR UPDATE OF data, updated_at for each row, and the AFTER
// function carries the A3-4 predicate.
func TestTICK1219Catalog(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	got := queryString(t, super, `SELECT p.prosecdef::text || ' ' || p.provolatile::text || ' ' || array_to_string(p.proconfig, ',')
		FROM pg_proc p WHERE p.proname = 'record_px_slots_sync' AND p.pronamespace = 'public'::regnamespace`)
	if want := "false v search_path=pg_catalog, public,TimeZone=UTC,DateStyle=ISO, YMD"; got != want {
		t.Errorf("record_px_slots_sync: secdef, volatility, config = %q, want %q", got, want)
	}
	got = queryString(t, super, `SELECT pg_get_triggerdef(oid) FROM pg_trigger WHERE tgrelid = 'records'::regclass AND tgname = 'records_px_slots_sync'`)
	if want := "CREATE TRIGGER records_px_slots_sync BEFORE INSERT OR UPDATE OF data, updated_at ON public.records FOR EACH ROW EXECUTE FUNCTION record_px_slots_sync()"; got != want {
		t.Errorf("trigger:\n got  %s\n want %s", got, want)
	}
	if !queryBool(t, super, `SELECT prosrc LIKE '%(r.storage = ''side'' AND r.state IN (''backfilling'', ''ready''))%OR r.state IN (''promoting'', ''demoting'')%'
		FROM pg_proc WHERE proname = 'record_field_values_sync'`) {
		t.Error("record_field_values_sync does not carry the A3-4 predicate")
	}
	if got := queryString(t, super, `SELECT coalesce(string_agg(coalesce(r.rolname, 'PUBLIC'), ','), '')
		FROM pg_proc p, aclexplode(p.proacl) a LEFT JOIN pg_roles r ON r.oid = a.grantee
		WHERE p.proname = 'record_px_slots_sync' AND coalesce(r.rolname, '') <> 'nava_migrator'`); got != "" {
		t.Errorf("EXECUTE on record_px_slots_sync granted to %s, want none", got)
	}
}

// The migration goes down and up again. Down leaves no BEFORE trigger, and
// the AFTER trigger goes back to backfilling/ready on any storage.
func TestTICK1219MigrationDownUp(t *testing.T) {
	m := freshCluster(t)
	migrateAll(t, m)
	super := superNava(t)
	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(context.Background(), pxTriggerMigration-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := queryString(t, super, `SELECT (SELECT count(*) FROM pg_proc WHERE proname = 'record_px_slots_sync')
		+ (SELECT count(*) FROM pg_trigger WHERE tgname = 'records_px_slots_sync')`); got != "0" {
		t.Errorf("after down: %s functions and triggers left", got)
	}
	if !queryBool(t, super, `SELECT prosrc LIKE '%AND r.state IN (''backfilling'', ''ready'')%' AND prosrc NOT LIKE '%promoting%'
		FROM pg_proc WHERE proname = 'record_field_values_sync'`) {
		t.Error("after down: record_field_values_sync is not 20261127110200's body")
	}
	migrateAll(t, m)
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_trigger WHERE tgname = 'records_px_slots_sync'`); got != "1" {
		t.Errorf("after up again: %s records_px_slots_sync triggers, want 1", got)
	}
}
