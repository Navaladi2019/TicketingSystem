//go:build integration

package dbtest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// TICK-1292 (security review): planner statistics on records are sampled
// (entity_definition_id, assignment_group_id) pairs, and the
// (tenant_id, entity_definition_id, assignment_group_id) triples, and the
// per-column statistics store each column's common values, so a runtime role
// that could read them would see other tenants' ids and group sizes without
// reading a row. This test plants tenant B's data, analyses it, and checks
// that no runtime role can read any of it: pg_stats, pg_stats_ext and
// pg_stats_ext_exprs return no records rows, and the catalogues behind them
// refuse SELECT. A superuser read of the same view is the control: it must see
// tenant B, or the test proves nothing.
func TestTICK1292RecordsStatisticsHiddenFromRuntimeRoles(t *testing.T) {
	m := migratedCluster(t)
	super := superNava(t)
	ctx := context.Background()

	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	const groupB = "0190a000-0000-7000-8000-0000000012bb"
	for _, s := range []string{
		"SET LOCAL session_replication_role = replica",
		fmt.Sprintf(`INSERT INTO records (tenant_id, id, entity_definition_id, schema_version, number, state, assignment_group_id, created_by, updated_at)
			SELECT '%[1]s', md5('b/' || g)::uuid, '%[1]s', 1, 'TCK' || lpad(g::text, 7, '0'), 'new',
			       CASE WHEN g %% 4 = 0 THEN '%[2]s'::uuid END, '%[1]s', now() - g * interval '1 minute'
			FROM generate_series(1, 2000) g`, tenantB, groupB),
		"ANALYZE records",
	} {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}

	// Control: the statistic exists and holds tenant B's group.
	var control string
	if err := tx.QueryRow(ctx, `SELECT coalesce(string_agg(array_to_string(most_common_vals, ','), ';'), '')
		FROM pg_stats_ext WHERE tablename = 'records' AND statistics_name = 'records_acl_group_mcv'`).Scan(&control); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(control, groupB) {
		t.Fatalf("superuser pg_stats_ext for records_acl_group_mcv = %q, want it to hold tenant B's group %s (the control failed, so the checks below prove nothing)", control, groupB)
	}

	for _, role := range runtimeRoles(m) {
		t.Run(role, func(t *testing.T) {
			if _, err := tx.Exec(ctx, "SAVEPOINT r"); err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT r") }()
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+ident(role)); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantA); err != nil {
				t.Fatal(err)
			}
			for _, view := range []string{"pg_stats", "pg_stats_ext", "pg_stats_ext_exprs"} {
				var n int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM pg_catalog."+view+" WHERE tablename = 'records'").Scan(&n); err != nil {
					t.Fatalf("%s as %s: %v", view, role, err)
				}
				if n != 0 {
					t.Errorf("%s as %s returns %d rows for records, want 0: the role reads cross-tenant sampled values", view, role, n)
				}
			}
			for _, cat := range []string{"pg_statistic", "pg_statistic_ext_data"} {
				if _, err := tx.Exec(ctx, "SAVEPOINT c"); err != nil {
					t.Fatal(err)
				}
				_, err := tx.Exec(ctx, "SELECT 1 FROM pg_catalog."+cat+" LIMIT 1")
				var pgErr *pgconn.PgError
				if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
					t.Errorf("SELECT from %s as %s: err = %v, want permission denied (42501)", cat, role, err)
				}
				if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT c"); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
