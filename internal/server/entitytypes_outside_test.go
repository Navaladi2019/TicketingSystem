package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// E1-6: a visible field's own subschema names no hidden field either, in the
// schema, the categories or the form schema: a rule on a hidden field and a
// $ref to one go, at any depth, and a $defs reference resolves in the answer.
func TestOutsideVersionPrunesInsideVisibleFields(t *testing.T) {
	t.Parallel()
	schema := `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,
"$defs":{"t":{"type":"string","maxLength":40,"$comment":"see fraud_score"},"viaHidden":{"$ref":"#/properties/fraud_score"}},
"required":["state"],"properties":{"state":{"type":"string","enum":["new"]},"fraud_score":{"type":"string","title":"Fraud score"},"category":{"type":"string","enum":["hw"]},
"ruled":{"type":"string","x-nava-rule":{"effect":"SHOW","when":{"field":"fraud_score","const":"high"}}},
"kept":{"type":"string","x-nava-rule":{"effect":"SHOW","when":{"field":"category","const":"hw"}}},
"direct":{"$ref":"#/properties/fraud_score"},"defs":{"$ref":"#/$defs/t"},"chain":{"$ref":"#/$defs/viaHidden"},
"nested":{"type":"object","properties":{"in":{"type":"array","items":{"$ref":"#/properties/fraud_score"}},"r":{"type":"string","x-nava-rule":{"effect":"SHOW","when":{"field":"fraud_score","const":"high"}}}}}}}`
	cats := `{"format":1,"field":"category","items":{"hw":{"properties":{"model":{"$ref":"#/$defs/t"},"grade":{"$ref":"#/properties/fraud_score"}}}}}`
	c, err := metadata.CompileNew(metadata.Definition{Key: "portal", NumberPrefix: "PRT", Schema: json.RawMessage(schema), Categories: json.RawMessage(cats),
		FixedColumns: map[string]string{"state": "state"}, States: metadata.StateModel{Initial: "new", States: []string{"new"}}})
	if err != nil {
		t.Fatalf("the definition must be one a tenant can publish: %v", err)
	}
	fs, err := c.FormSchema()
	if err != nil {
		t.Fatal(err)
	}
	v := &entitytypes.Version{Key: "portal", Schema: json.RawMessage(schema), Categories: json.RawMessage(cats)}
	out, outFS, err := outsideVersion(v, fs, "category", func(f string) bool { return f != "fraud_score" })
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]string{"schema": string(out.Schema), "categories": string(out.Categories), "form schema": string(outFS)} {
		for _, hidden := range []string{"fraud_score", "Fraud score", `"high"`, "$ref", "$defs", "$comment"} {
			if strings.Contains(b, hidden) {
				t.Errorf("%s holds %s: %s", name, hidden, b)
			}
		}
		if !strings.Contains(b, `"maxLength":40`) {
			t.Errorf("%s lost the $defs target: %s", name, b)
		}
	}
	if want := `"kept":{"type":"string","x-nava-rule":{"effect":"SHOW","when":{"const":"hw","field":"category"}}}`; !strings.Contains(string(out.Schema), want) {
		t.Errorf("schema %s lost a rule on a visible field, want %s", out.Schema, want)
	}
}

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

// The categories share one budget for copied references, so which ones it
// leaves out must not change between requests.
func TestOutsideCategoriesOverBudgetAreStable(t *testing.T) {
	t.Parallel()
	schema := fmt.Sprintf(`{"$defs":{"big":{"type":"string","description":%q}},"properties":{"category":{"type":"string"}}}`, strings.Repeat("x", 9<<10))
	var items []string
	for i := range 12 {
		items = append(items, fmt.Sprintf(`"c%02d":{"properties":{"f%02d":{"$ref":"#/$defs/big"}}}`, i, i))
	}
	v := &entitytypes.Version{Key: "portal", Schema: json.RawMessage(schema),
		Categories: json.RawMessage(`{"format":1,"field":"category","items":{` + strings.Join(items, ",") + `}}`)}
	var first string
	for i := range 50 {
		out, _, err := outsideVersion(v, nil, "category", func(string) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = string(out.Categories)
			if n := strings.Count(first, `"description"`); n == 0 || n == len(items) {
				t.Fatalf("%d of %d references copied: the definition must be over budget", n, len(items))
			}
		} else if string(out.Categories) != first {
			t.Fatalf("call %d gave another answer than call 0", i)
		}
	}
}

// A stored part that cannot be read is an error, never an answer with that
// part left unpruned.
func TestOutsideVersionRefusesAnUnreadablePart(t *testing.T) {
	t.Parallel()
	const schema = `{"properties":{"category":{"type":"string"}}}`
	for _, c := range []struct{ name, schema, layout, cats, fs string }{
		{name: "schema not an object", schema: `true`},
		{name: "properties not an object", schema: `{"properties":["hidden"]}`},
		{name: "required not a list", schema: `{"required":"hidden"}`},
		{name: "layout", schema: schema, layout: `["hidden"]`},
		{name: "categories", schema: schema, cats: `["hidden"]`},
		{name: "category items", schema: schema, cats: `{"items":["hidden"]}`},
		{name: "category required", schema: schema, cats: `{"items":{"a":{"required":"hidden"}}}`},
		{name: "form schema", schema: schema, cats: `{"items":{}}`, fs: `{"required":"hidden"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			raw := func(s string) json.RawMessage {
				if s == "" {
					return nil
				}
				return json.RawMessage(s)
			}
			v := &entitytypes.Version{Schema: raw(c.schema), Layout: raw(c.layout), Categories: raw(c.cats)}
			out, fs, err := outsideVersion(v, raw(c.fs), "category", func(f string) bool { return f != "hidden" })
			if err == nil || out != nil || fs != nil {
				t.Errorf("outsideVersion = %+v, %s, %v, want only an error", out, fs, err)
			}
		})
	}
}
