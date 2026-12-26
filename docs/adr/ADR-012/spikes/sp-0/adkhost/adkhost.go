// Package adkhost runs the SP-0 sample on Google ADK for Go inside a
// nava.agent child workflow (RFC-030 D3-ADK).
package adkhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"sort"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/googleadk"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolutils"
	"google.golang.org/genai"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/rows"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// WakeSignal is the one doorbell of an AI step. It carries an id only.
const WakeSignal = "nava.wake"

const (
	app, user, sess = "nava", "agent", "s"
	modelName       = "fake"
	toolTimeout     = 5 * time.Second
	modelTimeout    = 5 * time.Second
)

// Start is the child's input: references only, written by the parent.
type Start struct {
	RunID uuid.UUID `json:"run_id"`
}

// Result is what the parent sees: the run id. The outcome is a column.
type Result struct {
	RunID uuid.UUID `json:"run_id"`
}

// Carry crosses continue-as-new through the claim-check converter.
type Carry struct {
	Session *googleadk.SessionSnapshot
	Waiting []string // confirmation ids no person has decided yet
}

// Wake is the doorbell body.
type Wake struct {
	OutboxID uuid.UUID `json:"outbox_id"`
}

// ToolArgs are the arguments of every tool activity. CallID is set by the
// workflow, never trusted from the model: ActivityAsTool passes the model's
// arguments only, so the activity could not build its idempotency key.
type ToolArgs struct {
	CallID string `json:"call_id"`
	Text   string `json:"text"`
}

// --- workflow -----------------------------------------------------------------

// Agent is the nava.agent workflow.
func Agent(ctx workflow.Context, in Start, carry *Carry) (*Result, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: toolTimeout,
		RetryPolicy:         &temporal.RetryPolicy{InitialInterval: 200 * time.Millisecond, MaximumInterval: time.Second},
	})
	var run rows.Run
	if err := workflow.ExecuteActivity(ctx, "agent.LoadRun").Get(ctx, &run); err != nil {
		return nil, err
	}
	r, svc, err := newRunner()
	if err != nil {
		return nil, err
	}
	actx := googleadk.NewContext(ctx)
	waiting := map[string]bool{}
	msg := genai.NewContentFromText("triage", genai.RoleUser)
	if carry != nil {
		if _, err := googleadk.ImportSession(actx, svc, carry.Session); err != nil {
			return nil, err
		}
		for _, id := range carry.Waiting {
			waiting[id] = true
		}
		msg = nil
	}
	outcome := ""
	for {
		if msg != nil {
			var events []*session.Event
			for ev, err := range r.Run(actx, user, sess, msg, agent.RunConfig{}) {
				if err != nil {
					return nil, err
				}
				events = append(events, ev)
				if t := textOf(ev); t != "" {
					outcome = t
				}
			}
			for _, p := range googleadk.PendingConfirmations(events) {
				if p.OriginalCall == nil {
					return nil, errors.New("malformed confirmation")
				}
				args, err := json.Marshal(p.OriginalCall.Args)
				if err != nil {
					return nil, err
				}
				s := rows.Suggestion{CallID: p.OriginalCall.ID, ConfirmID: p.FunctionCallID, Tool: p.OriginalCall.Name, Args: string(args)}
				if err := workflow.ExecuteActivity(ctx, "agent.Stage", s).Get(ctx, nil); err != nil {
					return nil, err
				}
				waiting[p.FunctionCallID] = true
			}
		}
		if len(waiting) == 0 {
			break
		}
		if carry == nil && run.CANPending || workflow.GetInfo(ctx).GetContinueAsNewSuggested() {
			snap, err := googleadk.ExportSession(actx, svc, app, user, sess)
			if err != nil {
				return nil, err
			}
			ids := make([]string, 0, len(waiting))
			for id := range waiting { //workflowcheck:ignore sorted below
				ids = append(ids, id)
			}
			sort.Strings(ids)
			return nil, workflow.NewContinueAsNewError(ctx, claimcheck.WorkflowType, in, &Carry{Session: snap, Waiting: ids})
		}
		decided, err := decisions(ctx, waiting, time.Duration(run.TimeoutMS)*time.Millisecond)
		if err != nil {
			return nil, err
		}
		if decided == nil {
			outcome = "on_timeout"
			break
		}
		for _, d := range decided {
			delete(waiting, d.FunctionCallID)
		}
		msg = googleadk.ConfirmationResponse(decided...)
	}
	if err := workflow.ExecuteActivity(ctx, "agent.Finish", outcome).Get(ctx, nil); err != nil {
		return nil, err
	}
	return &Result{RunID: in.RunID}, nil
}

