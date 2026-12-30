package metadata

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
)

// The jsonschema library reads both numbers again, in time quadratic in their
// length, each time it compares a value with one of an enum or with a const
// (TICK-1953). compileSchema therefore takes both keywords out of the compiled
// schema and compares in their place, with the allowed values read once.

// Why a value is refused. collectFieldErrors turns them into their codes.
var (
	errNotConst  = errors.New("metadata: value is not the const")
	errNotInEnum = errors.New("metadata: value is not in the enum")
)

// compileSchema is c.Compile, with every const and enum of the schema compared
// by allowedValues.
func compileSchema(c *jsonschema.Compiler, url string) (*jsonschema.Schema, error) {
	sch, err := c.Compile(url)
	if err != nil {
		return nil, err
	}
	replaceComparisons(sch, map[*jsonschema.Schema]bool{})
	return sch, nil
}

// replaceComparisons moves the const and enum of s, and of every schema below
// it, into its format check. The library checks a format right after them and,
// as with them, stops at the first that fails: so a value gets the same
// problems as before.
func replaceComparisons(s *jsonschema.Schema, seen map[*jsonschema.Schema]bool) {
	if s == nil || seen[s] {
		return
	}
	seen[s] = true
	if s.Const != nil || s.Enum != nil {
		s.Format = comparingFormat(s)
		s.Const, s.Enum = nil, nil
	}
	for _, sub := range subschemas(s) {
		replaceComparisons(sub, seen)
	}
}

// comparingFormat is a format that checks s's const, its enum and then its
// own format.
func comparingFormat(s *jsonschema.Schema) *jsonschema.Format {
	var fixed, enum *allowedValues
	if s.Const != nil {
		fixed = newAllowedValues([]any{*s.Const})
	}
	if s.Enum != nil {
		enum = newAllowedValues(s.Enum.Values)
	}
	next := s.Format
	f := &jsonschema.Format{Validate: func(v any) error {
		switch {
		case fixed != nil && !fixed.contains(v):
			return errNotConst
		case enum != nil && !enum.contains(v):
			return errNotInEnum
		case next != nil:
			return next.Validate(v)
		}
		return nil
	}}
	if next != nil {
		f.Name = next.Name
	}
	return f
}

// subschemas are the schemas directly below s, for every keyword of draft
// 2020-12, the only draft a definition may use.
func subschemas(s *jsonschema.Schema) []*jsonschema.Schema {
	out := []*jsonschema.Schema{
		s.Ref, s.Not, s.If, s.Then, s.Else, s.PropertyNames, s.UnevaluatedProperties,
		s.Contains, s.Items2020, s.UnevaluatedItems, s.ContentSchema,
	}
	if s.DynamicRef != nil {
		out = append(out, s.DynamicRef.Ref)
	}
	if additional, ok := s.AdditionalProperties.(*jsonschema.Schema); ok {
		out = append(out, additional)
	}
	for _, list := range [][]*jsonschema.Schema{s.AllOf, s.AnyOf, s.OneOf, s.PrefixItems} {
		out = append(out, list...)
	}
	for _, byName := range []map[string]*jsonschema.Schema{s.Properties, s.DependentSchemas} {
		for _, sub := range byName {
			out = append(out, sub)
		}
	}
	for _, sub := range s.PatternProperties {
		out = append(out, sub)
	}
	return out
}

// allowedValues are the values of an enum or a const, as comparableValue gives
// them.
type allowedValues struct {
	scalars    map[any]bool
	hasNumber  bool  // whether a scalar is a number
	containers []any // arrays and objects
}

func newAllowedValues(values []any) *allowedValues {
	a := &allowedValues{scalars: map[any]bool{}}
	for _, v := range values {
		if isContainer(v) {
			a.containers = append(a.containers, comparableValue(v))
		} else {
			a.scalars[comparableValue(v)] = true
			a.hasNumber = a.hasNumber || isNumber(v)
		}
	}
	return a
}

// contains reads the numbers of v only when an allowed value has v's shape,
// and then each once, however many values are allowed.
func (a *allowedValues) contains(v any) bool {
	if !isContainer(v) {
		return (a.hasNumber || !isNumber(v)) && a.scalars[comparableValue(v)]
	}
	if !slices.ContainsFunc(a.containers, func(want any) bool { return sameShape(v, want) }) {
		return false
	}
	got := comparableValue(v)
	return slices.ContainsFunc(a.containers, func(want any) bool { return sameValue(got, want) })
}

// sameShape reports whether v could equal want, a value comparableValue
// returned, if every number in v had the right value. It takes no longer than
// want is large, so a long v costs nothing.
func sameShape(v, want any) bool {
	switch v := v.(type) {
	case []any:
		want, ok := want.([]any)
		if !ok || len(v) != len(want) {
			return false
		}
		for i := range v {
			if !sameShape(v[i], want[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		want, ok := want.(map[string]any)
		if !ok || len(v) != len(want) {
			return false
		}
		for name, item := range v {
			other, ok := want[name]
			if !ok || !sameShape(item, other) {
				return false
			}
		}
		return true
	case nil, bool, string:
		return !isContainer(want) && v == want
	default: // a number
		return isNumber(want)
	}
}

// isNumber reports whether v, a JSON value or one comparableValue returned, is
// a number.
func isNumber(v any) bool {
	switch v.(type) {
	case nil, bool, string, []any, map[string]any:
		return false
	}
	return true
}

func isContainer(v any) bool {
	switch v.(type) {
	case []any, map[string]any:
		return true
	}
	return false
}

// comparableValue is v with each number replaced by its jsonnum.Number, so that
// equal scalars are ==. A number that can't be read becomes NaN, which equals
// nothing, itself included.
func comparableValue(v any) any {
	switch v := v.(type) {
	case nil, bool, string:
		return v
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = comparableValue(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, item := range v {
			out[name] = comparableValue(item)
		}
		return out
	case json.Number:
		return readNumber(string(v))
	default: // a Go number: the library has refused every other type
		return readNumber(fmt.Sprint(v))
	}
}

func readNumber(s string) any {
	if n, ok := jsonnum.Parse(s); ok {
		return n
	}
	return math.NaN()
}

// sameValue compares two values comparableValue returned.
func sameValue(a, b any) bool {
	switch a := a.(type) {
	case []any:
		b, ok := b.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !sameValue(a[i], b[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		b, ok := b.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for name, item := range a {
			other, ok := b[name]
			if !ok || !sameValue(item, other) {
				return false
			}
		}
		return true
	}
	return !isContainer(b) && a == b
}
