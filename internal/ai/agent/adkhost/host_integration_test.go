//go:build integration

// The production host with the pinned ADK, a real worker with the real guard,
// interceptors and claim-check converter, and a real PostgreSQL. Only the
// Temporal server (aitest.Frontend) and the model are fakes. The frontend hands
// out the whole history with each workflow task, so every test also replays.

package adkhost

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/googleadk"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/interceptor"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/grpc"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/agenttest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/relay"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// secretText is in every text of the model, and may be nowhere but in the rows.
const secretText = "customer Smith is bankrupt"

// double is agenttest.Tools by a name that doesn't hide its method Tools.
type double = agenttest.Tools

// tools runs a proposal as the real Executor must: the write itself checks that
// the action may run.
type tools struct {
	*double
	reading func() // before each reading call
	// read is a reading tool's status, if not ToolAnswered.
	read   agent.ToolStatus
	forget int // the first calls of a proposal report success and write nothing
	pool   *pgxpool.Pool
	// flaky: the first call of each kind is a fault, whose text holds the secret.
	flaky  bool
	failed sync.Map
	wrote  atomic.Int64 // the effects: how often an action's write changed its row
}

func (t *tools) fault(kind string) error {
	if _, again := t.failed.LoadOrStore(kind, true); again || !t.flaky {
		return nil
	}
	return errors.New(kind + ": " + secretText)
}

func (t *tools) Check(ctx context.Context, run agent.RunRef, out agent.ModelOutput) (agent.Verdict, error) {
	if err := t.fault("check"); err != nil {
		return agent.Verdict{}, err
	}
	return t.double.Check(ctx, run, out)
}

func (t *tools) Offered(ctx context.Context, run agent.RunRef) ([]string, bool, error) {
	if err := t.fault("offered"); err != nil {
		return nil, false, err
	}
	return t.double.Offered(ctx, run)
}

func (t *tools) Tools(ctx context.Context, run agent.RunRef) ([]model.ToolSpec, error) {
	if err := t.fault("tools"); err != nil {
		return nil, err
	}
	return t.double.Tools(ctx, run)
}

const applySQL = `UPDATE agent_action a SET status = 'applied' WHERE a.tenant_id = $1 AND a.run_id = $2 AND a.call_no = $3 AND a.status = 'staged'
AND (a.policy = 'auto' OR EXISTS (SELECT 1 FROM ai_suggestion s WHERE s.tenant_id = a.tenant_id AND s.run_id = a.run_id AND s.call_no = a.call_no AND s.status = 'accepted'))`

func (t *tools) Call(ctx context.Context, run agent.RunRef, call agent.ToolCall) (agent.ToolResult, error) {
	if err := t.fault(call.Name); err != nil {
		return agent.ToolResult{}, err
	}
	if !strings.HasPrefix(call.Name, agent.ProposePrefix) {
		if t.reading != nil {
			t.reading()
		}
		if t.read != "" {
			return agent.ToolResult{Status: t.read, Content: json.RawMessage(`{"why":"` + secretText + `"}`)}, nil
		}
		return t.double.Call(ctx, run, call)
	}
	if t.forget > 0 {
		t.forget--
		return agent.ToolResult{Status: agent.ToolApplied, Content: json.RawMessage(`{}`)}, nil
	}
	n, wrote := 0, int64(0)
	if err := workerguard.InTenantTx(ctx, t.pool, func(tx pgx.Tx) error {
		if err := agent.Hold(ctx, tx, run); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, applySQL, run.Tenant, run.ID, call.No)
		if err != nil {
			return err
		}
		wrote = tag.RowsAffected()
		return tx.QueryRow(ctx, "SELECT count(*) FROM agent_action WHERE tenant_id = $1 AND run_id = $2 AND call_no = $3 AND status = 'applied'", run.Tenant, run.ID, call.No).Scan(&n)
	}); err != nil {
		return agent.ToolResult{}, err
	}
	t.wrote.Add(wrote)
	if n == 0 {
		return agent.ToolResult{Status: agent.ToolFailed}, nil
	}
	return t.double.Call(ctx, run, call)
}

