//go:build integration

package dbtest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/preupgrade"
)

// TICK-893: preupgrade.StoredMarkers against real PostgreSQL, as the
// bootstrap superuser, as nava_migrator, and on schemas older than the
// numbering_mode and categories columns.

const (
	markerStates = `{"initial":"open","states":["open","closed"],"transitions":[{"from":"open","to":"closed"}]}`
	markerFixed  = `{"state":"state"}`
	markerHead   = `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["state"],"properties":{"state":{"type":"string","enum":["open","closed"]},`
	schemaOK     = markerHead + `"d":{"type":"string","format":"date","x-nava-filterable":true}}}`
	schemaSearch = markerHead + `"s":{"type":"string","x-nava-searchable":true}}}`
	schemaNested = markerHead + `"o":{"type":"object","properties":{"a":{"type":"string","x-nava-filterable":true}}}}}`
	// The searchable key with its hyphen written as a JSON escape: the same key to Compile.
	schemaEscaped = markerHead + `"s":{"type":"string","x-nava\u002dsearchable":true}}}`
)

// seedMarkerVersion writes a tenant with one type whose only version has the
// schema. The writes skip triggers (replica role), so the audit commit check
// of a migrated schema does not ask for config entries a fixture has no use for.
func seedMarkerVersion(t *testing.T, super *pgx.Conn, tenant, schema string) {
	t.Helper()
	// platform-entry: none (replica role: commit checks do not fire)
	execReplica(t, super, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", tenant)
	execReplica(t, super, insertTypeRaw, tenant, "ticket", "TCK")
	execReplica(t, super, `INSERT INTO entity_definition_versions
		(tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat)
		VALUES ($1, $1, $1, 1, $2::text::json, $3, $4::jsonb, $5::jsonb, 'initial')`,
		tenant, schema, schemaSum(schema), markerFixed, markerStates)
}

func findMarkers(t *testing.T, conn *pgx.Conn) ([]preupgrade.Finding, error) {
	t.Helper()
	return preupgrade.StoredMarkers(context.Background(), conn)
}

func TestPreupgradeStoredMarkers(t *testing.T) {
	migratedCluster(t)
	super := superNava(t)
	seedMarkerVersion(t, super, tenantA, schemaSearch)
	seedMarkerVersion(t, super, tenantB, schemaNested)
	seedMarkerVersion(t, super, tenantC, schemaOK)
	const tenantEsc = "0190a000-0000-7000-8000-0000000000e1"
	seedMarkerVersion(t, super, tenantEsc, schemaEscaped)

	got, err := findMarkers(t, super)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("findings = %v, want the three refused versions (one with an escaped key)", got)
	}
	seen := map[string]string{}
	for _, f := range got {
		seen[f.TenantID.String()] = f.Code
	}
	if seen[tenantA] != "searchable_not_available" || seen[tenantB] != "filterable_field_not_top_level" || seen[tenantEsc] != "searchable_not_available" || len(seen) != 3 {
		t.Errorf("codes by tenant = %v", seen)
	}
}

// nava_migrator is NOBYPASSRLS and every tenant table is FORCE RLS: it must
// get an error, not an empty "ok".
func TestPreupgradeStoredMarkersAsMigratorFails(t *testing.T) {
	migratedCluster(t)
	super := superNava(t)
	seedMarkerVersion(t, super, tenantA, schemaSearch)

	got, err := findMarkers(t, asRole(t, "nava_migrator"))
	if err == nil {
		t.Fatalf("nava_migrator got no error and findings %v; it must not see an empty table as ok", got)
	}
}

func TestPreupgradeStoredMarkersOlderSchemas(t *testing.T) {
	for _, tc := range []struct{ name, before string }{
		{"before numbering_mode", "20261110040000_entity_definitions_numbering_mode.sql"},
		{"before categories", "20261211070000_entity_definition_versions_categories.sql"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := freshCluster(t)
			if err := migrateOnlyFS(t, m, migrationsBefore(t, tc.before)); err != nil {
				t.Fatalf("migrate to before %s: %v", tc.before, err)
			}
			super := superNava(t)
			seedMarkerVersion(t, super, tenantA, schemaSearch)
			seedMarkerVersion(t, super, tenantC, schemaOK)
			got, err := findMarkers(t, super)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].TenantID.String() != tenantA {
				t.Fatalf("findings = %v, want only tenant A's", got)
			}
		})
	}
}

func TestPreupgradeStoredMarkersNoTable(t *testing.T) {
	m := freshCluster(t)
	if err := migrateOnlyFS(t, m, migrationsBefore(t, "20261031150000_entity_definitions.sql")); err != nil {
		t.Fatal(err)
	}
	got, err := findMarkers(t, superNava(t))
	if err != nil || len(got) != 0 {
		t.Fatalf("findings = %v, err = %v; want none", got, err)
	}
}
