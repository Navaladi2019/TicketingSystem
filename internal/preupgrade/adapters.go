package preupgrade

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Connector is a tenant's stored connector version that the new release lacks.
type Connector struct {
	TenantID uuid.UUID
	Key      string
	Version  int
}

func (c Connector) String() string {
	return fmt.Sprintf("tenant %s connector %s version %d", c.TenantID, c.Key, c.Version)
}

// StoredConnectors lists every tenant_adapter row, of every tenant, whose
// version has does not know (TICK-1667, ADR-023 D17): after the upgrade that
// tenant's connector would answer only errors. A connector that is off counts
// too. q must be the bootstrap superuser's, as for StoredMarkers. A database
// with no tenant_adapter table has nothing to list.
func StoredConnectors(ctx context.Context, q Querier, has func(key string, version int) bool) ([]Connector, error) {
	var exists bool
	if err := q.QueryRow(ctx, "SELECT to_regclass('public.tenant_adapter') IS NOT NULL").Scan(&exists); err != nil {
		return nil, fmt.Errorf("preupgrade: look for tenant_adapter: %w", err)
	}
	if !exists {
		return nil, nil
	}
	// As in StoredMarkers: an error, not an empty read, for a role that
	// row-level security filters.
	if _, err := q.Exec(ctx, "SET row_security = off"); err != nil {
		return nil, fmt.Errorf("preupgrade: SET row_security: %w", err)
	}
	rows, err := q.Query(ctx, "SELECT tenant_id, adapter_key, adapter_version FROM tenant_adapter ORDER BY tenant_id, adapter_key")
	if err != nil {
		return nil, fmt.Errorf("preupgrade: read stored connectors: %w", err)
	}
	var out []Connector
	var c Connector
	if _, err := pgx.ForEachRow(rows, []any{&c.TenantID, &c.Key, &c.Version}, func() error {
		if !has(c.Key, c.Version) {
			out = append(out, c)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("preupgrade: read stored connectors: %w", err)
	}
	return out, nil
}