// step is what a test's AI step and agent look like. The zero value may propose
// "triage" once, and has one reading tool.
type step struct {
	proposals int    // max_proposals
	schema    string // output_schema
	autonomy  def.Autonomy
	decision  agent.Decision
	leftOut   bool
	none      bool // no action is offered
	budget    string
	timeout   string // approval_timeout
	history   int    // Host.maxHistory
	parallel  bool   // Host.parallelTools
	models    *settings.Installation
	config    string // columns to set on the tenant's ai_model_config row
}

// rig is one agent run on its own worker.
type rig struct {
	*aitest.Database
	f     *aitest.Frontend
	tools *tools
	run   agent.RunRef
	step  uuid.UUID
	runs  agent.Runs
	app   *pgxpool.Pool
	wire  *requests
	logs  *lockedBuffer
	opts  worker.WorkflowReplayerOptions
	host  *Host
	relay *relay.Dispatcher

	look               step
	ai                 *def.Step
	body               string // of the definition
	definition, parent uuid.UUID
	address, queue     string // of the Temporal server, and the worker's
	dial               []grpc.DialOption
	front              []interceptor.WorkerInterceptor // in front of the worker's own
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// requests keeps what the model was sent.
type requests struct {
	model.Provider
	mu   sync.Mutex
	sent []model.ChatRequest
}

func (r *requests) Chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, error) {
	r.mu.Lock()
	r.sent = append(r.sent, req)
	r.mu.Unlock()
	if len(req.Tools) > 0 && req.OutputSchema != nil {
		return model.ChatResponse{}, model.NewError(model.CodeBadRequest, nil)
	}
	return r.Provider.Chat(ctx, req)
}

func (r *requests) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sent)
}

var agentVersions = 1 //nolint:gochecknoglobals // a published version can't change, so each rig adds one

func seed(db *aitest.Database) {
	db.Seed()
	db.Unchecked("INSERT INTO records (tenant_id, id) VALUES ($1, $1), ($2, $2)", aitest.TenantA, aitest.TenantB)
}

// newRig creates an agent run as the parent does, and its worker.
func newRig(t *testing.T, db *aitest.Database, s step, script ...fake.Step) *rig {
	t.Helper()
	r := newRows(t, db, s, script...)
	r.f = aitest.NewFrontend(t)
	r.f.Chain = true
	r.address, r.queue = r.f.Address, "tq"
	r.create()
	r.work()
	return r
}

