//go:build integration

package dbtest

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
)

// TICK-1510 (P17-01, ADR-017 D2): row-level security hides principals rows of
// kind external (outside users) from nava_groupsync, and only from it.

const (
	outsideUsersVersion    = 20261210205000
	outsideUsersMigration  = "20261210205000_principals_hide_outside_users.sql"
	principalKindMigration = "20261205172632_principal_kind.sql"
)

// frozenPrincipalsSelect is applyPrincipals' SELECT (internal/groupsync/
// apply.go) as it was before TICK-1510, frozen: a group sync built before the
// change runs it, and scans keycloak_user_id into a Go string. Never edit it.
const frozenPrincipalsSelect = `SELECT id, keycloak_user_id, email, enabled, federated_links, deleted_at IS NOT NULL, kind, display_name FROM principals WHERE tenant_id = $1::uuid`

// staffPrincipals reads tenant A's principals as that build does.
func staffPrincipals(conn *pgx.Conn) (map[string]string, error) {
	out := map[string]string{}
	err := inTenantTx(conn, tenantA, func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), frozenPrincipalsSelect, tenantA)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, kc, kind string
			var email, name *string
			var enabled, deleted bool
			var links []byte
			if err := rows.Scan(&id, &kc, &email, &enabled, &links, &deleted, &kind, &name); err != nil {
				return err
			}
			out[kc] = kind
		}
		return rows.Err()
	})
	return out, err
}

const (
	outsideA = "00000000-0000-4000-8000-0000000017a1"
	outsideB = "00000000-0000-4000-8000-0000000017b1"

	insertOutside = `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at)
		VALUES ($1, $2, 'external', NULL, 'outside@example.test', true, now())`
)

