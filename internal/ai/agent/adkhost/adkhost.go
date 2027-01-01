// Package adkhost runs an AI step on Google's Agent Development Kit (ADK), as
// the durable workflow nava.agent (ADR-012 D1a, RFC-030 D3-ADK).
//
// ADK drives the loop: ask the model, run the tools it calls, ask again. Every
// model and tool call is an activity. The workflow holds ids, names and enums,
// and decides on those alone; internal/ai/agent has the rules and the rows.
//
// docs/architecture/agent-host.md has the diagram.
package adkhost

import (
	"errors"

	"go.temporal.io/googleadk"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

const (
	// Pin is the pin this code runs.
	Pin = workerguard.AgentPin
	// TaskQueue is this pin's queue.
	TaskQueue = workerguard.AgentTaskQueue
)

// The activities.
const (
	// InvokeModelActivity is the add-on's name: googleadk.InvokeModelActivityName.
	InvokeModelActivity = "googleadk.InvokeModel"

	PrepareActivity   = "nava.agent.Prepare"
	ReadActivity      = "nava.agent.Read"
	ProposeActivity   = "nava.agent.Propose"
	ApplyActivity     = "nava.agent.Apply"
	DecisionsActivity = "nava.agent.Decisions"
	ExpireActivity    = "nava.agent.Expire"
	AnswerActivity    = "nava.agent.Answer"
	FinishActivity    = "nava.agent.Finish"
	LeftActivity      = "nava.agent.Left"
)

// maxHistory is the number of events after which a run continues as new before
// it waits (SP-3).
const maxHistory = 2000

// Host has what the workflow and its activities use.
type Host struct {
	Turns agent.Turns
	Calls agent.Calls
	addon *googleadk.Activities

	// maxHistory replaces the constant in tests.
	maxHistory int
	// parallelTools leaves out WithSequentialToolFanout, for the test that shows
	// why it is needed.
	parallelTools bool
}

// New returns the host. runs has the Pin, the pool and the models.
func New(turns agent.Turns, gate agent.Gate) (*Host, error) {
	switch {
	case turns.Pool == nil, turns.Models == nil, turns.Provider == nil, turns.Tools == nil, gate == nil:
		return nil, errors.New("adkhost: something is missing")
	case turns.Pin != Pin:
		return nil, errors.New("adkhost: runs of another pin")
	}
	h := &Host{Turns: turns, Calls: agent.Calls{Runs: turns.Runs, Gate: gate, Tools: turns.Tools}, maxHistory: maxHistory}
	var err error
	h.addon, err = googleadk.NewActivities(googleadk.Config{Models: map[string]googleadk.ModelFactory{modelName: h.model}})
	return h, err
}

// RegisterWorkflow puts nava.agent on w, a worker of TaskQueue.
func (h *Host) RegisterWorkflow(w worker.WorkflowRegistry) {
	w.RegisterWorkflowWithOptions(h.Agent, workflow.RegisterOptions{Name: workerguard.AgentWorkflowType})
}

// Register puts the activities on w, a worker of TaskQueue. Of the add-on's own
// it takes the model call only: another one calls MCP servers.
func (h *Host) Register(w worker.ActivityRegistry) {
	wait := interp.Activities{Tenants: workerguard.TenantStates{Pool: h.Turns.Pool}}
	w.RegisterActivityWithOptions(h.addon.InvokeModel, activity.RegisterOptions{Name: InvokeModelActivity})
	w.RegisterActivityWithOptions(h.prepare, activity.RegisterOptions{Name: PrepareActivity})
	w.RegisterActivityWithOptions(h.read, activity.RegisterOptions{Name: ReadActivity})
	w.RegisterActivityWithOptions(h.propose, activity.RegisterOptions{Name: ProposeActivity})
	w.RegisterActivityWithOptions(h.apply, activity.RegisterOptions{Name: ApplyActivity})
	w.RegisterActivityWithOptions(h.decisions, activity.RegisterOptions{Name: DecisionsActivity})
	w.RegisterActivityWithOptions(h.expire, activity.RegisterOptions{Name: ExpireActivity})
	w.RegisterActivityWithOptions(h.answer, activity.RegisterOptions{Name: AnswerActivity})
	w.RegisterActivityWithOptions(h.finish, activity.RegisterOptions{Name: FinishActivity})
	w.RegisterActivityWithOptions(h.left, activity.RegisterOptions{Name: LeftActivity})
	w.RegisterActivityWithOptions(wait.AwaitTenantActive, activity.RegisterOptions{Name: interp.AwaitTenantActiveActivity})
}
