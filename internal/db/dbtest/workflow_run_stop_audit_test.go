//go:build integration

package dbtest

import (
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// TICK-1958 (S89 P24-05; ADR-024 D11): the audit values workflow_run and stop,
// in two migrations: the CHECKs, and their validation.

const (
	stopAuditMigration         = "20261230030000_workflow_run_stop_audit_checks.sql"
	stopAuditValidateMigration = "20261230030100_workflow_run_stop_audit_checks_validate.sql"

	insertStopEntry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1, gen_random_uuid(), 'record', $2, $3, $1, 'x', 'system', sha256('x'))`
)

// The two values are accepted, near misses are not, and both CHECKs are
// validated. TestP510bSubjectTypesMirrorRegistry compares the lists whole.
func TestTICK1958AuditValues(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	for _, c := range []struct{ action, subject, con string }{
		{"stop", "workflow_run", ""},
		{"stopped", "workflow_run", "audit_log_action_check"},
		{"stop", "workflow_runs", "audit_log_subject_type_check"},
	} {
		err := inRollback(super, insertStopEntry, tenantA, c.action, c.subject)
		if c.con != "" {
			wantRefusal(t, c.action+" on "+c.subject, err, "23514", c.con)
		} else if err != nil {
			t.Errorf("%s on %s: %v, want accepted", c.action, c.subject, err)
		}
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_constraint
		WHERE NOT convalidated AND conrelid = 'audit_log'::regclass`); got != "0" {
		t.Errorf("%s constraints of audit_log not validated", got)
	}
}

// Down is refused while an entry has one of the values, even without the other.
// The entries of S80's values, which the older CHECKs have too, don't stop it.
// Down restores the schema, and up again gives the same.
func TestTICK1958AuditValuesUpDownUp(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, stopAuditMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	exec(t, super, insertStopEntry, tenantA, "run", "action_run")
	exec(t, super, insertStopEntry, tenantA, "publish", "entity_actions")
	schema := func() string { return strings.Join(publicSchema(t, super), "\n") }
	var before int64
	if err := super.QueryRow(t.Context(), "SELECT max(version_id) FROM goose_db_version").Scan(&before); err != nil {
		t.Fatal(err)
	}
	old := schema()

	fsys := migrationsThrough(t, stopAuditValidateMigration)
	if _, err := migrateFS(t, m, fsys); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	upgraded := schema()
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), fsys,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range [][2]string{{"stop", "record"}, {"update", "workflow_run"}} {
		exec(t, super, insertStopEntry, tenantA, c[0], c[1])
		if _, err := p.DownTo(t.Context(), before); err == nil || !strings.Contains(err.Error(), "audit_log has workflow_run or stop rows") || sqlState(err) != "55006" {
			t.Errorf("down with %s on %s: %v, want 55006", c[0], c[1], err)
		}
		if _, err := migrateFS(t, m, fsys); err != nil {
			t.Fatalf("up after the refused down: %v", err)
		}
		// FORCE ROW LEVEL SECURITY, which Down lifts to read, is in it.
		if got := schema(); got != upgraded {
			t.Errorf("schema after a refused down and up again:\n%s\nwant\n%s", got, upgraded)
		}
		exec(t, super, "SET session_replication_role = replica")
		exec(t, super, "DELETE FROM audit_log WHERE subject_type = 'workflow_run' OR action = 'stop'")
		exec(t, super, "RESET session_replication_role")
	}

	if _, err := p.DownTo(t.Context(), before); err != nil {
		t.Fatalf("down: %v", err)
	}
	// Down leaves the two checks unvalidated, as the older downs do.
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
