// Package waitsignal is the wait_signal step type (ADR-024 D13).
package waitsignal

import (
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// Type describes the wait_signal step type.
func Type() steptype.Type {
	return steptype.Type{
		Name: def.TypeWaitSignal, Label: "Wait for an event", Description: "Wait until something happens",
		Publishable: true,
		Defaults:    json.RawMessage(`{"timeout": "P1D"}`),
		Form: []steptype.Control{
			{Control: steptype.ControlKey, Path: "/name", Label: "Event name", Pattern: steptype.KeyPattern, Required: true},
			steptype.DurationControl("/timeout", "Time limit"),
			steptype.StepControl("/next", "When the event arrives, go to"),
			steptype.StepControl("/on_timeout", "When the time is up, go to"),
		},
		WaysOut: []steptype.WayOut{
			{Path: "/next", Exit: string(workerguard.ExitNext), Label: "When the event arrives", Required: true},
			{Path: "/on_timeout", Exit: string(workerguard.ExitOnTimeout), Label: "When the time is up", Required: true},
		},
		Reads:      func(*def.Step) steptype.Reads { return steptype.Reads{} },
		Directive:  directive,
		Kinds:      []workerguard.Kind{workerguard.KindWaitSignal},
		Suspension: steptype.Held,
	}
}

func directive(s *def.Step, ids steptype.IDs) (workerguard.Directive, error) {
	d, err := steptype.NewDirective(workerguard.KindWaitSignal, s, ids)
	if err != nil {
		return workerguard.Directive{}, err
	}
	if d.Next, err = ids(s.Next); err != nil {
		return workerguard.Directive{}, err
	}
	if d.OnTimeout, err = ids(s.OnTimeout); err != nil {
		return workerguard.Directive{}, err
	}
	if d.Signal, err = ids(def.SignalKey(s.Name)); err != nil {
		return workerguard.Directive{}, err
	}
	return d, nil
}
