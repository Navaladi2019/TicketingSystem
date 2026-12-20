//go:build integration

package dbtest

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
)

// TICK-815 (S23 P8-10; ADR-007 D13, ADR-007-A1 D1-A1.7): the audit action
// read, and the commit check on embedding_client.

// readActionBefore is the version just before the audit action migrations
// (20261204100000, validated by 20261204100100).
const readActionBefore = 20261204099999

// readActionRow is the entry a 200 GET writes: config / read under the
// embedding_client subject, a version before and after, a content hash.
const readActionRow = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id,
	version_before, version_after, actor_system, source, content_sha256)
	VALUES ($1, gen_random_uuid(), 'config', 'read', 'embedding_client', gen_random_uuid(),
	        1, 1, 'system', 'user', sha256('ref'::bytea))`

// Before the migration the CHECK refuses read with 23514; after it, and its
// validate step, the CHECK accepts it; Down refuses while a read row exists.
func TestTick815ReadAction(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	ctx := context.Background()
	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, readActionBefore); err != nil {
		t.Fatalf("down with no read row: %v", err)
	}
	_, err = super.Exec(ctx, readActionRow, tenantA)
	if code, con := pgErrDetail(err); code != "23514" || con != "audit_log_action_check" {
		t.Fatalf("before: insert read: %v (constraint %q), want 23514 on audit_log_action_check", err, con)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if _, err := super.Exec(ctx, readActionRow, tenantA); err != nil {
		t.Fatalf("after: insert read: %v", err)
	}
	if got := queryString(t, super, actionCheckNotValidated); got != "" {
		t.Errorf("after: audit_log_action_check missing or not validated on: %s", got)
	}
	_, err = super.Exec(ctx, strings.Replace(readActionRow, "'read'", "'peek'", 1), tenantA)
	if code, con := pgErrDetail(err); code != "23514" || con != "audit_log_action_check" {
		t.Errorf("after: insert unregistered action: %v (constraint %q), want 23514", err, con)
	}
	if _, err := p.DownTo(ctx, readActionBefore); err == nil || !strings.Contains(err.Error(), "audit_log has read rows") {
		t.Fatalf("down with a read row: %v, want the guard's exception", err)
	}
	if got := queryString(t, super, `SELECT relforcerowsecurity::text FROM pg_class WHERE oid = 'audit_log'::regclass`); got != "true" {
		t.Errorf("after refused down: audit_log FORCE ROW LEVEL SECURITY = %s, want true", got)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up after refused down: %v", err)
	}
}

// With the trigger attached, a write of embedding_client with no audit entry
// of the same transaction fails at COMMIT with 23514 from
// embedding_client_audit_commit_check; a write with its entry commits; a
// write that touches no audited column needs none.
func TestTick815CommitCheck(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedPipeline(t, super, tenantA)
	registerClientAudited(t, super, "shared", embedding.KindBrowser)
	app := asRole(t, "nava_app")
	const entry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after,
		actor_principal_id, source, content_sha256)
		SELECT tenant_id, gen_random_uuid(), 'config', 'create', 'embedding_client', id, 1, created_by, 'user', sha256('x'::bytea)
		FROM embedding_client WHERE client_id = 'shared'`

	_, err := execIn(app, tenantA, enableClient, tenantA, "shared", "0.5", tenantA)
	if code, con := pgErrDetail(err); code != "23514" || con != "embedding_client_audit_commit_check" {
		t.Fatalf("insert without an entry: %v (constraint %q), want 23514 from embedding_client_audit_commit_check", err, con)
	}
	if n := queryString(t, super, "SELECT count(*)::text FROM embedding_client"); n != "0" {
		t.Fatalf("rows after the refused insert = %s, want 0", n)
	}
	err = inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), enableClient, tenantA, "shared", "0.5", tenantA); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), entry)
		return err
	})
	if err != nil {
		t.Fatalf("insert with its entry: %v", err)
	}
	_, err = execIn(app, tenantA, "UPDATE embedding_client SET state = 'disabled', version = version + 1, updated_at = now() WHERE client_id = 'shared'")
	if code, con := pgErrDetail(err); code != "23514" || con != "embedding_client_audit_commit_check" {
		t.Errorf("update without an entry: %v (constraint %q), want 23514", err, con)
	}
}
