// Command nava-onboard serves the operator API (POST /api/v1/operator/tenants,
// ADR-001 A.3, PLAN-001 T21) in its own process, with its own listener. It is
// the only process that reads the onboarding service account's secret and the
// nava_onboard database URL: nava-core, which parses every tenant's input,
// never does, and answers the operator routes 501.
//
// The same listener serves the operator web app (ADR-016 D11).
//
// The admin listener serves /metrics, /healthz and /readyz.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle/operatorbundle"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/db"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/health"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/httpobs"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/logging"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var err error
	switch {
	case len(os.Args) > 1 && os.Args[1] == "reconcile-auditors":
		err = reconcileAuditors(ctx, os.LookupEnv, os.Stdout, os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "reconcile-default-acl":
		err = reconcileDefaultACL(ctx, os.LookupEnv, os.Stdout, os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "reconcile-default-actions":
		err = reconcileDefaultActions(ctx, os.LookupEnv, os.Stdout, os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "two-person-off":
		err = twoPersonOff(ctx, os.LookupEnv, os.Stdout, os.Args[2:])
	default:
		err = run(ctx, os.LookupEnv, os.Stdout)
	}
	stop()
	if err != nil {
		slog.ErrorContext(ctx, "nava-onboard stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, lookup config.LookupFunc, stdout io.Writer) error {
	cfg, err := config.LoadOnboard(lookup)
	if err != nil {
		return err
	}
	log := logging.New(stdout, cfg.Log)
	telemetry.RouteErrors(log)

	tel, err := telemetry.New(ctx, cfg.Telemetry)
	if err != nil {
		return err
	}
	log = logging.WithExport(log, tel.LogHandler("nava-onboard"), cfg.Log.Level)
	flush := func() error {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Telemetry.ShutdownTimeout)
		defer cancel()
		return tel.Shutdown(flushCtx)
	}

	handler, appPool, closeAll, err := build(ctx, log, tel, cfg)
	if err == nil {
		defer closeAll()
		handler, err = withOperatorWeb(log, tel, handler, cfg.Operators, cfg.BuildID)
	}
	if err != nil {
		_ = flush()
		return err
	}

	mon, err := health.NewMonitor(log, tel.MeterProvider,
		[]health.Check{{Name: "postgres", Critical: true, Probe: appPool.Ping}}, health.Options{})
	if err != nil {
		_ = flush()
		return err
	}
	listeners := []struct {
		name string
		srv  *http.Server
	}{
		{"operator", server.New(cfg.Addr, cfg.HTTP, handler, log)},
		{"admin", telemetry.NewAdminServer(cfg.AdminAddr, cfg.HTTP, telemetry.NewAdminHandler(log, tel, mon.Routes), log)},
	}
	warnDevIdPHosts(ctx, log, cfg.DevIdPHosts)
	log.InfoContext(ctx, "nava-onboard listening", slog.String("addr", cfg.Addr), slog.String("admin_addr", cfg.AdminAddr))

	stopCtx, stopAll := context.WithCancel(ctx)
	defer stopAll()
	errs := make([]error, len(listeners))
	var wg sync.WaitGroup
	wg.Go(func() { mon.Run(stopCtx) })
	for i, l := range listeners {
		wg.Go(func() {
			defer stopAll()
			errs[i] = serve(stopCtx, l.srv, cfg.HTTP.ShutdownTimeout)
		})
	}
	wg.Wait()
	telErr := flush()
	if telErr != nil {
		log.WarnContext(ctx, "telemetry shutdown failed", slog.Any("error", telErr))
	}
	return errors.Join(append(errs, telErr)...)
}

// withOperatorWeb serves the operator web app (ADR-016 D11) on the operator
// API's listener, at every path the API, health and metrics do not own. The app
// signs in at the operators' one issuer, the one NAVA_OPERATORS names.
func withOperatorWeb(log *slog.Logger, tel *telemetry.Telemetry, api http.Handler, operators []config.OperatorEntry, buildID string) (http.Handler, error) {
	if len(operators) == 0 {
		return nil, errors.New("operator web: no operator, so no issuer to sign in at")
	}
	issuer := operators[0].Issuer
	for _, o := range operators {
		if o.Issuer != issuer {
			return nil, errors.New("operator web: NAVA_OPERATORS names more than one issuer")
		}
	}
	web, err := operatorbundle.Handler(issuer, buildID)
	if err != nil {
		return nil, fmt.Errorf("operator web: %w", err)
	}
	logged := httpobs.Middleware(log, tel, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Pattern = "/" // the access log's route (httpobs)
		web.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if consolebundle.IsReserved(r.URL.Path) || consolebundle.IsReserved(r.URL.EscapedPath()) {
			api.ServeHTTP(w, r)
			return
		}
		logged.ServeHTTP(w, r)
	}), nil
}

// warnDevIdPHosts logs one WARN naming the dev-allowed IdP hosts when the list
// is not empty. There is no production marker in the config to refuse on, so
// the warning is the only guard.
func warnDevIdPHosts(ctx context.Context, log *slog.Logger, hosts []string) {
	if len(hosts) == 0 {
		return
	}
	log.WarnContext(ctx, "dev IdP allow-list is on: http private IdP hosts are accepted under "+keycloak.DevIdPPathPrefix+"; never set this in production",
		slog.Any("hosts", hosts))
}

// backends are the database stores and Keycloak adapters both the operator
// API and the upgrade reconcile use.
type backends struct {
	// appPool (nava_app) also serves the operator's promote and demote
	// routes (TICK-1218): db/grants.yaml gives nava_app UPDATE (slot).
	appPool *pgxpool.Pool
	// onboardPool (nava_onboard) also serves the operator's tenant limits
	// route, tenant_limits' only writer (AR-TICK-916-01).
	onboardPool *pgxpool.Pool
	// tenantListPool (nava_tenant_list, 2 connections) serves only the
	// operator's tenant list and lookup (ADR-016 D1), read-only.
	tenantListPool *pgxpool.Pool
	store          *onboard.PGStore
	dir            *keycloak.Directory
	adapter        *keycloak.Adapter
	reg            *onboard.Registry
	specs          *onboard.Specs
	close          func()
}

// newBackends opens a nava_app pool (tenant-token refusal, the invite's
// registry), a nava_onboard pool, and the Keycloak adapters.
func newBackends(ctx context.Context, log *slog.Logger, tel *telemetry.Telemetry, cfg config.Onboard) (*backends, error) {
	appPool, err := newPool(ctx, tel, cfg.DatabaseURL, "NAVA_DATABASE_URL", 4)
	if err != nil {
		return nil, err
	}
	onboardPool, err := newPool(ctx, tel, cfg.OnboardDatabaseURL, "NAVA_ONBOARD_DATABASE_URL", 8)
	if err != nil {
		appPool.Close()
		return nil, err
	}
	tenantListPool, err := newPool(ctx, tel, cfg.TenantListDatabaseURL, "NAVA_TENANT_LIST_DATABASE_URL", 2)
	if err != nil {
		onboardPool.Close()
		appPool.Close()
		return nil, err
	}
	b := &backends{appPool: appPool, onboardPool: onboardPool, tenantListPool: tenantListPool}
	b.close = func() {
		if b.adapter != nil {
			_ = b.adapter.Close(context.Background())
		}
		tenantListPool.Close()
		onboardPool.Close()
		appPool.Close()
	}
	out, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{})
	if err != nil {
		b.close()
		return nil, err
	}
	ops := make([]keycloak.OperatorSubject, 0, len(cfg.Operators))
	for _, o := range cfg.Operators {
		ops = append(ops, keycloak.OperatorSubject{Issuer: o.Issuer, Subject: o.Subject})
	}
	b.adapter, err = keycloak.New(ctx, keycloak.Config{
		Issuers:       cfg.OIDCIssuers,
		FetchBaseURL:  cfg.OIDCFetchBaseURL,
		Operators:     ops,
		Logger:        log,
		MeterProvider: tel.MeterProvider,
		Store:         pgstore.New(appPool),
	}, out)
	if err != nil {
		b.close()
		return nil, fmt.Errorf("identity: %w", err)
	}
	b.reg = onboard.NewRegistry(appPool)
	b.store, err = onboard.NewPGStore(onboardPool, b.reg)
	if err != nil {
		b.close()
		return nil, err
	}
	b.specs = onboard.NewSpecs()
	b.dir, err = keycloak.NewDirectory(keycloak.DirectoryConfig{
		BaseURL:     cfg.KeycloakURL,
		Realm:       cfg.KeycloakRealm,
		Runtime:     keycloak.ClientCredentials{ClientID: cfg.RuntimeClientID, ClientSecret: cfg.RuntimeClientSecret},
		Onboarding:  &keycloak.ClientCredentials{ClientID: cfg.OnboardClientID, ClientSecret: cfg.OnboardClientSecret},
		Registry:    b.reg,
		IdPs:        b.specs.Source,
		Invites:     b.store,
		InviteTTL:   cfg.InviteTTL,
		DevIdPHosts: cfg.DevIdPHosts,
		Logger:      log,
	}, out)
	if err != nil {
		b.close()
		return nil, fmt.Errorf("directory: %w", err)
	}
	return b, nil
}

// build wires the onboarding service.
func build(ctx context.Context, log *slog.Logger, tel *telemetry.Telemetry, cfg config.Onboard) (http.Handler, *pgxpool.Pool, func(), error) {
	b, err := newBackends(ctx, log, tel, cfg)
	if err != nil {
		return nil, nil, nil, err
	}
	svc, err := onboard.New(onboard.Options{
		Store: b.store, Directory: b.dir, Finder: b.dir, Domains: b.reg, ACL: onboard.ACLStore{Pool: b.appPool}, Actions: onboard.NewOnboardingActions(b.appPool, log), Index: onboard.IndexStore{Pool: b.appPool}, Specs: b.specs,
		Resolver: onboard.NewNetResolver(), DevIdPHosts: cfg.DevIdPHosts, Issuer: cfg.Issuer, Log: log,
	})
	if err != nil {
		b.close()
		return nil, nil, nil, err
	}
	abandoner, err := onboard.NewAbandoner(b.store, b.dir, log)
	if err != nil {
		b.close()
		return nil, nil, nil, err
	}
	h, err := server.NewHandler(log, tel, b.adapter, nil, server.WithOperator(b.adapter, svc), server.WithOperatorLimits(b.onboardPool), server.WithOperatorEmbeddingClients(b.onboardPool, b.dir), server.WithOperatorFieldIndex(b.appPool), server.WithOperatorTenantList(b.tenantListPool), server.WithOperatorTenantState(b.onboardPool), server.WithOperatorAbandon(abandoner), server.WithOperatorPortalAddresses(b.onboardPool, cfg.PortalDomain), server.WithOperatorExternalConnections(b.onboardPool, onboard.NewNetResolver(), cfg.DevIdPHosts), server.WithFirstPartyClients(cfg.FirstPartyClients), server.OperatorOnly())
	if err != nil {
		b.close()
		return nil, nil, nil, err
	}
	return h, b.appPool, b.close, nil
}

// parseTenantIDs reads the tenant ids named on the command line.
func parseTenantIDs(args []string) ([]uuid.UUID, error) {
	if len(args) == 0 {
		return nil, errors.New("usage: nava-onboard reconcile-auditors|reconcile-default-acl|reconcile-default-actions TENANT_ID [TENANT_ID ...]")
	}
	tenants := make([]uuid.UUID, 0, len(args))
	for _, a := range args {
		id, err := uuid.Parse(a)
		if err != nil || id == uuid.Nil {
			return nil, fmt.Errorf("%q is not a tenant id", a)
		}
		tenants = append(tenants, id)
	}
	return tenants, nil
}

// reconcileAuditors is the upgrade job `nava-onboard reconcile-auditors
// <tenant-id>...` (TICK-567): each named active tenant that has no auditors
// group gets one, in its own tenant context, one tenant at a time. Safe to run
// again; it adds no member. The tenant ids come from the operator (the
// nava_onboard role sees one tenant at a time and cannot list them).
func reconcileAuditors(ctx context.Context, lookup config.LookupFunc, stdout io.Writer, args []string) error {
	tenants, err := parseTenantIDs(args)
	if err != nil {
		return err
	}
	cfg, err := config.LoadOnboard(lookup)
	if err != nil {
		return err
	}
	log := logging.New(stdout, cfg.Log)
	tel, err := telemetry.New(ctx, cfg.Telemetry)
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Telemetry.ShutdownTimeout)
		defer cancel()
		_ = tel.Shutdown(flushCtx)
	}()
	b, err := newBackends(ctx, log, tel, cfg)
	if err != nil {
		return err
	}
	defer b.close()
	sum, err := onboard.ReconcileAuditorGroups(ctx, b.store, b.dir, log, tenants)
	log.InfoContext(ctx, "auditors group reconcile done",
		slog.Int("created", sum.Created), slog.Int("unchanged", sum.Unchanged), slog.Int("failed", sum.Failed))
	return err
}

