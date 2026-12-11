package server

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings/theme"
)

// The tenant brand theme (ADR-007-A2 A2-5, § Theme; TICK-1406): GET and PUT
// /api/v1/tenant/settings/theme. GET is open to every signed-in user of the
// tenant (the hosted portal applies the theme for a requester); PUT is tenant
// admin only. The tenant is the token's.
// The grammar and the contrast check run before the row is locked, so a refusal
// never reaches the database.

func (r settingResponse) VisitGetTenantThemeResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r settingResponse) VisitPutTenantThemeResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *staleSettingResponse) VisitPutTenantThemeResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.GetTenantThemeResponseObject = settingResponse{}
	_ api.PutTenantThemeResponseObject = settingResponse{}
	_ api.PutTenantThemeResponseObject = (*staleSettingResponse)(nil)
)

func themeResponse(t theme.Theme) (settingResponse, error) {
	b, err := t.Canonical()
	if err != nil {
		return settingResponse{}, err
	}
	e, err := tenantsettings.ThemeETag(t)
	return settingResponse{b, e}, err
}

// GetTenantTheme serves GET /api/v1/tenant/settings/theme: any signed-in user of
// the tenant, no role check. The tenant is the token's.
func (h *handlers) GetTenantTheme(ctx context.Context, _ api.GetTenantThemeRequestObject) (api.GetTenantThemeResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var t theme.Theme
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		t, err = h.tsStore.Theme(ctx, tx, p.TenantID)
		return err
	})
	if err != nil {
		return nil, tenantSettingsError(err)
	}
	resp, err := themeResponse(t)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// PutTenantTheme serves PUT /api/v1/tenant/settings/theme. The check order is
// admin (403), If-Match (428), grammar and contrast (422), then the row is
// locked and the ETag compared (412).
func (h *handlers) PutTenantTheme(ctx context.Context, req api.PutTenantThemeRequestObject) (api.PutTenantThemeResponseObject, error) {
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
		t, perr := parseTheme(raw)
		if perr != nil {
			return perr
		}
		stored, err := h.tsStore.SetTheme(ctx, tx, p.TenantID, t, p.PrincipalID, match)
		if err != nil {
			return err
		}
		if resp, err = themeResponse(stored); err != nil {
			return err
		}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutTenantThemeResponse)
	})
	if err != nil {
		var c *tenantsettings.ConflictError
		if errors.As(err, &c) {
			return h.staleSetting(ctx, c), nil
		}
		return nil, tenantSettingsError(err)
	}
	h.log.InfoContext(ctx, "tenant theme set", slog.String("tenant_id", p.TenantID.String()))
	return resp, nil
}

// parseTheme applies the grammar, then the contrast check over the final
// values. A refusal names the mode, the token or the pair, never the value.
func parseTheme(raw json.RawMessage) (theme.Theme, *problemError) {
	t, ierr := theme.Parse(raw)
	if ierr != nil {
		ierr.Token = safeTokenName(ierr.Token)
		return theme.Theme{}, &problemError{problem.ThemeInvalid, []problem.FieldError{{
			Pointer: themePointer(ierr), Rule: ierr.Reason, Reason: ierr.Reason, Token: ierr.Token, Mode: ierr.Mode,
		}}, errors.New("invalid theme")}
	}
	if fails := theme.Contrast(t); len(fails) > 0 {
		f := fails[0]
		return theme.Theme{}, &problemError{problem.ThemeContrast, []problem.FieldError{{
			Pointer: "/" + f.Mode, Rule: "contrast", Mode: f.Mode, Pair: f.Pair, Ratio: f.Ratio, Required: f.Required,
		}}, errors.New("theme contrast too low")}
	}
	return t, nil
}

func themePointer(e *theme.InvalidError) string {
	switch {
	case e.Mode == "":
		return ""
	case e.Token == "":
		return "/" + e.Mode
	}
	return "/" + e.Mode + "/" + e.Token
}

// safeTokenName echoes a token name only when it is plain: a name an admin
// mistyped is useful in the answer, a hostile string is not echoed at all.
func safeTokenName(name string) string {
	if len(name) > 64 {
		return ""
	}
	for i := 0; i < len(name); i++ {
		if c := name[i]; (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return ""
		}
	}
	return name
}
