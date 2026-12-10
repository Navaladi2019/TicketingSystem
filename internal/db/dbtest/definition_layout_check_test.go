//go:build integration

package dbtest

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// TICK-1455: a version's layout is a JSON object or NULL, for every role.
func TestTICK1455LayoutMustBeAnObject(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedIdentity(t, super, tenantA)
	exec(t, super, insertType, tenantA, "ticket", "TCK")
	app := asRole(t, "nava_app")

	const constraint = "entity_definition_versions_layout_check"
	if got := queryString(t, super, `SELECT coalesce(string_agg(convalidated::text, ','), 'missing') FROM pg_constraint
		WHERE conrelid = 'entity_definition_versions'::regclass AND conname = '`+constraint+`'`); got != "true" {
		t.Errorf("%s validated = %s, want true", constraint, got)
	}
	// Tenant $1 (also the version and type id), version $2, layout $3.
	const insert = `WITH v AS (INSERT INTO entity_definition_versions
		(tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by, layout)
		VALUES ($1, gen_random_uuid(), $1, $2, '{"type": "object"}', sha256('{"type": "object"}'), '{}', '{}', CASE WHEN $2 = 1 THEN 'initial' ELSE 'compatible' END, $1, $3::jsonb)) ` +
		configEntry + ` VALUES ($1, gen_random_uuid(), 'config', 'publish', 'entity_definition', $1, $2, 'system', 'system', sha256(''::bytea))`
	for _, bad := range []string{`[]`, `null`, `"x"`, `1`, `true`} {
		_, err := execIn(app, tenantA, insert, tenantA, 1, bad)
		wantSQLState(t, "layout = "+bad, err, "23514")
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.ConstraintName != constraint {
			t.Errorf("layout = %s: refused by %s, want %s", bad, pe.ConstraintName, constraint)
		}
		_, err = execIn(super, "", insert, tenantA, 1, bad)
		wantSQLState(t, "superuser, layout = "+bad, err, "23514")
	}
	for i, good := range []any{nil, `{}`, `{"format": 1}`} {
		if _, err := execIn(app, tenantA, insert, tenantA, i+1, good); err != nil {
			t.Errorf("control: layout = %v: %v; want accepted", good, err)
		}
	}
}

// TICK-1455 (ADR-004 R3): nava_onboard cannot read a version back, yet the
// hash on its entry is the one the stored row recomputes to.
func TestTICK1455OnboardingEntryHashRecomputes(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4)
	tenant := uuid.New()
	if _, err := s.Begin(t.Context(), tenant, []byte("h"), nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := onboard.SeedEntityTypes(t.Context(), s, tenant); err != nil {
		t.Fatal(err)
	}
	// A retry inserts nothing and writes no second entry.
	if err := onboard.SeedEntityTypes(t.Context(), s, tenant); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND subject_type = 'entity_definition'`, tenant); n != 3 {
		t.Errorf("%d entries, want 3", n)
	}
	if n := countRows(t, `SELECT count(*) FROM audit_log l JOIN entity_definition_versions v
		ON v.tenant_id = l.tenant_id AND v.definition_id = l.subject_id AND v.version = l.version_after
		WHERE l.tenant_id = $1 AND l.subject_type = 'entity_definition' AND l.source = 'onboarding' AND l.diff IS NULL
		AND l.content_sha256 = sha256(convert_to(jsonb_build_object(
			'schema_sha256', encode(v.schema_sha256, 'hex'), 'fixed_columns', v.fixed_columns, 'states', v.states,
			'layout', NULL, 'number_format', NULL)::text, 'UTF8'))`, tenant); n != 3 {
		t.Errorf("%d onboarding entries hash to their stored version, want 3", n)
	}
}