// reconcileDefaultACL is the backfill job `nava-onboard reconcile-default-acl
// <tenant-id>...` (P3-35): each named tenant whose incident type has no ACL
// version gets the default incident ACL, as onboarding gives it to a new
// tenant, with its audit entry. A type whose current version onboarding itself
// published gets the requester's write fields (ADR-010-A7) as its next version,
// once; a version anyone else published is left alone. One tenant at a time, in
// its own tenant transactions, so it is safe to run again. It needs only the database: no Keycloak call.
func reconcileDefaultACL(ctx context.Context, lookup config.LookupFunc, stdout io.Writer, args []string) error {
	return withAppPool(ctx, lookup, stdout, args, func(pool *pgxpool.Pool, log *slog.Logger, tenants []uuid.UUID) error {
		sum, err := onboard.ReconcileDefaultACLs(ctx, onboard.ACLStore{Pool: pool}, log, tenants)
		log.InfoContext(ctx, "default acl reconcile done",
			slog.Int("published", sum.Published), slog.Int("upgraded", sum.Upgraded), slog.Int("unchanged", sum.Unchanged), slog.Int("failed", sum.Failed))
		return err
	})
}

// reconcileDefaultActions is the job `nava-onboard reconcile-default-actions
// <tenant-id>...` (TICK-1647): each named tenant's incident, request and
// change types that have no action document get the ready-made one, as
// onboarding gives it to a new tenant, with its audit entry. A document anyone
// published is left alone, so it is safe to run again. It needs only the
// database: no Keycloak call.
func reconcileDefaultActions(ctx context.Context, lookup config.LookupFunc, stdout io.Writer, args []string) error {
	return withAppPool(ctx, lookup, stdout, args, func(pool *pgxpool.Pool, log *slog.Logger, tenants []uuid.UUID) error {
		sum, err := onboard.ReconcileDefaultActions(ctx, onboard.NewReconcileActions(pool, log), log, tenants)
		log.InfoContext(ctx, "default actions reconcile done, types counted",
			slog.Int("published", sum.Published), slog.Int("unchanged", sum.Unchanged), slog.Int("skipped", sum.Skipped), slog.Int("failed", sum.Failed))
		return err
	})
}

