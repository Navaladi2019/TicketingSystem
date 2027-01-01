//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// P3-30 (TICK-615): acl_versions and record_shares, the S10 authorization
// tables. Per tenant under FORCE RLS, insert-only for nava_app and
// nava_worker, nothing for any other role, and composite foreign keys that
// hold the tenant.

const (
	// insertACL: tenant $1, type $2, version $3, publisher $4.
	insertACL = `WITH r AS (INSERT INTO acl_versions (tenant_id, entity_definition_id, version, rules, masks, published_by)
		VALUES ($1, $2, $3, '[]', '[]', $4) RETURNING tenant_id, entity_definition_id, version) ` + aclEntry
	// insertShare: tenant $1, record $2, user $3, group $4, kind $5,
	// granter $6 (TICK-625: user_id and group_id replace principal_id).
	insertShare = `INSERT INTO record_shares (tenant_id, record_id, user_id, group_id, principal_kind, granted_by)
		VALUES ($1, $2, $3, $4, $5, $6)`
	// insertShareGroup: tenant $1, group id $2, both the tenant's.
	insertShareGroup = `INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
		VALUES ($1::uuid, $2::uuid, 'kc-' || $2::text, '/t/' || $1::text || '/shares')`
)

// aclEntry writes the audit entry of each acl_versions row of the CTE r, so
// the fixture's COMMIT passes the commit check acl_versions has since P3-35
// (the same shape as withRecordEntry).
const aclEntry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, entity_definition_id,
		version_after, actor_system, source, content_sha256)
	SELECT tenant_id, gen_random_uuid(), 'config', 'publish', 'acl_policy', entity_definition_id, entity_definition_id,
		version, 'system', 'system', sha256('acl') FROM r`

var aclTables = []string{"acl_versions", "record_shares"} //nolint:gochecknoglobals // read-only test/bench fixture, set once

// seedACL writes, as the superuser, for each tenant: seedPipeline's rows
// (among them a principal and a group whose id is the tenant id), ACL version
// 1 of the tenant's type and a share of its pipeline record with its
// principal (every id is the tenant id but the record's).
func seedACL(t *testing.T, super *pgx.Conn, tenants ...string) {
	t.Helper()
	seedPipeline(t, super, tenants...)
	for _, id := range tenants {
		exec(t, super, insertACL, id, id, 1, id)
		exec(t, super, insertShare, id, pipelineRecord(id), id, nil, "user", id)
	}
}

// Acceptance: both roles may SELECT both tables and INSERT record_shares;
// only nava_app may INSERT acl_versions (ADR-010-A1 A1-3, TICK-940); nothing
// more, and no other role has any privilege on either. RLS is ENABLEd and
// FORCEd.
//
// "No other role" is every role in the cluster but superusers, the
// built-in pg_* roles and the owner nava_migrator, read from pg_roles rather
// than listed by hand, so a role a later migration adds (as ADR-004 added
// nava_audit_reader and nava_erasure) is checked without editing this test.
func TestP330Grants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	roles := queryString(t, super, `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles
		WHERE NOT rolsuper AND rolname NOT LIKE 'pg\_%' AND rolname <> 'nava_migrator'`)
	for _, must := range []string{"nava_app", "nava_worker", "nava_audit_reader", "nava_erasure"} {
		if !slices.Contains(strings.Split(roles, ","), must) {
			t.Fatalf("roles in the cluster = %s, want %s among them", roles, must)
		}
	}
	for _, table := range aclTables {
		for _, role := range strings.Split(roles, ",") {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
				want := (role == "nava_app" || role == "nava_worker") && (priv == "SELECT" || priv == "INSERT")
				if table == "acl_versions" && role == "nava_worker" && priv == "INSERT" {
					want = false
				}
				got := queryBool(t, super, "SELECT has_table_privilege($1, $2, $3)", role, "public."+table, priv)
				if got != want {
					t.Errorf("%s %s on %s = %v, want %v", role, priv, table, got, want)
				}
			}
		}
		if got := queryString(t, super, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class
			WHERE oid = $1::regclass`, table); got != "truetrue" {
			t.Errorf("%s RLS enabled and forced = %s, want truetrue", table, got)
		}
	}
}

