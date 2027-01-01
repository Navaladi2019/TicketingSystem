// Command nava-worker is the platform's Temporal worker (PLAN-001 T31b). main
// only wires configuration, telemetry, the guarded Temporal client and worker,
// and the admin listener together.
//
// The worker's client and worker come only from workerguard.ConfigureClient
// and workerguard.WorkerOptions; activity code gets no Temporal client
// (AR-025). /metrics, /healthz and /readyz are served on NAVA_ADMIN_ADDR by
// telemetry.NewAdminHandler, which is not wrapped in httpobs.Middleware
// (TICK-94 item 1). There is no public listener: NAVA_HTTP_ADDR is ignored.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/seal"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/estimates"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/backfill"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/db"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/health"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/logging"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/temporaltls"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/temporalstatus"
	"github.com/Navaladi2019/TicketingSystem/internal/schemabackfill"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/agentports"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/recordports"
)

// The namespace and the only task queue on the Authorizer's allow-list
// (docs/temporal-server.md, D9: platformTaskQueues = {nava-tq}).
const (
	namespace = "nava"
	taskQueue = "nava-tq"
)

// workerMaxConns is the width of the worker's main pool, always explicit:
// pgxpool's default, max(4, NumCPU), ignores container CPU limits, and a pool
// wider than PgBouncer's nava_worker server pool lets every server connection
// sit inside an open write transaction while its audit transaction waits for
// one (TICK-88, one layer down).
// pipelineMaxConns is the width of the record pipeline's own pool: its
// TxRunner opens a second connection while the write's transaction holds one
// of the main pool's, and runs one short audit INSERT (cascade_too_deep,
// cascade_rejected) per transaction. Plus one for the readiness probe
// (health.Postgres), the three must fit nava_worker's PgBouncer pool_size
// (deploy/compose/pgbouncer/pgbouncer.ini; TestWorkerPoolsFitPgBouncer,
// docs/budgets.md "Worker pipeline pool"). Neither follows pool_max_conns in
// the connection string.
const (
	workerMaxConns   = 10
	pipelineMaxConns = 4
)

