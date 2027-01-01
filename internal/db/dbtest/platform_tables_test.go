//go:build integration

package dbtest

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
)

// T09 (TICK-64): the platform tables of ADR-001 A.3 under FORCE RLS, and the
// policy allow-list (catalog.AllowList, which the catalogue gate
// enforces after every migrator run). Tenants A and B are active and fully seeded;
// X and Y are provisioning.
const (
	tenantA = "0190a000-0000-7000-8000-00000000000a"
	tenantB = "0190a000-0000-7000-8000-00000000000b"
	tenantX = "0190a000-0000-7000-8000-0000000000f1"
	tenantY = "0190a000-0000-7000-8000-0000000000f2"
)

// platformTables are the tables T09 creates.
func platformTables() []string {
	return []string{"idempotency_keys", "outbox", "records", "tenant_identity_binding", "tenants", "workflow_ref"}
}

// migratedPlatform is a fresh cluster with every migration and grant applied.
func migratedPlatform(t *testing.T) {
	t.Helper()
	migratedCluster(t)
}

// superNava connects as the bootstrap superuser to the platform database. It
// bypasses RLS, so it seeds fixtures and checks what really landed.
func superNava(t *testing.T) *pgx.Conn {
	t.Helper()
	cfg := superConfig(t).Copy()
	cfg.Database = "nava"
	return connect(t, cfg)
}

func asRole(t *testing.T, role string) *pgx.Conn {
	t.Helper()
	return connect(t, roleConfig(t, role, "nava"))
}

