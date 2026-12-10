package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
)

// Tenant settings endpoints (TICK-672, P6-07; ADR-005 §3.6): read and set the
// tenant's numbering time zone. Both are tenant admin only
// (authz.RequireTenantAdminTx, first, inside the one transaction). The tenant
// is the token's: no path, query or body field names another one (I2).

// settingResponse is a 200 with an ETag header; body is the JSON document.
type settingResponse struct {
	body []byte
	etag string
}

func (r settingResponse) write(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("ETag", r.etag)
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(r.body)
	return err
}

func (r settingResponse) VisitGetTenantTimeZoneResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r settingResponse) VisitPutTenantTimeZoneResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r settingResponse) VisitGetTenantDisplayNameResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r settingResponse) VisitPutTenantDisplayNameResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.GetTenantTimeZoneResponseObject    = settingResponse{}
	_ api.PutTenantTimeZoneResponseObject    = settingResponse{}
	_ api.GetTenantDisplayNameResponseObject = settingResponse{}
	_ api.PutTenantDisplayNameResponseObject = settingResponse{}
)

func timeZoneResponse(zone string) (settingResponse, error) {
	b, err := json.Marshal(struct {
		TimeZone string `json:"time_zone"`
	}{zone})
	if err != nil {
		return settingResponse{}, err
	}
	e, err := tenantsettings.TimeZoneETag(zone)
	return settingResponse{b, e}, err
}

func displayNameResponse(name *string) (settingResponse, error) {
	b, err := json.Marshal(struct {
		DisplayName *string `json:"display_name"`
	}{name})
	if err != nil {
		return settingResponse{}, err
	}
	e, err := tenantsettings.DisplayNameETag(name)
	return settingResponse{b, e}, err
}

// staleSettingResponse is the 412: the problem with the current ETag in the
// header and in detail. Nothing was written.
type staleSettingResponse struct {
	body problem.Body
	etag string
}

func (r *staleSettingResponse) write(w http.ResponseWriter) error {
	out, err := json.Marshal(r.body)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", problem.ContentType)
	w.Header().Set("ETag", r.etag)
	w.WriteHeader(r.body.Status)
	_, err = w.Write(out)
	return err
}

func (r *staleSettingResponse) VisitPutTenantTimeZoneResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *staleSettingResponse) VisitPutTenantDisplayNameResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.PutTenantTimeZoneResponseObject    = (*staleSettingResponse)(nil)
	_ api.PutTenantDisplayNameResponseObject = (*staleSettingResponse)(nil)
)

func (h *handlers) staleSetting(ctx context.Context, c *tenantsettings.ConflictError) *staleSettingResponse {
	b := h.reg.Body(ctx, problem.VersionConflict)
	b.Detail = fmt.Sprintf("%s Current ETag: %s.", b.Detail, c.CurrentETag)
	return &staleSettingResponse{body: b, etag: c.CurrentETag}
}

// GetTenantTimeZone serves GET /api/v1/tenant/settings/time-zone.
func (h *handlers) GetTenantTimeZone(ctx context.Context, _ api.GetTenantTimeZoneRequestObject) (api.GetTenantTimeZoneResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var zone string
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		// Tenant admin only (ADR-013-E2 E2-4); members get the zone from Me.
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		zone, err = h.tsStore.TimeZone(ctx, tx, p.TenantID)
		return err
	})
	if err != nil {
		return nil, tenantSettingsError(err)
	}
	resp, err := timeZoneResponse(zone)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// PutTenantTimeZone serves PUT /api/v1/tenant/settings/time-zone. The check
// order is admin (403), If-Match (428), body (422), then the row is locked and
// the ETag compared (412).
func (h *handlers) PutTenantTimeZone(ctx context.Context, req api.PutTenantTimeZoneRequestObject) (api.PutTenantTimeZoneResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var resp settingResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		match, ok := tenantsettings.ParseIfMatch(req.Params.IfMatch)
		if !ok {
			return errIfMatchRequired
		}
		name, perr := parseTimeZone(raw)
		if perr != nil {
			return perr
		}
		zone, err := h.tsStore.SetTimeZone(ctx, tx, p.TenantID, name, p.PrincipalID, match)
		if err != nil {
			return err
		}
		if resp, err = timeZoneResponse(zone); err != nil {
			return err
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutTenantTimeZoneResponse)
	})
	if err != nil {
		var c *tenantsettings.ConflictError
		if errors.As(err, &c) {
			return h.staleSetting(ctx, c), nil
		}
		return nil, tenantSettingsError(err)
	}
	h.log.InfoContext(ctx, "tenant time zone set", slog.String("tenant_id", p.TenantID.String()))
	return resp, nil
}

