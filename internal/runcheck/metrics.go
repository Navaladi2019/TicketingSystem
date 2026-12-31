package runcheck

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// The check's metrics. The Prometheus exporter adds the _total suffix. None
// carries a tenant: the tenant goes on the log line.
const (
	NeedAttentionMetric = "run_check.need_attention"
	ClosedMetric        = "run_check.closed"
	NoAnswerMetric      = "run_check.no_answer"
	FailuresMetric      = "run_check.failures"
	AgentFailedMetric   = "run_check.agent_failed"
)

// CheckedWithin is how long a tenant this worker checked stays in the gauge.
// Its next check, an hour later at most, may run on another worker, which then
// reports it.
const CheckedWithin = 2 * time.Hour

// Metrics are the check's metrics on one worker. A nil *Metrics records
// nothing.
type Metrics struct {
	closedC, noAnswerC, failures, agentFailedC metric.Int64Counter
	now                                        func() time.Time

	mu      sync.Mutex
	samples map[uuid.UUID]sample
}

// sample is how many of a tenant's runs needed attention, and when.
type sample struct {
	runs int
	at   time.Time
}

// NewMetrics registers the check's metrics on mp.
func NewMetrics(mp metric.MeterProvider) (*Metrics, error) { return newMetrics(mp, time.Now) }

func newMetrics(mp metric.MeterProvider, now func() time.Time) (*Metrics, error) {
	m := &Metrics{now: now, samples: map[uuid.UUID]sample{}}
	meter := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/runcheck")
	for _, c := range []struct {
		into       *metric.Int64Counter
		name, desc string
	}{
		{&m.closedC, ClosedMetric, "Workflow runs the hourly check closed, by the outcome it wrote (ADR-024 D7)."},
		{&m.noAnswerC, NoAnswerMetric, "Questions about a run that Temporal refused or did not answer (ADR-024 D7)."},
		{&m.failures, FailuresMetric, "Attempts of the hourly check that failed (ADR-024 D7)."},
		{&m.agentFailedC, AgentFailedMetric, "Runs of AI agents the hourly check closed that had ended without closing themselves (ADR-024-E1)."},
	} {
		var err error
		if *c.into, err = meter.Int64Counter(c.name, metric.WithDescription(c.desc)); err != nil {
			return nil, fmt.Errorf("runcheck: %s: %w", c.name, err)
		}
	}
	// A counter series exists only after its first Add: start every series at
	// 0, so an alert's increase() sees the first one.
	ctx := context.Background()
	for _, o := range []string{completed, failed, stopped, notRecorded} {
		m.closedC.Add(ctx, 0, metric.WithAttributes(attribute.String("outcome", o)))
	}
	m.noAnswerC.Add(ctx, 0)
	m.failures.Add(ctx, 0)
	m.agentFailedC.Add(ctx, 0)
	if _, err := meter.Int64ObservableGauge(NeedAttentionMetric,
		metric.WithDescription("Open workflow runs that Temporal keeps failing to continue, over the tenants this worker checked in the last 2 hours (ADR-024 D7)."),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			o.Observe(m.needAttention())
			return nil
		})); err != nil {
		return nil, fmt.Errorf("runcheck: %s: %w", NeedAttentionMetric, err)
	}
	return m, nil
}

func (m *Metrics) closed(ctx context.Context, outcome string) {
	if m != nil {
		m.closedC.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
	}
}

func (m *Metrics) agentFailed(ctx context.Context) {
	if m != nil {
		m.agentFailedC.Add(ctx, 1)
	}
}

func (m *Metrics) noAnswer(ctx context.Context) {
	if m != nil {
		m.noAnswerC.Add(ctx, 1)
	}
}

// checked records the end of a check of tenant. One that failed keeps the
// tenant's last count.
func (m *Metrics) checked(ctx context.Context, tenant uuid.UUID, runs int, err error) {
	if m == nil {
		return
	}
	if err != nil {
		m.failures.Add(ctx, 1)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samples[tenant] = sample{runs: runs, at: m.now()}
}

func (m *Metrics) needAttention() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sum int64
	for tenant, s := range m.samples {
		if m.now().Sub(s.at) > CheckedWithin {
			delete(m.samples, tenant)
			continue
		}
		sum += int64(s.runs)
	}
	return sum
}
