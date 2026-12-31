//go:build integration

package dbtest

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1836 (ADR-017-E5 E5-3), CI-X30: at a company sign-in nava_portal
// updates the address of the people who sign in that way, and nothing else.

const (
	addressUpdateMigration = "20261227100000_external_address_update.sql"
	addressUpdateBefore    = 20261226203312
)

// beforeAddressUpdate returns the grants as they were before TICK-1836 when
// fsys lacks its migration.
func beforeAddressUpdate(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	if _, err := fs.Stat(fsys, addressUpdateMigration); err == nil {
		return m
	}
	gm := *m
	gm.Roles = maps.Clone(m.Roles)
	portal := gm.Roles["nava_portal"]
	portal.Tables = maps.Clone(portal.Tables)
	for _, tbl := range []string{"principals", "external_identity"} {
		if privs, ok := portal.Tables[tbl]; ok {
			privs = maps.Clone(privs)
			delete(privs, "UPDATE")
			portal.Tables[tbl] = privs
		}
	}
	gm.Roles["nava_portal"] = portal
	return &gm
}

// seedCompanyPeople adds to portalFixture, in each tenant, a person who signs
// in at the company and a guest. $1's emailed-code person is there already.
func seedCompanyPeople(t *testing.T, super *pgx.Conn, tenants ...string) {
	t.Helper()
	for _, tenant := range tenants {
		for method, connection := range map[string]any{"oidc": tenant, "guest": nil} {
			exec(t, super, `INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at)
				VALUES ($1::uuid, md5($2::text || $1::text)::uuid, 'external', $2::text || '@old.test', true, now())`, tenant, method)
			exec(t, super, `INSERT INTO external_identity (tenant_id, id, principal_id, method, connection_id, subject, email_domain, state)
				VALUES ($1::uuid, md5($2::text || $1::text)::uuid, md5($2::text || $1::text)::uuid, $2::text, $3::uuid, 'sub', 'old.test', 'active')`, tenant, method, connection)
		}
	}
}

