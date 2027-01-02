//go:build !agentkit

package main

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
)

// agentTools are the gate and the tools of this release's agents: none.
func agentTools(*pgxpool.Pool) (agent.Gate, agent.Executor) {
	return agent.RefuseAll{}, agent.RefuseAll{}
}
