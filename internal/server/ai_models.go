package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
)

// AI model and settings endpoints (TICK-1350, S37; ADR-012 D7, D-13-21,
// D-13-22), for a tenant admin who is a person (asAdminPerson).

type aiPersonBody struct {
	ID          uuid.UUID `json:"id"`
	DisplayName *string   `json:"display_name"`
}

// aiModelBody is the JSON of an AIModel.
type aiModelBody struct {
	ID                uuid.UUID    `json:"id"`
	Version           int64        `json:"version"`
	Role              string       `json:"role"`
	Adapter           string       `json:"adapter"`
	BaseURL           *string      `json:"base_url"`
	Model             *string      `json:"model"`
	InstallationModel *string      `json:"installation_model"`
	Region            *string      `json:"region"`
	PriceInput        *int64       `json:"price_input_micros"`
	PriceOutput       *int64       `json:"price_output_micros"`
	State             string       `json:"state"`
	CreatedBy         aiPersonBody `json:"created_by"`
	CreatedAt         time.Time    `json:"created_at"`
}

func newAIModelBody(m settings.Model) aiModelBody {
	state := "superseded"
	if m.Active {
		state = "active"
	}
	return aiModelBody{
		ID: m.ID, Version: m.Version, Role: m.Role, Adapter: m.Adapter, BaseURL: m.BaseURL, Model: m.Model,
		InstallationModel: m.InstallationModel, Region: m.Region, PriceInput: m.PriceInput, PriceOutput: m.PriceOutput,
		State: state, CreatedBy: aiPersonBody(m.CreatedBy), CreatedAt: m.CreatedAt.UTC(),
	}
}

func newAIModelBodies(models []settings.Model) []aiModelBody {
	out := []aiModelBody{} // [] in JSON, never null
	for _, m := range models {
		out = append(out, newAIModelBody(m))
	}
	return out
}

// aiResponse is any answer of these endpoints that is not a problem.
type aiResponse struct {
	status int
	// version is the ETag's, or negative for none.
	version int64
	body    any
}

func (r aiResponse) write(w http.ResponseWriter) error {
	if r.version >= 0 {
		w.Header().Set("ETag", etag(r.version))
	}
	return writeJSON(w, r.status, r.body)
}

func (r aiResponse) VisitListAIModelsResponse(w http.ResponseWriter) error      { return r.write(w) }
func (r aiResponse) VisitCreateAIModelResponse(w http.ResponseWriter) error     { return r.write(w) }
func (r aiResponse) VisitGetAIModelResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r aiResponse) VisitPutAIModelResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r aiResponse) VisitGetAIModelOptionsResponse(w http.ResponseWriter) error { return r.write(w) }
func (r aiResponse) VisitGetAISettingsResponse(w http.ResponseWriter) error     { return r.write(w) }
func (r aiResponse) VisitPutAISettingsResponse(w http.ResponseWriter) error     { return r.write(w) }

func (r *notFoundResponse) VisitGetAIModelResponse(w http.ResponseWriter) error { return r.write(w) }
func (r *notFoundResponse) VisitPutAIModelResponse(w http.ResponseWriter) error { return r.write(w) }

func (r *versionConflictResponse) VisitPutAIModelResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

func (r *versionConflictResponse) VisitPutAISettingsResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

// ListAIModels serves GET /api/v1/ai/models.
func (h *handlers) ListAIModels(ctx context.Context, _ api.ListAIModelsRequestObject) (api.ListAIModelsResponseObject, error) {
	var models []settings.Model
	err := h.asAdminPerson(ctx, func(tx pgx.Tx, _ identity.Principal) (err error) {
		models, err = settings.ListModels(ctx, tx)
		return err
	})
	if err != nil {
		return nil, aiError(err)
	}
	return aiResponse{http.StatusOK, -1, map[string]any{"items": newAIModelBodies(models)}}, nil
}

