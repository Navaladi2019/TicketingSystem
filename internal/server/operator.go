package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/numberformats"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/clientgate"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// operatorPrefix is the part of the contract served to operators only. Its
// routes authenticate through the OperatorResolver, never the tenant resolver
// alone (D-P12).
const operatorPrefix = "/api/v1/operator/"

// maxOperatorBody bounds an operator request body; the IdP config is the
// largest field.
const maxOperatorBody = 256 << 10

// Onboarder is the onboarding service the operator route calls.
type Onboarder interface {
	Onboard(ctx context.Context, operator identity.Operator, key string, hash []byte, req onboard.Request) (onboard.Result, error)
}

// Option configures NewHandler.
type Option func(*options)

type options struct {
	// embedBundle serves /embed/v1/ (WithEmbedBundle, TICK-837).
	embedBundle http.Handler
	// console serves the browser console at "/" (WithConsole, TICK-1376).
	console   http.Handler
	operators identity.OperatorResolver
	onboarder Onboarder
	// limitsPool is the nava_onboard pool of the operator's tenant limits route
	// (WithOperatorLimits).
	limitsPool *pgxpool.Pool
	// embeddingPool (nava_onboard) and hostClients serve the operator's
	// host-app registration (WithOperatorEmbeddingClients).
	embeddingPool *pgxpool.Pool
	hostClients   identity.HostClientAdmin
	// fieldIndexPool is the nava_app pool of the operator's promote and
	// demote routes (WithOperatorFieldIndex).
	fieldIndexPool *pgxpool.Pool
	// tenantListPool is the nava_tenant_list pool of the operator's tenant
	// list and lookup routes (WithOperatorTenantList).
	tenantListPool *pgxpool.Pool
	// stateChangePool is the nava_onboard pool of the operator's tenant state
	// change and history routes (WithOperatorTenantState).
	stateChangePool *pgxpool.Pool
	// abandoner serves the operator's cancel of a failed setup
	// (WithOperatorAbandon).
	abandoner Abandoner
	// addressPool and portalDomain serve the operator's support address routes
	// (WithOperatorPortalAddresses).
	addressPool  *pgxpool.Pool
	portalDomain string
	// connections serves the operator's connection routes
	// (WithOperatorExternalConnections).
	connections connectionRoutes
	// newCodesPerDay is WithPortalNewCodesPerDay.
	newCodesPerDay *int
	// operatorOnly makes every route but /api/v1/operator/* answer 404: the
	// nava-onboard process mounts the operator routes only.
	operatorOnly bool
	// portal serves outside users on portal addresses (WithPortal); clock is
	// its limits' clock, set by tests only.
	portal portalsession.Config
	clock  func() time.Time
	// firstParty is NAVA_FIRST_PARTY_CLIENTS (WithFirstPartyClients).
	firstParty []string
	// clientStore replaces the PostgreSQL embedding_client lookup of the client
	// gate; set by tests only (export_test.go).
	clientStore clientgate.Store
	// rate and shared configure the per-tenant limiter (T24).
	rate   config.RateLimit
	shared ratelimit.Limiter
	// pool (nava_app) and cursors serve the tenant routes that read or write
	// the database.
	pool    *pgxpool.Pool
	cursors *cursor.Keyring
	// aclMaxBytes is the access policy byte limit; 0 is the default.
	aclMaxBytes int
	// dateCountLimit is the most already-due records a workflow publish
	// counts; 0 is datesweep.DefaultCountLimit.
	dateCountLimit int
	// stepTypes lists the workflow step types; nil is registry.All.
	stepTypes func() []steptype.Type
	// changeRequestTTL is how long an access change request may wait; 0 is
	// the default.
	changeRequestTTL time.Duration
	// countDelay and skipCount: list test seams, see handlers.
	countDelay time.Duration
	skipCount  bool
	// listStatement: see handlers.
	listStatement func(sql string, args []any)
	// listQuery: see handlers.
	listQuery func(lq pipeline.ListQuery, filter string)
	// listIndexTerm: the I5 mutants' side-table term seam (WithListIndexTerm).
	listIndexTerm IndexTerm
	// countBudgetOverride and countParallel: see handlers.
	countBudgetOverride time.Duration
	countParallel       bool
	// slowListAfter overrides slowDataFilterList; only WithSlowListThreshold
	// (export_test.go) sets it.
	slowListAfter *time.Duration
	// historyCap and historyRows set the record-history cap and its row-count
	// hook of the audit reader. Only tests set them (export_test.go).
	historyCap  int
	historyRows func(int)
	// impactSets overrides the cap on an access dry run's membership sets
	// (WithImpactSets); tests only.
	impactSets int
	// onImpactFold is called before an access dry run counts, after its
	// transaction (WithImpactFold); tests only.
	onImpactFold func(context.Context, uuid.UUID)
	// linkCap overrides the links read cap (WithLinkCap); tests only.
	linkCap      int
	linkPageSize int
	// auditMasker replaces the production read.DefinitionMasker; set by tests only.
	auditMasker read.Masker
	// exportPageSize and exportOnPage override the export's R21 page size and
	// observe its page transactions; set by tests only.
	exportPageSize int
	exportOnPage   func(time.Time, string)
	// auditPool is the nava_audit_reader pool the audit reader reads on
	// (ADR-004-A1 A1-5). Without it the audit routes answer 501.
	auditPool *read.Pool
	// allocPool is the record pipeline's TxRunner pool (WithAllocatorPool).
	allocPool *pgxpool.Pool
	// countPool is the list count's pool (WithCountPool).
	countPool *pgxpool.Pool
	// devOrigins admits http://localhost origins in an embedding client's
	// allowed origins (WithDevOrigins, NAVA_ENV=dev).
	devOrigins bool
	// ai is what the installation offers for AI (WithAI).
	ai *settings.Installation
	// pepper keys the request hashes of secret routes (WithFingerprintPepper).
	pepper []byte
	// categoriesEnabled is the ADR-015 D12 switch.
	categoriesEnabled bool
	// nfGate overrides the number-format publish gate; set by tests only.
	nfGate *numberformats.Gate
	// typePublishCheck overrides the per-type publish authorisation; set by
	// tests only.
	typePublishCheck TypePublishCheck
}

