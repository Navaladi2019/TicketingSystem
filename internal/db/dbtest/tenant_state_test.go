//go:build integration

package dbtest

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// TICK-1489 (S63 P16-01; ADR-016 D1, D3, D6, D8): the list role, the
// suspended state, state_version and the trigger that allows only legal state
// changes. The CI-n names are RFC-038 section 7's.

const (
	tenantStateMigration = "20261220020000_tenant_suspension.sql"
	tenantStateVersion   = 20261220020000
	stateTransition      = "tenants_state_transition"
	suspendedGuard       = "tenants_access_two_person_suspended_guard"
	setState             = `UPDATE tenants SET state = $2 WHERE id = $1`
)

// beforeTenantState returns m as it was before TICK-1489 when fsys lacks its
// migration: no grant names tenants.state_version.
func beforeTenantState(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	if _, err := fs.Stat(fsys, tenantStateMigration); err == nil {
		return m
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		if privs, ok := r.Tables["tenants"]; ok {
			r.Tables = maps.Clone(r.Tables)
			kept := maps.Clone(privs)
			for priv, cols := range kept {
				kept[priv] = slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == "state_version" })
			}
			r.Tables["tenants"] = kept
		}
		gm.Roles[name] = r
	}
	return &gm
}

// tenantStateUndo puts back what 20261220020000_tenant_suspension.sql
// replaced. The shipped Down refuses (roll forward only), so the tests of
// older migrations' Down sections step over it with this one.
const tenantStateUndo = `
DROP POLICY tenants_suspend ON tenants;
DROP POLICY tenants_reactivate ON tenants;
DROP POLICY tenants_list ON tenants;
DROP POLICY email_domain_list ON tenant_email_domain;
DROP TRIGGER tenants_access_two_person_suspended_guard ON tenants;
DROP FUNCTION tenants_access_two_person_suspended_guard();
DROP TRIGGER tenants_state_transition ON tenants;
DROP FUNCTION tenants_state_transition();
ALTER TABLE tenants DROP CONSTRAINT tenants_state_check,
    ADD CONSTRAINT tenants_state_check CHECK (state IN ('provisioning', 'active')),
    DROP COLUMN state_version;
-- +goose StatementBegin
CREATE FUNCTION tenants_onboard_state_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    -- NULL skips the row: the statement changes nothing and reports 0 rows, as
    -- it did when no policy showed an active tenant to this UPDATE.
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER tenants_onboard_state_guard
    BEFORE UPDATE OF state ON tenants
    FOR EACH ROW
    WHEN (OLD.state = 'active' AND current_user = 'nava_onboard')
    EXECUTE FUNCTION tenants_onboard_state_guard();
`

// rollbackMigrations is the real migrations with tenantStateUndo and
// tenantAbandonUndo as the Downs of the two migrations that refuse one, for
// a goose provider that goes down to an older version.
func rollbackMigrations(t *testing.T) fs.FS {
	t.Helper()
	out, ok := migrationsWhile(t, func(string) bool { return true }).(fstest.MapFS)
	if !ok {
		t.Fatal("migrationsWhile is not a MapFS")
	}
	for name, undo := range map[string]string{tenantStateMigration: tenantStateUndo, tenantAbandonMigration: tenantAbandonUndo} {
		up, _, found := strings.Cut(string(out[name].Data), "-- +goose Down")
		if !found {
			t.Fatalf("%s has no Down section", name)
		}
		out[name] = &fstest.MapFile{Data: []byte(up + "-- +goose Down\n" + undo)}
	}
	return out
}

