//go:build recordhistories

package backfill_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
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

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/backfill"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The FieldIndexRemove history recorder (TICK-1224, from the TICK-1222
// review): `make fieldindex-record-histories`, a developer target, never a CI
// step. It runs field_index.remove.run behind the whole worker guard and the
// Propagator, as cmd/nava-worker does, on a Temporal dev server
// (testsuite.StartDevServer downloads the temporal CLI once;
// NAVA_TEMPORAL_CLI=<path> uses one you have), with stand-in activities under
// the real names: a history records an activity's name and result, never the
// database it ran against. It writes only missing files;
// NAVA_RECORD_OVERWRITE=1 overwrites one main does not have yet.
//
// The first histories (remove-*.json) were recorded from the S22 removal, on
// TICK-1212/promoted-slots at 8fd3b96a, before T6's tick-1222-unflag-slot
// GetVersion gate. A removal that was running when a worker with the gate
// rolls out must still replay down its old branch.

//nolint:gochecknoglobals // the fixed recording tenant
var recordTenant = uuid.MustParse("3a7c1e52-9d04-4b8f-a6e1-5f2b8c0d7e14")

// removeScenario is one recorded run: what RemoveBatch and Retire return on
// each call (true: work is left, the activity returns the field as pending).
type removeScenario struct {
	name    string
	field   uuid.UUID // fixed so a re-record keeps the workflow id
	batches []bool
	retires []bool
}

func recordScenarios() []removeScenario {
	return []removeScenario{
		// The common case: one batch empties the side rows, Retire deletes the row.
		{name: "remove-one-batch", field: uuid.MustParse("01a23400-0000-7000-8000-000000000001"),
			batches: []bool{false}, retires: []bool{false}},
		// A full batch, then a short one, then Retire.
		{name: "remove-two-batches", field: uuid.MustParse("01a23400-0000-7000-8000-000000000002"),
			batches: []bool{true, false}, retires: []bool{false}},
		// Retire finds a side row a late writer left, so back to a batch.
		{name: "remove-retire-pending", field: uuid.MustParse("01a23400-0000-7000-8000-000000000003"),
			batches: []bool{false, false}, retires: []bool{true, false}},
	}
}

func TestRecordHistories(t *testing.T) {
	overwrite := os.Getenv("NAVA_RECORD_OVERWRITE") == "1"
	if err := os.MkdirAll(historiesDir, 0o750); err != nil {
		t.Fatal(err)
	}
	// No sticky queue: its name has the host name, which the history keeps.
	worker.SetStickyWorkflowCacheSize(0)
	c := startRecordServer(t)
	for _, s := range recordScenarios() {
		t.Run(s.name, func(t *testing.T) {
			writeHistory(t, filepath.Join(historiesDir, s.name+".json"), recordRun(t, c, s), overwrite)
		})
	}
}

func startRecordServer(t *testing.T) client.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	opts := testsuite.DevServerOptions{
		ClientOptions: &client.Options{
			Namespace:          "default",
			Identity:           "nava-record-histories",
			ContextPropagators: []workflow.ContextPropagator{workerguard.Propagator{}},
			DataConverter:      workerguard.DataConverter(),
		},
		LogLevel: "error",
		Stdout:   io.Discard,
		Stderr:   io.Discard,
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

// sequence returns an activity that answers from answers in order: the
// field as pending for true, nothing for false.
func sequence(field uuid.UUID, answers []bool) func(context.Context) (backfill.Pending, error) {
	n := 0
	return func(context.Context) (backfill.Pending, error) {
		more := n < len(answers) && answers[n]
		n++
		if more {
			f := field
			return backfill.Pending{Field: &f}, nil
		}
		return backfill.Pending{}, nil
	}
}

// recordRun runs s on a fresh guarded worker, started as the coordinator
// starts a removal child (same workflow id and input), and returns its history.
func recordRun(t *testing.T, c client.Client, s removeScenario) *historypb.History {
	t.Helper()
	g, err := workerguard.New(slog.New(slog.DiscardHandler), sdkmetric.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	w := worker.New(c, "nava-tq", workerguard.WorkerOptions(worker.Options{}, g))
	backfill.RegisterWorkflow(w)
	w.RegisterActivityWithOptions(func(context.Context) error { return nil }, activity.RegisterOptions{Name: backfill.BarrierActivity})
	w.RegisterActivityWithOptions(sequence(s.field, s.batches), activity.RegisterOptions{Name: backfill.RemoveBatchActivity})
	w.RegisterActivityWithOptions(sequence(s.field, s.retires), activity.RegisterOptions{Name: backfill.RetireActivity})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()

	ctx, cancel := context.WithTimeout(workerguard.ContextWithTenant(context.Background(), recordTenant), 2*time.Minute)
	defer cancel()
	id := backfill.ChildID(recordTenant, fieldindex.RemoveWorkflowType, s.field, 1)
	run, err := c.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID: id, TaskQueue: "nava-tq", WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
	}, fieldindex.RemoveWorkflowType, backfill.FieldRef{FieldID: s.field})
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Get(ctx, nil); err != nil {
		t.Fatalf("%s: %v", s.name, err)
	}
	it := c.GetWorkflowHistory(ctx, id, run.GetRunID(), false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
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
		t.Logf("%s exists; kept", path)
		return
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
