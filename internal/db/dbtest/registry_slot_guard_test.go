//go:build integration

package dbtest

import (
	"context"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
)

// TICK-1218 (S21d T2b; TICK-1217 review): record_index_fields_slot_guard.
// nava_app may change slot only by taking a ready side field with no slot to
// a slot and state promoting in one statement; demote frees a slot only
// through the worker.

// beforeSlotGuardVersion is the newest version before
// 20261202092000_field_index_slot_guard.sql.
const beforeSlotGuardVersion = 20261202091000

func TestTICK1218SlotGuardRefusesTheAppOutsidePromote(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	app := asRole(t, "nava_app")

	// One ready side field per case, each a num field with no slot.
	ids := map[string]string{}
	for i, name := range []string{"ok", "backfilling", "removing", "promoting", "demoting", "no-state", "other-state", "clear", "move", "slot-storage"} {
		id := newID(i + 1)
		ids[name] = id
		exec(t, super, insertSlotField, tenantA, id, tenantA, "f_"+name, "num", nil)
	}
	set := func(name, state string) {
		t.Helper()
		exec(t, super, `UPDATE record_index_fields SET state = $2 WHERE id = $1`, ids[name], state)
	}

	// The one allowed write: ready, side, no slot -> slot with promoting.
	if n, err := execIn(app, tenantA, setSlot, tenantA, 1, ids["ok"]); err != nil || n != 1 {
		t.Fatalf("nava_app promotes a ready side field: rows %d, err %v", n, err)
	}

	refused := func(what, sql string, args ...any) {
		t.Helper()
		_, err := execIn(app, tenantA, sql, args...)
		wantSQLState(t, what, err, "42501")
	}
	// A slot set on a row that is not ready.
	for _, st := range []string{"backfilling", "removing", "promoting", "demoting"} {
		set(st, st)
		refused("slot on a "+st+" row", setSlot, tenantA, 2, ids[st])
	}
	// A slot set without state promoting in the same statement.
	refused("slot with no state change", `UPDATE record_index_fields SET slot = 2 WHERE tenant_id = $1 AND id = $2`, tenantA, ids["no-state"])
	refused("slot with state demoting", `UPDATE record_index_fields SET slot = 2, state = 'demoting' WHERE tenant_id = $1 AND id = $2`, tenantA, ids["other-state"])
	refused("slot with state ready", `UPDATE record_index_fields SET slot = 2, state = 'ready' WHERE tenant_id = $1 AND id = $2`, tenantA, ids["other-state"])

	// A slot cleared or moved by nava_app: the worker's (A3-5 demote step 6).
	exec(t, super, `UPDATE record_index_fields SET slot = 2, state = 'ready' WHERE id = $1`, ids["clear"])
	refused("clear a ready field's slot", `UPDATE record_index_fields SET slot = NULL WHERE tenant_id = $1 AND id = $2`, tenantA, ids["clear"])
	refused("clear a slot with state promoting", `UPDATE record_index_fields SET slot = NULL, state = 'promoting' WHERE tenant_id = $1 AND id = $2`, tenantA, ids["clear"])
	exec(t, super, `UPDATE record_index_fields SET state = 'demoting' WHERE id = $1`, ids["clear"])
	refused("clear a demoting field's slot", `UPDATE record_index_fields SET slot = NULL, state = 'ready' WHERE tenant_id = $1 AND id = $2`, tenantA, ids["clear"])
	exec(t, super, `UPDATE record_index_fields SET slot = NULL, state = 'ready' WHERE id = $1`, ids["clear"])
	if n, err := execIn(app, tenantA, setSlot, tenantA, 2, ids["move"]); err != nil || n != 1 {
		t.Fatalf("nava_app promotes a second field: rows %d, err %v", n, err)
	}
	exec(t, super, `UPDATE record_index_fields SET state = 'ready' WHERE id = $1`, ids["move"])
	exec(t, super, `UPDATE record_index_fields SET slot = NULL, state = 'ready' WHERE id = $1`, ids["ok"])
	refused("move a slot", `UPDATE record_index_fields SET slot = 1, state = 'promoting' WHERE tenant_id = $1 AND id = $2`, tenantA, ids["move"])

	// A field already reading from its slot is never given another.
	exec(t, super, `UPDATE record_index_fields SET slot = 1, storage = 'slot' WHERE id = $1`, ids["slot-storage"])
	exec(t, super, `UPDATE record_index_fields SET slot = NULL WHERE id = $1`, ids["move"])
	refused("re-slot a slot-storage field", setSlot, tenantA, 2, ids["slot-storage"])

	// Nothing the refusals touched changed.
	if got := queryString(t, super, `SELECT coalesce(string_agg(field_key || '=' || coalesce(slot::text, '-'), ',' ORDER BY field_key), '')
		FROM record_index_fields WHERE slot IS NOT NULL`); got != "f_slot-storage=1" {
		t.Errorf("slots after the refusals = %s, want only f_slot-storage=1", got)
	}

	// The worker clears a demoted field's slot (A3-5 demote step 6), and a
	// state-only write by nava_app never reaches the guard.
	worker := asRole(t, "nava_worker")
	exec(t, super, `UPDATE record_index_fields SET storage = 'side', state = 'demoting' WHERE id = $1`, ids["slot-storage"])
	if n, err := execIn(worker, tenantA, `UPDATE record_index_fields SET slot = NULL, state = 'ready' WHERE tenant_id = $1 AND id = $2`, tenantA, ids["slot-storage"]); err != nil || n != 1 {
		t.Errorf("worker clears the slot: rows %d, err %v", n, err)
	}
	if n, err := execIn(app, tenantA, `UPDATE record_index_fields SET state = 'ready', progress = 100 WHERE tenant_id = $1 AND id = $2`, tenantA, ids["backfilling"]); err != nil || n != 1 {
		t.Errorf("nava_app flips state only: rows %d, err %v", n, err)
	}
}

// The migration goes down to the version before it and up again; down
// leaves neither the trigger nor its function.
func TestTICK1218SlotGuardDownUp(t *testing.T) {
	m := freshCluster(t)
	migrateAll(t, m)
	super := superNava(t)
	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	const present = `SELECT (SELECT count(*) FROM pg_trigger WHERE tgname = 'record_index_fields_slot_guard')::text || '/' ||
		(SELECT count(*) FROM pg_proc WHERE proname = 'record_index_fields_slot_guard')::text`
	if got := queryString(t, super, present); got != "1/1" {
		t.Fatalf("after up: trigger/function = %s, want 1/1", got)
	}
	if _, err := p.DownTo(context.Background(), beforeSlotGuardVersion); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := queryString(t, super, present); got != "0/0" {
		t.Errorf("after down: trigger/function = %s, want 0/0", got)
	}
	if _, err := p.Up(context.Background()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := queryString(t, super, present); got != "1/1" {
		t.Errorf("after up again: trigger/function = %s, want 1/1", got)
	}
}
