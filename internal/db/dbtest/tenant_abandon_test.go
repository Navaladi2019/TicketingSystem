//go:build integration

package dbtest

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// TICK-1522 (S75 P18-01; ADR-018 D1, D8, D9): the abandoned state, the
// policies that let nava_onboard cancel its own provisioning tenant and free
// its rows, and the commit check on a binding's delete. The CI-n names are
// the task's (RFC-040 section 8).

const (
	tenantAbandonMigration = "20261222020000_tenant_abandon.sql"
	tenantAbandonVersion   = 20261222020000
	bindingAuditCheck      = "tenant_identity_binding_platform_audit_commit_check"
	insertBinding          = "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', $2)"
	deleteDomains          = "DELETE FROM tenant_email_domain WHERE tenant_id = $1"
	deleteBinding          = "DELETE FROM tenant_identity_binding WHERE tenant_id = $1"
)

// beforeTenantAbandon returns the manifests as they were before TICK-1522
// when fsys lacks its migration: nava_onboard holds no SELECT or DELETE on
// tenant_identity_binding, and its commit check fires on INSERT alone.
func beforeTenantAbandon(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, tenantAbandonMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = maps.Clone(m.Roles)
	r := gm.Roles["nava_onboard"]
	r.Tables = maps.Clone(r.Tables)
	privs := maps.Clone(r.Tables["tenant_identity_binding"])
	delete(privs, "SELECT")
	delete(privs, "DELETE")
	r.Tables["tenant_identity_binding"] = privs
	gm.Roles["nava_onboard"] = r

	am := *a
	am.Platform = maps.Clone(a.Platform)
	p := am.Platform["tenant_identity_binding"]
	p.Triggers = []audited.PlatformTrigger{{Events: []string{"INSERT"}}}
	am.Platform["tenant_identity_binding"] = p
	return &gm, &am
}

// tenantAbandonUndo puts back what 20261222020000_tenant_abandon.sql
// replaced, for the tests of older migrations' Down sections: the shipped
// Down refuses (roll forward only).
const tenantAbandonUndo = `
DROP TRIGGER tenant_identity_binding_platform_audit_commit_check ON tenant_identity_binding;
CREATE CONSTRAINT TRIGGER tenant_identity_binding_platform_audit_commit_check
    AFTER INSERT ON tenant_identity_binding
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id');
DROP POLICY binding_onboard_select ON tenant_identity_binding;
DROP POLICY binding_release ON tenant_identity_binding;
ALTER POLICY email_domain_release ON tenant_email_domain
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning'));
DROP POLICY tenants_abandon ON tenants;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tenants_state_transition() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF (OLD.state = 'provisioning' AND NEW.state = 'active')
       OR (OLD.state = 'active' AND NEW.state = 'suspended')
       OR (OLD.state = 'suspended' AND NEW.state = 'active') THEN
        NEW.state_version := OLD.state_version + 1;
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'tenants.state: % to % is not a legal change (ADR-016 D3)', OLD.state, coalesce(NEW.state, 'null')
        USING ERRCODE = 'insufficient_privilege',
              HINT = 'Legal: provisioning to active, active to suspended, suspended to active. state_version is set by the database.';
END
$$;
-- +goose StatementEnd
ALTER TABLE tenants DROP CONSTRAINT tenants_state_check,
    ADD CONSTRAINT tenants_state_check CHECK (state IN ('provisioning', 'active', 'suspended'));
`

// seedFullTenant writes a tenant in state with one email domain and one
// binding, each with its entry.
func seedFullTenant(t *testing.T, super *pgx.Conn, id, state string) {
	t.Helper()
	seedTenantIn(t, super, id, state, id+".test")
	execTenant(t, super, platformtest.Update, id, insertBinding, id, "org-"+id)
}

// heldRows is "domains/bindings" the tenant still holds.
func heldRows(t *testing.T, super *pgx.Conn, id string) string {
	t.Helper()
	return queryString(t, super, `SELECT (SELECT count(*) FROM tenant_email_domain WHERE tenant_id = $1) || '/' ||
		(SELECT count(*) FROM tenant_identity_binding WHERE tenant_id = $1)`, id)
}

