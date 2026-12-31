package steptype

import (
	"encoding/json"
	"fmt"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// ControlKind is the kind of a form control. The list is fixed: a client that
// meets a kind it does not know shows the step read-only.
type ControlKind string

// The controls.
const (
	// ControlRecordField edits a JSON pointer to a field of the trigger's
	// record type.
	ControlRecordField ControlKind = "record_field"
	// ControlRecordValue edits a literal for the field at FieldPath, or a list
	// of them while ManyIf holds.
	ControlRecordValue ControlKind = "record_value"
	// ControlFieldValues edits an object from field to literal.
	ControlFieldValues ControlKind = "field_values"
	// ControlChoice edits one of Options.
	ControlChoice ControlKind = "choice"
	// ControlDuration edits an ISO 8601 duration.
	ControlDuration ControlKind = "duration"
	// ControlKey edits a text that matches Pattern.
	ControlKey ControlKind = "key"
	// ControlResult edits a result key; its label is in the version's
	// result_labels.
	ControlResult ControlKind = "result"
	// ControlStep edits the key of another step.
	ControlStep ControlKind = "step"
	// ControlList edits a repeated group of Items.
	ControlList ControlKind = "list"
)

// Control is one control of a step's form. Path is a JSON pointer into the
// step or, inside Items, into the item.
type Control struct {
	Control  ControlKind `json:"control"`
	Path     string      `json:"path"`
	Label    string      `json:"label"`
	Help     string      `json:"help,omitempty"`
	Required bool        `json:"required,omitempty"`

	Options []Option `json:"options,omitempty"` // choice

	FieldPath string  `json:"field_path,omitempty"` // record_value
	ManyIf    *ManyIf `json:"many_if,omitempty"`    // record_value

	Pattern string `json:"pattern,omitempty"` // key, result

	MinSeconds int `json:"min_seconds,omitempty"` // duration
	MaxSeconds int `json:"max_seconds,omitempty"` // duration

	ItemLabel string    `json:"item_label,omitempty"` // list
	AddLabel  string    `json:"add_label,omitempty"`  // list, field_values
	Min       int       `json:"min,omitempty"`        // list, field_values
	Max       int       `json:"max,omitempty"`        // list, field_values
	Items     []Control `json:"items,omitempty"`      // list
}

// Option is one value of a choice.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ManyIf holds when the value at Path equals Equals.
type ManyIf struct {
	Path   string `json:"path"`
	Equals string `json:"equals"`
}

// WayOut is one way out of a step. Path is the pointer of the edge in the
// step, with * for every item of a list; Exit is the word the run view uses.
type WayOut struct {
	Path     string `json:"path"`
	Exit     string `json:"exit"`
	Label    string `json:"label"`
	Required bool   `json:"required,omitempty"`
}

// Description is what the builder gets to know about a step type, as
// GET /workflow-step-types serves it.
type Description struct {
	Type        def.StepType    `json:"type"`
	Label       string          `json:"label"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Defaults    json.RawMessage `json:"defaults"`
	WaysOut     []WayOut        `json:"ways_out"`
	Form        []Control       `json:"form"`
	ReadOnlyIf  []string        `json:"read_only_if"`
}

// Describe returns the type's Description. The schema is the one in
// internal/workflow/def/schema.json. No list in it is null.
func (t Type) Describe() (Description, error) {
	schema, err := def.StepSchema(t.Name)
	if err != nil {
		return Description{}, fmt.Errorf("steptype: %w", err)
	}
	return Description{
		Type: t.Name, Label: t.Label, Description: t.Description,
		Schema: schema, Defaults: t.Defaults,
		WaysOut:    append([]WayOut{}, t.WaysOut...),
		Form:       append([]Control{}, t.Form...),
		ReadOnlyIf: append([]string{}, t.ReadOnlyIf...),
	}, nil
}

// StepControl is the control for a required edge of the step.
func StepControl(path, label string) Control {
	return Control{Control: ControlStep, Path: path, Label: label, Required: true}
}

// Comparison is the three controls of a comparison of a record field with a
// literal: /field, /op and /value.
func Comparison() []Control {
	return []Control{
		{Control: ControlRecordField, Path: "/field", Label: "Field", Required: true},
		{Control: ControlChoice, Path: "/op", Label: "Operator", Required: true, Options: []Option{
			{Value: string(def.OpEq), Label: "equals"},
			{Value: string(def.OpNe), Label: "does not equal"},
			{Value: string(def.OpIn), Label: "is one of"},
		}},
		{Control: ControlRecordValue, Path: "/value", Label: "Value", FieldPath: "/field",
			ManyIf: &ManyIf{Path: "/op", Equals: string(def.OpIn)}, Required: true},
	}
}

// DurationControl is the control for a required wait.
func DurationControl(path, label string) Control {
	return Control{Control: ControlDuration, Path: path, Label: label, Help: "Between 1 second and 30 days", Required: true,
		MinSeconds: def.MinWaitSeconds, MaxSeconds: def.MaxWaitSeconds}
}

// KeyPattern is the shape of an event name and of a result key
// ($defs/key in schema.json).
const KeyPattern = "^[a-z][a-z0-9_]{0,39}$"