// WithFirstPartyClients sets the Keycloak client ids the client gate lets
// through with no lookup (NAVA_FIRST_PARTY_CLIENTS, ADR-007 D2). Without it
// every tenant request is looked up, and refused unless its client is an
// enabled embedding client.
func WithFirstPartyClients(ids []string) Option { return func(o *options) { o.firstParty = ids } }

// WithPool gives the tenant routes their database (the nava_app pool). Tenant
// writes also need it for the Idempotency-Key store.
func WithPool(p *pgxpool.Pool) Option { return func(o *options) { o.pool = p } }

// WithDevOrigins lets a tenant admin list http://localhost[:port] among an
// embedding client's allowed origins. It is set when NAVA_ENV=dev and never
// otherwise: production origins are https only (ADR-007 D13).
func WithDevOrigins(dev bool) Option { return func(o *options) { o.devOrigins = dev } }

// WithAI sets the regions, models and currency the installation offers for AI
// (NAVA_AI_CONFIG_FILE). Without it there are none.
func WithAI(in *settings.Installation) Option { return func(o *options) { o.ai = in } }

// WithFingerprintPepper sets the pepper that the request hashes of secretRoutes
// are keyed with, at least idempotency.MinPepperSize bytes. Without it those
// routes answer 422 secret_store_not_available.
func WithFingerprintPepper(pepper []byte) Option { return func(o *options) { o.pepper = pepper } }

// WithCategoriesEnabled sets the ADR-015 D12 switch (NAVA_CATEGORIES_ENABLED).
// Off, which is the default, a definition with non-null categories is refused
// with 422 categories_not_enabled.
func WithCategoriesEnabled(on bool) Option { return func(o *options) { o.categoriesEnabled = on } }

// WithNumberFormatGate replaces the number-format publish gate (default: the
// catalog probe, cached 60 s). Tests inject a probe and a clock.
func WithNumberFormatGate(g *numberformats.Gate) Option { return func(o *options) { o.nfGate = g } }

// WithTypePublishCheck replaces the per-type right "re-publish linked types"
// checks (default: tenant admin, the only definition-publish right there is).
// It exists for tests: no other right to publish one type exists yet.
func WithTypePublishCheck(c TypePublishCheck) Option {
	return func(o *options) { o.typePublishCheck = c }
}

// WithAllocatorPool gives the record pipeline's own transactions (a create's
// number, D-3-9 as amended 2026-11-10; the cascade_rejected audit row) a
// nava_app pool of their own, so they never wait for a connection an open
// create holds (TICK-657). WithPool requires it: NewHandler refuses the
// record routes without it.
func WithAllocatorPool(p *pgxpool.Pool) Option { return func(o *options) { o.allocPool = p } }

