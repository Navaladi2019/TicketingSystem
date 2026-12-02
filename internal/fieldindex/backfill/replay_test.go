package backfill_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/backfill"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The FieldIndexRemove replay gate (TICK-1224, from the TICK-1222 review):
// every history recorded under historiesDir by `make
// fieldindex-record-histories` replays against today's field_index.remove.run,
// behind the worker guard and the Propagator as cmd/nava-worker runs it. The
// remove-*.json histories were recorded before T6 (TICK-1222) put the
// promoted-field path behind the tick-1222-unflag-slot GetVersion gate, so a
// removal in flight across that rollout replays down its old branch. A change
// that alters the commands a recorded run produced fails here with a
// non-determinism error; ship it behind workflow.GetVersion and record a new
// history (docs/quality/ci-pipeline.md, "Changing nava.interpreter", applies
// the same way). Histories are added, never removed.

var historiesDir = filepath.Join("testdata", "histories") //nolint:gochecknoglobals // a fixed path

// wantHistories is the set the gate requires.
//
//nolint:gochecknoglobals // the fixed set
var wantHistories = []string{"remove-one-batch.json", "remove-retire-pending.json", "remove-two-batches.json"}

// wantScheduled is the activity sequence each history records.
//
//nolint:gochecknoglobals // the fixed set
var wantScheduled = map[string][]string{
	"remove-one-batch.json":      {backfill.BarrierActivity, backfill.RemoveBatchActivity, backfill.RetireActivity},
	"remove-two-batches.json":    {backfill.BarrierActivity, backfill.RemoveBatchActivity, backfill.RemoveBatchActivity, backfill.RetireActivity},
	"remove-retire-pending.json": {backfill.BarrierActivity, backfill.RemoveBatchActivity, backfill.RetireActivity, backfill.RemoveBatchActivity, backfill.RetireActivity},
}

type removeHistory struct {
	name, workflowID string
	h                *historypb.History
}

func loadHistories(t *testing.T) []removeHistory {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(historiesDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range paths {
		names = append(names, filepath.Base(p))
	}
	slices.Sort(names)
	if !slices.Equal(names, wantHistories) {
		t.Fatalf("histories in %s are %v, want exactly %v (append-only: list a new one in wantHistories)", historiesDir, names, wantHistories)
	}
	out := make([]removeHistory, 0, len(names))
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(historiesDir, n))
		if err != nil {
			t.Fatal(err)
		}
		h, err := client.HistoryFromJSON(bytes.NewReader(b), client.HistoryJSONOptions{})
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		first := h.GetEvents()[0].GetWorkflowExecutionStartedEventAttributes()
		if first.GetWorkflowType().GetName() != fieldindex.RemoveWorkflowType || first.GetTaskQueue().GetName() != "nava-tq" {
			t.Fatalf("%s: a %q run on %q, want %s on nava-tq", n, first.GetWorkflowType().GetName(), first.GetTaskQueue().GetName(), fieldindex.RemoveWorkflowType)
		}
		out = append(out, removeHistory{name: n, workflowID: first.GetWorkflowId(), h: h})
	}
	return out
}

func replay(t *testing.T, h removeHistory) error {
	t.Helper()
	g, err := workerguard.New(slog.New(slog.DiscardHandler), sdkmetric.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	r, err := worker.NewWorkflowReplayerWithOptions(worker.WorkflowReplayerOptions{
		Interceptors:       []interceptor.WorkerInterceptor{g},
		ContextPropagators: []workflow.ContextPropagator{workerguard.Propagator{}},
		DataConverter:      workerguard.DataConverter(),
	})
	if err != nil {
		t.Fatal(err)
	}
	backfill.RegisterWorkflow(r)
	return r.ReplayWorkflowHistoryWithOptions(nil, h.h, worker.ReplayWorkflowHistoryOptions{
		OriginalExecution: workflow.Execution{ID: h.workflowID, RunID: "replay"},
	})
}

// TestReplayRemoveHistories is the gate.
func TestReplayRemoveHistories(t *testing.T) {
	for _, h := range loadHistories(t) {
		t.Run(h.name, func(t *testing.T) {
			if err := replay(t, h); err != nil {
				t.Fatalf("%s no longer replays: %v\nA change to field_index.remove.run altered the commands a recorded "+
					"run produced. Put it behind workflow.GetVersion and record a new history.", h.name, err)
			}
		})
	}
}

// TestRemoveHistoriesShape: each recorded run schedules exactly its
// scenario's activities, starts no child, does not continue as new, and its
// workflow id is a tenant-scoped removal child id. This pins what the
// histories exercise, so a re-record that lost a branch fails here.
func TestRemoveHistoriesShape(t *testing.T) {
	for _, h := range loadHistories(t) {
		t.Run(h.name, func(t *testing.T) {
			var scheduled []string
			for _, e := range h.h.GetEvents() {
				switch e.GetEventType() {
				case enumspb.EVENT_TYPE_START_CHILD_WORKFLOW_EXECUTION_INITIATED,
					enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW:
					t.Errorf("event %d is %v", e.GetEventId(), e.GetEventType())
				case enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED:
					scheduled = append(scheduled, e.GetActivityTaskScheduledEventAttributes().GetActivityType().GetName())
				}
			}
			if want := wantScheduled[h.name]; !slices.Equal(scheduled, want) {
				t.Errorf("scheduled %v, want %v", scheduled, want)
			}
			if !strings.HasPrefix(h.workflowID, "t:") || !strings.Contains(h.workflowID, ":"+fieldindex.RemoveWorkflowType+":") {
				t.Errorf("workflow id %q is not a removal child id", h.workflowID)
			}
		})
	}
}
