//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/db"
)

// TICK-1946 (ADR-024 D7): the rollout books one check for a tenant with a
// workflow definition, none for a tenant without, and nothing on a second run;
// it leaves no policy behind.
func TestRunCheckRolloutBooksOneCheckPerTenantWithWorkflows(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	if err := pgx.BeginFunc(context.Background(), super, func(tx pgx.Tx) error {
		// The definition's own references and audit entry do not matter here.
		if _, err := tx.Exec(context.Background(), "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version)
			SELECT $1, gen_random_uuid(), k, gen_random_uuid(), 1 FROM unnest(ARRAY['one', 'two']) k`, tenantA)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Both runs in one transaction, so in one hour.
	b, err := fs.ReadFile(db.Migrations(), "20261230020300_run_check_rollout.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, ok := strings.Cut(string(b), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	var notices []string
	cfg := roleConfig(t, "nava_migrator", "nava")
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { notices = append(notices, n.Message) }
	if err := pgx.BeginFunc(context.Background(), connect(t, cfg), func(tx pgx.Tx) error {
		for range 2 {
			if _, err := tx.Exec(context.Background(), up); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"run_check_rollout booked=1", "run_check_rollout booked=0"}; !slices.Equal(notices, want) {
		t.Errorf("notices %q, want %q", notices, want)
	}
	if got := queryString(t, super, `SELECT coalesce(string_agg(tenant_id::text || ' ' || kind_version || ' ' || payload::text || ' ' ||
			(target_key = 'run.check:' || id)::text || ' ' || (causation_id = id)::text || ' ' || causation_depth || ' ' || target_seq || ' ' ||
			(dedupe_key = 'run.check:' || extract(epoch FROM date_trunc('hour', available_at, 'UTC'))::bigint)::text, ';'), '')
		FROM outbox WHERE kind = 'run.check'`); got != tenantA+" 1 {} true true 0 0 true" {
		t.Errorf("run.check rows: %q", got)
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_policy WHERE 'nava_migrator'::regrole = ANY (polroles)`); got != "0" {
		t.Errorf("nava_migrator policies left: %s", got)
	}
}
