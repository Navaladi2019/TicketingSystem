package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
)

// The tenant's two-person setting (ADR-012-A1 A1-12, TICK-1422). Tenant admin
// only, own tenant only.

func (r settingResponse) VisitGetTenantAccessTwoPersonResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r settingResponse) VisitPutTenantAccessTwoPersonResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *staleSettingResponse) VisitPutTenantAccessTwoPersonResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.GetTenantAccessTwoPersonResponseObject = settingResponse{}
	_ api.PutTenantAccessTwoPersonResponseObject = settingResponse{}
	_ api.PutTenantAccessTwoPersonResponseObject = (*staleSettingResponse)(nil)
)

func twoPersonResponse(on bool) (settingResponse, error) {
	b, err := json.Marshal(struct {
		Enabled bool `json:"enabled"`
	}{on})
	if err != nil {
		return settingResponse{}, err
	}
	e, err := tenantsettings.AccessTwoPersonETag(on)
	return settingResponse{b, e}, err
}

// GetTenantAccessTwoPerson serves
// GET /api/v1/tenant/settings/access-two-person.
func (h *handlers) GetTenantAccessTwoPerson(ctx context.Context, _ api.GetTenantAccessTwoPersonRequestObject) (api.GetTenantAccessTwoPersonResponseObject, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return nil, err
	}
	var on bool
	if err := h.asAdmin(ctx, p, func(tx pgx.Tx) (err error) {
		on, err = h.tsStore.AccessTwoPerson(ctx, tx, p.TenantID)
		return err
	}); err != nil {
		return nil, tenantSettingsError(err)
	}
	resp, err := twoPersonResponse(on)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// PutTenantAccessTwoPerson serves
// PUT /api/v1/tenant/settings/access-two-person. The check order is admin
// (403), If-Match (428), body (422), ETag (412), then the second approval
// that turning it off needs (409).
func (h *handlers) PutTenantAccessTwoPerson(ctx context.Context, req api.PutTenantAccessTwoPersonRequestObject) (api.PutTenantAccessTwoPersonResponseObject, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var (
		resp settingResponse
		on   bool
	)
	err = h.asAdmin(ctx, p, func(tx pgx.Tx) error {
		match, ok := tenantsettings.ParseIfMatch(req.Params.IfMatch)
		if !ok {
			return errIfMatchRequired
		}
		fields, fe := decodeBody(raw)
		var value *bool
		if fe != nil || json.Unmarshal(fields["enabled"], &value) != nil || value == nil {
			return &problemError{problem.InvalidAccessPolicy, []problem.FieldError{invalid("/enabled", authz.RuleType)}, errors.New("invalid access-two-person body")}
		}
		on = *value
		if err := h.tsStore.SetAccessTwoPerson(ctx, tx, p.TenantID, on, p.PrincipalID, match); err != nil {
			return err
		}
		var err error
		if resp, err = twoPersonResponse(on); err != nil {
			return err
		}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutTenantAccessTwoPersonResponse)
	})
	var stale *tenantsettings.ConflictError
	switch {
	case errors.As(err, &stale):
		return h.staleSetting(ctx, stale), nil
	case errors.Is(err, tenantsettings.ErrNeedsApproval):
		return nil, &authz.SecondApprovalError{}
	case err != nil:
		return nil, tenantSettingsError(err)
	}
	h.log.InfoContext(ctx, "tenant two-person rule set", slog.String("tenant_id", p.TenantID.String()), slog.Bool("enabled", on))
	return resp, nil
}
