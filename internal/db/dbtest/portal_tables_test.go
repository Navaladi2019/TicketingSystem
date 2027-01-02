//go:build integration

package dbtest

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/purge"
)

// TICK-1534 (P17-08; ADR-017 D3, D4, D7; E2-1, E2-2): the portal tables, the
// nava_portal role and the clean-up of three of the tables.

const (
	portalTablesMigration = "20261224100000_portal_tables.sql"
	// portalTablesBefore is the version just before it, so DownTo rolls back
	// the pair (the change and its validate step).
	portalTablesBefore = 20261222020000
	// portalTablesValidated is the pair's last version.
	portalTablesValidated = 20261224100100
)

// portalTables are the tables portalTablesMigration creates, sorted.
func portalTables() []string {
	return []string{
		"external_bot_proof", "external_challenge", "external_code_day", "external_consent", "external_customer",
		"external_customer_domain", "external_identity", "external_invitation", "external_session", "portal_address",
	}
}

const connectionMigration = "20261225100000_external_connection.sql"

// connectionTables are the tables connectionMigration creates (TICK-1639).
func connectionTables() []string { return []string{"external_connection", "external_login_state"} }

// beforeConnections returns the manifests as they were before TICK-1639 when
// fsys lacks its migration.
func beforeConnections(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, connectionMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		for _, tbl := range connectionTables() {
			delete(r.Tables, tbl)
		}
		if name == "nava_onboard" {
			delete(r.Tables, "external_identity")
		}
		gm.Roles[name] = r
	}
	am := *a
	am.Audited, am.Exempt = maps.Clone(a.Audited), maps.Clone(a.Exempt)
	for _, tbl := range connectionTables() {
		delete(am.Audited, tbl)
		delete(am.Exempt, tbl)
	}
	return &gm, &am
}

// beforePortalTables returns the manifests as they were before TICK-1534 when
// fsys lacks its migration: no grant on its tables, nava_portal holds no table
// grant, nava_app does not write principals, and no table entry in the audited
// manifest. The role stays, because db-roles creates it before any migration.
func beforePortalTables(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, portalTablesMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		for _, tbl := range portalTables() {
			delete(r.Tables, tbl)
		}
		switch name {
		case "nava_portal":
			r.Tables = nil
		case "nava_app":
			privs := maps.Clone(r.Tables["principals"])
			delete(privs, "UPDATE")
			r.Tables["principals"] = privs
		}
		gm.Roles[name] = r
	}
	am := *a
	am.Audited, am.Exempt, am.Platform = maps.Clone(a.Audited), maps.Clone(a.Exempt), maps.Clone(a.Platform)
	for _, tbl := range portalTables() {
		delete(am.Audited, tbl)
		delete(am.Exempt, tbl)
		delete(am.Platform, tbl)
	}
	return &gm, &am
}

// portalRow is one row of a portal table for a tenant: identity, customer,
// invitation and challenge ids are the tenant's id.
type portalRow struct{ table, sql string }

// portalRows are one live row per portal table for tenant $1, parents first.
// Every statement takes only $1.
func portalRows() []portalRow {
	return []portalRow{
		{"portal_address", "INSERT INTO portal_address (host, tenant_id) VALUES ('live-' || $1::text || '.portal.test', $1::uuid)"},
		{"external_customer", "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1, $1, 'Acme')"},
		{"external_customer_domain", "INSERT INTO external_customer_domain (tenant_id, domain, customer_id) VALUES ($1, 'acme.test', $1)"},
		{"external_connection", `INSERT INTO external_connection (tenant_id, id, customer_id, label, issuer, client_id, client_secret_ref)
			VALUES ($1, $1, $1, 'Acme staff', 'https://idp.acme.test', 'nava', 'acme-secret')`},
		{"external_login_state", `INSERT INTO external_login_state (tenant_id, state_hash, connection_id, browser_hash, nonce, code_verifier, expires_at)
			VALUES ($1, sha256('state'), $1, sha256('browser'), 'nonce', 'verifier', now() + interval '10 minutes')`},
		{"external_identity", `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, customer_id, email_domain, state)
			VALUES ($1::uuid, $1::uuid, md5('outside-' || $1::text)::uuid, 'email', 'pat@acme.test', $1::uuid, 'acme.test', 'active')`},
		{"external_invitation", "INSERT INTO external_invitation (tenant_id, id, email, expires_at) VALUES ($1, $1, 'new@acme.test', now() + interval '7 days')"},
		{"external_challenge", `INSERT INTO external_challenge (tenant_id, id, address_key, code_hmac, browser_hash, over_limit, expires_at)
			VALUES ($1, $1, 'pat@acme.test', sha256('code'), sha256('browser'), false, now() + interval '10 minutes')`},
		{"external_code_day", "INSERT INTO external_code_day (tenant_id, day, new_codes, all_codes) VALUES ($1, '2026-12-24', 1, 2)"},
		{"external_bot_proof", "INSERT INTO external_bot_proof (tenant_id, proof_hash, expires_at) VALUES ($1, sha256('proof'), now() + interval '5 minutes')"},
		{"external_session", `INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at)
			VALUES ($1, sha256('token'), $1, now() + interval '7 days', now())`},
		{"external_consent", "INSERT INTO external_consent (tenant_id, identity_id, version) VALUES ($1, $1, '1')"},
	}
}

// seedPortal writes, as the superuser and past the commit checks, one row of
// every portal table and one external principal for each tenant.
func seedPortal(t *testing.T, super *pgx.Conn, tenants ...string) {
	t.Helper()
	exec(t, super, "SET session_replication_role = replica")
	defer exec(t, super, "RESET session_replication_role")
	for _, tenant := range tenants {
		exec(t, super, `INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at)
			VALUES ($1::uuid, md5('outside-' || $1::text)::uuid, 'external', 'pat@acme.test', true, now())`, tenant)
		for _, r := range portalRows() {
			exec(t, super, r.sql, tenant)
		}
	}
}

func outsideOf(t *testing.T, super *pgx.Conn, tenant string) string {
	t.Helper()
	return queryString(t, super, "SELECT md5('outside-' || $1::text)::uuid::text", tenant)
}

// portalFixture is a migrated cluster with staff and one row per portal table
// in tenants A and B.
func portalFixture(t *testing.T) *pgx.Conn {
	t.Helper()
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedIdentity(t, super, tenantA, tenantB)
	seedPortal(t, super, tenantA, tenantB)
	return super
}

