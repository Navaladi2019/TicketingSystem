package interp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// An AI step (ADR-012, ADR-012-A3, ADR-012-E4 E4-3). The run creates the
// agent's rows, starts the workflow nava.agent for them, waits until the agent
// has ended and leaves the step once, by the way out stored in agent_run. It
// never learns more about the agent than ids.

// Agents is what an AI step does to its agent's rows. Each method finds the
// agent by parentID, the workflow id of the calling run, and the step, so no id
// is trusted from a history. The real adapter is agentports.Agents.
type Agents interface {
	// Create makes the rows of the agent that s starts, or finds them, and
	// returns the agent's id. It returns ErrAgentCantStart if no agent can run
	// for the step, and a workerguard.RunClosed error if the parent isn't open or
	// the agent has ended.
	Create(ctx context.Context, parentID string, step uuid.UUID, s *def.Step) (uuid.UUID, error)
	// Outcome returns the way out of an agent that has ended, and ErrAgentOpen
	// before. It returns a workerguard.RunClosed error if the agent was stopped,
	// which means that the parent was too.
	Outcome(ctx context.Context, parentID string, step uuid.UUID) (workerguard.Exit, error)
	// End is Outcome for an agent whose workflow can't end it any more: if it is
	// still open, it ends as failed.
	End(ctx context.Context, parentID string, step uuid.UUID) (workerguard.Exit, error)
}

// The answers of Agents that are no fault.
var (
	ErrAgentCantStart = errors.New("interp: no agent can run for the step")
	ErrAgentOpen      = errors.New("interp: the agent has not ended")
)

// AgentStart is the result of StartAgent: the agent's id, or where the run goes
// on if there is nothing to start or wait for. UUIDs only, as in ApplyResult.
type AgentStart struct {
	Agent *uuid.UUID `json:"agent,omitempty"`
	Next  *uuid.UUID `json:"next,omitempty"`
	Exit  *uuid.UUID `json:"exit,omitempty"`
}

// aiStep is the AI step ref.Step and the calling run's workflow id.
func (a *Activities) aiStep(ctx context.Context, ref StepRef) (l *loaded, s *def.Step, parentID string, err error) {
	_, l, err = a.load(ctx, ref)
	if err != nil {
		return nil, nil, "", err
	}
	key, ok := l.keyOf[ref.Step]
	if !ok {
		return nil, nil, "", workerguard.Rejected(workerguard.RejectNotFound)
	}
	s, ok = l.Definition.Step(key)
	if !ok || s.Agent == nil || a.Agents == nil {
		return nil, nil, "", workerguard.Rejected(workerguard.RejectStep)
	}
	return l, s, activity.GetInfo(ctx).WorkflowExecution.ID, nil
}

// leave is where the run goes on after s by the way out exit.
func (l *loaded) leave(s *def.Step, exit workerguard.Exit) (*ApplyResult, error) {
	var to string
	switch exit {
	case workerguard.ExitNext:
		to = s.Next
	case workerguard.ExitOnRejected:
		to = s.OnRejected
	case workerguard.ExitOnTimeout:
		to = s.OnTimeout
	case workerguard.ExitOnError:
		to = s.OnError
	default:
		return nil, fmt.Errorf("interp: the agent's way out is %q", exit)
	}
	next, err := l.id(to)
	if err != nil {
		return nil, err
	}
	return &ApplyResult{Next: *next, Exit: workerguard.ExitID(exit)}, nil
}

// StartAgent creates the agent of the AI step ref.Step, or finds it. A repeat
// returns the same agent. If no agent can run, the step is left by on_error; if
// the agent has ended already, by the agent's own way out.
func (a *Activities) StartAgent(ctx context.Context, ref StepRef) (*AgentStart, error) {
	if err := a.refuseSuspended(ctx); err != nil {
		return nil, err
	}
	l, s, parentID, err := a.aiStep(ctx, ref)
	if err != nil {
		return nil, err
	}
	exit := workerguard.ExitOnError
	id, err := a.Agents.Create(ctx, parentID, ref.Step, s)
	switch {
	case err == nil:
		return &AgentStart{Agent: &id}, nil
	case workerguard.IsRunClosed(err):
		// The agent, or this run. For a stopped run the next NextStep refuses.
		if exit, err = a.Agents.Outcome(ctx, parentID, ref.Step); err != nil {
			return nil, closedRun(err)
		}
	case !errors.Is(err, ErrAgentCantStart):
		return nil, err
	}
	res, err := l.leave(s, exit)
	if err != nil {
		return nil, err
	}
	return &AgentStart{Next: &res.Next, Exit: &res.Exit}, nil
}

// closedRun is the error for a run whose Create was refused as closed and that
// has no agent with an outcome: the run itself is closed.
func closedRun(err error) error {
	if workerguard.IsNoRow(err) || errors.Is(err, ErrAgentOpen) {
		return workerguard.RunClosed()
	}
	return err
}

// AgentOutcome returns where the run goes on after the AI step ref.Step, or nil
// while its agent works.
func (a *Activities) AgentOutcome(ctx context.Context, ref StepRef) (*ApplyResult, error) {
	l, s, parentID, err := a.aiStep(ctx, ref)
	if err != nil {
		return nil, err
	}
	exit, err := a.Agents.Outcome(ctx, parentID, ref.Step)
	switch {
	case errors.Is(err, ErrAgentOpen):
		return nil, nil //nolint:nilnil // no result: the agent works
	case err != nil:
		return nil, err
	}
	return l.leave(s, exit)
}

