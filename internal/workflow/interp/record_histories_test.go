//go:build recordhistories

package interp_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp/interptest"
)

// The history recorder (P3-23): `make workflow-record-histories`, a developer
// target, never a CI step. It runs nava.interpreter, behind the whole worker
// guard and the Propagator as cmd/nava-worker does, on a Temporal dev server
// (testsuite.StartDevServer, which downloads the temporal CLI once), drives
// every scenario in recordScenarios and writes each run's history to
// historiesDir as protojson.
//
// Committed histories are append-only (TestHistoriesAppendOnly), so the
// recorder never overwrites a file: it writes only the missing ones.
// NAVA_RECORD_OVERWRITE=1 overwrites, for a history that has not shipped to
// main yet.
//
// Environment:
//
//	NAVA_RECORD_OVERWRITE=1   overwrite existing history files
//	NAVA_TEMPORAL_CLI=<path>  use this temporal CLI instead of downloading one

// recordTaskQueue is the interpreter's queue (D-3-11).
const recordTaskQueue = "nava-tq"

// suggestCANAt is the history length past which the continue-as-new
// scenario's server suggests continue-as-new; the default (4096 events) is
// out of reach of a fixture run.
const suggestCANAt = 15

// suggestFilledAt is the same for the run with an agent: enough for the next
// run to start the agent in vain and to look at its row twice.
const suggestFilledAt = 60

// recordScenario is one fixture run. Its histories are <name>.json, or
// <name>.run<N>.json for each run of a continue-as-new chain.
type recordScenario struct {
	name     string
	workflow uuid.UUID // the id's last part, fixed so a re-record keeps the id
	// fixture is the definition under testdata; "" is replay.
	fixture string
	record  map[string]any
	// signals are sent right after the start: they wait on the signal
	// channel until the workflow reads it.
	signals []recordSignal
	can     bool // record on the server that suggests continue-as-new
	// states answers the tenant-state reads in order, then every read is
	// active (tenantStates.script).
	states []string
	// refuse, when set, is what every write returns. The run then fails.
	refuse error
	// rejected: the record's rules refuse every change of a step with
	// on_rejected, and the run goes on there.
	rejected bool
	// noRecord: the tenant does not have the record. The run then fails.
	noRecord bool
	// agent: the run has an AI step, whose agent waits until the recorder ends
	// it. With filled the run continues as new before that, and looks at the
	// agent's row at least once.
	agent, filled bool
}

// fails reports whether the scenario's run ends failed.
func (s recordScenario) fails() bool { return s.refuse != nil || s.noRecord }

type recordSignal struct {
	outbox uuid.UUID
	signal string // a key of the step-id map, "signal:<name>"; "" is an id the definition does not have
}

