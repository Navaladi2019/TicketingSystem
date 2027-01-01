// Package agentports connects the interpreter's AI steps to the rows of their
// agents (internal/ai/agent).
package agentports

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// Agents is interp.Agents over agent_run.
type Agents struct {
	Runs agent.Runs
}

var _ interp.Agents = Agents{}

// Create implements interp.Agents. It logs why no agent can run, because then
// there is no row that says so.
func (a Agents) Create(ctx context.Context, parentID string, step uuid.UUID, s *def.Step) (uuid.UUID, error) {
	if s.Agent == nil {
		return uuid.Nil, workerguard.Rejected(workerguard.RejectStep)
	}
	run, err := a.Runs.Create(ctx, agent.NewRun{ParentID: parentID, Step: step, Agent: *s.Agent, Autonomy: s.AutonomyOrDefault()})
	if c, ok := errors.AsType[*agent.CantStart](err); ok {
		activity.GetLogger(ctx).Warn("no agent can run for the AI step", "step_id", step.String(), "failure", string(c.Failure))
		return uuid.Nil, interp.ErrAgentCantStart
	}
	return run.ID, err
}

// Outcome implements interp.Agents.
func (a Agents) Outcome(ctx context.Context, parentID string, step uuid.UUID) (workerguard.Exit, error) {
	exit, err := a.Runs.Outcome(ctx, parentID, step)
	if errors.Is(err, agent.ErrOpen) {
		return "", interp.ErrAgentOpen
	}
	return exit, err
}

// End implements interp.Agents.
func (a Agents) End(ctx context.Context, parentID string, step uuid.UUID) (workerguard.Exit, error) {
	return a.Runs.End(ctx, parentID, step)
}