// asRoleIn runs sql as role in tenant's transaction on the superuser's
// connection and rolls it back. It reaches roles that cannot log in to the
// platform database too.
func asRoleIn(t *testing.T, super *pgx.Conn, role, tenant, sql string, args ...any) (n int64, err error) {
	t.Helper()
	err = rolledBack(t, super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT set_config('app.tenant_id', $1, true)", tenant); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "SET LOCAL ROLE "+ident(role)); err != nil {
			t.Fatal(err)
		}
		tag, err := tx.Exec(t.Context(), sql, args...)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// The whole privilege list on the portal tables, and every other table
// nava_portal can touch. A new grant fails here until it is reviewed.
func TestTICK1534GrantsAreExactlyThese(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	got := queryString(t, super, `
		SELECT string_agg(line, E'\n' ORDER BY line COLLATE "C") FROM (
		  SELECT r.rolname || ' ' || c.relname || ' ' || p.priv || ' ' ||
		         string_agg(a.attname, ',' ORDER BY a.attname COLLATE "C") AS line
		  FROM pg_class c
		  JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		  CROSS JOIN pg_roles r
		  CROSS JOIN (VALUES ('SELECT'), ('INSERT'), ('UPDATE')) p(priv)
		  WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')
		    AND r.rolname LIKE 'nava\_%' AND r.rolname NOT IN ('nava_migrator', 'nava_test_intruder')
		    AND (c.relname = ANY ($1) OR r.rolname = 'nava_portal')
		    AND has_column_privilege(r.oid, c.oid, a.attnum, p.priv)
		  GROUP BY r.rolname, c.relname, p.priv
		  UNION ALL
		  SELECT r.rolname || ' ' || c.relname || ' ' || p.priv
		  FROM pg_class c CROSS JOIN pg_roles r CROSS JOIN (VALUES ('DELETE'), ('TRUNCATE'), ('REFERENCES'), ('TRIGGER')) p(priv)
		  WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')
		    AND r.rolname LIKE 'nava\_%' AND r.rolname NOT IN ('nava_migrator', 'nava_test_intruder')
		    AND (c.relname = ANY ($1) OR r.rolname = 'nava_portal')
		    AND has_table_privilege(r.oid, c.oid, p.priv)
		) x`, append(portalTables(), connectionTables()...))
	want := []string{
		// nava_app
		"nava_app external_connection SELECT admits_new_people,customer_id,enabled,id,label,listed,sso_only,tenant_id",
		"nava_app external_consent SELECT accepted_at,identity_id,tenant_id,version",
		"nava_app external_customer INSERT enabled,id,name,tenant_id,version",
		"nava_app external_customer SELECT enabled,id,name,tenant_id,version",
		"nava_app external_customer UPDATE enabled,name,version",
		"nava_app external_customer_domain DELETE",
		"nava_app external_customer_domain INSERT customer_id,domain,tenant_id",
		"nava_app external_customer_domain SELECT customer_id,domain,tenant_id",
		"nava_app external_identity SELECT connection_id,created_at,customer_id,email_domain,id,method,principal_id,principal_kind,state,subject,tenant_id",
		"nava_app external_identity UPDATE customer_id,state,subject",
		"nava_app external_invitation INSERT created_at,customer_id,email,expires_at,id,tenant_id,used_at,withdrawn_at",
		"nava_app external_invitation SELECT created_at,customer_id,email,expires_at,id,tenant_id,used_at,withdrawn_at",
		"nava_app external_invitation UPDATE used_at,withdrawn_at",
		"nava_app external_session DELETE",
		"nava_app external_session SELECT created_at,expires_at,identity_id,idle_at,tenant_id,token_hash",
		"nava_app external_session UPDATE idle_at",
		"nava_app portal_address SELECT host,retired_at,tenant_id",
		// nava_erasure: grants only, its job is Epic 30.
		"nava_erasure external_consent DELETE",
		"nava_erasure external_consent SELECT identity_id,tenant_id",
		"nava_erasure external_identity DELETE",
		"nava_erasure external_identity SELECT id,principal_id,tenant_id",
		"nava_erasure external_invitation DELETE",
		"nava_erasure external_invitation SELECT email,id,tenant_id",
		"nava_erasure external_session DELETE",
		"nava_erasure external_session SELECT identity_id,tenant_id",
		// nava_onboard
		"nava_onboard external_connection INSERT admits_new_people,client_id,client_secret_ref,created_at,customer_id,enabled,id,issuer,label,listed,sso_only,tenant_id,version",
		"nava_onboard external_connection SELECT admits_new_people,client_id,client_secret_ref,created_at,customer_id,enabled,id,issuer,label,listed,sso_only,tenant_id,version",
		"nava_onboard external_connection UPDATE admits_new_people,client_id,client_secret_ref,enabled,issuer,label,listed,sso_only,version",
		"nava_onboard external_identity SELECT connection_id,tenant_id",
		"nava_onboard portal_address INSERT host,tenant_id",
		"nava_onboard portal_address SELECT host,retired_at,tenant_id",
		"nava_onboard portal_address UPDATE retired_at",
		// nava_portal, on every table
		"nava_portal external_access_settings SELECT doc,tenant_id,version",
		"nava_portal external_bot_proof INSERT expires_at,proof_hash,tenant_id",
		"nava_portal external_challenge INSERT address_key,browser_hash,code_hmac,expires_at,id,over_limit,tenant_id",
		"nava_portal external_challenge SELECT address_key,attempts,browser_hash,code_hmac,created_at,expires_at,id,over_limit,tenant_id,used_at",
		"nava_portal external_challenge UPDATE attempts,used_at",
		"nava_portal external_code_day INSERT all_codes,day,new_codes,tenant_id",
		"nava_portal external_code_day SELECT all_codes,day,new_codes,tenant_id",
		"nava_portal external_code_day UPDATE all_codes,new_codes",
		"nava_portal external_connection SELECT admits_new_people,client_id,client_secret_ref,created_at,customer_id,enabled,id,issuer,label,listed,sso_only,tenant_id,version",
		"nava_portal external_consent INSERT accepted_at,identity_id,tenant_id,version",
		"nava_portal external_consent SELECT accepted_at,identity_id,tenant_id,version",
		"nava_portal external_customer SELECT enabled,id,name,tenant_id,version",
		"nava_portal external_customer_domain SELECT customer_id,domain,tenant_id",
		"nava_portal external_identity INSERT connection_id,created_at,customer_id,email_domain,id,method,principal_id,principal_kind,state,subject,tenant_id",
		"nava_portal external_identity SELECT connection_id,created_at,customer_id,email_domain,id,method,principal_id,principal_kind,state,subject,tenant_id",
		"nava_portal external_identity UPDATE email_domain",
		"nava_portal external_invitation SELECT created_at,customer_id,email,expires_at,id,tenant_id,used_at,withdrawn_at",
		"nava_portal external_invitation UPDATE used_at",
		"nava_portal external_login_state INSERT browser_hash,code_verifier,connection_id,consent_version,expires_at,nonce,state_hash,tenant_id,used_at",
		"nava_portal external_login_state SELECT browser_hash,code_verifier,connection_id,consent_version,created_at,expires_at,nonce,state_hash,tenant_id,used_at",
		"nava_portal external_login_state UPDATE used_at",
		"nava_portal external_session DELETE",
		"nava_portal external_session INSERT expires_at,identity_id,idle_at,tenant_id,token_hash",
		"nava_portal external_session SELECT tenant_id,token_hash",
		"nava_portal portal_address SELECT host,tenant_id",
		"nava_portal principals INSERT display_name,email,enabled,id,kind,synced_at,tenant_id",
		"nava_portal principals SELECT deleted_at,display_name,email,enabled,id,kind,tenant_id",
		"nava_portal principals UPDATE email",
		"nava_portal tenants SELECT display_name,id,state",
		// nava_worker
		"nava_worker external_identity SELECT method,principal_id,tenant_id",
		// nava_purge
		"nava_purge external_bot_proof DELETE",
		"nava_purge external_bot_proof SELECT expires_at,proof_hash,tenant_id",
		"nava_purge external_challenge DELETE",
		"nava_purge external_challenge SELECT created_at,id,tenant_id",
		"nava_purge external_login_state DELETE",
		"nava_purge external_login_state SELECT expires_at,state_hash,tenant_id",
		"nava_purge external_session DELETE",
		"nava_purge external_session SELECT expires_at,tenant_id,token_hash",
	}
	slices.Sort(want)
	if w := strings.Join(want, "\n"); got != w {
		gotLines := strings.Split(got, "\n")
		for _, l := range gotLines {
			if !slices.Contains(want, l) {
				t.Errorf("not expected: %s", l)
			}
		}
		for _, l := range want {
			if !slices.Contains(gotLines, l) {
				t.Errorf("missing:      %s", l)
			}
		}
	}
}

// Pinned columns (E2-2): what nava_app and nava_worker may write on the
// tables exempt from the audit commit check. Those writes rest on nava-core's
// own audit entries, so a new column here is a review question.
func TestTICK1534PinnedWritesOnExemptTables(t *testing.T) {
	migratedPlatform(t)
	exempt := []string{}
	for _, tbl := range append(portalTables(), connectionTables()...) {
		if _, ok := auditedManifest(t).Exempt[tbl]; ok {
			exempt = append(exempt, tbl)
		}
	}
	if want := "external_bot_proof,external_challenge,external_code_day,external_consent,external_identity,external_invitation,external_session,external_login_state"; strings.Join(exempt, ",") != want {
		t.Fatalf("exempt portal tables = %v, want %s", exempt, want)
	}
	exempt = append(exempt, "principals")
	got := queryString(t, superNava(t), `
		SELECT coalesce(string_agg(line, ' ' ORDER BY line COLLATE "C"), '') FROM (
		  SELECT r || ':' || t || ':' || p || ':' || string_agg(a.attname, ',' ORDER BY a.attname COLLATE "C") AS line
		  FROM unnest($1::text[]) t CROSS JOIN unnest(ARRAY['nava_app', 'nava_worker']) r CROSS JOIN unnest(ARRAY['INSERT', 'UPDATE']) p
		  JOIN pg_attribute a ON a.attrelid = t::regclass AND a.attnum > 0 AND NOT a.attisdropped
		  WHERE has_column_privilege(r, a.attrelid, a.attnum, p) GROUP BY r, t, p
		  UNION ALL
		  SELECT r || ':' || t || ':DELETE' FROM unnest($1::text[]) t CROSS JOIN unnest(ARRAY['nava_app', 'nava_worker']) r
		  WHERE has_table_privilege(r, t, 'DELETE')) x`, exempt)
	want := "nava_app:external_identity:UPDATE:customer_id,state,subject" +
		" nava_app:external_invitation:INSERT:created_at,customer_id,email,expires_at,id,tenant_id,used_at,withdrawn_at" +
		" nava_app:external_invitation:UPDATE:used_at,withdrawn_at" +
		" nava_app:external_session:DELETE nava_app:external_session:UPDATE:idle_at" +
		" nava_app:principals:INSERT:display_name,enabled,id,kind,synced_at,tenant_id" +
		" nava_app:principals:UPDATE:deleted_at,display_name,email,enabled"
	if got != want {
		t.Errorf("writes on exempt tables:\n got %s\nwant %s", got, want)
	}
}

// CI-X2, database part: an identity can point only at an outside user, of its
// own tenant. As the superuser, so only the constraints decide.
func TestTICK1534IdentityNeverPointsAtStaff(t *testing.T) {
	super := portalFixture(t)
	const ins = `INSERT INTO external_identity (tenant_id, id, principal_id, principal_kind, method, subject, state)
		VALUES ($1, gen_random_uuid(), $2, $3, 'email', 'other@acme.test', 'active')`
	for _, c := range []struct{ what, principal, kind, code, con string }{
		{"staff principal", tenantA, "external", "23503", "external_identity_principal_fkey"},
		{"staff principal named as staff", tenantA, "user", "23514", "external_identity_principal_kind_check"},
		{"tenant B's outside user", outsideOf(t, super, tenantB), "external", "23503", "external_identity_principal_fkey"},
	} {
		err := inRollback(super, ins, tenantA, c.principal, c.kind)
		if code, con := pgErrDetail(err); code != c.code || con != c.con {
			t.Errorf("%s: %v (constraint %q), want %s on %s", c.what, err, con, c.code, c.con)
		}
	}
	if err := inRollback(super, ins, tenantA, outsideOf(t, super, tenantA), "external"); err != nil {
		t.Errorf("control: A's own outside user: %v", err)
	}
	// The principal cannot become staff under the identity either.
	err := inRollback(super, "UPDATE principals SET kind = 'user', keycloak_user_id = 'kc-x' WHERE id = $1", outsideOf(t, super, tenantA))
	wantSQLState(t, "an outside user with an identity becomes staff", err, "23503")
}

// No groups and no org units: whichever role can write either membership
// table, an outside user cannot be added, by INSERT or by UPDATE, and staff
// still can.
func TestTICK1534OutsideUsersJoinNoGroup(t *testing.T) {
	super := portalFixture(t)
	outside := outsideOf(t, super, tenantA)
	for table, unit := range map[string]string{"group_members": "group_id", "org_unit_members": "org_unit_id"} {
		t.Run(table, func(t *testing.T) {
			// Qualified: a role without USAGE on public must be refused, not lost.
			ins := "INSERT INTO public." + table + " (tenant_id, " + unit + ", principal_id) VALUES ($1, $1, $2)"
			writers := 0
			for _, role := range manifest(t).RoleNames() {
				if role != "nava_migrator" && queryBool(t, super, "SELECT has_any_column_privilege($1, $2, 'INSERT')", role, table) {
					writers++
				}
				_, err := asRoleIn(t, super, role, tenantA, ins, tenantA, outside)
				wantSQLState(t, role+" adds an outside user", err, "42501")
				n, err := asRoleIn(t, super, role, tenantA, "UPDATE public."+table+" SET principal_id = $1", outside)
				if role == "nava_migrator" { // the owner's UPDATE has no policy: it reaches no row
					if err != nil || n != 0 {
						t.Errorf("%s turns a membership into an outside user's: %d rows, %v; want 0, nil", role, n, err)
					}
					continue
				}
				wantSQLState(t, role+" turns a membership into an outside user's", err, "42501")
			}
			if writers != 1 {
				t.Errorf("%d roles may insert a membership, want nava_groupsync alone", writers)
			}
			// Control: the seeded member of staff, taken out, goes back in.
			sync := asRole(t, "nava_groupsync")
			if n, err := execIn(sync, tenantA, "DELETE FROM "+table+" WHERE tenant_id = $1", tenantA); err != nil || n != 1 {
				t.Fatalf("remove A's member: %d rows, %v", n, err)
			}
			if n, err := execIn(sync, tenantA, ins, tenantA, tenantA); err != nil || n != 1 {
				t.Errorf("nava_groupsync adds staff: %d rows, %v; want 1, nil", n, err)
			}
		})
	}
}

// CI-X10: what nava_portal cannot reach, even in its own tenant.
func TestTICK1534PortalReach(t *testing.T) {
	super := portalFixture(t)
	portal := asRole(t, "nava_portal")
	for _, q := range []string{
		"SELECT id FROM records",
		"SELECT id FROM comments",
		"SELECT id FROM audit_log",
		"SELECT id FROM platform_audit_log",
		"SELECT group_id FROM group_members",
		"SELECT id FROM groups",
		"SELECT * FROM principals",
		"SELECT federated_links FROM principals",
		"SELECT keycloak_user_id FROM principals",
		"SELECT * FROM tenants",
		"SELECT time_zone FROM tenants",
		"SELECT retired_at FROM portal_address",
		"SELECT identity_id FROM external_session",
		"SELECT expires_at FROM external_session",
		"SELECT proof_hash FROM external_bot_proof",
		"SELECT * FROM external_session",
		"UPDATE principals SET enabled = true",
		"UPDATE external_identity SET state = 'active'",
		"UPDATE external_challenge SET created_at = now()",
		"UPDATE external_challenge SET expires_at = now() + interval '1 day'",
		"UPDATE external_invitation SET expires_at = now() + interval '1 day'",
		"UPDATE external_invitation SET withdrawn_at = NULL",
		"UPDATE external_session SET expires_at = now() + interval '1 year'",
		"DELETE FROM external_challenge",
		"DELETE FROM external_identity",
		"DELETE FROM principals",
		"INSERT INTO external_customer_domain (tenant_id, domain, customer_id) VALUES ('" + tenantA + "', 'evil.test', '" + tenantA + "')",
		"INSERT INTO external_invitation (tenant_id, id, email, expires_at) VALUES ('" + tenantA + "', gen_random_uuid(), 'x@evil.test', now())",
	} {
		_, err := execIn(portal, tenantA, q)
		wantSQLState(t, "nava_portal: "+q, err, "42501")
	}
	// Staff rows exist and it sees none of them; it sees its outside user.
	var got string
	if err := inTenantTx(portal, tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT string_agg(id::text || ':' || kind, ',') FROM principals").Scan(&got)
	}); err != nil || got != outsideOf(t, super, tenantA)+":external" {
		t.Errorf("nava_portal reads principals %s, %v; want A's outside user only", got, err)
	}
	const ins = "INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES ($1, gen_random_uuid(), $2, 'n@x.test', true, now())"
	for _, kind := range []string{"user", "integration"} {
		_, err := execIn(portal, tenantA, ins, tenantA, kind)
		wantSQLState(t, "nava_portal inserts a principal of kind "+kind, err, "42501")
	}
	_, err := execIn(portal, tenantA, ins, tenantB, "external")
	wantSQLState(t, "nava_portal inserts tenant B's outside user", err, "42501")
	if n, err := execIn(portal, tenantA, ins, tenantA, "external"); err != nil || n != 1 {
		t.Errorf("nava_portal inserts an outside user: %d rows, %v; want 1, nil", n, err)
	}
}

