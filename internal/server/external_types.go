package server

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// exposedType answers an outside user's request for an entity type the
// tenant does not expose to outside users, or for any type while outside
// access is off, exactly as one for a type that does not exist:
// entitytypes.ErrNotFound (ADR-017 D9, TICK-1514). It reads the settings in
// tx on every request (never cached). Any other caller passes.
func exposedType(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) error {
	if p.Kind != identity.PrincipalKindExternal {
		return nil
	}
	s, err := externalaccess.Load(ctx, tx)
	if err != nil {
		return fmt.Errorf("server: %w", err)
	}
	if _, ok := s.Type(entity); !ok {
		return entitytypes.ErrNotFound
	}
	return nil
}

// currentType is h.store.Current behind exposedType: every handler an outside
// user may call resolves its entity type here, so an unlisted type fails at
// the same step, with the same error, as an unknown one.
func (h *handlers) currentType(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (*metadata.Compiled, int, error) {
	def, version, err := h.store.Current(ctx, tx, entity)
	if err != nil {
		return nil, 0, err
	}
	if err := exposedType(ctx, tx, p, entity); err != nil {
		return nil, 0, err
	}
	return def, version, nil
}
