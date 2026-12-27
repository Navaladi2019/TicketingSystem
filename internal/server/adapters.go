package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
)

// Connector endpoints (TICK-1667, S85; ADR-023 D16, D17): a tenant admin lists
// the built-in connectors and switches one on, off or to another version. Both
// are for a person only, so that an app or an AI principal in the admin group
// cannot open a way into the tenant. The tenant is the token's.

type adapterVersionBody struct {
	Version      int             `json:"version"`
	Features     []string        `json:"features"`
	ConfigSchema json.RawMessage `json:"config_schema"`
	Deprecated   bool            `json:"deprecated"`
}

// adapterBody is the JSON of an Adapter.
type adapterBody struct {
	Key            string               `json:"key"`
	Name           string               `json:"name"`
	Description    string               `json:"description"`
	Port           string               `json:"port"`
	Versions       []adapterVersionBody `json:"versions"`
	Enabled        bool                 `json:"enabled"`
	AdapterVersion int                  `json:"adapter_version"`
	Config         json.RawMessage      `json:"config"`
	Version        int64                `json:"version"`
}

func newAdapterBody(s catalog.Setting) adapterBody {
	d := s.Current()
	b := adapterBody{
		Key: d.Key, Name: d.Name, Description: d.Description, Port: d.Port,
		Enabled: s.Enabled, AdapterVersion: s.Pin.Version, Config: s.Pin.Config, Version: s.Version,
	}
	for _, v := range s.Versions {
		features := append([]string{}, v.Features...) // [] in JSON, never null
		b.Versions = append(b.Versions, adapterVersionBody{v.Version, features, v.ConfigSchema, v.Deprecated})
	}
	return b
}

// adapterListResponse is a 200 AdapterList.
type adapterListResponse struct {
	Items []adapterBody `json:"items"`
}

func (r adapterListResponse) VisitListAdaptersResponse(w http.ResponseWriter) error {
	return writeAdapterJSON(w, r)
}

// adapterResponse is a 200 Adapter with its ETag.
type adapterResponse struct{ setting catalog.Setting }

func (r adapterResponse) VisitPutAdapterResponse(w http.ResponseWriter) error {
	w.Header().Set("ETag", etag(r.setting.Version))
	return writeAdapterJSON(w, newAdapterBody(r.setting))
}

func writeAdapterJSON(w http.ResponseWriter, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(b)
	return err
}

func (r *notFoundResponse) VisitPutAdapterResponse(w http.ResponseWriter) error { return r.write(w) }

func (r *versionConflictResponse) VisitPutAdapterResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

// asAdminPerson runs fn for a tenant admin who is a person. The caller is
// checked before anything else is read.
func (h *handlers) asAdminPerson(ctx context.Context, fn func(tx pgx.Tx, p identity.Principal) error) error {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return errNoPrincipal
	}
	if h.pool == nil {
		return notImplemented()
	}
	return tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if p.Kind != identity.PrincipalKindUser {
			return authz.ErrForbidden
		}
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		return fn(tx, p)
	})
}

// ListAdapters serves GET /api/v1/adapters.
func (h *handlers) ListAdapters(ctx context.Context, _ api.ListAdaptersRequestObject) (api.ListAdaptersResponseObject, error) {
	resp := adapterListResponse{Items: []adapterBody{}}
	err := h.asAdminPerson(ctx, func(tx pgx.Tx, _ identity.Principal) error {
		settings, err := catalog.List(ctx, tx)
		for _, s := range settings {
			resp.Items = append(resp.Items, newAdapterBody(s))
		}
		return err
	})
	if err != nil {
		return nil, adapterError(err)
	}
	return resp, nil
}

// errAdapterIfMatch means the request names no version.
var errAdapterIfMatch = errors.New("server: a connector change needs If-Match")