// nava_app changes an outside user's name, address and enabled flag, and no
// row of staff, whatever the statement names.
func TestTICK1534AppUpdatesOutsideUsersOnly(t *testing.T) {
	super := portalFixture(t)
	app := asRole(t, "nava_app")
	before := queryString(t, super, "SELECT string_agg(p::text, E'\\n' ORDER BY id) FROM principals p WHERE kind <> 'external'")
	if n, err := execIn(app, tenantA, "UPDATE principals SET enabled = false, email = 'q@acme.test', display_name = 'Q'"); err != nil || n != 1 {
		t.Errorf("nava_app updates every principal it can: %d rows, %v; want A's one outside user", n, err)
	}
	if got := queryString(t, super, "SELECT string_agg(p::text, E'\\n' ORDER BY id) FROM principals p WHERE kind <> 'external'"); got != before {
		t.Errorf("staff changed:\n before %s\n after  %s", before, got)
	}
	if got := queryString(t, super, "SELECT string_agg(tenant_id::text, ',') FROM principals WHERE kind = 'external' AND enabled"); got != tenantB {
		t.Errorf("enabled outside users are in %s, want tenant B's only", got)
	}
	_, err := execIn(app, tenantA, "UPDATE principals SET kind = 'user'")
	wantSQLState(t, "nava_app changes a kind", err, "42501")
	// TICK-1684 gave nava_app deleted_at for the accounts of apps; the right
	// covers the table, so it reaches the outside user too, and still no staff.
	if n, err := execIn(app, tenantA, "UPDATE principals SET deleted_at = now()"); err != nil || n != 1 {
		t.Errorf("nava_app marks every principal it can deleted: %d rows, %v; want A's one outside user", n, err)
	}
	if got := queryString(t, super, "SELECT string_agg(p::text, E'\\n' ORDER BY id) FROM principals p WHERE kind <> 'external'"); got != before {
		t.Errorf("staff changed by deleted_at:\n before %s\n after  %s", before, got)
	}
}

