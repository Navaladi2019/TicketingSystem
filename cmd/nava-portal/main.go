// Command nava-portal is the sign-in service of outside users (ADR-017 D4): it
// serves /portal on every tenant's support address, emails codes, signs people
// in through their own company and starts sessions. It connects as nava_portal, which cannot read a ticket, and it is
// the only process with NAVA_PORTAL_CODE_KEY. nava-core serves the rest of the
// address (/api/v1) and checks the sessions.
//
// The listener is only for the reverse proxy (NAVA_TRUSTED_PROXIES). The admin
// listener serves /metrics, /healthz and /readyz.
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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/mail/smtp"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/db"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/health"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/logging"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portal"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc"
	"github.com/Navaladi2019/TicketingSystem/internal/portalbundle"
)

// poolMaxConns matches nava_portal's pool_size at PgBouncer (docs/budgets.md).
const poolMaxConns = 5

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.LookupEnv, os.Stdout)
	stop()
	if err != nil {
		slog.ErrorContext(ctx, "nava-portal stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, lookup config.LookupFunc, stdout io.Writer) error {
	cfg, err := config.LoadPortalService(lookup)
	if err != nil {
		return err
	}
	log := logging.New(stdout, cfg.Log)
	telemetry.RouteErrors(log)
	tel, err := telemetry.New(ctx, cfg.Telemetry)
	if err != nil {
		return err
	}
	log = logging.WithExport(log, tel.LogHandler("nava-portal"), cfg.Log.Level)
	flush := func() error {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Telemetry.ShutdownTimeout)
		defer cancel()
		return tel.Shutdown(flushCtx)
	}

	s, err := build(ctx, log, tel, cfg)
	if err != nil {
		_ = flush()
		return err
	}
	defer s.pool.Close()

	listeners := []*http.Server{
		newServer(cfg, s.handler, log),
		telemetry.NewAdminServer(cfg.AdminAddr, cfg.HTTP, telemetry.NewAdminHandler(log, tel, s.monitor.Routes), log),
	}
	if cfg.Portal.Rules.OriginScheme == "http" {
		log.WarnContext(ctx, "NAVA_PORTAL_ORIGIN_SCHEME is http; never set this in production")
	}
	if len(cfg.DevIdPHosts) > 0 {
		log.WarnContext(ctx, "NAVA_PORTAL_DEV_IDP_HOSTS is set; never set this in production")
	}
	log.InfoContext(ctx, "nava-portal listening", slog.String("addr", cfg.Addr), slog.String("admin_addr", cfg.AdminAddr))

	stopCtx, stopAll := context.WithCancel(ctx)
	defer stopAll()
	errs := make([]error, len(listeners))
	var wg sync.WaitGroup
	wg.Go(func() { s.monitor.Run(stopCtx) })
	wg.Go(func() { s.queue.Run(stopCtx) })
	for i, srv := range listeners {
		wg.Go(func() {
			defer stopAll()
			errs[i] = serve(stopCtx, srv, cfg.HTTP.ShutdownTimeout)
		})
	}
	wg.Wait()
	telErr := flush()
	if telErr != nil {
		log.WarnContext(ctx, "telemetry shutdown failed", slog.Any("error", telErr))
	}
	return errors.Join(append(errs, telErr)...)
}

type service struct {
	pool      *pgxpool.Pool
	queue     *mail.Queue
	monitor   *health.Monitor
	companies portal.Companies
	handler   http.Handler
}

