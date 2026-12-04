package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/embeddingclients"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Embedding-client endpoints (TICK-815, S23 P8-10; ADR-007 D2, D13;
// ADR-007-A1 D1-A1.3, D1-A1.7): a tenant admin enables a registered host app
// for the tenant (PUT) and reads the tenant's row back (GET). Both are tenant
// admin only: authz.RequireTenantAdminTx, first, inside the one transaction,
// the right that other tenant-admin settings use. The tenant is the token's
// and nothing in a body or path changes it (I2).

// embeddingClientBody is the JSON of an EmbeddingClient. OrganizationAlias
// and IdPHint are computed from the caller's tenant id and read from no
// table (D1-A1.3).
type embeddingClientBody struct {
	ClientID          string    `json:"client_id"`
	State             string    `json:"state"`
	AllowedOrigins    []string  `json:"allowed_origins"`
	RateLimitShare    float64   `json:"rate_limit_share"`
	Version           int64     `json:"version"`
	OrganizationAlias string    `json:"organization_alias"`
	IdPHint           string    `json:"idp_hint"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// embeddingClientResponse is a 200 EmbeddingClient with its ETag.
type embeddingClientResponse struct {
	row      *embeddingclients.Row
	tenantID uuid.UUID
}

func (r embeddingClientResponse) write(w http.ResponseWriter) error {
	origins := r.row.AllowedOrigins
	if origins == nil {
		origins = []string{}
	}
	b, err := json.Marshal(embeddingClientBody{
		ClientID: r.row.ClientID, State: r.row.State, AllowedOrigins: origins, RateLimitShare: r.row.Share,
		Version:           r.row.Version,
		OrganizationAlias: onboard.Alias(r.tenantID), IdPHint: keycloak.TenantIdPAlias(r.tenantID),
		CreatedAt: r.row.CreatedAt.UTC(), UpdatedAt: r.row.UpdatedAt.UTC(),
	})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("ETag", etag(r.row.Version))
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(b)
	return err
}

func (r embeddingClientResponse) VisitGetEmbeddingClientResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r embeddingClientResponse) VisitPutEmbeddingClientResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *notFoundResponse) VisitGetEmbeddingClientResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *versionConflictResponse) VisitPutEmbeddingClientResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

var (
	_ api.GetEmbeddingClientResponseObject = embeddingClientResponse{}
	_ api.PutEmbeddingClientResponseObject = embeddingClientResponse{}
	_ api.GetEmbeddingClientResponseObject = (*notFoundResponse)(nil)
	_ api.PutEmbeddingClientResponseObject = (*versionConflictResponse)(nil)
)

// GetEmbeddingClient serves GET /api/v1/embedding-clients/{client_id}. Check
// order: admin (403, before any lookup, so a known and an unknown client_id
// answer alike), then the registry and the tenant's row. An unknown client,
// a retired one and a registered one the tenant has no row for give the one
// 404. A 200 writes its audit entry in the same transaction; a 403 or a 404
// writes none.
func (h *handlers) GetEmbeddingClient(ctx context.Context, req api.GetEmbeddingClientRequestObject) (api.GetEmbeddingClientResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var row *embeddingclients.Row
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if impossibleClientID(req.ClientId) {
			return embeddingclients.ErrNotFound // cannot exist, and must not reach the database
		}
		row, err = h.ecStore.Read(ctx, tx, p.TenantID, req.ClientId, p.PrincipalID)
		return err
	})
	switch {
	case errors.Is(err, embeddingclients.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, h.embeddingClientError(err)
	}
	return embeddingClientResponse{row: row, tenantID: p.TenantID}, nil
}

// impossibleClientID reports a client id that no registry row can have
// (embedding_client_registry_client_id_check); it must not reach the
// database.
func impossibleClientID(id string) bool {
	return id == "" || len(id) > 255 || !utf8.ValidString(id) || strings.IndexByte(id, 0) >= 0
}

// putField reports whether name is a member a PUT body may carry.
func putField(name string) bool {
	return name == "state" || name == "allowed_origins" || name == "rate_limit_share"
}

// embeddingClientInput is a parsed PUT body.
type embeddingClientInput struct {
	state   string
	origins []string
	share   *float64
}

// parseEmbeddingClient reads {state, allowed_origins, rate_limit_share?}. A
// member outside those three, among them organization_alias, idp_hint and
// created_by, is 400 unknown_field, with no member echoed. Any other refusal
// is 400 validation_failed with a pointer into the request; no input is
// echoed.
func parseEmbeddingClient(raw json.RawMessage, dev bool) (embeddingClientInput, *problemError) {
	var in embeddingClientInput
	fields, fe := decodeBody(raw)
	if fe != nil {
		return in, &problemError{problem.ValidationFailed, []problem.FieldError{*fe}, errors.New("invalid embedding client body")}
	}
	for name := range fields {
		if !putField(name) {
			return in, &problemError{problem.UnknownField, nil, errors.New("unknown field in embedding client body")}
		}
	}
	bad := func(pointer, rule string) (embeddingClientInput, *problemError) {
		return in, &problemError{problem.ValidationFailed, []problem.FieldError{invalid(pointer, rule)}, errors.New("invalid embedding client body")}
	}
	rawState, present := fields["state"]
	switch {
	case !present:
		return bad("/state", "required")
	case json.Unmarshal(rawState, &in.state) != nil:
		return bad("/state", "type")
	case !embeddingclients.ValidState(in.state):
		return bad("/state", "enum")
	}
	rawOrigins, present := fields["allowed_origins"]
	if !present {
		return bad("/allowed_origins", "required")
	}
	var origins []json.RawMessage
	if err := json.Unmarshal(rawOrigins, &origins); err != nil || origins == nil {
		return bad("/allowed_origins", "type")
	}
	if len(origins) > embeddingclients.MaxOrigins {
		return bad("/allowed_origins", "max_items")
	}
	seen := map[string]bool{}
	in.origins = make([]string, 0, len(origins))
	for i, ro := range origins {
		var o string
		pointer := "/allowed_origins/" + strconv.Itoa(i)
		if json.Unmarshal(ro, &o) != nil {
			return bad(pointer, "type")
		}
		if !embeddingclients.ValidOrigin(o, dev) {
			return bad(pointer, "origin")
		}
		if seen[o] {
			return bad(pointer, "unique")
		}
		seen[o] = true
		in.origins = append(in.origins, o)
	}
	if rawShare, present := fields["rate_limit_share"]; present {
		var share float64
		if json.Unmarshal(rawShare, &share) != nil {
			return bad("/rate_limit_share", "type")
		}
		// numeric(3,2): above 0, at most 1, two decimals at most.
		if !(share > 0 && share <= 1) || math.Abs(share*100-math.Round(share*100)) > 1e-9 {
			return bad("/rate_limit_share", "range")
		}
		share = math.Round(share*100) / 100
		in.share = &share
	}
	return in, nil
}

// PutEmbeddingClient serves PUT /api/v1/embedding-clients/{client_id}. Check
// order: admin (403), body (400), registry (404
// embedding_client_not_registered), If-Match missing on an existing row
// (428), stale (412). The create or update and its audit entry are one
// transaction; created_by is the token's principal.
func (h *handlers) PutEmbeddingClient(ctx context.Context, req api.PutEmbeddingClientRequestObject) (api.PutEmbeddingClientResponseObject, error) {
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
	var row *embeddingclients.Row
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		in, perr := parseEmbeddingClient(raw, h.devOrigins)
		if perr != nil {
			return perr
		}
		if impossibleClientID(req.ClientId) {
			return embeddingclients.ErrNotRegistered
		}
		versions, haveMatch := ifMatchVersions(req.Params.IfMatch)
		var err error
		row, err = h.ecStore.Put(ctx, tx, embeddingclients.PutInput{
			TenantID: p.TenantID, ClientID: req.ClientId, AllowedOrigins: in.origins, State: in.state, Share: in.share,
			By: p.PrincipalID, ExpectedVersions: versions, HaveIfMatch: haveMatch,
		})
		if err != nil {
			return err
		}
		return idempotency.CompleteInTx(ctx, tx, embeddingClientResponse{row, p.TenantID}.VisitPutEmbeddingClientResponse)
	})
	var conflict *embeddingclients.ConflictError
	switch {
	case errors.As(err, &conflict):
		return h.versionConflict(ctx, conflict.Current), nil
	case err != nil:
		return nil, h.embeddingClientError(err)
	}
	h.log.InfoContext(ctx, "embedding client written",
		slog.String("tenant_id", p.TenantID.String()), slog.String("client_id", row.ClientID), slog.Int64("version", row.Version))
	return embeddingClientResponse{row, p.TenantID}, nil
}

// embeddingClientError maps a store error to its problem; an error it does
// not know is returned as is (500).
func (h *handlers) embeddingClientError(err error) error {
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, embeddingclients.ErrNotRegistered):
		return &problemError{problem.EmbeddingClientNotRegistered, nil, err}
	case errors.Is(err, embeddingclients.ErrIfMatchRequired):
		return &problemError{problem.IfMatchRequired, nil, err}
	}
	return err
}
