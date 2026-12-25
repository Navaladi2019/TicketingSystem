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
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

const (
	accessChangeRequestMigration = "20261214103000_access_change_request.sql"
	// accessChangeRequestBefore is the version just before it, so DownTo
	// rolls back the pair (the table and its validate step).
	accessChangeRequestBefore = 20261213080000
)

// beforeAccessChangeRequest leaves access_change_request out of both
// manifests, and tenants.access_two_person out of every role's tenants
// column lists, when fsys lacks the migration, so a run that stops at an
// earlier version applies only grants on objects it has created. A privilege
// left with no column is dropped, since an empty list would be a table-level
// grant.
func beforeAccessChangeRequest(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, accessChangeRequestMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		delete(r.Tables, "access_change_request")
		if privs, ok := r.Tables["tenants"]; ok {
			kept := make(map[string][]string, len(privs))
			for priv, cols := range privs {
				if len(cols) == 0 {
					kept[priv] = cols
					continue
				}
				if cols = slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == "access_two_person" }); len(cols) > 0 {
					kept[priv] = cols
				}
			}
			r.Tables["tenants"] = kept
		}
		gm.Roles[name] = r
	}
	am := *a
	am.Audited = maps.Clone(a.Audited)
	delete(am.Audited, "access_change_request")
	return &gm, &am
}

// acrRow is one access_change_request row as the CHECK tests write it.
type acrRow struct {
	id, kind             string
	definition           any // uuid string or nil
	base                 any // int or nil
	rules, masks         any // jsonb text or nil
	setting              any // bool or nil
	reasons              string
	state                string
	expiresIn            string // interval after now()
	decidedBy, decidedAt any    // uuid / "now" or nil
	applied              any    // int or nil
	requestedBy          string
}

const insertACR = `INSERT INTO access_change_request (tenant_id, id, kind, definition_id, base_acl_version, rules, masks,
	setting_value, reasons, requested_by, state, expires_at, decided_by, decided_at, applied_version)
	VALUES ($1, $2, $3, $4, $5, $6::text::jsonb, $7::text::jsonb, $8, $9::text::jsonb, $10, $11,
	now() + $12::text::interval, $13, CASE WHEN $14::text IS NULL THEN NULL ELSE now() END, $15)`

func (r acrRow) args(tenant string) []any {
	return []any{tenant, r.id, r.kind, r.definition, r.base, r.rules, r.masks, r.setting, r.reasons,
		r.requestedBy, r.state, r.expiresIn, r.decidedBy, r.decidedAt, r.applied}
}

// pendingACL and pendingSetting are valid rows of tenant A, whose principal,
// entity definition and ids are the tenant id (seedEntityTypes).
func pendingACL() acrRow {
	return acrRow{id: "01a25a38-0000-7000-8000-000000000001", kind: "acl", definition: tenantA, base: 1,
		rules: `[]`, masks: `[]`, reasons: `[]`, state: "pending", expiresIn: "7 days", requestedBy: tenantA}
}

func pendingSetting() acrRow {
	return acrRow{id: "01a25a38-0000-7000-8000-000000000002", kind: "setting", setting: false,
		reasons: `[]`, state: "pending", expiresIn: "7 days", requestedBy: tenantA}
}

// decided decides r validly: approverA approves, the requester does the rest.
func decided(r acrRow, state string, applied any) acrRow {
	r.state, r.decidedBy, r.decidedAt, r.applied = state, tenantA, "now", applied
	if state == "approved" {
		r.decidedBy = approverA
	}
	return r
}

// insertRolledBack writes rows in one superuser transaction and rolls it
// back, so the deferred commit check never runs; it returns the first error.
func insertRolledBack(t *testing.T, super *pgx.Conn, rows ...acrRow) error {
	t.Helper()
	tx, err := super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	for _, r := range rows {
		if _, err := tx.Exec(t.Context(), insertACR, r.args(tenantA)...); err != nil {
			return err
		}
	}
	return nil
}

