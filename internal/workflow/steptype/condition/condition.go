// Package condition is the condition step type (ADR-024 D13).
package condition

import (
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// Type describes the condition step type.
func Type() steptype.Type {
	return steptype.Type{
		Name: def.TypeCondition, Label: "Condition", Description: "Go one of two ways",
		Publishable: true,
		Defaults:    json.RawMessage(`{"op": "eq"}`),
		Form: append(steptype.Comparison(),
			steptype.StepControl("/then", "If yes, go to"),
			steptype.StepControl("/else", "If no, go to")),
		WaysOut: []steptype.WayOut{
			{Path: "/then", Exit: "then", Label: "If yes", Required: true},
			{Path: "/else", Exit: "else", Label: "If no", Required: true},
		},
		// The form has no control for a policy test (policy and who) or applied.
		ReadOnlyIf: []string{"/policy", "/applied"},
		Reads:      reads,
		Decision:   decide,
		Suspension: steptype.Held,
	}
}

func reads(s *def.Step) steptype.Reads {
	if s.Applied != "" { // what the AI step did can depend on any field (ADR-012-A3 P15)
		return steptype.Reads{AllFields: true}
	}
	if s.Policy != nil {
		return steptype.Reads{Policy: s.Policy}
	}
	return steptype.Reads{Fields: []string{s.Field}}
}

func decide(s *def.Step, record map[string]any, answer bool) string {
	holds := answer
	if s.Policy == nil && s.Applied == "" {
		holds = s.Holds(record)
	}
	if holds {
		return s.Then
	}
	return s.Else
}
