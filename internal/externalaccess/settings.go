package externalaccess

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// loadSQL reads one tenant's settings. The table has at most one row per
// tenant. The tenant filter is explicit, and row-level security (enabled and
// forced, external_access_settings_select) holds it too: a wrong id still
// reads no other tenant's row.
const loadSQL = `SELECT doc FROM external_access_settings WHERE tenant_id = $1`

// Load reads the outside-access settings of the tenant tx runs as
// (tenancy.InTenantTx), exactly as stored: Enabled and every listed type,
// also while access is off, so the publish checks (Check) keep applying. No
// row is ParseSettings of nothing: all off. It is never cached: an outside user's request
// reads it every time, so switching access off holds from the next request.
// A request that serves an outside user asks ExposedTypes or Type, never
// Types, which ignores Enabled.
//
// The tenant is the transaction's own (tenancy.TenantOf), passed as the
// filter; a transaction with no tenant set is an error, never "no settings".
func Load(ctx context.Context, tx pgx.Tx) (Settings, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return Settings{}, fmt.Errorf("externalaccess: %w", err)
	}
	var doc []byte
	switch err := tx.QueryRow(ctx, loadSQL, tenant).Scan(&doc); {
	case errors.Is(err, pgx.ErrNoRows):
		return ParseSettings(nil)
	case err != nil:
		return Settings{}, fmt.Errorf("externalaccess: read settings: %w", err)
	}
	return ParseSettings(doc)
}

// ExposedTypes lists, sorted, the entity types outside users may reach: none
// when access is off or there is no row, else every listed type.
func (s Settings) ExposedTypes() []string {
	if !s.Enabled {
		return []string{}
	}
	out := make([]string, 0, len(s.Types))
	for k := range s.Types {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Type returns the entry of the entity type key and true when outside users
// may reach that type now, and false when access is off or the type is not
// listed. A type it refuses answers outside users as one that does not exist
// (ADR-017 D9).
func (s Settings) Type(key string) (TypeSettings, bool) {
	if !s.Enabled {
		return TypeSettings{}, false
	}
	ts, ok := s.Types[key]
	return ts, ok
}