// inTenantTx runs fn in one transaction with app.tenant_id set
// transaction-locally, as the InTenantTx helper does, and commits if fn
// succeeds. tenant "" sets nothing.
func inTenantTx(conn *pgx.Conn, tenant string, fn func(tx pgx.Tx) error) error {
	ctx := context.Background()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if tenant != "" {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenant); err != nil {
			return err
		}
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// execIn runs one statement in a tenant transaction and returns rows affected.
func execIn(conn *pgx.Conn, tenant, sql string, args ...any) (int64, error) {
	var n int64
	err := inTenantTx(conn, tenant, func(tx pgx.Tx) error {
		tag, err := tx.Exec(context.Background(), sql, args...)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// seedTenants writes, as the superuser, active tenants with one row in every
// tenant table each, and provisioning tenants with only their tenants row,
// each tenant write with its platform entry (ADR-004-A3).
func seedTenants(t *testing.T, super *pgx.Conn, active, provisioning []string) {
	t.Helper()
	for _, id := range provisioning {
		execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'provisioning')", id)
	}
	for i, id := range active {
		execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id)
		execTenant(t, super, platformtest.Update, id, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', $2)",
			id, fmt.Sprintf("org-%d", i))
		exec(t, super, recordWrite(t, super, "INSERT INTO records (tenant_id, id) VALUES ($1, $1)"), id)
		exec(t, super, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq)
			VALUES (gen_random_uuid(), $1::uuid, 'workflow.start', 'seed', 'rec:' || $1::text, 1)`, id)
		exec(t, super, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, gen_random_uuid(), $1, 'approval')", id)
		exec(t, super, `INSERT INTO idempotency_keys (tenant_id, principal_id, key, request_hash, expires_at)
			VALUES ($1, $1, 'seed', '\x00', now() + interval '1 day')`, id)
	}
}

func wantSQLState(t *testing.T, what string, err error, code string) {
	t.Helper()
	if sqlState(err) != code {
		t.Errorf("%s: err = %v, want SQLSTATE %s", what, err, code)
	}
}

// Every T09, T16, T18a, T252a, P3-02, P3-09, P3-12, P3-30, P3-40, P6-06, P7-01, P3-50 and P8-05 table is under ENABLE and FORCE ROW LEVEL SECURITY, and
// so is every other table in schema public but goose's version table and the
// global host-app registry (TICK-810, db/global-tables.yaml). The global
// platform audit sink (TICK-1266) is under FORCE RLS too (ADR-004-A3 A3-6).
func TestT09EveryTableForcesRLS(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	got := queryString(t, super, `
		SELECT coalesce(string_agg(relname, ',' ORDER BY relname), '') FROM pg_class
		WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p')
		  AND relrowsecurity AND relforcerowsecurity`)
	want := strings.Join(sorted(append(append(append(platformTables(), identityTables()...), "tenant_email_domain", "pending_invite", "tenant_admin_group", "entity_definitions", "entity_definition_versions", "record_counters", "cascade_start", "tenant_auditor_group",
		"audit_log", "audit_log_default", "audit_chain_head", "record_write_keys", "acl_versions", "record_shares",
		"number_formats", "number_format_versions", "numbering_epochs",
		"workflow_definitions", "workflow_definition_versions", "workflow_drafts", "workflow_walk_log", "workflow_cause", "entity_record_estimates", "principal_preferences", "tenant_theme", "access_change_request",
		"date_sweep_head", "date_sweep_state", "date_trigger_fired", "external_access_settings",
		"external_connection", "external_login_state", "tenant_adapter", "tenant_secret", "tenant_secret_key", "entity_action_versions",
		"tenant_ai_settings", "ai_model_config", "agent_version", "agent_run", "agent_turn", "agent_action", "agent_run_key", "agent_payload", "ai_suggestion",
		"app_installation", "scoped_token"), append(append(append(append(slices.Clone(fieldIndexTables), portalTables()...), schemaBackfillTables...), "tenant_limits", "embedding_client", "platform_audit_log"), commentLinkTables...)...)), ",")
	if got != want {
		t.Fatalf("tables with ENABLE + FORCE RLS = %s, want %s", got, want)
	}
	if bad := queryString(t, super, `
		SELECT coalesce(string_agg(relname, ','), '') FROM pg_class
		WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p')
		  AND NOT (relrowsecurity AND relforcerowsecurity) AND relname <> 'goose_db_version'
		  -- the one db/global-tables.yaml entry (TICK-810): platform data, no tenant rows
		  AND relname <> 'embedding_client_registry'`); bad != "" {
		t.Fatalf("tables without ENABLE + FORCE RLS: %s", bad)
	}
}

// Acceptance: tenant A inserting a dedupe_key that B already uses succeeds;
// the same key twice in one tenant does not.
func TestT09DedupeKeyIsPerTenant(t *testing.T) {
	migratedPlatform(t)
	seedTenants(t, superNava(t), []string{tenantA, tenantB}, nil)
	app := asRole(t, "nava_app")
	insert := `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq)
		VALUES (gen_random_uuid(), $1, 'workflow.signal', 'order-42', 'rec:x', 2) RETURNING id`
	if _, err := execIn(app, tenantB, insert, tenantB); err != nil {
		t.Fatalf("B inserts order-42: %v", err)
	}
	if _, err := execIn(app, tenantA, insert, tenantA); err != nil {
		t.Fatalf("A inserts the dedupe_key B already uses: %v", err)
	}
	_, err := execIn(app, tenantA, insert, tenantA)
	wantSQLState(t, "A inserts order-42 twice", err, "23505")
	// The producer's ON CONFLICT DO NOTHING path.
	if n, err := execIn(app, tenantA, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq)
		VALUES (gen_random_uuid(), $1, 'workflow.signal', 'order-42', 'rec:x', 3)
		ON CONFLICT (tenant_id, dedupe_key) DO NOTHING`, tenantA); err != nil || n != 0 {
		t.Fatalf("ON CONFLICT DO NOTHING: %d rows, %v; want 0, nil", n, err)
	}
}

// Acceptance: as nava_app with tenant A, rows of B are invisible in every
// table it can read (nava_worker too). The one exception is
// tenant_identity_binding, which binding_lookup opens on purpose (A.1 step 4).
// With no tenant, or an empty one, every tenant-scoped read gets no rows.
func TestT09TenantRowsInvisible(t *testing.T) {
	migratedPlatform(t)
	seedTenants(t, superNava(t), []string{tenantA, tenantB}, nil)

	// table -> the tenant column, for each role's readable tables.
	readable := map[string]map[string]string{
		"nava_app":    {"tenants": "id", "records": "tenant_id", "outbox": "tenant_id", "workflow_ref": "tenant_id", "idempotency_keys": "tenant_id"},
		"nava_worker": {"tenants": "id", "records": "tenant_id", "outbox": "tenant_id", "workflow_ref": "tenant_id"},
	}
	for role, tables := range readable {
		conn := asRole(t, role)
		for table, col := range tables {
			// "A", then an empty value and no value at all: both are no tenant.
			for _, mode := range []string{"A", "empty", "unset"} {
				var own, other int
				err := inTenantTx(conn, "", func(tx pgx.Tx) error {
					if mode != "unset" {
						v := map[string]string{"A": tenantA, "empty": ""}[mode]
						if _, err := tx.Exec(context.Background(), "SELECT set_config('app.tenant_id', $1, true)", v); err != nil {
							return err
						}
					}
					return tx.QueryRow(context.Background(), fmt.Sprintf(
						"SELECT count(*) FILTER (WHERE %[1]s = $1), count(*) FILTER (WHERE %[1]s <> $1) FROM %[2]s", col, table),
						tenantA).Scan(&own, &other)
				})
				if err != nil {
					t.Fatalf("%s reads %s (tenant %s): %v", role, table, mode, err)
				}
				wantOwn := 0
				if mode == "A" {
					wantOwn = 1
				}
				if own != wantOwn || other != 0 {
					t.Errorf("%s reads %s with tenant %s: own %d, other tenants %d; want %d, 0", role, table, mode, own, other, wantOwn)
				}
			}
		}
	}

	app := asRole(t, "nava_app")
	var n int
	if err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM tenant_identity_binding WHERE tenant_id = $1", tenantB).Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("binding_lookup: %d rows of B, %v; want 1 (the allow-listed lookup)", n, err)
	}

	// B's rows cannot be written from A either: WITH CHECK refuses, and an
	// UPDATE finds nothing.
	for _, w := range []struct{ name, sql string }{
		{"records", "INSERT INTO records (tenant_id, id) VALUES ($1, gen_random_uuid())"},
		{"outbox", "INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq) VALUES (gen_random_uuid(), $1, 'k', 'd-b', 't', 1)"},
		{"workflow_ref", "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, gen_random_uuid(), $1, 'approval')"},
		{"idempotency_keys", `INSERT INTO idempotency_keys (tenant_id, principal_id, key, request_hash, expires_at) VALUES ($1, $1, 'k', '\x00', now())`},
	} {
		_, err := execIn(app, tenantA, w.sql, tenantB)
		wantSQLState(t, "A writes a B row into "+w.name, err, "42501")
	}
	if n, err := execIn(app, tenantA, "UPDATE records SET version = version + 1 WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
		t.Errorf("A updates B's record: %d rows, %v; want 0", n, err)
	}
	if n, err := execIn(app, tenantA, "UPDATE idempotency_keys SET state = 'completed', response_status = 200 WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
		t.Errorf("A updates B's idempotency key: %d rows, %v; want 0", n, err)
	}
}

