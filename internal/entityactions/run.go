package entityactions

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
)

// inputsPointer is where a problem of an input value points.
const inputsPointer = "/inputs"

// ValidateInputs checks values, as encoding/json decodes them, against every
// keyword of the action's params, format included. The Inputs it returns are
// empty when there is any problem. Problems point to "/inputs/<name>" or
// below and are ordered as Parse's are. Whether an id names someone of this
// tenant is the caller's check, on InputReferences.
func (a *Action) ValidateInputs(values map[string]any) (Inputs, []Problem) {
	if values == nil {
		values = map[string]any{}
	}
	var bad problems
	storableNumbers(values, inputsPointer, &bad)
	if len(bad.list) > 0 {
		return Inputs{}, bad.list // the library would expand such a number
	}
	if err := a.schema.Validate(values); err != nil {
		ve, ok := errors.AsType[*jsonschema.ValidationError](err)
		if !ok {
			bad.add(inputsPointer, RuleType) // not a JSON value
			return Inputs{}, bad.list
		}
		collect(ve, &bad)
	}
	if len(bad.list) > 0 {
		return Inputs{}, bad.list
	}
	return Inputs{values: maps.Clone(values)}, nil
}

// storableNumbers refuses every number storable refuses.
func storableNumbers(v any, at string, bad *problems) {
	switch v := v.(type) {
	case json.Number:
		if !storable(string(v)) {
			bad.add(at, RuleRange)
		}
	case []any:
		for i, x := range v {
			storableNumbers(x, at+"/"+strconv.Itoa(i), bad)
		}
	case map[string]any:
		for k, x := range v {
			storableNumbers(x, at+"/"+escape(k), bad)
		}
	}
}

// collect adds one problem per leaf of the library's error tree.
func collect(e *jsonschema.ValidationError, bad *problems) {
	if len(e.Causes) > 0 {
		for _, cause := range e.Causes {
			collect(cause, bad)
		}
		return
	}
	at := inputsPointer
	for _, token := range e.InstanceLocation {
		at += "/" + escape(token)
	}
	switch k := e.ErrorKind.(type) {
	case *kind.Required:
		for _, name := range k.Missing {
			bad.add(at+"/"+escape(name), RuleRequired)
		}
	case *kind.AdditionalProperties:
		for _, name := range k.Properties {
			bad.add(at+"/"+escape(name), RuleUnknownInput)
		}
	case *kind.Enum:
		bad.add(at, RuleEnum)
	case *kind.Format:
		bad.add(at, RuleFormat)
	case *kind.MinLength, *kind.MaxLength:
		bad.add(at, RuleLength)
	case *kind.Minimum, *kind.Maximum:
		bad.add(at, RuleRange)
	case *kind.MinItems, *kind.MaxItems:
		bad.add(at, RuleItems)
	default: // kind.Type, and a Go value that is no JSON value
		bad.add(at, RuleType)
	}
}

// InputReferences lists the ids given to x-nava-ref inputs, by input name.
// The caller checks that each is of this tenant.
func (a *Action) InputReferences(in Inputs) []InputReference {
	var out []InputReference
	for _, input := range a.Inputs {
		s, _ := in.values[input.Name].(string)
		if id, ok := condition.ParseID(s); ok && input.Ref != "" {
			out = append(out, InputReference{Input: input.Name, Kind: input.Ref, ID: id})
		}
	}
	return out
}

// Pairs lists the (person, team) pairs the criteria ask about, without
// duplicates. The caller looks them up and gives Evaluate those that hold.
func (a *Action) Pairs(in Inputs) []condition.Pair {
	pairs, _ := a.pairs(in)
	return pairs
}

// pairs is Pairs, and whether every in_group_param has its two ids.
func (a *Action) pairs(in Inputs) (out []condition.Pair, complete bool) {
	complete = true
	if a.Criteria == nil {
		return nil, true
	}
	a.Criteria.Leaves(func(_ string, leaf condition.Node) {
		if leaf.InGroupParam == nil {
			return
		}
		pair, ok := leaf.InGroupParam.Pair(in.values)
		if !ok {
			complete = false
		} else if !slices.Contains(out, pair) {
			out = append(out, pair)
		}
	})
	return out, complete
}

// Evaluate reports whether the action may run: no criterion reads a hidden
// field (A3-8), and the criteria hold. Hidden fields are compared first, by
// name. An action without criteria may always run.
//
// It is false, whatever the criteria say, when an in_group_param lacks an id.
// That happens only for Inputs of another action or of none, and a missing
// pair would otherwise satisfy a "not".
func (a *Action) Evaluate(in Inputs, f Facts) bool {
	if a.Criteria == nil {
		return true
	}
	if len(a.HiddenFields(f.Hidden)) > 0 {
		return false
	}
	if _, complete := a.pairs(in); !complete {
		return false
	}
	return a.Criteria.Eval(condition.Env{
		Record:  f.Record,
		Inputs:  in.values,
		Caller:  f.Caller,
		Groups:  f.Groups,
		Members: f.Members,
	})
}

// Patch is the JSON Merge Patch (RFC 7396) of the action's edits, for the
// write pipeline: nil clears a field. An edit whose optional input was not
// given is skipped, so the patch may be empty; it is never nil.
func (a *Action) Patch(in Inputs) map[string]any {
	out := map[string]any{}
	for _, e := range a.Edits {
		if e.Param == "" {
			out[e.Field] = decode(e.Value)
		} else if v, given := in.values[e.Param]; given {
			out[e.Field] = v
		}
	}
	return out
}

// decode decodes a literal Parse accepted, numbers exactly.
func decode(literal json.RawMessage) any {
	dec := json.NewDecoder(bytes.NewReader(literal))
	dec.UseNumber()
	var v any
	_ = dec.Decode(&v) // Parse accepted it
	return v
}
