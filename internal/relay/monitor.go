package relay

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric"
)

// The gauges, exactly as /metrics exports them.
const (
	LastPollMetric       = "outbox_relay_last_poll_timestamp_seconds"
	OldestDueMetric      = "outbox_relay_oldest_due_seconds"
	OldestRetryingMetric = "outbox_relay_oldest_retrying_seconds"
)

const oldestRetryingSQL = `SELECT 1`

// MonitorOptions tune a Monitor.
type MonitorOptions struct {
	Interval     time.Duration
	QueryTimeout time.Duration
}

// Monitor is a stub.
type Monitor struct{}

// NewMonitor is a stub.
func NewMonitor(Querier, metric.MeterProvider, *slog.Logger, MonitorOptions) (*Monitor, error) {
	return &Monitor{}, nil
}

// Run is a stub.
func (m *Monitor) Run(ctx context.Context) { <-ctx.Done() }

const oldestDueSQL = `SELECT 1`

type oldestRow struct {
	tenant, id uuid.UUID
	seconds    float64
}

func readOldest(context.Context, Querier, string) (oldestRow, error) { return oldestRow{}, nil }