// CI-1: of the 16 state pairs, provisioning to active, active to suspended,
// suspended to active and provisioning to abandoned pass and add 1 to the
// version, as nava_onboard and as a superuser. The rest, same-state updates
// included, raise 42501, or, as nava_onboard only, change 0 rows where a
// policy hides the row first. Nothing leaves abandoned.
func TestTick1522CI1StatePairs(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	legal := []string{"provisioning>active", "active>suspended", "suspended>active", "provisioning>abandoned"}
	states := []string{"provisioning", "active", "suspended", "abandoned"}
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
					switch {
					case slices.Contains(legal, from+">"+to):
						want = to + "/2/true"
						if err != nil || n != 1 {
							t.Errorf("%d rows, %v; want 1, nil", n, err)
						}
					case as == "nava_onboard" && err == nil:
						if n != 0 {
							t.Errorf("%d rows, nil; want 42501 or 0 rows", n)
						}
					default:
						wantSQLState(t, from+" to "+to, err, "42501")
					}
					if got := tenantRow(t, super, id); got != want {
						t.Errorf("tenant = %s, want %s", got, want)
					}
				})
			}
		}
	}
}

// CI-1, the gate: it fails when the transition function's text changes with
// the trigger still enabled, when a cancel policy is missing or widened, and
// when the binding's commit check no longer fires on DELETE.
func TestTick1522CI1GatePins(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()
	m, a, g := manifest(t), auditedManifest(t), globalTables(t)
	const own = "NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	replaceFn := func(body string) string {
		return "CREATE OR REPLACE FUNCTION tenants_state_transition() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER " +
			"SET search_path = pg_catalog, public AS $f$" + body + "$f$"
	}
	type drift struct{ name, want, ddl string }
	cases := []drift{
		{"function text changed", "CI-D3: function public.tenants_state_transition() text is ",
			replaceFn(strings.Replace(catalog.StateTransitionSource, "OLD.state = 'provisioning' AND NEW.state = 'abandoned'",
				"OLD.state IN ('provisioning', 'active') AND NEW.state = 'abandoned'", 1))},
		{"function passes everything", "CI-D3: function public.tenants_state_transition() text is ", replaceFn("\nBEGIN\n    RETURN NEW;\nEND\n")},
		{"abandon from any state", "CI-1: policy tenants_abandon = ",
			"ALTER POLICY tenants_abandon ON tenants USING (id = " + own + ")"},
		{"binding release while provisioning", "CI-1: policy binding_release = ",
			"ALTER POLICY binding_release ON tenant_identity_binding USING (tenant_id = " + own +
				" AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning'))"},
		{"domain release while provisioning", "CI-1: policy email_domain_release = ",
			"ALTER POLICY email_domain_release ON tenant_email_domain USING (tenant_id = " + own +
				" AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning'))"},
		{"binding read of every tenant", "CI-1: policy binding_onboard_select = ",
			"ALTER POLICY binding_onboard_select ON tenant_identity_binding USING (true)"},
		// Fail closed: dropping tenants_state_check does not switch the pins off.
		{"state check dropped, function changed", "CI-D3: function public.tenants_state_transition() text is ",
			"ALTER TABLE tenants DROP CONSTRAINT tenants_state_check; " + replaceFn("\nBEGIN\n    RETURN NEW;\nEND\n")},
		{"function SECURITY DEFINER", "CI-D3: function public.tenants_state_transition() runs as ",
			"ALTER FUNCTION tenants_state_transition() SECURITY DEFINER"},
		{"function search_path changed", "CI-D3: function public.tenants_state_transition() runs as ",
			"ALTER FUNCTION tenants_state_transition() SET search_path = public, pg_catalog"},
		{"function search_path reset", "CI-D3: function public.tenants_state_transition() runs as ",
			"ALTER FUNCTION tenants_state_transition() RESET search_path"},
	}
	for policy, table := range map[string]string{
		"tenants_abandon": "tenants", "email_domain_release": "tenant_email_domain",
		"binding_release": "tenant_identity_binding", "binding_onboard_select": "tenant_identity_binding",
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
			if got := queryString(t, super, "SELECT tgenabled::text FROM pg_trigger WHERE tgname = $1", stateTransition); got != "O" {
				t.Fatalf("control: %s is %s, want enabled", stateTransition, got)
			}
			problems, err := catalog.Check(ctx, tx, m, g)
			if err != nil {
				t.Fatal(err)
			}
			wantProblem(t, problems, c.want)
		})
	}
	t.Run("binding check on INSERT only", func(t *testing.T) {
		tx, err := super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, s := range []string{
			"DROP TRIGGER " + bindingAuditCheck + " ON tenant_identity_binding",
			"CREATE CONSTRAINT TRIGGER " + bindingAuditCheck + " AFTER INSERT ON tenant_identity_binding DEFERRABLE INITIALLY DEFERRED " +
				"FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id')",
		} {
			if _, err := tx.Exec(ctx, s); err != nil {
				t.Fatalf("%s: %v", s, err)
			}
		}
		problems, err := a.Check(ctx, tx, m, g)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, "tenant_identity_binding") }) {
			t.Errorf("problems = %q, want one naming tenant_identity_binding", problems)
		}
	})
	problems, err := catalog.Check(ctx, super, m, g)
	if err != nil || len(problems) != 0 {
		t.Errorf("control: gate as migrated = %q, %v; want none", problems, err)
	}
}

