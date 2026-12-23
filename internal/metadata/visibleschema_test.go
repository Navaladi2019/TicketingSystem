package metadata_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// ADR-017-E1 E1-6: Property names no hidden field, copies references in and
// stays bounded on references that recurse or multiply.
func TestVisibleSchemaProperty(t *testing.T) {
	t.Parallel()
	const root = `{"$defs":{"s":{"$anchor":"short","type":"string","maxLength":9},"tree":{"type":"object","properties":{"kids":{"type":"array","items":{"$ref":"#/$defs/tree"}}}},"a/b":{"type":"integer"}},
"allOf":[{"required":["hidden"]}],
"properties":{"hidden":{"type":"string"},"shown":{"type":"string","default":"d","x-nava-unique":true,"minLength":2}}}`
	for _, c := range []struct{ name, in, want string }{
		{"boolean schema", `true`, `true`},
		{"numbers as written", `{"maximum":12345678901234567890.10}`, `{"maximum":12345678901234567890.10}`},
		{"unknown keyword and comment", `{"type":"string","x-acme":{"field":"hidden"},"$comment":"hidden"}`, `{"type":"string"}`},
		{"$defs reference", `{"$ref":"#/$defs/s"}`, `{"maxLength":9,"type":"string"}`},
		{"anchor", `{"$ref":"#short"}`, `{"maxLength":9,"type":"string"}`},
		{"dynamic reference", `{"$dynamicRef":"#/$defs/s"}`, `{"maxLength":9,"type":"string"}`},
		{"escaped pointer", `{"$ref":"#/%24defs/a~1b"}`, `{"type":"integer"}`},
		{"reference with siblings", `{"title":"T","$ref":"#/$defs/s","allOf":[{"minLength":1}]}`, `{"allOf":[{"maxLength":9,"type":"string"},{"minLength":1}],"title":"T"}`},
		{"visible property, without its own markers", `{"$ref":"#/properties/shown"}`, `{"minLength":2,"type":"string"}`},
		{"hidden property, percent-encoded", `{"title":"T","$ref":"#/properties/%68idden"}`, `{"title":"T"}`},
		{"root and root applicator", `{"anyOf":[{"$ref":"#"},{"$ref":"#/allOf/0"}]}`, `{"anyOf":[{},{}]}`},
		{"recursion stops", `{"$ref":"#/$defs/tree"}`, `{"properties":{"kids":{"items":{},"type":"array"}},"type":"object"}`},
		{"nested rule on a sibling stays", `{"properties":{"a":{"type":"string"},"b":{"x-nava-rule":{"effect":"HIDE","when":{"field":"a","enum":["1"]},"note":"hidden"}}}}`,
			`{"properties":{"a":{"type":"string"},"b":{"x-nava-rule":{"effect":"HIDE","when":{"enum":["1"],"field":"a"}}}}}`},
		{"boolean subschema", `{"type":"object","additionalProperties":false}`, `{"additionalProperties":false,"type":"object"}`},
		{"reference that does not decode", `{"title":"T","$ref":"#/%zz"}`, `{"title":"T"}`},
		{"reference to nothing", `{"title":"T","$ref":"#/$defs/none"}`, `{"title":"T"}`},
		{"rule with no field", `{"x-nava-rule":{"effect":"SHOW","if":"hidden"}}`, `{}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, err := metadata.NewVisibleSchema(json.RawMessage(root), func(f string) bool { return f == "shown" })
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Property(json.RawMessage(c.in))
			if err != nil || string(got) != c.want {
				t.Errorf("Property(%s) = %s, %v, want %s", c.in, got, err, c.want)
			}
		})
	}
}

// Each definition names the next one twice, so copying every reference would
// double the answer 60 times.
func TestVisibleSchemaIsBounded(t *testing.T) {
	t.Parallel()
	var defs []string
	for i := range 60 {
		defs = append(defs, fmt.Sprintf(`"d%d":{"anyOf":[{"$ref":"#/$defs/d%d"},{"$ref":"#/$defs/d%d"}]}`, i, i+1, i+1))
	}
	root := `{"$defs":{` + strings.Join(defs, ",") + `,"d60":{"type":"string"}},"properties":{}}`
	s, err := metadata.NewVisibleSchema(json.RawMessage(root), func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Property(json.RawMessage(`{"$ref":"#/$defs/d0"}`))
	if err != nil || len(got) > 2*metadata.MaxSchemaBytes {
		t.Errorf("Property gave %d bytes, %v", len(got), err)
	}
}

func TestNewVisibleSchemaRefusesANonObject(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`[`, `true`} {
		if _, err := metadata.NewVisibleSchema(json.RawMessage(in), nil); err == nil {
			t.Errorf("NewVisibleSchema(%s) gave no error", in)
		}
	}
}

// Which references the budget leaves out must not change between calls: the
// answer's schema_sha256 is a hash of the result.
func TestVisibleSchemaOverBudgetIsStable(t *testing.T) {
	t.Parallel()
	var members []string
	for i := range 12 {
		members = append(members, fmt.Sprintf(`"m%02d":{"$ref":"#/$defs/big"}`, i))
	}
	root := fmt.Sprintf(`{"$defs":{"big":{"type":"string","description":%q}},"properties":{}}`, strings.Repeat("x", 9<<10))
	in := json.RawMessage(`{"type":"object","properties":{` + strings.Join(members, ",") + `}}`)
	var first string
	for i := range 50 {
		s, err := metadata.NewVisibleSchema(json.RawMessage(root), func(string) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Property(in)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = string(got)
			if n := strings.Count(first, `"description"`); n == 0 || n == len(members) {
				t.Fatalf("%d of %d references copied: the definition must be over budget", n, len(members))
			}
		} else if string(got) != first {
			t.Fatalf("call %d gave another answer than call 0", i)
		}
	}
}