// build wires the service. It connects to nothing: /readyz reports the
// database, and an unreachable mail relay shows in the log and the metric.
func build(ctx context.Context, log *slog.Logger, tel *telemetry.Telemetry, cfg config.PortalService) (_ *service, err error) {
	code, err := portal.ParseCodeKey(cfg.CodeKey)
	if err != nil {
		return nil, fmt.Errorf("NAVA_PORTAL_CODE_KEY: %w", err)
	}
	guests, err := guestcode.ParseKey(cfg.CodeKey)
	if err != nil {
		return nil, fmt.Errorf("NAVA_PORTAL_CODE_KEY: %w", err)
	}
	relay, err := smtp.New(smtp.Config{Addr: cfg.SMTPAddr, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, TLS: cfg.SMTPTLS, From: cfg.MailFrom})
	if err != nil {
		return nil, fmt.Errorf("NAVA_PORTAL_SMTP_*, NAVA_PORTAL_MAIL_FROM: %w", err)
	}
	s := &service{}
	s.queue, err = mail.NewQueue(relay, mail.QueueOptions{AlertPerDay: cfg.MailAlertPerDay, Log: log, Meter: tel.MeterProvider})
	if err != nil {
		return nil, err
	}
	s.companies, err = newCompanies(tel, cfg)
	if err != nil {
		return nil, err
	}
	errorCodes, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		return nil, err
	}
	reg, err := problem.LoadRegistry(errorCodes)
	if err != nil {
		return nil, err
	}
	s.pool, err = newPool(ctx, tel, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			s.pool.Close()
		}
	}()
	s.monitor, err = health.NewMonitor(log, tel.MeterProvider, []health.Check{{
		Name: "postgres", Critical: true,
		// Also the role: ready means connected as nava_portal and nothing more.
		Probe: func(ctx context.Context) error {
			if err := s.pool.Ping(ctx); err != nil {
				return err
			}
			return portal.AssertRole(ctx, s.pool)
		},
	}}, health.Options{})
	if err != nil {
		return nil, err
	}
	page, err := portalbundle.Handler(portalbundle.Embedded())
	if err != nil {
		return nil, err
	}
	s.handler, err = portal.NewHandler(portal.Options{
		Page:       page,
		Pool:       s.pool,
		Hosts:      cfg.Portal.Rules,
		SessionKey: cfg.Portal.Key, CodeKey: code, GuestKey: guests, PuzzleBits: cfg.PuzzleBits, NewCodesPerDay: cfg.NewCodesPerDay,
		Mail: s.queue, Companies: s.companies, Registry: reg, Log: log, Telemetry: tel,
	})
	return s, err
}

// newCompanies is the adapter to connected companies. Their addresses come from
// outside, so its client reaches public ones only; the one exception is the
// local stack's stand-in company.
func newCompanies(tel *telemetry.Telemetry, cfg config.PortalService) (portal.Companies, error) {
	secrets, err := oidc.OpenSecrets(cfg.ClientSecretsDir)
	if err != nil {
		return nil, fmt.Errorf("NAVA_PORTAL_CLIENT_SECRETS_DIR: %w", err)
	}
	client, err := telemetry.NewOutboundClient(tel, telemetry.EgressPublicOnly, telemetry.OutboundOptions{})
	if err != nil {
		return nil, err
	}
	o := oidc.Options{Client: client, Secrets: secrets}
	if len(cfg.DevIdPHosts) > 0 {
		if o.DevClient, err = telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{}); err != nil {
			return nil, err
		}
		for _, h := range cfg.DevIdPHosts {
			o.DevHosts = append(o.DevHosts, oidc.DevHost(h))
		}
	}
	return oidc.New(o)
}

// newPool opens the pool lazily, so a database that is down shows on /readyz
// instead of stopping the service. The error never quotes the URL.
func newPool(ctx context.Context, tel *telemetry.Telemetry, dsn string) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("NAVA_PORTAL_DATABASE_URL is not a valid PostgreSQL connection string")
	}
	pc.MaxConns = poolMaxConns
	pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pc.ConnConfig.ConnectTimeout = 5 * time.Second
	return db.NewPool(ctx, pc, tel)
}

// newServer is the listener behind the proxy. internal/server has one too, but
// importing it would link nava-core's API and token checks into this service.
func newServer(cfg config.PortalService, h http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           h,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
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
