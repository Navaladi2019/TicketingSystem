package chainmon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

type fakeQuerier struct {
	rows pgx.Rows
	err  error
	sql  string
}

func (f *fakeQuerier) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	f.sql = sql
	return f.rows, f.err
}

// fakeRows serves tenants and times, or fails at the scan or at the end.
type fakeRows struct {
	dead    []Dead
	scanErr error
	endErr  error
	i       int
}

func (r *fakeRows) Close()                                       {}
func (r *fakeRows) TypeMap() *pgtype.Map                         { return pgtype.NewMap() }
func (r *fakeRows) Err() error                                   { return r.endErr }
func (r *fakeRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *fakeRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *fakeRows) Values() ([]any, error)                       { return nil, nil }
func (r *fakeRows) RawValues() [][]byte                          { return nil }
func (r *fakeRows) Conn() *pgx.Conn                              { return nil }
func (r *fakeRows) Next() bool                                   { r.i++; return r.i <= len(r.dead) }
func (r *fakeRows) Scan(dest ...any) error {
	if r.scanErr != nil {
		return r.scanErr
	}
	*dest[0].(*uuid.UUID) = r.dead[r.i-1].TenantID
	*dest[1].(*time.Time) = r.dead[r.i-1].NextAt
	return nil
}

func gaugeValue(t *testing.T, reader *sdkmetric.ManualReader) (int64, bool) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, md := range sm.Metrics {
			if g, ok := md.Data.(metricdata.Gauge[int64]); ok && md.Name == DeadChainsMetric && len(g.DataPoints) > 0 {
				return g.DataPoints[0].Value, true
			}
		}
	}
	return 0, false
}

func newMonitor(t *testing.T, q Querier, log *slog.Logger, interval time.Duration) (*Monitor, *sdkmetric.ManualReader) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	m, err := NewMonitor(q, sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), log, interval)
	if err != nil {
		t.Fatal(err)
	}
	return m, reader
}

// Two dead tenants: the gauge is 2 and each tenant is on a log line; the
// query is the shared predicate.
func TestOnceCountsAndLogsEachDeadChain(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	q := &fakeQuerier{rows: &fakeRows{dead: []Dead{{a, time.Unix(1, 0)}, {b, time.Unix(2, 0)}}}}
	var buf bytes.Buffer
	m, reader := newMonitor(t, q, slog.New(slog.NewTextHandler(&buf, nil)), 0)
	if m.interval != DefaultInterval {
		t.Errorf("interval = %s, want DefaultInterval", m.interval)
	}
	if err := m.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v, ok := gaugeValue(t, reader); !ok || v != 2 {
		t.Errorf("gauge = %d, %v; want 2", v, ok)
	}
	out := buf.String()
	if strings.Count(out, "date sweep chain dead") != 2 || !strings.Contains(out, a.String()) || !strings.Contains(out, b.String()) {
		t.Errorf("log %q does not name both tenants", out)
	}
	if !strings.Contains(q.sql, "next_at < now() - interval '10 minutes'") {
		t.Errorf("query %q does not use the dead-chain predicate", q.sql)
	}
}

// No dead chain is a 0, not a missing series.
func TestOnceNoDeadChainsIsZero(t *testing.T) {
	m, reader := newMonitor(t, &fakeQuerier{rows: &fakeRows{}}, slog.New(slog.DiscardHandler), 0)
	if err := m.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v, ok := gaugeValue(t, reader); !ok || v != 0 {
		t.Errorf("gauge = %d, %v; want 0", v, ok)
	}
}

// A failed read, at the query, the scan or the end of the rows, withdraws the
// gauge rather than leaving the last value.
func TestOnceWithdrawsTheGaugeOnError(t *testing.T) {
	for name, q := range map[string]*fakeQuerier{
		"query": {err: errors.New("connection refused")},
		"scan":  {rows: &fakeRows{dead: []Dead{{uuid.New(), time.Now()}}, scanErr: errors.New("bad row")}},
		"end":   {rows: &fakeRows{endErr: errors.New("cancelled")}},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			m, reader := newMonitor(t, q, slog.New(slog.NewTextHandler(&buf, nil)), 0)
			m.count, m.ok = 3, true
			if err := m.Once(context.Background()); err == nil {
				t.Fatal("Once: nil error, want the read's")
			}
			if _, ok := m.Value(); ok {
				t.Fatal("Value ok after a failed read, want withdrawn")
			}
			if v, ok := gaugeValue(t, reader); ok {
				t.Fatalf("%s exported %d after a failed read", DeadChainsMetric, v)
			}
			if !strings.Contains(buf.String(), "date sweep dead chain check failed") {
				t.Errorf("no error log line: %q", buf.String())
			}
		})
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	m, _ := newMonitor(t, &fakeQuerier{err: errors.New("down")}, slog.New(slog.DiscardHandler), time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := m.Run(ctx); err != nil {
		t.Fatalf("Run = %v, want nil on cancel", err)
	}
}

func TestNewMonitorRefusesAnUnnamableMeter(t *testing.T) {
	if _, err := NewMonitor(&fakeQuerier{}, badMeterProvider{}, slog.New(slog.DiscardHandler), 0); err == nil {
		t.Fatal("NewMonitor with a failing meter: nil error")
	}
}

// badMeterProvider's meters refuse every gauge.
type badMeterProvider struct{ metric.MeterProvider }

func (badMeterProvider) Meter(string, ...metric.MeterOption) metric.Meter {
	return badMeter{Meter: sdkmetric.NewMeterProvider().Meter("x")}
}

type badMeter struct{ metric.Meter }

func (badMeter) Int64ObservableGauge(string, ...metric.Int64ObservableGaugeOption) (metric.Int64ObservableGauge, error) {
	return nil, errors.New("refused")
}