// WithCountPool gives a data-filter list's budgeted count a nava_app pool of
// its own, so the count runs beside the page instead of after it (TICK-1099,
// ADR-006 amendment). It must be a separate pool, behind its own PgBouncer
// server pool: on WithPool's pool a request would hold its page's connection
// while it waits for the count's, and at full width every request would wait
// on another. Without it the count runs after the page, as before.
func WithCountPool(p *pgxpool.Pool) Option { return func(o *options) { o.countPool = p } }

// WithAuditReader gives the audit timeline and record history the reader's
// own pool (read.OpenPool, nava_audit_reader): the only pool that may read
// audit_log.diff and diff_salt (ADR-004-A1). The audit.read gate, the cursor
// and the record check stay on WithPool's nava_app pool (A1-7).
func WithAuditReader(p *read.Pool) Option { return func(o *options) { o.auditPool = p } }

// WithCursors sets the keyring that signs list cursors. Without it the list
// endpoints answer 501 not_implemented.
func WithCursors(k *cursor.Keyring) Option { return func(o *options) { o.cursors = k } }

// WithACLMaxDocumentBytes sets the platform-wide byte limit on an access
// policy's rules and masks (NAVA_ACL_MAX_DOCUMENT_BYTES). Without it the route
// uses the 32 KiB default.
func WithACLMaxDocumentBytes(n int) Option { return func(o *options) { o.aclMaxBytes = n } }

// WithDateCountLimit sets the most already-due records the publish of a date
// trigger counts before it answers capped (ADR-019 D11). Without it the limit
// is 10,000.
func WithDateCountLimit(n int) Option { return func(o *options) { o.dateCountLimit = n } }

// WithStepTypes replaces the list of workflow step types that the builder is
// offered and publish accepts. Tests use it for a type that is not publishable.
func WithStepTypes(types func() []steptype.Type) Option {
	return func(o *options) { o.stepTypes = types }
}

// WithChangeRequestTTL sets how long an access change request may wait for
// its approval (NAVA_ACCESS_REQUEST_TTL). Without it the default is 7 days.
func WithChangeRequestTTL(d time.Duration) Option {
	return func(o *options) { o.changeRequestTTL = d }
}

// OperatorOnly restricts the handler to the operator routes.
func OperatorOnly() Option { return func(o *options) { o.operatorOnly = true } }

// WithOperator turns the operator routes on: operators authenticates their
// tokens and onboarder serves POST /api/v1/operator/tenants. Without it those
// routes answer 501 not_implemented.
func WithOperator(operators identity.OperatorResolver, onboarder Onboarder) Option {
	return func(o *options) { o.operators, o.onboarder = operators, onboarder }
}

type operatorCtxKey struct{}

type operatorCall struct {
	operator identity.Operator
	hash     []byte
}

// routeAuth sends operator routes to the operator authentication and every
// other route to the tenant authentication. On the operator-only process a
// non-operator route is authenticated too, then answered 404.
func routeAuth(reg *problem.Registry, operatorOnly bool, tenant, operator func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		t, o := tenant(next), operator(next)
		if operatorOnly {
			t = tenant(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reg.Write(w, r, problem.NotFound) }))
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, operatorPrefix) {
				o.ServeHTTP(w, r)
				return
			}
			t.ServeHTTP(w, r)
		})
	}
}

// operatorAuth authenticates an operator token. A valid tenant token, a
// suspended tenant's included (ADR-016 D5), is 403 forbidden, a
// missing or invalid token is 401, and an operator route with no operator
// resolver configured is 501. It also reads the body, fingerprints the request
// with idempotency.RequestHash (the path without its query, so a stray query
// parameter does not change the fingerprint), and puts the operator and hash in
// the context for the handler.
func operatorAuth(reg *problem.Registry, log *slog.Logger, ops identity.OperatorResolver, tenants identity.IdentityResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if ops == nil {
				reg.WriteError(w, r, log, problem.NotImplemented, errors.New("operator routes not configured"))
				return
			}
			raw, ok := bearerToken(r.Header)
			if !ok {
				w.Header().Set("WWW-Authenticate", "Bearer")
				reg.Write(w, r, problem.InvalidToken)
				return
			}
			op, err := ops.ResolveOperator(ctx, raw)
			switch {
			case errors.Is(err, identity.ErrInvalidToken), errors.Is(err, identity.ErrTenantUnresolved):
				if _, terr := tenants.Resolve(ctx, raw); terr == nil || errors.Is(terr, identity.ErrTenantSuspended) {
					log.InfoContext(ctx, "operator route refused a tenant token")
					reg.Write(w, r, problem.Forbidden)
					return
				}
				w.Header().Set("WWW-Authenticate", "Bearer")
				reg.Write(w, r, problem.InvalidToken)
				return
			case err != nil:
				reg.WriteError(w, r, log, problem.InternalError, err, slog.String("route", r.Pattern))
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxOperatorBody))
			if err != nil {
				reg.Write(w, r, problem.ValidationFailed, problem.FieldError{Pointer: "/body", Rule: "maxLength"})
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			call := operatorCall{operator: op, hash: idempotency.RequestHash(r.Method, r.URL.Path, body)}
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, operatorCtxKey{}, call)))
		})
	}
}

