//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/clientgate"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
)

// S23 P8-05 (TICK-810; ADR-007 D2, D13; PLAN-008 contract C4; RFC-017 Q2):
// the platform table embedding_client_registry, written only by nava_onboard
// (the operator route), and the tenant table embedding_client under FORCE
// RLS, which nava_app reads, inserts and updates in its own tenant only.

const (
	// embeddingSubjectMigration registers the audit subject type; its
	// validate step follows. embeddingTablesMigration creates both tables.
	embeddingSubjectMigration         = "20261203233500_audit_log_subject_embedding_client.sql"
	embeddingSubjectValidateMigration = "20261203233600_audit_log_subject_embedding_client_validate.sql"
	embeddingTablesMigration          = "20261203233700_embedding_client_tables.sql"
	// platformAuditMigration creates platform_audit_log and attaches its
	// commit check to the registry (TICK-1266).
	platformAuditMigration = "20261204120000_platform_audit_log.sql"

	// registerClient: client $1, kind $2.
	registerClient = `INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by)
		VALUES ($1, 'Host ' || $1, $2, 'operator-sub')`
	// enableClient: tenant $1, client $2, share $3, creator $4.
	enableClient = `INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, rate_limit_share, created_by)
		VALUES ($1, $2, '{https://host.example.test}', 'enabled', $3, $4)`
)

var embeddingTables = []string{"embedding_client", "embedding_client_registry"} //nolint:gochecknoglobals // read-only test fixture, set once

// seedEmbedding registers clients "shared" (browser) and "only-b"
// (integration), and enables "shared" in every given tenant, as the
// superuser, created by the principal whose id is the tenant id
// (seedPipeline).
func seedEmbedding(t *testing.T, super *pgx.Conn, tenants ...string) {
	t.Helper()
	seedPipeline(t, super, tenants...)
	// These tests check the table's grants, RLS and constraints with bare
	// rows, not the PUT route's writes: the commit check (TICK-815) is off
	// for the database, which each test migrates afresh. The check itself is
	// TestTick815CommitCheck.
	exec(t, super, "ALTER TABLE embedding_client DISABLE TRIGGER embedding_client_audit_commit_check")
	registerClientAudited(t, super, "shared", embedding.KindBrowser)
	registerClientAudited(t, super, "only-b", embedding.KindIntegration)
	for _, id := range tenants {
		exec(t, super, enableClient, id, "shared", "0.50", id)
	}
}

// registerClientAudited runs registerClient for client and kind on conn in
// one transaction with its platform_audit_log entry (ADR-004-A3 A3-9,
// TICK-1266): a registry write with no entry fails at COMMIT.
func registerClientAudited(t *testing.T, conn *pgx.Conn, client, kind string) {
	t.Helper()
	if _, err := platformtest.Exec(context.Background(), conn, subjects.PlatformEmbeddingClientRegistry, client, platformtest.Create,
		registerClient, client, kind); err != nil {
		t.Fatalf("register %s: %v", client, err)
	}
}

