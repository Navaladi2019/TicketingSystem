package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/export"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/embeddingclients"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/numberformats"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/apihttp"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/auth"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/clientgate"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cors"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/records/actionrun"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline/eventsink"
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
)

// baseURL is oapi-codegen's BaseURL and the validator's Options.Prefix. The
// contract's paths already start with /api/v1, so both are empty.
const baseURL = ""

// createRecordPattern is the mux pattern of createRecord, the one route that
// claims its Idempotency-Key in its own write transaction (TICK-688). A test
// fails if the generated router's pattern ever differs.
const createRecordPattern = "POST " + baseURL + "/api/v1/records/{entity}"

// evaluateAccessPattern is the mux pattern of evaluateEntityTypeAccess, a
// POST that writes nothing and so takes no Idempotency-Key (ADR-012-A1 A1-9).
const evaluateAccessPattern = "POST " + baseURL + "/api/v1/entity-types/{key}/access:evaluate"

// secretRoutes are the mux patterns of the tenant writes whose request or
// response holds a secret (ADR-023 D7). TestEverySecretRouteIsRegistered
// compares them with the x-nava-secret marks of the contract, which has none
// on a tenant write until S34.
func secretRoutes() []string { return nil }

// strictBodyRefusals answers, per operation with a request body, a body with
// a duplicate member name or invalid UTF-8 (TICK-964): a 422 with the code the
// operation already uses for a body it does not accept. A test fails if an
// operation of the contract with a request body is missing here, or if an
// entry answers anything but a registered 422 the operation declares.
func strictBodyRefusals(reg *problem.Registry) map[string]apihttp.BodyRefusal {
	invalidDefinition := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.InvalidDefinition, fe)
	}
	invalidAccessPolicy := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.InvalidAccessPolicy, fe)
	}
	recordInvalid := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.RecordInvalid, fe)
	}
	numberFormatInvalid := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.NumberFormatInvalid, fe)
	}
	fieldIndexChangeInvalid := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.InvalidFieldIndexChange, fe)
	}
	actionInputsInvalid := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.ActionInputsInvalid, fe)
	}
	embeddingClientInvalid := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.EmbeddingClientInvalid, fe)
	}
	invalidExternalAccess := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.InvalidExternalAccess, fe)
	}
	invalidConnection := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.InvalidExternalConnection, fe)
	}
	invalidPortalAddress := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.InvalidPortalAddress, fe)
	}
	workflowDefinitionInvalid := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.WorkflowDefinitionInvalid, fe)
	}
	adapterConfigInvalid := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.AdapterConfigInvalid, fe)
	}
	aiModelInvalid := func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
		reg.Write(w, r, problem.AIModelInvalid, fe)
	}
	return map[string]apihttp.BodyRefusal{
		"POST " + baseURL + "/api/v1/ai/models":     aiModelInvalid,
		"PUT " + baseURL + "/api/v1/ai/models/{id}": aiModelInvalid,
		"PUT " + baseURL + "/api/v1/ai/settings": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.AISettingsInvalid, fe)
		},
		"PUT " + baseURL + "/api/v1/adapters/{key}":                           adapterConfigInvalid,
		"PUT " + baseURL + "/api/v1/tenant/settings/external-access":          invalidExternalAccess,
		"POST " + baseURL + "/api/v1/external-customers":                      invalidExternalAccess,
		"PUT " + baseURL + "/api/v1/external-customers/{id}":                  invalidExternalAccess,
		"POST " + baseURL + "/api/v1/external-invitations":                    invalidExternalAccess,
		"POST " + baseURL + "/api/v1/operator/portal-addresses":               invalidPortalAddress,
		"POST " + baseURL + "/api/v1/operator/portal-addresses/{host}:retire": invalidPortalAddress,
		"POST " + baseURL + "/api/v1/operator/external-connections":           invalidConnection,
		"PUT " + baseURL + "/api/v1/operator/external-connections/{id}":       invalidConnection,
		"POST " + baseURL + "/api/v1/operator/tenants": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.InvalidIdPConfig, fe)
		},
		"POST " + baseURL + "/api/v1/entity-types":                invalidDefinition,
		"POST " + baseURL + "/api/v1/entity-types/{key}/versions": invalidDefinition,
		"PUT " + baseURL + "/api/v1/entity-types/{key}/access":    invalidAccessPolicy,
		putActionsPattern:     refuseActionsBody(reg),
		evaluateAccessPattern: invalidAccessPolicy,
		"POST " + baseURL + "/api/v1/entity-types/{key}/access-change-requests": invalidAccessPolicy,
		"POST " + baseURL + "/api/v1/access-change-requests":                    invalidAccessPolicy,
		"PUT " + baseURL + "/api/v1/tenant/settings/access-two-person":          invalidAccessPolicy,
		"POST " + baseURL + "/api/v1/workflow-definitions/{key}/versions":       workflowDefinitionInvalid,
		"PUT " + baseURL + "/api/v1/workflow-definitions/{key}/draft":           workflowDefinitionInvalid,
		publishDraftPattern: workflowDefinitionInvalid,
		"PUT " + baseURL + "/api/v1/workflow-definitions/{key}/state":      workflowDefinitionInvalid,
		"POST " + baseURL + "/api/v1/number-formats":                       numberFormatInvalid,
		"PUT " + baseURL + "/api/v1/number-formats/{id}":                   numberFormatInvalid,
		"POST " + baseURL + "/api/v1/number-formats/{id}/republish-linked": numberFormatInvalid,
		"POST " + baseURL + "/api/v1/operator/embedding-clients": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.InvalidEmbeddingClient, fe)
		},
		"PUT " + baseURL + "/api/v1/operator/tenants/{tenant}/state": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.InvalidTenantStateChange, fe)
		},
		abandonPattern: func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.InvalidAbandonRequest, fe)
		},
		"PUT " + baseURL + "/api/v1/operator/tenants/{tenant}/limits": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.InvalidTenantLimits, fe)
		},
		"POST " + baseURL + "/api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}/promote": fieldIndexChangeInvalid,
		"POST " + baseURL + "/api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}/demote":  fieldIndexChangeInvalid,
		"PUT " + baseURL + "/api/v1/embedding-clients/{client_id}":                                         embeddingClientInvalid,
		"PUT " + baseURL + "/api/v1/tenant/settings/time-zone": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.InvalidTimeZone, fe)
		},
		"PUT " + baseURL + "/api/v1/me/time-zone": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.InvalidTimeZone, fe)
		},
		"PUT " + baseURL + "/api/v1/tenant/settings/display-name": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.InvalidDisplayName, fe)
		},
		"PUT " + baseURL + "/api/v1/tenant/settings/theme": func(w http.ResponseWriter, r *http.Request, fe problem.FieldError) {
			reg.Write(w, r, problem.ThemeInvalid, fe)
		},
		createRecordPattern: recordInvalid,
		"PATCH " + baseURL + "/api/v1/records/{entity}/{id}":            recordInvalid,
		"POST " + baseURL + "/api/v1/records/{entity}/{id}/comments":    recordInvalid,
		"POST " + baseURL + "/api/v1/records/{entity}/{id}/links":       recordInvalid,
		"POST " + baseURL + "/api/v1/records/{entity}/{id}/transitions": recordInvalid,
		runActionPattern:  actionInputsInvalid,
		claimGuestPattern: recordInvalid,
	}
}

