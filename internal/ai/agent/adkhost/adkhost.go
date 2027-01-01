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
)

const (
	// Pin names the versions a run started on, and must finish on: the add-on's
	// and ADK's (docs/pins.md). temporal-server/authz knows the queue.
	Pin = "gadk1.0.0-adk2.8.0"
	// TaskQueue is this pin's queue.
	TaskQueue = "nava-agent-" + Pin
)

// The activities. The model's is googleadk.InvokeModelActivityName.
const (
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
	return &Host{Turns: turns, Calls: agent.Calls{Runs: turns.Runs, Gate: gate, Tools: turns.Tools}, maxHistory: maxHistory}, nil
}

// Register puts the workflow and its activities on w, a worker of TaskQueue.
func (h *Host) Register(w worker.Registry) error {
	acts, err := googleadk.NewActivities(googleadk.Config{Models: map[string]googleadk.ModelFactory{modelName: h.model}})
	if err != nil {
		return err
	}
	acts.Register(w)
	w.RegisterWorkflowWithOptions(h.Agent, workflow.RegisterOptions{Name: workerguard.AgentWorkflowType})
	for name, fn := range map[string]any{
		PrepareActivity: h.prepare, ReadActivity: h.read, ProposeActivity: h.propose, ApplyActivity: h.apply,
		DecisionsActivity: h.decisions, ExpireActivity: h.expire, AnswerActivity: h.answer, FinishActivity: h.finish,
		LeftActivity: h.left,
	} {
		w.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}
	return nil
}
