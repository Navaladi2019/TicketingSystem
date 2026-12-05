//go:build integration

package dbtest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
)

// execTenant runs sql in its own transaction on conn with the tenant
// platform entry for key (ADR-004-A3), and commits; it fails the test on
// error. conn must be able to SET ROLE nava_onboard (the bootstrap
// superuser, or a nava_onboard session).
func execTenant(t *testing.T, conn *pgx.Conn, action string, key any, sql string, args ...any) {
	t.Helper()
	if _, err := platformtest.ExecTenant(context.Background(), conn, action, key, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// execTenants is execTenant for a statement that writes several tenants'
// rows: one entry per key.
func execTenants(t *testing.T, conn *pgx.Conn, action string, keys []any, sql string, args ...any) {
	t.Helper()
	if _, err := platformtest.ExecTenants(context.Background(), conn, action, keys, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// onboardExecTenant is execIn with the tenant platform entry for key
// written in the same transaction after sql succeeds (ADR-004-A3), so a
// write that commits as nava_onboard carries its entry. conn is a
// nava_onboard session (or the superuser). The statement's own error is
// returned unchanged. A statement that changed no row writes no entry
// (the A3-14 rows-changed rule).
func onboardExecTenant(conn *pgx.Conn, tenant, action string, key any, sql string, args ...any) (int64, error) {
	var n int64
	err := inTenantTx(conn, tenant, func(tx pgx.Tx) error {
		tag, err := tx.Exec(context.Background(), sql, args...)
		n = tag.RowsAffected()
		if err != nil || n == 0 {
			// A3-14: a statement that changed no row needs, and gets, no entry.
			return err
		}
		return platformtest.Tenant(context.Background(), tx, action, key)
	})
	return n, err
}
