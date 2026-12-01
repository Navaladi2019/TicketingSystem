package server

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/promote"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// WithOperatorFieldIndex turns the operator's promote and demote routes on
// (ADR-006-A3 A3-3, TICK-1218): p is a nava_app pool, the role db/grants.yaml
// gives UPDATE (slot) for the assignment (TICK-1217), used in the target
// tenant's transaction. Without it the routes answer 501.
func WithOperatorFieldIndex(p *pgxpool.Pool) Option {
	return func(o *options) { o.fieldIndexPool = p }
}

// PromoteField serves POST
// /api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}/promote.
// Only an operator reaches it: operatorAuth refuses a tenant token with 403
// before this runs. The tenant is the path's, set as app.tenant_id for the one
// transaction; nothing in the body names a tenant.
func (h *handlers) PromoteField(ctx context.Context, req api.PromoteFieldRequestObject) (api.PromoteFieldResponseObject, error) {
	var reason *string
	if req.Body != nil {
		reason = &req.Body.Reason
	}
	f, err := h.changeFieldIndex(ctx, promote.OpPromote, req.Tenant, req.Type, req.Field, req.Params.IdempotencyKey, reason)
	if err != nil {
		return nil, err
	}
	return api.PromoteField202JSONResponse(f), nil
}

// DemoteField serves POST
// /api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}/demote,
// as PromoteField does.
func (h *handlers) DemoteField(ctx context.Context, req api.DemoteFieldRequestObject) (api.DemoteFieldResponseObject, error) {
	var reason *string
	if req.Body != nil {
		reason = &req.Body.Reason
	}
	f, err := h.changeFieldIndex(ctx, promote.OpDemote, req.Tenant, req.Type, req.Field, req.Params.IdempotencyKey, reason)
	if err != nil {
		return nil, err
	}
	return api.DemoteField202JSONResponse(f), nil
}

func (h *handlers) changeFieldIndex(ctx context.Context, op promote.Op, tenant uuid.UUID, typeKey, field, key string, reason *string) (api.FieldIndexAssignment, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return api.FieldIndexAssignment{}, errNoPrincipal
	}
	if h.fieldIndexPool == nil {
		return api.FieldIndexAssignment{}, notImplemented()
	}
	if reason == nil {
		return api.FieldIndexAssignment{}, &problemError{problem.ValidationFailed, []problem.FieldError{{Pointer: "/body", Rule: "required"}}, errors.New("no body")}
	}
	if tenant == uuid.Nil {
		return api.FieldIndexAssignment{}, &problemError{problem.NotFound, nil, errors.New("nil tenant")}
	}
	var res promote.Result
	err := tenancy.InTenantTx(ctx, h.fieldIndexPool, tenant, func(tx pgx.Tx) error {
		var err error
		res, err = promote.Run(ctx, tx, entitytypes.Store{}, promote.Request{
			Op: op, Tenant: tenant, TypeKey: typeKey, FieldKey: field, Reason: *reason,
			Operator: call.operator.PrincipalID, Key: key, Hash: call.hash,
		})
		return err
	})
	if err != nil {
		return api.FieldIndexAssignment{}, fieldIndexChangeError(err)
	}
	out := api.FieldIndexAssignment{
		Field:     res.Field.FieldKey,
		ValueType: api.FieldIndexAssignmentValueType(res.Field.ValueType),
		State:     api.FieldIndexAssignmentState(res.Field.State),
		Storage:   api.FieldIndexAssignmentStorage(res.Field.Storage),
	}
	if res.Field.Slot != nil {
		n := int(*res.Field.Slot)
		out.Slot = &n
	}
	h.log.InfoContext(ctx, "field index "+string(op)+" requested", slog.String("tenant_id", tenant.String()),
		slog.String("state", string(res.Field.State)), slog.Bool("replayed", res.Replayed))
	return out, nil
}

// fieldIndexChangeError maps a promote error to its problem. No path value
// or the reason is echoed (the registry's fixed text only); an unknown
// tenant, type or field is the same 404, so another tenant's existence never
// shows.
func fieldIndexChangeError(err error) error {
	var quota *promote.QuotaError
	switch {
	case errors.Is(err, promote.ErrNotFound):
		return &problemError{problem.NotFound, nil, err}
	case errors.Is(err, promote.ErrNoReason):
		return &problemError{problem.ValidationFailed, []problem.FieldError{invalid("/reason", "required")}, err}
	case errors.Is(err, promote.ErrNotFilterable):
		return &problemError{problem.FieldNotFilterable, nil, err}
	case errors.Is(err, promote.ErrBusy):
		return &problemError{problem.FieldIndexBusy, nil, err}
	case errors.Is(err, promote.ErrNotPromotable):
		return &problemError{problem.FieldNotPromotable, nil, err}
	case errors.As(err, &quota):
		return &problemError{problem.IndexQuotaExceeded, nil, err}
	case errors.Is(err, promote.ErrKeyReuse):
		return &problemError{problem.IdempotencyKeyReuse, nil, err}
	case errors.Is(err, promote.ErrNoOperator):
		return errNoPrincipal
	}
	return err
}

// GetFieldIndex serves GET
// /api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}: the
// field's registry row, so an operator sees a promotion reach ready. Only an
// operator reaches it (operatorAuth); the tenant is the path's.
func (h *handlers) GetFieldIndex(ctx context.Context, req api.GetFieldIndexRequestObject) (api.GetFieldIndexResponseObject, error) {
	if _, ok := ctx.Value(operatorCtxKey{}).(operatorCall); !ok {
		return nil, errNoPrincipal
	}
	if h.fieldIndexPool == nil {
		return nil, notImplemented()
	}
	if req.Tenant == uuid.Nil {
		return nil, &problemError{problem.NotFound, nil, errors.New("nil tenant")}
	}
	var f promote.Field
	err := tenancy.InTenantTx(ctx, h.fieldIndexPool, req.Tenant, func(tx pgx.Tx) error {
		var err error
		f, err = promote.Get(ctx, tx, req.Tenant, req.Type, req.Field)
		return err
	})
	if err != nil {
		return nil, fieldIndexChangeError(err)
	}
	out := api.FieldIndexAssignment{
		Field:     f.FieldKey,
		ValueType: api.FieldIndexAssignmentValueType(f.ValueType),
		State:     api.FieldIndexAssignmentState(f.State),
		Storage:   api.FieldIndexAssignmentStorage(f.Storage),
	}
	if f.Slot != nil {
		n := int(*f.Slot)
		out.Slot = &n
	}
	return api.GetFieldIndex200JSONResponse(out), nil
}
