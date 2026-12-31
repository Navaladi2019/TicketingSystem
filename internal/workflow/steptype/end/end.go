// Package end is the end step type (ADR-024 D13).
package end

import (
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// Type describes the end step type.
func Type() steptype.Type {
	return steptype.Type{
		Name: def.TypeEnd, Label: "End", Description: "Finish the workflow",
		Publishable: true,
		Defaults:    json.RawMessage(`{}`),
		Form: []steptype.Control{
			{Control: steptype.ControlResult, Path: "/result", Label: "Result", Pattern: steptype.KeyPattern,
				Help: "Shown on the ticket and the run page to people who can see it."},
		},
		Reads: func(*def.Step) steptype.Reads { return steptype.Reads{} },
		Directive: func(s *def.Step, ids steptype.IDs) (workerguard.Directive, error) {
			return steptype.NewDirective(workerguard.KindEnd, s, ids)
		},
		Kinds:      []workerguard.Kind{workerguard.KindEnd},
		Suspension: steptype.Held,
	}
}