// Foreign keys include tenant_id: a workflow_ref of A cannot point at B's record.
func TestT09ForeignKeyIncludesTenant(t *testing.T) {
	migratedPlatform(t)
	seedTenants(t, superNava(t), []string{tenantA, tenantB}, nil)
	worker := asRole(t, "nava_worker")
	// Records are seeded with id = tenant id, so B's record id is tenantB.
	_, err := execIn(worker, tenantA, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, gen_random_uuid(), $2, 'approval')", tenantA, tenantB)
	wantSQLState(t, "A's workflow_ref to B's record", err, "23503")
	if _, err := execIn(worker, tenantA, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, gen_random_uuid(), $1, 'approval')", tenantA); err != nil {
		t.Fatalf("A's workflow_ref to its own record: %v", err)
	}
	if n, err := execIn(worker, tenantA, "UPDATE workflow_ref SET closed_at = now() WHERE tenant_id = $1", tenantA); err != nil || n != 2 {
		t.Fatalf("worker closes A's workflow_refs: %d rows, %v; want 2", n, err)
	}
}

// Acceptance: a duplicate (issuer, org_id) binding is rejected, even for
// another tenant.
func TestT09DuplicateBindingRejected(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, []string{tenantX})
	onboard := asRole(t, "nava_onboard")
	// tenantA holds (https://kc/realms/nava, org-0).
	// platform-entry: refused (23505)
	_, err := execIn(onboard, tenantX, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-0')", tenantX)
	wantSQLState(t, "X binds A's (issuer, org_id)", err, "23505")
	if _, err := onboardExecTenant(onboard, tenantX, platformtest.Update, tenantX, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-x')", tenantX); err != nil {
		t.Fatalf("X binds a new org: %v", err)
	}
	// platform-entry: refused (23505)
	_, err = execIn(onboard, tenantX, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id, idp_aliases) VALUES ($1, 'https://kc/realms/nava', 'org-x', '{saml}')", tenantX)
	wantSQLState(t, "X binds its org twice", err, "23505")
}