// Acceptance: tenant A cannot read or insert tenant B's rows as nava_app or
// nava_worker, and with no tenant or an empty one they see nothing.
func TestP330TenantIsolation(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedACL(t, super, tenantA, tenantB)

	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		for _, table := range aclTables {
			for _, tenant := range []string{tenantA, "", "unset"} {
				var own, other int
				err := inTenantTx(conn, "", func(tx pgx.Tx) error {
					if tenant != "unset" {
						if _, err := tx.Exec(context.Background(), "SELECT set_config('app.tenant_id', $1, true)", tenant); err != nil {
							return err
						}
					}
					return tx.QueryRow(context.Background(),
						"SELECT count(*) FILTER (WHERE tenant_id = $1), count(*) FILTER (WHERE tenant_id <> $1) FROM "+table,
						tenantA).Scan(&own, &other)
				})
				wantOwn := 0
				if tenant == tenantA {
					wantOwn = 1
				}
				if err != nil || own != wantOwn || other != 0 {
					t.Errorf("%s reads %s with tenant %q: own %d, other %d, %v; want %d, 0", role, table, tenant, own, other, err, wantOwn)
				}
			}
		}

		// An insert for tenant B from tenant A's transaction fails the policy.
		_, err := execIn(conn, tenantA, insertACL, tenantB, tenantB, 2, tenantB)
		wantSQLState(t, role+" in tenant A publishes tenant B's ACL", err, "42501")
		_, err = execIn(conn, tenantA, insertShare, tenantB, pipelineRecord(tenantB), nil, tenantB, "group", tenantB)
		wantSQLState(t, role+" in tenant A shares for tenant B", err, "42501")
		_, err = execIn(conn, "", insertACL, tenantA, tenantA, 2, tenantA)
		wantSQLState(t, role+" with no tenant publishes an ACL", err, "42501")
	}
	for _, role := range []string{"nava_onboard", "nava_groupsync", "nava_relay", "nava_purge", "nava_audit_reader", "nava_erasure"} {
		for _, table := range aclTables {
			_, err := execIn(asRole(t, role), tenantA, "SELECT count(*) FROM "+table)
			wantSQLState(t, role+" reads "+table, err, "42501")
		}
	}
}

// Acceptance: two versions of one type's ACL are inserted, and an UPDATE or
// DELETE of either table is refused. nava_app publishes; nava_worker may not
// (ADR-010-A1 A1-3, TICK-940).
func TestP330Immutable(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedACL(t, super, tenantA)

	app := asRole(t, "nava_app")
	for _, version := range []int{2, 3} {
		if _, err := execIn(app, tenantA, insertACL, tenantA, tenantA, version, tenantA); err != nil {
			t.Fatalf("nava_app publishes ACL version %d: %v", version, err)
		}
	}
	_, err := execIn(app, tenantA, insertACL, tenantA, tenantA, 3, tenantA)
	wantSQLState(t, "nava_app republishes an existing version", err, "23505")
	_, err = execIn(app, tenantA, insertACL, tenantA, tenantA, 0, tenantA)
	wantSQLState(t, "nava_app publishes version 0", err, "23514")
	_, err = execIn(asRole(t, "nava_worker"), tenantA, insertACL, tenantA, tenantA, 4, tenantA)
	wantSQLState(t, "nava_worker publishes an ACL", err, "42501")
	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		for _, q := range []string{
			"UPDATE acl_versions SET rules = '[]' WHERE tenant_id = $1",
			"DELETE FROM acl_versions WHERE tenant_id = $1",
			"UPDATE record_shares SET principal_kind = 'group' WHERE tenant_id = $1",
			"DELETE FROM record_shares WHERE tenant_id = $1",
		} {
			_, err := execIn(conn, tenantA, q, tenantA)
			wantSQLState(t, role+": "+q, err, "42501")
		}
	}
	if got := queryString(t, super, `SELECT string_agg(version::text, ',' ORDER BY version) FROM acl_versions
		WHERE tenant_id = $1 AND entity_definition_id = $1`, tenantA); got != "1,2,3" {
		t.Errorf("tenant A's ACL versions = %s, want 1,2,3", got)
	}
	// The evaluator's lookup: the newest version, by the primary key.
	if got := queryString(t, super, `SELECT version::text FROM acl_versions
		WHERE tenant_id = $1 AND entity_definition_id = $1 ORDER BY version DESC LIMIT 1`, tenantA); got != "3" {
		t.Errorf("newest ACL version = %s, want 3", got)
	}
}