// Two tenants, every portal table, every role that may touch it: tenant A's
// transaction reaches none of tenant B's rows and cannot write one, and with
// no tenant set nothing is reached. The purge and portal_address_lookup are
// the two exceptions, tested below.
func TestTICK1534TwoTenants(t *testing.T) {
	super := portalFixture(t)
	probes := 0
	for _, role := range []string{"nava_app", "nava_portal", "nava_onboard", "nava_erasure"} {
		for _, r := range portalRows() {
			lookup := role == "nava_portal" && r.table == "portal_address"
			if queryBool(t, super, "SELECT has_column_privilege($1, $2, 'tenant_id', 'SELECT')", role, r.table) && !lookup {
				probes++
				q := "SELECT tenant_id FROM " + r.table
				if n, err := asRoleIn(t, super, role, tenantA, q); err != nil || n != 1 {
					t.Errorf("%s reads %s in A: %d rows, %v; want its own 1", role, r.table, n, err)
				}
				if n, err := asRoleIn(t, super, role, tenantA, q+" WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
					t.Errorf("%s reads B's %s in A: %d rows, %v; want 0", role, r.table, n, err)
				}
				if n, err := asRoleIn(t, super, role, "", q); err != nil || n != 0 {
					t.Errorf("%s reads %s with no tenant: %d rows, %v; want 0", role, r.table, n, err)
				}
			}
			if queryBool(t, super, "SELECT has_table_privilege($1, $2, 'DELETE')", role, r.table) {
				probes++
				if n, err := asRoleIn(t, super, role, tenantA, "DELETE FROM "+r.table+" WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
					t.Errorf("%s deletes B's %s: %d rows, %v; want 0", role, r.table, n, err)
				}
			}
			col := queryString(t, super, `SELECT coalesce(min(attname::text), '') FROM pg_attribute WHERE attrelid = $2::regclass AND attnum > 0
				AND NOT attisdropped AND has_column_privilege($1, attrelid, attnum, 'UPDATE') AND has_column_privilege($1, attrelid, attnum, 'SELECT')`, role, r.table)
			if col != "" {
				probes++
				if n, err := asRoleIn(t, super, role, tenantA, fmt.Sprintf("UPDATE %s SET %s = %s WHERE tenant_id = $1", r.table, col, col), tenantB); err != nil || n != 0 {
					t.Errorf("%s updates B's %s: %d rows, %v; want 0", role, r.table, n, err)
				}
			}
			if queryBool(t, super, "SELECT has_any_column_privilege($1, $2, 'INSERT')", role, r.table) {
				probes++
				_, err := asRoleIn(t, super, role, tenantA, r.sql, tenantB)
				wantSQLState(t, role+" in A writes a B row into "+r.table, err, "42501")
			}
		}
	}
	if probes < 40 {
		t.Errorf("%d probes ran, want at least 40: the fixture or the grants changed", probes)
	}
}

