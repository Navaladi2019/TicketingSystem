package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/portaladdress"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// issuerLookupTimeout bounds the name lookup of a connection's issuer.
const issuerLookupTimeout = 5 * time.Second

// connectionRoutes is what the operator's connection routes need.
type connectionRoutes struct {
	pool     *pgxpool.Pool
	resolver onboard.Resolver
	devHosts []string
}

// WithOperatorExternalConnections turns the operator's company sign-in
// connection routes on (ADR-017 D11): p is the nava_onboard pool, used in the
// target tenant's own transaction, res looks up an issuer's host, and devHosts
// is NAVA_ONBOARD_DEV_IDP_HOSTS. Without it the routes answer 501.
func WithOperatorExternalConnections(p *pgxpool.Pool, res onboard.Resolver, devHosts []string) Option {
	return func(o *options) { o.connections = connectionRoutes{pool: p, resolver: res, devHosts: devHosts} }
}

// connectionOperator is the subject of a connection route's caller.
func (h *handlers) connectionOperator(ctx context.Context) (string, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return "", errNoPrincipal
	}
	if h.connections.pool == nil {
		return "", notImplemented()
	}
	return call.operator.PrincipalID, nil
}

// connectionError maps a refusal to its problem; an error it does not know is
// returned as is (500).
func connectionError(err error) error {
	if bad, ok := errors.AsType[*externalaccess.InvalidError](err); ok {
		fields := make([]problem.FieldError, len(bad.Problems))
		for i, p := range bad.Problems {
			fields[i] = invalid(p.Pointer, p.Rule)
		}
		return &problemError{problem.InvalidExternalConnection, fields, err}
	}
	if secret, ok := errors.AsType[*audit.ErrSecretInDiff](err); ok {
		return &problemError{problem.InvalidExternalConnection, []problem.FieldError{invalid(string(secret.Path), "secret")}, errors.New("a value looks like a secret")}
	}
	for _, m := range []struct {
		is   error
		code problem.Code
	}{
		{externalaccess.ErrIfMatchRequired, problem.IfMatchRequired},
		{externalaccess.ErrUnknownTenant, problem.NotFound},
		{externalaccess.ErrNotFound, problem.NotFound},
		{externalaccess.ErrSharedIssuer, problem.SharedIssuer},
		{externalaccess.ErrConnectionInUse, problem.ConnectionInUse},
		{externalaccess.ErrConnectionExists, problem.ConnectionExists},
		{externalaccess.ErrConnectionAlreadyEnabled, problem.ConnectionAlreadyEnabled},
	} {
		if errors.Is(err, m.is) {
			return &problemError{m.code, nil, err}
		}
	}
	return err
}

// checkIssuer looks the issuer's host up. It runs before the transaction, so
// that no lock or database connection waits for a name server.
func (h *handlers) checkIssuer(ctx context.Context, issuer string) error {
	ctx, cancel := context.WithTimeout(ctx, issuerLookupTimeout)
	defer cancel()
	if onboard.CheckIssuer(ctx, h.connections.resolver, h.connections.devHosts, issuer) != nil {
		return &externalaccess.InvalidError{Problems: []externalaccess.Problem{{Pointer: "/issuer", Rule: "public_https_url"}}}
	}
	return nil
}

// connectionBody is the operator's document. host is the tenant's live support
// address, or "".
func connectionBody(tenant uuid.UUID, host string, c externalaccess.Connection) api.OperatorExternalConnection {
	b := api.OperatorExternalConnection{
		Id: c.ID, TenantId: tenant, Label: c.Label, CustomerId: c.CustomerID, Issuer: c.Issuer, ClientId: c.ClientID, ClientSecretRef: c.ClientSecretRef,
		Listed: c.Listed, Enabled: c.Enabled, SsoOnly: c.SSOOnly, AdmitsNewPeople: c.AdmitsNewPeople, Version: c.Version, CreatedAt: c.CreatedAt,
	}
	if host != "" {
		u := "https://" + host + "/portal/sso/callback/" + c.ID.String()
		b.CallbackUrl = &u
	}
	return b
}

// connectionTx runs fn in the tenant's transaction, and returns the tenant's
// live support address with it.
func (h *handlers) connectionTx(ctx context.Context, tenant uuid.UUID, fn func(tx pgx.Tx) error) (host string, err error) {
	err = tenancy.InTenantTx(ctx, h.connections.pool, tenant, func(tx pgx.Tx) (err error) {
		if err := fn(tx); err != nil {
			return err
		}
		host, err = portaladdress.Live(ctx, tx, tenant)
		return err
	})
	return host, err
}

func (h *handlers) logConnection(ctx context.Context, what string, tenant uuid.UUID, operator string, c externalaccess.Connection) {
	h.log.InfoContext(ctx, what, slog.String("tenant_id", tenant.String()), slog.String("connection_id", c.ID.String()), slog.String("operator", operator))
}