// Acceptance: nava_onboard inserting a binding for an active tenant is denied,
// its own included.
func TestT09OnboardCannotBindActiveTenant(t *testing.T) {
	migratedPlatform(t)
	seedTenants(t, superNava(t), []string{tenantA}, nil)
	onboard := asRole(t, "nava_onboard")
	// platform-entry: refused (42501)
	_, err := execIn(onboard, tenantA, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-new')", tenantA)
	wantSQLState(t, "binding for active tenant A", err, "42501")
	// platform-entry: refused (42501)
	_, err = execIn(onboard, "", "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-new')", tenantA)
	wantSQLState(t, "binding with no tenant set", err, "42501")
}

// Acceptance: nava_onboard moves its own tenant provisioning -> active; cannot
// move an active tenant back to provisioning; cannot update another tenant.
func TestT09OnboardActivation(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, nil, []string{tenantY})
	onboard := asRole(t, "nava_onboard")

	// Onboarding creates its tenant inside InTenantTx(newTenantID).
	if _, err := onboardExecTenant(onboard, tenantX, platformtest.Create, tenantX, "INSERT INTO tenants (id, state, onboarding_request_hash) VALUES ($1, 'provisioning', '\\x01')", tenantX); err != nil {
		t.Fatalf("create X: %v", err)
	}
	// platform-entry: refused (42501)
	_, err := execIn(onboard, tenantX, "INSERT INTO tenants (id, state) VALUES ($1, 'provisioning')", "0190a000-0000-7000-8000-0000000000f3")
	wantSQLState(t, "create a tenant other than app.tenant_id", err, "42501")
	// platform-entry: refused (42501)
	_, err = execIn(onboard, "0190a000-0000-7000-8000-0000000000f4", "INSERT INTO tenants (id, state) VALUES ($1, 'active')", "0190a000-0000-7000-8000-0000000000f4")
	wantSQLState(t, "create a tenant already active", err, "42501")

	state := func(id string) string {
		return queryString(t, super, "SELECT state FROM tenants WHERE id = $1", id)
	}
	if n, err := onboardExecTenant(onboard, tenantX, platformtest.StateChange, tenantX, "UPDATE tenants SET state = 'active' WHERE id = $1", tenantX); err != nil || n != 1 || state(tenantX) != "active" {
		t.Fatalf("activate X: %d rows, %v, state %s; want 1, nil, active", n, err, state(tenantX))
	}
	if n, err := onboardExecTenant(onboard, tenantX, platformtest.StateChange, tenantX, "UPDATE tenants SET state = 'provisioning' WHERE id = $1", tenantX); sqlState(err) != "42501" || n != 0 || state(tenantX) != "active" {
		t.Errorf("move X back: %d rows, %v, state %s; want 0, 42501 (tenants_state_transition), active", n, err, state(tenantX))
	}
	if n, err := onboardExecTenant(onboard, tenantX, platformtest.StateChange, tenantY, "UPDATE tenants SET state = 'active' WHERE id = $1", tenantY); err != nil || n != 0 || state(tenantY) != "provisioning" {
		t.Errorf("activate Y from X: %d rows, %v, state %s; want 0, nil, provisioning", n, err, state(tenantY))
	}
	// Only state is updatable.
	_, err = execIn(onboard, tenantY, "UPDATE tenants SET onboarding_request_hash = '\\x02' WHERE id = $1", tenantY)
	wantSQLState(t, "update onboarding_request_hash", err, "42501")
}