// newAPI registers the /api/v1 routes of the embedded contract on mux and
// returns the handler of staff addresses, and front, which puts the portal
// addresses before it (WithPortal). Authentication (routeAuth) wraps the whole
// mux, outside the generated router: the generated wrapper binds path, query
// and header parameters before it runs a MiddlewareFunc, so an auth
// middleware inside it would answer 400 to an unauthenticated request with a
// bad or missing parameter. Behind authentication each route runs the
// validator. Only the spec and docs routes are public. Every other path under
// /api/v1, matched or not, is authenticated first (fail closed): an unknown
// path or wrong method with no token is 401, and 404/405 only behind a valid
// token. Paths outside /api/v1 get the 404 problem.
func newAPI(log *slog.Logger, tel *telemetry.Telemetry, resolver identity.IdentityResolver, paths identity.GroupPathReader, mux *http.ServeMux, opts options) (staff http.Handler, front func(http.Handler) http.Handler, err error) {
	specData, err := api.Files.ReadFile(api.SpecFile)
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", api.SpecFile, err)
	}
	spec, err := apihttp.LoadSpec(specData)
	if err != nil {
		return nil, nil, err
	}
	errData, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		return nil, nil, fmt.Errorf("read errors.yaml: %w", err)
	}
	reg, err := problem.LoadRegistry(errData)
	if err != nil {
		return nil, nil, err
	}
	authn, err := auth.New(resolver, reg, log, tel.MeterProvider)
	if err != nil {
		return nil, nil, err
	}

	var clients clientgate.Store = noClients{}
	switch {
	case opts.clientStore != nil:
		clients = opts.clientStore
	case opts.pool != nil:
		clients = clientgate.PGStore{Pool: opts.pool}
	}
	gate, err := clientgate.New(clients, opts.firstParty, reg, log, tel.MeterProvider)
	if err != nil {
		return nil, nil, err
	}

	limit, err := ratelimit.New(opts.limiter(), reg, log)
	if err != nil {
		return nil, nil, err
	}
	// ADR-017 D9: an outside user reaches only the operations marked
	// x-nava-external, checked right after authentication.
	external, err := newExternalGate(spec, reg, log, tel.MeterProvider)
	if err != nil {
		return nil, nil, err
	}

	a := apihttp.New(spec, reg, log, baseURL).WithBodyRefusals(strictBodyRefusals(reg))
	h := &handlers{reg: reg, log: log, onboarder: opts.onboarder, limitsPool: opts.limitsPool, embeddingPool: opts.embeddingPool, hostClients: opts.hostClients, firstParty: opts.firstParty, fieldIndexPool: opts.fieldIndexPool, tenantListPool: opts.tenantListPool, stateChangePool: opts.stateChangePool, abandoner: opts.abandoner, addressPool: opts.addressPool, portalDomain: opts.portalDomain, connections: opts.connections, newCodesPerDay: opts.newCodesPerDay, paths: paths, pool: opts.pool, countPool: opts.countPool, cursors: opts.cursors, aclMaxBytes: opts.aclMaxBytes, listStatement: opts.listStatement, listQuery: opts.listQuery, slowListAfter: opts.slowListAfter, countDelay: opts.countDelay, countBudgetOverride: opts.countBudgetOverride, countParallel: opts.countParallel, changeRequestTTL: opts.changeRequestTTL, skipCount: opts.skipCount, listIndexTerm: opts.listIndexTerm, linkCap: opts.linkCap, linkPageSize: opts.linkPageSize, impactSets: opts.impactSets, onImpactFold: opts.onImpactFold, nfGate: opts.nfGate, devOrigins: opts.devOrigins, categoriesEnabled: opts.categoriesEnabled, typePublishCheck: opts.typePublishCheck, ai: opts.ai, workflows: workflowdefs.Store{CountLimit: opts.dateCountLimit, StepTypes: opts.stepTypes}}
	if h.ai == nil {
		h.ai = &settings.Installation{}
	}
	h.outsideCreates = ratelimit.NewWindow[outsideCaller](outsideCreatesPerHour, time.Hour, opts.clock)
	if h.nfGate == nil {
		h.nfGate = numberformats.NewGate(nil, nil)
	}
	if h.stateChanges, err = newStateChangeCounter(context.Background(), tel.MeterProvider); err != nil {
		return nil, nil, err
	}
	if opts.pool != nil {
		// The S10 composition (PLAN-003): the record ACL reads and writes,
		// no events yet. S11b swaps the sink.
		var masker read.Masker = read.DefinitionMasker{}
		if opts.auditMasker != nil {
			masker = opts.auditMasker
		}
		if opts.auditPool != nil {
			h.audit = &read.Reader{Pool: opts.auditPool, Masker: masker, MaxRecordEntries: opts.historyCap, OnRecordRows: opts.historyRows}
			h.exporter = newExporter(h.audit, opts)
		}
		if h.historyTooLong, err = tel.MeterProvider.Meter("github.com/Navaladi2019/TicketingSystem/internal/server").Int64Counter(
			"nava.records.history.too_long",
			metric.WithDescription("Record history requests refused because the record has more audit entries than the cap."),
			metric.WithUnit("{request}")); err != nil {
			return nil, nil, err
		}
		if h.listIndexed, err = tel.MeterProvider.Meter("github.com/Navaladi2019/TicketingSystem/internal/server").Float64Histogram(
			"nava.records.list.indexed.duration",
			metric.WithDescription("Duration of record lists that filter on a field-index field, by selectivity band of the matched rows and by whether the row ACL narrows the list (ADR-006 D13, R-a). No tenant label."),
			metric.WithUnit("s")); err != nil {
			return nil, nil, err
		}
		if h.listDataFilter, err = newDataFilterHistogram(tel.MeterProvider); err != nil {
			return nil, nil, err
		}
		if h.listNoDataFilter, err = newNoDataFilterHistogram(tel.MeterProvider); err != nil {
			return nil, nil, err
		}
		if h.listCountPath, err = newCountPathCounter(tel.MeterProvider); err != nil {
			return nil, nil, err
		}
		if h.numberSpaceExhausted, err = tel.MeterProvider.Meter("github.com/Navaladi2019/TicketingSystem/internal/server").Int64Counter(
			"records.number_space_exhausted",
			metric.WithDescription("Record creates refused with number_space_exhausted (ADR-005 §3.5); each writes one audit entry (ADR-004-E9)."),
			metric.WithUnit("{refusal}")); err != nil {
			return nil, nil, err
		}
		acl := authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}
		h.acl = acl
		allocMetrics, err := pipeline.NewAllocMetrics(tel.MeterProvider)
		if err != nil {
			return nil, nil, err
		}
		// A create takes its number on the allocator pool (ADR-005 L2s)
		// while its own transaction holds a request-pool connection. On the
		// request pool itself, creates holding every connection would starve
		// their own allocations, so there is no fallback (TICK-657).
		if opts.allocPool == nil {
			return nil, nil, errors.New("server: the record routes need WithAllocatorPool (ADR-005 L2s): the number allocator never runs on the request pool")
		}
		fieldIndexMetrics, err := pipeline.NewFieldIndexMetrics(tel.MeterProvider)
		if err != nil {
			return nil, nil, err
		}
		runner := pipeline.PoolRunner{Pool: opts.allocPool, Metrics: allocMetrics, FieldIndex: fieldIndexMetrics}
		h.pipe = pipeline.New(h.acl, h.store, eventsink.Sink{}, runner, pipeline.SystemClock{})
		h.actions = actionrun.New(h.pipe, acl, h.store)
	}
	api.HandlerWithOptions(
		api.NewStrictHandlerWithOptions(h, nil, api.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  a.StrictRequestError,
			ResponseErrorHandlerFunc: h.responseError(a),
		}),
		api.StdHTTPServerOptions{
			BaseURL: baseURL,
			// The contract's {id}:approve paths (ADR-012-A1).
			BaseRouter:       apihttp.NewActionMux(mux, reg),
			Middlewares:      []api.MiddlewareFunc{withRawQuery, a.Middleware(), withActionsBody},
			ErrorHandlerFunc: a.ErrorHandler,
		},
	)
	mux.Handle(specPattern, specHandler(specData))
	mux.Handle(docsPattern, docsHandler(spec))

	served := a.Wrap(mux)
	// A tenant request is authenticated (401) and then rate limited (429)
	// before the generated router binds parameters or the validator reads the
	// input. Operator routes carry no tenant, so they are not limited here.
	// Tenant writes then need an Idempotency-Key (authn -> ratelimit ->
	// idempotency, the R2 tripwire). Without a pool there is no key store, so a
	// tenant write answers 501 rather than run unprotected.
	// The operator-only process answers every tenant route 404, so it needs no
	// key store: a tenant POST there must stay 404, not 501.
	var idem func(http.Handler) http.Handler
	if opts.operatorOnly {
		idem = func(next http.Handler) http.Handler { return next }
	} else if opts.pool != nil {
		m, err := idempotency.New(opts.pool, reg, log, tel.MeterProvider)
		if err != nil {
			return nil, nil, err
		}
		// Record create claims its key in its own write transaction, one
		// synchronous commit (TICK-688); CreateRecord settles it. So does a
		// run of an action, whose key and save commit together (TICK-1646).
		m.ClaimInTx(createRecordPattern, runActionPattern)
		m.PassReads(evaluateAccessPattern, checkDraftPattern)
		m.HashIfMatch(publishDraftPattern, deleteDraftPattern)
		// A publish trial run writes nothing and stores no key (ADR-019 D11).
		m.PassTrials(publishWorkflowPattern, isWorkflowTrial)
		m.ClaimInTx(putActionsPattern)
		m.ClaimInTx(claimGuestPattern)
		m.PassTrials(putActionsPattern, isWorkflowTrial)
		m.SecretRoutes(secretRoutes()...)
		if opts.pepper != nil {
			if err := m.SetPepper(opts.pepper); err != nil {
				return nil, nil, err
			}
		}
		idem = m.Handler
	} else {
		idem = refuseWrites(reg, log)
	}
	// authenticate is the bearer-token check on a staff address and the
	// session check on a portal address; the rest of the chain is the same.
	tenant := func(authenticate func(http.Handler) http.Handler, next http.Handler) http.Handler {
		keyed := idem(next)
		// Only a route of the contract needs a key: an unknown path or a wrong
		// method (Pattern is empty) must still get its 404 or 405.
		gated := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Pattern == "" {
				next.ServeHTTP(w, r)
				return
			}
			keyed.ServeHTTP(w, r)
		})
		// markAuthed ends the edge's auth phase (TICK-1306).
		if opts.operatorOnly {
			// Every tenant route answers 404 here: no tenant data, no client.
			return authenticate(external.Handler(markAuthed(limit.Handler(gated))))
		}
		return authenticate(external.Handler(gate.Handler(markAuthed(limit.Handler(gated)))))
	}
	// The edge times a data-filter list from here, before authentication, to
	// its body written (TICK-1306); other requests only carry it.
	staffTenant := func(next http.Handler) http.Handler { return tenant(authn.Middleware, next) }
	authed := h.withListEdge(routeAuth(reg, opts.operatorOnly, staffTenant, operatorAuth(reg, log, opts.operators, resolver))(served))
	front = func(staff http.Handler) http.Handler { return staff }
	if opts.portal.Enabled() {
		if opts.pool == nil || opts.operatorOnly {
			return nil, nil, errors.New("server: WithPortal needs WithPool and the tenant routes")
		}
		sessions, err := portalsession.New(opts.portal, portalsession.PGStore{Pool: opts.pool}, reg, log, tel.MeterProvider, opts.clock)
		if err != nil {
			return nil, nil, err
		}
		// Every path is behind the session check, the spec and docs too. No
		// CORS: only the portal's own pages call this address.
		portal := h.withListEdge(tenant(sessions.Middleware, served))
		front = func(staff http.Handler) http.Handler {
			return sessions.Front(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, r.Pattern = mux.Handler(r)
				portal.ServeHTTP(w, r)
			}), staff)
		}
	}
	// CORS is the outermost middleware of a staff address (ADR-007 D3, contract
	// C2): cors -> routeAuth -> (tenant: authn -> external -> clientgate ->
	// ratelimit -> idempotency) | (operator: operatorAuth). Every response,
	// 401/403/429 included, then carries the headers, and a preflight is
	// answered before any lookup.
	return cors.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		if pattern == specPattern || pattern == docsPattern || (pattern == "" && !underAPI(r.URL.Path)) {
			served.ServeHTTP(w, r)
			return
		}
		r.Pattern = pattern // the authentication logs name the route
		authed.ServeHTTP(w, r)
	})), front, nil
}

