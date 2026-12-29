package metadata

import (
	"reflect"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// No keyword hides a const or an enum from compileSchema: the whole compiled
// schema, walked by reflection, has none left.
func TestCompileSchemaReplacesEveryComparison(t *testing.T) {
	const at = `{"const": 1, "enum": [1, 2]}`
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(strings.ReplaceAll(`{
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
	compile := func(compile func(*jsonschema.Compiler) (*jsonschema.Schema, error)) int {
		c := newSchemaCompiler()
		c.AssertContent()
		if err := c.AddResource(schemaURL, doc); err != nil {
			t.Fatal(err)
		}
		sch, err := compile(c)
		if err != nil {
			t.Fatal(err)
		}
		return comparisons(reflect.ValueOf(sch), map[uintptr]bool{})
	}
	if n := compile(func(c *jsonschema.Compiler) (*jsonschema.Schema, error) { return c.Compile(schemaURL) }); n != 20 {
		t.Fatalf("the library's schema has %d subschemas with a const or enum, want 20", n)
	}
	if n := compile(func(c *jsonschema.Compiler) (*jsonschema.Schema, error) { return compileSchema(c, schemaURL) }); n != 0 {
		t.Errorf("%d subschemas still have a const or enum, want 0", n)
	}
}

// comparisons counts the schemas reachable from v that have a const or an enum.
func comparisons(v reflect.Value, seen map[uintptr]bool) (n int) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return 0
		}
		seen[v.Pointer()] = true
		if v.Type() == reflect.TypeFor[*jsonschema.Schema]() && (!v.Elem().FieldByName("Const").IsNil() || !v.Elem().FieldByName("Enum").IsNil()) {
			n++
		}
		return n + comparisons(v.Elem(), seen)
	case reflect.Interface:
		return comparisons(v.Elem(), seen)
	case reflect.Struct:
		if pkg := v.Type().PkgPath(); !strings.HasSuffix(pkg, "jsonschema/v6") {
			return 0
		}
		for i := range v.NumField() {
			n += comparisons(v.Field(i), seen)
		}
	case reflect.Slice:
		for i := range v.Len() {
			n += comparisons(v.Index(i), seen)
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			n += comparisons(it.Value(), seen)
		}
	}
	return n
}
