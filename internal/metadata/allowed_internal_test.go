package metadata

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// No keyword hides a check that reads a number from documentCompiler: the whole
// compiled schema, walked by reflection, has none left. The library would
// misread what readLongNumbers writes.
func TestDocumentCompilerReplacesEveryNumberCheck(t *testing.T) {
	const each = 9
	const at = `{"type": "integer", "const": 1, "enum": [1, 2], "minimum": 1, "maximum": 2,
		"exclusiveMinimum": 0, "exclusiveMaximum": 3, "multipleOf": 1, "uniqueItems": true}`
	parsed, err := jsonschema.UnmarshalJSON(strings.NewReader(strings.ReplaceAll(`{
  "$defs": {"r": @, "d": {"$dynamicAnchor": "dyn", "enum": [1]}, "loop": {"properties": {"again": {"$ref": "#/$defs/loop"}, "x": @}}},
  "properties": {"ref": {"$ref": "#/$defs/r"}, "dyn": {"$dynamicRef": "#dyn"}, "loop": {"$ref": "#/$defs/loop"}},
  "patternProperties": {"^p": @}, "additionalProperties": @, "unevaluatedProperties": @, "propertyNames": @,
  "dependentSchemas": {"a": @}, "allOf": [@], "anyOf": [@], "oneOf": [@], "not": @, "if": @, "then": @, "else": @,
  "prefixItems": [@], "items": @, "contains": @, "unevaluatedItems": @,
  "contentMediaType": "application/json", "contentSchema": @
}`, "@", at)))
	if err != nil {
		t.Fatal(err)
	}
	c, err := newDocumentCompiler(parsed.(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	c.compiler.AssertContent()
	sch, err := c.compiler.Compile(schemaURL)
	if err != nil {
		t.Fatal(err)
	}
	if n := numberChecks(reflect.ValueOf(sch), map[uintptr]bool{}); n != 19*each+1 {
		t.Fatalf("the library's schema has %d checks that read a number, want %d", n, 19*each+1)
	}
	if _, err := c.compile(""); err != nil {
		t.Fatal(err)
	}
	if n := numberChecks(reflect.ValueOf(sch), map[uintptr]bool{}); n != 0 {
		t.Errorf("%d checks still read a number, want 0", n)
	}
}

// numberChecks counts the keywords that read a number in the schemas reachable
// from v.
func numberChecks(v reflect.Value, seen map[uintptr]bool) (n int) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return 0
		}
		seen[v.Pointer()] = true
		if v.Type() == reflect.TypeFor[*jsonschema.Schema]() {
			n += numberChecksOf((*jsonschema.Schema)(v.UnsafePointer())) // Interface refuses an unexported field
		}
		return n + numberChecks(v.Elem(), seen)
	case reflect.Interface:
		return numberChecks(v.Elem(), seen)
	case reflect.Struct:
		if pkg := v.Type().PkgPath(); !strings.HasSuffix(pkg, "jsonschema/v6") {
			return 0
		}
		for i := range v.NumField() {
			n += numberChecks(v.Field(i), seen)
		}
	case reflect.Slice:
		for i := range v.Len() {
			n += numberChecks(v.Index(i), seen)
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			n += numberChecks(it.Value(), seen)
		}
	}
	return n
}

func numberChecksOf(s *jsonschema.Schema) (n int) {
	for _, has := range []bool{
		s.Types != nil && slices.Contains(s.Types.ToStrings(), "integer") && !slices.Contains(s.Types.ToStrings(), "number"),
		s.Const != nil, s.Enum != nil, s.Minimum != nil, s.Maximum != nil,
		s.ExclusiveMinimum != nil, s.ExclusiveMaximum != nil, s.MultipleOf != nil, s.UniqueItems,
	} {
		if has {
			n++
		}
	}
	return n
}

// Every value can be told from the others, and equal numbers are the same.
func TestHasDuplicates(t *testing.T) {
	distinct := []any{nil, true, "true", "n", "1:a", "a", json.Number("1"), json.Number("1e2000000"), json.Number("1e2000000"),
		[]any{}, map[string]any{}, []any{"a", "b"}, []any{"a1:b"}, []any{[]any{"a"}, "b"}, map[string]any{"a": nil}, []any{"a", nil}}
	if hasDuplicates(distinct) {
		t.Error("distinct values: hasDuplicates = true")
	}
	if !hasDuplicates(append(distinct, json.Number("1.0"))) {
		t.Error("1 and 1.0: hasDuplicates = false")
	}
}
