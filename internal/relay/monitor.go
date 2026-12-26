package relay

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/metric"
)

// The outage gauges (ADR-027 D6), named exactly as /metrics exports them: the
// alert rules read these names. None has a label. LastPollMetric is the
// Dispatcher's, the two row gauges are the Monitor's.
const (
	LastPollMetric       = "outbox_relay_last_poll_timestamp_seconds"
	OldestDueMetric      = "outbox_relay_oldest_due_seconds"
	OldestRetryingMetric = "outbox_relay_oldest_retrying_seconds"
)

// rowLogEvery is the shortest time between two log lines that name the oldest
// row of one gauge.
const rowLogEvery = 10 * time.Minute

// oldestDueSQL is the unsent row with the lowest available_at and how long
// ago that was; negative when it is still to come. It takes one step of
// outbox_pending_available per tenant, as claimSQL's tenants does.
const oldestDueSQL = `WITH RECURSIVE t AS (
    (SELECT tenant_id FROM outbox WHERE dispatched_at IS NULL AND dead_at IS NULL
     ORDER BY tenant_id LIMIT 1)
    UNION ALL
    SELECT (SELECT o.tenant_id FROM outbox o
            WHERE o.tenant_id > t.tenant_id AND o.dispatched_at IS NULL AND o.dead_at IS NULL
            ORDER BY o.tenant_id LIMIT 1)
    FROM t WHERE t.tenant_id IS NOT NULL
)
SELECT t.tenant_id, a.id, extract(epoch FROM now() - a.available_at)::float8
FROM t CROSS JOIN LATERAL (
    SELECT o.id, o.available_at FROM outbox o
    WHERE o.tenant_id = t.tenant_id AND o.dispatched_at IS NULL AND o.dead_at IS NULL
    ORDER BY o.available_at LIMIT 1
) a
WHERE t.tenant_id IS NOT NULL
ORDER BY a.available_at LIMIT 1`

// oldestRetryingSQL is the oldest unsent row that failed at least once, and
// its age. attempts >= 2 must stay a literal: with a parameter the planner
// can't prove that outbox_retrying_created covers the query.
const oldestRetryingSQL = `SELECT tenant_id, id, extract(epoch FROM now() - created_at)::float8
FROM outbox
WHERE dispatched_at IS NULL AND dead_at IS NULL AND attempts >= 2
ORDER BY created_at LIMIT 1`

// MonitorOptions tune a Monitor. Zero fields take the defaults; only tests
// set them.
type MonitorOptions struct {
	// Interval is the time between two reads. Default 60 s.
	Interval time.Duration
	// QueryTimeout ends each of a read's two queries. Default 5 s.
	QueryTimeout time.Duration
}

// Monitor reads how late the oldest due row is and how old the oldest
// failing row is, across tenants, and exports both. It has its own goroutine,
// so it goes on when the poll loop hangs. The gauges name no tenant; a log
// line does.
type Monitor struct {
	db     Querier
	log    *slog.Logger
	opts   MonitorOptions
	gauges []*rowGauge

	mu sync.Mutex
	ok bool // the last read worked; guards the export with each gauge's seconds
}

// rowGauge is one of the Monitor's gauges.
type rowGauge struct {
	name, sql string
	seconds   float64   // guarded by Monitor.mu
	logged    time.Time // when its row was last logged; Run's goroutine only
}

// NewMonitor registers the two row gauges on mp. Neither is exported before
// Run's first good read. db must be connected as nava_relay.
func NewMonitor(db Querier, mp metric.MeterProvider, log *slog.Logger, opts MonitorOptions) (*Monitor, error) {
	if opts.Interval <= 0 {
		opts.Interval = time.Minute
	}
	if opts.QueryTimeout <= 0 {
		opts.QueryTimeout = 5 * time.Second
	}
	m := &Monitor{db: db, log: log, opts: opts, gauges: []*rowGauge{
		{name: OldestDueMetric, sql: oldestDueSQL},
		{name: OldestRetryingMetric, sql: oldestRetryingSQL},
	}}
	descriptions := map[string]string{
		OldestDueMetric:      "How late the oldest due, unsent outbox row is; 0 with none. Read every 60 s, not exported after a failed read. Never labelled by tenant.",
		OldestRetryingMetric: "Age of the oldest unsent outbox row with 2 or more attempts; 0 with none. Read every 60 s, not exported after a failed read. Never labelled by tenant.",
	}
	meter := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/relay")
	for _, g := range m.gauges {
		_, err := meter.Float64ObservableGauge(g.name, metric.WithDescription(descriptions[g.name]),
			metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
				m.mu.Lock()
				defer m.mu.Unlock()
				if m.ok {
					o.Observe(g.seconds)
				}
				return nil
			}))
		if err != nil {
			return nil, fmt.Errorf("relay: %s: %w", g.name, err)
		}
	}
	return m, nil
}

// Run reads at once and then every Interval, until ctx is done.
func (m *Monitor) Run(ctx context.Context) {
	t := time.NewTicker(m.opts.Interval)
	defer t.Stop()
	for {
		m.read(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// read updates both gauges, or withdraws both when either query fails: a
// stale value would hide an outage, and a missing one is alerted on.
func (m *Monitor) read(ctx context.Context) {
	rows := make([]oldestRow, len(m.gauges))
	for i, g := range m.gauges {
		var err error
		if rows[i], err = m.readOne(ctx, g.sql); err != nil {
			m.mu.Lock()
			m.ok = false
			m.mu.Unlock()
			if ctx.Err() == nil {
				m.log.WarnContext(ctx, "outbox relay backlog read failed; its gauges are withdrawn",
					slog.String("gauge", g.name), slog.Any("error", err))
			}
			return
		}
	}
	m.mu.Lock()
	for i, g := range m.gauges {
		g.seconds = rows[i].seconds
	}
	m.ok = true
	m.mu.Unlock()

	for i, g := range m.gauges {
		if rows[i].seconds <= 0 || time.Since(g.logged) < rowLogEvery {
			continue
		}
		g.logged = time.Now()
		m.log.InfoContext(ctx, "outbox relay backlog: oldest row",
			slog.String("tenant_id", rows[i].tenant.String()), slog.String("outbox_id", rows[i].id.String()),
			slog.String("gauge", g.name), slog.Float64("seconds", rows[i].seconds))
	}
}

func (m *Monitor) readOne(ctx context.Context, sql string) (oldestRow, error) {
	ctx, cancel := context.WithTimeout(ctx, m.opts.QueryTimeout)
	defer cancel()
	return readOldest(ctx, m.db, sql)
}

// oldestRow is the row a gauge measures; the zero value when there is none.
type oldestRow struct {
	tenant, id uuid.UUID
	seconds    float64
}

// readOldest runs oldestDueSQL or oldestRetryingSQL. A row whose time is
// still to come is no row.
func readOldest(ctx context.Context, db Querier, sql string) (oldestRow, error) {
	var r oldestRow
	switch err := db.QueryRow(ctx, sql).Scan(&r.tenant, &r.id, &r.seconds); {
	case errors.Is(err, pgx.ErrNoRows):
		return oldestRow{}, nil
	case err != nil:
		return oldestRow{}, fmt.Errorf("relay: read the oldest row: %w", err)
	case r.seconds <= 0:
		return oldestRow{}, nil
	}
	return r, nil
}