// portal_address_lookup: with no tenant set, nava_portal finds the tenant of
// every live address, in two columns, and never a retired one.
func TestTICK1534AddressLookup(t *testing.T) {
	super := portalFixture(t)
	execTenant(t, super, platformtest.Update, tenantA,
		"INSERT INTO portal_address (host, tenant_id, retired_at) VALUES ('old.portal.test', $1, now())", tenantA)
	portal := asRole(t, "nava_portal")
	for _, tenant := range []string{"", tenantA} {
		var got string
		if err := inTenantTx(portal, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), "SELECT string_agg(tenant_id::text || '=' || host, ',' ORDER BY host) FROM portal_address").Scan(&got)
		}); err != nil {
			t.Fatal(err)
		}
		if want := tenantA + "=live-" + tenantA + ".portal.test," + tenantB + "=live-" + tenantB + ".portal.test"; got != want {
			t.Errorf("tenant %q: lookup shows %s, want both live hosts and not old.portal.test: %s", tenant, got, want)
		}
	}
	_, err := execIn(portal, "", "SELECT host FROM portal_address WHERE retired_at IS NULL")
	wantSQLState(t, "nava_portal names retired_at", err, "42501")
}

// The address constraints: one live host per tenant, a host is used once for
// ever, and only a lower-case ASCII host name is stored.
func TestTICK1534AddressConstraints(t *testing.T) {
	super := portalFixture(t)
	const ins = "INSERT INTO portal_address (host, tenant_id) VALUES ($2, $1)"
	onboard := asRole(t, "nava_onboard")
	_, err := onboardExecTenant(onboard, tenantA, platformtest.Update, tenantA, ins, tenantA, "second.portal.test")
	if code, con := pgErrDetail(err); code != "23505" || con != "portal_address_one_live" {
		t.Errorf("a second live address: %v (constraint %q), want 23505 on portal_address_one_live", err, con)
	}
	if n, err := onboardExecTenant(onboard, tenantA, platformtest.Update, tenantA,
		"UPDATE portal_address SET retired_at = now() WHERE tenant_id = $1 AND retired_at IS NULL", tenantA); err != nil || n != 1 {
		t.Fatalf("nava_onboard retires A's address: %d rows, %v; want 1, nil", n, err)
	}
	if n, err := onboardExecTenant(onboard, tenantA, platformtest.Update, tenantA, ins, tenantA, "second.portal.test"); err != nil || n != 1 {
		t.Errorf("a new address after the old one is retired: %d rows, %v; want 1, nil", n, err)
	}
	execTenant(t, super, platformtest.Update, tenantB, "UPDATE portal_address SET retired_at = now() WHERE tenant_id = $1", tenantB)
	_, err = onboardExecTenant(onboard, tenantB, platformtest.Update, tenantB, ins, tenantB, "live-"+tenantA+".portal.test")
	if code, con := pgErrDetail(err); code != "23505" || con != "portal_address_pkey" {
		t.Errorf("B takes A's retired host: %v (constraint %q), want 23505 on portal_address_pkey", err, con)
	}
	for _, host := range []string{"", "Acme.portal.test", "acme.portal.test:8080", "acme", "-a.test", "a..test", "bücher.test", "a.test.", strings.Repeat("a", 250) + ".test"} {
		err := inRollback(super, "INSERT INTO portal_address (host, tenant_id, retired_at) VALUES ($2, $1, now())", tenantA, host)
		if code, con := pgErrDetail(err); code != "23514" || con != "portal_address_host_check" {
			t.Errorf("host %q: %v (constraint %q), want 23514 on portal_address_host_check", host, err, con)
		}
	}
	for _, q := range []string{"DELETE FROM portal_address", "UPDATE portal_address SET tenant_id = tenant_id", "UPDATE portal_address SET host = host"} {
		_, err := execIn(onboard, tenantA, q)
		wantSQLState(t, "nava_onboard: "+q, err, "42501")
	}
}

