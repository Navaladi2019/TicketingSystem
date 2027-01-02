package main

import (
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// agentsOn reads the off switch: whether this process runs the agent host's pin
// (ADR-012-E4 E4-6). A pin that it doesn't have is an error, because a typo
// would leave on what an operator means to switch off.
func agentsOn(off []string) (bool, error) {
	on := true
	for _, pin := range off {
		if pin != adkhost.Pin {
			return false, errors.New("config: NAVA_AGENT_PINS_OFF names a pin that this release doesn't have; it has " + adkhost.Pin)
		}
		on = false
	}
	return on, nil
}

// newAgentHost returns the host of this release. Its gate and tools (agentTools)
// refuse everything until actions exist, and publish refuses AI steps until S40.
func newAgentHost(runs agent.Runs, tel *telemetry.Telemetry) (*adkhost.Host, error) {
	provider, err := openaicompat.New(tel)
	if err != nil {
		return nil, err
	}
	gate, tools := agentTools(runs.Pool)
	return adkhost.New(agent.Turns{Runs: runs, Provider: provider, Tools: tools}, gate)
}

// maxAgentActivities is how many activities of agents run at once. They share
// the main pool (workerMaxConns) with the interpreter and the sealer, but an
// activity holds a connection only for its short transactions, never during the
// model's call. docs/budgets.md "Agent loop host" has the reason for the number.
const maxAgentActivities = 50

// agentWorkerOptions are the options of the worker that runs agents: the guard,
// and inside it the interceptor that encodes every text first.
func agentWorkerOptions(g *workerguard.Guard, conv *claimcheck.Converter, pool *pgxpool.Pool, fatal chan<- error) worker.Options {
	return claimcheck.WorkerOptions(worker.Options{OnFatalError: report(fatal), MaxConcurrentActivityExecutionSize: maxAgentActivities}, g, &adkhost.Interceptor{Converter: conv, Pool: pool})
}

// registerAgents registers nava.agent and its activities on w, the worker of the
// host's pin. w is nil if that pin is off.
func registerAgents(w worker.Registry, host *adkhost.Host) {
	if w == nil {
		return
	}
	host.RegisterWorkflow(w)
	host.Register(w)
}
