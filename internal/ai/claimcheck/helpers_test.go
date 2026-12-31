package claimcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/interceptor"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

//nolint:gochecknoglobals // fixed test tenants
var (
	tenantA = uuid.MustParse("0192f3a0-0000-7000-8000-00000000000a")
	tenantB = uuid.MustParse("0192f3a0-0000-7000-8000-00000000000b")
)

const secretText = "customer Smith is bankrupt"

// counted wraps a store, counts its calls and can fail or slow them down.
type counted struct {
	store
	mu       sync.Mutex
	loads    int
	saves    int
	states   int
	keyReads int
	alls     int
	down     bool
	delay    time.Duration
}

func (c *counted) call(n *int, key secret.Value, reads bool) error {
	c.mu.Lock()
	*n++
	if reads && !hasKey(key) {
		c.keyReads++
	}
	down, delay := c.down, c.delay
	c.mu.Unlock()
	time.Sleep(delay)
	if down {
		return errors.New("connection refused: " + secretText)
	}
	return nil
}

func (c *counted) load(ctx context.Context, run workerguard.AgentRun, key secret.Value, macs []mac, all bool) (loaded, error) {
	if err := c.call(&c.loads, key, true); err != nil {
		return loaded{}, err
	}
	if all {
		c.mu.Lock()
		c.alls++
		c.mu.Unlock()
	}
	return c.store.load(ctx, run, key, macs, all)
}

func (c *counted) save(ctx context.Context, run workerguard.AgentRun, key secret.Value, texts []text) ([]mac, secret.Value, RunState, error) {
	if err := c.call(&c.saves, key, true); err != nil {
		return nil, secret.Value{}, RunMissing, err
	}
	return c.store.save(ctx, run, key, texts)
}

func (c *counted) state(ctx context.Context, run workerguard.AgentRun) (RunState, error) {
	if err := c.call(&c.states, secret.Value{}, false); err != nil {
		return RunMissing, err
	}
	return c.store.state(ctx, run)
}

type counts struct{ loads, saves, states, keyReads, alls int }

// take returns the counts so far and starts again from zero.
func (c *counted) take() counts {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := counts{c.loads, c.saves, c.states, c.keyReads, c.alls}
	c.loads, c.saves, c.states, c.keyReads, c.alls = 0, 0, 0, 0, 0
	return out
}

func (c *counted) set(down bool, delay time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.down, c.delay = down, delay
}

// memory is a store without a database, for the workflow cases. The
// integration tests run the same cases on PostgreSQL.
type memory struct {
	mu    sync.Mutex
	runs  map[workerguard.AgentRun]RunState
	keys  map[workerguard.AgentRun]secret.Value
	texts map[workerguard.AgentRun]map[mac]text
}

func newMemory() *memory {
	return &memory{runs: map[workerguard.AgentRun]RunState{}, keys: map[workerguard.AgentRun]secret.Value{}, texts: map[workerguard.AgentRun]map[mac]text{}}
}

func newKey(t testing.TB) ([]byte, secret.Value) {
	t.Helper()
	a, b := uuid.New(), uuid.New()
	raw := append(a[:], b[:]...)
	k, err := secret.NewValue(raw)
	if err != nil {
		t.Fatal(err)
	}
	return raw, k
}

func (m *memory) load(_ context.Context, run workerguard.AgentRun, key secret.Value, macs []mac, all bool) (loaded, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := loaded{key: key, texts: map[mac]text{}, state: m.runs[run]}
	if !hasKey(key) {
		out.key = m.keys[run]
	}
	if all {
		for k, t := range m.texts[run] {
			out.texts[k] = t
		}
		return out, nil
	}
	for _, k := range macs {
		if t, ok := m.texts[run][k]; ok {
			out.texts[k] = t
		}
	}
	return out, nil
}

func (m *memory) save(_ context.Context, run workerguard.AgentRun, _ secret.Value, texts []text) ([]mac, secret.Value, RunState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key, ok := m.keys[run]
	if !ok {
		return nil, secret.Value{}, m.runs[run], nil
	}
	macs := make([]mac, len(texts))
	for i, t := range texts {
		k, err := macOf(key, t)
		if err != nil {
			return nil, secret.Value{}, RunMissing, err
		}
		macs[i] = k
		m.texts[run][k] = t
	}
	return macs, key, RunOpen, nil
}

func (m *memory) state(_ context.Context, run workerguard.AgentRun) (RunState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[run], nil
}

func (m *memory) rows(run workerguard.AgentRun) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.texts[run])
}

func (m *memory) setState(run workerguard.AgentRun, s RunState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[run] = s
}

// purge deletes the run's texts, and its key too if key is set.
func (m *memory) purge(run workerguard.AgentRun, key bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.texts[run] = map[mac]text{}
	if key {
		delete(m.keys, run)
	}
}

