package relay

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.temporal.io/sdk/client"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// exposed is every outbox_relay_* gauge and counter series of tel's registry,
// the one /metrics serves, keyed name{label=value,...}. It fails on any label
// but op and outcome (and the exporter's otel_scope_*): no series names a
// tenant.
func exposed(t *testing.T, tel *telemetry.Telemetry) map[string]float64 {
	t.Helper()
	families, err := tel.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, f := range families {
		if !strings.HasPrefix(f.GetName(), "outbox_relay_") {
			continue
		}
		for _, m := range f.GetMetric() {
			var labels []string
			for _, l := range m.GetLabel() {
				switch {
				case strings.HasPrefix(l.GetName(), "otel_scope_"):
				case l.GetName() == "op", l.GetName() == "outcome":
					labels = append(labels, l.GetName()+"="+l.GetValue())
				default:
					t.Errorf("%s has the label %s", f.GetName(), l.GetName())
				}
			}
			key := f.GetName()
			if len(labels) > 0 {
				key += "{" + strings.Join(labels, ",") + "}"
			}
			switch {
			case m.GetGauge() != nil:
				out[key] = m.GetGauge().GetValue()
			case m.GetCounter() != nil:
				out[key] = m.GetCounter().GetValue()
			}
		}
	}
	return out
}

func deadSeries(op string) string {
	return "outbox_relay_dispatches_total{op=" + op + ",outcome=dead}"
}

// logLines are the JSON log lines of logs whose msg is msg.
func logLines(t *testing.T, logs, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(logs) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if m["msg"] == msg {
			out = append(out, m)
		}
	}
	return out
}

func jsonLog(b *syncBuffer) *slog.Logger { return slog.New(slog.NewJSONHandler(b, nil)) }

// Right after start /metrics shows the nine outcome series the alerts read,
// at 0, and the start time as the last poll time.
func TestSeriesRightAfterStart(t *testing.T) {
	tel := newTelemetry(t)
	before := time.Now()
	r, err := New(&fakeDB{}, tel.MeterProvider, slog.New(slog.DiscardHandler), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewDispatcher(r, nopTemporal{}, tel.TracerProvider, tel.MeterProvider, slog.New(slog.DiscardHandler), DispatcherOptions{}); err != nil {
		t.Fatal(err)
	}
	got := exposed(t, tel)
	started, ok := got[LastPollMetric]
	if !ok || started < float64(before.Unix()) || started > float64(time.Now().Unix()+1) {
		t.Errorf("%s = %v, %t; want the start time", LastPollMetric, started, ok)
	}
	delete(got, LastPollMetric)
	want := map[string]float64{}
	for _, op := range []string{"start", "signal", "signal_with_start"} {
		for _, outcome := range []string{"dead", "dispatched", "already_started"} {
			want["outbox_relay_dispatches_total{op="+op+",outcome="+outcome+"}"] = 0
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("series %v, want %v", got, want)
	}
}

// hangingDB blocks every claim until its context ends.
type hangingDB struct{ claims atomic.Int32 }

func (h *hangingDB) Query(ctx context.Context, _ string, _ ...any) (pgx.Rows, error) {
	h.claims.Add(1)
	<-ctx.Done()
	return nil, ctx.Err()
}

func (h *hangingDB) QueryRow(context.Context, string, ...any) pgx.Row {
	return errRow{errors.New("hangingDB: no row")}
}

// A claim that hangs ends after 10 s as a poll error; the poll time moves on
// although the poll failed, and the next poll waits the interval.
func TestClaimEndsAfterTenSeconds(t *testing.T) {
	tel := newTelemetry(t)
	synctest.Test(t, func(t *testing.T) {
		db := &hangingDB{}
		var logs syncBuffer
		r, err := New(db, tel.MeterProvider, jsonLog(&logs), Options{})
		if err != nil {
			t.Fatal(err)
		}
		d, err := NewDispatcher(r, nopTemporal{}, tracenoop.NewTracerProvider(), tel.MeterProvider, jsonLog(&logs), DispatcherOptions{})
		if err != nil {
			t.Fatal(err)
		}
		start := float64(time.Now().Unix())
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); d.Run(ctx, 2*time.Second) }()

		advance(9 * time.Second)
		if got := exposed(t, tel)[LastPollMetric]; got != start {
			t.Errorf("before the first poll returned: %v, want the start time %v", got, start)
		}
		advance(2 * time.Second) // 11 s: the claim ended at 10 s
		if got := exposed(t, tel)[LastPollMetric]; got != start+10 {
			t.Errorf("after the claim limit: %v, want %v", got, start+10)
		}
		if n := len(logLines(t, logs.String(), "outbox relay poll failed")); n != 1 || db.claims.Load() != 1 {
			t.Errorf("%d poll errors logged, %d claims; want 1, 1", n, db.claims.Load())
		}
		advance(2 * time.Second) // 13 s: the interval is over
		if db.claims.Load() != 2 {
			t.Errorf("%d claims after the interval, want 2", db.claims.Load())
		}
		cancel()
		<-done
	})
}

