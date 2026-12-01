//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
)

// TICK-1217 (S21d T2a; ADR-006-A3 A3-2, A3-5): record_index_fields' storage
// and slot columns, the slot CHECKs and unique key (CI-A3-6), the promoting
// and demoting states, and their grants.

const (
	registrySlotsMigration = "20261130130000_field_index_slots.sql"
	// beforeRegistrySlotsVersion is the newest version before
	// registrySlotsMigration.
	beforeRegistrySlotsVersion = 20261130120500

	// insertSlotField: tenant $1, id $2, entity type $3, field key $4,
	// value_type $5, slot $6 (storage stays the default).
	insertSlotField = `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, requested_version, slot)
		VALUES ($1, $2, $3, $4, $5, 'ready', 1, $6)`
	// setSlot: slot $2 on tenant $1's field $3, as T2b writes it.
	setSlot = `UPDATE record_index_fields SET slot = $2, state = 'promoting' WHERE tenant_id = $1 AND id = $3`
)

// beforeRegistrySlots is m as a run of fsys sees it when fsys stops before
// registrySlotsMigration: no storage or slot in any record_index_fields grant,
// and nava_app's INSERT table-level again.
func beforeRegistrySlots(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, registrySlotsMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		if privs, ok := r.Tables["record_index_fields"]; ok {
			r.Tables = maps.Clone(r.Tables)
			p := make(map[string][]string, len(privs))
			for priv, cols := range privs {
				p[priv] = slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == "storage" || c == "slot" })
			}
			if _, ok := p["INSERT"]; ok {
				p["INSERT"] = []string{}
			}
			r.Tables["record_index_fields"] = p
		}
		gm.Roles[name] = r
	}
	return &gm, a
}

// seedSecondType writes a second entity type in tenant and returns its id.
func seedSecondType(t *testing.T, super *pgx.Conn, tenant string) string {
	t.Helper()
	exec(t, super, insertTypeNewID, tenant, "incident", "INC")
	return queryString(t, super, `SELECT id::text FROM entity_definitions WHERE tenant_id = $1 AND key = 'incident'`, tenant)
}

// newID is a registry id for tenant A's slot fixtures: tenant A's base with
// the last two hex digits replaced by n.
func newID(n int) string { return fieldA[:len(fieldA)-2] + strconv.FormatInt(int64(0x40+n), 16) }

// CI-A3-6: two fields of one (tenant, type) never share a slot; a slot of the
// wrong type is refused by the CHECK; another type or tenant may use the
// same slot number. Written as T2b writes it: nava_app, tenant A, UPDATE slot.
func TestTICK1217SlotUniqueAndTyped(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	typeA2 := seedSecondType(t, super, tenantA)

	fields := map[string]struct{ tenant, typ, key, vt string }{
		newID(1): {tenantA, tenantA, "score", "num"},
		newID(2): {tenantA, tenantA, "effort", "num"},
		newID(3): {tenantA, tenantA, "title", "text"},
		newID(4): {tenantA, tenantA, "flag", "bool"},
		newID(5): {tenantA, tenantA, "due", "ts"},
		newID(6): {tenantA, typeA2, "score", "num"},
		newID(7): {tenantA, typeA2, "effort", "num"},
		fieldB:   {tenantB, tenantB, "score", "num"},
	}
	for id, f := range fields {
		exec(t, super, insertSlotField, f.tenant, id, f.typ, f.key, f.vt, nil)
	}
	if got := queryString(t, super, `SELECT string_agg(DISTINCT storage || '/' || coalesce(slot::text, 'null'), ',') FROM record_index_fields`); got != "side/null" {
		t.Errorf("new rows: storage/slot = %s, want side/null", got)
	}

	app := asRole(t, "nava_app")
	ok := func(what, tenant string, slot int, id string) {
		t.Helper()
		if n, err := execIn(app, tenant, setSlot, tenant, slot, id); err != nil || n != 1 {
			t.Errorf("%s: rows %d, err %v; want 1 row", what, n, err)
		}
	}
	refused := func(what string, slot int, id, code string) {
		t.Helper()
		_, err := execIn(app, tenantA, setSlot, tenantA, slot, id)
		wantSQLState(t, what, err, code)
	}

	ok("num field on slot 1", tenantA, 1, newID(1))
	refused("a second num field of the same type on slot 1", 1, newID(2), "23505")
	ok("the second num field on slot 2", tenantA, 2, newID(2))
	ok("a num field of another type on slot 1", tenantA, 1, newID(6))
	ok("tenant B's num field on slot 1", tenantB, 1, fieldB)

	refused("a text field on slot 1", 1, newID(3), "23514")
	refused("a text field on slot 5", 5, newID(3), "23514")
	// newID(7), not newID(6): newID(6) is promoting by now, and the slot guard
	// (TICK-1218) refuses before the CHECK; this one is still ready on its side.
	refused("a num field on slot 3", 3, newID(7), "23514")
	refused("a ts field on slot 4", 4, newID(5), "23514")
	refused("a bool field on slot 3", 3, newID(4), "23514")
	refused("slot 0", 0, newID(3), "23514")
	refused("slot 6", 6, newID(3), "23514")
	ok("a text field on slot 3", tenantA, 3, newID(3))
	ok("a ts field on slot 5", tenantA, 5, newID(5))

	// A slot frees when cleared: the partial key ignores NULL.
	worker := asRole(t, "nava_worker")
	if n, err := execIn(worker, tenantA, `UPDATE record_index_fields SET slot = NULL, state = 'ready' WHERE tenant_id = $1 AND id = $2`, tenantA, newID(2)); err != nil || n != 1 {
		t.Errorf("worker clears slot 2: rows %d, err %v", n, err)
	}
	if n, err := execIn(worker, tenantA, `UPDATE record_index_fields SET slot = NULL, state = 'ready' WHERE tenant_id = $1 AND id = $2`, tenantA, newID(1)); err != nil || n != 1 {
		t.Errorf("worker clears slot 1: rows %d, err %v", n, err)
	}
	ok("the second num field on the freed slot 1", tenantA, 1, newID(2))
}