// drop deletes the run's texts that contain part.
func (m *memory) drop(run workerguard.AgentRun, part string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, t := range m.texts[run] {
		if bytes.Contains(t.bytes, []byte(part)) {
			delete(m.texts[run], k)
		}
	}
}

// holds reports whether one of the run's texts contains part.
func (m *memory) holds(run workerguard.AgentRun, part string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.texts[run] {
		if bytes.Contains(t.bytes, []byte(part)) {
			return true
		}
	}
	return false
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// env is a converter on a store, with its metrics and log.
type env struct {
	t      *testing.T
	c      *Converter
	guard  *workerguard.Guard
	mem    *memory
	store  *counted
	reader *sdkmetric.ManualReader
	logs   *syncBuffer
	mp     *sdkmetric.MeterProvider
	tel    *telemetry.Telemetry
	spans  *tracetest.InMemoryExporter
	raw    map[workerguard.AgentRun][]byte // the keys
}

func newEnv(t *testing.T, s store) *env {
	t.Helper()
	e := &env{t: t, store: &counted{store: s}, reader: sdkmetric.NewManualReader(), logs: &syncBuffer{}, spans: tracetest.NewInMemoryExporter(), raw: map[workerguard.AgentRun][]byte{}}
	e.mem, _ = s.(*memory)
	e.mp = sdkmetric.NewMeterProvider(sdkmetric.WithReader(e.reader))
	log := slog.New(slog.NewJSONHandler(e.logs, nil))
	var err error
	if e.c, err = newConverter(e.store, log, e.mp); err != nil {
		t.Fatal(err)
	}
	if e.guard, err = workerguard.New(log, e.mp); err != nil {
		t.Fatal(err)
	}
	if e.tel, err = telemetry.New(t.Context(), config.Telemetry{}, telemetry.WithSpanExporter(e.spans), telemetry.WithSampler(sdktrace.AlwaysSample())); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.tel.Shutdown(context.Background()) })
	return e
}

// newRun is an open run of tenant, with a key.
func (e *env) newRun(tenant uuid.UUID) workerguard.AgentRun {
	run := workerguard.AgentRun{Tenant: tenant, ID: uuid.New()}
	raw, key := newKey(e.t)
	e.raw[run] = bytes.Clone(raw)
	e.mem.mu.Lock()
	defer e.mem.mu.Unlock()
	e.mem.runs[run], e.mem.keys[run], e.mem.texts[run] = RunOpen, key, map[mac]text{}
	return run
}

func (e *env) keyOf(run workerguard.AgentRun) secret.Value {
	e.mem.mu.Lock()
	defer e.mem.mu.Unlock()
	return e.mem.keys[run]
}

func idOf(run workerguard.AgentRun) string {
	return workerguard.WorkflowID(run.Tenant, workerguard.AgentWorkflowType, run.ID)
}

// metric sums a counter's points by their attributes.
func (e *env) metric(name string) map[string]int64 {
	e.t.Helper()
	var rm metricdata.ResourceMetrics
	if err := e.reader.Collect(context.Background(), &rm); err != nil {
		e.t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != name || !ok {
				continue
			}
			for _, dp := range sum.DataPoints {
				var labels []string
				for _, kv := range dp.Attributes.ToSlice() {
					labels = append(labels, kv.Value.AsString())
				}
				out[strings.Join(labels, "/")] += dp.Value
			}
		}
	}
	return out
}

// alerts are the "guard/outcome" of the alert lines.
func (e *env) alerts() []string {
	e.t.Helper()
	var out []string
	for line := range strings.Lines(e.logs.String()) {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			e.t.Fatalf("log line %q: %v", line, err)
		}
		if rec["alert"] == true {
			out = append(out, rec["guard"].(string)+"/"+rec["outcome"].(string)) //nolint:forcetypeassert // the recorder writes strings
		}
	}
	return out
}

func (e *env) wantAlert(why reason) {
	e.t.Helper()
	want := guardClaimCheck + "/" + string(why)
	for _, a := range e.alerts() {
		if a != want {
			e.t.Errorf("alert %s, want only %s", a, want)
		}
	}
	if e.metric(workerguard.DecisionsMetric)[want] == 0 || len(e.alerts()) == 0 {
		e.t.Errorf("no alert %s; log:\n%s", want, e.logs)
	}
}

func (e *env) wantNoAlerts() {
	e.t.Helper()
	if a := e.alerts(); len(a) > 0 {
		e.t.Errorf("unexpected alerts %v", a)
	}
}

// shim is the smallest pair of interceptors that uses the converter as
// TICK-1354's will: it encodes before the guard sees a value, holds the
// Holder, and ends the workflow when its run has ended.
type shim struct {
	interceptor.WorkerInterceptorBase
	c *Converter
}

