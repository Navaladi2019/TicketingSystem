// Package appinstall is about the apps and AI agents that tenants have
// installed (app_installation; ADR-025, ADR-007-E4).
package appinstall

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Lock takes the tenant's installation lock until tx ends (ADR-025 D15). An
// install and every write of an AI model or its key take it before they read
// the two-person setting, the installations or the model: whoever waited then
// sees what the other one committed (ADR-007-E4, E4-6).
func Lock(ctx context.Context, tx pgx.Tx) error {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('app_installation:' || $1::text, 0))`, tenant); err != nil {
		return fmt.Errorf("appinstall: lock the tenant's installations: %w", err)
	}
	return nil
}

// AgentLocksModel reports whether one administrator alone may not change where
// the tenant's ticket text goes (ADR-007-E4, E4-6): the two-person rule is on,
// and an AI agent is installed, a switched-off one included. Who then writes
// calls Lock first, in the same transaction.
func AgentLocksModel(ctx context.Context, tx pgx.Tx) (bool, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return false, err
	}
	var locked bool
	if err := tx.QueryRow(ctx, `
SELECT t.access_two_person AND EXISTS (
    SELECT 1 FROM app_installation i WHERE i.tenant_id = t.id AND i.kind = 'agent' AND i.state <> 'uninstalled')
FROM tenants t WHERE t.id = $1`, tenant).Scan(&locked); err != nil {
		return false, fmt.Errorf("appinstall: read the tenant's agents: %w", err)
	}
	return locked, nil
}