// withAppPool runs a job on the tenants named in args, as nava_app.
func withAppPool(ctx context.Context, lookup config.LookupFunc, stdout io.Writer, args []string, job func(*pgxpool.Pool, *slog.Logger, []uuid.UUID) error) error {
	tenants, err := parseTenantIDs(args)
	if err != nil {
		return err
	}
	cfg, err := config.LoadOnboard(lookup)
	if err != nil {
		return err
	}
	log := logging.New(stdout, cfg.Log)
	tel, err := telemetry.New(ctx, cfg.Telemetry)
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Telemetry.ShutdownTimeout)
		defer cancel()
		_ = tel.Shutdown(flushCtx)
	}()
	pool, err := newPool(ctx, tel, cfg.DatabaseURL, "NAVA_DATABASE_URL", 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	return job(pool, log, tenants)
}

// newPool connects lazily as the URL's role, with unnamed statements so it
// works behind PgBouncer's transaction mode. The error never carries the URL:
// it holds a password.
func newPool(ctx context.Context, tel *telemetry.Telemetry, dsn, name string, maxConns int32) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("%s is not a valid PostgreSQL connection string", name)
	}
	pc.MaxConns = maxConns
	pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pc.ConnConfig.ConnectTimeout = 5 * time.Second
	return db.NewPool(ctx, pc, tel)
}

// serve runs srv until it fails or ctx is done, then drains it.
func serve(ctx context.Context, srv *http.Server, drain time.Duration) error {
	errc := make(chan error, 1)
	go func() { errc <- recovered(srv.ListenAndServe) }()
	var serveErr error
	served := false
	select {
	case serveErr = <-errc:
		served = true
	case <-ctx.Done():
	}
	drainCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drain)
	defer cancel()
	shutErr := srv.Shutdown(drainCtx)
	if !served {
		serveErr = <-errc
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	return errors.Join(serveErr, shutErr)
}

// recovered turns a panic in fn into an error carrying the stack.
func recovered(fn func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v\n%s", v, debug.Stack())
		}
	}()
	return fn()
}
