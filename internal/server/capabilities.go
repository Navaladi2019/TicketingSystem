package server

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

func (r *notFoundResponse) VisitGetEntityTypeCapabilitiesResponse(w http.ResponseWriter) error {
	return r.write(w)
}

// GetEntityTypeCapabilities serves GET /api/v1/entity-types/{key}/capabilities
// (ADR-013 D5) for the caller only, from the same authz code the record routes
// enforce. It writes nothing and caches nothing.
func (h *handlers) GetEntityTypeCapabilities(ctx context.Context, req api.GetEntityTypeCapabilitiesRequestObject) (api.GetEntityTypeCapabilitiesResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if err := refuseQueryParams(ctx, "user", "group"); err != nil {
		return nil, err
	}
	if h.pool == nil || h.acl == nil {
		return nil, notImplemented()
	}
	if impossibleKey(req.Key) {
		return h.notFound(ctx), nil
	}
	resp := api.GetEntityTypeCapabilities200JSONResponse{Ops: []string{}, Readable: []string{}, Writable: []string{}}
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		def, _, err := h.store.Current(ctx, tx, req.Key)
		if err != nil {
			return err
		}
		pol, err := h.acl.Policy(ctx, tx, p, req.Key)
		if err != nil {
			return err
		}
		if pol == nil {
			// No ACL is published: the record routes fail closed (P3-31), so
			// the caller can do and see nothing, and no field is listed.
			return nil
		}
		resp.Ops, err = authz.Ops(ctx, tx, pol, p, authz.NewRecordShape{InitialState: def.InitialState(), FixedColumns: def.FixedColumns()})
		if err != nil {
			return err
		}
		for _, field := range slices.Sorted(maps.Keys(def.PropertyTypes())) {
			if authz.Readable(pol, p, field) {
				resp.Readable = append(resp.Readable, field)
			}
			if authz.Writable(pol, p, field) {
				resp.Writable = append(resp.Writable, field)
			}
		}
		return nil
	})
	if errors.Is(err, entitytypes.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	return resp, nil
}