// EndAgent returns where the run goes on after the AI step ref.Step, whose
// agent's workflow has ended or could not start. An agent that is still open
// then has failed.
func (a *Activities) EndAgent(ctx context.Context, ref StepRef) (*ApplyResult, error) {
	l, s, parentID, err := a.aiStep(ctx, ref)
	if err != nil {
		return nil, err
	}
	exit, err := a.Agents.End(ctx, parentID, ref.Step)
	if err != nil {
		return nil, err
	}
	return l.leave(s, exit)
}

// agentTaskTimeout is the agent's workflow task timeout: a replay of a long run
// reads many texts (SP-3 F9).
const agentTaskTimeout = time.Minute

// The pauses between two looks at an agent that an earlier run started.
const (
	agentPollMin = 10 * time.Second
	agentPollMax = 5 * time.Minute
)

// agent runs the agent of the AI step ref.Step and returns where the run goes
// on. Its error is the run's own end: a failure, a cancel or a continue-as-new.
//
// The run that starts the agent waits for the child workflow. If it continues as
// new meanwhile, the next run can't wait for a child that isn't its own: starting
// the agent again tells it so, and it looks at the agent's row instead.
func (r *run) agent(ctx workflow.Context, ref StepRef) (ApplyResult, error) {
	var start AgentStart
	if err := executeStep(ctx, StartAgentActivity, ref, &start); err != nil {
		return ApplyResult{}, err
	}
	if start.Agent == nil {
		if start.Next == nil || start.Exit == nil {
			return ApplyResult{}, workerguard.Rejected(workerguard.RejectDirective)
		}
		return ApplyResult{Next: *start.Next, Exit: *start.Exit}, nil
	}
	tenant, err := workerguard.TenantOf(workflow.GetInfo(ctx).WorkflowExecution.ID)
	if err != nil {
		return ApplyResult{}, workerguard.Rejected(workerguard.RejectInput)
	}
	child := workflow.ExecuteChildWorkflow(workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
		WorkflowID:            workerguard.WorkflowID(tenant, workerguard.AgentWorkflowType, *start.Agent),
		TaskQueue:             workerguard.AgentTaskQueue,
		WorkflowTaskTimeout:   agentTaskTimeout,
		WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		ParentClosePolicy:     enumspb.PARENT_CLOSE_POLICY_ABANDON,
	}), workerguard.AgentWorkflowType, workerguard.AgentInput{RunID: *start.Agent})
	err = child.GetChildWorkflowExecution().Get(ctx, nil)
	switch {
	case temporal.IsWorkflowExecutionAlreadyStartedError(err):
		return r.pollAgent(ctx, ref)
	case err == nil:
		if err := r.waitAgent(ctx, ref, child); err != nil {
			return ApplyResult{}, err
		}
	}
	// The workflow has ended, or never started. What it returned says nothing:
	// the agent's row does. If this run is cancelled, the activity isn't
	// scheduled, and the agent ends with the run.
	var res ApplyResult
	err = workflow.ExecuteActivity(ctx, EndAgentActivity, ref).Get(ctx, &res)
	return res, err
}

// waitAgent waits for the end of a child that this run started. Deliveries are
// kept for a later wait_signal step. They are all that can fill the history
// meanwhile, and then the run continues as new.
func (r *run) waitAgent(ctx workflow.Context, ref StepRef, child workflow.Future) error {
	for ended := false; !ended; {
		if workflow.GetInfo(ctx).GetContinueAsNewSuggested() {
			return r.continueAsNew(ctx, ref.Step, ref.Cause)
		}
		workflow.NewSelector(ctx).
			AddFuture(child, func(workflow.Future) { ended = true }).
			AddReceive(r.ch, func(c workflow.ReceiveChannel, _ bool) {
				var got outbox.Delivery
				c.Receive(ctx, &got)
				r.keep(got)
			}).
			Select(ctx)
	}
	return nil
}

// pollAgent looks at the agent's row until the agent has ended. An agent whose
// workflow died without ending its rows is ended by the hourly check.
func (r *run) pollAgent(ctx workflow.Context, ref StepRef) (ApplyResult, error) {
	for pause := agentPollMin; ; pause = min(2*pause, agentPollMax) {
		var res ApplyResult
		if err := workflow.ExecuteActivity(ctx, AgentOutcomeActivity, ref).Get(ctx, &res); err != nil {
			return ApplyResult{}, err
		}
		if res.Next != uuid.Nil {
			return res, nil
		}
		if workflow.GetInfo(ctx).GetContinueAsNewSuggested() {
			return ApplyResult{}, r.continueAsNew(ctx, ref.Step, ref.Cause)
		}
		// Not workflow.Sleep, which writes a text into the history.
		if err := workflow.NewTimer(ctx, pause).Get(ctx, nil); err != nil {
			return ApplyResult{}, err
		}
	}
}

// agentWait waits for a delivery or the moment dueAt, in Unix milliseconds
// (ADR-012-E5 E5-1). Both only wake. No step asks for it before S43; a worker of
// this release must know it then.
func (r *run) agentWait(ctx workflow.Context, dueAt int64) error {
	d := time.UnixMilli(dueAt).Sub(workflow.Now(ctx))
	d = min(max(d, seconds(workerguard.MinWaitSeconds)), seconds(workerguard.MaxWaitSeconds))
	tctx, cancel := workflow.WithCancel(ctx)
	defer cancel()
	var err error
	workflow.NewSelector(ctx).
		AddReceive(r.ch, func(c workflow.ReceiveChannel, _ bool) {
			var got outbox.Delivery
			c.Receive(ctx, &got)
			r.keep(got)
		}).
		AddFuture(workflow.NewTimer(tctx, d), func(f workflow.Future) { err = f.Get(ctx, nil) }).
		Select(ctx)
	return err
}
