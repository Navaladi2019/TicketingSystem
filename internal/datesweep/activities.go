package datesweep

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The registered activity names. The date.sweep workflow schedules them.
const (
	BookActivity  = outbox.DateSweepKind + ".Book"
	SweepActivity = outbox.DateSweepKind + ".Sweep"
)

// ApplicationError types. Both are non-retryable: a retry would read the
// same workflow id or the same missing head, and Book retries without a
// limit. The guard withholds their messages as nava.Opaque, keeping the
// non-retryable flag.
const (
	ErrTypeNoRun        = "nava.date.sweep.NoRun"
	ErrTypeHeadNotFound = "nava.date.sweep.HeadNotFound"
)

// Activities are Book and Sweep on a nava_worker pool. Register them with
// Register. Records is required (Sweeper.Records); Metrics, Log and Now may
// be nil; Interval 0 is DefaultInterval.
type Activities struct {
	Pool     *pgxpool.Pool
	Records  Records
	Interval time.Duration
	Metrics  *Metrics
	Log      *slog.Logger
	Now      func() time.Time

	limit int
}

// Register adds the activities to r under their fixed names.
func (a *Activities) Register(r worker.ActivityRegistry) {
	r.RegisterActivityWithOptions(a.Book, activity.RegisterOptions{Name: BookActivity})
	r.RegisterActivityWithOptions(a.Sweep, activity.RegisterOptions{Name: SweepActivity})
}

// Book is the first activity. Run o is read from the workflow id,
// t:<tenant>:date.sweep:<o>, which the relay built from the start row;
// nothing comes from an argument. It returns nothing.
func (a *Activities) Book(ctx context.Context) error {
	o, err := RunOf(activity.GetInfo(ctx).WorkflowExecution.ID)
	if err != nil {
		return temporal.NewNonRetryableApplicationError("date sweep: "+err.Error(), ErrTypeNoRun, nil)
	}
	interval := a.Interval
	if interval <= 0 {
		interval = DefaultInterval
	}
	err = Book(ctx, a.Pool, o, Every(interval))
	if err == nil {
		return nil
	}
	a.logger().WarnContext(ctx, "date sweep: booking the next run failed", a.attrs(ctx, slog.String("reason", errClass(err)))...)
	if errors.Is(err, ErrHeadNotFound) {
		return temporal.NewNonRetryableApplicationError("date sweep: head not found", ErrTypeHeadNotFound, nil)
	}
	return err
}

// Sweep is the second activity: one Sweeper run, heartbeating with no
// details. It returns nothing, not even counts: workerguard records only
// references, and nothing about records may reach a history. At the end it
// measures the tenant's oldest completed sweep for the gauge.
func (a *Activities) Sweep(ctx context.Context) error {
	s := &Sweeper{Pool: a.Pool, Records: a.Records, Now: a.Now, Log: a.Log, Metrics: a.Metrics, limit: a.limit,
		Heartbeat: func() { activity.RecordHeartbeat(ctx) }}
	res, err := s.Sweep(ctx)
	a.measure(ctx)
	if err != nil {
		a.logger().WarnContext(ctx, "date sweep failed", a.attrs(ctx, slog.String("reason", errClass(err)))...)
		return err
	}
	a.logger().InfoContext(ctx, "date sweep done", a.attrs(ctx, slog.Int("started", res.Started),
		slog.Int("skipped", res.Skipped), slog.Int("refused", res.Refused), slog.Int("failed", res.Failed))...)
	return nil
}

// measure records the tenant's oldest last_completed_at on the gauge.
func (a *Activities) measure(ctx context.Context) {
	if a.Metrics == nil {
		return
	}
	tenant, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return
	}
	oldest, found, err := OldestCompleted(ctx, a.Pool)
	if err != nil {
		a.logger().WarnContext(ctx, "date sweep lag not measured", a.attrs(ctx, slog.String("reason", errClass(err)))...)
	}
	a.Metrics.observeCompleted(tenant, oldest, found, err)
}

func (a *Activities) logger() *slog.Logger {
	if a.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return a.Log
}

// attrs are a log line's attributes: the tenant and the workflow id, never
// a record's values.
func (a *Activities) attrs(ctx context.Context, extra ...any) []any {
	out := make([]any, 0, 2+len(extra))
	if tenant, ok := workerguard.TenantFromContext(ctx); ok {
		out = append(out, slog.String("tenant_id", tenant.String()))
	}
	if activity.IsActivity(ctx) {
		out = append(out, slog.String("workflow_id", activity.GetInfo(ctx).WorkflowExecution.ID))
	}
	return append(out, extra...)
}

// errClass is the log form of an activity error: the SQLSTATE of a database
// error, or the error's own text for this package's sentinel errors, never a
// message that could quote a value.
func errClass(err error) string {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		return "SQLSTATE " + pg.Code
	}
	for _, e := range []error{ErrHeadNotFound, ErrNoRecords, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "error"
}

// errNotRun is RunOf's error for any id that is not a sweep run's.
var errNotRun = errors.New("workflow id is not t:<tenant>:" + outbox.DateSweepKind + ":<outbox id>")

// RunOf returns o from a sweep workflow id t:<tenant>:date.sweep:<o>. o must
// be a canonical UUID.
func RunOf(workflowID string) (uuid.UUID, error) {
	tenant, err := workerguard.TenantOf(workflowID)
	if err != nil {
		return uuid.Nil, errNotRun
	}
	s, ok := strings.CutPrefix(workflowID, "t:"+tenant.String()+":"+outbox.DateSweepKind+":")
	if !ok {
		return uuid.Nil, errNotRun
	}
	o, err := uuid.Parse(s)
	if err != nil || o == uuid.Nil || o.String() != s {
		return uuid.Nil, errNotRun
	}
	return o, nil
}

// IntervalEnv sets the time between two runs of a chain.
const IntervalEnv = "NAVA_DATE_SWEEP_INTERVAL"

// errInterval is IntervalFromEnv's error. It does not quote the value.
var errInterval = errors.New("config: " + IntervalEnv + " must be a duration from 1m to 1h, such as 1h")

// IntervalFromEnv reads IntervalEnv through lookup: unset or empty is
// DefaultInterval; anything else must be a duration from MinInterval to
// MaxInterval, or the worker stops at start.
func IntervalFromEnv(lookup config.LookupFunc) (time.Duration, error) {
	v, ok := lookup(IntervalEnv)
	if !ok || v == "" {
		return DefaultInterval, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < MinInterval || d > MaxInterval {
		return 0, errInterval
	}
	return d, nil
}
