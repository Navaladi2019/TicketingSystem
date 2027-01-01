//go:build integration

package dbtest

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
)

// TICK-1724 (ADR-017-E4): nava_worker reads how a person signs in, never the
// code's hash beside it, and nava_app may replace that hash.

// identityMethodBefore is the version just before
// 20270101214922_external_identity_worker_select.sql: main's newest.
const identityMethodBefore = 20270101160000

const identitySelectRoles = `SELECT array_to_string(roles, ',') FROM pg_policies
	WHERE schemaname = 'public' AND tablename = 'external_identity' AND policyname = 'external_identity_select'`

func TestTICK1724WorkerReadsTheMethodOnly(t *testing.T) {
	super := portalFixture(t)
	worker := asRole(t, "nava_worker")
	read := func(tenant, where string, args ...any) (got string) {
		t.Helper()
		if err := inTenantTx(worker, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT coalesce(string_agg(tenant_id || ' ' || principal_id || ' ' || method, ','), '')
				FROM external_identity WHERE `+where, args...).Scan(&got)
		}); err != nil {
			t.Fatalf("nava_worker reads external_identity in %q: %v", tenant, err)
		}
		return got
	}
	if got, want := read(tenantA, "true"), tenantA+" "+outsideOf(t, super, tenantA)+" email"; got != want {
		t.Errorf("tenant A's worker reads %q, want its own row only: %q", got, want)
	}
	if got := read(tenantA, "tenant_id = $1", tenantB); got != "" {
		t.Errorf("tenant A's worker reads tenant B's %q", got)
	}
	if got := read("", "true"); got != "" {
		t.Errorf("with no tenant the worker reads %q", got)
	}
	for _, q := range []string{
		"SELECT subject FROM external_identity",
		"SELECT method FROM external_identity WHERE subject = 'pat@acme.test'", // no oracle either
		"SELECT state FROM external_identity",
		"SELECT * FROM external_identity",
		"UPDATE external_identity SET method = 'email'",
		"UPDATE external_identity SET subject = 'x'",
		"DELETE FROM external_identity",
	} {
		_, err := execIn(worker, tenantA, q)
		wantSQLState(t, "nava_worker: "+q, err, "42501")
	}
}

func TestTICK1724AppReplacesASubjectInItsTenantOnly(t *testing.T) {
	super := portalFixture(t)
	app := asRole(t, "nava_app")
	if n, err := execIn(app, tenantA, "UPDATE external_identity SET subject = 'new-hash' WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
		t.Errorf("tenant A replaces tenant B's subject: %d rows, %v; want 0", n, err)
	}
	if n, err := execIn(app, tenantA, "UPDATE external_identity SET subject = 'new-hash'"); err != nil || n != 1 {
		t.Errorf("tenant A replaces its subject: %d rows, %v; want its 1", n, err)
	}
	if got := queryString(t, super, "SELECT subject FROM external_identity WHERE tenant_id = $1", tenantB); got != "pat@acme.test" {
		t.Errorf("tenant B's subject is %q after tenant A's updates", got)
	}
	for _, col := range []string{"method = 'email'", "principal_id = principal_id", "tenant_id = tenant_id"} {
		_, err := execIn(app, tenantA, "UPDATE external_identity SET "+col)
		wantSQLState(t, "nava_app: UPDATE "+col, err, "42501")
	}
}

// Down names the four roles S71 left, and Up gives the worker the policy back.
func TestTICK1724IdentitySelectDownAndUp(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superNava(t)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	roles := func(when string, want ...string) {
		t.Helper()
		got := queryString(t, super, identitySelectRoles)
		have := strings.Split(got, ",")
		if len(have) != len(want) {
			t.Errorf("%s: external_identity_select is for %s, want %v", when, got, want)
		}
		for _, r := range want {
			if !strings.Contains(","+got+",", ","+r+",") {
				t.Errorf("%s: external_identity_select leaves out %s: %s", when, r, got)
			}
		}
	}
	s71 := []string{"nava_app", "nava_portal", "nava_erasure", "nava_onboard"}
	roles("migrated", append(s71, "nava_worker")...)
	if _, err := p.DownTo(t.Context(), identityMethodBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	roles("after down", s71...)
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	roles("up again", append(s71, "nava_worker")...)
}