// GetAIModel serves GET /api/v1/ai/models/{id}.
func (h *handlers) GetAIModel(ctx context.Context, req api.GetAIModelRequestObject) (api.GetAIModelResponseObject, error) {
	var versions []settings.Model
	err := h.asAdminPerson(ctx, func(tx pgx.Tx, _ identity.Principal) (err error) {
		versions, err = settings.ModelVersions(ctx, tx, aiModelID(req.Id))
		return err
	})
	if errors.Is(err, settings.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, aiError(err)
	}
	return aiResponse{http.StatusOK, versions[0].Version, struct {
		aiModelBody
		Versions []aiModelBody `json:"versions"`
	}{newAIModelBody(versions[0]), newAIModelBodies(versions)}}, nil
}

// CreateAIModel serves POST /api/v1/ai/models.
func (h *handlers) CreateAIModel(ctx context.Context, req api.CreateAIModelRequestObject) (api.CreateAIModelResponseObject, error) {
	resp, err := h.writeAIModel(ctx, rawBody(req.Body), http.StatusCreated,
		func(tx pgx.Tx, _ settings.ModelInput) error { return settings.CheckCreate(ctx, tx) },
		func(tx pgx.Tx, in settings.ModelInput, by uuid.UUID) (settings.Model, error) {
			return h.ai.CreateModel(ctx, tx, in, by)
		}, settings.RefuseHostApp)
	if err != nil {
		return nil, aiError(err)
	}
	return resp, nil
}

// PutAIModel serves PUT /api/v1/ai/models/{id}.
func (h *handlers) PutAIModel(ctx context.Context, req api.PutAIModelRequestObject) (api.PutAIModelResponseObject, error) {
	id := aiModelID(req.Id)
	match, sent := matchVersion(req.Params.IfMatch)
	resp, err := h.writeAIModel(ctx, rawBody(req.Body), http.StatusOK,
		func(tx pgx.Tx, in settings.ModelInput) error {
			return h.ai.CheckChange(ctx, tx, id, match, in)
		},
		func(tx pgx.Tx, in settings.ModelInput, by uuid.UUID) (settings.Model, error) {
			return h.ai.ReplaceModel(ctx, tx, id, match, in, by)
		}, func(context.Context) error { return nil })
	if conflict, ok := errors.AsType[*settings.ConflictError](err); ok && sent {
		return h.versionConflict(ctx, conflict.Current), nil
	}
	if errors.Is(err, settings.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, aiError(err)
	}
	return resp, nil
}

// writeAIModel checks the request in one transaction and writes it in another,
// which checks again. Between them it looks the address up: a transaction never
// waits for DNS. first runs before the body is read. The write, its audit entry
// and the Idempotency-Key's completion are one transaction.
func (h *handlers) writeAIModel(ctx context.Context, raw json.RawMessage, status int,
	check func(pgx.Tx, settings.ModelInput) error,
	write func(pgx.Tx, settings.ModelInput, uuid.UUID) (settings.Model, error),
	first func(context.Context) error,
) (aiResponse, error) {
	var in settings.ModelInput
	err := h.asAdminPerson(ctx, func(tx pgx.Tx, _ identity.Principal) error {
		if err := first(ctx); err != nil {
			return err
		}
		var perr *problemError
		if in, perr = parseAIModel(raw); perr != nil {
			return perr
		}
		if err := h.ai.Check(in); err != nil {
			return err
		}
		return check(tx, in)
	})
	if err != nil {
		return aiResponse{}, err
	}
	if u := in.URL(); u != nil {
		if err := telemetry.CheckPublicURL(ctx, u); err != nil {
			return aiResponse{}, err
		}
	}
	var resp aiResponse
	var m settings.Model
	var tenant uuid.UUID
	err = h.asAdminPerson(ctx, func(tx pgx.Tx, p identity.Principal) error {
		var err error
		if m, err = write(tx, in, p.PrincipalID); err != nil {
			return err
		}
		tenant, resp = p.TenantID, aiResponse{status, m.Version, newAIModelBody(m)}
		return idempotency.CompleteInTx(ctx, tx, resp.write)
	})
	if err != nil {
		return aiResponse{}, err
	}
	h.log.InfoContext(ctx, "AI model written",
		slog.String("tenant_id", tenant.String()), slog.String("model_id", m.ID.String()), slog.Int64("version", m.Version), slog.String("role", m.Role))
	return resp, nil
}

