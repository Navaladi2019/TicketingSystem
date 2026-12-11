package metadata

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Compile refuses a schema root that allows additional properties, so the rule
// that a foreign field is not_in_category must not lean on that refusal: with
// the root opened behind Compile's back, the answer is the same.
func TestNotInCategoryWithAnOpenRoot(t *testing.T) {
	t.Parallel()
	c, err := Compile(Definition{
		Key: "ticket", NumberPrefix: "TKT", FixedColumns: map[string]string{"state": ColumnState},
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{
		  "state":{"type":"string","enum":["open"]},"category":{"type":"string","enum":["hardware","software"]}}}`),
		States:     StateModel{Initial: "open", States: []string{"open"}},
		Categories: json.RawMessage(`{"format":1,"field":"category","items":{"hardware":{"properties":{"model":{"type":"string"}}},"software":{"properties":{}}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	c.doc["additionalProperties"] = true // before the category's first use compiles it
	got := c.Validate(map[string]any{"category": "software", "model": 7.0, "extra": 1.0})
	if want := []FieldError{{Path: "/model", Code: "not_in_category"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Validate = %v, want %v", got, want)
	}
}

// A category that does not compile (a stored version CompileNew never saw)
// refuses its records and nobody else's.
func TestCategoryThatDoesNotCompileFailsClosed(t *testing.T) {
	t.Parallel()
	c, err := Compile(Definition{
		Key: "ticket", NumberPrefix: "TKT", FixedColumns: map[string]string{"state": ColumnState},
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{
		  "state":{"type":"string","enum":["open"]},"category":{"type":"string","enum":["hardware","software"]}}}`),
		States:     StateModel{Initial: "open", States: []string{"open"}},
		Categories: json.RawMessage(`{"format":1,"field":"category","items":{"hardware":{"properties":{"model":{"pattern":"("}}},"software":{"properties":{}}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	for category, want := range map[string][]FieldError{"hardware": {{Code: "schema"}}, "software": nil} {
		if got := c.Validate(map[string]any{"category": category}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", category, got, want)
		}
	}
}
