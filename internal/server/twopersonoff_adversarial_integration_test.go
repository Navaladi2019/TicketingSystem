//go:build integration

// TICK-1422 security review: nava_onboard holds UPDATE on both tenants.state
// and tenants.access_two_person, and permissive policies combine with OR. No
// statement shape may carry an active tenant's state, or another tenant's row.

package server_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

func TestTick1422OnboardCannotCarryStateWithTheOverride(t *testing.T) {
	e := &tpEnv{etEnv: newPatchEnv(t)}
	pool := roleLoginPool(t, "nava_onboard", 2)
	const row = "SELECT state || '/' || access_two_person FROM tenants WHERE id = $1"
	// Each names state, so tenants_state_transition refuses it (ADR-016 D3).
	for name, sql := range map[string]string{
		// platform-entry: refused (42501)
		"state back, with the setting": "UPDATE tenants SET access_two_person = false, state = 'provisioning' WHERE id = $1",
		// platform-entry: refused (42501)
		"setting after state": "UPDATE tenants SET state = 'provisioning', access_two_person = false WHERE id = $1",
		// platform-entry: refused (42501)
		"state unchanged, with the setting": "UPDATE tenants SET state = 'active', access_two_person = false WHERE id = $1",
		// platform-entry: refused (42501)
		"state from itself": "UPDATE tenants SET state = state WHERE id = $1",
		// platform-entry: refused (42501)
		"merge": "MERGE INTO tenants t USING (SELECT $1::uuid AS id) s ON t.id = s.id " +
			"WHEN MATCHED THEN UPDATE SET state = 'provisioning', access_two_person = false",
		// platform-entry: refused (42501)
		"upsert": "INSERT INTO tenants (id, state) VALUES ($1, 'provisioning') " +
			"ON CONFLICT (id) DO UPDATE SET state = 'provisioning', access_two_person = false",
	} {
		t.Run(name, func(t *testing.T) {
			e.setTwoPerson(t, e.a.id, true)
			err := tenancy.InTenantTx(t.Context(), pool, e.a.id, func(tx pgx.Tx) error {
				if err := platformtest.Tenant(t.Context(), tx, "update", e.a.id); err != nil {
					return err
				}
				_, err := tx.Exec(t.Context(), sql, e.a.id)
				return err
			})
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || pg.Code != "42501" {
				t.Errorf("error = %v, want 42501", err)
			}
			var got string
			if err := e.super.QueryRow(context.Background(), row, e.a.id).Scan(&got); err != nil || got != "active/true" {
				t.Errorf("tenant A = %q, %v; want active/true", got, err)
			}
		})
	}

	// Tenant B by id, from a transaction of tenant A.
	e.setTwoPerson(t, e.b.id, true)
	if err := tenancy.InTenantTx(t.Context(), pool, e.a.id, func(tx pgx.Tx) error {
		// platform-entry: refused (0 rows)
		tag, err := tx.Exec(t.Context(), "UPDATE tenants SET access_two_person = false WHERE id = $1", e.b.id)
		if err == nil && tag.RowsAffected() != 0 {
			t.Errorf("tenant B: %d rows, want 0", tag.RowsAffected())
		}
		return err
	}); err != nil {
		t.Error(err)
	}
}
