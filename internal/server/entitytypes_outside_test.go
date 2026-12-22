package server

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
)

// E1-6 / CI-X19: getEntityType names no hidden field to an outside user, in
// the schema, the fixed columns, the layout, the categories or the form
// schema; keywords that could name one are left out; a hidden selector drops
// the categories whole.
func TestOutsideVersionNamesNoHiddenField(t *testing.T) {
	t.Parallel()
	schema := `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,
"required":["title","assignee","state"],
"properties":{"title":{"type":"string"},"state":{"type":"string"},"assignee":{"type":"string"},"cost":{"type":"number"},"category":{"type":"string"}},
"allOf":[{"if":{"properties":{"cost":{"const":1}}},"then":{"required":["assignee"]}}],"dependentRequired":{"cost":["assignee"]}}`
	layout := `{"format":1,"pinned":["title","assignee"],"sections":[{"key":"main","title":"Main","fields":["state","cost"]},{"key":"desk","title":"Desk","fields":["assignee"]}],
"portal":{"fields":["title","cost"],"steps":["main","desk"]}}`
	cats := `{"format":1,"field":"category","items":{"hw":{"properties":{"model":{"type":"string"},"price":{"type":"number"}},"required":["price","model"]}}}`
	fs := json.RawMessage(strings.Replace(schema, `"category":{"type":"string"}`, `"category":{"type":"string"},"model":{"type":"string"},"price":{"type":"number"}`, 1))
	v := &entitytypes.Version{Key: "portal", Schema: json.RawMessage(schema), SchemaSHA256: sha256.Sum256([]byte(schema)),
		FixedColumns: map[string]string{"state": "state", "assignee": "assignee_id"}, Layout: json.RawMessage(layout), Categories: json.RawMessage(cats)}
	shown := []string{"title", "state", "category", "model"}
	visible := func(f string) bool { return slices.Contains(shown, f) }

	out, outFS, err := outsideVersion(v, fs, "category", visible)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]string{"schema": string(out.Schema), "layout": string(out.Layout), "categories": string(out.Categories), "form schema": string(outFS)} {
		for _, hidden := range []string{"assignee", "cost", "price"} {
			if strings.Contains(b, `"`+hidden+`"`) {
				t.Errorf("%s names hidden field %s: %s", name, hidden, b)
			}
		}
	}
	for _, want := range []string{`"title"`, `"state"`, `"required":["title","state"]`, `"additionalProperties":false`} {
		if !strings.Contains(string(out.Schema), want) {
			t.Errorf("schema %s lacks %s", out.Schema, want)
		}
	}
	if out.SchemaSHA256 != sha256.Sum256(out.Schema) {
		t.Error("schema_sha256 is not the hash of the schema returned")
	}
	if _, ok := out.FixedColumns["assignee"]; ok || out.FixedColumns["state"] != "state" {
		t.Errorf("fixed columns = %v, want only state", out.FixedColumns)
	}
	if !strings.Contains(string(out.Layout), `"steps":["main"]`) || strings.Contains(string(out.Layout), `"Desk"`) {
		t.Errorf("layout %s: the emptied section and its step must go", out.Layout)
	}
	if !strings.Contains(string(out.Categories), `"model"`) {
		t.Errorf("categories %s lost a visible field", out.Categories)
	}
	if string(v.Schema) != schema || v.FixedColumns["assignee"] != "assignee_id" {
		t.Error("outsideVersion changed the stored version")
	}

	noSel, noFS, err := outsideVersion(v, fs, "category", func(f string) bool { return f == "title" })
	if err != nil {
		t.Fatal(err)
	}
	if noSel.Categories != nil || noFS != nil {
		t.Errorf("hidden selector: categories %s, form schema %s, want neither", noSel.Categories, noFS)
	}
	if _, _, err := outsideVersion(&entitytypes.Version{Schema: json.RawMessage(`[`)}, nil, "", visible); err == nil {
		t.Error("a schema that does not decode was shaped")
	}
}
