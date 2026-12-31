package server

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// outsideCreatesPerHour is how many tickets one outside user may raise in any
// hour (ADR-017 D18, RFC-039 section 7), per replica.
const outsideCreatesPerHour = 10

// outsideCaller keys a limit on one outside user.
type outsideCaller struct{ tenant, principal uuid.UUID }

// tooManyTicketsError refuses an outside user's ticket, or a claim of a
// guest's, over the hourly limit.
type tooManyTicketsError struct{ after time.Duration }

func (e *tooManyTicketsError) Error() string {
	return "server: outside user over an hourly limit"
}

// takeTicket counts one ticket for an outside caller, or refuses it over the
// limit. The caller calls undo when the ticket is not raised after all.
// Anyone else is not counted.
func (h *handlers) takeTicket(p identity.Principal) (undo func(), err error) {
	if h.outsideCreates == nil || p.Kind != identity.PrincipalKindExternal {
		return func() {}, nil
	}
	d, undo := h.outsideCreates.Take(outsideCaller{p.TenantID, p.PrincipalID})
	if !d.Allowed {
		return nil, &problemError{problem.RateLimited, nil, &tooManyTicketsError{d.RetryAfter}}
	}
	return undo, nil
}

// generalRule is the rule of the one field error that stands for every field
// an outside user may not know of.
const generalRule = "refused"

// outsideRefusal is err as p may see it. For an outside user it drops the
// pointers to fields they may neither read nor write (ADR-017 D9), and the
// scope of a full number space, which can hold such a field's value. Staff
// get err itself.
//
// The write's transaction has ended, so the policy is read in one of its own.
// If that fails, every field counts as hidden.
func (h *handlers) outsideRefusal(ctx context.Context, p identity.Principal, entity string, err error) error {
	pe := (*problemError)(nil)
	if p.Kind != identity.PrincipalKindExternal || !errors.As(err, &pe) || len(pe.fields) == 0 {
		return err
	}
	var pol *authz.Policy
	if h.pool != nil && h.acl != nil {
		perr := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
			pol, err = h.policy(ctx, tx, p, entity)
			return err
		})
		if perr != nil {
			pol = nil
			h.log.WarnContext(ctx, "policy for an outside user's refusal not read; every field hidden", slog.Any("error", perr))
		}
	}
	return &problemError{pe.code, outsideFields(pe.fields, func(prop string) bool {
		return pol != nil && (authz.Readable(pol, p, prop) || authz.Writable(pol, p, prop))
	}), pe.err}
}

// outsideFields keeps the errors on fields known to the caller and on the
// request itself, and puts one general error in place of all the others.
func outsideFields(fields []problem.FieldError, known func(prop string) bool) []problem.FieldError {
	var out []problem.FieldError
	hidden := false
	for _, f := range fields {
		if rest, ok := strings.CutPrefix(f.Pointer, "/data/"); ok {
			prop, _, _ := strings.Cut(rest, "/")
			if !known(strings.ReplaceAll(strings.ReplaceAll(prop, "~1", "/"), "~0", "~")) {
				hidden = true
				continue
			}
		}
		if strings.HasPrefix(f.Rule, "scope:") {
			f.Rule = "scope"
		}
		out = append(out, f)
	}
	if hidden {
		out = append(out, invalid("/data", generalRule))
	}
	return out
}