// Acceptance (catalog): the exact grant set per role on both tables. On
// embedding_client nava_app has table-level SELECT, INSERT and UPDATE only on
// the listed columns, and nothing else; on the registry nava_onboard SELECTs
// and INSERTs, nava_app reads the four public columns, nava_groupsync reads
// client_id, kind and state (TICK-821); every other role has nothing on
// either. RLS is ENABLEd and FORCEd on the tenant table with one
// policy per command TO nava_app, and absent on the registry (no policy).
func TestTick810Grants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	roles := strings.Split(queryString(t, super, `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles
		WHERE NOT rolsuper AND rolname NOT LIKE 'pg\_%' AND rolname <> 'nava_migrator'`), ",")
	for _, must := range []string{"nava_app", "nava_worker", "nava_onboard", "nava_audit_reader", "nava_groupsync"} {
		if !slices.Contains(roles, must) {
			t.Fatalf("roles in the cluster = %v, want %s among them", roles, must)
		}
	}
	// want: table -> role -> privilege -> columns; nil columns is a
	// table-level grant.
	want := map[string]map[string]map[string][]string{
		"embedding_client": {
			"nava_app": {
				"SELECT": nil,
				"INSERT": {"allowed_origins", "client_id", "created_by", "rate_limit_share", "state", "tenant_id"},
				"UPDATE": {"allowed_origins", "rate_limit_share", "state", "updated_at", "version"},
			},
		},
		"embedding_client_registry": {
			"nava_onboard": {
				"SELECT": nil,
				"INSERT": {"client_id", "created_by", "display_name", "kind", "registration_hash", "state"},
			},
			"nava_app": {"SELECT": {"client_id", "display_name", "kind", "state"}},
			// TICK-821 (ADR-007 D4, plan contract C4): group sync confirms a
			// service account against the registry. Replaces TICK-810's "group
			// sync does not read the registry" by the Postgres and Security
			// verdicts on PR #1100 (option (a)): no tenant data, no RLS,
			// read-only, fewer columns than nava_app.
			"nava_groupsync": {"SELECT": {"client_id", "kind", "state"}},
		},
	}
	for _, table := range embeddingTables {
		cols := strings.Split(queryString(t, super, `SELECT string_agg(attname, ',' ORDER BY attname) FROM pg_attribute
			WHERE attrelid = $1::regclass AND attnum > 0 AND NOT attisdropped`, table), ",")
		for _, role := range roles {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
				wantCols, granted := want[table][role][priv]
				tableLevel := granted && wantCols == nil
				if got := queryBool(t, super, "SELECT has_table_privilege($1, $2, $3)", role, "public."+table, priv); got != tableLevel {
					t.Errorf("%s table-level %s on %s = %v, want %v", role, priv, table, got, tableLevel)
				}
				if priv == "DELETE" || priv == "TRUNCATE" || priv == "TRIGGER" {
					continue
				}
				for _, col := range cols {
					wantCol := tableLevel || slices.Contains(wantCols, col)
					if got := queryBool(t, super, "SELECT has_column_privilege($1, $2, $3, $4)", role, "public."+table, col, priv); got != wantCol {
						t.Errorf("%s %s on %s.%s = %v, want %v", role, priv, table, col, got, wantCol)
					}
				}
			}
		}
	}
	if got := queryString(t, super, `SELECT string_agg(relname || '=' || relrowsecurity::text || relforcerowsecurity::text, ' ' ORDER BY relname)
		FROM pg_class WHERE oid IN ('embedding_client'::regclass, 'embedding_client_registry'::regclass)`); got != "embedding_client=truetrue embedding_client_registry=falsefalse" {
		t.Errorf("RLS enabled and forced = %s, want embedding_client=truetrue embedding_client_registry=falsefalse", got)
	}
	if got := queryString(t, super, `SELECT string_agg(tablename || ':' || policyname || ':' || cmd || ':' || array_to_string(roles::text[], ','), ' ' ORDER BY tablename, cmd)
		FROM pg_policies WHERE tablename IN ('embedding_client', 'embedding_client_registry')`); got !=
		"embedding_client:embedding_client_insert:INSERT:nava_app embedding_client:embedding_client_select:SELECT:nava_app embedding_client:embedding_client_update:UPDATE:nava_app" {
		t.Errorf("policies = %s, want one per command on embedding_client TO nava_app, none on the registry", got)
	}
}