// Acceptance: with X and Y both provisioning, nava_onboard in InTenantTx(X)
// cannot bind Y: binding_onboard's subquery sees tenants only through
// tenants_onboard_select, which shows X alone.
func TestT09OnboardCannotBindOtherProvisioningTenant(t *testing.T) {
	migratedPlatform(t)
	seedTenants(t, superNava(t), nil, []string{tenantX, tenantY})
	onboard := asRole(t, "nava_onboard")
	// platform-entry: refused (42501)
	_, err := execIn(onboard, tenantX, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-y')", tenantY)
	wantSQLState(t, "bind Y from InTenantTx(X)", err, "42501")
	if _, err := onboardExecTenant(onboard, tenantY, platformtest.Update, tenantY, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-y')", tenantY); err != nil {
		t.Fatalf("bind Y from InTenantTx(Y): %v", err)
	}
}

// Adversarial (TICK-170, ADR-001-E3, AR-029): tenants_onboard_select has no
// state test, so nava_onboard reads its own tenant's row in either state. The
// residual stays one row: after activating X, onboard in InTenantTx(X) reads
// X's active row and nothing of active A or provisioning Y, reads nothing with
// no tenant set, and the wider read does not let it bind X once active.
func TestT09OnboardReadsOnlyOwnRowInEitherState(t *testing.T) {
	migratedPlatform(t)
	seedTenants(t, superNava(t), []string{tenantA}, []string{tenantY})
	onboard := asRole(t, "nava_onboard")
	rowsIn := func(tenant, sql string, args ...any) []string {
		t.Helper()
		var got []string
		err := inTenantTx(onboard, tenant, func(tx pgx.Tx) error {
			rows, err := tx.Query(context.Background(), sql, args...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id, state string
				if err := rows.Scan(&id, &state); err != nil {
					return err
				}
				got = append(got, id+"/"+state)
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatalf("%s in InTenantTx(%q): %v", sql, tenant, err)
		}
		return got
	}
	const all = "SELECT id::text, state FROM tenants ORDER BY id"

	if _, err := onboardExecTenant(onboard, tenantX, platformtest.Create, tenantX, "INSERT INTO tenants (id, state, onboarding_request_hash) VALUES ($1, 'provisioning', '\\x01')", tenantX); err != nil {
		t.Fatalf("create X: %v", err)
	}
	if got, want := rowsIn(tenantX, all), []string{tenantX + "/provisioning"}; !slices.Equal(got, want) {
		t.Errorf("provisioning X sees %v, want %v", got, want)
	}
	if n, err := onboardExecTenant(onboard, tenantX, platformtest.StateChange, tenantX, "UPDATE tenants SET state = 'active' WHERE id = $1", tenantX); err != nil || n != 1 {
		t.Fatalf("activate X: %d rows, %v; want 1, nil", n, err)
	}
	if got, want := rowsIn(tenantX, all), []string{tenantX + "/active"}; !slices.Equal(got, want) {
		t.Errorf("active X sees %v, want %v", got, want)
	}
	if got := rowsIn(tenantX, "SELECT id::text, state FROM tenants WHERE id = ANY($1::uuid[])", []string{tenantA, tenantY}); len(got) != 0 {
		t.Errorf("X reads A or Y by id: %v, want none", got)
	}
	if got := rowsIn("", all); len(got) != 0 {
		t.Errorf("no tenant set sees %v, want none", got)
	}
	// platform-entry: refused (42501)
	_, err := execIn(onboard, tenantX, "INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-x')", tenantX)
	wantSQLState(t, "bind X after activation", err, "42501")
}

// Acceptance (TICK-180, AR-029): nava_onboard's SELECT on tenants is a
// column list, so a column added later is unreadable to it until granted,
// while the four granted columns and both activation shapes still work. The
// database is a fresh copy of the template, so the ALTER does not leak.
func TestT09OnboardSelectIsColumnList(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	exec(t, super, "ALTER TABLE tenants ADD COLUMN probe text")
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()

	if _, err := onboardExecTenant(onboard, tenantX, platformtest.Create, tenantX, "INSERT INTO tenants (id, state, onboarding_request_hash) VALUES ($1, 'provisioning', '\\x01')", tenantX); err != nil {
		t.Fatalf("create X: %v", err)
	}
	_, err := execIn(onboard, tenantX, "SELECT probe FROM tenants")
	wantSQLState(t, "read a column added after the grant", err, "42501")
	var id, state string
	err = inTenantTx(onboard, tenantX, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT id::text, state, onboarding_request_hash, created_at FROM tenants").Scan(&id, &state, new([]byte), new(any))
	})
	if err != nil || id != tenantX || state != "provisioning" {
		t.Fatalf("read granted columns: %s/%s, %v; want %s/provisioning", id, state, err, tenantX)
	}

	if n, err := onboardExecTenant(onboard, tenantX, platformtest.StateChange, tenantX, "UPDATE tenants SET state = 'active' WHERE id = $1 RETURNING id", tenantX); err != nil || n != 1 {
		t.Fatalf("activate X with RETURNING id: %d rows, %v; want 1, nil", n, err)
	}
	// An active tenant never goes back, so the second shape runs on Y.
	seedTenants(t, super, nil, []string{tenantY})
	if n, err := onboardExecTenant(onboard, tenantY, platformtest.StateChange, tenantY, "UPDATE tenants SET state = 'active' WHERE id = $1", tenantY); err != nil || n != 1 {
		t.Fatalf("activate Y: %d rows, %v; want 1, nil", n, err)
	}
}

// Acceptance: exactly the policies of catalog.AllowList do not reference app.tenant_id:
// the A.3 allow-list, each pinned to its command, roles and predicates.
// Every other policy's predicate is exactly the tenant predicate, and no
// policy is FOR ALL or TO PUBLIC (CI-1).
func TestT09PolicyAllowList(t *testing.T) {
	migratedPlatform(t)
	problems, untested, err := catalog.PolicyProblems(context.Background(), superNava(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	want := slices.Sorted(maps.Keys(catalog.AllowList()))
	if !slices.Equal(untested, want) {
		t.Errorf("policies that do not test app.tenant_id = %v, want the allow-list %v", untested, want)
	}
}

// The guard catches a policy that names app.tenant_id without scoping by it.
// Each case adds one policy in a rolled-back transaction and expects the
// guard to flag that policy and nothing else.
func TestT09PolicyAllowListCatchesLeaks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()
	canon := "tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	for _, c := range []struct{ name, ddl string }{
		// Names the setting, scopes nothing: a tenant-A session inserts B's rows.
		{"leak_is_not_null", "CREATE POLICY leak_is_not_null ON records FOR INSERT TO nava_app " +
			"WITH CHECK (current_setting('app.tenant_id', true) IS NOT NULL)"},
		// Tenant-scoped USING, open WITH CHECK: an update moves a row to another tenant.
		{"leak_check_true", "CREATE POLICY leak_check_true ON records FOR UPDATE TO nava_app " +
			"USING (" + canon + ") WITH CHECK (true)"},
		// The tenant predicate, widened.
		{"leak_or_true", "CREATE POLICY leak_or_true ON records FOR SELECT TO nava_app " +
			"USING (" + canon + " OR true)"},
		// An allow-listed name on another table (TICK-138): matched on
		// schema.table.name, so it is off the list, and the name is reused.
		{"outbox_relay_select", "CREATE POLICY outbox_relay_select ON records FOR SELECT TO nava_relay USING (true)"},
		// The tenant predicate, but FOR ALL.
		{"leak_for_all", "CREATE POLICY leak_for_all ON records TO nava_app " +
			"USING (" + canon + ") WITH CHECK (" + canon + ")"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tx, err := super.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, c.ddl); err != nil {
				t.Fatalf("%s: %v", c.ddl, err)
			}
			problems, _, err := catalog.PolicyProblems(ctx, tx)
			if err != nil {
				t.Fatal(err)
			}
			if len(problems) == 0 {
				t.Fatalf("guard passed %s", c.ddl)
			}
			for _, p := range problems {
				if !strings.HasPrefix(p, c.name+" ") {
					t.Errorf("unexpected problem: %s", p)
				}
			}
		})
	}
}