// service names the binary on the logs it exports.
const service = "nava-worker"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.LookupEnv, os.Stdout)
	stop()
	if err != nil {
		slog.ErrorContext(ctx, "nava-worker stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

// run starts the worker, then serves the admin listener until ctx is
// cancelled, the listener fails or the worker stops on a fatal error. It stops
// the worker before draining the listener, and flushes telemetry last. A fatal
// worker error is returned, so the process exits non-zero and compose
// restarts it instead of /readyz staying 200 with no poller.
func run(ctx context.Context, lookup config.LookupFunc, stdout io.Writer) error {
	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	if cfg.Deps.TemporalAddress == "" || cfg.Deps.DatabaseURL == "" {
		return errors.New("config: nava-worker needs NAVA_TEMPORAL_ADDRESS and NAVA_DATABASE_URL")
	}
	log := logging.New(stdout, cfg.Log)
	telemetry.RouteErrors(log)

	tel, err := telemetry.New(ctx, cfg.Telemetry)
	if err != nil {
		return err
	}
	log = exportLogs(log, tel, cfg.Log.Level)
	flush := func() error {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Telemetry.ShutdownTimeout)
		defer cancel()
		err := tel.Shutdown(flushCtx)
		if err != nil {
			log.WarnContext(flushCtx, "telemetry shutdown failed", slog.Any("error", err))
		}
		return err
	}

	fatal := make(chan error, 1)
	w, mon, refresher, closeDeps, err := newWorker(ctx, log, tel, cfg, lookup, fatal)
	if err != nil {
		return errors.Join(err, flush())
	}
	defer closeDeps()
	// Start polls nothing until the namespace answers, so /readyz is served
	// only once the worker runs.
	if err := w.Start(); err != nil {
		return errors.Join(fmt.Errorf("temporal worker start: %w", err), flush())
	}
	// TODO(TODO-004): no alert rule fires on the guard denies this listener
	// exports (nava_worker_guard_decisions_total{outcome!="allow"}).
	admin := telemetry.NewAdminServer(cfg.HTTP.AdminAddr, cfg.HTTP, telemetry.NewAdminHandler(log, tel, mon.Routes), log)
	log.InfoContext(ctx, "nava-worker running",
		slog.String("task_queue", taskQueue), slog.String("admin_addr", cfg.HTTP.AdminAddr),
		slog.Bool("trace_export", tel.Exporting()))

	monCtx, stopMon := context.WithCancel(ctx)
	monDone := make(chan struct{})
	go func() { defer close(monDone); mon.Run(monCtx) }()
	estDone := make(chan struct{})
	go func() { defer close(estDone); refresher.Run(monCtx) }()
	serveErr := serve(ctx, log, admin, w, fatal, cfg)
	stopMon()
	<-monDone
	<-estDone
	return errors.Join(serveErr, flush())
}

// exportLogs adds OTLP export, under the nava-worker name, to log. It returns
// log unchanged when log export is off.
func exportLogs(log *slog.Logger, tel *telemetry.Telemetry, level slog.Leveler) *slog.Logger {
	return logging.WithExport(log, tel.LogHandler(service), level)
}

// newWorker builds the guarded client and worker, the workflow_ref and sealer
// activities' pool and the readiness checks, registers the audit sealer, and
// registers the interpreter when workflows are on: interpreterActivities
// returns its ports (the database DefinitionStore in a production build, the
// fixtures in an interptest build), and nothing with workflows off (an
// interptest build refuses that combination below). The returned func closes the client and the pools; call it after the worker has
// stopped.
func newWorker(ctx context.Context, log *slog.Logger, tel *telemetry.Telemetry, cfg config.Config, lookup config.LookupFunc, fatal chan<- error) (worker.Worker, *health.Monitor, *estimates.Refresher, func(), error) {
	models, err := settings.LoadInstallation(cfg.AIConfigFile)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	agents, err := agentsOn(cfg.AgentPinsOff)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	tlsConfig, err := temporaltls.Load(cfg.Deps.TemporalTLS)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	workflows, err := workflowsMode(lookup)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	// The date sweep's interval (ADR-019 D11): out of range stops the worker
	// here, before it connects to anything.
	sweepInterval, err := datesweep.IntervalFromEnv(lookup)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	checkInterval, err := runcheck.IntervalFromEnv(lookup)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	tt, err := tel.NewTemporal(log)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	g, err := workerguard.New(log, tel.MeterProvider)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	poolCfg, err := pgxpool.ParseConfig(cfg.Deps.DatabaseURL)
	if err != nil {
		// The error quotes the connection string, which is a credential.
		return nil, nil, nil, nil, errors.New("config: NAVA_DATABASE_URL is not a valid PostgreSQL connection string")
	}
	poolCfg.MaxConns = workerMaxConns
	pool, err := db.NewPool(ctx, poolCfg, tel)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	conv, err := claimcheck.New(pool, log, tel.MeterProvider)
	if err != nil {
		pool.Close()
		return nil, nil, nil, nil, err
	}
	c, err := client.NewLazyClient(clientOptions(log, cfg.Deps.TemporalAddress, tlsConfig, tt, conv))
	if err != nil {
		pool.Close()
		return nil, nil, nil, nil, errors.New("temporal: cannot create the client")
	}
	pg, closePG, err := health.Postgres(ctx, cfg.Deps.DatabaseURL)
	if err != nil {
		c.Close()
		pool.Close()
		return nil, nil, nil, nil, err
	}
	// The record pipeline's own pool (see interpreterActivities).
	pipeCfg := poolCfg.Copy()
	pipeCfg.MaxConns = pipelineMaxConns
	pipePool, err := db.NewPool(ctx, pipeCfg, tel)
	if err != nil {
		closePG()
		pool.Close()
		c.Close()
		return nil, nil, nil, nil, err
	}
	closeAll := func() { closePG(); pipePool.Close(); pool.Close(); c.Close() }

	acts, err := interpreterActivities(lookup, pool, pipePool, workflows, tel.MeterProvider)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}
	if acts != nil && !workflows {
		closeAll()
		return nil, nil, nil, nil, errors.New("config: " + WorkflowsEnv + "=off cannot run the interpreter")
	}

	runs := agent.Runs{Pool: pool, Models: models, Pin: adkhost.Pin}
	if acts != nil {
		acts.Agents = agentports.Agents{Runs: runs}
	}
	host, err := newAgentHost(runs, tel)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}

	// Temporal gates readiness here: a worker that cannot reach the frontend
	// does nothing. The probe uses the worker's own client.
	tc := health.Check{Name: "temporal", Critical: true, Probe: func(ctx context.Context) error {
		_, err := c.WorkflowService().GetSystemInfo(ctx, &workflowservice.GetSystemInfoRequest{})
		return err
	}}
	mon, err := health.NewMonitor(log, tel.MeterProvider, []health.Check{pg, tc}, health.Options{})
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}

	sm, err := seal.NewMetrics(tel.MeterProvider)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}
	dm, err := datesweep.NewMetrics(tel.MeterProvider)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}
	rm, err := runcheck.NewMetrics(tel.MeterProvider)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}
	fm, err := backfill.NewMetrics(tel.MeterProvider)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}
	// The backfill's uncoerced values go to the counter the records
	// trigger's do (nava_field_index_uncoerced_total, ADR-006 R5, TICK-974):
	// the interpreter writer's instance, registered once.
	um, err := uncoercedCounter(acts, tel.MeterProvider)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}
	// The record activities evaluate access policies (recordports).
	if err := authz.RegisterMetrics(tel.MeterProvider); err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}

	// The hourly entity_record_estimates refresh (TICK-1071, D-11A2-2). Off at
	// interval 0: it then reports an age from start, and the alert says so.
	interval, err := estimates.IntervalFromEnv(lookup)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}
	refresher, err := estimates.New(estimates.PoolStore{Pool: pool}, tel.MeterProvider, log, estimates.Options{Interval: interval})
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}

	// The sealer is registered unless WorkflowsEnv is off (a stack-only
	// activity worker), so the worker polls workflow tasks on nava-tq.
	// The schema backfill (ADR-009, TICK-920) runs on its own queue. Its D7
	// cap is pool-wide (TICK-1208): at most sb.concurrency tenants have a
	// job filling or running across every replica, each holding one of that
	// many PostgreSQL advisory slots (schemabackfill.SlotLockClass). The
	// worker's own activity slots are not the cap and stay at the SDK
	// default: a held slot is a long-running activity.
	sb, err := schemaBackfillConfig(lookup, cfg.Deps.DatabaseURL)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}
	bm, err := schemabackfill.NewMetrics(tel.MeterProvider)
	if err != nil {
		closeAll()
		return nil, nil, nil, nil, err
	}

	w := worker.New(c, taskQueue, workerOptions(g, workflows, fatal))
	bw := worker.New(c, schemabackfill.TaskQueue, workerOptions(g, workflows, fatal))
	others := []worker.Worker{bw}
	// An agent's workflow and its activities run together, so a worker with no
	// workflows has none of either.
	var aw worker.Worker
	if agents && workflows {
		aw = worker.New(c, adkhost.TaskQueue, agentWorkerOptions(g, conv, pool, fatal))
		others = append(others, aw)
	} else {
		log.WarnContext(ctx, "agents are off: their runs and new AI steps wait", slog.String("pin", adkhost.Pin))
	}
	registerAll(w, bw, aw, registrations{
		agents:    host,
		refs:      &workerguard.Activities{Pool: pool},
		seal:      &seal.Activities{Pool: pool, Metrics: sm, Log: log},
		dateSweep: &datesweep.Activities{Pool: pool, Records: recordports.DateSweepRecords{}, Interval: sweepInterval, Metrics: dm, Log: log},
		runCheck: &runcheck.Activities{Pool: pool, Runs: temporalstatus.Runs{Pool: pool, Client: c}, Interval: checkInterval,
			Metrics: rm, Log: log},
		fields: &backfill.Activities{Pool: pool, Metrics: fm, Uncoerced: um, Log: log},
		interp: acts,
		schema: &schemabackfill.Activities{Pool: pool, Materializer: recordports.NewMaterializer(pipePool),
			Metrics: bm, Log: log, Slots: sb.concurrency, SlotConn: sb.slotConn},
		schemaWorkflow: &schemabackfill.Workflow{R6After: sb.r6After, PauseStart: sb.pauseStart},
	}, workflows)
	return workerGroup{Worker: w, others: others}, mon, refresher, closeAll, nil
}

