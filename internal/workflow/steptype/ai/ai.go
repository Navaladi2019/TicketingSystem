// Package ai is the four AI step types: ai_classify, ai_decide, ai_draft and
// agent (ADR-012 D1). They differ in name only. This release runs them but
// publishes none: S40 turns agent on, the others wait for a design (ADR-012 D7,
// ADR-012-A3 P13).
package ai

import (
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

// Classify describes the ai_classify step type.
func Classify() steptype.Type {
	return describe(def.TypeAIClassify, "AI: classify", "Let AI sort the record into a category")
}

// Decide describes the ai_decide step type.
func Decide() steptype.Type {
	return describe(def.TypeAIDecide, "AI: decide", "Let AI choose between answers")
}

// Draft describes the ai_draft step type.
func Draft() steptype.Type {
	return describe(def.TypeAIDraft, "AI: draft", "Let AI write a text")
}

// Agent describes the agent step type.
func Agent() steptype.Type {
	return describe(def.TypeAgent, "AI agent", "Let an AI agent work on the record")
}

func describe(name def.StepType, label, description string) steptype.Type {
	approval := steptype.DurationControl("/approval_timeout", "Time to approve")
	approval.Required = false
	return steptype.Type{
		Name: name, Label: label, Description: description,
		Publishable: false,
		Defaults:    json.RawMessage(`{"autonomy": "suggest"}`),
		Form: []steptype.Control{
			approval,
			steptype.StepControl("/next", "When it is finished, go to"),
			steptype.StepControl("/on_rejected", "If a person rejects it, go to"),
			steptype.StepControl("/on_timeout", "If nobody approves in time, go to"),
			steptype.StepControl("/on_error", "If it fails, go to"),
		},
		WaysOut: []steptype.WayOut{
			{Path: "/next", Exit: string(workerguard.ExitNext), Label: "When it is finished", Required: true},
			{Path: "/on_rejected", Exit: string(workerguard.ExitOnRejected), Label: "If a person rejects it", Required: true},
			{Path: "/on_timeout", Exit: string(workerguard.ExitOnTimeout), Label: "If nobody approves in time", Required: true},
			{Path: "/on_error", Exit: string(workerguard.ExitOnError), Label: "If it fails", Required: true},
		},
		// No control edits these yet. S40 designs the form with the release that
		// publishes the type.
		ReadOnlyIf: []string{"/agent", "/autonomy", "/threshold", "/budget", "/apply"},
		// The agent reads every field of the record (ADR-012-A3 P11).
		Reads: func(*def.Step) steptype.Reads { return steptype.Reads{AllFields: true} },
		// The step alone: which way the run goes on is in agent_run, which the run
		// reads once the agent has ended.
		Directive: func(s *def.Step, ids steptype.IDs) (workerguard.Directive, error) {
			return steptype.NewDirective(workerguard.KindAgent, s, ids)
		},
		Kinds:      []workerguard.Kind{workerguard.KindAgent},
		Suspension: steptype.Held,
	}
}
