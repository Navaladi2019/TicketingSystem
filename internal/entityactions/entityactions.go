// Package entityactions reads, checks and evaluates a record type's document
// of named actions, format "nava.actions/v1" (ADR-019-A3). The format, every
// rule and the meaning of each condition are in
// docs/architecture/entity-actions.md.
//
// It is pure Go: it never queries. Publish calls Parse, looks up what
// Document.References names, and calls Document.Check. Running an action calls
// Action.ValidateInputs, looks up Action.InputReferences and Action.Pairs, and
// calls Action.Evaluate and Action.Patch. Both ask Action.HiddenFields whether
// the criteria read a field the caller may not see (A3-8). Running calls Parse
// on the stored bytes but never Check, so a check added later to Check can't
// stop an action that is already published.
//
// Every problem is an RFC 6901 pointer and a rule, never a value.
package entityactions

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
)

// Format is the only accepted value of a document's "format".
const Format = "nava.actions/v1"

// Limits of a document (A3-14) and of its parts. Raising one is compatible,
// lowering one is not.
const (
	MaxBytes       = 262_144 // as received
	MaxActions     = 50
	MaxInputs      = 20 // per action
	MaxEdits       = 20 // per action
	MaxSideEffects = 5  // per action

	MaxTitle       = 120  // characters
	MaxDescription = 1000 // characters
	MaxEnum        = 25   // values

	// MaxNesting is the most levels of objects and arrays in a document; the
	// document itself is level 1.
	MaxNesting = 64
	// MaxName is the longest member name, in bytes.
	MaxName = 128
	// MaxParamsPointers is the most bytes that the RFC 6901 pointers of all
	// values in the params of one action may have together, each from params on.
	// A compiled schema keeps its pointer, and compiling one searches those
	// before it, so this limits the memory and the time a document takes.
	MaxParamsPointers = 65_536
	// MaxInputPointers is the same for the values given as a run's inputs, each
	// pointer from "/inputs" on. It limits how many values are compared with
	// an enum, and the pointers that a refusal builds.
	MaxInputPointers = 65_536
	// MaxNumber is the most characters, and MaxExponent the largest exponent
	// either way, of a number in an enum, minimum or maximum and of one given
	// as an input. For each comparison the schema library reads both numbers
	// again as exact fractions. A float64 needs at most 24 characters.
	MaxNumber   = 32
	MaxExponent = 32
	// MaxProblems is the most problems one call returns.
	MaxProblems = 100
)

// Rules of a document's problems.
const (
	RuleInvalid                = condition.RuleInvalid
	RuleRequired               = condition.RuleRequired
	RuleUnknownMember          = condition.RuleUnknownMember
	RuleUnsupportedKeyword     = "unsupported_keyword"
	RuleUnknownCondition       = condition.RuleUnknownCondition
	RuleDuplicateKey           = "duplicate_key"
	RuleNulCharacter           = "nul_character"
	RuleLimitExceeded          = "limit_exceeded"
	RuleEmpty                  = "empty"
	RuleDuplicateField         = "duplicate_field"
	RuleDuplicateWorkflow      = "duplicate_workflow"
	RuleInputDefault           = "input_default"
	RuleRequiredReferenceInput = "required_reference_input"
	RuleInputFieldComparison   = condition.RuleInputFieldComparison
	RuleConditionNotAllowed    = condition.RuleConditionNotAllowed
	RuleNotAvailable           = condition.RuleNotAvailable
	RuleUnknownInput           = "unknown_input"

	// Document.Check's.
	RuleUnknownField     = "unknown_field"
	RuleSecretField      = "secret_field"
	RuleUnknownState     = "unknown_state"
	RuleInvalidValue     = "invalid_value"
	RuleUnknownReference = "unknown_reference"
	RuleUnknownWorkflow  = "unknown_workflow"
	RuleNullComparison   = condition.RuleNullComparison
)

// Rules of Action.ValidateInputs' problems, beside RuleUnknownInput,
// RuleRequired and RuleLimitExceeded.
const (
	RuleType   = "type"
	RuleEnum   = "enum"
	RuleFormat = "format"
	RuleLength = "length" // of a string
	RuleRange  = "range"  // of a number
	RuleItems  = "items"  // the count of an array
)

