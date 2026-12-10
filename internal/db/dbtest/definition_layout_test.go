//go:build integration

package dbtest

import (
	"io/fs"
	"maps"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// definitionLayoutMigration adds entity_definition_versions.layout (TICK-1425).
const definitionLayoutMigration = "20261210120000_entity_definition_versions_layout.sql"

// beforeDefinitionLayout returns m without nava_app's INSERT grant on
// entity_definition_versions.layout when fsys lacks the migration that adds
// the column: the grants applier refuses a listed column that does not exist.
func beforeDefinitionLayout(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	if _, err := fs.Stat(fsys, definitionLayoutMigration); err == nil {
		return m
	}
	const role, table = "nava_app", "entity_definition_versions"
	r, ok := m.Roles[role]
	if !ok {
		return m
	}
	privs, ok := r.Tables[table]
	if !ok {
		return m
	}
	p := maps.Clone(privs)
	p["INSERT"] = slices.DeleteFunc(slices.Clone(privs["INSERT"]), func(c string) bool { return c == "layout" })
	r.Tables = maps.Clone(r.Tables)
	r.Tables[table] = p
	gm := *m
	gm.Roles = maps.Clone(m.Roles)
	gm.Roles[role] = r
	return &gm
}

// The manifest applies on the schema just before the layout column, and the
// upgrade from there lets nava_app insert a layout but never change one.
func TestTICK1425GrantsApplyBeforeAndAfterLayout(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, definitionLayoutMigration)); err != nil {
		t.Fatalf("migrate with grants to before %s: %v", definitionLayoutMigration, err)
	}
	migrateAll(t, m)
	super := superNava(t)
	if !queryBool(t, super, `SELECT has_column_privilege('nava_app', 'entity_definition_versions', 'layout', 'INSERT')`) {
		t.Error("nava_app cannot insert entity_definition_versions.layout")
	}
	if queryBool(t, super, `SELECT has_column_privilege('nava_app', 'entity_definition_versions', 'layout', 'UPDATE')`) {
		t.Error("nava_app can update entity_definition_versions.layout: a version is immutable")
	}
	if got := queryString(t, super, `SELECT format_type(atttypid, atttypmod) || ' ' || attnotnull::text FROM pg_attribute
		WHERE attrelid = 'entity_definition_versions'::regclass AND attname = 'layout'`); got != "jsonb false" {
		t.Errorf("layout column = %q, want nullable jsonb", got)
	}
}
