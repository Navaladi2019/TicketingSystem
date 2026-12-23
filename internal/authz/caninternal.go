package authz

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// InternalChecker is the work-note check (D-3-22, D-3-23): CanInternal returns
// nil when p holds the internal op on r, ErrForbidden when it does not (no
// rule grants it: fail closed), and a wrapped error when it could not decide.
// It is separate from Authorizer so the A1 interface keeps its shape.
type InternalChecker interface {
	CanInternal(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, r Row) error
}

var _ InternalChecker = ACL{}

// CanInternal implements InternalChecker.
func (a ACL) CanInternal(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, r Row) error {
	// ADR-017-E1 E1-6: an outside user reads and writes public comments
	// only, whatever a policy grants.
	if p.Kind == identity.PrincipalKindExternal {
		return ErrForbidden
	}
	pol, err := a.policy(ctx, tx, p, entity)
	if errors.Is(err, errOtherTenant) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if pol, err = ResolveUnder(ctx, tx, pol, p, r); err != nil {
		return err
	}
	if _, _, ok := Allows(pol, p, OpInternal, r); !ok {
		return ErrForbidden
	}
	return nil
}