// TICK-1419 (ADR-012-A1 A1-8): nava_app reads access_change_request, inserts
// all but state, created_at and the decision columns (TICK-1420), and updates
// only state and the decision columns; no other role has any privilege; RLS
// is enabled and forced with one policy per command and no DELETE policy; the
// commit check is attached. nava_app reads and updates tenants.access_two_person.
func TestTick1419Grants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	roles := strings.Split(queryString(t, super, `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles
		WHERE NOT rolsuper AND rolname NOT LIKE 'pg\_%' AND rolname <> 'nava_migrator'`), ",")
	if !slices.Contains(roles, "nava_app") || !slices.Contains(roles, "nava_worker") {
		t.Fatalf("roles = %v", roles)
	}
	const table = "public.access_change_request"
	decision := []string{"state", "decided_by", "decided_at", "applied_version"}
	unfiled := append([]string{"created_at"}, decision...) // TICK-1420: never named in an INSERT
	for _, role := range roles {
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
			want := role == "nava_app" && priv == "SELECT"
			if got := queryBool(t, super, "SELECT has_table_privilege($1, $2, $3)", role, table, priv); got != want {
				t.Errorf("%s %s on %s = %v, want %v", role, priv, table, got, want)
			}
		}
		for _, col := range []string{"tenant_id", "id", "kind", "definition_id", "base_acl_version", "rules", "masks",
			"setting_value", "reasons", "requested_by", "ai_run_id", "state", "created_at", "expires_at",
			"decided_by", "decided_at", "applied_version"} {
			want := role == "nava_app" && slices.Contains(decision, col)
			got := queryBool(t, super, `SELECT EXISTS (SELECT 1 FROM information_schema.column_privileges
				WHERE table_name = 'access_change_request' AND grantee = $1 AND column_name = $2 AND privilege_type = 'UPDATE')`, role, col)
			if got != want {
				t.Errorf("%s UPDATE on column %s = %v, want %v", role, col, got, want)
			}
			want = role == "nava_app" && !slices.Contains(unfiled, col)
			if got := queryBool(t, super, "SELECT has_column_privilege($1, $2, $3, 'INSERT')", role, table, col); got != want {
				t.Errorf("%s INSERT on column %s = %v, want %v", role, col, got, want)
			}
		}
	}
	if got := queryString(t, super, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, table); got != "truetrue" {
		t.Errorf("RLS enabled and forced = %s, want truetrue", got)
	}
	if got := queryString(t, super, `SELECT string_agg(cmd || ':' || array_to_string(roles::text[], ','), ' ' ORDER BY cmd)
		FROM pg_policies WHERE tablename = 'access_change_request'`); got != "INSERT:nava_app SELECT:nava_app UPDATE:nava_app" {
		t.Errorf("policies = %s, want one per command for nava_app, none for DELETE", got)
	}
	if got := queryString(t, super, `SELECT pg_get_triggerdef(oid) FROM pg_trigger
		WHERE tgrelid = 'access_change_request'::regclass AND tgname = 'access_change_request_audit_commit_check'`); !strings.Contains(got,
		"UPDATE OF state, decided_by, decided_at, applied_version") || !strings.Contains(got, "audit_commit_check('access_change_request', 'id')") {
		t.Errorf("commit check trigger = %q", got)
	}
	for priv, want := range map[string]bool{"SELECT": true, "UPDATE": true} {
		if got := queryBool(t, super, "SELECT has_column_privilege('nava_app', 'public.tenants', 'access_two_person', $1)", priv); got != want {
			t.Errorf("nava_app %s on tenants.access_two_person = %v, want %v", priv, got, want)
		}
	}
	if got := queryString(t, super, `SELECT indexdef FROM pg_indexes WHERE indexname = 'access_change_request_list'`); !strings.Contains(got,
		"(tenant_id, state, created_at)") {
		t.Errorf("list index = %q", got)
	}
}

