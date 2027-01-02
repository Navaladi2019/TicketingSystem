//go:build agentkit

package main

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/agenttest"
)

// agentTools are the test tools of the S38 acceptance kit (docs/acceptance/S38).
// The production image is built without the tag and never links them
// (TestProductionBuildLinksNoFakes).
func agentTools(pool *pgxpool.Pool) (agent.Gate, agent.Executor) {
	kit := &agenttest.Kit{Pool: pool}
	return kit, kit
}