// RefKind is what an input's x-nava-ref says the input names.
type RefKind string

// Reference kinds.
const (
	RefGroup     RefKind = "group"
	RefPrincipal RefKind = "principal"
)

// Problem is one refused position. Pointer is an RFC 6901 pointer into the
// document, or for input values "/inputs/<name>" or below.
type Problem struct {
	Pointer string
	Rule    string
}

// Document is one record type's actions, by key.
type Document struct {
	Actions map[string]*Action
}

// Action is one named change. It is read-only once parsed, and safe for
// concurrent use.
type Action struct {
	Key         string
	Title       string
	Description string
	// Params is the JSON Schema of the inputs, as written.
	Params json.RawMessage
	// Inputs are the declared inputs, sorted by name.
	Inputs []Input
	// Criteria is nil when the action has none.
	Criteria    *condition.Node
	Edits       []Edit
	SideEffects []StartWorkflow

	schema *jsonschema.Schema
}

// Input is one declared input.
type Input struct {
	Name     string
	Required bool
	// Ref is "" for an input that names no person or team.
	Ref RefKind

	enum []json.RawMessage
	uuid bool // type string, format uuid: letter case has no meaning
}

// lowerID returns an id in the lower case that records hold it in, and any
// other text unchanged.
func lowerID(s string) string {
	if id, ok := condition.ParseID(s); ok {
		return id.String()
	}
	return s
}

// Edit sets Field to the input Param, or to the literal Value when Param is
// "". A literal null clears the field.
type Edit struct {
	Field string
	Param string
	Value json.RawMessage
}

// StartWorkflow is a side effect: start the workflow with this definition key.
type StartWorkflow struct {
	Workflow string
}

// References is what a document names outside itself, each list sorted and
// without duplicates.
type References struct {
	Groups     []uuid.UUID
	Principals []uuid.UUID
	Workflows  []string
}

// Known is what the caller found of a document's References. An id that is
// unknown and one of another tenant are both simply absent.
type Known struct {
	Groups     map[uuid.UUID]bool
	Principals map[uuid.UUID]bool
	// Workflows holds the keys of this tenant's workflows of this record type.
	Workflows map[string]bool
}

// Inputs are input values that ValidateInputs accepted for one action. The
// zero Inputs is "none given".
type Inputs struct {
	values map[string]any
}

// InputReference is an id given to an x-nava-ref input.
type InputReference struct {
	Input string
	Kind  RefKind
	ID    uuid.UUID
}

// Facts is what an action's criteria are evaluated from, beside its inputs.
type Facts struct {
	// Record is the decoded record, unmasked, with each fixed column under
	// its field's name.
	Record map[string]any
	// Hidden are the fields the caller's effective mask hides, category masks
	// included (A3-8). Nil for a workflow, which has no mask.
	Hidden []string
	// Caller and Groups are the caller's own id and teams.
	Caller uuid.UUID
	Groups []uuid.UUID
	// Members holds the Action.Pairs that are true: the team exists, and the
	// person has a row in it and is neither removed nor disabled (A3-9).
	Members map[condition.Pair]bool
}

// problems keeps the first MaxProblems in order, without duplicates, so a
// document with a great many holds no more than that in memory.
type problems struct {
	list []Problem
	seen int // how often add was called
}

func (p *problems) add(pointer, rule string) {
	p.seen++
	at := Problem{pointer, rule}
	i, dup := slices.BinarySearchFunc(p.list, at, func(a, b Problem) int {
		return cmp.Or(strings.Compare(a.Pointer, b.Pointer), strings.Compare(a.Rule, b.Rule))
	})
	if dup || i == MaxProblems {
		return
	}
	p.list = slices.Insert(p.list, i, at)
	p.list = p.list[:min(len(p.list), MaxProblems)]
}

// beyond reports whether no problem at pointer or below it can be among the
// first MaxProblems any more: each sorts after the last one kept.
func (p *problems) beyond(pointer string) bool {
	return len(p.list) == MaxProblems && pointer > p.list[MaxProblems-1].Pointer
}

func escape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}
