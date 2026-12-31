// Package agent runs the AI steps of a workflow (ADR-012 D1 to D3).
package agent

import "github.com/Navaladi2019/TicketingSystem/internal/workerguard"

// Outcome is what an agent's run came to, read from its rows once it is over.
type Outcome struct {
	// Applied is how many of its actions ran.
	Applied int
	// Rejected is set if a person rejected at least one proposal.
	Rejected bool
	// TimedOut is set if nobody decided on the last suggestion in time.
	TimedOut bool
	// Failed is set if the run could not go on: the model, a tool or a check
	// failed, or a limit of the step's budget was reached.
	Failed bool
}

// Exit is the path by which the workflow leaves the AI step: the table "Which
// path" of ADR-012-A3 (P3), and the only place that decides it. A stopped run
// has no path and must not come here.
func (o Outcome) Exit() workerguard.Exit {
	switch {
	case o.Failed:
		return workerguard.ExitOnError
	case o.TimedOut:
		return workerguard.ExitOnTimeout
	case o.Rejected && o.Applied == 0:
		return workerguard.ExitOnRejected
	}
	return workerguard.ExitNext
}