// newRows stores what an agent run needs: the agent, the definition and the
// open parent run.
func newRows(t *testing.T, db *aitest.Database, s step, script ...fake.Step) *rig {
	t.Helper()
	db.T = t
	r := &rig{Database: db, app: db.Pool("nava_app"), logs: &lockedBuffer{}, step: uuid.New(), look: s}
	r.wire = &requests{Provider: fake.New(t, script...)}
	r.tools = &tools{double: &double{Decision: agent.DecisionSuggest, Actions: []string{"triage"}, LeftOut: s.leftOut, Reads: []string{"get_subject"}}, pool: db.Worker}
	if s.decision != "" {
		r.tools.Decision = s.decision
	}
	if s.none {
		r.tools.Actions = nil
	}
	r.runs = agent.Runs{Pool: db.Worker, Models: &settings.Installation{}, Pin: Pin}
	if s.models != nil {
		r.runs.Models = s.models
	}
	r.Unchecked(`UPDATE ai_model_config SET price_input_micros = NULL, price_output_micros = NULL, base_url = 'https://models.example.test/v1', model = 'm',
		installation_model = NULL, region = NULL WHERE tenant_id = $1 AND version = 1`, aitest.TenantA)
	if s.config != "" {
		r.Unchecked("UPDATE ai_model_config SET "+s.config+" WHERE tenant_id = $1 AND version = 1", aitest.TenantA)
	}

	spec := map[string]any{"model_role": "triage", "prompt": "Triage. " + secretText, "tools": []string{"get_subject"}}
	if s.proposals != 0 {
		spec["max_proposals"] = s.proposals
	}
	if s.schema != "" {
		spec["output_schema"] = json.RawMessage(s.schema)
	}
	agentVersions++
	aiStep := map[string]any{
		"key": "ai", "type": "agent", "agent": map[string]any{"key": "triage", "version": agentVersions}, "apply": map[string]any{"actions": []string{"triage"}},
		"next": "end", "on_rejected": "end", "on_timeout": "end", "on_error": "end",
	}
	if s.budget != "" {
		aiStep["budget"] = json.RawMessage(s.budget)
	}
	if s.timeout != "" {
		aiStep["approval_timeout"] = s.timeout
	}
	if s.autonomy != "" {
		aiStep["autonomy"] = s.autonomy
	}
	entity := uuid.New()
	r.body = toJSON(t, map[string]any{"format": "nava.workflow/v1", "trigger": map[string]any{"on": "record.created", "entity": "ticket"}, "start": "ai",
		"steps": []any{aiStep, map[string]any{"key": "end", "type": "end"}}})
	d, err := def.Parse([]byte(r.body))
	if err != nil {
		t.Fatal(err)
	}
	r.ai = &d.Steps[0]
	r.definition, r.parent = uuid.New(), uuid.New()
	r.Exec("SET session_replication_role = replica")
	r.Exec("INSERT INTO agent_version (tenant_id, agent_key, version, source, spec) VALUES ($1, 'triage', $2, 'platform', $3)", aitest.TenantA, agentVersions, toJSON(t, spec))
	r.Exec(`INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id)
		VALUES ($1, $2, $2, 1, $3::text::json, sha256(convert_to($3::text, 'UTF8')), $4, 'record.created', $5)`, aitest.TenantA, r.definition, r.body, toJSON(t, map[string]any{"ai": r.step}), entity)
	r.Exec("RESET session_replication_role")
	r.Exec("INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_version_id) VALUES ($1, $2, $1, $3, $4)", aitest.TenantA, r.parent, outbox.InterpreterKind, r.definition)
	return r
}

func (r *rig) parentID() string {
	return workerguard.WorkflowID(aitest.TenantA, outbox.InterpreterKind, r.parent)
}

// create makes the agent's rows, as the parent's activity does.
func (r *rig) create() {
	r.T.Helper()
	var err error
	if r.run, err = r.runs.Create(r.as(), agent.NewRun{ParentID: r.parentID(), Step: r.step, Agent: *r.ai.Agent, Autonomy: cmp.Or(r.ai.Autonomy, def.AutonomySuggest)}); err != nil {
		r.T.Fatal(err)
	}
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (r *rig) as() context.Context {
	return workerguard.ContextWithTenant(context.Background(), aitest.TenantA)
}

// work starts the worker, set up as cmd/nava-worker does it. The result stops
// it, and so does the end of the test.
func (r *rig) work() (stop func()) {
	t, s := r.T, r.look
	t.Helper()
	log, mp := slog.New(slog.NewJSONHandler(r.logs, nil)), sdkmetric.NewMeterProvider()
	conv, err := claimcheck.New(r.Worker, log, mp)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := workerguard.New(log, mp)
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	tracing, err := tel.NewTemporal(log)
	if err != nil {
		t.Fatal(err)
	}
	r.carry(tracing, log)
	o := client.Options{HostPort: r.address, Namespace: "nava", Identity: workerguard.WorkerIdentity(), Logger: tlog.NewStructuredLogger(log),
		ConnectionOptions: client.ConnectionOptions{DialOptions: r.dial}}
	workerguard.ConfigureClient(&o, tracing)
	conv.ConfigureClient(&o)
	c, err := client.Dial(o)
	if err != nil {
		t.Fatal(err)
	}
	r.host, err = New(agent.Turns{Runs: r.runs, Provider: r.wire, Tools: r.tools}, r.tools)
	if err != nil {
		t.Fatal(err)
	}
	if s.history != 0 {
		r.host.maxHistory = s.history
	}
	r.host.parallelTools = s.parallel
	wo := claimcheck.WorkerOptions(worker.Options{WorkerStopTimeout: time.Second, Interceptors: r.front}, guard, &Interceptor{Converter: conv, Pool: r.Worker})
	w := worker.New(c, r.queue, wo)
	r.host.RegisterWorkflow(w)
	r.host.Register(w)
	registerOther(w)
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	stop = sync.OnceFunc(func() { w.Stop(); c.Close() })
	t.Cleanup(stop)
	r.opts = worker.WorkflowReplayerOptions{DataConverter: o.DataConverter, FailureConverter: o.FailureConverter, ContextPropagators: o.ContextPropagators, Interceptors: wo.Interceptors}
	return stop
}

// otherWorkflow is one that isn't an agent, on the same worker.
const otherWorkflow = "test.other"

func registerOther(w worker.Registry) {
	w.RegisterActivityWithOptions(func(context.Context) error { return nil }, activity.RegisterOptions{Name: otherWorkflow})
	w.RegisterWorkflowWithOptions(func(ctx workflow.Context) error {
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute})
		return workflow.ExecuteActivity(ctx, otherWorkflow).Get(ctx, nil)
	}, workflow.RegisterOptions{Name: otherWorkflow})
}