//nolint:gochecknoglobals // the fixed recording scenarios
var (
	recordVersion = uuid.MustParse("6a4f1c3e-2b7d-4e0a-9c55-0d3b8e1f7a21")
	recordRecord  = uuid.MustParse("3c9e7b12-5f4a-4d86-a1e0-7b2c4d6f8e93")
	unknownSignal = uuid.MustParse("9f0e1d2c-3b4a-4596-8778-695a4b3c2d1e")

	recordScenarios = []recordScenario{
		{
			// timer, condition (then), wait_signal on the signal path with a
			// foreign signal and a redelivery dropped, update_record, branch
			// (first case), end.
			name: "signal", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e81"),
			record: map[string]any{"priority": "high", "team": "a"},
			signals: []recordSignal{
				{outbox: uuid.MustParse("1a2b3c4d-5e6f-4708-9192-a3b4c5d6e7f1"), signal: ""},
				{outbox: uuid.MustParse("1a2b3c4d-5e6f-4708-9192-a3b4c5d6e7f2"), signal: "signal:approve"},
				{outbox: uuid.MustParse("1a2b3c4d-5e6f-4708-9192-a3b4c5d6e7f2"), signal: "signal:approve"},
			},
		},
		{
			// timer, condition (then), wait_signal on the timeout path,
			// update_record, branch (second case), end.
			name: "timeout", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e82"),
			record: map[string]any{"priority": "high", "team": "b"},
		},
		{
			// timer, condition (else), branch (default), update_record, end.
			name: "else-default", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e83"),
			record: map[string]any{"priority": "low"},
		},
		{
			// The signal path across continue-as-new: the signal arrives
			// during the timer, is carried to the next run as a pending
			// delivery and applied there.
			name: "continue-as-new", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e84"),
			record: map[string]any{"priority": "high", "team": "a"},
			signals: []recordSignal{
				{outbox: uuid.MustParse("1a2b3c4d-5e6f-4708-9192-a3b4c5d6e7f4"), signal: "signal:approve"},
			},
			can: true,
		},
		{
			// The signal path of a tenant suspended while the first timer ran
			// (ADR-016 D6): NextStep is held for two polls, then ApplyStep is
			// held, suspended again before its repeat and held a second time.
			name: "held", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e85"),
			record: map[string]any{"priority": "high", "team": "a"},
			signals: []recordSignal{
				{outbox: uuid.MustParse("1a2b3c4d-5e6f-4708-9192-a3b4c5d6e7f5"), signal: "signal:approve"},
			},
			states: []string{
				stateActive,                                                 // cool_off
				stateSuspended, stateSuspended, stateSuspended, stateActive, // is_high held, two failed polls
				stateActive, stateActive, // is_high, mark_approved
				stateSuspended, stateActive, // ApplyStep held, one poll
				stateSuspended, stateActive, // held again, one poll
			},
		},
		{
			// ApplyStep refused by validation: timer, condition (else), branch
			// (default), update_record refused, run failed. Recorded before a
			// failing run closed its workflow_ref row (TICK-1676), so it holds
			// no close and no version marker. Never re-record it.
			name: "failed-apply", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e86"),
			record: map[string]any{"priority": "low"},
			refuse: interp.ErrValidation,
		},
		{
			// NextStep finds no record at the start step: run failed. Recorded
			// before TICK-1676, as failed-apply.
			name: "failed-next", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e87"),
			noRecord: true,
		},
		{
			// failed-apply since TICK-1676: the version marker of
			// interp-close-on-failure, then the close with its three UUIDs.
			name: "failed-closed", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e88"),
			record: map[string]any{"priority": "low"},
			refuse: interp.ErrValidation,
		},
		{
			// TICK-1881 (ADR-024 D14): timer, update_record with on_rejected
			// (kind apply), refused, so ApplyStep answers the next step and
			// the way out; then a plain update_record, whose ApplyStep answers
			// nothing, and end.
			name: "refused-goes-on", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e89"),
			fixture: "rejected", record: map[string]any{}, rejected: true,
		},
		{
			// TICK-1354: an AI step. The run waits for its agent, a child
			// workflow, and then asks for the way out.
			name: "agent-child", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e8a"),
			fixture: "agent", record: map[string]any{}, agent: true,
		},
		{
			// The same while deliveries fill the history: the run continues as
			// new, can't start the agent again and looks at its row until it
			// has ended.
			name: "agent-polled", workflow: uuid.MustParse("0b1c2d3e-4f50-4617-8829-3a4b5c6d7e8b"),
			fixture: "agent", record: map[string]any{}, agent: true, filled: true,
		},
	}
)

func TestRecordHistories(t *testing.T) {
	overwrite := os.Getenv("NAVA_RECORD_OVERWRITE") == "1"
	if err := os.MkdirAll(historiesDir, 0o750); err != nil {
		t.Fatal(err)
	}

	// No sticky queue: its name is <host name>:<uuid>, which the history
	// records; with no cache the worker polls nava-tq only.
	worker.SetStickyWorkflowCacheSize(0)
	plain := startRecordServer(t, nil)
	suggest := func(at int) client.Client {
		return startRecordServer(t, []string{"--dynamic-config-value", "limit.historyCount.suggestContinueAsNew=" + strconv.Itoa(at)})
	}
	can, filled := suggest(suggestCANAt), suggest(suggestFilledAt)
	for _, s := range recordScenarios {
		c := plain
		switch {
		case s.can:
			c = can
		case s.filled:
			c = filled
		}
		t.Run(s.name, func(t *testing.T) {
			f := loadFixture(t, filepath.Join("testdata", cmp.Or(s.fixture, "replay")))
			root := t.TempDir()
			if err := interptest.PutDefinition(root, tenantA, recordVersion, f.def, f.ids); err != nil {
				t.Fatal(err)
			}
			if err := interptest.PutRecord(root, tenantA, recordRecord, s.record); err != nil {
				t.Fatal(err)
			}
			runs := recordScenarioRun(t, c, root, f, s)
			for i, h := range runs {
				name := s.name + ".json"
				if len(runs) > 1 {
					name = fmt.Sprintf("%s.run%d.json", s.name, i+1)
				}
				writeHistory(t, filepath.Join(historiesDir, name), h, overwrite)
			}
		})
	}
}

