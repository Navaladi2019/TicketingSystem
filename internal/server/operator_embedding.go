package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

// WithOperatorEmbeddingClients turns POST /api/v1/operator/embedding-clients
// on: admin creates the host app's client in the IdP and p, the nava_onboard
// pool, is where the registry row is written (embedding_client_registry's only
// writer, RFC-017 Q2). Without it the route answers 501.
func WithOperatorEmbeddingClients(p *pgxpool.Pool, admin identity.HostClientAdmin) Option {
	return func(o *options) { o.embeddingPool, o.hostClients = p, admin }
}

const (
	uniqueViolation = "23505"
	// maxHostURIs bounds the lists the OpenAPI schema bounds too.
	maxHostURIs = 20
	// maxIntegrationGroups bounds groups, as the OpenAPI schema does.
	maxIntegrationGroups = 20
)

// tenantNameLike finds what a tenant-derived name looks like inside a
// display_name: t-<uuid> (the organization alias, ADR-007-A1 D1-A1.3),
// idp-<uuid> (its IdP alias), or a bare tenant id. display_name is readable by
// every tenant, so it must not carry one (TICK-810 security review). Only the
// derived names can be checked: no table holds a tenant name, and the
// operator route reads no other tenant's row. The OpenAPI description bans the
// free-text names.
var tenantNameLike = regexp.MustCompile(`(?i)(^|[^0-9a-f])((t|idp)-)?[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}([^0-9a-f]|$)`)

// RegisterEmbeddingClient serves POST /api/v1/operator/embedding-clients
// (S23 P8-09, ADR-007 D1 and D13). A create-or-adopt saga, Keycloak first and
// then Postgres, with no compensation: Keycloak create (or adopt a client the
// platform marked and configured the same way), then the registry row. A crash
// between the two leaves a marked client and no row, and the retry adopts the
// client and inserts the row. Nothing is ever deleted: a delete would not run
// if the process died, and could remove a concurrent request's client.
func (h *handlers) RegisterEmbeddingClient(ctx context.Context, req api.RegisterEmbeddingClientRequestObject) (api.RegisterEmbeddingClientResponseObject, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return nil, errNoPrincipal
	}
	if h.embeddingPool == nil || h.hostClients == nil {
		return nil, notImplemented()
	}
	if req.Body == nil {
		return nil, &problemError{problem.ValidationFailed, []problem.FieldError{{Pointer: "/body", Rule: "required"}}, errors.New("no body")}
	}
	b := *req.Body
	b.DisplayName = strings.TrimSpace(b.DisplayName)
	bad, refused := validateRegistration(b)
	if len(bad) > 0 {
		return nil, &problemError{problem.ValidationFailed, bad, errors.New("invalid embedding client")}
	}
	if len(refused) > 0 {
		return nil, &problemError{problem.InvalidEmbeddingClient, refused, errors.New("embedding client refused")}
	}
	// A first-party id skips the client gate (tenant opt-in and origin check),
	// so no host app may take one, whether or not the realm holds it.
	if slices.Contains(h.firstParty, b.ClientId) {
		return nil, &problemError{problem.EmbeddingClientExists, nil, errors.New("client_id is a first-party client")}
	}
	if string(b.Kind) == embedding.KindIntegration {
		return h.registerIntegrationClient(ctx, call, req.Params.IdempotencyKey, b)
	}
	spec := identity.HostClientSpec{ClientID: b.ClientId, DisplayName: b.DisplayName, RedirectURIs: b.RedirectUris, WebOrigins: b.WebOrigins}
	if err := h.hostClients.EnsureHostClient(ctx, spec); err != nil {
		if errors.Is(err, identity.ErrClientConflict) {
			return nil, &problemError{problem.EmbeddingClientExists, nil, err}
		}
		return nil, err
	}
	entry := operatorRegistration{
		Operator: call.operator, ClientID: b.ClientId, DisplayName: b.DisplayName, Kind: string(b.Kind),
		Hash: registrationHash(call.operator.PrincipalID, req.Params.IdempotencyKey, call.hash),
	}
	// The registry row decides whether this is a replay: its hash is the
	// request that wrote it. A client that exists without a row (a crash
	// between the two writes) is adopted by whichever request inserts the row
	// first; the other, whatever its key, finds the row and is 409.
	if _, err := h.insertRegistration(ctx, entry); err != nil {
		return nil, err
	}
	return api.RegisterEmbeddingClient201JSONResponse(api.EmbeddingClientRegistration{
		ClientId: b.ClientId, DisplayName: b.DisplayName, Kind: api.EmbeddingClientRegistrationKind(b.Kind),
		State: api.EmbeddingClientRegistrationState(embedding.RegistryStateActive),
	}), nil
}