// Audit: an address is created or retired only with a platform entry for its
// tenant in the same transaction; a customer or a domain only with a tenant
// entry for the customer.
func TestTICK1534AuditAtCommit(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	onboard, app := asRole(t, "nava_onboard"), asRole(t, "nava_app")
	const (
		insAddr = "INSERT INTO portal_address (host, tenant_id) VALUES ('a.portal.test', $1)"
		retire  = "UPDATE portal_address SET retired_at = now() WHERE tenant_id = $1"
	)
	missing := func(what string, err error, con string) {
		t.Helper()
		if code, got := pgErrDetail(err); code != "23514" || got != con {
			t.Errorf("%s without an entry: %v (constraint %q), want 23514 on %s at commit", what, err, got, con)
		}
	}
	// platform-entry: refused (23514), the point of the test
	_, err := execIn(onboard, tenantA, insAddr, tenantA)
	missing("insert an address", err, "portal_address_platform_audit_commit_check")
	if n, err := onboardExecTenant(onboard, tenantA, platformtest.Update, tenantA, insAddr, tenantA); err != nil || n != 1 {
		t.Fatalf("insert an address with its entry: %d rows, %v", n, err)
	}
	_, err = execIn(onboard, tenantA, retire, tenantA)
	missing("retire an address", err, "portal_address_platform_audit_commit_check")
	if n, err := onboardExecTenant(onboard, tenantA, platformtest.Update, tenantA, retire, tenantA); err != nil || n != 1 {
		t.Errorf("retire an address with its entry: %d rows, %v; want 1, nil", n, err)
	}

	customer := uuid.NewString()
	// entry writes the customer's audit entry before the statement.
	entry := func(sql string) error {
		return inTenantTx(app, tenantA, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
				VALUES ($1, gen_random_uuid(), 'config', 'update', 'external_customer', $2, 'system', 'system', sha256('x'))`, tenantA, customer); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), sql, tenantA, customer)
			return err
		})
	}
	for _, w := range []struct{ what, sql, con string }{
		{"insert a customer", "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1, $2, 'Acme')", "external_customer_audit_commit_check"},
		{"disable a customer", "UPDATE external_customer SET enabled = false, version = version + 1 WHERE tenant_id = $1 AND id = $2", "external_customer_audit_commit_check"},
		{"accept a domain", "INSERT INTO external_customer_domain (tenant_id, customer_id, domain) VALUES ($1, $2, 'acme.test')", "external_customer_domain_audit_commit_check"},
		{"remove a domain", "DELETE FROM external_customer_domain WHERE tenant_id = $1 AND customer_id = $2", "external_customer_domain_audit_commit_check"},
	} {
		_, err := execIn(app, tenantA, w.sql, tenantA, customer)
		missing(w.what, err, w.con)
		if err := entry(w.sql); err != nil {
			t.Fatalf("%s with its entry: %v", w.what, err)
		}
	}
}

// Two first sign-ins of one address at once: one identity row; the second,
// which waited on the first, gets a unique violation. connection_id is NULL in
// both, so this is the NULLS NOT DISTINCT key at work.
func TestTICK1534TwoFirstSignIns(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	ctx := t.Context()
	signIn := func(tx pgx.Tx, tenant string) error {
		p := uuid.NewString()
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenant); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES ($1, $2, 'external', 'pat@acme.test', true, now())", tenant, p); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, email_domain, state)
			VALUES ($1, gen_random_uuid(), $2, 'email', 'pat@acme.test', 'acme.test', 'active')`, tenant, p)
		return err
	}
	begin := func() pgx.Tx {
		tx, err := asRole(t, "nava_portal").Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		return tx
	}
	first, second := begin(), begin()
	if err := signIn(first, tenantA); err != nil {
		t.Fatalf("first sign-in: %v", err)
	}
	// The second must be waiting for the first's row when the first commits.
	pid := queryTx(t, second, "SELECT pg_backend_pid()::text")
	done := make(chan error, 1)
	go func() { done <- signIn(second, tenantA) }()
	waitBlocked(t, super, pid, done)
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if code, con := pgErrDetail(<-done); code != "23505" || con != "external_identity_subject_key" {
		t.Errorf("second sign-in: SQLSTATE %s on %s, want 23505 on external_identity_subject_key", code, con)
	}
	_ = second.Rollback(ctx)
	if got := queryString(t, super, "SELECT (SELECT count(*) FROM external_identity) || '/' || (SELECT count(*) FROM principals WHERE kind = 'external')"); got != "1/1" {
		t.Errorf("identities/outside users = %s, want 1/1", got)
	}
	// The same address at tenant B is another person.
	third := begin()
	if err := signIn(third, tenantB); err != nil {
		t.Errorf("the same address at B: %v", err)
	}
}