// Acceptance 2: every CHECK accepts the valid shapes and refuses its bad row,
// and a published version is the result of at most one request.
func TestTick1419Checks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	seedApprover(t, super, tenantA, approverA)

	for name, r := range map[string]acrRow{
		"pending acl":              pendingACL(),
		"pending setting":          pendingSetting(),
		"approved acl":             decided(pendingACL(), "approved", 2),
		"approved setting":         decided(pendingSetting(), "approved", nil),
		"rejected acl":             decided(pendingACL(), "rejected", nil),
		"rejected by another":      func() acrRow { r := decided(pendingACL(), "rejected", nil); r.decidedBy = approverA; return r }(),
		"withdrawn setting":        decided(pendingSetting(), "withdrawn", nil),
		"reasons with one reason":  func() acrRow { r := pendingACL(); r.reasons = `[{"code": "new_policy"}]`; return r }(),
		"setting request turns on": func() acrRow { r := pendingSetting(); r.setting = true; return r }(),
	} {
		if err := insertRolledBack(t, super, r); err != nil {
			t.Errorf("%s: %v, want accepted", name, err)
		}
	}

	for _, c := range []struct {
		name string
		row  acrRow
		want []string // the CHECK that refuses it (any of, where two fail)
	}{
		{"acl without rules", func() acrRow { r := pendingACL(); r.rules = nil; return r }(), []string{"access_change_request_acl_columns_check"}},
		{"acl without masks", func() acrRow { r := pendingACL(); r.masks = nil; return r }(), []string{"access_change_request_acl_columns_check"}},
		{"acl without definition", func() acrRow { r := pendingACL(); r.definition = nil; return r }(), []string{"access_change_request_acl_columns_check"}},
		{"acl without base version", func() acrRow { r := pendingACL(); r.base = nil; return r }(), []string{"access_change_request_acl_columns_check"}},
		{"acl with setting_value", func() acrRow { r := pendingACL(); r.setting = false; return r }(), []string{"access_change_request_acl_columns_check"}},
		{"setting without setting_value", func() acrRow { r := pendingSetting(); r.setting = nil; return r }(), []string{"access_change_request_acl_columns_check"}},
		{"setting with definition", func() acrRow { r := pendingSetting(); r.definition = tenantA; return r }(), []string{"access_change_request_acl_columns_check"}},
		{"setting with rules", func() acrRow { r := pendingSetting(); r.rules = `[]`; return r }(), []string{"access_change_request_acl_columns_check"}},
		{"unknown kind", func() acrRow { r := pendingSetting(); r.kind = "group"; return r }(),
			[]string{"access_change_request_acl_columns_check", "access_change_request_kind_check"}},
		{"unknown state", func() acrRow { r := decided(pendingACL(), "expired", nil); return r }(), []string{"access_change_request_state_check"}},
		{"negative base version", func() acrRow { r := pendingACL(); r.base = -1; return r }(), []string{"access_change_request_base_version_check"}},
		{"reasons not an array", func() acrRow { r := pendingACL(); r.reasons = `{}`; return r }(), []string{"access_change_request_reasons_check"}},
		{"expires before created", func() acrRow { r := pendingACL(); r.expiresIn = "-1 second"; return r }(), []string{"access_change_request_expires_check"}},
		{"expires at created", func() acrRow { r := pendingACL(); r.expiresIn = "0 seconds"; return r }(), []string{"access_change_request_expires_check"}},
		{"applied_version on a pending acl", func() acrRow { r := pendingACL(); r.applied = 2; return r }(), []string{"access_change_request_applied_check"}},
		{"applied_version on a rejected acl", decided(pendingACL(), "rejected", 2), []string{"access_change_request_applied_check"}},
		{"approved acl without applied_version", decided(pendingACL(), "approved", nil), []string{"access_change_request_applied_check"}},
		{"applied_version on an approved setting", decided(pendingSetting(), "approved", 2), []string{"access_change_request_applied_check"}},
		{"decided without decided_by", func() acrRow { r := decided(pendingSetting(), "rejected", nil); r.decidedBy = nil; return r }(),
			[]string{"access_change_request_decision_check"}},
		{"decided without decided_at", func() acrRow { r := decided(pendingSetting(), "rejected", nil); r.decidedAt = nil; return r }(),
			[]string{"access_change_request_decision_check"}},
		{"acl approved by its requester", func() acrRow { r := decided(pendingACL(), "approved", 2); r.decidedBy = tenantA; return r }(),
			[]string{"access_change_request_approver_check"}},
		{"setting approved by its requester", func() acrRow { r := decided(pendingSetting(), "approved", nil); r.decidedBy = tenantA; return r }(),
			[]string{"access_change_request_approver_check"}},
		{"withdrawn by somebody else", func() acrRow { r := decided(pendingACL(), "withdrawn", nil); r.decidedBy = approverA; return r }(),
			[]string{"access_change_request_withdrawer_check"}},
		{"pending with a decision", func() acrRow { r := decided(pendingSetting(), "pending", nil); return r }(),
			[]string{"access_change_request_decision_check"}},
	} {
		err := insertRolledBack(t, super, c.row)
		if code, con := pgErrDetail(err); code != "23514" || !slices.Contains(c.want, con) {
			t.Errorf("%s: err = %v (constraint %q), want 23514 on %v", c.name, err, con, c.want)
		}
	}

	// Single use: two approved requests cannot both claim version 2 of a definition.
	first := decided(pendingACL(), "approved", 2)
	second := decided(pendingACL(), "approved", 2)
	second.id = "01a25a38-0000-7000-8000-000000000003"
	err := insertRolledBack(t, super, first, second)
	if code, con := pgErrDetail(err); code != "23505" || con != "access_change_request_applied_key" {
		t.Errorf("duplicate applied_version: err = %v (constraint %q), want 23505 on access_change_request_applied_key", err, con)
	}
	second.applied = 3
	if err := insertRolledBack(t, super, first, second); err != nil {
		t.Errorf("versions 2 and 3 from two requests: %v", err)
	}

	// The FKs: an unknown requester, decider or definition.
	for name, r := range map[string]acrRow{
		"unknown requester":  func() acrRow { r := pendingACL(); r.requestedBy = tenantB; return r }(),
		"unknown decider":    func() acrRow { r := decided(pendingSetting(), "rejected", nil); r.decidedBy = tenantB; return r }(),
		"unknown definition": func() acrRow { r := pendingACL(); r.definition = tenantB; return r }(),
	} {
		if err := insertRolledBack(t, super, r); sqlState(err) != "23503" {
			t.Errorf("%s: err = %v, want 23503", name, err)
		}
	}
}