func TestTICK1836PortalUpdatesCompanyAddressesOnly(t *testing.T) {
	super := portalFixture(t)
	seedCompanyPeople(t, super, tenantA, tenantB)
	id := func(method, tenant string) string {
		return queryString(t, super, "SELECT md5($1::text || $2::text)::uuid::text", method, tenant)
	}
	const (
		address = "UPDATE principals SET email = 'x@new.test' WHERE id = $1"
		domain  = "UPDATE external_identity SET email_domain = 'new.test' WHERE id = $1"
	)
	for _, c := range []struct {
		name, tenant, sql, id string
		want                  int64
	}{
		{"the address of a company's person", tenantA, address, id("oidc", tenantA), 1},
		{"the domain of a company's person", tenantA, domain, id("oidc", tenantA), 1},
		{"tenant B's address", tenantA, address, id("oidc", tenantB), 0},
		{"tenant B's domain", tenantA, domain, id("oidc", tenantB), 0},
		{"the address with no tenant", "", address, id("oidc", tenantA), 0},
		{"the domain with no tenant", "", domain, id("oidc", tenantA), 0},
		{"a member of staff's address", tenantA, address, tenantA, 0},
		{"an emailed-code person's address", tenantA, address, outsideOf(t, super, tenantA), 0},
		{"an emailed-code person's domain", tenantA, domain, tenantA, 0},
		{"a guest's address", tenantA, address, id("guest", tenantA), 0},
		{"a guest's domain", tenantA, domain, id("guest", tenantA), 0},
	} {
		if n := queryString(t, super, "SELECT ((SELECT count(*) FROM principals WHERE id = $1::uuid) + (SELECT count(*) FROM external_identity WHERE id = $1::uuid))::text", c.id); n == "0" {
			t.Fatalf("%s: no such row to update", c.name)
		}
		if n, err := asRoleIn(t, super, "nava_portal", c.tenant, c.sql, c.id); err != nil || n != c.want {
			t.Errorf("%s: %d rows, %v; want %d, nil", c.name, n, err, c.want)
		}
	}

	// With no WHERE, only the policy decides: one row, tenant A's own
	// (TICK-1726).
	for sql, changed := range map[string]string{
		"UPDATE principals SET email = 'all@new.test'":           "SELECT coalesce(string_agg(id::text, ','), '') FROM principals WHERE email = 'all@new.test'",
		"UPDATE external_identity SET email_domain = 'all.test'": "SELECT coalesce(string_agg(id::text, ','), '') FROM external_identity WHERE email_domain = 'all.test'",
	} {
		err := rolledBack(t, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), "SELECT set_config('app.tenant_id', $1, true)", tenantA); err != nil {
				return err
			}
			if _, err := tx.Exec(t.Context(), "SET LOCAL ROLE nava_portal"); err != nil {
				return err
			}
			tag, err := tx.Exec(t.Context(), sql)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(t.Context(), "RESET ROLE"); err != nil {
				return err
			}
			var ids string
			if err := tx.QueryRow(t.Context(), changed).Scan(&ids); err != nil {
				return err
			}
			if tag.RowsAffected() != 1 || ids != id("oidc", tenantA) {
				t.Errorf("%s: %d rows (%s), want tenant A's company person alone", sql, tag.RowsAffected(), ids)
			}
			return nil
		})
		if err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}

	// No other column, one at a time.
	for table, column := range map[string]string{"principals": "email", "external_identity": "email_domain"} {
		others := strings.Split(queryString(t, super, `SELECT string_agg(attname, ',' ORDER BY attnum) FROM pg_attribute
			WHERE attrelid = $1::regclass AND attnum > 0 AND NOT attisdropped AND attname <> $2 AND attgenerated = ''`, table, column), ",")
		if !slices.Contains(others, "tenant_id") {
			t.Fatalf("%s: columns %v", table, others)
		}
		for _, other := range others {
			_, err := asRoleIn(t, super, "nava_portal", tenantA, "UPDATE "+table+" SET "+ident(other)+" = NULL")
			wantSQLState(t, "nava_portal updates "+table+"."+other, err, "42501")
		}
	}
}

// The gate reports either policy when it is lost: every changed address would
// then fail its sign-in.
func TestTICK1836GateReportsALostPolicy(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	for policy, table := range map[string]string{
		"principals_external_address_update": "principals", "external_identity_address_update": "external_identity",
	} {
		if err := rolledBack(t, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), "DROP POLICY "+policy+" ON "+table); err != nil {
				return err
			}
			problems, _, err := catalog.PolicyProblems(t.Context(), tx)
			if want := []string{"public." + table + "." + policy + " is missing"}; !slices.Equal(problems, want) {
				t.Errorf("without %s: %q, want %q", policy, problems, want)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// Down leaves the policies of before, and up again brings both back.
func TestTICK1836AddressUpdateDown(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superNava(t)
	policies := func() string {
		return queryString(t, super, `SELECT string_agg(concat_ws(' ', tablename, policyname, cmd, qual, with_check), E'\n' ORDER BY tablename, policyname)
			FROM pg_policies WHERE schemaname = 'public'`)
	}
	updates := func() string {
		return queryString(t, super, `SELECT coalesce(string_agg(policyname, ' ' ORDER BY policyname COLLATE "C"), '') FROM pg_policies
			WHERE schemaname = 'public' AND policyname IN ('external_identity_address_update', 'principals_external_address_update')`)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	const both = "external_identity_address_update principals_external_address_update"
	before := policies()
	if got := updates(); got != both {
		t.Fatalf("after up: %q, want %q", got, both)
	}
	if _, err := p.DownTo(t.Context(), addressUpdateBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := updates(); got != "" {
		t.Errorf("after down: %q, want none", got)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := policies(); got != before {
		t.Errorf("after up again:\n%s\nwant\n%s", got, before)
	}
}