// startRecordServer starts a dev server with extra arguments and a worker on
// it, and returns its client.
func startRecordServer(t *testing.T, extra []string) client.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	opts := testsuite.DevServerOptions{
		ClientOptions: &client.Options{
			Namespace: "default",
			// A fixed identity: the default is <pid>@<host name>, which would
			// put the recording host into a committed file.
			Identity:           "nava-record-histories",
			ContextPropagators: []workflow.ContextPropagator{workerguard.Propagator{}},
			DataConverter:      workerguard.DataConverter(),
		},
		ExtraArgs: extra,
		LogLevel:  "error",
		Stdout:    io.Discard,
		Stderr:    io.Discard,
	}
	if p := os.Getenv("NAVA_TEMPORAL_CLI"); p != "" {
		opts.ExistingPath = p
	}
	srv, err := testsuite.StartDevServer(ctx, opts)
	if err != nil {
		t.Fatalf("start the Temporal dev server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv.Client()
}

// recordScenarioRun runs s on a fresh worker and returns the history of every
// run of its execution, in order.
func recordScenarioRun(t *testing.T, c client.Client, root string, f fixture, s recordScenario) []*historypb.History {
	t.Helper()
	g, err := workerguard.New(slog.New(slog.DiscardHandler), sdkmetric.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	w := worker.New(c, recordTaskQueue, workerguard.WorkerOptions(worker.Options{}, g))
	interp.RegisterWorkflow(w)
	records := interptest.FileRecords{Root: root}
	if s.noRecord {
		records.Root = t.TempDir()
	}
	agent := &recordedAgent{agentRows: agentRows{id: uuid.NewSHA1(s.workflow, []byte("agent"))}, started: make(chan struct{})}
	(&interp.Activities{
		Agents:      agent,
		Definitions: interptest.FixtureStore{Root: root},
		Records:     records,
		Writer:      &interptest.FileWriter{Root: root, Fail: s.refuse, Refuse: s.rejected},
		Tenants:     &tenantStates{script: slices.Clone(s.states)},
	}).Register(w)
	// CloseWorkflowRef's real activity needs the database; the history holds
	// its name and, for a run that failed, its input.
	w.RegisterActivityWithOptions(func(context.Context, *workerguard.CloseInput) error { return nil },
		activity.RegisterOptions{Name: workerguard.CloseWorkflowRefActivity})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	if s.agent {
		defer agent.work(t, c, g)()
	}

	ctx, cancel := context.WithTimeout(workerguard.ContextWithTenant(context.Background(), tenantA), 2*time.Minute)
	defer cancel()
	id := "t:" + tenantA.String() + ":interp:" + s.workflow.String()
	start := startDelivery(t, uuid.NewSHA1(s.workflow, []byte("start")))
	run, err := c.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: id, TaskQueue: recordTaskQueue}, interp.WorkflowType, start)
	if err != nil {
		t.Fatal(err)
	}
	// Get follows the continue-as-new chain and moves GetRunID with it, so
	// keep the first run's id now.
	firstRun := run.GetRunID()
	for _, sig := range s.signals {
		signal := unknownSignal
		if sig.signal != "" {
			signal = f.id(t, sig.signal)
		}
		b, err := json.Marshal(map[string]uuid.UUID{"signal": signal})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.SignalWorkflow(ctx, id, "", interp.SignalName, outbox.Delivery{OutboxID: sig.outbox, KindVersion: 1, Payload: b}); err != nil {
			t.Fatal(err)
		}
	}
	if s.agent {
		agent.finish(ctx, t, c, id, s.filled)
	}
	if err := run.Get(ctx, nil); (err != nil) != s.fails() {
		t.Fatalf("run: %v, want a failed run: %v", err, s.fails())
	}

	var out []*historypb.History
	for runID := firstRun; runID != ""; {
		h := fetchHistory(ctx, t, c, id, runID)
		out = append(out, h)
		runID = ""
		last := h.GetEvents()[len(h.GetEvents())-1]
		switch last.GetEventType() {
		case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW:
			runID = last.GetWorkflowExecutionContinuedAsNewEventAttributes().GetNewExecutionRunId()
		case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED:
			if s.fails() {
				t.Fatalf("run %d completed, want failed", len(out))
			}
		case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED:
			if !s.fails() {
				t.Fatalf("run %d failed, want completed", len(out))
			}
		default:
			t.Fatalf("run %d ended with %v, want completed, failed or continued-as-new", len(out), last.GetEventType())
		}
	}
	if (s.can || s.filled) && len(out) < 2 {
		t.Fatalf("%s: %d run, want a continue-as-new; lower its limit", s.name, len(out))
	}
	if !s.can && !s.filled && len(out) != 1 {
		t.Fatalf("%s: %d runs, want 1", s.name, len(out))
	}
	return out
}