func (r *rig) id() string {
	return workerguard.WorkflowID(r.run.Tenant, workerguard.AgentWorkflowType, r.run.ID)
}

func (r *rig) start() *rig {
	r.T.Helper()
	p, err := converter.GetDefaultDataConverter().ToPayload(workerguard.AgentInput{RunID: r.run.ID})
	if err != nil {
		r.T.Fatal(err)
	}
	r.f.Start(r.id(), workerguard.AgentWorkflowType, r.run.Tenant.String(), p)
	return r
}

// decide decides on the open suggestion. The real relay carries the wake signal
// from the outbox to the run.
func (r *rig) decide(accept bool) {
	r.T.Helper()
	r.f.AwaitTimer()
	if err := r.decideNow(accept); err != nil {
		r.T.Fatal(err)
	}
}

func (r *rig) decideNow(accept bool) error {
	ctx := context.Background()
	if err := tenancy.InTenantTx(ctx, r.app, r.run.Tenant, func(tx pgx.Tx) error {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT id FROM ai_suggestion WHERE run_id = $1 AND status = 'pending'", r.run.ID).Scan(&id); err != nil {
			return fmt.Errorf("no open suggestion: %w", err)
		}
		return agent.Decide(ctx, tx, id, accept, r.run.Tenant)
	}); err != nil {
		return err
	}
	if n, err := r.relay.Poll(ctx); err != nil || n != 1 {
		return fmt.Errorf("the relay took %d rows, want the wake signal: %w", n, err)
	}
	return nil
}

// carry is a relay as cmd/nava-relay runs it.
func (r *rig) carry(tracing *telemetry.Temporal, log *slog.Logger) {
	r.T.Helper()
	o := client.Options{HostPort: r.address, Namespace: "nava", Logger: tlog.NewStructuredLogger(log)}
	workerguard.ConfigureClient(&o, tracing)
	c, err := client.Dial(o)
	if err != nil {
		r.T.Fatal(err)
	}
	r.T.Cleanup(c.Close)
	mp := sdkmetric.NewMeterProvider()
	rl, err := relay.New(r.Pool("nava_relay"), mp, log, relay.Options{})
	if err != nil {
		r.T.Fatal(err)
	}
	if r.relay, err = relay.NewDispatcher(rl, c, tracenoop.NewTracerProvider(), mp, log, relay.DispatcherOptions{}); err != nil {
		r.T.Fatal(err)
	}
}

func (r *rig) wake() { r.wakes(1) }

// wakes sends n wake signals before the workflow sees the first.
func (r *rig) wakes(n int) {
	r.T.Helper()
	p, err := converter.GetDefaultDataConverter().ToPayload(outbox.Delivery{OutboxID: uuid.New(), KindVersion: 1, Payload: json.RawMessage(`{}`)})
	if err != nil {
		r.T.Fatal(err)
	}
	r.f.Signal(workerguard.AgentWakeSignal, r.run.Tenant.String(), slices.Repeat([]*commonpb.Payload{p}, n)...)
}

// histories are those of all runs of the workflow.
func (r *rig) histories() []*historypb.History {
	r.f.Mu.Lock()
	past := slices.Clone(r.f.Past)
	r.f.Mu.Unlock()
	return append(past, &historypb.History{Events: r.f.History()})
}

