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
