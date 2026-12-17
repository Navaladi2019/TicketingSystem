//go:build integration

package dbtest

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
)

// TICK-1420 Part 1 (S53 P13A1-04; ADR-012-A1 A1-7, A1-8, A1-12): the database
// guard on tenants.access_two_person, its tenant_setting commit check, and
// the rules that make an approved request mean "decided by somebody else, in
// the transaction that used it".

// beforeTwoPersonGuard is the version just before
// 20261214160000_two_person_guard.sql.
const beforeTwoPersonGuard = 20261214103100

// approverA is a second principal of tenant A: seedEntityTypes' one principal
// (id = the tenant id) files the requests, approverA approves them.
const approverA = "01a25a38-0000-7000-8000-0000000000a1"

func seedApprover(t *testing.T, super *pgx.Conn, tenant, id string) {
	t.Helper()
	exec(t, super, `INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at)
		VALUES ($1, $2, 'kc-approver', 'approver@example.test', true, '[]', now())`, tenant, id)
}

const (
	setTwoPerson = `UPDATE tenants SET access_two_person = $2 WHERE id = $1`
	// fileSetting files a pending setting request: tenant and requester $1, id $2, setting_value $3.
	fileSetting = `INSERT INTO access_change_request (tenant_id, id, kind, setting_value, requested_by, expires_at)
		VALUES ($1, $2, 'setting', $3, $1, now() + interval '7 days')`
	// fileACL files a pending acl request of the tenant's type: tenant, requester and definition $1, id $2.
	fileACL = `INSERT INTO access_change_request (tenant_id, id, kind, definition_id, base_acl_version, rules, masks, requested_by, expires_at)
		VALUES ($1, $2, 'acl', $1, 1, '[]', '[]', $1, now() + interval '7 days')`
	// decide sets request $1's state $2, decider $3 and applied_version $4 at now().
	decide = `UPDATE access_change_request SET state = $2, decided_by = $3, decided_at = now(), applied_version = $4 WHERE id = $1`
	// twoPersonEntry writes one config entry: tenant $1, subject_type $2, subject_id $3.
	twoPersonEntry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1, gen_random_uuid(), 'config', 'update', $2, $3, 'system', 'system', sha256('two-person'))`
)

// stmt is one statement of a transaction.
type stmt struct {
	sql  string
	args []any
}

// runTx runs the statements as conn's role in one transaction of tenant.
func runTx(conn *pgx.Conn, tenant string, stmts ...stmt) error {
	return inTenantTx(conn, tenant, func(tx pgx.Tx) error {
		for _, s := range stmts {
			if _, err := tx.Exec(context.Background(), s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func requestEntry(tenant, id string) stmt {
	return stmt{twoPersonEntry, []any{tenant, "access_change_request", id}}
}

func settingEntry(tenant string) stmt {
	return stmt{twoPersonEntry, []any{tenant, "tenant_setting", tenant}}
}

func mustRunTx(t *testing.T, what string, conn *pgx.Conn, tenant string, stmts ...stmt) {
	t.Helper()
	if err := runTx(conn, tenant, stmts...); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func twoPerson(t *testing.T, super *pgx.Conn, tenant string) string {
	t.Helper()
	return queryString(t, super, "SELECT access_two_person::text FROM tenants WHERE id = $1", tenant)
}

// guardFixture is tenants A and B, each with a requester (id = the tenant id)
// and an approver, the setting on for both.
func guardFixture(t *testing.T) (super, app *pgx.Conn) {
	t.Helper()
	migratedPlatform(t)
	super = superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	seedApprover(t, super, tenantA, approverA)
	seedApprover(t, super, tenantB, approverA)
	return super, asRole(t, "nava_app")
}

// Acceptance 7: nava_app turns the setting off only with a setting request of
// the same tenant, for false, approved in this transaction. Every refused
// case carries its tenant_setting entry, so only the guard can refuse it.
func TestTick1420GuardRefusesTurningOff(t *testing.T) {
	super, app := guardFixture(t)
	off := stmt{setTwoPerson, []any{tenantA, false}}
	const pending, turnsOn, earlier, acl, rejected, replayed = "01a25a38-0000-7000-8000-000000000101", "01a25a38-0000-7000-8000-000000000102",
		"01a25a38-0000-7000-8000-000000000103", "01a25a38-0000-7000-8000-000000000104", "01a25a38-0000-7000-8000-000000000105",
		"01a25a38-0000-7000-8000-000000000106"
	for _, id := range []string{pending, earlier, rejected, replayed} {
		mustRunTx(t, "file "+id, app, tenantA, stmt{fileSetting, []any{tenantA, id, false}}, requestEntry(tenantA, id))
	}
	mustRunTx(t, "file turnsOn", app, tenantA, stmt{fileSetting, []any{tenantA, turnsOn, true}}, requestEntry(tenantA, turnsOn))
	mustRunTx(t, "file acl", app, tenantA, stmt{fileACL, []any{tenantA, acl}}, requestEntry(tenantA, acl))
	for _, id := range []string{earlier, replayed} {
		mustRunTx(t, "approve "+id, app, tenantA, stmt{decide, []any{id, "approved", approverA, nil}}, requestEntry(tenantA, id))
	}

	for _, c := range []struct {
		name  string
		stmts []stmt
	}{
		{"only a pending request", nil},
		{"a request approved in an earlier transaction", nil},
		{"a request to turn the setting on, approved now", []stmt{{decide, []any{turnsOn, "approved", approverA, nil}}, requestEntry(tenantA, turnsOn)}},
		{"an acl request approved now", []stmt{{decide, []any{acl, "approved", approverA, 2}}, requestEntry(tenantA, acl)}},
		{"a request rejected now", []stmt{{decide, []any{rejected, "rejected", approverA, nil}}, requestEntry(tenantA, rejected)}},
		{"an old approval stamped again now", []stmt{{decide, []any{replayed, "approved", approverA, nil}}, requestEntry(tenantA, replayed)}},
	} {
		err := runTx(app, tenantA, append(slices.Clone(c.stmts), off, settingEntry(tenantA))...)
		wantSQLState(t, "turn off with "+c.name, err, "42501")
	}
	if got := twoPerson(t, super, tenantA); got != "true" {
		t.Errorf("A's setting after the refused updates = %s, want true", got)
	}
	// With no request at all (B has none), and with one of another tenant:
	// approved in this very transaction by the superuser, who sees both.
	err := runTx(app, tenantB, stmt{setTwoPerson, []any{tenantB, false}}, settingEntry(tenantB))
	wantSQLState(t, "turn off with no request", err, "42501")
	err = runTx(super, tenantB,
		stmt{decide, []any{pending, "approved", approverA, nil}}, requestEntry(tenantA, pending),
		stmt{"SET LOCAL ROLE nava_app", nil},
		stmt{setTwoPerson, []any{tenantB, false}}, settingEntry(tenantB))
	wantSQLState(t, "turn off with another tenant's request approved now", err, "42501")
	if got := twoPerson(t, super, tenantB); got != "true" {
		t.Errorf("B's setting after the refused updates = %s, want true", got)
	}
}

// Acceptance 7: approved in the same transaction and audited, it succeeds;
// on again needs no request; a change with no tenant_setting entry fails at
// COMMIT in either direction; a write that changes nothing needs neither.
func TestTick1420SettingChangesAreAudited(t *testing.T) {
	super, app := guardFixture(t)
	const first, second = "01a25a38-0000-7000-8000-000000000201", "01a25a38-0000-7000-8000-000000000202"
	for _, id := range []string{first, second} {
		mustRunTx(t, "file "+id, app, tenantA, stmt{fileSetting, []any{tenantA, id, false}}, requestEntry(tenantA, id))
	}
	missing := func(what string, err error) {
		t.Helper()
		if code, con := pgErrDetail(err); code != "23514" || con != "tenants_access_two_person_audit_commit_check" {
			t.Errorf("%s: %v (constraint %q), want 23514 on tenants_access_two_person_audit_commit_check", what, err, con)
		}
	}
	on, off := stmt{setTwoPerson, []any{tenantA, true}}, stmt{setTwoPerson, []any{tenantA, false}}
	approve := func(id string) []stmt {
		return []stmt{{decide, []any{id, "approved", approverA, nil}}, requestEntry(tenantA, id)}
	}

	missing("off, approved but with no tenant_setting entry", runTx(app, tenantA, append(approve(first), off)...))
	mustRunTx(t, "write the value it has", app, tenantA, on)
	mustRunTx(t, "off, approved and audited", app, tenantA, append(approve(first), off, settingEntry(tenantA))...)
	if got := twoPerson(t, super, tenantA); got != "false" {
		t.Errorf("setting after the approved change = %s, want false", got)
	}
	missing("on with no entry", runTx(app, tenantA, on))
	missing("on with an entry about another subject", runTx(app, tenantA, on, stmt{twoPersonEntry, []any{tenantA, "tenant_setting", approverA}}))
	mustRunTx(t, "on, audited, no request", app, tenantA, on, settingEntry(tenantA))
	if got := twoPerson(t, super, tenantA); got != "true" {
		t.Errorf("setting after turning it on = %s, want true", got)
	}
	// The used approval does not work a second time.
	wantSQLState(t, "off again on the first approval", runTx(app, tenantA, off, settingEntry(tenantA)), "42501")
	mustRunTx(t, "off again on a second approval", app, tenantA, append(approve(second), off, settingEntry(tenantA))...)
	// The other tenant settings on the row are not touched by either trigger.
	mustRunTx(t, "time_zone alone", app, tenantA, stmt{"UPDATE tenants SET time_zone = 'Asia/Kolkata' WHERE id = $1", []any{tenantA}})
}

// The operator path (nava-onboard two-person-off, TICK-1422) has no request
// and no tenant_setting entry: neither of TICK-1420's triggers refuses
// nava_onboard. TICK-1422's own check asks for its platform audit entry.
func TestTick1420OperatorPathStaysOpen(t *testing.T) {
	super, _ := guardFixture(t)
	ctx := t.Context()
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, s := range []stmt{
		{"SELECT set_config('app.tenant_id', $1, true)", []any{tenantA}},
		{"SET LOCAL ROLE nava_onboard", nil},
	} {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatalf("%s: %v", s.sql, err)
		}
	}
	tag, err := tx.Exec(ctx, setTwoPerson, tenantA, false)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("nava_onboard turns the setting off: %d rows, %v; want 1, nil", tag.RowsAffected(), err)
	}
	if err := platformtest.Tenant(ctx, tx, platformtest.Update, tenantA); err != nil {
		t.Fatal(err)
	}
	// Run the deferred checks now, as they would run at COMMIT.
	if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE"); err != nil {
		t.Errorf("deferred checks on nava_onboard's update: %v, want none to refuse", err)
	}
}

// An activation's state_change entry says nothing about the setting, so it
// does not satisfy the operator check.
func TestTick1420ActivationEntryIsNotTheOverride(t *testing.T) {
	super, _ := guardFixture(t)
	ctx := t.Context()
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, s := range []stmt{
		{"SELECT set_config('app.tenant_id', $1, true)", []any{tenantA}},
		{"SET LOCAL ROLE nava_onboard", nil},
	} {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatalf("%s: %v", s.sql, err)
		}
	}
	tag, err := tx.Exec(ctx, setTwoPerson, tenantA, false)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("nava_onboard turns the setting off: %d rows, %v; want 1, nil", tag.RowsAffected(), err)
	}
	if err := platformtest.Tenant(ctx, tx, platformtest.StateChange, tenantA); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	wantSQLState(t, "an activation entry alone", err, "23514")
}

// nava_app files a request as pending, now, and undecided: it may not name
// state, created_at or a decision column in an INSERT.
func TestTick1420FilingCannotPreApprove(t *testing.T) {
	_, app := guardFixture(t)
	const id = "01a25a38-0000-7000-8000-000000000301"
	for col, val := range map[string]string{
		"state": "'pending'", "created_at": "now() - interval '1 day'", "decided_by": "NULL", "decided_at": "NULL", "applied_version": "NULL",
	} {
		_, err := execIn(app, tenantA, `INSERT INTO access_change_request (tenant_id, id, kind, setting_value, requested_by, expires_at, `+col+`)
			VALUES ($1, $2, 'setting', false, $1, now() + interval '7 days', `+val+`)`, tenantA, id)
		wantSQLState(t, "insert naming "+col, err, "42501")
	}
}

// A decision is final and is stamped with its own transaction's time. Without
// this, code could stamp an old approval again and pass the guard.
func TestTick1420DecisionIsFinal(t *testing.T) {
	super, app := guardFixture(t)
	const id = "01a25a38-0000-7000-8000-000000000401"
	mustRunTx(t, "file", app, tenantA, stmt{fileSetting, []any{tenantA, id, false}}, requestEntry(tenantA, id))

	for _, at := range []string{"now() + interval '1 hour'", "now() - interval '1 hour'", "clock_timestamp()"} {
		err := runTx(app, tenantA, stmt{`UPDATE access_change_request SET state = 'approved', decided_by = $2, decided_at = ` + at + ` WHERE id = $1`,
			[]any{id, approverA}}, requestEntry(tenantA, id))
		wantSQLState(t, "approve with decided_at = "+at, err, "42501")
	}
	mustRunTx(t, "reject", app, tenantA, stmt{decide, []any{id, "rejected", approverA, nil}}, requestEntry(tenantA, id))
	for _, c := range []stmt{
		{decide, []any{id, "approved", approverA, nil}},
		{decide, []any{id, "rejected", approverA, nil}},
		{"UPDATE access_change_request SET state = 'pending', decided_by = NULL, decided_at = NULL WHERE id = $1", []any{id}},
	} {
		wantSQLState(t, "change a decided request", runTx(app, tenantA, c, requestEntry(tenantA, id)), "42501")
	}
	if got := queryString(t, super, "SELECT state FROM access_change_request WHERE id = $1", id); got != "rejected" {
		t.Errorf("state = %s, want rejected", got)
	}
}

// The migration goes down to the version before it and up again; down leaves
// none of its triggers, functions or CHECKs.
func TestTick1420GuardDownAndUp(t *testing.T) {
	m := freshCluster(t)
	migrateAll(t, m)
	super := superNava(t)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	state := func() string {
		return queryString(t, super, `SELECT
			(SELECT count(*) FROM pg_trigger WHERE tgname IN ('tenants_access_two_person_guard',
				'tenants_access_two_person_audit_commit_check', 'access_change_request_decide_once',
				'tenants_access_two_person_operator_audit_check', 'tenants_onboard_state_guard'))::text || '/' ||
			(SELECT count(*) FROM pg_proc WHERE proname IN ('tenants_access_two_person_guard',
				'tenants_setting_audit_commit_check', 'access_change_request_decide_once',
				'tenants_access_two_person_operator_audit_check', 'tenants_onboard_state_guard'))::text || '/' ||
			(SELECT count(*) FROM pg_constraint WHERE convalidated AND conname IN ('access_change_request_approver_check',
				'access_change_request_withdrawer_check'))::text || '/' ||
			(SELECT count(*) FROM pg_policy WHERE polname = 'tenants_onboard_two_person')::text`)
	}
	if got := state(); got != "5/5/2/1" {
		t.Fatalf("up: triggers/functions/checks/policies = %s, want 5/5/2/1", got)
	}
	if _, err := p.DownTo(t.Context(), beforeTwoPersonGuard); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := state(); got != "0/0/0/0" {
		t.Errorf("down: triggers/functions/checks/policies = %s, want 0/0/0/0", got)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := state(); got != "5/5/2/1" {
		t.Errorf("up again: triggers/functions/checks/policies = %s, want 5/5/2/1", got)
	}
}

// The commit check probes audit_log exactly as audit_commit_check does, and
// plans it per call (ADR-004-E3), so its cost does not depend on a plan
// cached while the partition was young.
func TestTick1420CommitCheckShape(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	if got := queryString(t, super, `SELECT proconfig::text FROM pg_proc WHERE proname = 'tenants_setting_audit_commit_check'`); !strings.Contains(got, "plan_cache_mode=force_custom_plan") {
		t.Errorf("proconfig = %s, want plan_cache_mode=force_custom_plan", got)
	}
	def := queryString(t, super, `SELECT pg_get_triggerdef(oid) FROM pg_trigger WHERE tgname = 'tenants_access_two_person_audit_commit_check'`)
	if !strings.Contains(def, "CREATE CONSTRAINT TRIGGER") || !strings.Contains(def, "DEFERRABLE INITIALLY DEFERRED") {
		t.Errorf("trigger = %q, want a deferred constraint trigger", def)
	}
}
