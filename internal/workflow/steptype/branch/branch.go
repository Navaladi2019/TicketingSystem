// Package branch is the branch step type (ADR-024 D13).
package branch

import (
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// Type describes the branch step type.
func Type() steptype.Type {
	return steptype.Type{
		Name: def.TypeBranch, Label: "Branch", Description: "Go to the first case that matches.",
		Publishable: true,
		Defaults:    json.RawMessage(`{"cases": [{"op": "eq"}]}`),
		Form: []steptype.Control{
			{Control: steptype.ControlList, Path: "/cases", Label: "Cases", ItemLabel: "Case {n}", AddLabel: "Add case", Min: 1, Max: 50,
				Items: append(steptype.Comparison(), steptype.StepControl("/next", "Go to"))},
			steptype.StepControl("/default", "Otherwise, go to"),
		},
		WaysOut: []steptype.WayOut{
			{Path: "/cases/*/next", Exit: "case", Label: "Case {n}", Required: true},
			{Path: "/default", Exit: "default", Label: "Otherwise", Required: true},
		},
		Reads:      reads,
		Decision:   decide,
		Suspension: steptype.Held,
	}
}

func reads(s *def.Step) steptype.Reads {
	fields := make([]string, 0, len(s.Cases))
	for _, c := range s.Cases {
		fields = append(fields, c.Field)
	}
	return steptype.Reads{Fields: fields}
}

// decide takes the first case that holds, in the order of the definition.
func decide(s *def.Step, record map[string]any, _ bool) string {
	for _, c := range s.Cases {
		if c.Holds(record) {
			return c.Next
		}
	}
	return s.Default
}