// noClients is the client gate's store when the process has no database: no
// embedding client is enabled, so only a first-party client gets through.
type noClients struct{}

func (noClients) Lookup(context.Context, uuid.UUID, string) (clientgate.Row, bool, error) {
	return clientgate.Row{}, false, nil
}

// underAPI reports whether path is the contract's /api/v1 prefix or below it.
// The prefix is matched as written: a differently cased or encoded spelling
// cannot match a route either, so it gets 404 and no data.
func underAPI(path string) bool {
	return path == "/api/v1" || strings.HasPrefix(path, "/api/v1/")
}

const (
	specPattern = "GET /api/v1/openapi.yaml"
	docsPattern = "GET /api/v1/docs"
)

// handlers implements the generated strict server. Operations the contract
// declares but a later task implements answer 501 not_implemented.
type handlers struct {
	reg       *problem.Registry
	log       *slog.Logger
	onboarder Onboarder
	// limitsPool (nava_onboard) serves the operator's tenant limits route
	// (WithOperatorLimits); nil answers 501.
	limitsPool *pgxpool.Pool
	// embeddingPool (nava_onboard) and hostClients serve the operator's
	// host-app registration (WithOperatorEmbeddingClients); nil answers 501.
	embeddingPool *pgxpool.Pool
	hostClients   identity.HostClientAdmin
	// firstParty (WithFirstPartyClients) are client ids that route refuses.
	firstParty []string
	// fieldIndexPool (nava_app) serves the operator's promote and demote
	// routes (WithOperatorFieldIndex); nil answers 501.
	fieldIndexPool *pgxpool.Pool
	// tenantListPool (nava_tenant_list) serves the operator's tenant list and
	// lookup (WithOperatorTenantList); nil answers 501.
	tenantListPool *pgxpool.Pool
	// stateChangePool (nava_onboard) serves the operator's tenant state change
	// and history (WithOperatorTenantState); nil answers 501. stateChanges
	// counts the changes (StateChangesMetric).
	stateChangePool *pgxpool.Pool
	stateChanges    metric.Int64Counter
	// abandoner cancels a failed setup (WithOperatorAbandon); nil answers 501.
	abandoner Abandoner
	// addressPool (nava_onboard) and portalDomain serve the operator's support
	// address routes (WithOperatorPortalAddresses); without them they answer 501.
	addressPool  *pgxpool.Pool
	portalDomain string
	// connections serves the operator's connection routes
	// (WithOperatorExternalConnections); without it they answer 501.
	connections connectionRoutes
	// newCodesPerDay is WithPortalNewCodesPerDay; nil is the default.
	newCodesPerDay *int
	// paths is read by GetMe only (ADR-002).
	paths identity.GroupPathReader
	// pool (nava_app) and cursors serve the entity-type endpoints; nil answers
	// 501 not_implemented.
	pool *pgxpool.Pool
	// countPool (nava_app, its own PgBouncer entry) runs a list's budgeted
	// count beside its page (WithCountPool, TICK-1099); nil counts after the
	// page on the request's transaction.
	countPool   *pgxpool.Pool
	cursors     *cursor.Keyring
	aclMaxBytes int // the access policy byte limit (A1-2a)
	// changeRequestTTL is how long an access change request may wait
	// (WithChangeRequestTTL); 0 is authz.DefaultChangeRequestTTL.
	changeRequestTTL time.Duration
	// impactSets overrides authz.DefaultImpactSets; tests only (WithImpactSets).
	impactSets int
	// onImpactFold is called before a dry run counts; tests only (WithImpactFold).
	onImpactFold func(context.Context, uuid.UUID)
	// dryRuns is the per-tenant limit on access dry runs.
	dryRuns dryRunSlots
	// linkCap overrides pipeline.MaxLinks for the links read; tests only.
	linkCap int
	// linkPageSize overrides the links read page size; tests only.
	linkPageSize int
	// countDelay and skipCount are the list's test seams, set only through
	// WithCountDelay / WithSkipCount (export_test.go).
	countDelay time.Duration
	skipCount  bool
	// countBudgetOverride and countParallel: the count-arm seams, set only
	// through WithCountArm (export_test.go).
	countBudgetOverride time.Duration
	countParallel       bool
	// listStatement, when set, receives the page statement and arguments of
	// every list (a test seam, set only through export_test.go).
	listStatement func(sql string, args []any)
	// listQuery, when set, receives every list's ListQuery and its rendered
	// filter term (a test seam for the TICK-1108 spike, export_test.go only).
	listQuery func(lq pipeline.ListQuery, filter string)
	// listIndexTerm rewrites the list's side-table filter term; nil in every
	// production build (see listPlan.indexTerm).
	listIndexTerm IndexTerm
	// slowListAfter replaces slowDataFilterList; nil in every production
	// build (WithSlowListThreshold, export_test.go).
	slowListAfter *time.Duration
	// listDataFilter times every list with a data filter
	// (nava_records_list_data_filter_seconds, ADR-006-A1 A1-4); nil records
	// nothing.
	listDataFilter metric.Float64Histogram
	// listNoDataFilter times every list with no filter at all, by the same
	// phases (nava_records_list_no_data_filter_seconds, TICK-1310); nil
	// records nothing.
	listNoDataFilter metric.Float64Histogram
	// listCountPath counts lists whose count ran beside the page, by path
	// (nava_records_list_count_path_total, ADR-006-A6 A6-7); nil records
	// nothing.
	listCountPath metric.Int64Counter
	store         entitytypes.Store
	nfStore       numberformats.Store
	// ecStore reads and writes embedding_client rows (TICK-815); devOrigins
	// admits http://localhost origins (NAVA_ENV=dev, WithDevOrigins).
	ecStore    embeddingclients.Store
	devOrigins bool
	// ai is what the installation offers for AI (WithAI).
	ai *settings.Installation
	// categoriesEnabled is the ADR-015 D12 switch (WithCategoriesEnabled).
	categoriesEnabled bool
	tsStore           tenantsettings.Store
	// nfGate refuses a non-default number format until M3 has run.
	nfGate *numberformats.Gate
	// typePublishCheck is the right to publish one entity type's definition;
	// nil is tenant admin.
	typePublishCheck TypePublishCheck
	workflows        workflowdefs.Store
	// pipe serves the record endpoints; nil answers 501 not_implemented.
	pipe *pipeline.Pipeline
	// actions runs record actions through pipe; nil answers 501
	// not_implemented.
	actions *actionrun.Runner
	// acl decides record reads (and, inside pipe, writes) and gives the
	// policy every record body and audit diff is shaped with (P3-33). A
	// record or audit route without it answers 501 not_implemented, never an
	// unchecked or unshaped read.
	acl recordACL
	// audit serves the audit timeline and a record's history (P5-17) on the
	// nava_audit_reader pool (ADR-004-A1); nil answers 501 not_implemented.
	audit *read.Reader
	// exporter streams the audit export (P5-40) from the same reader pool.
	exporter *export.Exporter
	// historyTooLong counts the histories refused for their length; nil
	// counts nothing.
	historyTooLong metric.Int64Counter
	// listIndexed times a list that filters through the field index (ADR-006
	// D13, R-a); nil records nothing.
	listIndexed metric.Float64Histogram
	// outsideCreates limits the tickets one outside user raises (ADR-017 D18).
	outsideCreates *ratelimit.Window[outsideCaller]
	// numberSpaceExhausted counts the creates refused with
	// number_space_exhausted (records_number_space_exhausted_total, no tenant
	// or definition label); nil counts nothing.
	numberSpaceExhausted metric.Int64Counter
}