// publicSchema lists every relation, column, constraint, index, trigger, policy and
// function of the public schema, with its definition and privileges, one a line.
func publicSchema(t *testing.T, super *pgx.Conn) []string {
	t.Helper()
	return strings.Split(queryString(t, super, `SELECT string_agg(o, E'\x01' ORDER BY o COLLATE "C") FROM (
		SELECT concat_ws(' ', 'relation', c.oid::regclass, c.relkind, c.relrowsecurity, c.relforcerowsecurity, c.relacl) AS o
		FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace
		UNION ALL SELECT concat_ws(' ', 'column', c.oid::regclass, a.attname, format_type(a.atttypid, a.atttypmod), a.attnotnull, pg_get_expr(d.adbin, d.adrelid), a.attacl)
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
		WHERE c.relnamespace = 'public'::regnamespace AND a.attnum > 0 AND NOT a.attisdropped
		UNION ALL SELECT concat_ws(' ', 'constraint', conrelid::regclass, conname, convalidated, pg_get_constraintdef(oid))
		FROM pg_constraint WHERE connamespace = 'public'::regnamespace
		UNION ALL SELECT concat_ws(' ', 'index', pg_get_indexdef(i.indexrelid), i.indisvalid)
		FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid WHERE c.relnamespace = 'public'::regnamespace
		UNION ALL SELECT concat_ws(' ', 'trigger', g.tgenabled, pg_get_triggerdef(g.oid))
		FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid WHERE c.relnamespace = 'public'::regnamespace AND NOT g.tgisinternal
		UNION ALL SELECT concat_ws(' ', 'policy', tablename, policyname, permissive, roles, cmd, 'USING', qual, 'CHECK', with_check)
		FROM pg_policies WHERE schemaname = 'public'
		UNION ALL SELECT concat_ws(' ', 'function', p.proowner::regrole, p.proacl, pg_get_functiondef(p.oid))
		FROM pg_proc p WHERE p.pronamespace = 'public'::regnamespace AND p.prokind IN ('f', 'p')
		    AND NOT EXISTS (SELECT FROM pg_depend e WHERE e.objid = p.oid AND e.classid = 'pg_proc'::regclass AND e.deptype = 'e')) x`), "\x01")
}

// tenantStateUndo leaves the schema as it was before the migration, so the
// older Down tests that step over it see the schema they were written for.
func TestTick1489UndoRestoresTheSchema(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, tenantStateMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	before := publicSchema(t, super)
	if _, err := p.ApplyVersion(t.Context(), tenantStateVersion, true); err != nil {
		t.Fatalf("up: %v", err)
	}
	if slices.Equal(publicSchema(t, super), before) {
		t.Fatal("control: the migration changed nothing that publicSchema reads")
	}
	if _, err := p.ApplyVersion(t.Context(), tenantStateVersion, false); err != nil {
		t.Fatalf("undo: %v", err)
	}
	after := publicSchema(t, super)
	for _, o := range before {
		if !slices.Contains(after, o) {
			t.Errorf("the undo lost or changed: %s", o)
		}
	}
	for _, o := range after {
		if !slices.Contains(before, o) {
			t.Errorf("the undo left or changed: %s", o)
		}
	}
}

func tenantRow(t *testing.T, super *pgx.Conn, id string) string {
	t.Helper()
	return queryString(t, super, "SELECT state || '/' || state_version || '/' || access_two_person FROM tenants WHERE id = $1", id)
}

// seedTenantIn writes a tenant in state with one email domain.
func seedTenantIn(t *testing.T, super *pgx.Conn, id, state, domain string) {
	t.Helper()
	execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state, display_name) VALUES ($1, $2, $3)", id, state, domain)
	execTenant(t, super, platformtest.Update, id, "INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, $2)", id, domain)
}

