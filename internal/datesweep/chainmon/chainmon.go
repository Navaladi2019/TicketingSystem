// Package chainmon is the "chain dead" gauge of the date sweep (ADR-019 D11,
// annex section 2, Alerts), built like internal/audit/lineage's Monitor and
// run by nava-purge as nava_purge. It counts the date_sweep_head rows that
// match datesweep.DeadPredicate, the test the restart route evaluates too, so
// DateSweepChainDead fires exactly when a restart is allowed. It imports the
// leaf package deadchain, not datesweep, so nava-purge does not link the
// sweep.
package chainmon

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep/deadchain"
)

// DeadChainsMetric is the gauge; the Prometheus exporter names it
// date_sweep_dead_chains. It carries no tenant label: the tenants are on the
// "date sweep chain dead" log line.
const DeadChainsMetric = "date_sweep.dead_chains"

// DefaultInterval is how often a Monitor reads the heads. A dead chain stays
// dead until the restart route, so a minute adds little to the 10 minutes of
// the predicate.
const DefaultInterval = time.Minute

// DeadChainsSQL lists every dead head, in tenant order. As nava_purge the
// policy already limits the rows to the predicate; the WHERE keeps the query
// correct on its own.
const DeadChainsSQL = "SELECT tenant_id, next_at FROM date_sweep_head WHERE " + deadchain.Predicate + " ORDER BY tenant_id"

// Dead is one dead chain: its tenant and when its next run was due.
type Dead struct {
	TenantID uuid.UUID
	NextAt   time.Time
}

// Querier is the part of a pool DeadChains needs. *pgxpool.Pool and
// *pgx.Conn satisfy it.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// DeadChains returns every dead chain, across tenants. Connect as nava_purge,
// the only role whose policy lets it read other tenants' heads.
func DeadChains(ctx context.Context, db Querier) ([]Dead, error) {
	rows, err := db.Query(ctx, DeadChainsSQL)
	if err != nil {
		return nil, fmt.Errorf("chainmon: read dead chains: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Dead, error) {
		var d Dead
		err := r.Scan(&d.TenantID, &d.NextAt)
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("chainmon: read dead chains: %w", err)
	}
	return out, nil
}

// Monitor counts dead chains on a ticker and exports the count as
// DeadChainsMetric. A failed read is logged and withdraws the value, so the
// gauge never reports a stale 0 (DateSweepCheckDown fires if that lasts).
type Monitor struct {
	db       Querier
	log      *slog.Logger
	interval time.Duration

	mu    sync.Mutex
	count int64
	ok    bool
}

// NewMonitor registers the gauge on mp. interval <= 0 means DefaultInterval.
func NewMonitor(db Querier, mp metric.MeterProvider, log *slog.Logger, interval time.Duration) (*Monitor, error) {
	if interval <= 0 {
		interval = DefaultInterval
	}
	m := &Monitor{db: db, log: log, interval: interval}
	meter := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/datesweep/chainmon")
	_, err := meter.Int64ObservableGauge(DeadChainsMetric,
		metric.WithDescription("Date sweep chains whose next run is more than 10 min overdue, the date-sweep:restart predicate (ADR-019 D11)."),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			if n, ok := m.Value(); ok {
				o.Observe(n)
			}
			return nil
		}))
	if err != nil {
		return nil, fmt.Errorf("chainmon: %s: %w", DeadChainsMetric, err)
	}
	return m, nil
}

// Value is the last count; ok is false before the first successful read and
// after a failed one.
func (m *Monitor) Value() (n int64, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.count, m.ok
}

// Once reads the dead chains, logs each tenant, and updates the gauge.
func (m *Monitor) Once(ctx context.Context) error {
	dead, err := DeadChains(ctx, m.db)
	m.mu.Lock()
	m.count, m.ok = int64(len(dead)), err == nil
	m.mu.Unlock()
	if err != nil {
		m.log.ErrorContext(ctx, "date sweep dead chain check failed", slog.Any("error", err))
		return err
	}
	for _, d := range dead {
		m.log.WarnContext(ctx, "date sweep chain dead",
			slog.String("tenant_id", d.TenantID.String()),
			slog.Time("next_at", d.NextAt))
	}
	return nil
}

// Run checks once at once, then every interval, until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context) error {
	t := time.NewTicker(m.interval)
	defer t.Stop()
	for {
		_ = m.Once(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}