// scheduled counts the activities of a name in the histories.
func (r *rig) scheduled(name string) (n int) {
	for _, h := range r.histories() {
		for _, e := range h.GetEvents() {
			if e.GetActivityTaskScheduledEventAttributes().GetActivityType().GetName() == name {
				n++
			}
		}
	}
	return n
}

// ended waits for the end and checks what holds for every run: it left by want,
// with applied actions, no task failed, nothing alerted, no text got out, and
// each history replays without a model call.
func (r *rig) ended(want workerguard.Exit, applied int) {
	r.T.Helper()
	last := r.f.AwaitClose()
	r.check(last, r.histories(), r.f.FailedTasks(), want, applied)
}

func (r *rig) check(last *historypb.HistoryEvent, hs []*historypb.History, failedTasks int, want workerguard.Exit, applied int) {
	r.T.Helper()
	if last.GetEventType() != enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED {
		r.T.Fatalf("ended with %s\nlog:\n%s", last, r.logs)
	}
	var exit *string
	var n *int
	if err := r.Super.QueryRow(context.Background(), "SELECT exit, applied_count FROM agent_run WHERE id = $1", r.run.ID).Scan(&exit, &n); err != nil {
		r.T.Fatal(err)
	}
	if exit == nil || *exit != string(want) || n == nil || *n != applied {
		r.T.Errorf("left by %s with %s applied, want %s with %d\nlog:\n%s", show(exit), show(n), want, applied, r.logs)
	}
	if failedTasks != 0 {
		r.T.Errorf("%d workflow tasks failed:\n%s", failedTasks, r.logs)
	}
	log := r.logs.String()
	if strings.Contains(log, `"alert":true`) {
		r.T.Errorf("an alert:\n%s", log)
	}
	for where, s := range map[string]string{"log": log, "history": fmt.Sprint(hs)} {
		if strings.Contains(s, "Smith") {
			r.T.Errorf("the %s holds the text", where)
		}
	}
	asked := r.wire.count()
	for i, h := range hs {
		if err := r.replay(h); err != nil {
			r.T.Errorf("history %d of %d doesn't replay: %v", i+1, len(hs), err)
		}
	}
	if r.wire.count() != asked {
		r.T.Error("a replay asked the model")
	}
}

func show[T any](p *T) string {
	if p == nil {
		return "NULL"
	}
	return fmt.Sprint(*p)
}

// replay runs h through worker.NewWorkflowReplayer.
func (r *rig) replay(h *historypb.History) error {
	rp, err := worker.NewWorkflowReplayerWithOptions(r.opts)
	if err != nil {
		return err
	}
	r.host.RegisterWorkflow(rp)
	return rp.ReplayWorkflowHistoryWithOptions(tlog.NewStructuredLogger(slog.New(slog.DiscardHandler)), h,
		worker.ReplayWorkflowHistoryOptions{OriginalExecution: execution(r.run.ID, h)})
}

// store stages a proposal behind the workflow's back.
func (r *rig) store(callNo int) {
	r.T.Helper()
	target := json.RawMessage(`{"name":"propose_triage","arguments":{}}`)
	if _, err := r.runs.Stage(r.as(), r.run, r.step, agent.Staged{CallNo: callNo, Action: "triage", Target: target, Payload: target, Wait: 3600}); err != nil {
		r.T.Fatal(err)
	}
}

// Whatever ADK lost, a run ends only when nothing is open and every accepted
// action has run.
func TestFinishSettlesWhatIsLeft(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	t.Run("an accepted action that hasn't run", func(t *testing.T) {
		r := newRig(t, db, step{}, propose("a"))
		r.tools.forget = 1
		r.start().decide(true)
		r.ended(workerguard.ExitNext, 1)
	})
	t.Run("one that never runs", func(t *testing.T) {
		r := newRig(t, db, step{}, propose("a"))
		r.tools.forget = 9
		r.start().decide(true)
		r.ended(workerguard.ExitOnError, 0)
	})
	for name, history := range map[string]int{"an open suggestion": 0, "an open suggestion, continued as new": 24} {
		for accept, want := range map[bool]workerguard.Exit{true: workerguard.ExitNext, false: workerguard.ExitOnRejected} {
			t.Run(fmt.Sprintf("%s, accepted=%v", name, accept), func(t *testing.T) {
				r := newRig(t, db, step{history: history}, says("Nothing to do."))
				r.store(7)
				r.start().decide(accept)
				applied := 0
				if accept {
					applied = 1
				}
				r.ended(want, applied)
				if n := len(r.histories()); (n > 1) != (history > 0) {
					t.Errorf("%d runs of the workflow", n)
				}
			})
		}
	}
}

