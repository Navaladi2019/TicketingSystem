package metadata

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// Validate checks a record against the schema, with format assertion on. It
// returns one FieldError per failure, sorted by path then code, or nil when
// the record is valid. Of more than MaxFieldErrors it returns the first. A
// record that takes more than maxWork to check gets the one error with path ""
// and code "schema", even if nothing in it is wrong.
//
// data must hold JSON values as encoding/json decodes them (map[string]any,
// []any, string, bool, nil, float64 or json.Number); any other Go type fails
// with code "type". On a type with categories it checks
// the shared fields and those of the record's category (ADR-015 D4): a field
// of another category gives not_in_category and no other error. It does not
// report a field the category requires and the record lacks.
func (c *Compiled) Validate(data map[string]any) []FieldError {
	if data == nil {
		data = map[string]any{}
	}
	sch := c.schema
	var out []FieldError
	if c.categories != nil {
		var err error
		if sch, data, out, err = c.categories.forRecord(c.schema, c.CategoryOf(data), data); err != nil {
			return []FieldError{notChecked()}
		}
	}
	if sch.tooMuchWork(data) {
		return []FieldError{notChecked()}
	}
	list := fieldErrors(nil)
	for _, e := range out {
		list.add(e)
	}
	if err := sch.validate(data); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			return []FieldError{notChecked()}
		}
		collectFieldErrors(ve, &list)
	}
	return list
}

// MaxFieldErrors is the most problems a refused record is reported with.
const MaxFieldErrors = 100

// notChecked is the only problem of a record that can't be checked.
func notChecked() FieldError { return FieldError{Path: "", Code: "schema"} }

// AddFieldError adds e to list, which Validate returned, and keeps it as
// Validate does: sorted, without repeats, the first MaxFieldErrors, and
// unchanged when the record could not be checked. It may change list.
func AddFieldError(list []FieldError, e FieldError) []FieldError {
	if len(list) == 1 && list[0] == notChecked() {
		return list
	}
	(*fieldErrors)(&list).add(e)
	return list
}

// fieldErrors are at most MaxFieldErrors, sorted by path then code.
type fieldErrors []FieldError

func (l *fieldErrors) add(e FieldError) {
	i, found := slices.BinarySearchFunc(*l, e, func(a, b FieldError) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Code, b.Code))
	})
	if found || i == MaxFieldErrors {
		return
	}
	if len(*l) == MaxFieldErrors {
		*l = (*l)[:MaxFieldErrors-1]
	}
	*l = slices.Insert(*l, i, e)
}

// collectFieldErrors adds one FieldError per leaf of the error tree. The
// inner nodes (allOf, $ref, the root) only group their causes.
func collectFieldErrors(e *jsonschema.ValidationError, out *fieldErrors) {
	if len(e.Causes) > 0 {
		for _, cause := range e.Causes {
			collectFieldErrors(cause, out)
		}
		return
	}
	at := func(extra ...string) string {
		return pointer(append(slices.Clone(e.InstanceLocation), extra...)...)
	}
	switch k := e.ErrorKind.(type) {
	case *kind.Required:
		for _, m := range k.Missing {
			out.add(FieldError{Path: at(m), Code: "required"})
		}
	case *kind.DependentRequired:
		for _, m := range k.Missing {
			out.add(FieldError{Path: at(m), Code: "dependentRequired"})
		}
	case *kind.AdditionalProperties:
		for _, p := range k.Properties {
			out.add(FieldError{Path: at(p), Code: "additionalProperties"})
		}
	case *kind.FalseSchema:
		out.add(FieldError{Path: at(), Code: "false"})
	case *kind.InvalidJsonValue:
		out.add(FieldError{Path: at(), Code: "type"})
	case *kind.Format:
		code := "format"
		switch {
		case errors.Is(k.Err, errNotInteger):
			code = "type"
		case errors.Is(k.Err, errNotConst):
			code = "const"
		case errors.Is(k.Err, errNotInEnum):
			code = "enum"
		}
		out.add(FieldError{Path: at(), Code: code})
	default:
		code := "schema"
		if kp := e.ErrorKind.KeywordPath(); len(kp) > 0 {
			code = kp[0]
		}
		out.add(FieldError{Path: at(), Code: code})
	}
}

// ApplyDefaults returns a copy of data with each missing top-level property
// that has a default set to it. A key that is present, even with a null
// value, is never overwritten, and data itself is never changed. Default
// numbers come back as json.Number. Nested defaults do not exist in v1:
// Compile refuses them.
func (c *Compiled) ApplyDefaults(data map[string]any) map[string]any {
	out := make(map[string]any, len(data)+len(c.defaults))
	maps.Copy(out, data)
	for name, raw := range c.defaults {
		if _, present := out[name]; present {
			continue
		}
		out[name] = decodeValue(raw)
	}
	return out
}

// decodeValue decodes JSON that Compile produced with json.Marshal, so it
// cannot fail; numbers stay exact as json.Number.
func decodeValue(raw json.RawMessage) any {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	_ = dec.Decode(&v) // Compile marshalled raw itself, so it is valid JSON
	return v
}

// UniqueFields returns the top-level properties marked "x-nava-unique": true,
// sorted.
func (c *Compiled) UniqueFields() []string {
	return slices.Clone(c.unique)
}