// registrations is everything the process registers on its workers.
type registrations struct {
	agents         *adkhost.Host
	refs           *workerguard.Activities
	seal           *seal.Activities
	dateSweep      *datesweep.Activities
	runCheck       *runcheck.Activities
	fields         *backfill.Activities
	interp         *interp.Activities // nil registers no interpreter
	schema         *schemabackfill.Activities
	schemaWorkflow *schemabackfill.Workflow
}

// registerAll is the one place the process registers workflows and
// activities: w polls nava-tq, bw schema-backfill, and aw the queue of the agent
// host's pin, or is nil if that pin is off. Every activity it
// registers is declared held or exempt for a suspended tenant in
// interp.ActivityHolds (ADR-016 D6; TestEveryActivityIsHeldOrExempt).
func registerAll(w, bw, aw worker.Registry, r registrations, workflows bool) {
	registerWorkflowRef(w, r.refs)
	registerSealer(w, r.seal, workflows)
	registerDateSweep(w, r.dateSweep, workflows)
	registerRunCheck(w, r.runCheck, workflows)
	registerFieldIndex(w, r.fields, workflows)
	registerInterpreter(w, r.interp)
	registerSchemaBackfill(bw, r.schema, r.schemaWorkflow, workflows)
	registerAgents(aw, r.agents)
}

