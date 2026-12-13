package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// policyReader is the part of authz.MaskSource the mask check needs.
type policyReader interface {
	Policy(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (*authz.Policy, error)
}

// DecideTransition is the one decision behind both halves of the transitions
// routes (ADR-007-A2), so the list and the write cannot disagree: it reports
// whether actor may move a record, whose stored row is before, into the state
// to. The caller has already checked that actor may read before; this is the
// rest of the formula:
//
//	the edge before.State -> to is published in def  AND
//	( write(before) AND write(after)  OR  a transition rule holds for (before, to) )  AND
//	the caller may read and write the state property under the field masks
//
// after is before with its state set to to: the state is the only column a
// transition changes, so a write grant that lists its fields (ADR-010-A7)
// grants the move only when it lists the state property; a transition rule
// has no fields and is not asked. The edge is always checked against def, so a stored
// rule whose target is a state the model no longer reaches grants nothing. A
// refusal is false with a nil error; an error means it could not decide, and
// an authorizer that cannot check transition rules grants only through write
// (fail closed).
func DecideTransition(ctx context.Context, tx pgx.Tx, a authz.Authorizer, actor identity.Principal, entity string, def *metadata.Compiled, before authz.Row, to string) (bool, error) {
	if to == "" || to == before.State || !def.AllowsTransition(before.State, to) {
		return false, nil
	}
	// Masks still apply (ADR-007-A2): a caller who may not read and write the
	// state property gets no move, and the list shows none. An authorizer that
	// cannot give the policy grants nothing (fail closed).
	ms, ok := a.(policyReader)
	if !ok {
		return false, nil
	}
	pol, err := ms.Policy(ctx, tx, actor, entity)
	switch {
	case errors.Is(err, authz.ErrNotVisible):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("pipeline: %w", err)
	}
	prop := def.StateProperty()
	if !authz.Readable(pol, actor, prop) || !authz.Writable(pol, actor, prop) {
		return false, nil
	}
	after := before
	after.State = to
	err = a.CanWrite(ctx, tx, actor, entity, &before, &after, []string{prop})
	var nw *authz.ErrFieldNotWritable
	switch {
	case err == nil:
		return true, nil
	case !errors.Is(err, authz.ErrForbidden) && !errors.As(err, &nw):
		return false, fmt.Errorf("pipeline: %w", err)
	}
	tc, ok := a.(authz.TransitionChecker)
	if !ok {
		return false, nil
	}
	switch err := tc.CanTransition(ctx, tx, actor, entity, before, to); {
	case err == nil:
		return true, nil
	case errors.Is(err, authz.ErrForbidden):
		return false, nil
	default:
		return false, fmt.Errorf("pipeline: %w", err)
	}
}
