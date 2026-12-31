// Package updaterecord is the update_record step type (ADR-024 D13).
package updaterecord

import (
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// Type describes the update_record step type.
func Type() steptype.Type {
	return steptype.Type{
		Name: def.TypeUpdateRecord, Label: "Update record", Description: "Change fields on the record",
		Publishable: true,
		Defaults:    json.RawMessage(`{}`),
		Form: []steptype.Control{
			{Control: steptype.ControlFieldValues, Path: "/set", Label: "Fields to set", AddLabel: "Add field", Min: 1, Max: 100, Required: true},
			steptype.StepControl("/next", "Next, go to"),
			{Control: steptype.ControlStep, Path: "/on_rejected", Label: "If the change is refused, go to", Help: "If this isn't set, a refused change fails the run."},
		},
		WaysOut: []steptype.WayOut{
			{Path: "/next", Exit: string(workerguard.ExitNext), Label: "Next", Required: true},
			{Path: "/on_rejected", Exit: string(workerguard.ExitOnRejected), Label: "If the change is refused"},
		},
		Reads:      reads,
		Directive:  directive,
		Kinds:      []workerguard.Kind{workerguard.KindUpdateRecord, workerguard.KindApply},
		Suspension: steptype.Held,
	}
}

// reads: validation reads the whole record, so with on_rejected the way out can
// depend on any field.
func reads(s *def.Step) steptype.Reads {
	return steptype.Reads{AllFields: s.OnRejected != ""}
}

// directive is apply for a step with on_rejected: ApplyStep then answers where
// the run goes on. A step without it keeps update_record, so running workflows
// and recorded histories do not change (ADR-024 D14).
func directive(s *def.Step, ids steptype.IDs) (workerguard.Directive, error) {
	if s.OnRejected != "" {
		return steptype.NewDirective(workerguard.KindApply, s, ids)
	}
	d, err := steptype.NewDirective(workerguard.KindUpdateRecord, s, ids)
	if err != nil {
		return workerguard.Directive{}, err
	}
	if d.Next, err = ids(s.Next); err != nil {
		return workerguard.Directive{}, err
	}
	return d, nil
}