// GetTenantDisplayName serves GET /api/v1/tenant/settings/display-name.
func (h *handlers) GetTenantDisplayName(ctx context.Context, _ api.GetTenantDisplayNameRequestObject) (api.GetTenantDisplayNameResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var name *string
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		name, err = h.tsStore.DisplayName(ctx, tx, p.TenantID)
		return err
	})
	if err != nil {
		return nil, tenantSettingsError(err)
	}
	resp, err := displayNameResponse(name)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// PutTenantDisplayName serves PUT /api/v1/tenant/settings/display-name, with
// the check order of PutTenantTimeZone. The name is never logged or echoed.
func (h *handlers) PutTenantDisplayName(ctx context.Context, req api.PutTenantDisplayNameRequestObject) (api.PutTenantDisplayNameResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var resp settingResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		match, ok := tenantsettings.ParseIfMatch(req.Params.IfMatch)
		if !ok {
			return errIfMatchRequired
		}
		name, perr := parseDisplayName(raw)
		if perr != nil {
			return perr
		}
		stored, err := h.tsStore.SetDisplayName(ctx, tx, p.TenantID, name, p.PrincipalID, match)
		if err != nil {
			return err
		}
		if resp, err = displayNameResponse(stored); err != nil {
			return err
		}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutTenantDisplayNameResponse)
	})
	if err != nil {
		var c *tenantsettings.ConflictError
		if errors.As(err, &c) {
			return h.staleSetting(ctx, c), nil
		}
		return nil, tenantSettingsError(err)
	}
	h.log.InfoContext(ctx, "tenant display name set", slog.String("tenant_id", p.TenantID.String()))
	return resp, nil
}

// parseDisplayName reads {display_name}: a string sets it, null clears it
// (nil). A missing key, an empty string, another type or a policy refusal is a
// 422 naming /display_name; the value is never echoed. The returned name is
// the NFC, trimmed value.
func parseDisplayName(raw json.RawMessage) (*string, *problemError) {
	bad := func(rule string) *problemError {
		return &problemError{problem.InvalidDisplayName, []problem.FieldError{invalid("/display_name", rule)}, errors.New("invalid display name")}
	}
	fields, fe := decodeBody(raw)
	if fe != nil {
		return nil, &problemError{problem.InvalidDisplayName, []problem.FieldError{*fe}, errors.New("invalid display name")}
	}
	rawName, present := fields["display_name"]
	if !present {
		return nil, bad("required")
	}
	if bytes.Equal(bytes.TrimSpace(rawName), []byte("null")) {
		return nil, nil
	}
	var name string
	if json.Unmarshal(rawName, &name) != nil {
		return nil, bad("type")
	}
	n, err := tenantsettings.NormalizeDisplayName(name)
	if err != nil {
		return nil, bad("invalid")
	}
	return &n, nil
}

// parseTimeZone reads {time_zone}. Other fields are ignored. A refusal is a
// 422 naming /time_zone; the value is never echoed.
func parseTimeZone(raw json.RawMessage) (string, *problemError) {
	bad := func(rule string) *problemError {
		return &problemError{problem.InvalidTimeZone, []problem.FieldError{invalid("/time_zone", rule)}, errors.New("invalid time zone")}
	}
	fields, fe := decodeBody(raw)
	if fe != nil {
		return "", &problemError{problem.InvalidTimeZone, []problem.FieldError{*fe}, errors.New("invalid time zone")}
	}
	rawName, present := fields["time_zone"]
	if !present {
		return "", bad("required")
	}
	var name string
	if json.Unmarshal(rawName, &name) != nil {
		return "", bad("type")
	}
	if tenantsettings.CheckTimeZone(name) != nil {
		return "", bad("invalid")
	}
	return name, nil
}

// tenantSettingsError maps a settings error to its problem; an error it does
// not know is returned as is (500).
func tenantSettingsError(err error) error {
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, errIfMatchRequired):
		return &problemError{problem.IfMatchRequired, nil, err}
	case errors.Is(err, tenantsettings.ErrDisplayNameCheck):
		// The CHECK backstop: the Go policy let a value through that the
		// database refused. The same 422; the value is never echoed or logged.
		return &problemError{problem.InvalidDisplayName, []problem.FieldError{invalid("/display_name", "invalid")}, err}
	case errors.Is(err, tenantsettings.ErrNotUserPrincipal):
		return &problemError{problem.Forbidden, nil, err} // an integration principal has no preferences (ADR-013-A1 A1-2d)
	case errors.Is(err, tenantsettings.ErrNotFound):
		return &problemError{problem.InternalError, nil, err} // the caller's own tenant row is missing
	}
	return err
}