// seedOutsideUsers adds an outside user to each of tenants A and B, beside a
// member of staff each and an integration in A.
func seedOutsideUsers(t *testing.T) *pgx.Conn {
	t.Helper()
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedIdentity(t, super, tenantA, tenantB)
	exec(t, super, insertOutside, tenantA, outsideA)
	exec(t, super, insertOutside, tenantB, outsideB)
	exec(t, super, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, enabled, synced_at)
		VALUES ($1, gen_random_uuid(), 'integration', 'kc-integration', true, now())`, tenantA)
	return super
}

// principalIDs is the ids of the principals rows where holds for conn in a
// transaction of tenant ("" sets none).
func principalIDs(t *testing.T, conn *pgx.Conn, tenant string) []string {
	t.Helper()
	var ids []string
	if err := inTenantTx(conn, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), "SELECT id::text FROM principals ORDER BY id")
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}); err != nil {
		t.Fatalf("read principals with tenant '%s': %v", tenant, err)
	}
	return ids
}

// allPrincipalIDs is tenant's principals ids past RLS.
func allPrincipalIDs(t *testing.T, super *pgx.Conn, tenant, where string) string {
	t.Helper()
	return queryString(t, super, "SELECT coalesce(string_agg(id::text, ',' ORDER BY id), '') FROM principals WHERE tenant_id = $1 AND "+where, tenant)
}

// wantRLSRefusal fails unless err is the row-level security error, and not
// the privilege error of the same SQLSTATE.
func wantRLSRefusal(t *testing.T, what string, err error) {
	t.Helper()
	if sqlState(err) != "42501" || !strings.Contains(err.Error(), `row-level security policy for table "principals"`) {
		t.Errorf("%s: err = %v, want a row-level security refusal on principals", what, err)
	}
}

// Old build (CI-X5): a group sync built before TICK-1510 reads every member
// of staff of its tenant, and no outside user, whose NULL Keycloak id it
// cannot scan.
func TestTICK1510OldBuildReadsStaffOnly(t *testing.T) {
	seedOutsideUsers(t)
	got, err := staffPrincipals(asRole(t, "nava_groupsync"))
	if err != nil {
		t.Fatalf("the frozen SELECT: %v", err)
	}
	if len(got) != 2 || got["kc-user"] != "user" || got["kc-integration"] != "integration" {
		t.Errorf("principals read = %v, want kc-user and kc-integration", got)
	}
}

// Red proof, and the Down migration: it restores the policies of before
// exactly, and under them the same SELECT fails on the NULL id.
func TestTICK1510OldPoliciesFailTheOldBuild(t *testing.T) {
	super := seedOutsideUsers(t)
	m := manifest(t)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)),
		db.Migrations(), goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplyVersion(context.Background(), outsideUsersVersion, false); err != nil {
		t.Fatalf("down: %v", err)
	}
	pred := catalog.TenantPred("tenant_id")
	external := "(" + pred + " AND (kind = 'external'::text))" // TICK-1534's, which this Down leaves alone
	// TICK-1836's, left alone too.
	address := catalog.PinnedTenantPolicies()["public.principals.principals_external_address_update"]
	app := "(" + pred + " AND (kind = 'app'::text))" // TICK-1684's, left alone too.
	want := "principals_app_insert INSERT nava_app  " + app + "\n" +
		"principals_app_update UPDATE nava_app " + app + " " + app + "\n" +
		"principals_external_address_update UPDATE nava_portal " + address.Qual + " " + address.Check + "\n" +
		"principals_external_insert INSERT nava_portal  " + external + "\n" +
		"principals_external_select SELECT nava_portal " + external + " \n" +
		"principals_external_update UPDATE nava_app " + external + " " + external + "\n" +
		"principals_insert INSERT nava_groupsync  " + pred + "\n" +
		"principals_select SELECT nava_app,nava_groupsync,nava_worker " + pred + " \n" +
		"principals_update UPDATE nava_groupsync " + pred + " " + pred
	if got := queryString(t, super, `SELECT string_agg(concat_ws(' ', policyname, cmd,
			(SELECT string_agg(r::text, ',' ORDER BY r::text) FROM unnest(roles) r), coalesce(qual, ''), coalesce(with_check, '')), E'\n' ORDER BY policyname)
		FROM pg_policies WHERE schemaname = 'public' AND tablename = 'principals'`); got != want {
		t.Errorf("policies after down:\n%s\nwant:\n%s", got, want)
	}
	if _, err := staffPrincipals(asRole(t, "nava_groupsync")); err == nil || !strings.Contains(err.Error(), "cannot scan NULL into *string") {
		t.Errorf("the frozen SELECT under the old policies: err = %v, want a NULL scan error", err)
	}
}

// nava_groupsync cannot see, change or create an outside user of its own
// tenant; a member of staff it still can.
func TestTICK1510GroupSyncNeverTouchesOutsideUsers(t *testing.T) {
	super := seedOutsideUsers(t)
	sync := asRole(t, "nava_groupsync")
	if got, want := strings.Join(principalIDs(t, sync, tenantA), ","), allPrincipalIDs(t, super, tenantA, "kind <> 'external'"); got != want {
		t.Errorf("nava_groupsync sees %s, want A's staff only: %s", got, want)
	}
	for _, where := range []string{"id = '" + outsideA + "'", "kind = 'external'", "keycloak_user_id IS NULL"} {
		n, err := execIn(sync, tenantA, "UPDATE principals SET enabled = false, deleted_at = now() WHERE "+where)
		if err != nil || n != 0 {
			t.Errorf("UPDATE where %s: %d rows, %v; want 0, nil", where, n, err)
		}
	}
	const insert = `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, enabled, synced_at)
		VALUES ($1, gen_random_uuid(), $2, $3, true, now())`
	_, err := execIn(sync, tenantA, insert, tenantA, "external", nil)
	wantRLSRefusal(t, "INSERT kind external", err)
	_, err = execIn(sync, tenantA, insert, tenantA, "external", "kc-new")
	wantRLSRefusal(t, "INSERT kind external with a Keycloak id", err)
	if n, err := execIn(sync, tenantA, insert, tenantA, "user", "kc-new"); err != nil || n != 1 {
		t.Errorf("the same INSERT with kind user: %d rows, %v; want 1, nil", n, err)
	}
	if got := allPrincipalIDs(t, super, tenantA, "kind = 'external' AND enabled AND deleted_at IS NULL"); got != outsideA {
		t.Errorf("A's live outside users = %s, want %s", got, outsideA)
	}
}

// Even with UPDATE on kind, nava_groupsync cannot turn a member of staff into
// an outside user. No SELECT policy masks the refusal: WITH CHECK makes it.
func TestTICK1510GroupSyncNeverMakesStaffExternal(t *testing.T) {
	super := seedOutsideUsers(t)
	exec(t, super, "GRANT UPDATE (kind) ON principals TO nava_groupsync")
	sync := asRole(t, "nava_groupsync")
	// No WHERE and no RETURNING, so PostgreSQL applies only the UPDATE
	// policy to the new row, not the SELECT one as well.
	_, err := execIn(sync, tenantA, "UPDATE principals SET kind = 'external'")
	wantRLSRefusal(t, "staff to external", err)
	_, err = execIn(sync, tenantA, "UPDATE principals SET kind = 'external' WHERE id = $1", tenantA)
	wantRLSRefusal(t, "staff to external by id", err)
	if n, err := execIn(sync, tenantA, "UPDATE principals SET kind = 'integration' WHERE id = $1", tenantA); err != nil || n != 1 {
		t.Errorf("control, staff to integration: %d rows, %v; want 1, nil", n, err)
	}
}

// Tenant wall: in A's transaction none of B's rows exist for nava_groupsync,
// staff or outside, and with no tenant none do.
func TestTICK1510TenantWall(t *testing.T) {
	super := seedOutsideUsers(t)
	sync := asRole(t, "nava_groupsync")
	if ids := principalIDs(t, sync, ""); len(ids) != 0 {
		t.Errorf("no tenant set: nava_groupsync sees %v", ids)
	}
	for what, q := range map[string]string{"staff": tenantB, "outside": outsideB} {
		var n int
		if err := inTenantTx(sync, tenantA, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), "SELECT count(*) FROM principals WHERE tenant_id = $1 AND id = $2", tenantB, q).Scan(&n)
		}); err != nil || n != 0 {
			t.Errorf("B's %s row from A: %d, %v; want 0, nil", what, n, err)
		}
		if n, err := execIn(sync, tenantA, "UPDATE principals SET enabled = false WHERE tenant_id = $1 AND id = $2", tenantB, q); err != nil || n != 0 {
			t.Errorf("update B's %s row from A: %d rows, %v; want 0, nil", what, n, err)
		}
	}
	_, err := execIn(sync, tenantA, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, enabled, synced_at)
		VALUES ($1, gen_random_uuid(), 'user', 'kc-x', true, now())`, tenantB)
	wantRLSRefusal(t, "insert a B row from A", err)
	if got := queryString(t, super, "SELECT count(*)::text FROM principals WHERE tenant_id = $1 AND enabled", tenantB); got != "2" {
		t.Errorf("B's enabled principals = %s, want 2", got)
	}
}