// storage = 'slot' needs a slot; storage = 'side' may keep one (the demote
// sweep's window, A3-5). nava_worker flips storage; nava_app may not.
func TestTICK1217StorageNeedsSlot(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	exec(t, super, insertField, tenantA, fieldA, tenantA, "num")

	worker := asRole(t, "nava_worker")
	const setStorage = `UPDATE record_index_fields SET storage = $2 WHERE tenant_id = $1 AND id = $3`
	_, err := execIn(worker, tenantA, setStorage, tenantA, "slot", fieldA)
	wantSQLState(t, "storage slot with slot NULL", err, "23514")
	_, err = execIn(worker, tenantA, setStorage, tenantA, "column", fieldA)
	wantSQLState(t, "storage column", err, "23514")
	_, err = execIn(worker, tenantA, setStorage, tenantA, nil, fieldA)
	wantSQLState(t, "storage NULL", err, "23502")

	if n, err := execIn(worker, tenantA, `UPDATE record_index_fields SET slot = 2, state = 'promoting' WHERE tenant_id = $1 AND id = $2`, tenantA, fieldA); err != nil || n != 1 {
		t.Fatalf("worker sets slot 2: rows %d, err %v", n, err)
	}
	for _, st := range []string{"slot", "side", "slot"} {
		if n, err := execIn(worker, tenantA, setStorage, tenantA, st, fieldA); err != nil || n != 1 {
			t.Errorf("worker flips storage to %s with slot 2: rows %d, err %v", st, n, err)
		}
	}
	_, err = execIn(worker, tenantA, `UPDATE record_index_fields SET slot = NULL WHERE tenant_id = $1 AND id = $2`, tenantA, fieldA)
	wantSQLState(t, "clearing slot while storage = slot", err, "23514")

	_, err = execIn(asRole(t, "nava_app"), tenantA, setStorage, tenantA, "side", fieldA)
	if sqlState(err) != "42501" {
		t.Errorf("nava_app updates storage: err = %v, want 42501", err)
	}
	for _, st := range []fieldindex.State{fieldindex.StatePromoting, fieldindex.StateDemoting} {
		if n, err := execIn(worker, tenantA, `UPDATE record_index_fields SET state = $2 WHERE tenant_id = $1 AND id = $3`, tenantA, string(st), fieldA); err != nil || n != 1 {
			t.Errorf("worker sets state %s: rows %d, err %v", st, n, err)
		}
	}
}