// Acceptance: the composite foreign keys hold the tenant, though the policy
// passes the row: tenant A cannot share tenant B's record, publish an ACL for
// tenant B's type, or name tenant B's principal as publisher or granter.
func TestP330ForeignKeysRejectCrossTenant(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedACL(t, super, tenantA, tenantB)
	// A tenant B record whose id tenant A does not have.
	other := "0b000000-0000-4000-8000-0000000000b7"
	exec(t, super, withRecordEntry("INSERT INTO records (tenant_id, id) VALUES ($1, $2)"), tenantB, other)

	app := asRole(t, "nava_app")
	_, err := execIn(app, tenantA, insertShare, tenantA, other, tenantA, nil, "user", tenantA)
	wantSQLState(t, "tenant A shares tenant B's record", err, "23503")
	_, err = execIn(app, tenantA, insertACL, tenantA, tenantB, 2, tenantA)
	wantSQLState(t, "tenant A publishes an ACL for tenant B's type", err, "23503")
	_, err = execIn(app, tenantA, insertACL, tenantA, tenantA, 2, tenantB)
	wantSQLState(t, "tenant A names tenant B's principal as publisher", err, "23503")
	_, err = execIn(app, tenantA, insertShare, tenantA, pipelineRecord(tenantA), nil, tenantA, "group", tenantB)
	wantSQLState(t, "tenant A names tenant B's principal as granter", err, "23503")

	// principal_kind is user or group; a user and a group with the same id
	// are two shares, and a repeat of either is refused.
	_, err = execIn(app, tenantA, insertShare, tenantA, pipelineRecord(tenantA), tenantA, nil, "role", tenantA)
	wantSQLState(t, "a share with principal_kind role", err, "23514")
	if _, err := execIn(app, tenantA, insertShare, tenantA, pipelineRecord(tenantA), nil, tenantA, "group", nil); err != nil {
		t.Errorf("sharing with a group whose id a user also has: %v", err)
	}
	_, err = execIn(app, tenantA, insertShare, tenantA, pipelineRecord(tenantA), tenantA, nil, "user", tenantA)
	wantSQLState(t, "a repeat share", err, "23505")
}

// The index set is the two primary keys and the list join's
// record_shares_principal, each led by tenant_id.
func TestP330IndexSet(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	got := queryString(t, super, `SELECT string_agg(indexrelid::regclass::text || ' ' || pg_get_indexdef(indexrelid), E'\n' ORDER BY indexrelid::regclass::text)
		FROM pg_index WHERE indrelid IN ('acl_versions'::regclass, 'record_shares'::regclass)`)
	want := "acl_versions_pkey CREATE UNIQUE INDEX acl_versions_pkey ON public.acl_versions USING btree (tenant_id, entity_definition_id, version)\n" +
		"record_shares_pkey CREATE UNIQUE INDEX record_shares_pkey ON public.record_shares USING btree (tenant_id, record_id, principal_kind, principal_id)\n" +
		"record_shares_principal CREATE INDEX record_shares_principal ON public.record_shares USING btree (tenant_id, principal_id)"
	if got != want {
		t.Errorf("index set:\n%s\nwant:\n%s", got, want)
	}
}

// aclTablesMigration creates acl_versions and record_shares;
// aclShapeCheckMigration creates the acl_*_valid functions their CHECKs call
// (TICK-629).
const (
	aclTablesMigration     = "20261108124249_acl_tables.sql"
	aclShapeCheckMigration = "20261109100000_acl_versions_shape_check.sql"
)

// beforeACLTables is the pair of manifests for a run of the migrations in
// fsys: when fsys stops before aclTablesMigration, both tables are left out
// of the grants and audited manifests, which name tables the run has not
// created yet (the grant step fails on a missing table); when it stops before
// aclShapeCheckMigration, the acl_*_valid functions are left out of the
// grants manifest alike. Otherwise m and a are returned unchanged. Tests that
// migrate to an earlier version use it.
func beforeACLTables(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	m = beforeOfferedActions(fsys, m)
	m, a = beforeAppTables(fsys, m, a)
	m, a = beforeAITables(fsys, m, a)
	m, a = beforeWalkLog(fsys, m, a)
	m, a = beforeActionVersions(fsys, m, a)
	m, a = beforeDrafts(fsys, m, a)
	m, a = beforeSecretStore(fsys, m, a)
	m = beforePosition(fsys, m)
	m = beforeRunOutcome(fsys, m)
	m = beforeSignalSeq(fsys, m)
	m = beforeAddressUpdate(fsys, m)
	m, a = beforeConnections(fsys, m, a)
	m, a = beforePortalTables(fsys, m, a)
	m, a = beforeTenantAbandon(fsys, m, a)
	m = beforeTenantState(fsys, m)
	m, a = beforeEmbeddingClients(fsys, m, a)
	m = beforeRegistrationHash(fsys, m)
	m = beforePublishedBySystem(fsys, m)
	m = beforeDefinitionLayout(fsys, m)
	m, a = beforeCategoryColumns(fsys, m, a)
	m, a = beforeRegistrySlots(fsys, m, a)
	m, a = beforePxSlots(fsys, m, a)
	m, a = beforeDiffNULEscaped(fsys, m, a)
	m, a = beforeEnvelopeV2(fsys, m, a)
	m = beforeFormat2Checks(fsys, m)
	m = beforeUnderSetsCap(fsys, m)
	m, a = beforeOrgUnits(fsys, m, a)
	m, a = beforeOrgUnitClosure(fsys, m, a)
	m, a = beforePrincipalPreferences(fsys, m, a)
	m, a = beforeTenantTheme(fsys, m, a)
	m, a = beforeAccessChangeRequest(fsys, m, a)
	m, a = beforeDateSweep(fsys, m, a)
	m, a = beforeExternalPrincipals(fsys, m, a)
	m, a = beforeEntityRecordEstimates(fsys, m, a)
	m, a = beforeNumberFormats(fsys, m, a)
	m, a = beforeNumberingMode(fsys, m, a)
	_, errTables := fs.Stat(fsys, aclTablesMigration)
	_, errCheck := fs.Stat(fsys, aclShapeCheckMigration)
	if errTables == nil && errCheck == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		if errTables != nil {
			tables := make(map[string]map[string][]string, len(r.Tables))
			for tbl, privs := range r.Tables {
				if !slices.Contains(aclTables, tbl) {
					tables[tbl] = privs
				}
			}
			r.Tables = tables
		}
		functions := make(map[string][]string, len(r.Functions))
		for fn, privs := range r.Functions {
			if !strings.HasPrefix(fn, "public.acl_") {
				functions[fn] = privs
			}
		}
		r.Functions = functions
		gm.Roles[name] = r
	}
	if errTables == nil {
		return &gm, a
	}
	am := *a
	am.Audited = make(map[string]audited.Table, len(a.Audited))
	for name, e := range a.Audited {
		if !slices.Contains(aclTables, name) {
			am.Audited[name] = e
		}
	}
	return &gm, &am
}