// decisions reads the rows first and then waits for a wake: a signal only
// wakes, and one that arrived before a continue-as-new is not needed. It
// returns nil at the approval timeout.
func decisions(ctx workflow.Context, waiting map[string]bool, timeout time.Duration) ([]googleadk.ConfirmationDecision, error) {
	wake := workflow.GetSignalChannel(ctx, WakeSignal)
	var deadline workflow.Future
	if timeout > 0 {
		deadline = workflow.NewTimer(ctx, timeout)
	}
	for {
		var rs []rows.Suggestion
		if err := workflow.ExecuteActivity(ctx, "agent.Decisions").Get(ctx, &rs); err != nil {
			return nil, err
		}
		var out []googleadk.ConfirmationDecision
		for _, s := range rs {
			if waiting[s.ConfirmID] && s.Decision != rows.Pending {
				out = append(out, googleadk.ConfirmationDecision{FunctionCallID: s.ConfirmID, Confirmed: s.Decision == rows.Approved})
			}
		}
		if len(out) > 0 {
			return out, nil
		}
		timedOut := false
		sel := workflow.NewSelector(ctx).AddReceive(wake, func(c workflow.ReceiveChannel, _ bool) {
			var w Wake
			c.Receive(ctx, &w)
		})
		if deadline != nil {
			sel.AddFuture(deadline, func(workflow.Future) { timedOut = true })
		}
		sel.Select(ctx)
		if timedOut {
			return nil, nil
		}
	}
}

func textOf(ev *session.Event) (s string) {
	if ev == nil || ev.Content == nil {
		return ""
	}
	for _, p := range ev.Content.Parts {
		if p != nil && p.Text != "" {
			s = p.Text
		}
	}
	return s
}

func newRunner() (*runner.Runner, session.Service, error) {
	var tools []tool.Tool
	for _, n := range []string{model.ReadTicket, model.Escalate, model.Comment} {
		t, err := googleadk.ActivityAsTool((&Activities{}).tool, googleadk.ActivityToolOptions{
			Name: n, Description: n,
			ActivityOptions: workflow.ActivityOptions{StartToCloseTimeout: toolTimeout, RetryPolicy: &temporal.RetryPolicy{
				InitialInterval: 200 * time.Millisecond, MaximumInterval: time.Second,
			}},
		})
		if err != nil {
			return nil, nil, err
		}
		c, ok := t.(callable)
		if !ok {
			return nil, nil, fmt.Errorf("tool %s is not callable", n)
		}
		tools = append(tools, bound{callable: c, gate: model.NeedsApproval(n)})
	}
	root, err := llmagent.New(llmagent.Config{
		Name: "triage", Description: "triage", Instruction: model.Instruction, Tools: tools,
		Model: googleadk.NewModel(modelName, googleadk.WithModelActivityOptions(workflow.ActivityOptions{
			// Both include one blob read and one write, during which nothing heartbeats.
			StartToCloseTimeout: modelTimeout + 2*claimcheck.StoreTimeout, HeartbeatTimeout: 2*time.Second + 2*claimcheck.StoreTimeout,
			RetryPolicy: &temporal.RetryPolicy{InitialInterval: 200 * time.Millisecond, MaximumInterval: time.Second, MaximumAttempts: 3},
		})),
	})
	if err != nil {
		return nil, nil, err
	}
	svc := session.InMemoryService()
	r, err := runner.New(runner.Config{AppName: app, Agent: root, SessionService: svc, AutoCreateSession: true})
	return r, svc, err
}

// callable is what ADK's flow needs of a tool it runs.
type callable interface {
	tool.Tool
	Declaration() *genai.FunctionDeclaration
	ProcessRequest(ctx agent.Context, req *adkmodel.LLMRequest) error
	Run(ctx agent.Context, args any) (map[string]any, error)
}

// bound is every tool the agent has. It sets the call id the idempotency key
// is built from, and, if gate is set, asks for a person's decision before the
// tool runs, as tool.WithConfirmation does, which ADK marks experimental.
type bound struct {
	callable
	gate bool
}

// Ungated drops the gate, to show that the write activity's own check holds.
var Ungated bool

// ProcessRequest registers the wrapper. The embedded tool's own method
// registers the bare tool: ADK would then skip Run below and make the write
// with no approval and no error.
func (b bound) ProcessRequest(_ agent.Context, req *adkmodel.LLMRequest) error {
	return toolutils.PackTool(req, b)
}

