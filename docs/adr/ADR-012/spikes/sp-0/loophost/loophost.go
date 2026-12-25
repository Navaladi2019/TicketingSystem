// Package loophost runs the SP-0 sample on our own loop (RFC-030 D3): the
// workflow asks NextStep what to do and does it. Every decision is made from
// rows, so the history holds ids only and no converter is needed.
package loophost

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/rows"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// WorkflowType is the interpreter's: the loop needs no type of its own.
const WorkflowType = "nava.interpreter"

// WakeSignal is the one doorbell of an AI step.
const WakeSignal = "nava.wake"

// Ref is the input and result: the run.
type Ref struct {
	RunID uuid.UUID `json:"run_id"`
}

// Wake is the doorbell body.
type Wake struct {
	OutboxID uuid.UUID `json:"outbox_id"`
}

// Step stands for the new Directive kinds: exactly one key is set, to the run
// id. The real ones extend workerguard's Directive rule (P13-16).
type Step struct {
	Turn     *uuid.UUID `json:"agent_turn,omitempty"`
	Tool     *uuid.UUID `json:"agent_tool,omitempty"`
	Apply    *uuid.UUID `json:"agent_apply,omitempty"`
	Wait     *uuid.UUID `json:"agent_wait,omitempty"`
	Continue *uuid.UUID `json:"continue_as_new,omitempty"`
	Exit     *uuid.UUID `json:"exit,omitempty"`
}

// Loop is the workflow.
func Loop(ctx workflow.Context, in Ref) (*Ref, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 5 * time.Second,
		RetryPolicy:         &temporal.RetryPolicy{InitialInterval: 200 * time.Millisecond, MaximumInterval: time.Second, MaximumAttempts: 10},
	})
	wake := workflow.GetSignalChannel(ctx, WakeSignal)
	for {
		var s Step
		if err := workflow.ExecuteActivity(ctx, "loop.NextStep").Get(ctx, &s); err != nil {
			return nil, err
		}
		name := ""
		switch {
		case s.Turn != nil:
			name = "loop.Turn"
		case s.Tool != nil:
			name = "loop.Tool"
		case s.Apply != nil:
			name = "loop.Apply"
		case s.Continue != nil:
			return nil, workflow.NewContinueAsNewError(ctx, WorkflowType, in)
		case s.Wait != nil:
			// The real agent_wait carries its timeout; the sample polls.
			var w Wake
			_, _ = wake.ReceiveWithTimeout(ctx, 2*time.Second, &w)
			continue
		case s.Exit != nil:
			return &in, nil
		default:
			return nil, errors.New("unknown step")
		}
		if err := workflow.ExecuteActivity(ctx, name).Get(ctx, nil); err != nil {
			return nil, err
		}
	}
}

// Activities are the loop's.
type Activities struct {
	DB    *rows.DB
	Crash func(point string)
}

// state is everything NextStep decides from.
type state struct {
	tenant  uuid.UUID
	run     rows.Run
	turns   int
	last    model.Reply
	results map[string]string
	sugg    map[string]rows.Suggestion
}

func (a *Activities) state(ctx context.Context) (s state, err error) {
	t, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return s, errors.New("no tenant")
	}
	s.tenant, s.sugg = t, map[string]rows.Suggestion{}
	if s.run, err = a.DB.RunOf(ctx, t, activity.GetInfo(ctx).WorkflowExecution.ID); err != nil {
		return s, err
	}
	turns, err := a.DB.Turns(ctx, t, s.run.ID)
	if err != nil {
		return s, err
	}
	if s.turns = len(turns); s.turns > 0 {
		if err := json.Unmarshal([]byte(turns[s.turns-1]), &s.last); err != nil {
			return s, err
		}
	}
	if s.results, err = a.DB.Results(ctx, t, s.run.ID); err != nil {
		return s, err
	}
	all, err := a.DB.Suggestions(ctx, t, s.run.ID)
	for _, x := range all {
		s.sugg[x.CallID] = x
	}
	return s, err
}