// claimRows is a claim result with one row, killed unless live, then err.
type claimRows struct {
	live bool
	pgx.Rows
	kind, target string
	id           uuid.UUID
	read         bool
	err          error
}

func (k *claimRows) Next() bool { next := !k.read; k.read = true; return next }
func (k *claimRows) Err() error { return k.err }
func (k *claimRows) Close()     {}

func (k *claimRows) Scan(dest ...any) error {
	version, depth, seq, attempts, expired, now := int16(1), int16(0), int64(1), int32(3), !k.live, time.Now()
	*dest[0].(*uuid.UUID) = uuid.MustParse(tenantAID)
	*dest[1].(*int64) = 1
	*dest[2].(**uuid.UUID) = &k.id
	*dest[3].(**string) = &k.kind
	*dest[4].(**int16) = &version
	*dest[5].(**string) = &k.target
	*dest[6].(**int64) = &seq
	*dest[8].(**int16) = &depth
	*dest[9].(*json.RawMessage) = json.RawMessage(`{"record_id":"` + recordXID + `"}`)
	*dest[11].(**time.Time) = &now
	*dest[12].(**int32) = &attempts
	*dest[13].(**time.Time) = &now
	*dest[14].(**bool) = &expired
	return nil
}

type rowsDB struct {
	errDB
	rows pgx.Rows
}

func (r *rowsDB) Query(context.Context, string, ...any) (pgx.Rows, error) { return r.rows, nil }

// A row Claim kills for its age counts as dead under the op dispatch would
// give it, but only once the claim's whole result was read.
func TestKilledRowsCountAsDead(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	start := "ticket.approval:" + id.String()
	for name, tc := range map[string]struct {
		kind, target string
		err          error
		op           string
		want         float64
	}{
		"start":             {"ticket.approval", start, nil, "start", 1},
		"signal":            {"approve", start, nil, "signal", 1},
		"signal_with_start": {outbox.FieldIndexRemoveKind, outbox.FieldIndexRemoveKind + ":" + id.String(), nil, "signal_with_start", 1},
		"result not read":   {"ticket.approval", start, errors.New("connection lost"), "start", 0},
	} {
		t.Run(name, func(t *testing.T) {
			tel := newTelemetry(t)
			r, err := New(&rowsDB{rows: &claimRows{kind: tc.kind, target: tc.target, id: id, err: tc.err}},
				tel.MeterProvider, slog.New(slog.DiscardHandler), Options{})
			if err != nil {
				t.Fatal(err)
			}
			if cs, err := r.Claim(t.Context()); len(cs) != 0 || (err != nil) != (tc.err != nil) {
				t.Fatalf("Claim = %v, %v", cs, err)
			}
			var dead float64
			got := exposed(t, tel)
			for _, op := range []string{"start", "signal", "signal_with_start"} {
				dead += got[deadSeries(op)]
			}
			if got[deadSeries(tc.op)] != tc.want || dead != tc.want {
				t.Errorf("dead %v in %v, want %v under op %s only", dead, got, tc.want, tc.op)
			}
		})
	}
}

