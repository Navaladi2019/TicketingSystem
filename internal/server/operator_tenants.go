package server

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// Page sizes of GET /api/v1/operator/tenants (ADR-016 D2).
const (
	defaultTenantListLimit = 50
	maxTenantListLimit     = 200
)

// WithOperatorTenantList turns the operator's tenant list and lookup routes on
// (ADR-016 D1, D2): p is the nava_tenant_list pool, the only pool that sees
// every tenant. Each call is one read-only transaction on it. Without it the
// routes answer 501.
func WithOperatorTenantList(p *pgxpool.Pool) Option {
	return func(o *options) { o.tenantListPool = p }
}

// tenantListSQL reads one page (limit+1 rows, to know whether another page
// follows). $1 state or NULL, $2 domain or NULL, $3 the "after" tenant's
// created_at or NULL, $4 its id, $5 the row count. Only the columns
// db/grants.yaml gives nava_tenant_list appear in it.
const tenantListSQL = `
SELECT t.id, t.display_name, t.state, t.state_version, t.created_at,
       COALESCE(ARRAY(SELECT d.domain FROM tenant_email_domain d WHERE d.tenant_id = t.id ORDER BY d.domain), '{}')
  FROM tenants t
 WHERE ($1::text IS NULL OR t.state = $1)
   AND ($2::text IS NULL OR EXISTS (SELECT 1 FROM tenant_email_domain d WHERE d.tenant_id = t.id AND d.domain = $2))
   AND ($3::timestamptz IS NULL OR (t.created_at, t.id) < ($3::timestamptz, $4::uuid))
 ORDER BY t.created_at DESC, t.id DESC
 LIMIT $5`

const tenantGetSQL = `
SELECT t.id, t.display_name, t.state, t.state_version, t.created_at,
       COALESCE(ARRAY(SELECT d.domain FROM tenant_email_domain d WHERE d.tenant_id = t.id ORDER BY d.domain), '{}')
  FROM tenants t
 WHERE t.id = $1`

// ListTenants serves GET /api/v1/operator/tenants. Only an operator reaches
// it: operatorAuth refuses a tenant token before this runs. It reads as
// nava_tenant_list in one read-only transaction and writes nothing; the log
// line names the operator and the counts, never a tenant's name or domain.
func (h *handlers) ListTenants(ctx context.Context, req api.ListTenantsRequestObject) (api.ListTenantsResponseObject, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return nil, errNoPrincipal
	}
	limit := defaultTenantListLimit
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
		if limit < 1 || limit > maxTenantListLimit {
			return nil, listInvalid("/query/limit", "range")
		}
	}
	var state *string
	if req.Params.State != nil {
		switch s := string(*req.Params.State); s {
		case "provisioning", stateActive, stateSuspended, stateAbandoned:
			state = &s
		default:
			return nil, listInvalid("/query/state", "enum")
		}
	}
	var domain *string
	if req.Params.Domain != nil {
		if !utf8.ValidString(*req.Params.Domain) || strings.IndexByte(*req.Params.Domain, 0) >= 0 {
			return nil, listInvalid("/query/domain", "value")
		}
		d := strings.ToLower(*req.Params.Domain)
		domain = &d
	}
	var after *uuid.UUID
	if req.Params.After != nil {
		a := *req.Params.After
		after = &a
	}

	if h.tenantListPool == nil {
		return nil, notImplemented()
	}
	var out api.TenantList
	err := h.tenantListRead(ctx, func(tx pgx.Tx) error {
		var afterAt *time.Time
		var afterID any
		if after != nil {
			var at time.Time
			err := tx.QueryRow(ctx, `SELECT created_at FROM tenants WHERE id = $1`, *after).Scan(&at)
			if errors.Is(err, pgx.ErrNoRows) {
				return &problemError{problem.InvalidCursor, nil, errors.New("after names no tenant")}
			}
			if err != nil {
				return err
			}
			afterAt, afterID = &at, *after
		}
		rows, err := tx.Query(ctx, tenantListSQL, state, domain, afterAt, afterID, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		out.Tenants = []api.TenantSummary{}
		for rows.Next() {
			t, err := scanTenantSummary(rows)
			if err != nil {
				return err
			}
			out.Tenants = append(out.Tenants, t)
		}
		return rows.Err()
	})
	if err == nil && len(out.Tenants) > limit {
		out.Tenants = out.Tenants[:limit]
		next := out.Tenants[limit-1].Id
		out.NextAfter = &next
	}
	h.logTenantRead(ctx, "operator listed tenants", call.operator.PrincipalID, len(out.Tenants), err)
	if err != nil {
		return nil, err
	}
	return api.ListTenants200JSONResponse(out), nil
}

// GetTenant serves GET /api/v1/operator/tenants/{tenant}: one list entry with
// ETag = state_version. An unknown tenant is 404.
func (h *handlers) GetTenant(ctx context.Context, req api.GetTenantRequestObject) (api.GetTenantResponseObject, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return nil, errNoPrincipal
	}
	if h.tenantListPool == nil {
		return nil, notImplemented()
	}
	var t api.TenantSummary
	err := h.tenantListRead(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, tenantGetSQL, req.Tenant)
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				return err
			}
			return &problemError{problem.NotFound, nil, errors.New("unknown tenant")}
		}
		t, err = scanTenantSummary(rows)
		return err
	})
	h.logTenantRead(ctx, "operator read a tenant", call.operator.PrincipalID, 0, err, slog.String("tenant_id", req.Tenant.String()))
	if err != nil {
		return nil, err
	}
	etag := `"` + strconv.FormatInt(t.StateVersion, 10) + `"`
	return api.GetTenant200JSONResponse{Body: t, Headers: api.GetTenant200ResponseHeaders{ETag: &etag}}, nil
}

// tenantListRead runs fn in one read-only transaction on the list pool. It
// never commits a write: the role has no write grant, and the transaction is
// read-only besides.
func (h *handlers) tenantListRead(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := h.tenantListPool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func scanTenantSummary(rows pgx.Rows) (api.TenantSummary, error) {
	var t api.TenantSummary
	var id uuid.UUID
	var state string
	if err := rows.Scan(&id, &t.DisplayName, &state, &t.StateVersion, &t.CreatedAt, &t.Domains); err != nil {
		return t, err
	}
	t.Id = id
	t.State = api.TenantSummaryState(state)
	if t.Domains == nil {
		t.Domains = []string{}
	}
	// ADR-018 D10: a cancel frees the domains last.
	t.CleanupPending = state == stateAbandoned && len(t.Domains) > 0
	return t, nil
}

// logTenantRead writes the one log line of a list or lookup call, whether or
// not it succeeded: the operator's subject and the outcome, never a tenant's
// name or domain.
func (h *handlers) logTenantRead(ctx context.Context, msg, operator string, count int, err error, extra ...any) {
	outcome := "ok"
	var pe *problemError
	switch {
	case errors.As(err, &pe):
		outcome = string(pe.code)
	case err != nil:
		outcome = "error"
	}
	args := append([]any{slog.String("operator", operator), slog.String("outcome", outcome), slog.Int("count", count)}, extra...)
	h.log.InfoContext(ctx, msg, args...)
}