// errNoPrincipal means a handler ran outside the authentication middleware:
// a wiring bug, answered 500.
var errNoPrincipal = errors.New("server: no resolved principal in the request context")

// GetMe returns the caller as the middleware resolved it (T17).
func (h *handlers) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	groups := p.Groups
	if groups == nil {
		groups = []uuid.UUID{}
	}
	if p.Kind == identity.PrincipalKindExternal {
		// ADR-017-E1 E1-6: an outside user's /me names no group and no
		// sign-in provider, whatever group_members or the resolver holds.
		return h.externalMe(ctx, p)
	}
	raw, err := h.paths.GroupPaths(ctx, p.TenantID, p.PrincipalID) //nolint:forbidigo // ADR-002: GetMe is the one allowed GroupPaths caller
	if err != nil {
		return nil, err
	}
	// Strip the tenant prefix; an entry without it is dropped and logged
	// without its path, so one bad row cannot take /me down (ADR-002 section 3).
	prefix := identity.TenantGroupPrefix(p.TenantID)
	paths := make([]api.GroupPath, 0, len(raw))
	for _, gp := range raw {
		rest, ok := strings.CutPrefix(gp.Path, prefix)
		if !ok {
			h.log.ErrorContext(ctx, "group path outside tenant prefix",
				slog.String("tenant_id", p.TenantID.String()), slog.String("group_id", gp.ID.String()))
			continue
		}
		paths = append(paths, api.GroupPath{Id: gp.ID, Path: "/" + rest})
	}
	name, tenantName, timeZone, userZone, err := h.callerNames(ctx, p)
	if err != nil {
		if errors.Is(err, errTenantTimeZoneMissing) {
			h.log.ErrorContext(ctx, "tenant time zone not visible", slog.String("tenant_id", p.TenantID.String()))
		}
		return nil, err
	}
	return api.GetMe200JSONResponse{UserId: p.PrincipalID, TenantId: p.TenantID, Groups: groups, IdpAlias: p.IdPAlias, GroupPaths: paths, DisplayName: name, TenantDisplayName: tenantName, TenantTimeZone: timeZone, TimeZone: userZone}, nil
}