// PutAdapter serves PUT /api/v1/adapters/{key}. Check order: the caller (403),
// body (400), connector (404), version and configuration (422), If-Match
// missing (428) or stale (412). The change, its audit entry and the
// Idempotency-Key's completion are one transaction.
func (h *handlers) PutAdapter(ctx context.Context, req api.PutAdapterRequestObject) (api.PutAdapterResponseObject, error) {
	var resp adapterResponse
	var tenant uuid.UUID
	err := h.asAdminPerson(ctx, func(tx pgx.Tx, p identity.Principal) error {
		// Put checks this too; here it comes before the body is read.
		if err := catalog.RefuseHostApp(ctx); err != nil {
			return err
		}
		tenant = p.TenantID
		in, perr := parseAdapter(rawBody(req.Body))
		if perr != nil {
			return perr
		}
		in.Key, in.By = req.Key, p.PrincipalID
		if err := in.Check(); err != nil {
			return err
		}
		// A value that is not a version matches none; it is never 0, which
		// would create the row.
		tags, sent := tenantsettings.ParseIfMatch(req.Params.IfMatch)
		if !sent {
			return errAdapterIfMatch
		}
		in.Match = func(version int64) bool { return slices.Contains(tags, strconv.FormatInt(version, 10)) }
		var err error
		if resp.setting, err = catalog.Put(ctx, tx, in); err != nil {
			return err
		}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutAdapterResponse)
	})
	if conflict, ok := errors.AsType[*catalog.ConflictError](err); ok {
		return h.versionConflict(ctx, conflict.Current), nil
	}
	if errors.Is(err, catalog.ErrUnknown) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, adapterError(err)
	}
	h.log.InfoContext(ctx, "connector setting written",
		slog.String("tenant_id", tenant.String()), slog.String("adapter_key", req.Key), slog.Bool("enabled", resp.setting.Enabled),
		slog.Int("adapter_version", resp.setting.Pin.Version), slog.Int64("version", resp.setting.Version))
	return resp, nil
}

// parseAdapter reads {enabled, adapter_version, config}, all required. Any
// other member is 400 unknown_field; no input is echoed.
func parseAdapter(raw json.RawMessage) (catalog.PutInput, *problemError) {
	var in catalog.PutInput
	bad := func(fe problem.FieldError) (catalog.PutInput, *problemError) {
		return in, &problemError{problem.ValidationFailed, []problem.FieldError{fe}, errors.New("invalid connector body")}
	}
	fields, fe := decodeBody(raw)
	if fe != nil {
		return bad(*fe)
	}
	for name := range fields {
		if name != "enabled" && name != "adapter_version" && name != "config" {
			return in, &problemError{problem.UnknownField, nil, errors.New("unknown field in connector body")}
		}
	}
	// Pointers, so that null is refused.
	var enabled *bool
	var version *int
	var config map[string]json.RawMessage
	for _, m := range []struct {
		name string
		dst  any
		null func() bool
	}{
		{"enabled", &enabled, func() bool { return enabled == nil }},
		{"adapter_version", &version, func() bool { return version == nil }},
		{"config", &config, func() bool { return config == nil }},
	} {
		value, present := fields[m.name]
		if !present {
			return bad(invalid("/"+m.name, "required"))
		}
		if json.Unmarshal(value, m.dst) != nil || m.null() {
			return bad(invalid("/"+m.name, "type"))
		}
	}
	in.Enabled, in.Pin = *enabled, adapter.Pin{Version: *version, Config: fields["config"]}
	return in, nil
}

// adapterError maps an error to its problem; one it does not know is returned
// as is (500).
func adapterError(err error) error {
	if c, ok := errors.AsType[*catalog.ConfigError](err); ok {
		fields := make([]problem.FieldError, 0, len(c.Fields))
		for _, f := range c.Fields {
			fields = append(fields, invalid("/config"+f.Pointer, f.Rule))
		}
		return &problemError{problem.AdapterConfigInvalid, fields, err}
	}
	if secret, ok := errors.AsType[*audit.ErrSecretInDiff](err); ok {
		return &problemError{problem.AdapterConfigInvalid, []problem.FieldError{invalid(string(secret.Path), "secret")}, errors.New("a value looks like a secret")}
	}
	switch {
	case errors.Is(err, authz.ErrForbidden), errors.Is(err, catalog.ErrHostApp):
		return &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, errAdapterIfMatch):
		return &problemError{problem.IfMatchRequired, nil, err}
	case errors.Is(err, catalog.ErrVersionUnsupported):
		return &problemError{problem.AdapterVersionUnsupported, nil, err}
	}
	return err
}