// Cross-tenant (CI-3 extended with the new columns): tenant B sees no slot or
// storage of tenant A's, and cannot set one on A's row, as either role.
func TestTICK1217SlotTenantIsolation(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	exec(t, super, insertSlotField, tenantA, fieldA, tenantA, "score", "num", 1)
	exec(t, super, `UPDATE record_index_fields SET storage = 'slot' WHERE id = $1`, fieldA)

	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		var n int
		if err := inTenantTx(conn, tenantB, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `SELECT count(*) FROM record_index_fields WHERE slot IS NOT NULL OR storage = 'slot'`).Scan(&n)
		}); err != nil || n != 0 {
			t.Errorf("%s in tenant B counts tenant A's slotted rows: %d, err %v; want 0", role, n, err)
		}
		if rows, err := execIn(conn, tenantB, `UPDATE record_index_fields SET slot = 2 WHERE id = $1`, fieldA); err != nil || rows != 0 {
			t.Errorf("%s in tenant B sets tenant A's slot: rows %d, err %v; want 0 rows", role, rows, err)
		}
	}
	if got := queryString(t, super, `SELECT slot::text FROM record_index_fields WHERE id = $1`, fieldA); got != "1" {
		t.Errorf("tenant A's slot = %s, want 1", got)
	}
}

// The CHECKs and the fieldindex package agree: every (value type, slot) pair
// the database accepts is in ValueType.Slots, and every state and storage in
// the package is accepted.
func TestTICK1217SlotChecksMatchFieldindex(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)

	n := 0
	for _, vt := range fieldindex.ValueTypes() {
		for slot := int16(0); slot <= 6; slot++ {
			n++
			_, err := super.Exec(t.Context(), insertSlotField, tenantA, newID(n), tenantA, "k"+strconv.Itoa(n), string(vt), slot)
			want := slices.Contains(vt.Slots(), slot)
			if got := err == nil; got != want {
				t.Errorf("value_type %s on slot %d: accepted %v (err %v), want %v", vt, slot, got, err, want)
			}
			if err != nil {
				wantSQLState(t, string(vt)+" slot "+strconv.Itoa(int(slot)), err, "23514")
			}
		}
	}
	for _, st := range fieldindex.Storages() {
		if _, err := super.Exec(t.Context(), `UPDATE record_index_fields SET storage = $1 WHERE slot IS NOT NULL`, string(st)); err != nil {
			t.Errorf("storage %s: %v", st, err)
		}
	}
	// Each slot's column exists on records with the value type's column type.
	for _, vt := range fieldindex.ValueTypes() {
		for _, slot := range vt.Slots() {
			col, _ := fieldindex.SlotColumn(slot)
			want := map[fieldindex.ValueType]string{fieldindex.TypeNum: "double precision", fieldindex.TypeText: "text", fieldindex.TypeTS: "timestamp with time zone"}[vt]
			if got := queryString(t, super, `SELECT format_type(atttypid, atttypmod) FROM pg_attribute
				WHERE attrelid = 'records'::regclass AND attname = $1 AND NOT attisdropped`, col); got != want {
				t.Errorf("slot %d (%s) column %s is %q, want %q", slot, vt, col, got, want)
			}
		}
	}
}