// seedChangeRequests writes, as the superuser, one pending setting request for
// each tenant (id = the tenant id) with the commit check off for these bare
// fixture rows, in their own transaction. seedEntityTypes must have run.
func seedChangeRequests(t *testing.T, super *pgx.Conn, tenants ...string) {
	t.Helper()
	ctx := context.Background()
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	stmts := []string{"ALTER TABLE access_change_request DISABLE TRIGGER access_change_request_audit_commit_check"}
	for range tenants {
		stmts = append(stmts, `INSERT INTO access_change_request (tenant_id, id, kind, setting_value, requested_by, expires_at)
			VALUES ($1, $1, 'setting', false, $1, now() + interval '7 days')`)
	}
	stmts = append(stmts, "ALTER TABLE access_change_request ENABLE TRIGGER access_change_request_audit_commit_check")
	for i, s := range stmts {
		var args []any
		if i > 0 && i <= len(tenants) {
			args = []any{tenants[i-1]}
		}
		if _, err := tx.Exec(ctx, s, args...); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// Acceptance 3 (and the isolation registry entries): nava_app in tenant A
// sees and updates only A's requests; with no tenant it sees none; it cannot
// delete one, move one to another tenant, or change its content; a write
// with no audit entry fails at COMMIT.
func TestTick1419TenantIsolationAndCommitCheck(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	seedChangeRequests(t, super, tenantA, tenantB)
	app := asRole(t, "nava_app")

	var seen string
	if err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT coalesce(string_agg(tenant_id::text, ','), '') FROM access_change_request`).Scan(&seen)
	}); err != nil || seen != tenantA {
		t.Errorf("nava_app in A reads tenants %q, %v; want only %s", seen, err, tenantA)
	}
	if err := inTenantTx(app, "", func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT coalesce(string_agg(tenant_id::text, ','), '') FROM access_change_request`).Scan(&seen)
	}); err != nil || seen != "" {
		t.Errorf("nava_app with no tenant reads %q, %v; want none", seen, err)
	}
	// Touching B's row from A matches nothing, so no commit check fires.
	if n, err := execIn(app, tenantA, `UPDATE access_change_request SET state = 'rejected', decided_by = $1, decided_at = now()
		WHERE tenant_id = $1`, tenantB); err != nil || n != 0 {
		t.Errorf("nava_app in A rejects B's request: %d rows, %v; want 0, nil", n, err)
	}
	if _, err := execIn(app, tenantA, `INSERT INTO access_change_request (tenant_id, id, kind, setting_value, requested_by, expires_at)
		VALUES ($1, gen_random_uuid(), 'setting', false, $1, now() + interval '1 day')`, tenantB); sqlState(err) != "42501" {
		t.Errorf("nava_app in A files a request under B: %v, want 42501 (RLS)", err)
	}
	if _, err := execIn(app, tenantA, "DELETE FROM access_change_request WHERE tenant_id = $1", tenantA); sqlState(err) != "42501" {
		t.Errorf("nava_app deletes a request: %v, want 42501", err)
	}
	if _, err := execIn(app, tenantA, "UPDATE access_change_request SET setting_value = true WHERE tenant_id = $1", tenantA); sqlState(err) != "42501" {
		t.Errorf("nava_app changes a request's content: %v, want 42501", err)
	}
	// A real decision with no audit entry fails the commit check.
	_, err := execIn(app, tenantA, `UPDATE access_change_request SET state = 'rejected', decided_by = $1, decided_at = now()
		WHERE tenant_id = $1`, tenantA)
	if code, con := pgErrDetail(err); code != "23514" || con != "access_change_request_audit_commit_check" {
		t.Errorf("decision without an audit entry: %v (constraint %q), want 23514 audit_missing", err, con)
	}
	if got := queryString(t, super, "SELECT state FROM access_change_request WHERE tenant_id = $1", tenantA); got != "pending" {
		t.Errorf("A's request after the refused decision: %s, want pending", got)
	}
}