// The allow-listed relay and purge policies reach only what A.3 gives them.
func TestT09RelayAndPurgeScope(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	ctx := context.Background()

	relay := asRole(t, "nava_relay")
	var n int
	if err := relay.QueryRow(ctx, "SELECT count(DISTINCT tenant_id) FROM outbox WHERE dispatched_at IS NULL").Scan(&n); err != nil || n != 2 {
		t.Fatalf("relay polls pending outbox: %d tenants, %v; want 2", n, err)
	}
	for _, q := range []string{"SELECT dedupe_key FROM outbox", "SELECT last_error FROM outbox", "SELECT id FROM records", "SELECT outbox_id FROM workflow_ref"} {
		_, err := relay.Exec(ctx, q)
		wantSQLState(t, "relay: "+q, err, "42501")
	}
	if tag, err := relay.Exec(ctx, "UPDATE outbox SET dispatched_at = now(), attempts = attempts + 1 WHERE tenant_id = $1", tenantA); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("relay dispatches A's row: %v, %v", tag, err)
	}
	if tag, err := relay.Exec(ctx, "UPDATE outbox SET dead_at = now() WHERE tenant_id = $1", tenantA); err != nil || tag.RowsAffected() != 0 {
		t.Errorf("relay updates a dispatched row: %v, %v; want 0 rows", tag, err)
	}
	_, err := relay.Exec(ctx, "UPDATE outbox SET tenant_id = $1", tenantB)
	wantSQLState(t, "relay rewrites tenant_id", err, "42501")

	// Age A's rows past every expiry; B's stay fresh.
	exec(t, super, "UPDATE outbox SET dispatched_at = now() - interval '8 days' WHERE tenant_id = $1", tenantA)
	exec(t, super, "UPDATE workflow_ref SET closed_at = now() - interval '31 days' WHERE tenant_id = $1", tenantA)
	exec(t, super, "UPDATE workflow_ref SET closed_at = now() WHERE tenant_id = $1", tenantB)
	exec(t, super, "UPDATE idempotency_keys SET expires_at = now() - interval '1 second' WHERE tenant_id = $1", tenantA)

	purge := asRole(t, "nava_purge")
	for _, table := range []string{"outbox", "workflow_ref", "idempotency_keys"} {
		// It sees every run, to tell whether one took its signals (TICK-1589),
		// but deletes only the expired ones.
		want := 0
		if table == "workflow_ref" {
			want = 1
		}
		if err := purge.QueryRow(ctx, "SELECT count(*) FILTER (WHERE tenant_id = $1) FROM "+table, tenantB).Scan(&n); err != nil || n != want {
			t.Errorf("purge sees %d unexpired %s rows, %v; want %d", n, table, err, want)
		}
		tag, err := purge.Exec(ctx, "DELETE FROM "+table)
		if err != nil || tag.RowsAffected() != 1 {
			t.Errorf("purge deletes %s: %v, %v; want 1 row (A's)", table, tag, err)
		}
		if left := queryString(t, super, "SELECT string_agg(tenant_id::text, ',') FROM "+table); left != tenantB {
			t.Errorf("%s after purge holds %s, want only B", table, left)
		}
	}
	_, err = purge.Exec(ctx, "SELECT payload FROM outbox")
	wantSQLState(t, "purge reads payload", err, "42501")
}

