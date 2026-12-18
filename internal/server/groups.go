package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// maxGroups is the most GET /api/v1/groups returns; a 1,001st row only sets
// truncated.
const maxGroups = 1000

const listGroupsRoute = "listGroups"

// liveGroupsSQL lists the tenant's live groups ($1) by path, bytewise, one row
// past maxGroups: those whose path below the tenant root (from $2 characters
// on) contains $3 without case, after the group $4. nava_app has SELECT on groups; row-level security scopes it
// too, and tenant_id is explicit as in every tenant query.
const liveGroupsSQL = `
SELECT id, path FROM groups
WHERE tenant_id = $1 AND deleted_at IS NULL
  AND ($3::text = '' OR strpos(lower(substr(path, $2)), lower($3)) > 0)
  AND ($4::uuid IS NULL OR (path COLLATE "C", id) > (SELECT g.path COLLATE "C", g.id FROM groups g WHERE g.tenant_id = $1 AND g.id = $4))
ORDER BY path COLLATE "C", id LIMIT 1001`

// ListGroups serves GET /api/v1/groups (ADR-013-A2 A2-3): the live groups of
// the caller's tenant, for a tenant admin's group picker. The admin check is the
// first statement of the one tenant transaction (authz.RequireTenantAdminTx), as
// in access.go. It writes no audit or outbox row.
func (h *handlers) ListGroups(ctx context.Context, req api.ListGroupsRequestObject) (api.ListGroupsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if err := refuseOtherQueryParams(ctx, "q", "cursor"); err != nil {
		return nil, err
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	prefix := identity.TenantGroupPrefix(p.TenantID)
	q := ""
	if req.Params.Q != nil {
		q = *req.Params.Q
	}
	if !utf8.ValidString(q) || strings.IndexByte(q, 0) >= 0 {
		return nil, listInvalid("/query/q", "value")
	}
	var (
		claims cursor.Claims
		after  *uuid.UUID
		last   uuid.UUID
	)
	if h.cursors != nil {
		var err error
		if claims, err = cursor.ClaimsFor(ctx, listGroupsRoute, url.Values{"q": {q}}); err != nil {
			return nil, err
		}
	}
	if req.Params.Cursor != nil {
		if h.cursors == nil {
			return nil, notImplemented()
		}
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		id, err := uuid.ParseBytes(pos)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		after = &id
	}
	resp := api.ListGroups200JSONResponse{Items: []api.GroupItem{}}
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, liveGroupsSQL, p.TenantID, len(prefix), q, after)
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
			last = id
			// A path outside the tenant's prefix is dropped and logged.
			if path, ok := h.tenantRelativeGroupPath(ctx, p.TenantID, prefix, id, full); ok {
				resp.Items = append(resp.Items, api.GroupItem{Id: id, Name: path[strings.LastIndexByte(path, '/')+1:], Path: path})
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
	if resp.Truncated && h.cursors != nil {
		next, err := h.cursors.Encode(claims, []byte(last.String()))
		if err != nil {
			return nil, err
		}
		resp.NextCursor = &next
	}
	return resp, nil
}

// refuseOtherQueryParams refuses every query parameter but the allowed ones,
// so a forged tenant_id is a 400, never read. The first name in byte order is
// reported.
func refuseOtherQueryParams(ctx context.Context, allowed ...string) error {
	q, _ := ctx.Value(rawQueryKey{}).(url.Values)
	names := make([]string, 0, len(q))
	for name := range q {
		if !slices.Contains(allowed, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	return listInvalid("/query/"+names[0], "unknown")
}
