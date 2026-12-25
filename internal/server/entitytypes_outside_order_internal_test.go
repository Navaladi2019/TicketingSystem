package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
)

// inOrder reports whether every one of names is in s, each after the last.
func inOrder(s string, names ...string) bool {
	for _, n := range names {
		i := strings.Index(s, `"`+n+`":`)
		if i < 0 {
			return false
		}
		s = s[i+1:]
	}
	return true
}

// A form is drawn in the order of the schema's properties, so an outside user
// gets them as the tenant wrote them, at every level (TICK-1538).
func TestOutsideVersionKeepsTheWrittenOrder(t *testing.T) {
	t.Parallel()
	schema := `{"type":"object","$defs":{"place":{"type":"object","properties":{"street":{"type":"string"},"city":{"type":"string"}}}},
"properties":{"summary":{"type":"string"},"secret":{"type":"string"},"order_number":{"type":"string"},
"address":{"type":"object","properties":{"zip":{"type":"string"},"country":{"type":"string"},"lines":{"type":"array","items":{"type":"object","properties":{"two":{"type":"string"},"one":{"type":"string"}}}}}},
"site":{"$ref":"#/$defs/place"},"category":{"type":"string"}}}`
	cats := `{"format":1,"field":"category","items":{"hw":{"properties":{"serial":{"type":"string"},"model":{"type":"object","properties":{"year":{"type":"number"},"maker":{"type":"string"}}}}}}}`
	v := &entitytypes.Version{Schema: json.RawMessage(schema), Categories: json.RawMessage(cats)}
	out, fs, err := outsideVersion(v, json.RawMessage(schema), "category", func(f string) bool { return f != "secret" })
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"the fields":             {"summary", "order_number", "address", "site", "category"},
		"a group's fields":       {"zip", "country", "lines"},
		"a list item's fields":   {"two", "one"},
		"a referenced subschema": {"street", "city"},
	} {
		for part, s := range map[string]string{"schema": string(out.Schema), "form schema": string(fs)} {
			if !inOrder(s, want...) {
				t.Errorf("%s does not hold %s in written order %v: %s", part, name, want, s)
			}
		}
	}
	if s := string(out.Categories); !inOrder(s, "serial", "model", "year", "maker") {
		t.Errorf("categories do not hold the fields in written order: %s", s)
	}
}
