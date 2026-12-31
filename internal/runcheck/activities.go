package runcheck

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The registered activity names. The run.check workflow schedules them.
const (
	BookActivity  = outbox.RunCheckKind + ".Book"
	CheckActivity = outbox.RunCheckKind + ".Check"
)

// Activities are Book and Check on a nava_worker pool. Register them with
// Register. Metrics and Log may be nil; Interval 0 is DefaultInterval.
type Activities struct {
	Pool     *pgxpool.Pool
	Runs     Runs
	Interval time.Duration
	Metrics  *Metrics
	Log      *slog.Logger
}

// Register adds the activities to r under their fixed names.
func (a *Activities) Register(r worker.ActivityRegistry) {
	r.RegisterActivityWithOptions(a.Book, activity.RegisterOptions{Name: BookActivity})
	r.RegisterActivityWithOptions(a.Check, activity.RegisterOptions{Name: CheckActivity})
}

func (a *Activities) interval() time.Duration {
	if a.Interval <= 0 {
		return DefaultInterval
	}
	return a.Interval
}

// Book is the first activity: it books the tenant's next check.
func (a *Activities) Book(ctx context.Context) error {
	err := book(ctx, a.Pool, a.interval())
	if err != nil {
		a.logger(ctx).WarnContext(ctx, "run check: booking the next check failed", slog.String("reason", errClass(err)))
	}
	return err
}

// Check is the second activity: one Checker run. It returns nothing, not even
// counts: nothing about runs reaches a history.
func (a *Activities) Check(ctx context.Context) error {
	log := a.logger(ctx)
	c := &Checker{Pool: a.Pool, Runs: a.Runs, Interval: a.interval(), Metrics: a.Metrics, Log: log,
		Heartbeat: func() { activity.RecordHeartbeat(ctx) }}
	res, err := c.Check(ctx)
	if tenant, ok := workerguard.TenantFromContext(ctx); ok {
		a.Metrics.checked(ctx, tenant, res.NeedAttention, err)
	}
	if err != nil {
		log.WarnContext(ctx, "run check failed", slog.String("reason", errClass(err)))
		return err
	}
	log.InfoContext(ctx, "run check done", slog.Int("asked", res.Asked), slog.Int("closed", res.Closed),
		slog.Int("flagged", res.Flagged), slog.Int("cleared", res.Cleared), slog.Int("no_answer", res.NoAnswer),
		slog.Int("need_attention", res.NeedAttention))
	return nil
}

func (a *Activities) logger(ctx context.Context) *slog.Logger {
	if a.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return a.Log.With(slog.String("workflow_id", activity.GetInfo(ctx).WorkflowExecution.ID))
}

// errClass is the log form of an activity error: the SQLSTATE of a database
// error or a fixed word, never a message that could quote a value.
func errClass(err error) string {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		return "SQLSTATE " + pg.Code
	}
	for _, e := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "error"
}

// IntervalEnv sets the time between two checks of a tenant.
const IntervalEnv = "NAVA_RUN_CHECK_INTERVAL"

// errInterval is IntervalFromEnv's error. It does not quote the value.
var errInterval = errors.New("config: " + IntervalEnv + " must be a duration in whole seconds from 1m to 1h, such as 1h")

// IntervalFromEnv reads IntervalEnv through lookup: unset or empty is
// DefaultInterval; anything else must be a duration in whole seconds from
// MinInterval to MaxInterval, or the worker stops at start.
func IntervalFromEnv(lookup config.LookupFunc) (time.Duration, error) {
	v, ok := lookup(IntervalEnv)
	if !ok || v == "" {
		return DefaultInterval, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < MinInterval || d > MaxInterval || d%time.Second != 0 {
		return 0, errInterval
	}
	return d, nil
}