// workerGroup is the worker on nava-tq plus the others the process runs (the
// schema backfill's, on schema-backfill, and the agents'). Its Registry is nava-tq's; Start
// starts them all, stopping the ones it started if one fails; Stop stops
// them all. They share the client, so a fatal poll error on any of them
// reaches OnFatalError, and serve stops the group.
type workerGroup struct {
	worker.Worker
	others []worker.Worker
}

func (g workerGroup) Start() error {
	started := []worker.Worker{}
	for _, w := range append([]worker.Worker{g.Worker}, g.others...) {
		if err := w.Start(); err != nil {
			for _, s := range started {
				s.Stop()
			}
			return err
		}
		started = append(started, w)
	}
	return nil
}

func (g workerGroup) Stop() {
	for _, w := range g.others {
		w.Stop()
	}
	g.Worker.Stop()
}

// registerSchemaBackfill registers schema.backfill (ADR-009, TICK-920) on w,
// the worker that polls schema-backfill, when workflows is set, and its
// activities always, like registerSealer.
func registerSchemaBackfill(w worker.Registry, acts *schemabackfill.Activities, wf *schemabackfill.Workflow, workflows bool) {
	if workflows {
		wf.Register(w)
	}
	acts.Register(w)
}

// The schema backfill's settings.
const (
	// SchemaBackfillConcurrencyEnv caps how many tenants have a schema
	// backfill job filling or running at once across the whole worker pool,
	// not per replica (ADR-009 D7, TICK-1208): the others' jobs stay pending
	// until a slot frees. Every replica must set the same value. Default 4.
	SchemaBackfillConcurrencyEnv = "NAVA_SCHEMA_BACKFILL_CONCURRENCY"
	// SchemaBackfillR6AfterEnv is how long a failed_records job waits before
	// its R6 check (D-10-3), a Go duration. Default 168h.
	SchemaBackfillR6AfterEnv = "NAVA_SCHEMA_BACKFILL_R6_AFTER"
	// SchemaBackfillPauseStartEnv is the pause controller's start value and
	// floor between a job's pages, a Go duration from 0 (no pause) to
	// fieldindex.MaxPause (TICK-927, tuned from CI-12). Unset: the ADR-006
	// D10 default, fieldindex.InitialPause. A running job keeps the value it
	// started with.
	SchemaBackfillPauseStartEnv = "NAVA_SCHEMA_BACKFILL_PAUSE_START"
	// SchemaBackfillSlotDatabaseURLEnv is the session-pooled path the slots'
	// advisory locks are taken on (TICK-1208): PgBouncer's nava_slots entry,
	// pool_mode=session. Required, and never the same entry as
	// NAVA_DATABASE_URL: through the transaction pool a slot would never be
	// freed and two jobs could hold the same one.
	SchemaBackfillSlotDatabaseURLEnv = "NAVA_SCHEMA_BACKFILL_SLOT_DATABASE_URL"
)

type schemaBackfillSettings struct {
	concurrency int
	r6After     time.Duration
	pauseStart  *time.Duration // nil: the default
	slotConn    *pgx.ConnConfig
}