// --- the script ----------------------------------------------------------------

func call(id, name string) fake.ToolCall {
	return fake.ToolCall{ID: id, Name: name, Arguments: json.RawMessage(`{"note":"` + secretText + " " + id + `"}`)}
}

func calls(cs ...fake.ToolCall) fake.Step { return fake.Step{Reply: fake.Reply{ToolCalls: cs}} }

func propose(id string) fake.Step { return calls(call(id, "propose_triage")) }

func says(text string) fake.Step { return fake.Step{Reply: fake.Reply{Text: text + " " + secretText}} }

func after(contains string, s fake.Step) fake.Step {
	s.Expect = fake.Expect{LastRole: model.RoleTool, LastContains: contains}
	return s
}

// --- ADR-012-A3 CI-3 and CI-4 -----------------------------------------------------

type ci3Case struct {
	step
	script  []fake.Step
	accept  []bool // the person's decisions
	turns   int
	want    workerguard.Exit
	applied int
	runs    int // least number of runs of the workflow: more than 1 continues as new
}

// ci3Cases are the runs of TestA3CI3. TestRecordHistories records them too.
func ci3Cases() map[string]ci3Case {
	return map[string]ci3Case{
		"1, rejected": {step{proposals: 1}, []fake.Step{propose("a")}, []bool{false}, 1, workerguard.ExitOnRejected, 0, 1},
		"1, accepted": {step{proposals: 1}, []fake.Step{propose("a")}, []bool{true}, 1, workerguard.ExitNext, 1, 1},
		"2, rejected, then an answer": {step{proposals: 2}, []fake.Step{propose("a"), after(`"rejected"`, says("Nothing."))},
			[]bool{false}, 2, workerguard.ExitOnRejected, 0, 1},
		"2, rejected twice": {step{proposals: 2}, []fake.Step{propose("a"), after(`"rejected"`, propose("b"))},
			[]bool{false, false}, 2, workerguard.ExitOnRejected, 0, 1},
		"2, rejected, then accepted": {step{proposals: 2}, []fake.Step{propose("a"), after(`"rejected"`, propose("b"))},
			[]bool{false, true}, 2, workerguard.ExitNext, 1, 1},
		"1, rejected, continued as new": {step{proposals: 1, history: 12}, []fake.Step{propose("a")},
			[]bool{false}, 1, workerguard.ExitOnRejected, 0, 2},
		"1, accepted, continued as new": {step{proposals: 1, history: 12}, []fake.Step{propose("a")},
			[]bool{true}, 1, workerguard.ExitNext, 1, 2},
		"2, rejected, continued as new, then accepted": {step{proposals: 2, history: 12}, []fake.Step{propose("a"), after(`"rejected"`, propose("b"))},
			[]bool{false, true}, 2, workerguard.ExitNext, 1, 3},
	}
}

type ci4Case struct {
	step
	script  []fake.Step
	accept  bool
	tools   []string // the scheduled tool activities, in order
	actions int
	want    workerguard.Exit
	applied int
}

