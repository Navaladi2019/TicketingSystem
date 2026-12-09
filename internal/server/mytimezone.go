package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
)

// The caller's own display time zone (ADR-013-A1, TICK-1451): GET and PUT
// /api/v1/me/time-zone. Any signed-in user reads and sets their own; there is
// no role check, and nothing in the path, query, header or body names a
// tenant or a person: the store takes identity.Principal and uses only its
// TenantID and PrincipalID.

// myTimeZoneResponse is a 200 with an ETag header.
type myTimeZoneResponse struct{ settingResponse }

func (r myTimeZoneResponse) VisitGetMyTimeZoneResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r myTimeZoneResponse) VisitPutMyTimeZoneResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.GetMyTimeZoneResponseObject = myTimeZoneResponse{}
	_ api.PutMyTimeZoneResponseObject = myTimeZoneResponse{}
	_ api.PutMyTimeZoneResponseObject = (*staleSettingResponse)(nil)
)

func (r *staleSettingResponse) VisitPutMyTimeZoneResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func newMyTimeZoneResponse(zone *string) (myTimeZoneResponse, error) {
	b, err := json.Marshal(struct {
		TimeZone *string `json:"time_zone"`
	}{zone})
	if err != nil {
		return myTimeZoneResponse{}, err
	}
	e, err := tenantsettings.PrincipalTimeZoneETag(zone)
	return myTimeZoneResponse{settingResponse{b, e}}, err
}

// GetMyTimeZone serves GET /api/v1/me/time-zone.
func (h *handlers) GetMyTimeZone(ctx context.Context, _ api.GetMyTimeZoneRequestObject) (api.GetMyTimeZoneResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var zone *string
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		zone, err = h.tsStore.PrincipalTimeZone(ctx, tx, p)
		return err
	})
	if err != nil {
		return nil, tenantSettingsError(err)
	}
	return newMyTimeZoneResponse(zone)
}

// PutMyTimeZone serves PUT /api/v1/me/time-zone. The check order is body
// members (400), If-Match (428), zone (422), ETag (412), then the kind of the
// principal (403, the foreign key on the write).
func (h *handlers) PutMyTimeZone(ctx context.Context, req api.PutMyTimeZoneRequestObject) (api.PutMyTimeZoneResponseObject, error) {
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
	zone, zoneErr, perr := parseMyTimeZone(raw)
	if perr != nil {
		return nil, perr
	}
	match, ok := tenantsettings.ParseIfMatch(req.Params.IfMatch)
	if !ok {
		return nil, &problemError{problem.IfMatchRequired, nil, errIfMatchRequired}
	}
	if zoneErr != nil {
		return nil, zoneErr
	}
	var resp myTimeZoneResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		stored, err := h.tsStore.SetPrincipalTimeZone(ctx, tx, p, zone, match)
		if err != nil {
			return err
		}
		if resp, err = newMyTimeZoneResponse(stored); err != nil {
			return err
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutMyTimeZoneResponse)
	})
	if err != nil {
		var c *tenantsettings.ConflictError
		switch {
		case errors.As(err, &c):
			return h.staleSetting(ctx, c), nil
		case errors.Is(err, tenantsettings.ErrInvalidTimeZone):
			return nil, myTimeZoneProblem("invalid")
		}
		return nil, tenantSettingsError(err)
	}
	// The zone is a personal preference: logged by tenant only.
	h.log.InfoContext(ctx, "own time zone set", slog.String("tenant_id", p.TenantID.String()))
	return resp, nil
}

func myTimeZoneProblem(rule string) *problemError {
	return &problemError{problem.InvalidTimeZone, []problem.FieldError{invalid("/time_zone", rule)}, errors.New("invalid time zone")}
}

// parseMyTimeZone reads {time_zone}: a string sets it, null clears it (nil).
// A body that is not a JSON object is a 400 validation_failed; a member other
// than time_zone (principal_id, tenant_id) is a 400 unknown_field, with no
// member echoed. A missing key, another type or a name CheckTimeZone refuses
// comes back as zoneErr (a 422 naming /time_zone), for the caller to raise
// after If-Match; the value is never echoed.
func parseMyTimeZone(raw json.RawMessage) (zone *string, zoneErr, bodyErr *problemError) {
	fields, fe := decodeBody(raw)
	if fe != nil {
		return nil, nil, &problemError{problem.ValidationFailed, []problem.FieldError{*fe}, errors.New("invalid time zone body")}
	}
	for name := range fields {
		if name != "time_zone" {
			return nil, nil, &problemError{problem.UnknownField, nil, errors.New("unknown field in time zone body")}
		}
	}
	rawZone, present := fields["time_zone"]
	if !present {
		return nil, myTimeZoneProblem("required"), nil
	}
	if bytes.Equal(bytes.TrimSpace(rawZone), []byte("null")) {
		return nil, nil, nil
	}
	var name string
	if json.Unmarshal(rawZone, &name) != nil {
		return nil, myTimeZoneProblem("type"), nil
	}
	if tenantsettings.CheckTimeZone(name) != nil {
		return nil, myTimeZoneProblem("invalid"), nil
	}
	return &name, nil, nil
}
