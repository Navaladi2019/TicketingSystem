//go:build integration

package adkhost

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/interceptor"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/protobuf/proto"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

func execution(run uuid.UUID, h *historypb.History) workflow.Execution {
	started := h.GetEvents()[0].GetWorkflowExecutionStartedEventAttributes()
	return workflow.Execution{ID: workerguard.WorkflowID(aitest.TenantA, workerguard.AgentWorkflowType, run), RunID: started.GetOriginalExecutionRunId()}
}

// The replay gate of nava.agent. The queue's name pins ADK and the add-on, but
// not our own workflow.go: a change to the commands it issues, or to their
// order, would strand every run in flight, and a run can wait 30 days. Such a
// change needs workflow.GetVersion or a new queue (docs/architecture/agent-host.md,
// "Versions"), and a new recording. A recording is never changed or removed.
//
// wantRecordings are the recorded runs, and how many histories each has.
//
//nolint:gochecknoglobals // the fixed set
var wantRecordings = map[string]int{
	"accepted":                  1,
	"rejected":                  1,
	"continued-while-waiting":   3,
	"continued-while-settling":  3,
	"held-for-suspended-tenant": 1,
	"timed-out":                 1,
	"wake-after-timeout":        1,
	// The runs of TestA3CI3 and TestA3CI4: the rules that ADK must keep.
	"ci3-1-accepted":                                1,
	"ci3-1-accepted-continued-as-new":               3,
	"ci3-1-rejected":                                1,
	"ci3-1-rejected-continued-as-new":               3,
	"ci3-2-rejected-then-an-answer":                 1,
	"ci3-2-rejected-then-accepted":                  1,
	"ci3-2-rejected-twice":                          1,
	"ci3-2-rejected-continued-as-new-then-accepted": 5,
	"ci4-a-proposal-then-a-read":                    1,
	"ci4-a-read-then-a-proposal":                    1,
	"ci4-two-proposals-dont-use-up-two":             1,
	"ci4-two-proposals-the-last-allowed":            1,
	"ci4-two-reads":                                 1,
}

const recordingsDir = "testdata/histories"

// recording is one agent run. Its histories hold only references, so the texts
// and the run's key are beside them. All of it is made up.
type recording struct {
	RunID      uuid.UUID         `json:"run_id"`
	MaxHistory int               `json:"max_history,omitempty"` // Host.maxHistory, if it wasn't the default
	Key        string            `json:"key"`                   // made up, no secret
	Texts      []recordedText    `json:"texts"`
	Histories  []json.RawMessage `json:"histories"`
}

type recordedText struct {
	MAC      string `json:"mac"` // base64
	Encoding string `json:"encoding"`
	Text     string `json:"text"` // base64
}

// load puts the recording's texts into the database and returns its histories.
func (rec recording) load(db *aitest.Database) (hs []*historypb.History) {
	t := db.T
	t.Helper()
	db.Unchecked("INSERT INTO agent_run_key (tenant_id, run_id, key) VALUES ($1, $2, $3)", aitest.TenantA, rec.RunID, []byte(rec.Key))
	for _, x := range rec.Texts {
		db.Unchecked("INSERT INTO agent_payload (tenant_id, run_id, mac, encoding, bytes) VALUES ($1, $2, $3, $4, $5)",
			aitest.TenantA, rec.RunID, unbase64(t, x.MAC), x.Encoding, unbase64(t, x.Text))
	}
	for _, raw := range rec.Histories {
		h, err := client.HistoryFromJSON(strings.NewReader(string(raw)), client.HistoryJSONOptions{})
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, h)
	}
	return hs
}

func unbase64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readRecordings(t *testing.T) map[string]recording {
	t.Helper()
	files, err := filepath.Glob(recordingsDir + "/*.json")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]recording{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var rec recording
		if err := json.Unmarshal(b, &rec); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out[strings.TrimSuffix(filepath.Base(f), ".json")] = rec
	}
	for name, n := range wantRecordings {
		if len(out[name].Histories) != n {
			t.Errorf("%s has %d histories, want %d. A recording is never changed or removed: restore it", name, len(out[name].Histories), n)
		}
	}
	for name := range out {
		if wantRecordings[name] == 0 {
			t.Errorf("%s isn't in wantRecordings", name)
		}
	}
	return out
}