// recordedAgent is an agent's row, and a stand-in for its workflow that waits
// for a wake signal.
type recordedAgent struct {
	agentRows
	started chan struct{}
}

func (a *recordedAgent) work(t *testing.T, c client.Client, g *workerguard.Guard) (stop func()) {
	t.Helper()
	w := worker.New(c, workerguard.AgentTaskQueue, workerguard.WorkerOptions(worker.Options{}, g))
	var once sync.Once
	w.RegisterWorkflowWithOptions(func(ctx workflow.Context, in workerguard.AgentInput) (*workerguard.AgentResult, error) {
		once.Do(func() { close(a.started) })
		workflow.GetSignalChannel(ctx, workerguard.AgentWakeSignal).Receive(ctx, nil)
		return &workerguard.AgentResult{RunID: in.RunID}, nil
	}, workflow.RegisterOptions{Name: workerguard.AgentWorkflowType})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	return w.Stop
}

// finish ends the agent of the run id. With filled it first sends deliveries
// that no step waits for until the run has continued as new and has looked at
// the agent's row.
func (a *recordedAgent) finish(ctx context.Context, t *testing.T, c client.Client, id string, filled bool) {
	t.Helper()
	select {
	case <-a.started:
	case <-ctx.Done():
		t.Fatal("the agent did not start")
	}
	looked := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.looks > 0
	}
	runID := func() string {
		d, err := c.DescribeWorkflowExecution(ctx, id, "")
		if err != nil {
			t.Fatal(err)
		}
		return d.GetWorkflowExecutionInfo().GetExecution().GetRunId()
	}
	for first, n := runID(), 0; filled && runID() == first; n++ {
		if err := c.SignalWorkflow(ctx, id, "", interp.SignalName, outbox.Delivery{
			OutboxID: uuid.NewSHA1(a.id, []byte{byte(n)}), KindVersion: 1, Payload: []byte(`{"signal":"` + unknownSignal.String() + `"}`),
		}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond) // a workflow task for each
	}
	for filled && !looked() {
		if ctx.Err() != nil {
			t.Fatal("the next run did not look at the agent's row")
		}
		time.Sleep(50 * time.Millisecond)
	}
	a.end(workerguard.ExitNext)
	if err := c.SignalWorkflow(ctx, workerguard.WorkflowID(tenantA, workerguard.AgentWorkflowType, a.id), "", workerguard.AgentWakeSignal,
		outbox.Delivery{OutboxID: uuid.NewSHA1(a.id, []byte("wake")), KindVersion: 1, Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
}

func startDelivery(t *testing.T, outboxID uuid.UUID) outbox.Delivery {
	t.Helper()
	b, err := json.Marshal(map[string]uuid.UUID{"definition_version_id": recordVersion, "record_id": recordRecord})
	if err != nil {
		t.Fatal(err)
	}
	return outbox.Delivery{OutboxID: outboxID, KindVersion: 1, Payload: b}
}

func fetchHistory(ctx context.Context, t *testing.T, c client.Client, id, runID string) *historypb.History {
	t.Helper()
	it := c.GetWorkflowHistory(ctx, id, runID, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	h := &historypb.History{}
	for it.HasNext() {
		e, err := it.Next()
		if err != nil {
			t.Fatal(err)
		}
		h.Events = append(h.Events, e)
	}
	return h
}

func writeHistory(t *testing.T, path string, h *historypb.History, overwrite bool) {
	t.Helper()
	if _, err := os.Stat(path); err == nil && !overwrite {
		t.Logf("%s exists; kept (append-only; NAVA_RECORD_OVERWRITE=1 overwrites one not on main yet)", path)
		return
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	b, err := protojson.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%d events)", path, len(h.GetEvents()))
}
