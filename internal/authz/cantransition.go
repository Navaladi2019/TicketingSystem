package authz

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TransitionChecker is the transition-rule check (ADR-010-A6, ADR-007-A2):
// CanTransition returns nil when a transition rule lets p move r, the row
// before the change, into the state to, ErrForbidden when none does, and a
// wrapped error when it could not decide. It checks the policy only: that the
// state model has the edge, and that p may read r, are the caller's. It is
// separate from Authorizer so the A1 interface keeps its shape.
type TransitionChecker interface {
	CanTransition(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, before Row, to string) error
}

var _ TransitionChecker = ACL{}

// CanTransition implements TransitionChecker. A principal of another tenant
// is refused, and an org-unit binding is resolved against the row, as
// CanWrite does.
func (a ACL) CanTransition(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, before Row, to string) error {
	pol, err := a.policy(ctx, tx, p, entity)
	if errors.Is(err, errOtherTenant) || errors.Is(err, errTypeHidden) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if pol, err = ResolveUnder(ctx, tx, pol, p, before); err != nil {
		return err
	}
	if _, _, ok := AllowsTo(pol, p, before, to); !ok {
		return ErrForbidden
	}
	return nil
}