// Migration test: rows registered before the migration arrive with storage
// 'side' and slot NULL, the unique key is partial and leads with tenant_id,
// and the registry stays under FORCE ROW LEVEL SECURITY.
func TestTICK1217MigrationOnExistingRows(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, registrySlotsMigration)); err != nil {
		t.Fatalf("migrate before %s: %v", registrySlotsMigration, err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	seedFieldIndex(t, super, tenantA, tenantB)
	migrateAll(t, m)

	if got := queryString(t, super, `SELECT count(*)::text || '|' || string_agg(DISTINCT storage || '/' || coalesce(slot::text, 'null'), ',')
		FROM record_index_fields`); got != "8|side/null" {
		t.Errorf("existing rows (count|storage/slot) = %s, want 8|side/null", got)
	}
	if got := queryString(t, super, `SELECT pg_get_indexdef('record_index_fields_slot_key'::regclass)`); got !=
		"CREATE UNIQUE INDEX record_index_fields_slot_key ON public.record_index_fields USING btree (tenant_id, entity_definition_id, slot) WHERE (slot IS NOT NULL)" {
		t.Errorf("slot key = %s", got)
	}
	if !queryBool(t, super, `SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = 'record_index_fields'::regclass`) {
		t.Error("record_index_fields is not under FORCE ROW LEVEL SECURITY after the migration")
	}
}

// The migration goes down to the version before it and up again; down
// leaves no storage, slot, slot key or new state behind.
func TestTICK1217MigrationDownUp(t *testing.T) {
	m := freshCluster(t)
	migrateAll(t, m)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	// Down refuses while a field reads from its slot: its side rows are gone.
	exec(t, super, insertSlotField, tenantA, fieldB, tenantA, "score", "num", 1)
	exec(t, super, `UPDATE record_index_fields SET storage = 'slot' WHERE id = $1`, fieldB)
	if _, err := p.DownTo(context.Background(), beforeRegistrySlotsVersion); sqlState(err) != "55000" {
		t.Fatalf("down with a field on storage slot: err = %v, want SQLSTATE 55000", err)
	}
	if !queryBool(t, super, `SELECT relforcerowsecurity FROM pg_class WHERE oid = 'record_index_fields'::regclass`) {
		t.Fatal("the refused down left record_index_fields without FORCE ROW LEVEL SECURITY")
	}
	exec(t, super, `DELETE FROM record_index_fields WHERE id = $1`, fieldB)
	if _, err := p.DownTo(context.Background(), beforeRegistrySlotsVersion); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := queryString(t, super, `SELECT coalesce(string_agg(attname, ','), '') FROM pg_attribute
		WHERE attrelid = 'record_index_fields'::regclass AND attname IN ('storage', 'slot') AND NOT attisdropped`); got != "" {
		t.Errorf("after down: columns left: %s", got)
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_class WHERE relname = 'record_index_fields_slot_key'`); got != "0" {
		t.Error("after down: record_index_fields_slot_key left")
	}
	if !queryBool(t, super, `SELECT relforcerowsecurity FROM pg_class WHERE oid = 'record_index_fields'::regclass`) {
		t.Error("after down: record_index_fields is not under FORCE ROW LEVEL SECURITY")
	}
	_, err = super.Exec(t.Context(), `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, requested_version)
		VALUES ($1, $2, $1, 'p', 'num', 'promoting', 1)`, tenantA, fieldA)
	wantSQLState(t, "after down: state promoting", err, "23514")
	migrateAll(t, m)
	if _, err := execIn(asRole(t, "nava_app"), tenantA, insertField, tenantA, fieldA, tenantA, "num"); err != nil {
		t.Fatalf("after up again: nava_app registers a field: %v", err)
	}
	// The slot guard (TICK-1218) assigns a slot only to a ready side field.
	exec(t, super, `UPDATE record_index_fields SET state = 'ready' WHERE id = $1`, fieldA)
	if n, err := execIn(asRole(t, "nava_app"), tenantA, setSlot, tenantA, 1, fieldA); err != nil || n != 1 {
		t.Errorf("after up again: nava_app assigns slot 1: rows %d, err %v", n, err)
	}
}

// nava_app's INSERT is the eight publish columns: an INSERT naming storage
// or slot (or updated_at) is refused, so the API role cannot register a field
// that reads from a slot the promote sweep never filled. Publish's own
// statement (entitytypes/fieldindex.go) still works.
func TestTICK1217AppInsertCannotSetStorageOrSlot(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	app := asRole(t, "nava_app")

	for _, c := range []struct{ what, cols, vals string }{
		{"storage slot with slot 1", "storage, slot", "'slot', 1"},
		{"storage side", "storage", "'side'"},
		{"slot 1", "slot", "1"},
		{"slot NULL", "slot", "NULL"},
		{"updated_at", "updated_at", "now()"},
	} {
		_, err := execIn(app, tenantA, `INSERT INTO record_index_fields
			(tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version, `+c.cols+`)
			VALUES ($1, gen_random_uuid(), $1, 'score', 'num', 'backfilling', 0, 1, `+c.vals+`)`, tenantA)
		wantSQLState(t, "nava_app inserts "+c.what, err, "42501")
	}
	if n, err := execIn(app, tenantA, `INSERT INTO record_index_fields
		(tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version)
		VALUES ($1, $2, $1, 'score', 'num', 'backfilling', 0, 1)`, tenantA, fieldA); err != nil || n != 1 {
		t.Fatalf("publish's insert as nava_app: rows %d, err %v", n, err)
	}
	if got := queryString(t, super, `SELECT storage || '/' || coalesce(slot::text, 'null') FROM record_index_fields WHERE id = $1`, fieldA); got != "side/null" {
		t.Errorf("publish's row: storage/slot = %s, want side/null", got)
	}
}