// bearerToken is the one Authorization header's Bearer token.
func bearerToken(h http.Header) (string, bool) {
	vals := h.Values("Authorization")
	if len(vals) != 1 {
		return "", false
	}
	scheme, tok, ok := strings.Cut(vals[0], " ")
	tok = strings.TrimSpace(tok)
	if !ok || !strings.EqualFold(scheme, "Bearer") || tok == "" || strings.ContainsAny(tok, " \t") {
		return "", false
	}
	return tok, true
}

// OnboardTenant serves POST /api/v1/operator/tenants. The tenant id comes from
// the service, derived from the operator and the Idempotency-Key; no field of
// the request, the query or the headers reaches it.
func (h *handlers) OnboardTenant(ctx context.Context, req api.OnboardTenantRequestObject) (api.OnboardTenantResponseObject, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || h.onboarder == nil {
		return nil, errNoPrincipal
	}
	if req.Body == nil {
		return nil, &problemError{problem.ValidationFailed, []problem.FieldError{{Pointer: "/body", Rule: "required"}}, errors.New("no body")}
	}
	in := onboard.Request{
		AdminEmail:   req.Body.AdminEmail,
		EmailDomains: req.Body.EmailDomains,
		IdP: onboard.IdPRequest{
			ProviderID: string(req.Body.IdentityProvider.ProviderId),
			Config:     req.Body.IdentityProvider.Config,
		},
	}
	in.DisplayName = req.Body.DisplayName
	if req.Body.IdentityProvider.DisplayName != nil {
		in.IdP.DisplayName = *req.Body.IdentityProvider.DisplayName
	}
	res, err := h.onboarder.Onboard(ctx, call.operator, req.Params.IdempotencyKey, call.hash, in)
	if err != nil {
		return nil, onboardError(err)
	}
	out := api.OnboardedTenant{TenantId: res.TenantID, State: api.OnboardedTenantStateActive}
	if res.Replayed {
		return api.OnboardTenant200JSONResponse(out), nil
	}
	return api.OnboardTenant201JSONResponse(out), nil
}

// problemError carries the registered code a handler error maps to.
type problemError struct {
	code   problem.Code
	fields []problem.FieldError
	err    error
}

func (e *problemError) Error() string { return e.err.Error() }
func (e *problemError) Unwrap() error { return e.err }

// onboardError maps a service error to a problem.
func onboardError(err error) error {
	var fe *onboard.FieldError
	switch {
	case errors.As(err, &fe) && fe.Pointer == "/display_name":
		return &problemError{problem.InvalidDisplayName, []problem.FieldError{{Pointer: fe.Pointer, Rule: "invalid"}}, err}
	case errors.As(err, &fe) && strings.HasPrefix(fe.Pointer, "/identity_provider/"):
		return &problemError{problem.InvalidIdPConfig, []problem.FieldError{{Pointer: fe.Pointer, Rule: "invalid"}}, err}
	case errors.As(err, &fe):
		return &problemError{problem.ValidationFailed, []problem.FieldError{{Pointer: fe.Pointer, Rule: "invalid"}}, err}
	case errors.Is(err, onboard.ErrKeyReuse):
		return &problemError{problem.IdempotencyKeyReuse, nil, err}
	case errors.Is(err, onboard.ErrDomainClaimed):
		return &problemError{problem.DomainClaimed, nil, err}
	case errors.Is(err, onboard.ErrConflict):
		return &problemError{problem.OnboardingConflict, nil, err}
	case errors.Is(err, onboard.ErrTenantSuspended):
		return &problemError{problem.OnboardingTenantSuspended, nil, err}
	case errors.Is(err, onboard.ErrAbandoned):
		return &problemError{problem.OnboardingAbandoned, nil, err}
	}
	return err
}