// ListOperatorExternalConnections serves GET
// /api/v1/operator/external-connections. The tenant is required: nava_onboard
// sees one tenant's connections at a time.
func (h *handlers) ListOperatorExternalConnections(ctx context.Context, req api.ListOperatorExternalConnectionsRequestObject) (api.ListOperatorExternalConnectionsResponseObject, error) {
	if _, err := h.connectionOperator(ctx); err != nil {
		return nil, err
	}
	tenant := req.Params.TenantId
	var found []externalaccess.Connection
	host, err := h.connectionTx(ctx, tenant, func(tx pgx.Tx) (err error) {
		found, err = externalaccess.ListConnections(ctx, tx, tenant)
		return err
	})
	if err != nil {
		return nil, connectionError(err)
	}
	out := api.ListOperatorExternalConnections200JSONResponse{Items: make([]api.OperatorExternalConnection, 0, len(found))}
	for _, c := range found {
		out.Items = append(out.Items, connectionBody(tenant, host, c))
	}
	return out, nil
}

// CreateExternalConnection serves POST /api/v1/operator/external-connections.
func (h *handlers) CreateExternalConnection(ctx context.Context, req api.CreateExternalConnectionRequestObject) (api.CreateExternalConnectionResponseObject, error) {
	operator, err := h.connectionOperator(ctx)
	if err != nil {
		return nil, err
	}
	tenant, in, err := externalaccess.DecodeConnection(rawBody(req.Body))
	if err != nil {
		return nil, connectionError(err)
	}
	if err := h.checkIssuer(ctx, in.Issuer); err != nil {
		return nil, connectionError(err)
	}
	var (
		c       externalaccess.Connection
		created bool
	)
	host, err := h.connectionTx(ctx, tenant, func(tx pgx.Tx) (err error) {
		c, created, err = externalaccess.CreateConnection(ctx, tx, tenant, operator, in)
		return err
	})
	if err != nil {
		return nil, connectionError(err)
	}
	body := connectionBody(tenant, host, c)
	if !created {
		return api.CreateExternalConnection200JSONResponse{Body: body, Headers: api.CreateExternalConnection200ResponseHeaders{ETag: etag(c.Version)}}, nil
	}
	h.logConnection(ctx, "company sign-in connection added", tenant, operator, c)
	return api.CreateExternalConnection201JSONResponse{Body: body, Headers: api.CreateExternalConnection201ResponseHeaders{ETag: etag(c.Version)}}, nil
}

func (r *versionConflictResponse) VisitPutExternalConnectionResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

// PutExternalConnection serves PUT
// /api/v1/operator/external-connections/{id}. Check order: If-Match (428), the
// document and the issuer (422), then under the tenant's outside-access lock
// the connection (404), the version (412) and the rest.
func (h *handlers) PutExternalConnection(ctx context.Context, req api.PutExternalConnectionRequestObject) (api.PutExternalConnectionResponseObject, error) {
	operator, err := h.connectionOperator(ctx)
	if err != nil {
		return nil, err
	}
	match := outsideMatch(req.Params.IfMatch)
	if !match.Sent {
		return nil, connectionError(externalaccess.ErrIfMatchRequired)
	}
	tenant, in, err := externalaccess.DecodeConnection(rawBody(req.Body))
	if err != nil {
		return nil, connectionError(err)
	}
	// Whether the issuer changes is known only under the lock.
	badIssuer := h.checkIssuer(ctx, in.Issuer)
	var (
		c       externalaccess.Connection
		changed bool
	)
	host, err := h.connectionTx(ctx, tenant, func(tx pgx.Tx) (err error) {
		c, changed, err = externalaccess.PutConnection(ctx, tx, tenant, operator, req.Id, in, match, badIssuer)
		return err
	})
	if stale, ok := errors.AsType[*externalaccess.ConflictError](err); ok {
		return h.versionConflict(ctx, stale.Current), nil
	}
	if err != nil {
		return nil, connectionError(err)
	}
	if changed {
		h.logConnection(ctx, "company sign-in connection set", tenant, operator, c)
	}
	return api.PutExternalConnection200JSONResponse{Body: connectionBody(tenant, host, c), Headers: api.PutExternalConnection200ResponseHeaders{ETag: etag(c.Version)}}, nil
}

func (r outsideResponse) VisitListExternalConnectionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}

// ListExternalConnections serves GET /api/v1/external-connections, to the
// tenant's administrators.
func (h *handlers) ListExternalConnections(ctx context.Context, _ api.ListExternalConnectionsRequestObject) (api.ListExternalConnectionsResponseObject, error) {
	resp, err := h.outsideRead(ctx, func(tx pgx.Tx, tenant uuid.UUID) (outsideResponse, error) {
		found, err := externalaccess.SummarizeConnections(ctx, tx, tenant)
		if err != nil {
			return outsideResponse{}, err
		}
		list := api.ExternalConnectionList{Items: make([]api.ExternalConnection, 0, len(found))}
		for _, c := range found {
			list.Items = append(list.Items, api.ExternalConnection{
				Id: c.ID, Label: c.Label, CustomerId: c.CustomerID, Listed: c.Listed, Enabled: c.Enabled, SsoOnly: c.SSOOnly, AdmitsNewPeople: c.AdmitsNewPeople,
			})
		}
		return outsideResponse{status: http.StatusOK, body: list}, nil
	})
	if err != nil {
		return nil, outsideAccessError(err)
	}
	return resp, nil
}