// schemaBackfillConfig reads the schema backfill's settings; a malformed
// value is an error, never a silent default. poolURL is NAVA_DATABASE_URL:
// the slot URL must name another entry (host, port or database). No error
// quotes a URL, which holds a credential.
func schemaBackfillConfig(lookup config.LookupFunc, poolURL string) (schemaBackfillSettings, error) {
	s := schemaBackfillSettings{concurrency: schemabackfill.DefaultSlots, r6After: schemabackfill.DefaultR6After}
	if v, ok := lookup(SchemaBackfillConcurrencyEnv); ok && v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 64 {
			return s, errors.New("config: " + SchemaBackfillConcurrencyEnv + " must be an integer from 1 to 64")
		}
		s.concurrency = n
	}
	if v, ok := lookup(SchemaBackfillR6AfterEnv); ok && v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Second {
			return s, errors.New("config: " + SchemaBackfillR6AfterEnv + " must be a duration of at least 1s")
		}
		s.r6After = d
	}
	if v, ok := lookup(SchemaBackfillPauseStartEnv); ok && v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 || d > fieldindex.MaxPause {
			return s, errors.New("config: " + SchemaBackfillPauseStartEnv + " must be a duration from 0 to " + fieldindex.MaxPause.String())
		}
		s.pauseStart = &d
	}
	v, _ := lookup(SchemaBackfillSlotDatabaseURLEnv)
	if v == "" {
		return s, errors.New("config: nava-worker needs " + SchemaBackfillSlotDatabaseURLEnv +
			" (a session-pooled entry, PgBouncer's nava_slots)")
	}
	slot, err := pgx.ParseConfig(v)
	if err != nil {
		return s, errors.New("config: " + SchemaBackfillSlotDatabaseURLEnv + " is not a valid PostgreSQL connection string")
	}
	if pool, err := pgx.ParseConfig(poolURL); err == nil &&
		pool.Host == slot.Host && pool.Port == slot.Port && pool.Database == slot.Database {
		return s, errors.New("config: " + SchemaBackfillSlotDatabaseURLEnv + " names the same entry as NAVA_DATABASE_URL;" +
			" it must be a session-pooled one (PgBouncer's nava_slots), not the transaction pool")
	}
	s.slotConn = slot
	return s, nil
}

// clientOptions is the worker's Temporal client: namespace nava over mTLS,
// with what workerguard.ConfigureClient sets (Propagator, tracing first, SDK
// metrics, no worker heartbeats), then conv, which keeps the texts of an agent
// out of its history and leaves every other workflow's payloads alone. The
// identity names this worker's release.
func clientOptions(log *slog.Logger, address string, tlsConfig *tls.Config, tt *telemetry.Temporal, conv *claimcheck.Converter) client.Options {
	o := client.Options{
		Identity:          workerguard.WorkerIdentity(),
		HostPort:          address,
		Namespace:         namespace,
		Logger:            tlog.NewStructuredLogger(log),
		ConnectionOptions: client.ConnectionOptions{TLS: tlsConfig},
	}
	workerguard.ConfigureClient(&o, tt)
	conv.ConfigureClient(&o)
	return o
}

// workerOptions puts the guard last, through workerguard.WorkerOptions. The
// worker polls workflow tasks only when workflows is set; otherwise it polls
// activity tasks only: a workflow poller with nothing registered would take
// workflow tasks on nava-tq and fail them. newWorker always sets it, since
// audit.seal is always registered.
//
// The SDK stops the worker on a fatal poll error (NamespaceNotFound,
// InvalidArgument, ...) and reports it only through OnFatalError, which sends
// it to fatal (the first error; fatal has room for one) for serve.
func workerOptions(g *workerguard.Guard, workflows bool, fatal chan<- error) worker.Options {
	return workerguard.WorkerOptions(worker.Options{DisableWorkflowWorker: !workflows, OnFatalError: report(fatal)}, g)
}

func report(fatal chan<- error) func(error) {
	return func(err error) {
		select {
		case fatal <- err:
		default:
		}
	}
}

