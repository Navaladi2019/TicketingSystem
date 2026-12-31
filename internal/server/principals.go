package server

import (
	"context"
	"errors"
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
// row-level security. An outside user (kind external, ADR-017) is labelled
// external, never user, so a screen never shows one as staff, and a guest is
// marked whatever the state of their identity. A disabled
// principal is absent; a removed one (which
// group sync also disables) still resolves, as a removed group does, because
// records keep naming them.
const principalNamesSQL = `
SELECT id, CASE WHEN kind = 'external' THEN 'external' ELSE 'user' END, display_name,
    EXISTS (SELECT 1 FROM external_identity i WHERE i.tenant_id = $1 AND i.principal_id = principals.id AND i.method = 'guest')
FROM principals
WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND (enabled OR deleted_at IS NOT NULL)
UNION ALL
SELECT id, 'group', path, false FROM groups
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

// tenantRelativeGroupPath is a group's path relative to its tenant, with a
// leading "/". A path outside the tenant's prefix is dropped (ok false) and
// logged without the path, as GetMe does. GET /principals and GET /groups share
// it.
func (h *handlers) tenantRelativeGroupPath(ctx context.Context, tenant uuid.UUID, prefix string, groupID uuid.UUID, full string) (string, bool) {
	rest, ok := strings.CutPrefix(full, prefix)
	if !ok {
		h.log.ErrorContext(ctx, "group path outside tenant prefix",
			slog.String("tenant_id", tenant.String()), slog.String("group_id", groupID.String()))
		return "", false
	}
	return "/" + rest, true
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
			var (
				item  api.PrincipalName
				guest bool
			)
			if err := rows.Scan(&item.Id, &item.Kind, &item.DisplayName, &guest); err != nil {
				return err
			}
			if guest {
				item.Guest = &guest
			}
			switch {
			case item.Kind == api.Group:
				full := ""
				if item.DisplayName != nil {
					full = *item.DisplayName
				}
				path, ok := h.tenantRelativeGroupPath(ctx, p.TenantID, prefix, item.Id, full)
				if !ok {
					continue
				}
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

// errTenantTimeZoneMissing means the caller's own tenant row was not visible
// when /me read its time zone. The column is NOT NULL, so a NULL is a broken
// tenant context, never a reason to answer "UTC" (ADR-013-E2 E2-3).
var errTenantTimeZoneMissing = errors.New("server: tenant time zone not visible to the caller")

// callerNames is the caller's own principals.display_name, the tenant's
// display name (each nil when unset), the tenant's time zone and the caller's
// own (userZone, nil when none is set). With no database the names and userZone
// are nil and the zone is "UTC", the column default. One statement in the one
// transaction /me already opens: the scalar subqueries always return one row,
// and a row the caller cannot see is NULL (ADR-013-E1 E1-10). A NULL tenant
// zone is errTenantTimeZoneMissing (ADR-013-E2 E2-2, E2-3); a NULL own zone is
// normal (ADR-013-A1 A1-3).
func (h *handlers) callerNames(ctx context.Context, p identity.Principal) (name, tenantName *string, timeZone string, userZone *string, err error) {
	if h.pool == nil {
		return nil, nil, "UTC", nil, nil
	}
	var tz *string
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT
			(SELECT NULLIF(display_name, '') FROM principals WHERE tenant_id = $1 AND id = $2),
			(SELECT display_name FROM tenants WHERE id = $1),
			(SELECT time_zone FROM tenants WHERE id = $1),
			(SELECT time_zone FROM principal_preferences WHERE tenant_id = $1 AND principal_id = $2)`,
			p.TenantID, p.PrincipalID).Scan(&name, &tenantName, &tz, &userZone)
	})
	if err != nil {
		return nil, nil, "", nil, fmt.Errorf("server: caller names: %w", err)
	}
	if tz == nil {
		return nil, nil, "", nil, errTenantTimeZoneMissing
	}
	return name, tenantName, *tz, userZone, nil
}
