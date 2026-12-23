package server

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"unicode/utf8"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// abandonPattern is the mux pattern of abandonTenant.
const abandonPattern = "POST " + baseURL + "/api/v1/operator/tenants/{tenant}/abandon"

// maxConfirmDomain is the longest confirm_domain, in characters: a domain
// name's limit.
const maxConfirmDomain = 253

// Abandoner cancels a failed setup (onboard.Abandoner).
type Abandoner interface {
	Abandon(ctx context.Context, r onboard.AbandonRequest) (stateVersion int64, err error)
}

// WithOperatorAbandon turns POST /api/v1/operator/tenants/{tenant}/abandon on
// (ADR-018 D2). Without it the route answers 501.
func WithOperatorAbandon(a Abandoner) Option { return func(o *options) { o.abandoner = a } }

// abandonReasons are the reason codes of a cancel (ADR-018 D2).
func abandonReasons() []string {
	return []string{"wrong_details", "customer_withdrew", "duplicate", "other"}
}

// abandonInvalid is a 422 invalid_abandon_request at pointer. No request value
// is echoed.
func abandonInvalid(pointer, rule string) *problemError {
	return &problemError{problem.InvalidAbandonRequest, []problem.FieldError{invalid(pointer, rule)}, errors.New("invalid cancel request")}
}

// parseAbandon reads {confirm_domain, reason_code, reference?} into r. Any
// other member, a wrong type or a value outside its list is a 422 with a
// pointer and a rule. A reference shaped like a secret is refused here, so
// that the refusal comes before the lock and holds for a repeat too, which
// writes no entry.
func parseAbandon(raw json.RawMessage, r *onboard.AbandonRequest) *problemError {
	if len(raw) == 0 {
		return abandonInvalid("", "required")
	}
	fields, fe := decodeBody(raw)
	if fe != nil {
		return abandonInvalid(fe.Pointer, fe.Rule)
	}
	for name := range fields {
		switch name {
		case "confirm_domain", "reason_code", "reference":
		default:
			return abandonInvalid("", "unknown_member")
		}
	}
	required := func(name string, to *string) *problemError {
		rawv, ok := fields[name]
		if !ok {
			return abandonInvalid("/"+name, "required")
		}
		if *to, ok = rawString(rawv); !ok {
			return abandonInvalid("/"+name, "type")
		}
		if *to == "" {
			return abandonInvalid("/"+name, "required")
		}
		return nil
	}
	if perr := required("confirm_domain", &r.ConfirmDomain); perr != nil {
		return perr
	}
	if utf8.RuneCountInString(r.ConfirmDomain) > maxConfirmDomain {
		return abandonInvalid("/confirm_domain", "maxLength")
	}
	if perr := required("reason_code", &r.ReasonCode); perr != nil {
		return perr
	}
	if !slices.Contains(abandonReasons(), r.ReasonCode) {
		return abandonInvalid("/reason_code", "enum")
	}
	if rawRef, ok := fields["reference"]; ok {
		if r.Reference, ok = rawString(rawRef); !ok {
			return abandonInvalid("/reference", "type")
		}
		if !referencePattern.MatchString(r.Reference) {
			return abandonInvalid("/reference", "pattern")
		}
		// The pattern leaves nothing JSON would escape.
		patch := []byte(`[{"op":"add","path":"/reference","value":"` + r.Reference + `"}]`)
		if secrets.Check(patch, nil, secrets.DomainConfig) != nil {
			return abandonInvalid("/reference", "secret")
		}
	}
	return nil
}

// AbandonTenant serves POST /api/v1/operator/tenants/{tenant}/abandon (ADR-018
// D2 to D4). Only an operator reaches it: operatorAuth refuses a tenant token
// before this runs. The tenant is the path's, parsed once; that one value is
// the app.tenant_id and the source of every Keycloak name (D11).
func (h *handlers) AbandonTenant(ctx context.Context, req api.AbandonTenantRequestObject) (api.AbandonTenantResponseObject, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return nil, errNoPrincipal
	}
	if h.abandoner == nil {
		return nil, notImplemented()
	}
	r := onboard.AbandonRequest{TenantID: req.Tenant, Operator: call.operator}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	if perr := parseAbandon(raw, &r); perr != nil {
		return nil, perr
	}
	version, err := h.abandoner.Abandon(ctx, r)
	if err != nil {
		return nil, abandonError(err)
	}
	return api.AbandonTenant200JSONResponse{Id: req.Tenant, State: api.AbandonedTenantStateAbandoned, StateVersion: version}, nil
}

// abandonError maps the cancel's errors to their problem codes. Any other
// error, a step 1 that did not commit included, stays a 500.
func abandonError(err error) error {
	var fe *onboard.FieldError
	if errors.As(err, &fe) {
		return abandonInvalid(fe.Pointer, "mismatch")
	}
	for _, m := range []struct {
		is   error
		code problem.Code
	}{
		{onboard.ErrNoSlot, problem.RetryLater},
		{onboard.ErrLockBusy, problem.TenantBusy},
		{onboard.ErrUnknownTenant, problem.NotFound},
		{onboard.ErrNotAbandonable, problem.TenantNotAbandonable},
		{onboard.ErrAbandonCheck, problem.RetryLater},
		{onboard.ErrAbandonConflict, problem.AbandonConflict},
		{onboard.ErrAbandonIncomplete, problem.AbandonIncomplete},
	} {
		if errors.Is(err, m.is) {
			return &problemError{m.code, nil, err}
		}
	}
	return err
}
