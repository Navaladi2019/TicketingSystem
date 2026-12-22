package externalaccess

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// loadSQL reads the settings of the tenant the transaction runs as. The
// table has at most one row per tenant, and its row-level security is
// enabled and forced (external_access_settings_select), so the one row
// nava_app sees is its own tenant's, and none with no tenant set.
const loadSQL = `SELECT doc FROM external_access_settings`

// Load reads the outside-access settings of the tenant tx runs as
// (tenancy.InTenantTx), exactly as stored: Enabled and every listed type,
// also while access is off, so the publish checks (Check) keep applying. No
// row is the zero Settings. It is never cached: an outside user's request
// reads it every time, so switching access off holds from the next request.
// A request that serves an outside user asks ExposedTypes or Type, never
// Types, which ignores Enabled.
func Load(ctx context.Context, tx pgx.Tx) (Settings, error) {
	var doc []byte
	switch err := tx.QueryRow(ctx, loadSQL).Scan(&doc); {
	case errors.Is(err, pgx.ErrNoRows):
		return Settings{}, nil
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