// Acceptance: as nava_app in tenant A, SELECT, INSERT and UPDATE see and
// write only A; an INSERT with B's tenant_id fails WITH CHECK; with no tenant
// or an empty one nothing is visible; a client_id absent from the registry
// fails the foreign key; tenant B's principal as creator fails the composite
// foreign key; DELETE is refused.
func TestTick810TenantIsolation(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEmbedding(t, super, tenantA, tenantB)
	exec(t, super, enableClient, tenantB, "only-b", "0.25", tenantB)
	app := asRole(t, "nava_app")
	ctx := context.Background()

	for _, tenant := range []string{tenantA, "", "unset"} {
		var own, other int
		err := inTenantTx(app, "", func(tx pgx.Tx) error {
			if tenant != "unset" {
				if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenant); err != nil {
					return err
				}
			}
			return tx.QueryRow(ctx, "SELECT count(*) FILTER (WHERE tenant_id = $1), count(*) FILTER (WHERE tenant_id <> $1) FROM embedding_client",
				tenantA).Scan(&own, &other)
		})
		wantOwn := 0
		if tenant == tenantA {
			wantOwn = 1
		}
		if err != nil || own != wantOwn || other != 0 {
			t.Errorf("nava_app reads embedding_client with tenant %q: own %d, other %d, %v; want %d, 0", tenant, own, other, err, wantOwn)
		}
	}

	// The gate's shipped lookup (clientgate.LookupQuery) of a client both
	// tenants enabled returns A's row; of a client only B enabled, nothing.
	var share string
	if err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		var state, regState string
		var origins []string
		return tx.QueryRow(ctx, clientgate.LookupQuery, "shared", tenantA).Scan(&state, &regState, &origins, &share)
	}); err != nil || share != "0.50" {
		t.Errorf("tenant A's gate lookup of shared: share %q, %v; want 0.50", share, err)
	}
	if n, err := execIn(app, tenantA, clientgate.LookupQuery, "only-b", tenantA); err != nil || n != 0 {
		t.Errorf("tenant A's gate lookup of only-b = %d rows, %v; want 0", n, err)
	}

	// UPDATE reaches A's row only, by client_id alone.
	if n, err := execIn(app, tenantA, `UPDATE embedding_client SET state = 'disabled', version = version + 1, updated_at = now()
		WHERE client_id = 'shared'`); err != nil || n != 1 {
		t.Errorf("tenant A disables shared = %d rows, %v; want 1", n, err)
	}
	if n, err := execIn(app, tenantA, `UPDATE embedding_client SET state = 'enabled' WHERE client_id = 'only-b'`); err != nil || n != 0 {
		t.Errorf("tenant A re-enables tenant B's only-b = %d rows, %v; want 0", n, err)
	}
	if got := queryString(t, super, `SELECT string_agg(tenant_id::text || ':' || client_id || ':' || state || ':' || version, ' ' ORDER BY tenant_id, client_id)
		FROM embedding_client`); got != tenantA+":shared:disabled:2 "+tenantB+":only-b:enabled:1 "+tenantB+":shared:enabled:1" {
		t.Errorf("rows after tenant A's updates = %s", got)
	}

	// INSERT: A's own row with its own principal passes; B's tenant_id
	// fails WITH CHECK; no tenant fails; an unregistered client fails the
	// foreign key; B's principal fails the composite foreign key.
	if _, err := execIn(app, tenantA, enableClient, tenantA, "only-b", "1", tenantA); err != nil {
		t.Errorf("tenant A enables only-b: %v", err)
	}
	_, err := execIn(app, tenantA, enableClient, tenantB, "shared", "0.5", tenantB)
	wantSQLState(t, "tenant A inserts a row with tenant B's tenant_id", err, "42501")
	_, err = execIn(app, "", enableClient, tenantA, "shared", "0.5", tenantA)
	wantSQLState(t, "an insert with no tenant set", err, "42501")
	exec(t, super, "DELETE FROM embedding_client WHERE tenant_id = $1 AND client_id = 'only-b'", tenantA)
	_, err = execIn(app, tenantA, enableClient, tenantA, "never-registered", "0.5", tenantA)
	if code, con := pgErrDetail(err); code != "23503" || con != "embedding_client_client_id_fkey" {
		t.Errorf("tenant A enables an unregistered client: %v (constraint %q), want 23503 on embedding_client_client_id_fkey", err, con)
	}
	_, err = execIn(app, tenantA, enableClient, tenantA, "only-b", "0.5", tenantB)
	if code, con := pgErrDetail(err); code != "23503" || con != "embedding_client_created_by_fkey" {
		t.Errorf("tenant A enables as tenant B's principal: %v (constraint %q), want 23503 on embedding_client_created_by_fkey", err, con)
	}
	_, err = execIn(app, tenantA, enableClient, tenantA, "shared", "0.5", tenantA)
	if code, con := pgErrDetail(err); code != "23505" || con != "embedding_client_key" {
		t.Errorf("tenant A enables shared twice: %v (constraint %q), want 23505 on embedding_client_key", err, con)
	}

	// UPDATE of the key or a set-once column, and DELETE, are refused by
	// the grant, in A's own tenant too.
	for _, q := range []string{
		"UPDATE embedding_client SET tenant_id = $1 WHERE client_id = 'shared'",
		"UPDATE embedding_client SET client_id = 'only-b' WHERE tenant_id = $1",
		"UPDATE embedding_client SET created_by = $1 WHERE client_id = 'shared'",
		"UPDATE embedding_client SET id = $1 WHERE client_id = 'shared'",
		"DELETE FROM embedding_client WHERE tenant_id = $1",
	} {
		_, err := execIn(app, tenantA, q, tenantA)
		wantSQLState(t, "nava_app in tenant A: "+q, err, "42501")
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM embedding_client`); got != "3" {
		t.Errorf("embedding_client rows after the refused writes = %s, want 3", got)
	}
}

// RFC-017 Q2: the registry's only writer is nava_onboard (the operator
// route). It inserts and reads back; it cannot update or delete a row.
// nava_app reads the public columns only and writes nothing; every other
// runtime role is refused even a read. nava_onboard has nothing on the tenant
// table.
func TestTick810RegistryOperatorPath(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEmbedding(t, super, tenantA)
	onboard := asRole(t, "nava_onboard")
	app := asRole(t, "nava_app")

	var got string
	if err := inTenantTx(onboard, "", func(tx pgx.Tx) error {
		if err := platformtest.Append(context.Background(), tx, subjects.PlatformEmbeddingClientRegistry, "new-host", platformtest.Create); err != nil {
			return err
		}
		return tx.QueryRow(context.Background(), registerClient+" RETURNING state || ',' || kind", "new-host", embedding.KindIntegration).Scan(&got)
	}); err != nil || got != embedding.RegistryStateActive+","+embedding.KindIntegration {
		t.Errorf("nava_onboard registers a client = %q, %v; want active,integration", got, err)
	}
	for _, q := range []string{
		"UPDATE embedding_client_registry SET state = 'retired' WHERE client_id = 'shared'",
		"UPDATE embedding_client_registry SET client_id = 'renamed' WHERE client_id = 'shared'",
		"DELETE FROM embedding_client_registry WHERE client_id = 'shared'",
		"SELECT count(*) FROM embedding_client",
	} {
		_, err := execIn(onboard, tenantA, q)
		wantSQLState(t, "nava_onboard: "+q, err, "42501")
	}

	if n, err := execIn(app, tenantA, "SELECT client_id, display_name, kind, state FROM embedding_client_registry"); err != nil || n != 3 {
		t.Errorf("nava_app reads the registry's public columns = %d rows, %v; want 3", n, err)
	}
	for _, q := range []string{
		"SELECT created_by FROM embedding_client_registry",
		"SELECT * FROM embedding_client_registry",
		"INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('self', 'x', 'browser', 'x')",
		"UPDATE embedding_client_registry SET state = 'active' WHERE client_id = 'shared'",
		"DELETE FROM embedding_client_registry WHERE client_id = 'shared'",
	} {
		_, err := execIn(app, tenantA, q)
		wantSQLState(t, "nava_app: "+q, err, "42501")
	}
	// TICK-821 (PR #1100 grant verdict, option (a)): nava_groupsync reads the
	// registry's client_id, kind and state, and nothing else of it; it still
	// has nothing on embedding_client.
	groupsync := asRole(t, "nava_groupsync")
	if n, err := execIn(groupsync, tenantA, "SELECT client_id, kind, state FROM embedding_client_registry"); err != nil || n != 3 {
		t.Errorf("nava_groupsync reads the registry's client_id, kind, state = %d rows, %v; want 3", n, err)
	}
	for _, q := range []string{
		"SELECT display_name FROM embedding_client_registry",
		"SELECT created_by FROM embedding_client_registry",
		"SELECT * FROM embedding_client_registry",
		"INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('gs', 'x', 'integration', 'x')",
		"UPDATE embedding_client_registry SET state = 'retired' WHERE client_id = 'shared'",
		"DELETE FROM embedding_client_registry WHERE client_id = 'shared'",
		"SELECT 1 FROM embedding_client",
	} {
		_, err := execIn(groupsync, tenantA, q)
		wantSQLState(t, "nava_groupsync: "+q, err, "42501")
	}
	for _, role := range []string{"nava_worker", "nava_relay", "nava_purge", "nava_audit_reader", "nava_erasure"} {
		for _, table := range embeddingTables {
			_, err := execIn(asRole(t, role), tenantA, "SELECT 1 FROM "+table)
			wantSQLState(t, role+" reads "+table, err, "42501")
		}
	}
	if got := queryString(t, super, "SELECT string_agg(client_id || ':' || state, ' ' ORDER BY client_id) FROM embedding_client_registry"); got != "new-host:active only-b:active shared:active" {
		t.Errorf("registry after the refused writes = %s", got)
	}
}

// Acceptance: rate_limit_share 0 and 1.01 are refused by the CHECK, 0.01 and
// 1 pass; an unknown state, a NULL origin, a version below 1, and on the
// registry an unknown kind or state and empty names are refused.
func TestTick810Checks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEmbedding(t, super, tenantA)
	registerClientAudited(t, super, "c1", embedding.KindBrowser)
	registerClientAudited(t, super, "c2", embedding.KindBrowser)
	app := asRole(t, "nava_app")

	wantCheck := func(what string, err error, constraint string) {
		t.Helper()
		if code, con := pgErrDetail(err); code != "23514" || con != constraint {
			t.Errorf("%s: err = %v (constraint %q), want 23514 on %s", what, err, con, constraint)
		}
	}
	for _, share := range []string{"0", "1.01", "-0.5"} {
		_, err := execIn(app, tenantA, enableClient, tenantA, "only-b", share, tenantA)
		wantCheck("rate_limit_share "+share, err, "embedding_client_rate_limit_share_check")
	}
	for client, share := range map[string]string{"c1": "0.01", "c2": "1"} {
		if _, err := execIn(app, tenantA, enableClient, tenantA, client, share, tenantA); err != nil {
			t.Errorf("rate_limit_share %s: %v", share, err)
		}
	}
	if got := queryString(t, super, "SELECT string_agg(client_id || '=' || rate_limit_share, ' ' ORDER BY client_id) FROM embedding_client"); got != "c1=0.01 c2=1.00 shared=0.50" {
		t.Errorf("stored shares = %s, want c1=0.01 c2=1.00 shared=0.50", got)
	}
	_, err := execIn(app, tenantA, "UPDATE embedding_client SET rate_limit_share = 0 WHERE client_id = 'shared'")
	wantCheck("an update of rate_limit_share to 0", err, "embedding_client_rate_limit_share_check")
	_, err = execIn(app, tenantA, "UPDATE embedding_client SET state = 'paused' WHERE client_id = 'shared'")
	wantCheck("state paused", err, "embedding_client_state_check")
	_, err = execIn(app, tenantA, "UPDATE embedding_client SET allowed_origins = '{https://a.example.test,NULL}' WHERE client_id = 'shared'")
	wantCheck("a NULL origin", err, "embedding_client_allowed_origins_check")
	_, err = execIn(app, tenantA, "UPDATE embedding_client SET version = 0 WHERE client_id = 'shared'")
	wantCheck("version 0", err, "embedding_client_version_check")
	_, err = execIn(app, tenantA, "UPDATE embedding_client SET state = NULL WHERE client_id = 'shared'")
	wantSQLState(t, "state NULL", err, "23502")

	for _, c := range []struct{ what, sql, constraint string }{
		{"kind desktop", "INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('k', 'x', 'desktop', 'op')", "embedding_client_registry_kind_check"},
		{"state paused", "INSERT INTO embedding_client_registry (client_id, display_name, kind, state, created_by) VALUES ('s', 'x', 'browser', 'paused', 'op')", "embedding_client_registry_state_check"},
		{"an empty client_id", "INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('', 'x', 'browser', 'op')", "embedding_client_registry_client_id_check"},
		{"an empty display_name", "INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('d', '', 'browser', 'op')", "embedding_client_registry_display_name_check"},
		{"an empty created_by", "INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('c', 'x', 'browser', '')", "embedding_client_registry_created_by_check"},
	} {
		_, err := execIn(asRole(t, "nava_onboard"), "", c.sql)
		wantCheck("registry "+c.what, err, c.constraint)
	}
}

// The Go constants (contract C1) are exactly the values the CHECKs allow, so
// P8-06 and later tasks cannot drift from the schema.
func TestTick810ConstantsMatchChecks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	for con, want := range map[string][]string{
		"embedding_client_state_check":          embedding.States(),
		"embedding_client_registry_kind_check":  embedding.Kinds(),
		"embedding_client_registry_state_check": embedding.RegistryStates(),
	} {
		def := queryString(t, super, "SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = $1", con)
		var got []string
		for _, part := range strings.Split(def, "'")[1:] {
			if !strings.HasPrefix(part, "::") && !strings.HasPrefix(part, ")") && !strings.HasPrefix(part, ",") {
				got = append(got, part)
			}
		}
		slices.Sort(got)
		w := slices.Sorted(slices.Values(want))
		if !slices.Equal(got, w) {
			t.Errorf("%s allows %v (%s), want the constants %v", con, got, def, w)
		}
	}
}

// Acceptance: the client gate's hot lookup uses embedding_client_key. The
// query planned is clientgate.LookupQuery, the one PGStore.Lookup runs, with
// its registry join and its own tenant predicate (TICK-1261, TICK-1276), not
// a copy. Planned as nava_app in tenant A with sequential scans priced out: a
// "Seq Scan" left means no index serves (tenant_id, client_id).
func TestTick810ClientGateLookupUsesTheKey(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEmbedding(t, super, tenantA, tenantB)
	app := asRole(t, "nava_app")

	var plan strings.Builder
	err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		ctx := context.Background()
		if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "EXPLAIN (COSTS OFF) "+clientgate.LookupQuery, "shared", tenantA)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return err
			}
			plan.WriteString(line + "\n")
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	t.Logf("client gate lookup:\n%s", plan.String())
	p := plan.String()
	// One probe of the key on both columns, the tenant from the query's own
	// predicate, and one probe of the registry's primary key for the join.
	keyCond := "Index Cond: ((tenant_id = '" + tenantA + "'::uuid) AND (client_id = 'shared'::text))"
	if strings.Contains(p, "Seq Scan") || !strings.Contains(p, "Index Scan using embedding_client_key on embedding_client c") ||
		!strings.Contains(p, keyCond) ||
		!strings.Contains(p, "Index Scan using embedding_client_registry_pkey on embedding_client_registry r") {
		t.Errorf("the gate lookup is not one probe of embedding_client_key on (tenant_id, client_id) plus the registry key:\n%s", p)
	}
}

// The index set is the two primary keys and nothing else (fewest indexes:
// the gate's lookup, the PUT's upsert and the foreign key all use them).
func TestTick810IndexSet(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	got := queryString(t, super, `SELECT string_agg(pg_get_indexdef(indexrelid), E'\n' ORDER BY indexrelid::regclass::text)
		FROM pg_index WHERE indrelid IN ('embedding_client'::regclass, 'embedding_client_registry'::regclass)`)
	want := "CREATE UNIQUE INDEX embedding_client_key ON public.embedding_client USING btree (tenant_id, client_id)\n" +
		"CREATE UNIQUE INDEX embedding_client_registry_pkey ON public.embedding_client_registry USING btree (client_id)"
	if got != want {
		t.Errorf("index set:\n%s\nwant:\n%s", got, want)
	}
}

// The audit CHECK accepts embedding_client entries, still refuses an unknown
// subject type, and ends validated.
func TestTick810SubjectType(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	const entry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1, gen_random_uuid(), 'config', 'update', $2, gen_random_uuid(), 'system', 'system', sha256('{}'::bytea))`
	if _, err := super.Exec(context.Background(), entry, tenantA, "embedding_client"); err != nil {
		t.Errorf("audit entry with subject_type embedding_client: %v", err)
	}
	_, err := super.Exec(context.Background(), entry, tenantA, "embedding_clients")
	if code, con := pgErrDetail(err); code != "23514" || con != "audit_log_subject_type_check" {
		t.Errorf("audit entry with subject_type embedding_clients: %v (constraint %q), want 23514 on audit_log_subject_type_check", err, con)
	}
	if got := queryString(t, super, `SELECT convalidated::text FROM pg_constraint
		WHERE conrelid = 'audit_log'::regclass AND conname = 'audit_log_subject_type_check'`); got != "true" {
		t.Errorf("audit_log_subject_type_check validated = %s, want true", got)
	}
}

