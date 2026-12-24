package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/portaladdress"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// WithOperatorPortalAddresses turns the operator's support address routes on
// (ADR-017 D7): p is the nava_onboard pool, used in the target tenant's own
// transaction, and domain is NAVA_PORTAL_DOMAIN. Without it, or with an empty
// domain, the routes answer 501.
func WithOperatorPortalAddresses(p *pgxpool.Pool, domain string) Option {
	return func(o *options) { o.addressPool, o.portalDomain = p, domain }
}

// addressOperator is the caller of a support address route.
func (h *handlers) addressOperator(ctx context.Context) (operatorCall, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return call, errNoPrincipal
	}
	if h.addressPool == nil || h.portalDomain == "" {
		return call, notImplemented()
	}
	return call, nil
}

// addressInvalid is a 422 invalid_portal_address. No request value is echoed.
func addressInvalid(pointer, rule string) *problemError {
	return &problemError{problem.InvalidPortalAddress, []problem.FieldError{invalid(pointer, rule)}, errors.New("invalid support address request")}
}

// parseAddress reads an object of exactly the string members to.
func parseAddress(raw json.RawMessage, to map[string]*string) *problemError {
	fields, fe := decodeBody(raw)
	if fe != nil {
		return addressInvalid(fe.Pointer, fe.Rule)
	}
	for name := range fields {
		if to[name] == nil {
			return addressInvalid("", "unknown_member")
		}
	}
	for _, name := range []string{"tenant_id", "slug"} {
		if to[name] == nil {
			continue
		}
		v, ok := fields[name]
		if !ok {
			return addressInvalid("/"+name, "required")
		}
		if *to[name], ok = rawString(v); !ok {
			return addressInvalid("/"+name, "type")
		}
	}
	return nil
}

func addressTenant(v string) (uuid.UUID, *problemError) {
	id, err := uuid.Parse(v)
	if err != nil {
		return uuid.Nil, addressInvalid("/tenant_id", "uuid")
	}
	return id, nil
}

func addressError(err error) error {
	for _, m := range []struct {
		is   error
		code problem.Code
	}{
		{portaladdress.ErrUnknownTenant, problem.NotFound},
		{portaladdress.ErrNotFound, problem.NotFound},
		{portaladdress.ErrHostTaken, problem.HostTaken},
		{portaladdress.ErrTenantHasAddress, problem.TenantHasAddress},
	} {
		if errors.Is(err, m.is) {
			return &problemError{m.code, nil, err}
		}
	}
	return err
}

func addressBody(tenant uuid.UUID, a portaladdress.Address) api.PortalAddress {
	return api.PortalAddress{Host: a.Host, TenantId: tenant, RetiredAt: a.RetiredAt}
}

// ListPortalAddresses serves GET /api/v1/operator/portal-addresses. The tenant
// is required: nava_onboard sees one tenant's addresses at a time.
func (h *handlers) ListPortalAddresses(ctx context.Context, req api.ListPortalAddressesRequestObject) (api.ListPortalAddressesResponseObject, error) {
	if _, err := h.addressOperator(ctx); err != nil {
		return nil, err
	}
	var found []portaladdress.Address
	if err := tenancy.InTenantTx(ctx, h.addressPool, req.Params.TenantId, func(tx pgx.Tx) (err error) {
		found, err = portaladdress.List(ctx, tx, req.Params.TenantId)
		return err
	}); err != nil {
		return nil, addressError(err)
	}
	out := api.ListPortalAddresses200JSONResponse{Items: make([]api.PortalAddress, 0, len(found))}
	for _, a := range found {
		out.Items = append(out.Items, addressBody(req.Params.TenantId, a))
	}
	return out, nil
}

// CreatePortalAddress serves POST /api/v1/operator/portal-addresses.
func (h *handlers) CreatePortalAddress(ctx context.Context, req api.CreatePortalAddressRequestObject) (api.CreatePortalAddressResponseObject, error) {
	call, err := h.addressOperator(ctx)
	if err != nil {
		return nil, err
	}
	var id, slug string
	if perr := parseAddress(rawBody(req.Body), map[string]*string{"tenant_id": &id, "slug": &slug}); perr != nil {
		return nil, perr
	}
	tenant, perr := addressTenant(id)
	if perr != nil {
		return nil, perr
	}
	host, err := portaladdress.Host(slug, h.portalDomain)
	if err != nil {
		return nil, addressInvalid("/slug", "slug")
	}
	actor, err := platform.OperatorActor(call.operator)
	if err != nil {
		return nil, err
	}
	var (
		a       portaladdress.Address
		created bool
	)
	if err := tenancy.InTenantTx(ctx, h.addressPool, tenant, func(tx pgx.Tx) (err error) {
		a, created, err = portaladdress.Create(ctx, tx, tenant, actor, host)
		return err
	}); err != nil {
		return nil, addressError(err)
	}
	if !created {
		return api.CreatePortalAddress200JSONResponse(addressBody(tenant, a)), nil
	}
	h.log.InfoContext(ctx, "support address given", slog.String("tenant_id", tenant.String()), slog.String("operator", call.operator.PrincipalID))
	return api.CreatePortalAddress201JSONResponse(addressBody(tenant, a)), nil
}

// RetirePortalAddress serves POST /api/v1/operator/portal-addresses/{host}:retire.
func (h *handlers) RetirePortalAddress(ctx context.Context, req api.RetirePortalAddressRequestObject) (api.RetirePortalAddressResponseObject, error) {
	call, err := h.addressOperator(ctx)
	if err != nil {
		return nil, err
	}
	var id string
	if perr := parseAddress(rawBody(req.Body), map[string]*string{"tenant_id": &id}); perr != nil {
		return nil, perr
	}
	tenant, perr := addressTenant(id)
	if perr != nil {
		return nil, perr
	}
	if strings.IndexByte(req.Host, 0) >= 0 {
		return nil, addressError(portaladdress.ErrNotFound) // cannot exist, and must not reach the database
	}
	actor, err := platform.OperatorActor(call.operator)
	if err != nil {
		return nil, err
	}
	var (
		a       portaladdress.Address
		retired bool
	)
	if err := tenancy.InTenantTx(ctx, h.addressPool, tenant, func(tx pgx.Tx) (err error) {
		a, retired, err = portaladdress.Retire(ctx, tx, tenant, actor, lowerASCII(req.Host))
		return err
	}); err != nil {
		return nil, addressError(err)
	}
	if retired {
		h.log.InfoContext(ctx, "support address retired", slog.String("tenant_id", tenant.String()), slog.String("operator", call.operator.PrincipalID))
	}
	return api.RetirePortalAddress200JSONResponse(addressBody(tenant, a)), nil
}