// CI-2: with an active, a provisioning and an abandoned tenant, nava_onboard
// deletes domains and bindings only of the abandoned one, in its own
// transaction; from it the others' rows are no rows.
func TestTick1522CI2ReleaseOnlyAbandoned(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	active, provisioning, abandoned := uuid.NewString(), uuid.NewString(), uuid.NewString()
	seedFullTenant(t, super, active, "active")
	seedFullTenant(t, super, provisioning, "provisioning")
	seedFullTenant(t, super, abandoned, "abandoned")

	release := func(tx, target string) (domains, bindings int64) {
		t.Helper()
		var err error
		if domains, err = onboardExecTenant(onboard, tx, platformtest.Update, target, deleteDomains, target); err != nil {
			t.Fatalf("domains of %s from %s: %v", target, tx, err)
		}
		if bindings, err = onboardExecTenant(onboard, tx, platformtest.Update, target, deleteBinding, target); err != nil {
			t.Fatalf("binding of %s from %s: %v", target, tx, err)
		}
		return domains, bindings
	}
	for _, other := range []string{active, provisioning} {
		if d, b := release(abandoned, other); d != 0 || b != 0 {
			t.Errorf("from the abandoned tenant's transaction, %s lost %d domains, %d bindings; want 0, 0", other, d, b)
		}
		if d, b := release(other, other); d != 0 || b != 0 {
			t.Errorf("in its own transaction, %s lost %d domains, %d bindings; want 0, 0", other, d, b)
		}
		if d, b := release(other, abandoned); d != 0 || b != 0 {
			t.Errorf("from %s's transaction, the abandoned tenant lost %d domains, %d bindings; want 0, 0", other, d, b)
		}
	}
	if d, b := release(abandoned, abandoned); d != 1 || b != 1 {
		t.Errorf("the abandoned tenant lost %d domains, %d bindings; want 1, 1", d, b)
	}
	for id, want := range map[string]string{active: "1/1", provisioning: "1/1", abandoned: "0/0"} {
		if got := heldRows(t, super, id); got != want {
			t.Errorf("tenant %s holds %s domains/bindings, want %s", id, got, want)
		}
	}
	// The binding's tenant_id is all nava_onboard reads, its own only.
	if got := seenAs(t, onboard, active, "SELECT coalesce(string_agg(tenant_id::text, ','), '') FROM tenant_identity_binding"); got != active {
		t.Errorf("nava_onboard reads bindings of %q, want its own tenant's alone", got)
	}
	_, err := execIn(onboard, active, "SELECT org_id FROM tenant_identity_binding")
	wantSQLState(t, "nava_onboard reads org_id", err, "42501")
}

// seenAs runs a one-value query as conn in tenant's transaction.
func seenAs(t *testing.T, conn *pgx.Conn, tenant, sql string) string {
	t.Helper()
	var got string
	if err := inTenantTx(conn, tenant, func(tx pgx.Tx) error { return tx.QueryRow(context.Background(), sql).Scan(&got) }); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return got
}

// Own tenant: in tenant A's transaction, marking B abandoned changes 0 rows,
// by id or with no WHERE.
func TestTick1522AbandonStaysInTenant(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	a, b := uuid.NewString(), uuid.NewString()
	for _, id := range []string{a, b} {
		execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'provisioning')", id)
	}
	if n, err := onboardExecTenant(onboard, a, platformtest.StateChange, b, setState, b, "abandoned"); err != nil || n != 0 {
		t.Errorf("abandon B from A: %d rows, %v; want 0, nil", n, err)
	}
	if n, err := onboardExecTenant(onboard, a, platformtest.StateChange, a, "UPDATE tenants SET state = $1", "abandoned"); err != nil || n != 1 {
		t.Errorf("abandon with no WHERE: %d rows, %v; want A's 1, nil", n, err)
	}
	if got := tenantRow(t, super, b); got != "provisioning/1/true" {
		t.Errorf("B = %s, want provisioning/1/true", got)
	}
	if got := tenantRow(t, super, a); got != "abandoned/2/true" {
		t.Errorf("A = %s, want abandoned/2/true", got)
	}
}