// CI-1: nava_tenant_list reads both tenants, in the granted columns only, and
// nothing else in the database; it writes nothing and belongs to no role.
func TestTick1489CI1ListRoleReadsItsColumnsOnly(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	execTenant(t, super, platformtest.Update, tenantA, "INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, 'a.test')", tenantA)
	execTenant(t, super, platformtest.Update, tenantB, "INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, 'b.test')", tenantB)
	list := asRole(t, "nava_tenant_list")
	ctx := context.Background()

	if got := queryString(t, list, "SELECT string_agg(concat_ws('/', id, state, state_version), ',' ORDER BY id) FROM tenants WHERE display_name IS NULL AND created_at IS NOT NULL"); got !=
		tenantA+"/active/1,"+tenantB+"/active/1" {
		t.Errorf("tenants listed = %s, want A and B", got)
	}
	if got := queryString(t, list, "SELECT string_agg(tenant_id || '/' || domain, ',' ORDER BY domain) FROM tenant_email_domain"); got !=
		tenantA+"/a.test,"+tenantB+"/b.test" {
		t.Errorf("domains listed = %s, want A's and B's", got)
	}

	granted := map[string][]string{
		"tenants":             {"id", "state", "state_version", "display_name", "created_at"},
		"tenant_email_domain": {"tenant_id", "domain"},
	}
	rows, err := super.Query(ctx, `SELECT c.relname::text, a.attname::text FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p', 'v', 'm', 'f') AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY a.attgenerated DESC, 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	type column struct{ Table, Name string }
	columns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[column])
	if err != nil {
		t.Fatal(err)
	}
	tables := map[string]string{}
	for _, c := range columns {
		tables[c.Table] = c.Name
		_, err := list.Exec(ctx, "SELECT "+ident(c.Name)+" FROM "+ident(c.Table)+" LIMIT 1")
		if slices.Contains(granted[c.Table], c.Name) {
			if err != nil {
				t.Errorf("SELECT %s.%s: %v, want it readable", c.Table, c.Name, err)
			}
			continue
		}
		wantSQLState(t, "SELECT "+c.Table+"."+c.Name, err, "42501")
	}
	if len(tables) < 40 {
		t.Fatalf("only %d tables found", len(tables))
	}
	for table, col := range tables {
		for _, q := range []string{
			"INSERT INTO " + ident(table) + " DEFAULT VALUES",
			"UPDATE " + ident(table) + " SET " + ident(col) + " = NULL",
			"DELETE FROM " + ident(table),
			"TRUNCATE " + ident(table),
		} {
			_, err := list.Exec(ctx, q)
			wantSQLState(t, q, err, "42501")
		}
	}
	for table, cols := range granted {
		for _, col := range cols {
			_, err := list.Exec(ctx, "UPDATE "+ident(table)+" SET "+ident(col)+" = "+ident(col))
			wantSQLState(t, "UPDATE "+table+"."+col, err, "42501")
		}
	}
	if n := queryString(t, super, `SELECT count(*)::text FROM pg_auth_members m
		WHERE 'nava_tenant_list'::regrole IN (m.member, m.roleid)`); n != "0" {
		t.Errorf("nava_tenant_list has %s memberships, want 0", n)
	}
}

// CI-2: the list policies widen nobody else. nava_onboard in A's transaction
// sees A alone and cannot bind B, even B still provisioning; nava_app and
// nava_worker with no tenant see nothing, and with one, their own.
func TestTick1489CI2OtherRolesSeeNoMore(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenantIn(t, super, tenantA, "active", "a.test")
	seedTenantIn(t, super, tenantB, "provisioning", "b.test")
	seen := func(role, tenant, sql string) string {
		t.Helper()
		var got string
		if err := inTenantTx(asRole(t, role), tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), sql).Scan(&got)
		}); err != nil {
			t.Fatalf("%s: %s: %v", role, sql, err)
		}
		return got
	}
	const ids = "SELECT coalesce(string_agg(id::text, ','), '') FROM tenants"
	for _, role := range []string{"nava_onboard", "nava_app", "nava_worker"} {
		if got := seen(role, tenantA, ids); got != tenantA {
			t.Errorf("%s in A's transaction sees tenants %q, want A alone", role, got)
		}
		if got := seen(role, "", ids); got != "" {
			t.Errorf("%s with no tenant sees tenants %q, want none", role, got)
		}
	}
	const domains = "SELECT coalesce(string_agg(domain, ','), '') FROM tenant_email_domain"
	if got := seen("nava_onboard", tenantA, domains); got != "a.test" {
		t.Errorf("nava_onboard in A's transaction reads domains %q, want a.test alone", got)
	}
	if got := seen("nava_onboard", "", domains); got != "" {
		t.Errorf("nava_onboard with no tenant reads domains %q, want none", got)
	}
	if got := seen("nava_onboard", tenantA, "SELECT state || '/' || state_version FROM tenants"); got != "active/1" {
		t.Errorf("nava_onboard reads its own tenant as %q, want active/1", got)
	}
	if got := seen("nava_worker", tenantA, "SELECT state FROM tenants"); got != "active" {
		t.Errorf("nava_worker reads its own tenant's state as %q, want active", got)
	}
	// platform-entry: refused (42501)
	_, err := execIn(asRole(t, "nava_onboard"), tenantA, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-b')", tenantB)
	wantSQLState(t, "bind B from A's transaction", err, "42501")
}

// CI-3: of the nine state pairs the three legal ones pass and add 1 to the
// version, whatever version the statement sends; the other six raise 42501,
// as nava_onboard and as a superuser. The version alone is never writable.
func TestTick1489CI3StatePairs(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	legal := []string{"provisioning>active", "active>suspended", "suspended>active"}
	states := []string{"provisioning", "active", "suspended"}
	for _, as := range []string{"superuser", "nava_onboard"} {
		for _, from := range states {
			for _, to := range states {
				t.Run(as+"/"+from+" to "+to, func(t *testing.T) {
					id := uuid.NewString()
					execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, $2)", id, from)
					var n int64
					var err error
					if as == "superuser" {
						var tag pgconn.CommandTag
						tag, err = platformtest.ExecTenant(t.Context(), super, platformtest.StateChange, id,
							"UPDATE tenants SET state = $2, state_version = 40 WHERE id = $1", id, to)
						n = tag.RowsAffected()
					} else {
						n, err = onboardExecTenant(onboard, id, platformtest.StateChange, id, setState, id, to)
					}
					want := from + "/1/true"
					if slices.Contains(legal, from+">"+to) {
						want = to + "/2/true"
						if err != nil || n != 1 {
							t.Errorf("%d rows, %v; want 1, nil", n, err)
						}
					} else {
						wantSQLState(t, from+" to "+to, err, "42501")
					}
					if got := tenantRow(t, super, id); got != want {
						t.Errorf("tenant = %s, want %s", got, want)
					}
				})
			}
		}
	}

	seedTenants(t, super, []string{tenantA}, nil)
	for _, set := range []string{"state_version = 7", "state_version = state_version", "state = NULL", "state = 'deleted'"} {
		_, err := execIn(super, "", "UPDATE tenants SET "+set+" WHERE id = $1", tenantA)
		wantSQLState(t, "superuser SET "+set, err, "42501")
	}
	_, err := execIn(onboard, tenantA, "UPDATE tenants SET state_version = 7 WHERE id = $1", tenantA)
	wantSQLState(t, "nava_onboard SET state_version", err, "42501")
	if got := tenantRow(t, super, tenantA); got != "active/1/true" {
		t.Errorf("tenant A = %s, want active/1/true", got)
	}
	// The CHECK still bounds what an INSERT may write.
	// platform-entry: refused (23514 tenants_state_check)
	_, err = super.Exec(t.Context(), "INSERT INTO tenants (id, state) VALUES (gen_random_uuid(), 'deleted')")
	if code, constraint := pgErrDetail(err); code != "23514" || constraint != "tenants_state_check" {
		t.Errorf("insert state deleted: %v, want 23514 from tenants_state_check", err)
	}
}

// CI-3, the gate: it fails when a trigger is missing, disabled or narrowed,
// when a policy is missing or changed, and when the two-person policy of the
// older migration is gone.
func TestTick1489CI3GatePins(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()
	m, g := manifest(t), globalTables(t)
	type drift struct{ name, want, ddl string }
	cases := []drift{
		{"two-person policy dropped", "CI-1: policy public.tenants.tenants_onboard_two_person is missing", "DROP POLICY tenants_onboard_two_person ON tenants"},
		{"suspend widened", "CI-1: policy tenants_suspend = ", "ALTER POLICY tenants_suspend ON tenants USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)"},
		{"list policy given to another role", "CI-1: policy tenants_list (allow-listed) = ", "ALTER POLICY tenants_list ON tenants TO nava_tenant_list, nava_onboard"},
		{"transition on state only", "CI-D3: trigger " + stateTransition, "DROP TRIGGER " + stateTransition + " ON tenants; CREATE TRIGGER " + stateTransition +
			" BEFORE UPDATE OF state ON tenants FOR EACH ROW EXECUTE FUNCTION tenants_state_transition()"},
		{"transition exempts superusers", "CI-D3: trigger " + stateTransition, "DROP TRIGGER " + stateTransition + " ON tenants; CREATE TRIGGER " + stateTransition +
			" BEFORE UPDATE OF state, state_version ON tenants FOR EACH ROW WHEN (current_user <> 'pgadmin') EXECUTE FUNCTION tenants_state_transition()"},
		{"transition and its function dropped", "CI-D3: trigger " + stateTransition, "DROP TRIGGER " + stateTransition + " ON tenants; DROP FUNCTION tenants_state_transition()"},
		{"a member of the list role", "CI-3: nava_app is a member of nava_tenant_list", "GRANT nava_tenant_list TO nava_app"},
	}
	for _, trigger := range []string{stateTransition, suspendedGuard} {
		cases = append(cases,
			drift{trigger + " dropped", "CI-D3: trigger " + trigger, "DROP TRIGGER " + trigger + " ON tenants"},
			drift{trigger + " disabled", "CI-D3: trigger " + trigger, "ALTER TABLE tenants DISABLE TRIGGER " + trigger},
			drift{trigger + " replica only", "CI-D3: trigger " + trigger, "ALTER TABLE tenants ENABLE REPLICA TRIGGER " + trigger})
	}
	for policy, table := range map[string]string{
		"tenants_suspend": "tenants", "tenants_reactivate": "tenants", "tenants_list": "tenants", "email_domain_list": "tenant_email_domain",
	} {
		cases = append(cases, drift{policy + " dropped", "CI-1: policy public." + table + "." + policy + " is missing", "DROP POLICY " + policy + " ON " + table})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tx, err := super.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, c.ddl); err != nil {
				t.Fatalf("%s: %v", c.ddl, err)
			}
			problems, err := catalog.Check(ctx, tx, m, g)
			if err != nil {
				t.Fatal(err)
			}
			wantProblem(t, problems, c.want)
		})
	}
}

// Own tenant: from A's transaction nava_onboard changes 0 rows of B, whether
// it suspends or reactivates, by id or with no WHERE.
func TestTick1489StateChangeStaysInTenant(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	for _, c := range []struct{ from, to string }{{"active", "suspended"}, {"suspended", "active"}} {
		a, b := uuid.NewString(), uuid.NewString()
		for _, id := range []string{a, b} {
			execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, $2)", id, c.from)
		}
		if n, err := onboardExecTenant(onboard, a, platformtest.StateChange, b, setState, b, c.to); err != nil || n != 0 {
			t.Errorf("%s to %s on B from A: %d rows, %v; want 0, nil", c.from, c.to, n, err)
		}
		if n, err := onboardExecTenant(onboard, a, platformtest.StateChange, a, "UPDATE tenants SET state = $1", c.to); err != nil || n != 1 {
			t.Errorf("%s to %s with no WHERE: %d rows, %v; want A's 1, nil", c.from, c.to, n, err)
		}
		if got := tenantRow(t, super, b); got != c.from+"/1/true" {
			t.Errorf("B = %s, want %s/1/true", got, c.from)
		}
	}
}

// Suspend really happens: as nava_onboard, with its platform entry, each way
// changes exactly 1 row. Without the entry the commit is refused.
func TestTick1489SuspendAndReactivate(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	onboard := asRole(t, "nava_onboard")
	for i, to := range []string{"suspended", "active"} {
		before := tenantRow(t, super, tenantA)
		// platform-entry: refused (23514)
		_, err := execIn(onboard, tenantA, setState, tenantA, to)
		wantTenantMissing(t, "to "+to+" with no entry", err)
		if got := tenantRow(t, super, tenantA); got != before {
			t.Errorf("after the refused commit A = %s, want %s", got, before)
		}
		if n, err := onboardExecTenant(onboard, tenantA, platformtest.StateChange, tenantA, setState, tenantA, to); err != nil || n != 1 {
			t.Errorf("to %s: %d rows, %v; want 1, nil", to, n, err)
		}
		if got, want := tenantRow(t, super, tenantA), fmt.Sprintf("%s/%d/true", to, i+2); got != want {
			t.Errorf("A = %s, want %s", got, want)
		}
	}
}

// The two-person override reaches active tenants only: on its own suspended
// tenant nava_onboard gets 42501 and the value stays, also when the same
// statement reactivates the tenant. On an active one it still works.
func TestTick1489TwoPersonOverrideOnActiveTenantsOnly(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	exec(t, super, setTwoPerson, tenantA, true)
	onboard := asRole(t, "nava_onboard")
	if n, err := onboardExecTenant(onboard, tenantA, platformtest.StateChange, tenantA, setState, tenantA, "suspended"); err != nil || n != 1 {
		t.Fatalf("suspend A: %d rows, %v", n, err)
	}
	for _, set := range []string{
		"access_two_person = false",
		"access_two_person = true",
		"access_two_person = false, state = 'active'",
		"state = 'active', access_two_person = false",
	} {
		// Both entries, so that only the trigger can refuse it.
		err := inTenantTx(onboard, tenantA, func(tx pgx.Tx) error {
			for _, action := range []string{platformtest.Update, platformtest.StateChange} {
				if err := platformtest.Tenant(t.Context(), tx, action, tenantA); err != nil {
					return err
				}
			}
			_, err := tx.Exec(t.Context(), "UPDATE tenants SET "+set+" WHERE id = $1", tenantA)
			return err
		})
		wantSQLState(t, "suspended: SET "+set, err, "42501")
		if err == nil || !strings.Contains(err.Error(), "access_two_person") {
			t.Errorf("suspended: SET %s: %v, want the refusal of %s", set, err, suspendedGuard)
		}
		if got := tenantRow(t, super, tenantA); got != "suspended/2/true" {
			t.Errorf("after SET %s A = %s, want suspended/2/true", set, got)
		}
	}
	if n, err := onboardExecTenant(onboard, tenantA, platformtest.StateChange, tenantA, setState, tenantA, "active"); err != nil || n != 1 {
		t.Fatalf("reactivate A: %d rows, %v", n, err)
	}
	if n, err := onboardExecTenant(onboard, tenantA, platformtest.Update, tenantA, setTwoPerson, tenantA, false); err != nil || n != 1 {
		t.Errorf("active: override: %d rows, %v; want 1, nil", n, err)
	}
	if got := tenantRow(t, super, tenantA); got != "active/3/false" {
		t.Errorf("A = %s, want active/3/false", got)
	}
}

// Upgrade: a database at the previous migration, with an active tenant and
// one halfway through onboarding, migrates. Each gets version 1 and the
// onboarding completes.
func TestTick1489Upgrade(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, tenantStateMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	stuck := uuid.New()
	s := onboardStore(t, 4)
	begin := func() (onboard.State, error) {
		return s.Begin(t.Context(), stuck, []byte("h"), []string{"stuck.test"}, "Stuck")
	}
	if _, err := begin(); err != nil {
		t.Fatal(err)
	}

	migrateAll(t, m)
	for _, id := range []string{tenantA, stuck.String()} {
		if got := queryString(t, super, "SELECT state_version::text FROM tenants WHERE id = $1", id); got != "1" {
			t.Errorf("tenant %s has version %s, want 1", id, got)
		}
	}
	if st, err := begin(); err != nil || st.Active {
		t.Fatalf("retry of Begin: %+v, %v", st, err)
	}
	if err := s.Bind(t.Context(), stuck, "https://kc/realms/nava", "org-stuck", "idp-stuck"); err != nil {
		t.Fatalf("Bind: %v", err)
	}
	recordAdmin(t, s, stuck)
	if err := s.Activate(t.Context(), stuck); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if got := tenantRow(t, super, stuck.String()); got != "active/2/true" {
		t.Errorf("onboarded tenant = %s, want active/2/true", got)
	}
}

// Roll forward only: Down refuses, says so, and changes nothing.
func TestTick1489DownRefuses(t *testing.T) {
	m := migratedCluster(t)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ApplyVersion(t.Context(), tenantStateVersion, false)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || !strings.Contains(pg.Message, "roll forward only") {
		t.Fatalf("down: %v, want a refusal saying roll forward only", err)
	}
	problems, err := catalog.Check(t.Context(), superNava(t), m, globalTables(t))
	if err != nil || len(problems) != 0 {
		t.Errorf("gate after the refused down: %q, %v; want none", problems, err)
	}
}