// The new columns on existing tables: tenants.access_two_person is on by
// default, group_members.added_at is set on insert, and
// acl_versions.change_request_id must name a request of the same tenant.
func TestTick1419NewColumns(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	seedChangeRequests(t, super, tenantB)

	if got := queryString(t, super, "SELECT access_two_person::text FROM tenants WHERE id = $1", tenantA); got != "true" {
		t.Errorf("tenants.access_two_person = %s, want true", got)
	}
	if !queryBool(t, super, `SELECT added_at IS NOT NULL AND added_at <= now() AND added_at > now() - interval '1 hour'
		FROM group_members WHERE tenant_id = $1`, tenantA) {
		t.Error("group_members.added_at is not set to the insert time")
	}
	if got := queryString(t, super, `SELECT is_nullable || ':' || coalesce(column_default, '') FROM information_schema.columns
		WHERE table_name = 'group_members' AND column_name = 'added_at'`); got != "YES:now()" {
		t.Errorf("group_members.added_at nullable:default = %s, want YES:now()", got)
	}
	// B's request is not a request of tenant A: the composite FK refuses it.
	tx, err := super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(t.Context(), `INSERT INTO acl_versions (tenant_id, entity_definition_id, version, rules, masks, published_by, change_request_id)
		VALUES ($1, $1, 7, '[]', '[]', $1, $2)`, tenantA, tenantB)
	_ = tx.Rollback(t.Context())
	if code, con := pgErrDetail(err); code != "23503" || con != "acl_versions_change_request_fkey" {
		t.Errorf("acl version naming another tenant's request: %v (constraint %q), want 23503 on acl_versions_change_request_fkey", err, con)
	}
}

// Acceptance 1: down removes the table, the three columns and the subject
// type; up restores them, the subject CHECK validated again.
func TestTick1419DownAndUp(t *testing.T) {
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
	state := func() string {
		return queryString(t, super, `SELECT (to_regclass('access_change_request') IS NOT NULL)::text
			|| ',' || (SELECT count(*) FROM information_schema.columns WHERE (table_name, column_name) IN
				(('acl_versions', 'change_request_id'), ('group_members', 'added_at'), ('tenants', 'access_two_person')))::text
			|| ',' || (pg_get_constraintdef(c.oid) LIKE '%access_change_request%')::text
			|| ',' || c.convalidated::text
			FROM pg_constraint c WHERE c.conname = 'audit_log_subject_type_check' AND c.conrelid = 'audit_log'::regclass`)
	}
	if got := state(); got != "true,3,true,true" {
		t.Fatalf("up: %s, want true,3,true,true", got)
	}
	if _, err := p.DownTo(t.Context(), accessChangeRequestBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := state(); got != "false,0,false,false" {
		t.Errorf("down: %s, want false,0,false,false (the narrower CHECK is NOT VALID)", got)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := state(); got != "true,3,true,true" {
		t.Errorf("up again: %s, want true,3,true,true", got)
	}
}