// serve runs the admin listener until it fails, the worker reports a fatal
// error on fatal, or ctx is done; then it stops the worker (in-flight
// activities finish or are cancelled) and drains the listener, so /readyz
// answers while the worker stops. A fatal worker error is returned.
//
// On a fatal error serve does not call w.Stop: the SDK calls Stop itself right
// after OnFatalError, and two concurrent AggregatedWorker.Stop calls can both
// pass its stopC check and close stopC twice, which panics (TICK-171).
func serve(ctx context.Context, log *slog.Logger, admin *http.Server, w worker.Worker, fatal <-chan error, cfg config.Config) error {
	errc := make(chan error, 1)
	go func() { errc <- recovered(admin.ListenAndServe) }()

	var serveErr, fatalErr error
	served := false
	select {
	case err := <-fatal:
		fatalErr = fmt.Errorf("temporal worker stopped: %w", err)
		log.ErrorContext(ctx, "nava-worker fatal worker error", slog.Any("error", err))
	case serveErr = <-errc:
		served = true
		if !errors.Is(serveErr, http.ErrServerClosed) {
			log.ErrorContext(ctx, "nava-worker admin listener failed", slog.Any("error", serveErr))
		}
	case <-ctx.Done():
	}
	log.InfoContext(ctx, "nava-worker shutting down")
	if fatalErr == nil {
		w.Stop()
	}

	drainCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	shutErr := admin.Shutdown(drainCtx)
	if !served {
		serveErr = <-errc
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	return errors.Join(fatalErr, serveErr, shutErr)
}

// recovered runs fn and turns a panic into an error carrying the stack, so a
// panic in the serve loop leads to a graceful shutdown.
func recovered(fn func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v\n%s", v, debug.Stack())
		}
	}()
	return fn()
}

// registerWorkflowRef registers the activity that closes a run's
// workflow_ref, on every worker of nava-tq.
func registerWorkflowRef(w worker.Registry, acts *workerguard.Activities) {
	acts.Register(w)
}

// registerSealer registers the A1 and A2 activities on w, which polls nava-tq
// (ADR-004 R16, R18), behind the guard workerOptions installs, and audit.seal
// itself when workflows is set.
func registerSealer(w worker.Registry, acts *seal.Activities, workflows bool) {
	if workflows {
		seal.RegisterWorkflow(w)
	}
	acts.Register(w)
}

// registerDateSweep registers the date sweep's Book and Sweep activities on
// w, beside the sealer, and date.sweep itself when workflows is set
// (ADR-019 D11, annex 2): one chain per tenant on nava-tq.
func registerDateSweep(w worker.Registry, acts *datesweep.Activities, workflows bool) {
	if workflows {
		datesweep.RegisterWorkflow(w)
	}
	acts.Register(w)
}

// registerRunCheck registers the hourly check for dead workflow runs (ADR-024
// D7) on w: its activities, and run.check itself when workflows is set.
func registerRunCheck(w worker.Registry, acts *runcheck.Activities, workflows bool) {
	if workflows {
		runcheck.RegisterWorkflow(w)
	}
	acts.Register(w)
}

// registerFieldIndex registers the field-index coordinator and its
// children, FieldIndexBackfill (ADR-006 D10, TICK-745), FieldIndexRemove
// (D11, TICK-750), FieldIndexPromote and FieldIndexDemote (ADR-006-A3 A3-5,
// TICK-1220), when workflows is set, and their activities always, like
// registerSealer.
func registerFieldIndex(w worker.Registry, acts *backfill.Activities, workflows bool) {
	if workflows {
		backfill.RegisterWorkflow(w)
	}
	acts.Register(w)
}

// WorkflowsEnv switches the worker's workflow side: "on" (the default) or
// "off". Off, the worker registers no workflow and polls activity tasks
// only, as it did before audit.seal (TICK-453). Only the stack's
// nava-worker-activities service (deploy/compose/compose.test.yaml) sets it:
// the stack cases that run their own workflow worker on nava-tq swap the
// always-on nava-worker for it, so they still have the service's activities
// (nava.workflow_ref.Close, A1, A2) but are the only workflow poller (the
// nava-tq rule). compose.yaml never sets it (TestComposeWorkerWorkflowsOn).
const WorkflowsEnv = "NAVA_WORKER_WORKFLOWS"

// workflowsMode reads WorkflowsEnv; any value but on, off or unset is an
// error, so a typo never turns the sealer off.
func workflowsMode(lookup config.LookupFunc) (bool, error) {
	v, ok := lookup(WorkflowsEnv)
	switch {
	case !ok || v == "" || v == "on":
		return true, nil
	case v == "off":
		return false, nil
	default:
		return false, errors.New("config: " + WorkflowsEnv + " must be on or off")
	}
}
