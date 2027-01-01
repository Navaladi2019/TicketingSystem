// Package steptype describes a workflow step type in one value, Type (ADR-024
// D13): its schema, form and ways out for the builder, the fields its decision
// reads, its decision or its instruction for the engine, and what the worker
// guard and a suspension need to know about it.
//
// Each step type has a package of its own below this one, and
// steptype/registry lists them. None of them imports internal/workflow/interp
// or a database package, reads the clock or ranges over a map
// (registry/arch_test.go).
package steptype

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// Suspension says what a step of the type does while its tenant is suspended
// (ADR-016 D6). The zero value is no answer, which registry's test refuses.
type Suspension string

// The two answers.
const (
	Held   Suspension = "held"
	Exempt Suspension = "exempt"
)

// Type is everything the platform knows about one step type. A type has
// either a Decision or a Directive.
type Type struct {
	Name def.StepType
	// Label and Description are the texts of the "Add step" menu.
	Label, Description string
	// Publishable false keeps the type out of GET /workflow-step-types and
	// out of publish.
	Publishable bool

	// Defaults is what a new step of the type starts with, a JSON object.
	Defaults json.RawMessage
	Form     []Control
	WaysOut  []WayOut
	// ReadOnlyIf lists JSON pointers into the step. If the step has one of
	// them, the client shows the step read-only and keeps it as it is.
	ReadOnlyIf []string

	// Reads is what a step's way out depends on, and what decides whether its
	// action runs at all. A reader who may not see all of it may not see which
	// way a run went, nor what the step started; a type without Reads counts
	// as hidden (internal/workflow/visibility).
	Reads func(s *def.Step) Reads
	// Decision (condition, branch) picks the key of the next step. It is a
	// pure function of the step, the record and, for a condition on a policy or
	// on applied, the answer to that. Call it through Decide.
	Decision func(s *def.Step, record map[string]any, answer bool) string
	// Directive (every other type) builds the engine's instruction for a step.
	// Every value comes from the definition, never from a record.
	Directive func(s *def.Step, ids IDs) (workerguard.Directive, error)

	// Kinds are the kinds of instruction Directive may return.
	Kinds []workerguard.Kind
	// Suspension: held or exempt while the tenant is suspended.
	Suspension Suspension
}

// IDs returns the id a definition version assigned to a step key or to a
// def.SignalKey, or the error to refuse the step with.
type IDs func(key string) (*uuid.UUID, error)

// Decide runs Decision on the part of record that Reads lists, and nothing
// else, so a field that is read but not listed is never found.
func (t Type) Decide(s *def.Step, record map[string]any, answer bool) string {
	return t.Decision(s, t.Reads(s).Of(record), answer)
}

// NewDirective is the instruction of kind for s, with the step's id and wait
// and no way out yet.
func NewDirective(kind workerguard.Kind, s *def.Step, ids IDs) (workerguard.Directive, error) {
	id, err := ids(s.Key)
	if err != nil {
		return workerguard.Directive{}, err
	}
	return workerguard.Directive{Kind: kind, Step: *id, WaitSeconds: s.WaitSeconds()}, nil
}