// externalMe is GET /me for an outside user (ADR-017-E1 E1-6): its own id and
// name, and the tenant's name and time zone. It never reads group paths, and
// names no group and no sign-in provider.
func (h *handlers) externalMe(ctx context.Context, p identity.Principal) (api.GetMeResponseObject, error) {
	name, tenantName, timeZone, userZone, err := h.callerNames(ctx, p)
	if err != nil {
		if errors.Is(err, errTenantTimeZoneMissing) {
			h.log.ErrorContext(ctx, "tenant time zone not visible", slog.String("tenant_id", p.TenantID.String()))
		}
		return nil, err
	}
	return api.GetMe200JSONResponse{UserId: p.PrincipalID, TenantId: p.TenantID, Groups: []uuid.UUID{}, GroupPaths: []api.GroupPath{}, DisplayName: name, TenantDisplayName: tenantName, TenantTimeZone: timeZone, TimeZone: userZone, GuestTicket: guestTicketMember(p)}, nil
}

// responseError answers a handler's problemError with its registered code, a
// secret that the audit entry refused with 422 config_secret_in_content, a
// change over the audit limits with 422 change_too_large, and hands every
// other error to the shared handler.
func (h *handlers) responseError(a *apihttp.API) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		if nr, ok := errors.AsType[*notReadyError](err); ok {
			h.reg.WriteNotReady(w, r, nr.progress)
			return
		}
		if sa, ok := errors.AsType[*authz.SecondApprovalError](err); ok {
			h.writeSecondApproval(w, r, sa)
			return
		}
		if pe, ok := errors.AsType[*problemError](err); ok {
			// The 4xx codes that name fields. Each is a constant, so the
			// registry guard sees a client error; any other code, fields or
			// not, goes through WriteError.
			if len(pe.fields) > 0 {
				switch pe.code {
				case problem.ValidationFailed:
					h.reg.Write(w, r, problem.ValidationFailed, pe.fields...)
					return
				case problem.InvalidDefinition:
					h.reg.Write(w, r, problem.InvalidDefinition, pe.fields...)
					return
				case problem.InvalidLayout:
					h.reg.Write(w, r, problem.InvalidLayout, pe.fields...)
					return
				case problem.SchemaBreakingChange:
					h.reg.Write(w, r, problem.SchemaBreakingChange, pe.fields...)
					return
				case problem.WorkflowDefinitionInvalid:
					h.reg.Write(w, r, problem.WorkflowDefinitionInvalid, pe.fields...)
					return
				case problem.DraftTooLarge:
					h.reg.Write(w, r, problem.DraftTooLarge, pe.fields...)
					return
				case problem.IllegalTransition:
					h.reg.Write(w, r, problem.IllegalTransition, pe.fields...)
					return
				case problem.UniqueViolation:
					h.reg.Write(w, r, problem.UniqueViolation, pe.fields...)
					return
				case problem.RecordInvalid:
					h.reg.Write(w, r, problem.RecordInvalid, pe.fields...)
					return
				case problem.ConfigSecretInContent:
					h.reg.Write(w, r, problem.ConfigSecretInContent, pe.fields...)
					return
				case problem.DefinitionSecretRequired:
					h.reg.Write(w, r, problem.DefinitionSecretRequired, pe.fields...)
					return
				case problem.AssignmentGroupRemoved:
					h.reg.Write(w, r, problem.AssignmentGroupRemoved, pe.fields...)
					return
				case problem.InvalidIdPConfig:
					h.reg.Write(w, r, problem.InvalidIdPConfig, pe.fields...)
					return
				case problem.FieldNotWritable:
					h.reg.Write(w, r, problem.FieldNotWritable, pe.fields...)
					return
				case problem.FieldImmutable:
					h.reg.Write(w, r, problem.FieldImmutable, pe.fields...)
					return
				case problem.MaskedField:
					h.reg.Write(w, r, problem.MaskedField, pe.fields...)
					return
				case problem.AdapterConfigInvalid:
					h.reg.Write(w, r, problem.AdapterConfigInvalid, pe.fields...)
					return
				case problem.UnknownAIRole:
					h.reg.Write(w, r, problem.UnknownAIRole, pe.fields...)
					return
				case problem.UnknownRegion:
					h.reg.Write(w, r, problem.UnknownRegion, pe.fields...)
					return
				case problem.RegionNotAllowed:
					h.reg.Write(w, r, problem.RegionNotAllowed, pe.fields...)
					return
				case problem.UnknownInstallationModel:
					h.reg.Write(w, r, problem.UnknownInstallationModel, pe.fields...)
					return
				case problem.PriceNotAllowed:
					h.reg.Write(w, r, problem.PriceNotAllowed, pe.fields...)
					return
				case problem.AIModelURLRefused:
					h.reg.Write(w, r, problem.AIModelURLRefused, pe.fields...)
					return
				case problem.AIModelInvalid:
					h.reg.Write(w, r, problem.AIModelInvalid, pe.fields...)
					return
				case problem.AISettingsInvalid:
					h.reg.Write(w, r, problem.AISettingsInvalid, pe.fields...)
					return
				case problem.EmbeddingClientInvalid:
					h.reg.Write(w, r, problem.EmbeddingClientInvalid, pe.fields...)
					return
				case problem.InvalidTimeZone:
					h.reg.Write(w, r, problem.InvalidTimeZone, pe.fields...)
					return
				case problem.InvalidDisplayName:
					h.reg.Write(w, r, problem.InvalidDisplayName, pe.fields...)
					return
				case problem.ThemeInvalid:
					h.reg.Write(w, r, problem.ThemeInvalid, pe.fields...)
					return
				case problem.ThemeContrast:
					h.reg.Write(w, r, problem.ThemeContrast, pe.fields...)
					return
				case problem.InvalidEmbeddingClient:
					h.reg.Write(w, r, problem.InvalidEmbeddingClient, pe.fields...)
					return
				case problem.InvalidTenantLimits:
					h.reg.Write(w, r, problem.InvalidTenantLimits, pe.fields...)
					return
				case problem.InvalidTenantStateChange:
					h.reg.Write(w, r, problem.InvalidTenantStateChange, pe.fields...)
					return
				case problem.InvalidAbandonRequest:
					h.reg.Write(w, r, problem.InvalidAbandonRequest, pe.fields...)
					return
				case problem.NumberFormatInvalid:
					h.reg.Write(w, r, problem.NumberFormatInvalid, pe.fields...)
					return
				case problem.NumberFormatPrefixRequired:
					h.reg.Write(w, r, problem.NumberFormatPrefixRequired, pe.fields...)
					return
				case problem.NumberFormatOverlap:
					h.reg.Write(w, r, problem.NumberFormatOverlap, pe.fields...)
					return
				case problem.NumberFormatNotFound:
					h.reg.Write(w, r, problem.NumberFormatNotFound, pe.fields...)
					return
				case problem.MaskConflictsNumberFormat:
					h.reg.Write(w, r, problem.MaskConflictsNumberFormat, pe.fields...)
					return
				case problem.NumberSpaceExhausted:
					h.reg.Write(w, r, problem.NumberSpaceExhausted, pe.fields...)
					return
				case problem.InvalidAccessPolicy:
					h.reg.Write(w, r, problem.InvalidAccessPolicy, pe.fields...)
					return
				case problem.ActionInputsInvalid:
					h.reg.Write(w, r, problem.ActionInputsInvalid, pe.fields...)
					return
				case problem.InvalidActions:
					h.reg.Write(w, r, problem.InvalidActions, pe.fields...)
					return
				case problem.FilterableFieldNotTopLevel:
					h.reg.Write(w, r, problem.FilterableFieldNotTopLevel, pe.fields...)
					return
				case problem.FilterableFieldTypeChange:
					h.reg.Write(w, r, problem.FilterableFieldTypeChange, pe.fields...)
					return
				case problem.SearchableNotAvailable:
					h.reg.Write(w, r, problem.SearchableNotAvailable, pe.fields...)
					return
				case problem.FieldNotFilterable:
					h.reg.Write(w, r, problem.FieldNotFilterable, pe.fields...)
					return
				case problem.IndexQuotaExceeded:
					h.reg.Write(w, r, problem.IndexQuotaExceeded, pe.fields...)
					return
				case problem.CategoriesNotEnabled:
					h.reg.Write(w, r, problem.CategoriesNotEnabled, pe.fields...)
					return
				case problem.FieldIndexBusy:
					h.reg.Write(w, r, problem.FieldIndexBusy, pe.fields...)
					return
				case problem.FieldNotPromotable:
					h.reg.Write(w, r, problem.FieldNotPromotable, pe.fields...)
					return
				case problem.ExternalUniqueField:
					h.reg.Write(w, r, problem.ExternalUniqueField, pe.fields...)
					return
				case problem.ExternalRequesterMissing:
					h.reg.Write(w, r, problem.ExternalRequesterMissing, pe.fields...)
					return
				case problem.InvalidExternalAccess:
					h.reg.Write(w, r, problem.InvalidExternalAccess, pe.fields...)
					return
				case problem.PublicDomain:
					h.reg.Write(w, r, problem.PublicDomain, pe.fields...)
					return
				case problem.InvalidExternalConnection:
					h.reg.Write(w, r, problem.InvalidExternalConnection, pe.fields...)
					return
				case problem.InvalidPortalAddress:
					h.reg.Write(w, r, problem.InvalidPortalAddress, pe.fields...)
					return
				case problem.TriggerReference:
					h.reg.Write(w, r, problem.TriggerReference, pe.fields...)
					return
				case problem.InvalidFieldIndexChange:
					h.reg.Write(w, r, problem.InvalidFieldIndexChange, pe.fields...)
					return
				}
			}
			if pe.code == problem.RetryLater {
				// A 5xx is not stored against the Idempotency-Key (TICK-690).
				// On a route that claims in a transaction of its own (PATCH)
				// the key's in_flight claim stands until its lease ends, and
				// a retry with the same key before then is 409
				// idempotency_in_flight, so the advice is the lease. Record
				// create's claim rolled back with the write (TICK-688), so
				// its retry can run at once: it advises ClaimRetryAfter.
				w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter(r)/time.Second)))
			}
			if pe.code == problem.RateLimited {
				// A tenant's second access dry run, or an outside user's
				// ticket over the hourly limit; the rate limit itself answers
				// before the handlers.
				after := dryRunRetryAfter
				if tm, ok := errors.AsType[*tooManyTicketsError](pe.err); ok {
					after = strconv.Itoa(int(math.Ceil(tm.after.Seconds())))
				}
				w.Header().Set("Retry-After", after)
			}
			h.reg.WriteError(w, r, h.log, pe.code, pe.err)
			return
		}
		if secret, ok := errors.AsType[*secrets.ErrSecretInDiff](err); ok {
			// audit.Append refused the write. This pointer is into the document
			// the audit entry compares. A handler whose request has the value at
			// another place answers with a problemError instead.
			h.reg.Write(w, r, problem.ConfigSecretInContent, h.secretRefused(r.Context(), secret, string(secret.Path)).fields...)
			return
		}
		if errors.Is(err, jsondiff.ErrTooLarge) {
			// Any audited write, whichever handler it came through.
			h.reg.WriteError(w, r, h.log, problem.ChangeTooLarge, err)
			return
		}
		a.StrictResponseError(w, r, err)
	}
}

