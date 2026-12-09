package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// maxPrincipalIDs bounds one GET /api/v1/principals request.
const maxPrincipalIDs = 100

// principalNamesSQL resolves ids ($2) to names in the tenant ($1), on top of
// row-level security. A disabled principal is absent; a removed one (which
// group sync also disables) still resolves, as a removed group does, because
// records keep naming them.
const principalNamesSQL = `
SELECT id, 'user', display_name FROM principals
WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND (enabled OR deleted_at IS NOT NULL)
UNION ALL
SELECT id, 'group', path FROM groups
WHERE tenant_id = $1 AND id = ANY($2::uuid[])
ORDER BY 1`

// refuseQueryParams is a 400 for the first of names in the request's query.
// The generated binder ignores a parameter the contract does not declare.
func refuseQueryParams(ctx context.Context, names ...string) error {
	q, _ := ctx.Value(rawQueryKey{}).(url.Values)
	for _, name := range names {
		if q.Has(name) {
			return listInvalid("/query/"+name, "unknown")
		}
	}
	return nil
}

// ListPrincipals serves GET /api/v1/principals (ADR-013 D8). It reads
// principals and groups only, as nava_app in the caller's tenant transaction,
// never the identity provider, and writes nothing. Any tenant user may resolve
// any same-tenant id it holds: accepted risk AR-TICK-1366-01
// (docs/security/accepted-risks.md).
func (h *handlers) ListPrincipals(ctx context.Context, req api.ListPrincipalsRequestObject) (api.ListPrincipalsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if err := refuseQueryParams(ctx, "q", "name", "email", "user", "group"); err != nil {
		return nil, err
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var raw []string
	if req.Params.Id != nil {
		raw = *req.Params.Id
	}
	if len(raw) > maxPrincipalIDs {
		return nil, listInvalid("/query/id", "range")
	}
	// A malformed id is dropped, so it is absent like an unknown one.
	ids := make([]string, 0, len(raw))
	for _, s := range raw {
		if id, err := uuid.Parse(s); err == nil {
			ids = append(ids, id.String())
		}
	}
	resp := api.ListPrincipals200JSONResponse{Items: []api.PrincipalName{}}
	if len(ids) == 0 {
		return resp, nil
	}
	prefix := identity.TenantGroupPrefix(p.TenantID)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, principalNamesSQL, p.TenantID, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item api.PrincipalName
			if err := rows.Scan(&item.Id, &item.Kind, &item.DisplayName); err != nil {
				return err
			}
			switch {
			case item.Kind == api.Group:
				// As GetMe: a path outside the tenant's prefix is dropped
				// and logged without the path.
				rest, ok := "", false
				if item.DisplayName != nil {
					rest, ok = strings.CutPrefix(*item.DisplayName, prefix)
				}
				if !ok {
					h.log.ErrorContext(ctx, "group path outside tenant prefix",
						slog.String("tenant_id", p.TenantID.String()), slog.String("group_id", item.Id.String()))
					continue
				}
				path := "/" + rest
				item.DisplayName = &path
			case item.DisplayName != nil && *item.DisplayName == "":
				item.DisplayName = nil
			}
			resp.Items = append(resp.Items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("server: principal names: %w", err)
	}
	return resp, nil
}

// callerNames is the caller's own principals.display_name and the tenant's
// display name, each nil when unset or when the process has no database. One
// statement in the one transaction /me already opens: the scalar subqueries
// always return one row, and a row the caller cannot see is NULL (ADR-013-E1
// E1-10).
func (h *handlers) callerNames(ctx context.Context, p identity.Principal) (name, tenantName *string, err error) {
	if h.pool == nil {
		return nil, nil, nil
	}
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT
			(SELECT NULLIF(display_name, '') FROM principals WHERE tenant_id = $1 AND id = $2),
			(SELECT display_name FROM tenants WHERE id = $1)`,
			p.TenantID, p.PrincipalID).Scan(&name, &tenantName)
	})
	if err != nil {
		return nil, nil, fmt.Errorf("server: caller names: %w", err)
	}
	return name, tenantName, nil
}