// ci4Cases are the runs of TestA3CI4. TestRecordHistories records them too.
func ci4Cases() map[string]ci4Case {
	return map[string]ci4Case{
		"two reads": {step{}, []fake.Step{calls(call("a", "get_subject"), call("b", "get_subject")), propose("c")}, true,
			[]string{ReadActivity, ReadActivity, ProposeActivity, ApplyActivity}, 1, workerguard.ExitNext, 1},
		"a read, then a proposal": {step{}, []fake.Step{calls(call("a", "get_subject"), call("b", "propose_triage"))}, true,
			[]string{ReadActivity, ProposeActivity, ApplyActivity}, 1, workerguard.ExitNext, 1},
		"a proposal, then a read": {step{}, []fake.Step{calls(call("a", "propose_triage"), call("b", "get_subject"))}, true,
			[]string{ProposeActivity, ReadActivity, ApplyActivity}, 1, workerguard.ExitNext, 1},
		"two proposals, the last allowed": {step{proposals: 1}, []fake.Step{calls(call("a", "propose_triage"), call("b", "propose_triage"))}, true,
			[]string{ProposeActivity, ApplyActivity}, 1, workerguard.ExitNext, 1},
		"two proposals don't use up two": {step{proposals: 2}, []fake.Step{calls(call("a", "propose_triage"), call("b", "propose_triage")),
			after(`"one_at_a_time"`, propose("c"))}, false,
			[]string{ProposeActivity, ProposeActivity}, 2, workerguard.ExitOnRejected, 0},
	}
}

func (c ci3Case) play(r *rig) {
	r.start()
	for _, accept := range c.accept {
		r.decide(accept)
	}
	r.ended(c.want, c.applied)
}

func (c ci4Case) play(r *rig) {
	r.start().decide(c.accept)
	if c.actions == 2 {
		r.decide(false)
	}
	r.ended(c.want, c.applied)
}

// Without WithSequentialToolFanout the calls of one reply run side by side, so
// TestA3CI4 would notice if it were left out.
func TestA3CI4NeedsSequentialCalls(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{parallel: true}, calls(call("a", "get_subject"), call("b", "get_subject")), says("ok")).start()
	r.ended(workerguard.ExitNext, 0)
	if names, inTurn := toolOrder(r.histories()); inTurn || len(names) != 2 {
		t.Errorf("%v ran one after the other also without the option", names)
	}
}

// ADR-012-A3 CI-3: after the last allowed proposal the model gets no further
// request, and before that a rejection goes back to it. It runs again at every
// upgrade of ADK (docs/pins.md).
func TestA3CI3(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	const modelCall = googleadk.InvokeModelActivityName
	for name, c := range ci3Cases() {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, c.step, c.script...)
			c.play(r)
			if n := r.scheduled(modelCall); n != c.turns {
				t.Errorf("%d model activities in the history, want %d", n, c.turns)
			}
			if n := len(r.histories()); n < c.runs || c.runs == 1 && n != 1 {
				t.Errorf("%d runs of the workflow, want at least %d", n, c.runs)
			}
		})
	}
}

// ADR-012-A3 CI-4: the calls of one reply run one after the other, in the
// reply's order. Only the first proposal is stored. The others are answered
// one_at_a_time and don't count.
func TestA3CI4(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, c := range ci4Cases() {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, c.step, c.script...)
			c.play(r)
			if got := r.toolsInTurn(); !slices.Equal(got, c.tools) {
				t.Errorf("tools ran as %v, want %v", got, c.tools)
			}
			if n := r.Count("SELECT count(*) FROM agent_action WHERE run_id = $1", r.run.ID); n != c.actions {
				t.Errorf("%d actions stored, want %d", n, c.actions)
			}
		})
	}
}

// toolsInTurn lists the scheduled tool activities, and fails if one was
// scheduled before the one before it had completed.
func (r *rig) toolsInTurn() []string {
	r.T.Helper()
	names, inTurn := toolOrder(r.histories())
	if !inTurn {
		r.T.Errorf("a call of %v was scheduled before the one before it was done", names)
	}
	return names
}

func toolOrder(hs []*historypb.History) (names []string, inTurn bool) {
	tool := []string{ReadActivity, ProposeActivity, ApplyActivity}
	inTurn = true
	for _, h := range hs {
		var open int64
		for _, e := range h.GetEvents() {
			if name := e.GetActivityTaskScheduledEventAttributes().GetActivityType().GetName(); slices.Contains(tool, name) {
				inTurn = inTurn && open == 0
				open, names = e.GetEventId(), append(names, name)
			}
			if e.GetActivityTaskCompletedEventAttributes().GetScheduledEventId() == open {
				open = 0
			}
		}
	}
	return names, inTurn
}
