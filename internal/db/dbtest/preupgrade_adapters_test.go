//go:build integration

package dbtest

import (
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/preupgrade"
)

// TICK-1667 (ADR-023 D17, CI-A4): preupgrade.StoredConnectors against real
// PostgreSQL, with this release's catalogue.

func TestPreupgradeStoredConnectors(t *testing.T) {
	migratedCluster(t)
	super := superNava(t)
	for _, tenant := range []string{tenantA, tenantB, tenantC} {
		// platform-entry: none (replica role: commit checks do not fire)
		execReplica(t, super, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", tenant)
	}
	const insert = "INSERT INTO tenant_adapter (tenant_id, adapter_key, enabled, adapter_version) VALUES ($1, $2, $3, $4)"
	execReplica(t, super, insert, tenantA, "webhook.generic", true, 2)
	execReplica(t, super, insert, tenantA, "webhook.gone", true, 1)
	execReplica(t, super, insert, tenantB, "webhook.generic", false, 7) // off, and still in the way
	execReplica(t, super, insert, tenantC, "webhook.generic", true, 1)

	found, err := preupgrade.StoredConnectors(t.Context(), super, catalog.Has)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range found {
		got = append(got, f.String())
	}
	want := []string{
		"tenant " + tenantA + " connector webhook.generic version 2",
		"tenant " + tenantA + " connector webhook.gone version 1",
		"tenant " + tenantB + " connector webhook.generic version 7",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}

	// A role that row-level security filters must get an error, not "ok".
	if found, err := preupgrade.StoredConnectors(t.Context(), asRole(t, "nava_migrator"), catalog.Has); err == nil {
		t.Errorf("nava_migrator got no error and %v", found)
	}
}

// A database from before the table, or an empty one, has nothing to list.
func TestPreupgradeStoredConnectorsNoTable(t *testing.T) {
	m := freshCluster(t)
	if err := migrateOnlyFS(t, m, migrationsBefore(t, "20261031150000_entity_definitions.sql")); err != nil {
		t.Fatal(err)
	}
	found, err := preupgrade.StoredConnectors(t.Context(), superNava(t), catalog.Has)
	if err != nil || len(found) != 0 {
		t.Errorf("found %v, err = %v; want none", found, err)
	}
}
