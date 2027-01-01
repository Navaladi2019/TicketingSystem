//go:build integration

package dbtest

import (
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// TICK-1968 (ADR-024 D9): the audit action retry, in two migrations: the CHECK,
// and its validation.

const (
	retryAuditMigration         = "20261231020000_workflow_run_retry_audit_check.sql"
	retryAuditValidateMigration = "20261231020100_workflow_run_retry_audit_check_validate.sql"
)

// The action is accepted, a near miss is not, and the CHECK is validated.
// TestP510bSubjectTypesMirrorRegistry compares the list whole.
func TestTICK1968AuditAction(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	if err := inRollback(super, insertStopEntry, tenantA, "retry", "workflow_run"); err != nil {
		t.Errorf("retry on workflow_run: %v, want accepted", err)
	}
	wantRefusal(t, "retried on workflow_run", inRollback(super, insertStopEntry, tenantA, "retried", "workflow_run"), "23514", "audit_log_action_check")
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_constraint
		WHERE NOT convalidated AND conrelid = 'audit_log'::regclass`); got != "0" {
		t.Errorf("%s constraints of audit_log not validated", got)
	}
}

// Down is refused while a retry entry exists, and not by a stop. Down restores
// the schema, and up again gives the same.
func TestTICK1968AuditActionUpDownUp(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, retryAuditMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	exec(t, super, insertStopEntry, tenantA, "stop", "workflow_run")
	schema := func() string { return strings.Join(publicSchema(t, super), "\n") }
	var before int64
	if err := super.QueryRow(t.Context(), "SELECT max(version_id) FROM goose_db_version").Scan(&before); err != nil {
		t.Fatal(err)
	}
	old := schema()

	fsys := migrationsThrough(t, retryAuditValidateMigration)
	if _, err := migrateFS(t, m, fsys); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	upgraded := schema()
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), fsys,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}

	exec(t, super, insertStopEntry, tenantA, "retry", "workflow_run")
	if _, err := p.DownTo(t.Context(), before); err == nil || !strings.Contains(err.Error(), "audit_log has retry rows") || sqlState(err) != "55006" {
		t.Errorf("down with a retry entry: %v, want 55006", err)
	}
	if _, err := migrateFS(t, m, fsys); err != nil {
		t.Fatalf("up after the refused down: %v", err)
	}
	// FORCE ROW LEVEL SECURITY, which Down lifts to read, is in it.
	if got := schema(); got != upgraded {
		t.Errorf("schema after a refused down and up again:\n%s\nwant\n%s", got, upgraded)
	}
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, "DELETE FROM audit_log WHERE action = 'retry'")
	exec(t, super, "RESET session_replication_role")

	if _, err := p.DownTo(t.Context(), before); err != nil {
		t.Fatalf("down: %v", err)
	}
	// Down leaves the check unvalidated, as the older downs do.
	unvalidated := strings.NewReplacer("_check t CHECK", "_check CHECK", "_check f CHECK", "_check CHECK", " NOT VALID", "")
	if got := schema(); unvalidated.Replace(got) != unvalidated.Replace(old) {
		t.Errorf("schema after down:\n%s\nwant\n%s", got, old)
	}
	if _, err := migrateFS(t, m, fsys); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := schema(); got != upgraded {
		t.Errorf("schema after up again:\n%s\nwant\n%s", got, upgraded)
	}
}
