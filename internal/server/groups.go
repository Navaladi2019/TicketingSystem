package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// maxGroups is the most GET /api/v1/groups returns; a 1,001st row only sets
// truncated.
const maxGroups = 1000

// liveGroupsSQL lists the tenant's live groups ($1) by path, bytewise, one row
// past maxGroups. nava_app has SELECT on groups; row-level security scopes it
// too, and tenant_id is explicit as in every tenant query.
const liveGroupsSQL = `
SELECT id, path FROM groups
WHERE tenant_id = $1 AND deleted_at IS NULL
ORDER BY path COLLATE "C" LIMIT 1001`

// ListGroups serves GET /api/v1/groups (ADR-013-A2 A2-3): the live groups of
// the caller's tenant, for a tenant admin's group picker. The admin check is the
// first statement of the one tenant transaction (authz.RequireTenantAdminTx), as
// in access.go. It writes no audit or outbox row.
func (h *handlers) ListGroups(ctx context.Context, _ api.ListGroupsRequestObject) (api.ListGroupsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if err := refuseAnyQueryParam(ctx); err != nil {
		return nil, err
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	prefix := identity.TenantGroupPrefix(p.TenantID)
	resp := api.ListGroups200JSONResponse{Items: []api.GroupItem{}}
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, liveGroupsSQL, p.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var (
				id   uuid.UUID
				full string
			)
			if err := rows.Scan(&id, &full); err != nil {
				return err
			}
			if n++; n > maxGroups {
				resp.Truncated = true
				break
			}
			// A path outside the tenant's prefix is dropped and logged.
			if path, ok := h.tenantRelativeGroupPath(ctx, p.TenantID, prefix, id, full); ok {
				resp.Items = append(resp.Items, api.GroupItem{Id: id, Path: path})
			}
		}
		return rows.Err()
	})
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case err != nil:
		return nil, fmt.Errorf("server: list groups: %w", err)
	}
	return resp, nil
}

// refuseAnyQueryParam refuses every query parameter: GET /api/v1/groups takes
// none (ADR-013-A2 A2-3), so a forged tenant_id is a 400, never read. The
// first name in byte order is reported.
func refuseAnyQueryParam(ctx context.Context) error {
	q, _ := ctx.Value(rawQueryKey{}).(url.Values)
	if len(q) == 0 {
		return nil
	}
	names := make([]string, 0, len(q))
	for name := range q {
		names = append(names, name)
	}
	slices.Sort(names)
	return listInvalid("/query/"+names[0], "unknown")
}