// GetAIModelOptions serves GET /api/v1/ai/model-options.
func (h *handlers) GetAIModelOptions(ctx context.Context, _ api.GetAIModelOptionsRequestObject) (api.GetAIModelOptionsResponseObject, error) {
	if err := h.asAdminPerson(ctx, func(pgx.Tx, identity.Principal) error { return nil }); err != nil {
		return nil, aiError(err)
	}
	type installationModel struct {
		Name   string  `json:"name"`
		Region *string `json:"region"`
	}
	models := []installationModel{}
	for _, m := range h.ai.Models() {
		models = append(models, installationModel{m.Name, nullable(m.Region)})
	}
	return aiResponse{http.StatusOK, -1, map[string]any{
		"roles": settings.Roles(), "regions": append([]string{}, h.ai.Regions()...), "installation_models": models,
		"currency": nullable(h.ai.Currency()), "max_price_micros": int64(model.MaxPrice),
	}}, nil
}

func aiSettingsResponse(s settings.Tenant, version int64) aiResponse {
	return aiResponse{http.StatusOK, version, map[string]any{
		"opt_in": s.OptIn, "residency": nullable(s.Residency), "turn_text_retention_days": s.TextRetentionDays, "version": version,
	}}
}

// GetAISettings serves GET /api/v1/ai/settings.
func (h *handlers) GetAISettings(ctx context.Context, _ api.GetAISettingsRequestObject) (api.GetAISettingsResponseObject, error) {
	var resp aiResponse
	err := h.asAdminPerson(ctx, func(tx pgx.Tx, _ identity.Principal) error {
		s, version, err := settings.ReadTenant(ctx, tx)
		resp = aiSettingsResponse(s, version)
		return err
	})
	if err != nil {
		return nil, aiError(err)
	}
	return resp, nil
}

// PutAISettings serves PUT /api/v1/ai/settings.
func (h *handlers) PutAISettings(ctx context.Context, req api.PutAISettingsRequestObject) (api.PutAISettingsResponseObject, error) {
	match, sent := matchVersion(req.Params.IfMatch)
	var resp aiResponse
	var in settings.Tenant
	var tenant uuid.UUID
	err := h.asAdminPerson(ctx, func(tx pgx.Tx, p identity.Principal) error {
		var perr *problemError
		if in, perr = parseAISettings(rawBody(req.Body)); perr != nil {
			return perr
		}
		version, err := h.ai.PutTenant(ctx, tx, match, in, p.PrincipalID)
		if err != nil {
			return err
		}
		tenant, resp = p.TenantID, aiSettingsResponse(in, version)
		return idempotency.CompleteInTx(ctx, tx, resp.write)
	})
	if conflict, ok := errors.AsType[*settings.ConflictError](err); ok && sent {
		return h.versionConflict(ctx, conflict.Current), nil
	}
	if input, ok := errors.AsType[*settings.InputError](err); ok && input.Problem == settings.ProblemInvalid {
		return nil, &problemError{problem.AISettingsInvalid, []problem.FieldError{invalid(input.Pointer, input.Rule)}, err}
	}
	if err != nil {
		return nil, aiError(err)
	}
	h.log.InfoContext(ctx, "AI settings written",
		slog.String("tenant_id", tenant.String()), slog.Bool("opt_in", in.OptIn), slog.Int64("version", resp.version))
	return resp, nil
}

// aiModelID reads a model's id. No model has the nil id, so anything else is
// answered as an unknown model.
func aiModelID(s string) uuid.UUID {
	id, _ := uuid.Parse(s)
	return id
}