// Acceptance: up applies on a database that already holds tenants and audit
// entries (the migrator's full run, catalogue gate included), and the three
// Down sections, newest first, remove both tables and restore the subject
// CHECK; Up again recreates them.
func TestTick810UpDown(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, embeddingSubjectMigration)); err != nil {
		t.Fatalf("migrate before %s: %v", embeddingSubjectMigration, err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	migrateAll(t, m)
	seedEmbedding(t, super, tenantA)

	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	run := func(name, body string) {
		t.Helper()
		p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fstest.MapFS{name: {Data: []byte(body)}},
			goose.WithDisableVersioning(true), goose.WithDisableGlobalRegistry(true))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Up(context.Background()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	files := []string{embeddingSubjectMigration, embeddingSubjectValidateMigration, embeddingTablesMigration}
	sections := map[string][2]string{}
	for _, f := range files {
		b, err := fs.ReadFile(db.Migrations(), f)
		if err != nil {
			t.Fatal(err)
		}
		up, down, ok := strings.Cut(string(b), "-- +goose Down")
		if !ok {
			t.Fatalf("%s: no Down section", f)
		}
		sections[f] = [2]string{up, "-- +goose Up\n" + down}
	}
	exec(t, super, "DELETE FROM audit_log WHERE subject_type = 'embedding_client'")
	for _, f := range slices.Backward(files) {
		run(f, sections[f][1])
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_class WHERE relname IN ('embedding_client', 'embedding_client_registry')`); got != "0" {
		t.Errorf("tables after Down = %s, want 0", got)
	}
	if def := queryString(t, super, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'audit_log_subject_type_check'`); strings.Contains(def, "embedding_client") {
		t.Errorf("subject CHECK after Down still names embedding_client: %s", def)
	}
	for _, f := range files {
		run(f, sections[f][0])
	}
	if got := queryString(t, super, `SELECT string_agg(relname, ',' ORDER BY relname) FROM pg_class WHERE relname IN ('embedding_client', 'embedding_client_registry')`); got != "embedding_client,embedding_client_registry" {
		t.Errorf("tables after Up again = %s", got)
	}
}

// embeddingGlobalTables is g without the registry when fsys stops before
// embeddingTablesMigration, and without the platform audit sink when it stops
// before platformAuditMigration (TICK-1266): the catalogue gate refuses a
// listed table that does not exist. migrateFS calls it.
func embeddingGlobalTables(fsys fs.FS, g *catalog.GlobalTables) *catalog.GlobalTables {
	if _, err := fs.Stat(fsys, platformAuditMigration); err == nil {
		return g
	}
	out := &catalog.GlobalTables{Tables: maps.Clone(g.Tables)}
	delete(out.Tables, "platform_audit_log")
	if _, err := fs.Stat(fsys, embeddingTablesMigration); err != nil {
		delete(out.Tables, "embedding_client_registry")
	}
	return out
}

// tenantPlatformTables are the tables T-A3-4 moves from exempt: to platform:.
func tenantPlatformTables() []string {
	return []string{"tenants", "tenant_identity_binding", "tenant_email_domain", "tenant_admin_group", "tenant_auditor_group"}
}

// beforeEmbeddingClients is m and a without the platform audit sink's grants
// and the platform: section when fsys stops before platformAuditMigration,
// and without both embedding tables when it stops before
// embeddingTablesMigration, so a run over fsys applies only grants on tables
// it created. beforeACLTables calls it.
func beforeEmbeddingClients(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, platformAuditMigration); err == nil {
		if _, err := fs.Stat(fsys, tenantChecksMigration); err == nil {
			return m, a
		}
		// Stopped between the sink and the tenant triggers: the five tenant
		// tables are on platform: in the real manifest but have no trigger
		// yet, so they count as exempt here (TICK-1270).
		am := *a
		am.Platform = maps.Clone(a.Platform)
		am.Exempt = maps.Clone(a.Exempt)
		for _, tbl := range tenantPlatformTables() {
			delete(am.Platform, tbl)
			am.Exempt[tbl] = audited.Exemption{Reason: "tenant triggers not applied yet"}
		}
		return m, &am
	}
	drop := []string{"platform_audit_log"}
	_, err := fs.Stat(fsys, embeddingTablesMigration)
	if err != nil {
		drop = append(drop, embeddingTables...)
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		tables := maps.Clone(r.Tables)
		for _, tbl := range drop {
			delete(tables, tbl)
		}
		r.Tables = tables
		gm.Roles[name] = r
	}
	am := *a
	am.Platform = nil
	am.Exempt = maps.Clone(a.Exempt)
	for _, tbl := range tenantPlatformTables() {
		am.Exempt[tbl] = audited.Exemption{Reason: "no platform section before the sink"}
	}
	am.Audited = maps.Clone(a.Audited)
	for _, tbl := range drop {
		delete(am.Audited, tbl)
	}
	return &gm, &am
}