// secretRefused logs a secret that the audit entry of a configuration write
// refused, and is its problem: pointer is its place in the request. Neither
// holds the value.
func (h *handlers) secretRefused(ctx context.Context, secret *secrets.ErrSecretInDiff, pointer string) *problemError {
	h.log.WarnContext(ctx, "write refused: secret in content",
		slog.String("code", string(problem.ConfigSecretInContent)), slog.Any("secret", secret))
	return &problemError{problem.ConfigSecretInContent, []problem.FieldError{invalid(pointer, "secret")}, secret}
}

// retryAfter is the Retry-After a write on r's route advises with 503
// retry_later: idempotency.ClaimRetryAfter for record create and a run of an
// action, the routes that claim their key in their write transaction
// (TICK-688), and for the cancel of a setup, which takes no key at all; idempotency.Lease for every other route (TICK-690). The idempotency
// middleware advises the same on 409 idempotency_in_flight.
func retryAfter(r *http.Request) time.Duration {
	if r.Pattern == createRecordPattern || r.Pattern == runActionPattern || r.Pattern == claimGuestPattern || r.Pattern == abandonPattern {
		return idempotency.ClaimRetryAfter
	}
	return idempotency.Lease
}

// refuseWrites answers 501 to a tenant write when no key store is configured.
func refuseWrites(reg *problem.Registry, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
				next.ServeHTTP(w, r)
			default:
				reg.WriteError(w, r, log, problem.NotImplemented, errors.New("idempotency store not configured"))
			}
		})
	}
}

// writeSecondApproval answers a widening change the two-person rule refused:
// 409 with why it widens (ADR-012-A1 A1-7).
func (h *handlers) writeSecondApproval(w http.ResponseWriter, r *http.Request, e *authz.SecondApprovalError) {
	reasons := make([]problem.ChangeReason, len(e.Reasons))
	for i, c := range e.Reasons {
		reasons[i] = problem.ChangeReason(c)
	}
	h.log.WarnContext(r.Context(), "access change needs a second approval", slog.String("code", string(problem.SecondApprovalRequired)), slog.Int("reasons", len(reasons)))
	h.reg.WriteSecondApproval(w, r, reasons)
}
