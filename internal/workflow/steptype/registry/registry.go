// Package registry is the list of workflow step types (ADR-024 D13). The
// engine, publish and the builder's screens all read it.
package registry

import (
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/ai"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/branch"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/end"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/timer"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/updaterecord"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/waitsignal"
)

// All returns every step type, in the order the builder shows them. It is a
// list and not a map, because map order is random and would break replay.
func All() []steptype.Type {
	return []steptype.Type{condition.Type(), branch.Type(), timer.Type(), waitsignal.Type(), updaterecord.Type(),
		ai.Classify(), ai.Decide(), ai.Draft(), ai.Agent(), end.Type()}
}

// ByName returns the step type called name.
func ByName(name def.StepType) (steptype.Type, bool) {
	for _, t := range All() {
		if t.Name == name {
			return t, true
		}
	}
	return steptype.Type{}, false
}