// insertRegistration writes the registry row, with the request's hash, and the
// operator's audit record in one transaction. When the row already exists
// (23505) it reads the row's hash: the same hash is this request's replay and
// nothing more is written; any other (or none) is 409 embedding_client_exists.
// inserted is true only when this call wrote the row.
func (h *handlers) insertRegistration(ctx context.Context, e operatorRegistration) (inserted bool, _ error) {
	tx, err := h.embeddingPool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	_, err = tx.Exec(ctx, `INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by, registration_hash) VALUES ($1, $2, $3, $4, $5)`,
		e.ClientID, e.DisplayName, e.Kind, e.Operator.PrincipalID, e.Hash)
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == uniqueViolation {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		var have *string
		if err := h.embeddingPool.QueryRow(ctx, `SELECT registration_hash FROM embedding_client_registry WHERE client_id = $1`, e.ClientID).Scan(&have); err != nil {
			return false, err
		}
		if have != nil && *have == e.Hash {
			return false, nil
		}
		return false, &problemError{problem.EmbeddingClientExists, nil, errors.New("client_id already registered")}
	}
	if err != nil {
		return false, err
	}
	if err := h.recordOperatorRegistration(ctx, tx, e); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// operatorRegistration is what the audit record of a registration carries.
type operatorRegistration struct {
	Operator                          identity.Operator
	ClientID, DisplayName, Kind, Hash string
	// TenantID is set for an integration client only.
	TenantID string
}

// recordOperatorRegistration writes the registration's platform audit entry
// (ADR-004-A3, PA-5): one platform_audit_log row (create, subject
// embedding_client_registry, key client_id, source system) in the registry
// row's transaction, only on the INSERT path. Nothing is written to any
// tenant's audit_log. The actor is OperatorActor of the operator
// ResolveOperator returned, carried in e.Operator from the request's context;
// no request member reaches it (PA-8). It also logs the structured operator
// line, with no token material.
func (h *handlers) recordOperatorRegistration(ctx context.Context, tx pgx.Tx, e operatorRegistration) error {
	actor, err := platform.OperatorActor(e.Operator)
	if err != nil {
		return err
	}
	if _, err := platform.AppendPlatform(ctx, tx, platform.PlatformEntry{
		Actor: actor, Action: platform.ActionCreate, SubjectType: subjects.PlatformEmbeddingClientRegistry,
		SubjectKey: e.ClientID, Source: platform.SourceSystem, RequestID: requestid.FromContext(ctx),
		Detail: platform.Change{After: platform.RegistryDetail{
			ClientID: e.ClientID, DisplayName: e.DisplayName, Kind: e.Kind, State: embedding.RegistryStateActive, TenantID: e.TenantID,
		}},
	}); err != nil {
		return err
	}
	h.log.InfoContext(ctx, "operator registered embedding client",
		slog.String("operator_subject", e.Operator.PrincipalID), slog.String("client_id", e.ClientID),
		slog.String("display_name", e.DisplayName), slog.String("request_id", requestid.FromContext(ctx)))
	return nil
}

// registrationHash names one registration request: the operator, the
// Idempotency-Key and the request fingerprint.
func registrationHash(operator, key string, requestHash []byte) string {
	sum := sha256.Sum256([]byte(operator + "\x00" + key + "\x00" + hex.EncodeToString(requestHash)))
	return hex.EncodeToString(sum[:])
}

// validateRegistration checks what the OpenAPI schema cannot. bad are the
// malformed members (400 validation_failed); refused are well-formed values the
// route does not accept (422 invalid_embedding_client): a display_name that
// names a tenant, and a kind not served yet. Malformed input wins, so a body
// with both reports the 400.
func validateRegistration(b api.RegisterEmbeddingClientRequest) (bad, refused []problem.FieldError) {
	// ADR-017 D16: the portal's id is reserved, for either kind.
	if b.ClientId == identity.PortalClientID {
		refused = append(refused, invalid("/client_id", "reserved"))
	}
	if b.DisplayName == "" {
		bad = append(bad, invalid("/display_name", "required"))
	} else if tenantNameLike.MatchString(b.DisplayName) {
		refused = append(refused, invalid("/display_name", "tenant_name"))
	}
	integration := string(b.Kind) == embedding.KindIntegration
	if integration {
		if b.TenantId == nil {
			bad = append(bad, invalid("/tenant_id", "required"))
		}
		if len(b.RedirectUris) != 0 {
			bad = append(bad, invalid("/redirect_uris", "must_be_empty"))
		}
		if len(b.WebOrigins) != 0 {
			bad = append(bad, invalid("/web_origins", "must_be_empty"))
		}
		if b.Groups != nil && len(*b.Groups) > maxIntegrationGroups {
			bad = append(bad, invalid("/groups", "count"))
		}
		return bad, refused
	}
	if b.TenantId != nil || b.Groups != nil {
		bad = append(bad, invalid("/tenant_id", "integration_only"))
	}
	if len(b.RedirectUris) == 0 || len(b.RedirectUris) > maxHostURIs {
		bad = append(bad, invalid("/redirect_uris", "count"))
	}
	for i, u := range b.RedirectUris {
		if !validHostURL(u, false) {
			bad = append(bad, invalid("/redirect_uris/"+strconv.Itoa(i), "invalid_uri"))
		}
	}
	if len(b.WebOrigins) > maxHostURIs {
		bad = append(bad, invalid("/web_origins", "count"))
	}
	for i, u := range b.WebOrigins {
		if !validHostURL(u, true) {
			bad = append(bad, invalid("/web_origins/"+strconv.Itoa(i), "invalid_origin"))
		}
	}
	return bad, refused
}

// validHostURL accepts an absolute https URL, or http for a loopback host
// (local development). It refuses a wildcard, credentials and a fragment; an
// origin also takes no path, query or trailing slash.
func validHostURL(s string, origin bool) bool {
	if s == "" || strings.ContainsAny(s, "*\\ \t\r\n") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawFragment != "" || strings.Contains(s, "#") {
		return false
	}
	switch u.Scheme {
	case "https":
	case "http":
		if h := u.Hostname(); h != "localhost" && h != "127.0.0.1" && h != "::1" {
			return false
		}
	default:
		return false
	}
	if origin && (u.Path != "" || u.RawQuery != "" || u.ForceQuery) {
		return false
	}
	return true
}