// Writes under FORCE RLS fail closed without a tenant: no tenant, no insert.
func TestT09NoTenantNoWrite(t *testing.T) {
	migratedPlatform(t)
	seedTenants(t, superNava(t), []string{tenantA}, nil)
	app := asRole(t, "nava_app")
	_, err := execIn(app, "", "INSERT INTO records (tenant_id, id) VALUES ($1, gen_random_uuid())", tenantA)
	wantSQLState(t, "insert with no tenant", err, "42501")
}

// recordWrite is write wrapped by withRecordEntry once the records
// commit-check trigger is attached (P5-13c, TICK-530), and write unchanged
// before it: partial-migration tests seed through the same helpers at
// versions where audit_log is S9's table or the trigger is not there yet.
func recordWrite(t *testing.T, super *pgx.Conn, write string) string {
	t.Helper()
	if queryString(t, super, `SELECT count(*)::text FROM pg_trigger
		WHERE tgrelid = 'records'::regclass AND tgname = 'records_audit_commit_check'`) == "0" {
		return write
	}
	return withRecordEntry(write)
}

// withRecordEntry turns one INSERT or UPDATE of records (no RETURNING) into
// a statement that also writes each written row's audit_log entry, so a
// fixture's COMMIT passes the records commit-check trigger (P5-13b,
// ADR-004 decision 2). It runs as any role with the writer grants, or the
// superuser.
func withRecordEntry(write string) string {
	action := "create"
	if strings.HasPrefix(strings.TrimSpace(strings.ToUpper(write)), "UPDATE") {
		action = "update"
	}
	return "WITH r AS (" + write + " RETURNING tenant_id, id, version) " +
		`INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after, actor_system, source)
		 SELECT tenant_id, gen_random_uuid(), 'record', '` + action + `', 'record', id, version, 'system', 'system' FROM r`
}