func (a *Activities) nextStep(ctx context.Context) (*Step, error) {
	s, err := a.state(ctx)
	if err != nil {
		return nil, err
	}
	id := &s.run.ID
	if s.turns == 0 {
		return &Step{Turn: id}, nil
	}
	if s.last.Tool == "" {
		return &Step{Exit: id}, a.DB.CloseRun(ctx, s.tenant, s.run.ID, "done", s.last.Text)
	}
	if _, done := s.results[s.last.CallID]; done {
		return &Step{Turn: id}, nil
	}
	if !model.NeedsApproval(s.last.Tool) {
		return &Step{Tool: id}, nil
	}
	x, staged := s.sugg[s.last.CallID]
	switch {
	case !staged:
		args, _ := json.Marshal(s.last.Args)
		err := a.DB.Stage(ctx, s.tenant, s.run.ID, rows.Suggestion{CallID: s.last.CallID, Tool: s.last.Tool, Args: string(args)})
		if s.run.CANPending {
			return &Step{Continue: id}, err
		}
		return &Step{Wait: id}, err
	case x.Decision == rows.Approved:
		return &Step{Apply: id}, nil
	case x.Decision == rows.Rejected:
		return &Step{Turn: id}, a.DB.SaveResult(ctx, s.tenant, s.run.ID, x.CallID, "rejected")
	case s.run.TimeoutMS > 0:
		return &Step{Exit: id}, a.DB.CloseRun(ctx, s.tenant, s.run.ID, "done", "on_timeout")
	}
	return &Step{Wait: id}, nil
}

func (a *Activities) turn(ctx context.Context) error {
	s, err := a.state(ctx)
	if err != nil {
		return err
	}
	if err := a.DB.CountModelCall(ctx, s.tenant, s.run.ID); err != nil {
		return err
	}
	if s.run.ProviderFail {
		return temporal.NewNonRetryableApplicationError(model.ErrProvider.Error(), "provider", nil)
	}
	a.Crash("model")
	turns, err := a.DB.Turns(ctx, s.tenant, s.run.ID)
	if err != nil {
		return err
	}
	answered := map[string]bool{}
	for _, t := range turns {
		var r model.Reply
		if err := json.Unmarshal([]byte(t), &r); err != nil {
			return err
		}
		if _, ok := s.results[r.CallID]; ok {
			answered[r.Tool] = true
		}
	}
	b, err := json.Marshal(model.Next(answered))
	if err != nil {
		return err
	}
	return a.DB.SaveTurn(ctx, s.tenant, s.run.ID, s.turns, string(b))
}

func (a *Activities) tool(ctx context.Context) error {
	s, err := a.state(ctx)
	if err != nil {
		return err
	}
	return a.DB.SaveResult(ctx, s.tenant, s.run.ID, s.last.CallID, s.run.Ticket)
}

// apply checks the decision itself, then writes once per key.
func (a *Activities) apply(ctx context.Context) error {
	s, err := a.state(ctx)
	if err != nil {
		return err
	}
	if s.sugg[s.last.CallID].Decision != rows.Approved {
		return errors.New("not approved")
	}
	a.Crash(s.last.Tool + ":before")
	key := "wf:" + activity.GetInfo(ctx).WorkflowExecution.ID + ":" + s.last.CallID
	if err := a.DB.Apply(ctx, s.tenant, s.run.ID, s.last.CallID, key, s.last.Tool); err != nil {
		return err
	}
	a.Crash(s.last.Tool + ":after")
	return a.DB.SaveResult(ctx, s.tenant, s.run.ID, s.last.CallID, "applied")
}

// Register puts the loop on w.
func Register(w worker.Registry, a *Activities) {
	w.RegisterWorkflowWithOptions(Loop, workflow.RegisterOptions{Name: WorkflowType})
	for name, fn := range map[string]any{
		"loop.NextStep": a.nextStep, "loop.Turn": a.turn, "loop.Tool": a.tool, "loop.Apply": a.apply,
	} {
		w.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}
}