// queryTx reads one text value in tx.
func queryTx(t *testing.T, tx pgx.Tx, sql string) string {
	t.Helper()
	var v string
	if err := tx.QueryRow(t.Context(), sql).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// waitBlocked returns once the backend pid waits for a lock another
// transaction holds, and fails if done answers first or 10 seconds pass.
func waitBlocked(t *testing.T, super *pgx.Conn, pid string, done <-chan error) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		select {
		case err := <-done:
			t.Fatalf("the second statement ended without waiting for the first: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
		if queryBool(t, super, "SELECT cardinality(pg_blocking_pids($1::text::int)) > 0", pid) {
			return
		}
	}
	t.Fatal("the second statement never waited for the first")
}

// The cap on a session's length (TICK-1536): the database sets created_at, and
// no session outlives it by more than 168 hours, whatever nava_portal sends.
func TestTICK1536SessionCap(t *testing.T) {
	super := portalFixture(t)
	portal := asRole(t, "nava_portal")
	const insert = `INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at)
		VALUES ($1::uuid, sha256($2::text::bytea), $1::uuid, now() + $3::text::interval, now())`
	if n, err := execIn(portal, tenantA, insert, tenantA, "week", "168 hours"); err != nil || n != 1 {
		t.Errorf("exactly 168 hours: %d rows, %v; want 1, nil", n, err)
	}
	for _, length := range []string{"168 hours 1 microsecond", "1 year", "infinity"} {
		sql := insert
		args := []any{tenantA, length, length}
		if length == "infinity" {
			sql = `INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at)
				VALUES ($1::uuid, sha256($2::text::bytea), $1::uuid, $3::text::timestamptz, now())`
		}
		_, err := execIn(portal, tenantA, sql, args...)
		if code, con := pgErrDetail(err); code != "23514" || con != "external_session_length_check" {
			t.Errorf("%s: SQLSTATE %s on %s, want 23514 on external_session_length_check", length, code, con)
		}
	}
	_, err := execIn(portal, tenantA, `INSERT INTO external_session (tenant_id, token_hash, identity_id, created_at, expires_at, idle_at)
		VALUES ($1::uuid, sha256('later'), $1::uuid, now() + interval '1 year', now() + interval '1 year', now())`, tenantA)
	if code, _ := pgErrDetail(err); code != "42501" {
		t.Errorf("setting created_at: SQLSTATE %s, want 42501", code)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM external_session WHERE tenant_id = $1", tenantA); got != "2" {
		t.Errorf("%s sessions at A, want 2: the fixture's and the one of 168 hours", got)
	}
}

// Bot proof replay (TICK-1536): nava_portal only inserts, with no conflict
// target and no RETURNING, and reads the affected-row count. One use per
// tenant.
func TestTICK1534BotProofReplay(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	portal := asRole(t, "nava_portal")
	const use = `INSERT INTO external_bot_proof (tenant_id, proof_hash, expires_at)
		SELECT $1::uuid, sha256('puzzle'), $2::timestamptz + interval '5 minutes' WHERE now() < $2::timestamptz ON CONFLICT DO NOTHING`
	expiry := queryString(t, super, "SELECT (now() + interval '1 minute')::text")
	for i, want := range []int64{1, 0} {
		if n, err := execIn(portal, tenantA, use, tenantA, expiry); err != nil || n != want {
			t.Errorf("use %d of one puzzle: %d rows, %v; want %d, nil", i+1, n, err, want)
		}
	}
	if n, err := execIn(portal, tenantB, use, tenantB, expiry); err != nil || n != 1 {
		t.Errorf("the same hash at B: %d rows, %v; want 1, nil", n, err)
	}
	if n, err := execIn(portal, tenantB, use, tenantB, "2020-01-01"); err != nil || n != 0 {
		t.Errorf("an expired puzzle: %d rows, %v; want 0, nil", n, err)
	}
	// One naming its columns reads them, which this role may not do.
	_, err := execIn(portal, tenantA, strings.Replace(use, "ON CONFLICT", "ON CONFLICT (tenant_id, proof_hash)", 1), tenantA, expiry)
	wantSQLState(t, "ON CONFLICT with a target", err, "42501")
}

// The shape checks the application relies on.
func TestTICK1534Checks(t *testing.T) {
	super := portalFixture(t)
	const conn = "'" + tenantA + "'" // the fixture's connection
	outside := outsideOf(t, super, tenantA)
	identity := func(method, connection, state string) string {
		return `INSERT INTO external_identity (tenant_id, id, principal_id, method, connection_id, subject, state)
			VALUES ($1, gen_random_uuid(), '` + outside + `', '` + method + `', ` + connection + `, 's', '` + state + `')`
	}
	for _, c := range []struct{ sql, code, con string }{
		{identity("oidc", conn, "active"), "", ""},
		{identity("guest", "NULL", "unused"), "", ""},
		{identity("oidc", "NULL", "active"), "23514", "external_identity_connection_check"},
		{identity("email", conn, "active"), "23514", "external_identity_connection_check"},
		{identity("saml", "NULL", "active"), "23514", "external_identity_method_check"},
		{identity("email", "NULL", "blocked"), "23514", "external_identity_state_check"},
		{"INSERT INTO external_customer_domain (tenant_id, domain, customer_id) VALUES ($1, 'Acme.test', $1)", "23514", "external_customer_domain_domain_check"},
		{"INSERT INTO external_customer_domain (tenant_id, domain, customer_id) VALUES ($1, 'b.test', '" + tenantB + "')", "23503", "external_customer_domain_customer_fkey"},
		{"INSERT INTO external_invitation (tenant_id, id, email, expires_at) VALUES ($1, gen_random_uuid(), 'Pat@acme.test', now())", "23514", "external_invitation_email_check"},
		{"INSERT INTO external_invitation (tenant_id, id, email, expires_at) VALUES ($1, gen_random_uuid(), 'new@acme.test', now())", "23505", "external_invitation_one_open"},
		{"INSERT INTO external_invitation (tenant_id, id, email, expires_at, withdrawn_at) VALUES ($1, gen_random_uuid(), 'new@acme.test', now(), now())", "", ""},
		{"INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at) VALUES ($1, 'short', $1, now(), now())", "23514", "external_session_token_hash_check"},
		{"INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at) VALUES ($1, sha256('t2'), '" + tenantB + "', now(), now())", "23503", "external_session_identity_fkey"},
		{"UPDATE external_challenge SET attempts = -1 WHERE tenant_id = $1", "23514", "external_challenge_attempts_check"},
	} {
		err := inRollback(super, c.sql, tenantA)
		if code, con := pgErrDetail(err); code != c.code || con != c.con || (c.code == "" && err != nil) {
			t.Errorf("%s:\n %v (constraint %q), want %q on %q", c.sql, err, con, c.code, c.con)
		}
	}
	if got := queryString(t, super, `SELECT coalesce(string_agg(conname, ','), '') FROM pg_constraint
		WHERE NOT convalidated AND connamespace = 'public'::regnamespace AND conrelid IN
		(SELECT to_regclass(t) FROM unnest($1::text[]) t UNION ALL SELECT 'audit_log'::regclass)`, portalTables()); got != "" {
		t.Errorf("constraints not validated: %s", got)
	}
}

// CI-X21, purge part: nava_purge sees and deletes the expired rows of both
// tenants and only those; a challenge 23 hours old stays; it reads no other
// column; and its batches name exactly the policies' predicate.
func TestTICK1534Purge(t *testing.T) {
	super := portalFixture(t) // one live row per table and tenant
	const n = 3               // expired rows per table and tenant
	for _, tenant := range []string{tenantA, tenantB} {
		for i := range n {
			exec(t, super, `INSERT INTO external_challenge (tenant_id, id, address_key, code_hmac, browser_hash, over_limit, created_at, expires_at)
				VALUES ($1, gen_random_uuid(), 'k', sha256('c'), sha256('b'), false, now() - interval '25 hours', now() - interval '24 hours')`, tenant)
			exec(t, super, "INSERT INTO external_bot_proof (tenant_id, proof_hash, expires_at) VALUES ($1, sha256(convert_to($2, 'UTF8')), now() - interval '1 second')", tenant, fmt.Sprint(i))
			exec(t, super, `INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at)
				VALUES ($1, sha256(convert_to($2, 'UTF8')), $1, now() - interval '1 second', now())`, tenant, fmt.Sprint(i))
			exec(t, super, `INSERT INTO external_login_state (tenant_id, state_hash, connection_id, browser_hash, nonce, code_verifier, created_at, expires_at)
				VALUES ($1, sha256(convert_to($2, 'UTF8')), $1, sha256('b'), 'n', 'v', now() - interval '10 minutes', now() - interval '1 second')`, tenant, fmt.Sprint(i))
		}
		exec(t, super, `INSERT INTO external_challenge (tenant_id, id, address_key, code_hmac, browser_hash, over_limit, created_at, expires_at)
			VALUES ($1, gen_random_uuid(), 'day', sha256('c'), sha256('b'), false, now() - interval '23 hours', now() - interval '22 hours')`, tenant)
	}
	pool := purgePool(t)
	tables := []string{purge.TableExternalChallenge, purge.TableExternalBotProof, purge.TableExternalSession, purge.TableExternalLogin}
	for _, tbl := range tables {
		var visible, tenants int
		if err := pool.QueryRow(t.Context(), "SELECT count(*), count(DISTINCT tenant_id) FROM "+tbl).Scan(&visible, &tenants); err != nil || visible != 2*n || tenants != 2 {
			t.Errorf("nava_purge sees %d rows of %d tenants in %s, %v; want the %d expired ones of 2", visible, tenants, tbl, err, 2*n)
		}
	}
	for _, q := range []string{
		"SELECT * FROM external_challenge", "SELECT address_key FROM external_challenge", "SELECT code_hmac FROM external_challenge", "SELECT expires_at FROM external_challenge",
		"SELECT * FROM external_session", "SELECT identity_id FROM external_session", "SELECT idle_at FROM external_session",
		"SELECT * FROM external_login_state", "SELECT connection_id FROM external_login_state", "SELECT browser_hash FROM external_login_state",
		"SELECT nonce FROM external_login_state", "SELECT code_verifier FROM external_login_state", "SELECT used_at FROM external_login_state",
		"SELECT label FROM external_connection", "UPDATE external_login_state SET expires_at = now()",
		"SELECT subject FROM external_identity", "SELECT email FROM external_invitation", "SELECT day FROM external_code_day", "SELECT version FROM external_consent",
		"UPDATE external_challenge SET created_at = now() - interval '2 days'",
		"UPDATE external_bot_proof SET expires_at = now()", "UPDATE external_session SET expires_at = now()",
	} {
		_, err := pool.Exec(t.Context(), q)
		wantSQLState(t, "nava_purge: "+q, err, "42501")
	}
	// A batch smaller than the backlog, so the loop runs more than once.
	rs := newPurger(t, pool, purge.Options{BatchSize: 4}).Once(t.Context())
	for _, tbl := range tables {
		if r := resultFor(t, rs, tbl); r.Err != nil || r.Skipped || r.Deleted != 2*n {
			t.Errorf("purge %s = %+v, want %d deleted", tbl, r, 2*n)
		}
	}
	for tbl, want := range map[string]int{
		purge.TableExternalChallenge: 4, purge.TableExternalBotProof: 2, purge.TableExternalSession: 2, purge.TableExternalLogin: 2,
		"external_connection": 2,
		"external_invitation": 2, "external_code_day": 2, "external_consent": 2, "external_identity": 2,
	} {
		if got := count(t, super, tbl); got != want {
			t.Errorf("%s holds %d rows after the purge, want the %d live ones", tbl, got, want)
		}
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM external_challenge WHERE address_key = 'day'"); got != "2" {
		t.Errorf("23-hour-old challenges left = %s, want 2: they still count against the daily limit", got)
	}
}

// Upgrade: a database with staff, an integration and a tombstone migrates with
// no principals or group_members row changed. Down is refused while an outside
// user, or an audit entry of a new subject, exists; without them it restores
// the schema of before; and up again.
func TestTICK1534UpgradeAndDown(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, portalTablesMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedIdentity(t, super, tenantA, tenantB)
	exec(t, super, insertKind, tenantA, "integration", "kc-integration")
	exec(t, super, `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at, deleted_at)
		VALUES ($1, gen_random_uuid(), 'kc-gone', false, now(), now())`, tenantA)
	rows := func() string {
		return queryString(t, super, `SELECT (SELECT string_agg(p.ctid::text || ' ' || p.xmin::text || ' ' || p::text, E'\n' ORDER BY p.tenant_id, p.id) FROM principals p)
			|| E'\n' || (SELECT string_agg(g.ctid::text || ' ' || g.xmin::text || ' ' || g::text, E'\n' ORDER BY g.tenant_id) FROM group_members g)`)
	}
	schema := func() string {
		return queryString(t, super, `SELECT (SELECT string_agg(concat_ws(' ', tablename, policyname, cmd, array_to_string(ARRAY(SELECT unnest(roles)::text ORDER BY 1), ','), qual, with_check), E'\n' ORDER BY tablename, policyname)
				FROM pg_policies WHERE schemaname = 'public')
			|| E'\n' || (SELECT string_agg(relname, ',' ORDER BY relname) FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind = 'r')
			|| E'\n' || (SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = 'audit_log'::regclass AND conname = 'audit_log_subject_type_check')`)
	}
	before, old := rows(), schema()
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := rows(); got != before {
		t.Errorf("rows changed by the upgrade:\n before %s\n after  %s", before, got)
	}
	upgraded := schema()

	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	// The migrations after the pair go down first, in transactions of their own.
	if _, err := p.DownTo(t.Context(), portalTablesValidated); err != nil {
		t.Fatalf("down to the pair: %v", err)
	}
	withPair := schema()
	refused := func(what, want string) {
		t.Helper()
		if _, err := p.DownTo(t.Context(), portalTablesBefore); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("down with %s: %v, want refused with %q", what, err, want)
		}
		if got := schema(); got != withPair {
			t.Errorf("down with %s changed the schema:\n%s\nwant\n%s", what, got, withPair)
		}
	}
	exec(t, super, insertOutside, tenantB, outsideB)
	refused("an outside user", "principals has external rows")
	exec(t, super, "DELETE FROM principals WHERE id = $1", outsideB)
	if _, err := execIn(asRole(t, "nava_app"), tenantA, `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1, gen_random_uuid(), 'config', 'update', 'external_customer', $1, 'system', 'system', sha256('x'))`, tenantA); err != nil {
		t.Fatal(err)
	}
	refused("a customer's audit entry", "audit_log has outside-user rows")
	exec(t, super, "DELETE FROM audit_log WHERE subject_type = 'external_customer'")
	execTenant(t, super, platformtest.Update, tenantA, "INSERT INTO portal_address (host, tenant_id) VALUES ('a.portal.test', $1)", tenantA)
	refused("a portal address", "portal_address has rows")
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, "DELETE FROM portal_address")
	exec(t, super, "RESET session_replication_role")
	if got := queryString(t, super, `SELECT bool_and(relforcerowsecurity)::text FROM pg_class
		WHERE oid IN ('principals'::regclass, 'audit_log'::regclass, 'portal_address'::regclass)`); got != "true" {
		t.Error("a refused down left a table without FORCE ROW LEVEL SECURITY")
	}

	if _, err := p.DownTo(t.Context(), portalTablesBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := schema(); strings.ReplaceAll(got, " NOT VALID", "") != old {
		t.Errorf("schema after down:\n%s\nwant\n%s", got, old)
	}
	if got := queryString(t, super, `SELECT bool_and(relforcerowsecurity)::text FROM pg_class
		WHERE oid IN ('principals'::regclass, 'audit_log'::regclass)`); got != "true" {
		t.Error("down left principals or audit_log without FORCE ROW LEVEL SECURITY")
	}
	if got := rows(); got != before {
		t.Errorf("rows changed by down:\n before %s\n after  %s", before, got)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := schema(); got != upgraded {
		t.Errorf("schema after up again:\n%s\nwant\n%s", got, upgraded)
	}
}