func (s *shim) InterceptActivity(_ context.Context, next interceptor.ActivityInboundInterceptor) interceptor.ActivityInboundInterceptor {
	a := &shimActivity{c: s.c}
	a.Next = next
	return a
}

type shimActivity struct {
	interceptor.ActivityInboundInterceptorBase
	c *Converter
}

func (a *shimActivity) ExecuteActivity(ctx context.Context, in *interceptor.ExecuteActivityInput) (any, error) {
	out, err := a.Next.ExecuteActivity(ctx, in)
	if err != nil {
		return nil, err
	}
	return a.c.EncodeInActivity(ctx, out)
}

func (s *shim) InterceptWorkflow(_ workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	w := &shimWorkflow{c: s.c}
	w.Next = next
	return w
}

type shimWorkflow struct {
	interceptor.WorkflowInboundInterceptorBase
	c *Converter
	h *Holder
}

func (w *shimWorkflow) Init(out interceptor.WorkflowOutboundInterceptor) error {
	w.h = w.c.NewHolder()
	o := &shimOutbound{c: w.c, h: w.h}
	o.Next = out
	return w.Next.Init(o)
}

func (w *shimWorkflow) ExecuteWorkflow(ctx workflow.Context, in *interceptor.ExecuteWorkflowInput) (res any, err error) {
	if workflow.GetInfo(ctx).WorkflowType.Name != workerguard.AgentWorkflowType {
		return w.Next.ExecuteWorkflow(ctx, in)
	}
	defer w.h.Clear()
	done := false
	workflow.Go(ctx, func(ctx workflow.Context) {
		res, err = w.Next.ExecuteWorkflow(WithHolder(ctx, w.h), in)
		done = true
	})
	if aerr := workflow.Await(ctx, func() bool { return done || w.h.RunEnded() }); aerr != nil && !done {
		return nil, aerr
	}
	if w.h.RunEnded() {
		return nil, nil
	}
	w.h.Check()
	return res, err
}

type shimOutbound struct {
	interceptor.WorkflowOutboundInterceptorBase
	c *Converter
	h *Holder
}

func ended(ctx workflow.Context, err error) workflow.Future {
	f, s := workflow.NewFuture(ctx)
	s.SetError(err)
	return f
}

func (o *shimOutbound) ExecuteActivity(ctx workflow.Context, name string, args ...any) workflow.Future {
	args, err := o.c.EncodeInWorkflow(ctx, args...)
	if err != nil {
		return ended(ctx, workerguard.RunClosed())
	}
	f := o.Next.ExecuteActivity(ctx, name, args...)
	workflow.Go(ctx, func(ctx workflow.Context) {
		if workerguard.IsRunClosed(f.Get(ctx, nil)) {
			o.h.EndRun()
		}
	})
	return f
}

func (o *shimOutbound) SideEffect(ctx workflow.Context, f func(workflow.Context) any) converter.EncodedValue {
	return o.Next.SideEffect(ctx, func(ctx workflow.Context) any {
		out, err := o.c.EncodeInWorkflow(ctx, f(ctx))
		if err != nil {
			return nil
		}
		return out[0]
	})
}

func (o *shimOutbound) NewContinueAsNewError(ctx workflow.Context, wfn any, args ...any) error {
	args, err := o.c.EncodeInWorkflow(ctx, args...)
	if err != nil {
		return err
	}
	return o.Next.NewContinueAsNewError(ctx, wfn, args...)
}

// startWorker runs a real worker, set up as production does, against f. The
// result stops it, which the end of the test does too.
func (e *env) startWorker(f *aitest.Frontend, register func(worker.Worker)) (stop func()) {
	e.t.Helper()
	return e.startWorkerWith(f, WorkerOptions(worker.Options{WorkerStopTimeout: time.Second}, e.guard, &shim{c: e.c}), register)
}

func (e *env) startWorkerWith(f *aitest.Frontend, wo worker.Options, register func(worker.Worker)) (stop func()) {
	e.t.Helper()
	log := slog.New(slog.NewJSONHandler(e.logs, nil))
	o := client.Options{HostPort: f.Address, Namespace: "nava", Logger: tlog.NewStructuredLogger(log)}
	tt, err := e.tel.NewTemporal(log)
	if err != nil {
		e.t.Fatal(err)
	}
	workerguard.ConfigureClient(&o, tt)
	e.c.ConfigureClient(&o)
	c, err := client.Dial(o)
	if err != nil {
		e.t.Fatal(err)
	}
	w := worker.New(c, "tq", wo)
	register(w)
	if err := w.Start(); err != nil {
		e.t.Fatal(err)
	}
	stop = sync.OnceFunc(func() { w.Stop(); c.Close() })
	e.t.Cleanup(stop)
	return stop
}

// plainOf is v as the default converter encodes it.
func plainOf(t testing.TB, v any) *commonpb.Payload {
	t.Helper()
	p, err := converter.GetDefaultDataConverter().ToPayload(v)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
