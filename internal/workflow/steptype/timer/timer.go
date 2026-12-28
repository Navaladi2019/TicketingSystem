// Package timer is the timer step type (ADR-024 D13).
package timer

import (
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// Type describes the timer step type.
func Type() steptype.Type {
	return steptype.Type{
		Name: def.TypeTimer, Label: "Timer", Description: "Wait for a set time",
		Publishable: true,
		Defaults:    json.RawMessage(`{"duration": "P1D"}`),
		Form: []steptype.Control{
			steptype.DurationControl("/duration", "Wait for"),
			steptype.StepControl("/next", "When the time is up, go to"),
		},
		WaysOut:    []steptype.WayOut{{Path: "/next", Exit: string(workerguard.ExitNext), Label: "When the time is up", Required: true}},
		Reads:      func(*def.Step) steptype.Reads { return steptype.Reads{} },
		Directive:  directive,
		Kinds:      []workerguard.Kind{workerguard.KindTimer},
		Suspension: steptype.Held,
	}
}

func directive(s *def.Step, ids steptype.IDs) (workerguard.Directive, error) {
	d, err := steptype.NewDirective(workerguard.KindTimer, s, ids)
	if err != nil {
		return workerguard.Directive{}, err
	}
	if d.Next, err = ids(s.Next); err != nil {
		return workerguard.Directive{}, err
	}
	return d, nil
}