// ImmutableProperties returns the top-level properties marked
// "x-nava-immutable": true, sorted (P6-13).
func (c *Compiled) ImmutableProperties() []string {
	return slices.Clone(c.immutable)
}

// RequiredProperties returns the schema's top-level "required" properties,
// sorted: the ones every create must send (ADR-005 §3.4 rule 1).
func (c *Compiled) RequiredProperties() []string {
	req, _ := c.doc["required"].([]any)
	out := make([]string, 0, len(req))
	for _, v := range req {
		if name, ok := v.(string); ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// PropertyEnum returns a copy of the top-level property's "enum" values
// (numbers as json.Number), and false when the property does not exist or
// has no enum (ADR-005 §3.4 rule 3).
func (c *Compiled) PropertyEnum(name string) ([]any, bool) {
	props, _ := c.doc["properties"].(map[string]any)
	p, _ := props[name].(map[string]any)
	enum, ok := p["enum"].([]any)
	if !ok {
		return nil, false
	}
	return slices.Clone(enum), true
}

// SecretProperties returns the top-level properties marked "x-nava-secret":
// true or "writeOnly": true, sorted. Compile allows the markers nowhere else
// (ADR-004 R6; decision 2026-11-03, secret markers top-level only), so a
// record payload's secret pointers are exactly "/<name>" for each.
func (c *Compiled) SecretProperties() []string {
	props, _ := c.doc["properties"].(map[string]any)
	var out []string
	for name, v := range props {
		p, _ := v.(map[string]any)
		secret, _ := p["x-nava-secret"].(bool)
		wo, _ := p["writeOnly"].(bool)
		if secret || wo {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// NumberPrefix returns the definition's record number prefix.
func (c *Compiled) NumberPrefix() string { return c.numberPrefix }

// NumberingMode returns the type's numbering mode (D-3-9): NumberingGaps
// unless the definition set NumberingGapless.
func (c *Compiled) NumberingMode() NumberingMode { return c.numberingMode }

// FixedColumns returns a copy of the mapping from top-level property to the
// fixed column that stores it (one of the Column constants).
func (c *Compiled) FixedColumns() map[string]string { return maps.Clone(c.fixedColumns) }

// StateProperty returns the top-level property mapped to ColumnState. Compile
// guarantees there is exactly one.
func (c *Compiled) StateProperty() string {
	for name, col := range c.fixedColumns {
		if col == ColumnState {
			return name
		}
	}
	return ""
}

// InitialState returns the state model's initial state.
func (c *Compiled) InitialState() string { return c.states.Initial }

// AllowsTransition reports whether the state model lists a transition from
// one state to another. Staying in the same state is not a transition, and
// this reports it only if the model lists it.
func (c *Compiled) AllowsTransition(from, to string) bool {
	return slices.ContainsFunc(c.states.Transitions, func(t Transition) bool { return t.From == from && t.To == to })
}

// TransitionsFrom returns the state model's edges out of from, in declared
// order, with copies of their labels. The caller decides which of them a
// principal may take.
func (c *Compiled) TransitionsFrom(from string) []Transition {
	var out []Transition
	for _, t := range c.states.Transitions {
		if t.From == from {
			t.Label = maps.Clone(t.Label)
			out = append(out, t)
		}
	}
	return out
}

// States returns a copy of the state model's states.
func (c *Compiled) States() []string { return slices.Clone(c.states.States) }

// DefaultKeys returns the top-level properties that have a default, sorted
// (ADR-009 D1: the keys a schema backfill writes).
func (c *Compiled) DefaultKeys() []string {
	keys := make([]string, 0, len(c.defaults))
	for k := range c.defaults {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// PropertyTypes returns each top-level property's, and each category field's, JSON Schema "type" when it
// is a single string ("" otherwise, e.g. a union or none). The list route
// builds its filter and masked-field checks from these names only (TICK-619).
func (c *Compiled) PropertyTypes() map[string]string {
	props := c.allProperties()
	out := make(map[string]string, len(props))
	for name, v := range props {
		p, _ := v.(map[string]any)
		t, _ := p["type"].(string)
		out[name] = t
	}
	return out
}

// AcceptsEmptyText reports whether the schema of the property name, shared or a
// category's, accepts "". Keywords outside the property's own schema, such as
// a root "if", do not count: they depend on the rest of the record. A name the
// type lacks gives false, and so does one that takes more than emptyTextWork to
// check.
func (c *Compiled) AcceptsEmptyText(name string) (bool, error) {
	owner := c.schema
	_, ok := owner.schema.Properties[name]
	if !ok && c.categories != nil {
		// Categories that share a field define it alike (ADR-015 D2).
		for _, key := range c.categories.keys {
			cat := c.categories.items[key]
			if _, has := cat.props[name]; !has {
				continue
			}
			merged, err := cat.schema()
			if err != nil {
				return false, fmt.Errorf("metadata: compile category schema: %w", err)
			}
			owner = merged
			_, ok = owner.schema.Properties[name]
			break
		}
	}
	if !ok || owner.plan.properties[name].work("", 0, emptyTextWork) > emptyTextWork {
		return false, nil
	}
	return owner.schema.Properties[name].Validate("") == nil, nil
}