// Acceptance (P3-35, TICK-620; ADR-004 CI-A3): acl_versions carries the audit
// commit check. A publish with no audit entry for its entity type in the same
// transaction is refused at COMMIT with audit_missing, and the same insert
// with its entry commits. nava_app is the one writer since ADR-010-A1 A1-3
// (TICK-940); nava_worker is refused by its grant before any commit check.
func TestP335ACLPublishWithoutAnAuditEntryIsRefused(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedACL(t, super, tenantA)

	const bare = `INSERT INTO acl_versions (tenant_id, entity_definition_id, version, rules, masks, published_by)
		VALUES ($1, $2, $3, '[]', '[]', $4)`
	app := asRole(t, "nava_app")
	_, err := execIn(app, tenantA, bare, tenantA, tenantA, 2, tenantA)
	if code, constraint := pgErrDetail(err); code != "23514" || constraint != "acl_versions_audit_commit_check" {
		t.Errorf("nava_app publishes with no audit entry: err = %v (constraint %q), want 23514 from acl_versions_audit_commit_check", err, constraint)
	}
	if _, err := execIn(app, tenantA, insertACL, tenantA, tenantA, 3, tenantA); err != nil {
		t.Errorf("nava_app publishes with its audit entry: %v", err)
	}
	_, err = execIn(asRole(t, "nava_worker"), tenantA, insertACL, tenantA, tenantA, 5, tenantA)
	wantSQLState(t, "nava_worker publishes with its audit entry", err, "42501")
	if got := queryString(t, super, `SELECT string_agg(version::text, ',' ORDER BY version) FROM acl_versions
		WHERE tenant_id = $1 AND entity_definition_id = $1`, tenantA); got != "1,3" {
		t.Errorf("versions after the refused publishes = %s, want 1,3 (the refused ones wrote nothing)", got)
	}
}

// beforeNumberingMode returns m and a without entity_definitions.numbering_mode
// (P3-36f, TICK-659) when fsys lacks the migration that adds it: no UPDATE
// grant on the column, and no audited column, so a run over fsys applies a
// manifest whose columns exist.
func beforeNumberingMode(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	m, a = beforeWorkflowTables(fsys, m, a)
	m, a = beforeFieldIndexTables(fsys, m, a)
	m, a = beforeSchemaBackfillTables(fsys, m, a)
	m, a = beforeTenantLimits(fsys, m, a)
	m, a = beforeCommentsLinks(fsys, m, a)
	m = beforeFieldIndexTrigger(fsys, m)
	if _, err := fs.Stat(fsys, numberingModeMigration); err == nil {
		return m, a
	}
	const table, column = "entity_definitions", "numbering_mode"
	without := func(cols []string) []string {
		return slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == column })
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		if privs, ok := r.Tables[table]; ok {
			tables := maps.Clone(r.Tables)
			p := make(map[string][]string, len(privs))
			for priv, cols := range privs {
				p[priv] = without(cols)
			}
			tables[table] = p
			r.Tables = tables
		}
		gm.Roles[name] = r
	}
	am := *a
	am.Audited = maps.Clone(a.Audited)
	if e, ok := am.Audited[table]; ok {
		e.AuditedColumns = without(e.AuditedColumns)
		am.Audited[table] = e
	}
	return &gm, &am
}