// nava_app and nava_worker see every principal of their own tenant, outside
// users included, and no other; principals_select names exactly them.
func TestTICK1510OtherRolesUnchanged(t *testing.T) {
	super := seedOutsideUsers(t)
	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		for _, tenant := range []string{tenantA, tenantB} {
			if got, want := strings.Join(principalIDs(t, conn, tenant), ","), allPrincipalIDs(t, super, tenant, "true"); got != want {
				t.Errorf("%s in %s sees %s, want %s", role, tenant, got, want)
			}
		}
		if ids := principalIDs(t, conn, ""); len(ids) != 0 {
			t.Errorf("%s with no tenant sees %v", role, ids)
		}
	}
	if got := queryString(t, super, `SELECT string_agg(r::text, ',' ORDER BY r::text) FROM pg_policies, unnest(roles) r
		WHERE schemaname = 'public' AND tablename = 'principals' AND policyname = 'principals_select'`); got != "nava_app,nava_worker" {
		t.Errorf("principals_select applies to %s, want nava_app,nava_worker", got)
	}
}

// Gate: the catalogue check fails when any of the three pinned policies is
// changed or dropped.
func TestTICK1510GatePinsThePolicies(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()
	const tenant = "tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	for _, c := range []struct{ policy, ddl string }{
		{"principals_groupsync_select", "ALTER POLICY principals_groupsync_select ON principals USING (" + tenant + ")"},
		{"principals_groupsync_select", "ALTER POLICY principals_groupsync_select ON principals TO nava_groupsync, nava_app"},
		{"principals_groupsync_select", "DROP POLICY principals_groupsync_select ON principals"},
		{"principals_insert", "ALTER POLICY principals_insert ON principals WITH CHECK (" + tenant + ")"},
		{"principals_insert", "DROP POLICY principals_insert ON principals"},
		{"principals_update", "ALTER POLICY principals_update ON principals USING (" + tenant + ")"},
		{"principals_update", "ALTER POLICY principals_update ON principals WITH CHECK (" + tenant + ")"},
		{"principals_update", "DROP POLICY principals_update ON principals"},
	} {
		t.Run(c.ddl, func(t *testing.T) {
			err := rolledBack(t, super, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, c.ddl); err != nil {
					return err
				}
				problems, _, err := catalog.PolicyProblems(ctx, tx)
				if err == nil && (len(problems) != 1 || !strings.Contains(problems[0], c.policy)) {
					t.Errorf("problems = %q, want one naming %s", problems, c.policy)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