// slowClaimDB returns rows after 9 s, and records settles as fakeDB does.
type slowClaimDB struct {
	fakeDB
	rows pgx.Rows
}

func (s *slowClaimDB) Query(ctx context.Context, _ string, _ ...any) (pgx.Rows, error) {
	select {
	case <-time.After(9 * time.Second):
		return s.rows, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// hangingTemporal blocks every start until its context ends, and records when
// that was.
type hangingTemporal struct {
	nopTemporal
	ended atomic.Int64 // Unix seconds
}

func (h *hangingTemporal) ExecuteWorkflow(ctx context.Context, _ client.StartWorkflowOptions, _ any, _ ...any) (client.WorkflowRun, error) {
	<-ctx.Done()
	h.ended.Store(time.Now().Unix())
	return nil, ctx.Err()
}

// The poll time moves only when a poll has sent and settled its rows, and a
// Temporal call ends 15 s after the start of the poll, however long the claim
// took.
func TestPollTimeAfterASlowSend(t *testing.T) {
	tel := newTelemetry(t)
	synctest.Test(t, func(t *testing.T) {
		id := uuid.Must(uuid.NewV7())
		db := &slowClaimDB{rows: &claimRows{live: true, kind: "ticket.approval", target: "ticket.approval:" + id.String(), id: id}}
		tc := &hangingTemporal{}
		log := slog.New(slog.DiscardHandler)
		r, err := New(db, tel.MeterProvider, log, Options{})
		if err != nil {
			t.Fatal(err)
		}
		d, err := NewDispatcher(r, tc, tracenoop.NewTracerProvider(), tel.MeterProvider, log, DispatcherOptions{})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now().Unix()
		done := make(chan struct{})
		go func() {
			defer close(done)
			if n, err := d.Poll(t.Context()); n != 1 || err != nil {
				t.Errorf("Poll = %d, %v; want 1 row", n, err)
			}
		}()

		advance(14 * time.Second)
		if got := exposed(t, tel)[LastPollMetric]; got != float64(start) {
			t.Errorf("while the poll is sending: start + %v s, want the start time", got-float64(start))
		}
		<-done
		if got := tc.ended.Load() - start; got != 15 {
			t.Errorf("the Temporal call ended %d s after the start of the poll, want 15", got)
		}
		if got := exposed(t, tel)[LastPollMetric]; got != float64(start+15) {
			t.Errorf("after the poll: start + %v s, want start + 15 s", got-float64(start))
		}
		if got := db.only(t); got.op != "backoff" || got.id != id {
			t.Errorf("settled as %+v, want a backoff of row %s", got, id)
		}
	})
}

// gaugeDB answers the monitor's two queries.
type gaugeDB struct {
	mu            sync.Mutex
	due, retrying gaugeRow
}

func (g *gaugeDB) set(due, retrying gaugeRow) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.due, g.retrying = due, retrying
}

func (g *gaugeDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("gaugeDB: no claims")
}

func (g *gaugeDB) QueryRow(ctx context.Context, sql string, _ ...any) pgx.Row {
	g.mu.Lock()
	defer g.mu.Unlock()
	row := g.due
	if sql == oldestRetryingSQL {
		row = g.retrying
	}
	row.ctx = ctx
	return row
}

// gaugeRow is a row seconds old, no row when seconds is 0, or an error; hang
// makes it wait for its context to end.
type gaugeRow struct {
	ctx     context.Context
	tenant  uuid.UUID
	id      uuid.UUID
	seconds float64
	err     error
	hang    bool
}

func (r gaugeRow) Scan(dest ...any) error {
	switch {
	case r.hang:
		<-r.ctx.Done()
		return r.ctx.Err()
	case r.err != nil:
		return r.err
	case r.seconds == 0:
		return pgx.ErrNoRows
	}
	*dest[0].(*uuid.UUID), *dest[1].(*uuid.UUID), *dest[2].(*float64) = r.tenant, r.id, r.seconds
	return nil
}

func aged(seconds float64) gaugeRow {
	return gaugeRow{tenant: uuid.MustParse(tenantAID), id: uuid.MustParse(recordXID), seconds: seconds}
}

// runMonitor runs a Monitor on db with the default options in the current
// synctest bubble; the returned func stops it and waits for it to end.
func runMonitor(t *testing.T, db Querier, tel *telemetry.Telemetry, logs *syncBuffer) (stop func()) {
	t.Helper()
	m, err := NewMonitor(db, tel.MeterProvider, jsonLog(logs), MonitorOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := exposed(t, tel); len(got) != 0 {
		t.Errorf("before the first read: %v, want neither row gauge", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	synctest.Wait()
	return func() { cancel(); <-done }
}

func wantGauges(t *testing.T, tel *telemetry.Telemetry, when string, want map[string]float64) {
	t.Helper()
	if got := exposed(t, tel); !maps.Equal(got, want) {
		t.Errorf("%s: %v, want %v", when, got, want)
	}
}

const (
	oldestRowMsg  = "outbox relay backlog: oldest row"
	readFailedMsg = "outbox relay backlog read failed; its gauges are withdrawn"
)

// The row gauges are read at start and every 60 s. A failure of either query
// withdraws both until the next good read.
func TestMonitorReadsAndWithdraws(t *testing.T) {
	broken := gaugeRow{err: errors.New("connection refused")}
	for name, fail := range map[string][2]gaugeRow{
		"due fails":      {broken, aged(7)},
		"retrying fails": {aged(5), broken},
	} {
		t.Run(name, func(t *testing.T) {
			tel := newTelemetry(t)
			synctest.Test(t, func(t *testing.T) {
				db := &gaugeDB{due: aged(5), retrying: aged(7)}
				var logs syncBuffer
				stop := runMonitor(t, db, tel, &logs)
				defer stop()
				wantGauges(t, tel, "at start", map[string]float64{OldestDueMetric: 5, OldestRetryingMetric: 7})

				db.set(aged(65), gaugeRow{})
				advance(59 * time.Second)
				wantGauges(t, tel, "after 59 s", map[string]float64{OldestDueMetric: 5, OldestRetryingMetric: 7})
				advance(2 * time.Second)
				wantGauges(t, tel, "after 61 s", map[string]float64{OldestDueMetric: 65, OldestRetryingMetric: 0})

				db.set(fail[0], fail[1])
				advance(time.Minute)
				wantGauges(t, tel, "after a failed read", map[string]float64{})
				failed := logLines(t, logs.String(), readFailedMsg)
				if len(failed) != 1 || failed[0]["level"] != "WARN" {
					t.Errorf("failed read logged as %v, want one WARN", failed)
				}

				db.set(gaugeRow{}, aged(9))
				advance(time.Minute)
				wantGauges(t, tel, "after the next good read", map[string]float64{OldestDueMetric: 0, OldestRetryingMetric: 9})
			})
		})
	}
}

// A query that takes over 5 s withdraws both gauges.
func TestMonitorQueryLimit(t *testing.T) {
	tel := newTelemetry(t)
	synctest.Test(t, func(t *testing.T) {
		db := &gaugeDB{due: aged(5), retrying: aged(7)}
		var logs syncBuffer
		stop := runMonitor(t, db, tel, &logs)
		defer stop()
		db.set(aged(5), gaugeRow{hang: true})
		advance(66 * time.Second)
		wantGauges(t, tel, "after a query ran 5 s", map[string]float64{})
	})
}

// A gauge above 0 names its row at INFO, at most once in 10 minutes for each
// gauge, and never at 0.
func TestMonitorNamesTheOldestRow(t *testing.T) {
	tel := newTelemetry(t)
	synctest.Test(t, func(t *testing.T) {
		db := &gaugeDB{due: aged(5)}
		var logs syncBuffer
		stop := runMonitor(t, db, tel, &logs)
		defer stop()
		first := logLines(t, logs.String(), oldestRowMsg)
		if len(first) != 1 {
			t.Fatalf("%d lines at start, want 1: %v", len(first), first)
		}
		for k, want := range map[string]any{"level": "INFO", "tenant_id": tenantAID, "outbox_id": recordXID,
			"gauge": OldestDueMetric, "seconds": 5.0} {
			if first[0][k] != want {
				t.Errorf("%s = %v, want %v", k, first[0][k], want)
			}
		}

		// The other gauge has its own limit.
		db.set(aged(5), aged(7))
		advance(61 * time.Second)
		if got := logLines(t, logs.String(), oldestRowMsg); len(got) != 2 || got[1]["gauge"] != OldestRetryingMetric {
			t.Errorf("after 61 s: %v, want one more line, for the retrying gauge", got)
		}
		advance(8 * time.Minute) // 9 min 1 s
		if got := logLines(t, logs.String(), oldestRowMsg); len(got) != 2 {
			t.Errorf("%d lines within 10 minutes, want 2", len(got))
		}
		advance(2 * time.Minute) // 11 min 1 s
		if got := logLines(t, logs.String(), oldestRowMsg); len(got) != 4 {
			t.Errorf("%d lines after 11 minutes, want 4", len(got))
		}
	})
}

// Stopping the monitor during a read ends it at once, and is not a failure.
func TestMonitorStopsDuringARead(t *testing.T) {
	tel := newTelemetry(t)
	synctest.Test(t, func(t *testing.T) {
		var logs syncBuffer
		stop := runMonitor(t, &gaugeDB{due: gaugeRow{hang: true}}, tel, &logs)
		begin := time.Now()
		stop()
		if took := time.Since(begin); took != 0 {
			t.Errorf("stopped after %v, want at once", took)
		}
		if logs.String() != "" {
			t.Errorf("logged %s, want nothing", logs.String())
		}
	})
}

// gaugeMeterProvider's meter refuses the float gauge named fail.
type gaugeMeterProvider struct {
	metricnoop.MeterProvider
	fail string
}

func (p gaugeMeterProvider) Meter(string, ...metric.MeterOption) metric.Meter {
	return gaugeMeter{fail: p.fail}
}

type gaugeMeter struct {
	metricnoop.Meter
	fail string
}

func (m gaugeMeter) Float64ObservableGauge(name string, o ...metric.Float64ObservableGaugeOption) (metric.Float64ObservableGauge, error) {
	if name == m.fail {
		return nil, errMeter
	}
	return m.Meter.Float64ObservableGauge(name, o...)
}

func TestGaugeMeterErrors(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	for _, name := range []string{OldestDueMetric, OldestRetryingMetric} {
		if m, err := NewMonitor(&fakeDB{}, gaugeMeterProvider{fail: name}, log, MonitorOptions{}); !errors.Is(err, errMeter) || m != nil {
			t.Errorf("%s refused: %v, %v; want nil, %v", name, m, err, errMeter)
		}
	}
	r, err := New(&fakeDB{}, metricnoop.NewMeterProvider(), log, Options{})
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDispatcher(r, nopTemporal{}, tracenoop.NewTracerProvider(), gaugeMeterProvider{fail: LastPollMetric}, log, DispatcherOptions{})
	if !errors.Is(err, errMeter) || d != nil {
		t.Errorf("%s refused: %v, %v; want nil, %v", LastPollMetric, d, err, errMeter)
	}
}
