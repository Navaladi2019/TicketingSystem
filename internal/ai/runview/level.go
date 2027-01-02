// Package runview reads what an AI agent said and did, for the people who may
// see it (ADR-012-A3 P11). docs/data/ai-run-view.md describes it.
//
// Level decides who sees what. It adds no rule about workflows:
// internal/workflow/visibility judges the run, and this package only asks it.
package runview

import "github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"

// Level is how much of an AI run a reader may see. The zero value hides it.
type Level int

// The levels.
const (
	// Hidden: to the reader there is no such run.
	Hidden Level = iota
	// OutcomeHidden: the reader may know that the step was reached, by which
	// agent and when, and nothing of what came of it.
	OutcomeHidden
	// Full: no mask hides anything of the record from the reader.
	Full
)

// LevelOf is what a reader may see of the AI run at the step with the key step.
// seen is the workflow run as workflowruns.Reader.Judge judges it for them,
// retried whether that run retries a failed one (nil: not recorded, which hides
// it from everyone), mask their mask of the record's type, and readable says that
// they may open the record.
//
// Of a retried run a reader from whom any choice is hidden sees nothing
// (ADR-012-E9 E9-1), and that can be one without a mask. A failed run that isn't
// a retry needs no rule (E9-2).
func LevelOf(seen visibility.Result, retried *bool, step string, mask visibility.Mask, readable bool) Level {
	switch {
	case !readable, retried == nil, seen.StepHidden(step): // StepHidden is true for a hidden run too
		return Hidden
	case seen.HiddenRetry(*retried):
		return Hidden
	case mask.Anything():
		return OutcomeHidden
	}
	return Full
}