// Audit: deleting a binding without a platform_audit_log entry fails at
// commit (23514), as nava_onboard and as a superuser; with one, it commits.
func TestTick1522BindingDeleteNeedsEntry(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	id := uuid.NewString()
	seedFullTenant(t, super, id, "abandoned")

	// platform-entry: refused (23514)
	_, err := execIn(onboard, id, deleteBinding, id)
	wantTenantMissing(t, "nava_onboard deletes the binding with no entry", err)
	// platform-entry: refused (23514)
	_, err = execIn(super, "", deleteBinding, id)
	wantTenantMissing(t, "superuser deletes the binding with no entry", err)
	if got := heldRows(t, super, id); got != "1/1" {
		t.Fatalf("after the refused commits the tenant holds %s, want 1/1", got)
	}
	if n, err := onboardExecTenant(onboard, id, platformtest.Update, id, deleteBinding, id); err != nil || n != 1 {
		t.Errorf("with its entry: %d rows, %v; want 1, nil", n, err)
	}
	if got := heldRows(t, super, id); got != "1/0" {
		t.Errorf("the tenant holds %s, want 1/0", got)
	}
}

// Upgrade: a database at the previous migration, with an active, a
// suspended and a provisioning tenant halfway through onboarding, migrates.
// The onboarding completes, the others keep their state, and a second
// provisioning tenant can be cancelled.
func TestTick1522Upgrade(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, tenantAbandonMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	active, suspended, cancelled := uuid.NewString(), uuid.NewString(), uuid.NewString()
	seedFullTenant(t, super, active, "active")
	seedFullTenant(t, super, suspended, "suspended")
	seedFullTenant(t, super, cancelled, "provisioning")
	stuck := uuid.New()
	s := onboardStore(t, 4)
	begin := func() (onboard.State, error) {
		return s.Begin(t.Context(), stuck, []byte("h"), []string{"stuck.test"}, "Stuck")
	}
	if _, err := begin(); err != nil {
		t.Fatal(err)
	}

	migrateAll(t, m)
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
	for id, want := range map[string]string{stuck.String(): "active/2/true", active: "active/1/true", suspended: "suspended/1/true"} {
		if got := tenantRow(t, super, id); got != want {
			t.Errorf("tenant %s = %s, want %s", id, got, want)
		}
	}
	onboardConn := asRole(t, "nava_onboard")
	if n, err := onboardExecTenant(onboardConn, cancelled, platformtest.StateChange, cancelled, setState, cancelled, "abandoned"); err != nil || n != 1 {
		t.Fatalf("cancel: %d rows, %v; want 1, nil", n, err)
	}
	if d, err := onboardExecTenant(onboardConn, cancelled, platformtest.Update, cancelled, deleteDomains, cancelled); err != nil || d != 1 {
		t.Errorf("free the cancelled tenant's domain: %d rows, %v; want 1, nil", d, err)
	}
	if got := tenantRow(t, super, cancelled); got != "abandoned/2/true" {
		t.Errorf("cancelled tenant = %s, want abandoned/2/true", got)
	}
}

// Roll forward only: Down refuses, says so, and changes nothing.
func TestTick1522DownRefuses(t *testing.T) {
	m := migratedCluster(t)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ApplyVersion(t.Context(), tenantAbandonVersion, false)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || !strings.Contains(pg.Message, "roll forward only") {
		t.Fatalf("down: %v, want a refusal saying roll forward only", err)
	}
	problems, err := catalog.Check(t.Context(), superNava(t), m, globalTables(t))
	if err != nil || len(problems) != 0 {
		t.Errorf("gate after the refused down: %q, %v; want none", problems, err)
	}
}

// tenantAbandonUndo leaves the schema as it was before the migration, so the
// older Down tests that step over it see the schema they were written for.
func TestTick1522UndoRestoresTheSchema(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, tenantAbandonMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	before := publicSchema(t, super)
	if _, err := p.ApplyVersion(t.Context(), tenantAbandonVersion, true); err != nil {
		t.Fatalf("up: %v", err)
	}
	if slices.Equal(publicSchema(t, super), before) {
		t.Fatal("control: the migration changed nothing that publicSchema reads")
	}
	if _, err := p.ApplyVersion(t.Context(), tenantAbandonVersion, false); err != nil {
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