// matchVersion returns whether an If-Match names a version, and whether there is
// an If-Match at all.
func matchVersion(ifMatch *string) (match func(int64) bool, sent bool) {
	tags, sent := tenantsettings.ParseIfMatch(ifMatch)
	return func(version int64) bool { return slices.Contains(tags, strconv.FormatInt(version, 10)) }, sent
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// aiMember is one member of a request body.
type aiMember struct {
	name string
	dst  any
	// required members must be present; notNull ones may not be null.
	required, notNull bool
}

// parseAIBody reads the members into their dst. Any other member is 400
// unknown_field; no input is echoed.
func parseAIBody(raw json.RawMessage, members []aiMember) *problemError {
	bad := func(fe problem.FieldError) *problemError {
		return &problemError{problem.ValidationFailed, []problem.FieldError{fe}, errors.New("invalid AI body")}
	}
	fields, fe := decodeBody(raw)
	if fe != nil {
		return bad(*fe)
	}
	for name := range fields {
		if !slices.ContainsFunc(members, func(m aiMember) bool { return m.name == name }) {
			return &problemError{problem.UnknownField, nil, errors.New("unknown field in AI body")}
		}
	}
	for _, m := range members {
		value, present := fields[m.name]
		if !present && m.required {
			return bad(invalid("/"+m.name, "required"))
		}
		if present && (json.Unmarshal(value, m.dst) != nil || m.notNull && string(value) == "null") {
			return bad(invalid("/"+m.name, "type"))
		}
	}
	return nil
}

func parseAIModel(raw json.RawMessage) (settings.ModelInput, *problemError) {
	var in settings.ModelInput
	var adapter string
	var credential any
	// A null leaves a string empty, as if it were left out.
	if err := parseAIBody(raw, []aiMember{
		{"role", &in.Role, true, true},
		{"adapter", &adapter, false, true},
		{"base_url", &in.BaseURL, false, false},
		{"model", &in.Model, false, false},
		{"installation_model", &in.InstallationModel, false, false},
		{"region", &in.Region, false, false},
		{"price_input_micros", &in.PriceInput, false, false},
		{"price_output_micros", &in.PriceOutput, false, false},
		{"credential", &credential, false, false},
	}); err != nil {
		return in, err
	}
	if credential != nil { // TICK-1671 stores it
		return in, &problemError{problem.SecretStoreNotAvailable, nil, errors.New("a model key cannot be stored yet")}
	}
	return in, nil
}

func parseAISettings(raw json.RawMessage) (settings.Tenant, *problemError) {
	var s settings.Tenant
	err := parseAIBody(raw, []aiMember{
		{"opt_in", &s.OptIn, true, true},
		{"residency", &s.Residency, true, false},
		{"turn_text_retention_days", &s.TextRetentionDays, true, true},
	})
	return s, err
}

// aiError maps an error to its problem; one it does not know is returned as is.
func aiError(err error) error {
	if input, ok := errors.AsType[*settings.InputError](err); ok {
		code := map[settings.Problem]problem.Code{
			settings.ProblemInvalid:                  problem.AIModelInvalid,
			settings.ProblemUnknownRole:              problem.UnknownAIRole,
			settings.ProblemUnknownRegion:            problem.UnknownRegion,
			settings.ProblemRegionNotAllowed:         problem.RegionNotAllowed,
			settings.ProblemUnknownInstallationModel: problem.UnknownInstallationModel,
			settings.ProblemPriceNotAllowed:          problem.PriceNotAllowed,
		}[input.Problem]
		return &problemError{code, []problem.FieldError{invalid(input.Pointer, input.Rule)}, err}
	}
	if _, ok := errors.AsType[*settings.ConflictError](err); ok {
		return &problemError{problem.IfMatchRequired, nil, errors.New("an AI change needs If-Match")}
	}
	switch {
	case errors.Is(err, authz.ErrForbidden), errors.Is(err, settings.ErrHostApp):
		return &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, settings.ErrRoleTaken):
		return &problemError{problem.AIRoleTaken, nil, err}
	case errors.Is(err, settings.ErrAgentInstalled):
		return &problemError{problem.AgentInstalled, nil, err}
	case errors.Is(err, telemetry.ErrEgressRefused):
		// One answer whatever the reason, in the log too.
		return &problemError{problem.AIModelURLRefused, []problem.FieldError{invalid("/base_url", "public_https")}, errors.New("AI model address refused")}
	}
	return err
}
