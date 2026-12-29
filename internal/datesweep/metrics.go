package datesweep

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The sweep's metrics (ADR-019 annex 2, Alerts). The Prometheus exporter adds
// the unit and _total suffixes: date_sweep_oldest_completed_seconds,
// date_sweep_fired_total{outcome} and date_sweep_record_failures_total. None
// carries a tenant: the tenant goes on the log line.
const (
	OldestCompletedMetric = "date_sweep.oldest_completed"
	FiredMetric           = "date_sweep.fired"
	RecordFailuresMetric  = "date_sweep.record_failures"
)

// SweptWithin is how long a tenant this worker swept stays in the gauge: a
// live chain sweeps it every hour at most, so only a tenant whose runs moved
// to another worker, or stopped, drops out (the chain-dead alert covers that).
const SweptWithin = 2 * time.Hour

// Metrics are the sweep's metrics on one worker. A nil *Metrics records
// nothing.
type Metrics struct {
	firedC   metric.Int64Counter
	failures metric.Int64Counter
	now      func() time.Time

	mu      sync.Mutex
	samples map[uuid.UUID]completedSample
}

// completedSample is one tenant's oldest last_completed_at, as its last run
// measured it, and when. failed means that read failed.
type completedSample struct {
	oldest, measured time.Time
	found, failed    bool
}

// NewMetrics registers the sweep's metrics on mp.
func NewMetrics(mp metric.MeterProvider) (*Metrics, error) { return newMetrics(mp, time.Now) }

func newMetrics(mp metric.MeterProvider, now func() time.Time) (*Metrics, error) {
	m := &Metrics{now: now, samples: map[uuid.UUID]completedSample{}}
	meter := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/datesweep")
	var err error
	m.firedC, err = meter.Int64Counter(FiredMetric,
		metric.WithDescription("Date-trigger records the sweep fired, by outcome: started, skipped (when false) or refused (a loop) (ADR-019 D11)."))
	if err != nil {
		return nil, fmt.Errorf("datesweep: %s: %w", FiredMetric, err)
	}
	m.failures, err = meter.Int64Counter(RecordFailuresMetric,
		metric.WithDescription("Date-trigger records the sweep could not settle; each holds its definition's swept_through (ADR-019 D11)."))
	if err != nil {
		return nil, fmt.Errorf("datesweep: %s: %w", RecordFailuresMetric, err)
	}
	// A counter series exists only after its first Add: start every series at
	// 0, so the alert's rate() has one to read on a healthy worker.
	for _, o := range []Outcome{Started, Skipped, Refused} {
		m.firedC.Add(context.Background(), 0, metric.WithAttributes(attribute.String("outcome", string(o))))
	}
	m.failures.Add(context.Background(), 0)
	_, err = meter.Float64ObservableGauge(OldestCompletedMetric,
		metric.WithUnit("s"),
		metric.WithDescription("Age of the oldest last completed sweep of any date trigger, over the tenants this worker swept in the last 2 hours (ADR-019 D11)."),
		metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
			if v, ok := m.oldestSeconds(); ok {
				o.Observe(v)
			}
			return nil
		}))
	if err != nil {
		return nil, fmt.Errorf("datesweep: %s: %w", OldestCompletedMetric, err)
	}
	return m, nil
}

// fired counts one fired record.
func (m *Metrics) fired(ctx context.Context, o Outcome) {
	if m == nil {
		return
	}
	m.firedC.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", string(o))))
}

// recordFailed counts one record that failed.
func (m *Metrics) recordFailed(ctx context.Context) {
	if m == nil {
		return
	}
	m.failures.Add(ctx, 1)
}

// observeCompleted records tenant's oldest last_completed_at at the end of a
// run: found false means it has no date trigger, err that the read failed.
func (m *Metrics) observeCompleted(tenant uuid.UUID, oldest time.Time, found bool, err error) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samples[tenant] = completedSample{oldest: oldest, measured: m.now(), found: found && err == nil, failed: err != nil}
}

// oldestSeconds is the gauge: the largest age, now, of any recent tenant's
// oldest last_completed_at; 0 with none. ok is false while a recent
// tenant's last read failed: the gauge is withdrawn, and the "check down"
// alert fires if that lasts.
func (m *Metrics) oldestSeconds() (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	var worst time.Duration
	for tenant, s := range m.samples {
		if now.Sub(s.measured) > SweptWithin {
			delete(m.samples, tenant)
			continue
		}
		if s.failed {
			return 0, false
		}
		if s.found {
			worst = max(worst, now.Sub(s.oldest))
		}
	}
	return worst.Seconds(), true
}

// oldestCompletedSQL is a tenant-prefixed scan of the state's primary key. A
// definition that is switched off is not swept (ADR-024 D5), so its state ages
// and is left out.
const oldestCompletedSQL = `SELECT min(s.last_completed_at) FROM date_sweep_state s
JOIN workflow_definitions d ON d.tenant_id = s.tenant_id AND d.id = s.definition_id
WHERE s.tenant_id = $1 AND d.enabled`

// OldestCompleted returns the guard's tenant's oldest last_completed_at; ok
// is false when it has no date trigger that is on.
func OldestCompleted(ctx context.Context, pool *pgxpool.Pool) (oldest time.Time, ok bool, err error) {
	tenant, found := workerguard.TenantFromContext(ctx)
	if !found {
		return time.Time{}, false, tenancy.ErrNoTenant
	}
	var t *time.Time
	err = workerguard.InTenantTx(ctx, pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, oldestCompletedSQL, tenant).Scan(&t)
	})
	if err != nil {
		return time.Time{}, false, fmt.Errorf("datesweep: read oldest completed sweep: %w", err)
	}
	if t == nil {
		return time.Time{}, false, nil
	}
	return *t, true, nil
}