// replayRecorded replays h as nava-worker would run it, with extra in front.
func replayRecorded(db *aitest.Database, rec recording, h *historypb.History, extra ...interceptor.WorkerInterceptor) error {
	t := db.T
	t.Helper()
	log, mp := slog.New(slog.DiscardHandler), sdkmetric.NewMeterProvider()
	conv, err := claimcheck.New(db.Worker, log, mp)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := workerguard.New(log, mp)
	if err != nil {
		t.Fatal(err)
	}
	var o client.Options
	conv.ConfigureClient(&o)
	wo := claimcheck.WorkerOptions(worker.Options{}, guard, &Interceptor{Converter: conv, Pool: db.Worker})
	rp, err := worker.NewWorkflowReplayerWithOptions(worker.WorkflowReplayerOptions{
		DataConverter: o.DataConverter, FailureConverter: o.FailureConverter,
		ContextPropagators: []workflow.ContextPropagator{workerguard.Propagator{}}, Interceptors: append(extra, wo.Interceptors...),
	})
	if err != nil {
		t.Fatal(err)
	}
	host := &Host{maxHistory: rec.MaxHistory}
	if host.maxHistory == 0 {
		host.maxHistory = maxHistory
	}
	host.RegisterWorkflow(rp)
	return rp.ReplayWorkflowHistoryWithOptions(tlog.NewStructuredLogger(log), h, worker.ReplayWorkflowHistoryOptions{OriginalExecution: execution(rec.RunID, h)})
}

func TestReplayRecordedRuns(t *testing.T) {
	db := aitest.Migrated(t)
	settled := false
	for name, rec := range readRecordings(t) {
		t.Run(name, func(t *testing.T) {
			db.T = t
			for i, h := range rec.load(db) {
				if err := replayRecorded(db, rec, h); err != nil {
					t.Errorf("history %d no longer replays: %v\nA change to nava.agent altered the commands of a recorded run. Runs in flight would be stranded."+
						" Don't change the pin or the workflow in place: a new version gets a new queue, and the old one drains (docs/operator/agent-versions.md).", i+1, err)
				}
				// The gate works: without the step that looks for what is left,
				// a history that has it doesn't replay.
				if !schedules(h, LeftActivity) {
					continue
				}
				settled = true
				if err := replayRecorded(db, rec, h, &without{name: LeftActivity}); err == nil {
					t.Errorf("history %d replays without %s", i+1, LeftActivity)
				}
			}
		})
	}
	if !settled {
		t.Errorf("no recorded history has %s", LeftActivity)
	}
}

// The gate notices one changed event, whichever it is (TICK-1355): each event
// that a command of the workflow made is changed on its own, and the history
// must no longer replay.
func TestReplayNoticesOneChangedEvent(t *testing.T) {
	db := aitest.Migrated(t)
	for name, rec := range readRecordings(t) {
		t.Run(name, func(t *testing.T) {
			db.T = t
			for i, h := range rec.load(db) {
				changed := 0
				for at, e := range h.GetEvents() {
					c, _ := proto.Clone(h).(*historypb.History)
					what := changeEvent(c.GetEvents()[at])
					if what == "" {
						continue
					}
					changed++
					if err := replayRecorded(db, rec, c); err == nil {
						t.Errorf("history %d replays with another %s in event %d, %s", i+1, what, at+1, e.GetEventType())
					}
				}
				t.Logf("history %d: changed %d events, one at a time", i+1, changed)
				if changed == 0 {
					t.Errorf("history %d has no event to change", i+1)
				}
			}
		})
	}
}

// changeEvent changes an event that a command made, and says what. Of a timer it
// is the id: the SDK doesn't compare how long it runs.
func changeEvent(e *historypb.HistoryEvent) string {
	if a := e.GetActivityTaskScheduledEventAttributes(); a != nil {
		a.ActivityType.Name += "Changed"
		return "activity"
	}
	if a := e.GetTimerStartedEventAttributes(); a != nil {
		a.TimerId += "0"
		return "timer"
	}
	if a := e.GetTimerCanceledEventAttributes(); a != nil {
		a.TimerId += "0"
		return "timer"
	}
	return ""
}

func schedules(h *historypb.History, name string) bool {
	return slices.ContainsFunc(h.GetEvents(), func(e *historypb.HistoryEvent) bool {
		return e.GetActivityTaskScheduledEventAttributes().GetActivityType().GetName() == name
	})
}

// without is nava.agent with one activity taken out: it fails at once.
type without struct {
	interceptor.WorkerInterceptorBase
	name string
}

func (w *without) InterceptWorkflow(_ workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	return &withoutInbound{interceptor.WorkflowInboundInterceptorBase{Next: next}, w.name}
}

type withoutInbound struct {
	interceptor.WorkflowInboundInterceptorBase
	name string
}

func (w *withoutInbound) Init(next interceptor.WorkflowOutboundInterceptor) error {
	return w.Next.Init(&withoutOutbound{interceptor.WorkflowOutboundInterceptorBase{Next: next}, w.name})
}

type withoutOutbound struct {
	interceptor.WorkflowOutboundInterceptorBase
	name string
}

func (w *withoutOutbound) ExecuteActivity(ctx workflow.Context, name string, args ...any) workflow.Future {
	if name != w.name {
		return w.Next.ExecuteActivity(ctx, name, args...)
	}
	f, s := workflow.NewFuture(ctx)
	s.SetError(temporal.NewNonRetryableApplicationError("taken out", "test", nil))
	return f
}