func (b bound) Run(ctx agent.Context, args any) (map[string]any, error) {
	if b.gate && !Ungated {
		c := ctx.ToolConfirmation()
		switch {
		case c == nil:
			if err := ctx.RequestConfirmation("approve "+b.Name(), nil); err != nil {
				return nil, err
			}
			ctx.Actions().SkipSummarization = true
			return nil, fmt.Errorf("%s: %w", b.Name(), tool.ErrConfirmationRequired)
		case !c.Confirmed:
			return nil, fmt.Errorf("%s: %w", b.Name(), tool.ErrConfirmationRejected)
		}
	}
	// A copy: the model's arguments may be nil, and they belong to the session.
	in := map[string]any{}
	if m, ok := args.(map[string]any); ok {
		maps.Copy(in, m)
	}
	in["call_id"] = ctx.FunctionCallID()
	return b.callable.Run(ctx, in)
}

// --- activities ---------------------------------------------------------------

// Activities are the child's own activities and tools.
type Activities struct {
	DB *rows.DB
	// Crash, if set, is called at named points; a worker process exits there.
	Crash func(point string)
}

func (a *Activities) run(ctx context.Context) (uuid.UUID, rows.Run, error) {
	t, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return t, rows.Run{}, errors.New("no tenant")
	}
	r, err := a.DB.RunOf(ctx, t, activity.GetInfo(ctx).WorkflowExecution.ID)
	return t, r, err
}

func (a *Activities) loadRun(ctx context.Context) (*rows.Run, error) {
	_, r, err := a.run(ctx)
	return &r, err
}

func (a *Activities) stage(ctx context.Context, s rows.Suggestion) error {
	t, r, err := a.run(ctx)
	if err != nil {
		return err
	}
	return a.DB.Stage(ctx, t, r.ID, s)
}

func (a *Activities) decisions(ctx context.Context) ([]rows.Suggestion, error) {
	t, r, err := a.run(ctx)
	if err != nil {
		return nil, err
	}
	return a.DB.Suggestions(ctx, t, r.ID)
}

func (a *Activities) finish(ctx context.Context, outcome string) error {
	t, r, err := a.run(ctx)
	if err != nil {
		return err
	}
	return a.DB.CloseRun(ctx, t, r.ID, "done", outcome)
}

func (a *Activities) tool(ctx context.Context, in ToolArgs) (map[string]string, error) {
	t, r, err := a.run(ctx)
	if err != nil {
		return nil, err
	}
	name := activity.GetInfo(ctx).ActivityType.Name
	if name == model.ReadTicket {
		return map[string]string{"ticket": r.Ticket}, nil
	}
	a.Crash(name + ":before")
	key := "wf:" + activity.GetInfo(ctx).WorkflowExecution.ID + ":" + in.CallID
	if err := a.DB.Apply(ctx, t, r.ID, in.CallID, key, name); errors.Is(err, rows.ErrNotApproved) {
		return nil, temporal.NewNonRetryableApplicationError(err.Error(), "not_approved", nil)
	} else if err != nil {
		return nil, err
	}
	a.Crash(name + ":after")
	return map[string]string{"status": "applied " + model.ReplyCanary}, nil
}

// Register puts the workflow and its activities on w.
func Register(w worker.Registry, a *Activities) {
	w.RegisterWorkflowWithOptions(Agent, workflow.RegisterOptions{Name: claimcheck.WorkflowType})
	for name, fn := range map[string]any{
		"agent.LoadRun": a.loadRun, "agent.Stage": a.stage, "agent.Decisions": a.decisions, "agent.Finish": a.finish,
		model.ReadTicket: a.tool, model.Escalate: a.tool, model.Comment: a.tool,
	} {
		w.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}
}

// Plugin is the integration's worker plugin with the fake model behind it.
func Plugin(a *Activities) (worker.Plugin, error) {
	return googleadk.NewPlugin(googleadk.Config{Models: map[string]googleadk.ModelFactory{
		modelName: func(context.Context, string) (adkmodel.LLM, error) { return fake{a}, nil },
	}})
}

// fake adapts the shared fake model to ADK's port, as ModelProvider will be.
type fake struct{ a *Activities }

func (fake) Name() string { return modelName }

func (f fake) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		t, r, err := f.a.run(ctx)
		if err == nil {
			err = f.a.DB.CountModelCall(ctx, t, r.ID)
		}
		if err == nil && r.ProviderFail {
			err = model.ErrProvider
		}
		if err != nil {
			yield(nil, err)
			return
		}
		f.a.Crash("model")
		answered := map[string]bool{}
		for _, c := range req.Contents {
			for _, p := range c.Parts {
				if p.FunctionResponse != nil {
					answered[p.FunctionResponse.Name] = true
				}
			}
		}
		rep := model.Next(answered)
		if rep.Tool == "" {
			yield(googleadk.TextResponse(rep.Text), nil)
			return
		}
		args := map[string]any{}
		for k, v := range rep.Args {
			args[k] = v
		}
		yield(googleadk.FunctionCallResponse(rep.CallID, rep.Tool, args), nil)
	}
}
