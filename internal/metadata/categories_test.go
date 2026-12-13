package metadata_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// catSchema is baseSchema with a selector, "category".
func catSchema() map[string]any {
	s := baseSchema()
	props(s)["category"] = map[string]any{"type": "string", "enum": []any{"hardware", "software", "network", "other"}}
	return s
}

// goodCategories fits catSchema: hardware and software share vendor, network
// is retired, other has no item.
const goodCategories = `{"format":1,"field":"category","items":{
  "hardware":{"properties":{"model":{"type":"string","maxLength":5},"vendor":{"type":"string"}},"required":["model"]},
  "software":{"properties":{"release":{"type":"integer","x-nava-filterable":true},"vendor":{"type":"string"}},"required":["vendor","release"]},
  "network":{"properties":{"vlan":{"type":"string","enum":["a","b"]}},"retired":true}}}`

// items is the categories of catSchema's selector with these items.
func items(s string) string { return `{"format":1,"field":"category","items":{` + s + `}}` }

// oneField is categories with one item, hardware, with one field x.
func oneField(schema string) string { return items(`"hardware":{"properties":{"x":` + schema + `}}`) }

func catDefinition(t *testing.T, categories string) metadata.Definition {
	t.Helper()
	d := baseDefinition(t, catSchema())
	d.Categories = json.RawMessage(categories)
	return d
}

func mustCompileNew(t *testing.T, d metadata.Definition) *metadata.Compiled {
	t.Helper()
	c, err := metadata.CompileNew(d)
	if err != nil {
		t.Fatalf("CompileNew: %v", err)
	}
	return c
}

func TestCategoriesAccepted(t *testing.T) {
	t.Parallel()
	fifty := make([]string, metadata.MaxCategories)
	values := make([]any, len(fifty))
	for i := range fifty {
		values[i] = fmt.Sprintf("c%d", i)
		fifty[i] = fmt.Sprintf(`"c%d":{"properties":{}}`, i)
	}
	for name, c := range map[string]string{
		"every member":       goodCategories,
		"empty properties":   items(`"hardware":{"properties":{}}`),
		"not retired":        items(`"hardware":{"properties":{},"required":[],"retired":false}`),
		"one name, the same": items(`"hardware":{"properties":{"x":{"type":"string"}},"required":["x"]},"software":{"properties":{"x":{"type":"string"}}}`),
		"a $ref to $defs":    oneField(`{"$ref":"#/$defs/short"}`),
		"exactly 64 KiB":     goodCategories + strings.Repeat(" ", metadata.MaxCategoriesBytes-len(goodCategories)),
		"fifty items":        items(strings.Join(fifty, ",")),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := catSchema()
			s["$id"], s["$comment"], s["title"], s["description"] = "urn:x", "c", "t", "d"
			s["$defs"] = map[string]any{"short": map[string]any{"type": "string"}}
			if name == "fifty items" {
				prop(s, "category")["enum"] = values
			}
			d := baseDefinition(t, s)
			d.Categories = json.RawMessage(c)
			mustCompileNew(t, d)
		})
	}
}

// One row per D1 and D3 rule.
func TestCategoriesRefused(t *testing.T) {
	t.Parallel()
	selector := func(p map[string]any) func(*metadata.Definition, map[string]any) {
		return func(_ *metadata.Definition, s map[string]any) { props(s)["category"] = p }
	}
	root := func(kw string, v any) func(*metadata.Definition, map[string]any) {
		return func(_ *metadata.Definition, s map[string]any) { s[kw] = v }
	}
	enum := []any{"hardware", "software", "network", "other"}
	manyItems := make([]string, metadata.MaxCategories+1)
	for i := range manyItems {
		manyItems[i] = fmt.Sprintf(`"c%d":{"properties":{}}`, i)
	}
	const item = "/categories/items/hardware"
	for _, c := range []struct {
		name, categories string
		change           func(*metadata.Definition, map[string]any)
		want             string
	}{
		// D1: the document.
		{"empty", "", nil, "/categories"},
		{"null", "null", nil, "/categories"},
		{"not an object", "[]", nil, "/categories"},
		{"not JSON", "{", nil, "/categories"},
		{"trailing data", goodCategories + "{}", nil, "/categories"},
		{"over 64 KiB", goodCategories + strings.Repeat(" ", metadata.MaxCategoriesBytes-len(goodCategories)+1), nil, "/categories"},
		{"duplicate key", items(`"hardware":{"properties":{"x":{"type":"string","type":"string"}}}`), nil, item + "/properties/x/type"},
		{"excess depth", oneField(strings.Repeat(`{"not":`, 30) + "{}" + strings.Repeat("}", 30)), nil, item + "/properties/x" + strings.Repeat("/not", 28)},
		{"invalid UTF-8", oneField("{\"title\":\"\xff\"}"), nil, item + "/properties/x/title"},
		{"unknown member", `{"format":1,"field":"category","items":{"hardware":{"properties":{}}},"extra":1}`, nil, "/categories/extra"},
		{"no format", `{"field":"category","items":{"hardware":{"properties":{}}}}`, nil, "/categories/format"},
		{"format 2", `{"format":2,"field":"category","items":{"hardware":{"properties":{}}}}`, nil, "/categories/format"},
		{"format a string", `{"format":"1","field":"category","items":{"hardware":{"properties":{}}}}`, nil, "/categories/format"},
		{"no items", `{"format":1,"field":"category"}`, nil, "/categories/items"},
		{"items empty", items(""), nil, "/categories/items"},
		{"items an array", `{"format":1,"field":"category","items":[]}`, nil, "/categories/items"},
		{"51 items", items(strings.Join(manyItems, ",")), nil, "/categories/items"},
		// D1: an item.
		{"item not an object", items(`"hardware":1`), nil, item},
		{"item's unknown member", items(`"hardware":{"properties":{},"states":{}}`), nil, item + "/states"},
		{"item without properties", items(`"hardware":{}`), nil, item + "/properties"},
		{"properties an array", items(`"hardware":{"properties":[]}`), nil, item + "/properties"},
		{"a boolean field", oneField("true"), nil, item + "/properties/x"},
		{"required not an array", items(`"hardware":{"properties":{},"required":"x"}`), nil, item + "/required"},
		{"required a shared field", items(`"hardware":{"properties":{"x":{}},"required":["x","title"]}`), nil, item + "/required/1"},
		{"required another category's", items(`"hardware":{"properties":{},"required":["y"]},"software":{"properties":{"y":{}}}`), nil, item + "/required/0"},
		{"required twice", items(`"hardware":{"properties":{"x":{}},"required":["x","x"]}`), nil, item + "/required/1"},
		{"retired a string", items(`"hardware":{"properties":{},"retired":"yes"}`), nil, item + "/retired"},
		{"key not a value", items(`"printers":{"properties":{}}`), nil, "/categories/items/printers"},
		{"key empty", items(`"":{"properties":{}}`), selector(map[string]any{"type": "string", "enum": []any{""}}), "/categories/items/"},
		// D1: the selector.
		{"selector missing", `{"format":1,"items":{"hardware":{"properties":{}}}}`, nil, "/categories/field"},
		{"selector unknown", `{"format":1,"field":"nope","items":{"hardware":{"properties":{}}}}`, nil, "/categories/field"},
		{"selector nested", `{"format":1,"field":"asset/category","items":{"hardware":{"properties":{}}}}`, func(_ *metadata.Definition, s map[string]any) {
			props(s)["asset"] = map[string]any{"type": "object", "properties": map[string]any{"category": prop(s, "category")}}
		}, "/categories/field"},
		{"selector a number", goodCategories, selector(map[string]any{"type": "integer", "enum": []any{1}}), "/categories/field"},
		{"selector without enum", goodCategories, selector(map[string]any{"type": "string"}), "/categories/field"},
		{"selector without type", goodCategories, selector(map[string]any{"enum": enum}), "/categories/field"},
		{"selector's enum not strings", goodCategories, selector(map[string]any{"type": "string", "enum": []any{"hardware", nil}}), "/categories/field"},
		{"selector with a default", goodCategories, selector(map[string]any{"type": "string", "enum": enum, "default": "other"}), "/categories/field"},
		{"selector secret", goodCategories, selector(map[string]any{"type": "string", "enum": enum, "x-nava-secret": true}), "/categories/field"},
		{"selector writeOnly", goodCategories, selector(map[string]any{"type": "string", "enum": enum, "writeOnly": true}), "/categories/field"},
		{"selector with a rule", goodCategories, selector(map[string]any{"type": "string", "enum": enum, metadata.RuleKeyword: map[string]any{}}), "/categories/field"},
		{"selector a fixed column", `{"format":1,"field":"state","items":{"open":{"properties":{}}}}`, func(_ *metadata.Definition, s map[string]any) {
			delete(prop(s, "state"), "default")
		}, "/categories/field"},
		// D1: the schema root.
		{"root allOf", goodCategories, root("allOf", []any{}), "/schema/allOf"},
		{"root if", goodCategories, root("if", map[string]any{}), "/schema/if"},
		{"root dependentRequired", goodCategories, root("dependentRequired", map[string]any{}), "/schema/dependentRequired"},
		{"root unevaluatedProperties", goodCategories, root("unevaluatedProperties", false), "/schema/unevaluatedProperties"},
		{"root minProperties", goodCategories, root("minProperties", 1), "/schema/minProperties"},
		{"root $ref", goodCategories, root("$ref", "#/$defs/x"), "/schema/$ref"},
		{"root $dynamicRef", goodCategories, root("$dynamicRef", "#x"), "/schema/$dynamicRef"},
		{"root unknown keyword", goodCategories, root("x-mine", 1), "/schema/x-mine"},
		{"shared required names a category field", goodCategories, root("required", []any{"title", "state", "model"}), "/schema/required/2"},
		// Shared definitions name shared fields only.
		{"fixed column a category field", oneField(`{"type":"string","format":"uuid"}`), func(d *metadata.Definition, _ map[string]any) {
			d.FixedColumns["x"] = metadata.ColumnAssigneeID
		}, "/fixed_columns/x"},
		// D3.
		{"default", oneField(`{"default":"a"}`), nil, item + "/properties/x/default"},
		{"unique", oneField(`{"x-nava-unique":true}`), nil, item + "/properties/x/x-nava-unique"},
		{"immutable", oneField(`{"x-nava-immutable":true}`), nil, item + "/properties/x/x-nava-immutable"},
		{"rule", oneField(`{"x-nava-rule":{}}`), nil, item + "/properties/x/x-nava-rule"},
		{"secret", oneField(`{"x-nava-secret":true}`), nil, item + "/properties/x/x-nava-secret"},
		{"writeOnly", oneField(`{"writeOnly":true}`), nil, item + "/properties/x/writeOnly"},
		// Compile's own checks, on the merged schema.
		{"remote $ref", oneField(`{"$ref":"http://example.com/s"}`), nil, item + "/properties/x/$ref"},
		{"$ref to another category", items(`"hardware":{"properties":{"x":{"$ref":"#/properties/y"}}},"software":{"properties":{"y":{"type":"string"}}}`), nil, item + "/properties/x/$ref"},
		{"nested default", oneField(`{"type":"object","properties":{"y":{"default":1}}}`), nil, item + "/properties/x/properties/y/default"},
		{"bad keyword value", oneField(`{"maxLength":"5"}`), nil, item + "/properties/x/maxLength"},
		{"bad type", oneField(`{"type":"text"}`), nil, item + "/properties/x/type"},
		{"pattern that does not compile", oneField(`{"pattern":"("}`), nil, item + "/properties/x/pattern"},
		{"one $anchor twice", items(`"hardware":{"properties":{"x":{"$anchor":"a"},"y":{"$anchor":"a"}}}`), nil, item},
		{"reserved name", items(`"hardware":{"properties":{"org_unit_id":{}}}`), nil, item + "/properties/org_unit_id"},
		{"filterable object", oneField(`{"type":"object","x-nava-filterable":true}`), nil, item + "/properties/x/x-nava-filterable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := catSchema()
			d := metadata.Definition{FixedColumns: map[string]string{}}
			if c.change != nil {
				c.change(&d, s)
			}
			extra := d.FixedColumns
			d = baseDefinition(t, s)
			for k, v := range extra {
				d.FixedColumns[k] = v
			}
			d.Categories = json.RawMessage(c.categories)
			_, err := metadata.CompileNew(d)
			wantPath(t, err, c.want)
		})
	}
}

// Compile refuses the definition's own breaches too, not only CompileNew.
func TestCompileRefusesCategories(t *testing.T) {
	t.Parallel()
	_, err := metadata.Compile(catDefinition(t, oneField(`{"default":"a"}`)))
	wantPath(t, err, "/categories/items/hardware/properties/x/default")
}

func TestCategoryFieldRefusals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, schema, code, path string }{
		{"searchable", `{"type":"string","x-nava-searchable":true}`, metadata.RefusalSearchableNotAvailable, "/x-nava-searchable"},
		{"nested filterable", `{"type":"object","properties":{"y":{"x-nava-filterable":true}}}`, metadata.RefusalFilterableNotTopLevel, "/properties/y/x-nava-filterable"},
	} {
		_, err := metadata.CompileNew(catDefinition(t, oneField(c.schema)))
		refused, ok := errors.AsType[*metadata.RefusalError](err)
		if !ok || refused.Code != c.code || !slices.Equal(refused.Paths, []string{"/categories/items/hardware/properties/x" + c.path}) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

// D2.
func TestCategoryFieldConflict(t *testing.T) {
	t.Parallel()
	two := func(a, b string) string {
		return items(`"hardware":{"properties":{"x":` + a + `}},"software":{"properties":{"x":` + b + `}}`)
	}
	const software = "/categories/items/software/properties/x"
	for _, c := range []struct {
		name, categories string
		want             []string // nil: accepted
	}{
		{"a shared name", items(`"hardware":{"properties":{"title":{"type":"string"}}}`), []string{"/categories/items/hardware/properties/title"}},
		{"another type", two(`{"type":"string"}`, `{"type":"integer"}`), []string{software}},
		{"another title", two(`{"title":"a"}`, `{"title":"b"}`), []string{software}},
		{"numbers past float64", two(`{"maximum":9007199254740993}`, `{"maximum":9007199254740992}`), []string{software}},
		{"another order", two(`{"type":"string","title":"a"}`, `{ "title" : "a", "type":"string"}`), nil},
		{"one clash per category", items(`"hardware":{"properties":{"x":{"title":"a"}}},"network":{"properties":{"x":{"title":"b"}}},"software":{"properties":{"x":{"title":"c"}}}`),
			[]string{"/categories/items/network/properties/x", software}},
	} {
		for name, compile := range map[string]func(metadata.Definition) (*metadata.Compiled, error){"Compile": metadata.Compile, "CompileNew": metadata.CompileNew} {
			_, err := compile(catDefinition(t, c.categories))
			if c.want == nil {
				if err != nil {
					t.Errorf("%s: %s = %v, want accepted", c.name, name, err)
				}
				continue
			}
			conflict, ok := errors.AsType[*metadata.CategoryFieldConflictError](err)
			if !ok || !slices.Equal(conflict.Paths, c.want) {
				t.Errorf("%s: %s = %v, want a conflict at %q", c.name, name, err, c.want)
			}
		}
	}
	// Anything else wrong is reported first, what only the merged schema shows too.
	for _, other := range []string{`{"default":1}`, `{"$ref":"http://example.com/s"}`} {
		_, err := metadata.CompileNew(catDefinition(t, items(`"hardware":{"properties":{"title":{},"y":`+other+`}}`)))
		invalidPaths(t, err)
	}
	if got := (&metadata.CategoryFieldConflictError{Paths: []string{"/a", "/b"}}).Error(); !strings.Contains(got, "/a, /b") {
		t.Errorf("Error() = %q", got)
	}
}

func TestCategoryAccessors(t *testing.T) {
	t.Parallel()
	c := mustCompileNew(t, catDefinition(t, goodCategories))
	for _, g := range []struct {
		name      string
		got, want any
	}{
		{"Selector", c.Selector(), "category"},
		{"CategoryFields", c.CategoryFields(), []string{"model", "release", "vendor", "vlan"}},
		{"CategoryKeys", c.CategoryKeys(), []string{"hardware", "network", "software"}},
		{"FieldsOf", c.FieldsOf("hardware"), []string{"model", "vendor"}},
		{"FieldsOf other", c.FieldsOf("other"), []string(nil)},
		{"RequiredIn", c.RequiredIn("software"), []string{"release", "vendor"}},
		{"RequiredIn none", len(c.RequiredIn("network")), 0},
		{"RequiredIn other", len(c.RequiredIn("other")), 0},
		{"Retired", c.Retired("network"), true},
		{"Retired not", c.Retired("hardware"), false},
		{"Retired other", c.Retired("other"), false},
		{"CategoryOf", c.CategoryOf(map[string]any{"category": "hardware"}), "hardware"},
		{"CategoryOf without an item", c.CategoryOf(map[string]any{"category": "other"}), "other"},
		{"CategoryOf absent", c.CategoryOf(nil), ""},
		{"CategoryOf null", c.CategoryOf(map[string]any{"category": nil}), ""},
		{"CategoryOf a number", c.CategoryOf(map[string]any{"category": 1.0}), ""},
		{"PropertyTypes", c.PropertyTypes()["release"], "integer"},
		{"PropertyTypes shared", c.PropertyTypes()["title"], "string"},
		{"Filterable", len(c.Filterable()), 1},
		{"RequiredProperties are the shared ones", c.RequiredProperties(), []string{"state", "title"}},
	} {
		if !reflect.DeepEqual(g.got, g.want) {
			t.Errorf("%s = %#v, want %#v", g.name, g.got, g.want)
		}
	}
	// An item with no fields is not "no such item".
	if got := mustCompileNew(t, catDefinition(t, items(`"hardware":{"properties":{}}`))).FieldsOf("hardware"); got == nil || len(got) != 0 {
		t.Errorf("FieldsOf an empty item = %#v, want an empty slice", got)
	}
	c.CategoryFields()[0], c.CategoryKeys()[0], c.FieldsOf("hardware")[0], c.RequiredIn("hardware")[0] = "mutated", "mutated", "mutated", "mutated"
	if slices.Contains(slices.Concat(c.CategoryFields(), c.CategoryKeys(), c.FieldsOf("hardware"), c.RequiredIn("hardware")), "mutated") {
		t.Error("an accessor hands out the compiled slice itself")
	}
}

func TestAccessorsWithoutCategories(t *testing.T) {
	t.Parallel()
	c := mustCompile(t, baseDefinition(t, baseSchema()))
	form, err := c.FormSchema()
	if c.Selector() != "" || c.CategoryFields() != nil || c.CategoryKeys() != nil || c.FieldsOf("x") != nil || c.RequiredIn("x") != nil ||
		c.Retired("x") || c.CategoryOf(map[string]any{"category": "x", "": "x"}) != "" || form != nil || err != nil {
		t.Error("a type without categories reports some")
	}
}

func TestValidateByCategory(t *testing.T) {
	t.Parallel()
	c := mustCompileNew(t, catDefinition(t, goodCategories))
	for _, tc := range []struct {
		name, data string
		want       []string
	}{
		{"own field", `"category":"hardware","model":"X1"`, nil},
		{"own field, invalid", `"category":"hardware","model":"too long"`, []string{"/model maxLength"}},
		{"missing required is not reported", `"category":"hardware"`, nil},
		{"another category's field", `"category":"software","model":"X1"`, []string{"/model not_in_category"}},
		{"another category's, also invalid", `"category":"software","model":7`, []string{"/model not_in_category"}},
		{"another category's, null", `"category":"software","model":null`, []string{"/model not_in_category"}},
		{"two other categories' fields", `"category":"software","model":7,"vlan":"z"`, []string{"/model not_in_category", "/vlan not_in_category"}},
		{"shared by two categories", `"category":"software","vendor":"v"`, nil},
		{"no category", `"vendor":"v"`, []string{"/vendor not_in_category"}},
		{"category without an item", `"category":"other","vendor":"v"`, []string{"/vendor not_in_category"}},
		{"retired category", `"category":"network","vlan":"a"`, nil},
		{"unknown field", `"category":"hardware","nope":1`, []string{"/nope additionalProperties"}},
		{"unknown category", `"category":"nope","model":"X1"`, []string{"/category enum", "/model not_in_category"}},
		{"shared field, invalid", `"category":"hardware","priority":9,"release":1`, []string{"/priority enum", "/release not_in_category"}},
	} {
		var data map[string]any
		if err := json.Unmarshal([]byte(`{"title":"t","state":"open",`+tc.data+`}`), &data); err != nil {
			t.Fatal(err)
		}
		n := len(data)
		var got []string
		for _, e := range c.Validate(data) {
			got = append(got, e.Path+" "+e.Code)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
		if len(data) != n {
			t.Errorf("%s: Validate changed the record", tc.name)
		}
	}
	if c.Validate(nil) == nil {
		t.Error("a nil record is valid, want its shared required fields reported")
	}
}

// The first record of a category compiles it, whoever asks (run with -race).
func TestCategoryConcurrentFirstUse(t *testing.T) {
	t.Parallel()
	c := mustCompile(t, catDefinition(t, goodCategories)) // Compile, as a load: nothing compiled yet
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			key := c.CategoryKeys()[i%3]
			if got := c.Validate(map[string]any{"title": "t", "state": "open", "category": key}); got != nil {
				t.Errorf("%s: %v", key, got)
			}
			if _, err := c.FormSchema(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestFormSchema(t *testing.T) {
	t.Parallel()
	d := catDefinition(t, items(`
	  "software":{"properties":{"vendor":{"type":"string"},"a<b":{}}},
	  "network":{"properties":{"vlan":{"type":"string"}},"retired":true},
	  "hardware":{"properties":{"vendor":{ "type" : "string" },"model":{"type":"string"}},"required":["model"]}`))
	d.Schema = json.RawMessage(`{"type":"object","additionalProperties":false, "properties" : {
	  "title":{"type":"string"}, "state":{"type":"string","enum":["open","closed"]},
	  "category":{"type":"string","enum":["hardware","software","network"]} },
	  "required":["title"]}`)
	d.FixedColumns = map[string]string{"state": metadata.ColumnState}
	rule := func(keys string) string {
		return `"x-nava-rule":{"effect":"SHOW","when":{"field":"category","enum":[` + keys + `]}}`
	}
	want := `{"type":"object","additionalProperties":false,"properties":{` +
		`"title":{"type":"string"},"state":{"type":"string","enum":["open","closed"]},` +
		`"category":{"type":"string","enum":["hardware","software","network"]},` +
		`"vendor":{"type":"string",` + rule(`"hardware","software"`) + `},` +
		`"a<b":{` + rule(`"software"`) + `},` +
		`"vlan":{"type":"string",` + rule(`"network"`) + `},` +
		`"model":{"type":"string",` + rule(`"hardware"`) + `}},` +
		`"required":["title"]}`
	for range 2 {
		got, err := mustCompileNew(t, d).FormSchema()
		if err != nil || string(got) != want {
			t.Fatalf("FormSchema = %s, %v\nwant %s", got, err, want)
		}
	}
}

// D6.
func TestClassifyCategories(t *testing.T) {
	t.Parallel()
	const hw = `"hardware":{"properties":{"x":{"type":"string","enum":["a","b"],"maxLength":5,"x-nava-filterable":true}},"required":["x"]}`
	swap := func(old, repl string) string {
		out := strings.Replace(items(hw), old, repl, 1)
		if out == items(hw) {
			t.Fatalf("no %q to replace", old)
		}
		return out
	}
	with := func(categories string, change func(s map[string]any)) metadata.Definition {
		s := catSchema()
		if change != nil {
			change(s)
		}
		d := baseDefinition(t, s)
		if categories != "" {
			d.Categories = json.RawMessage(categories)
		}
		return d
	}
	const x = "/categories/items/hardware/properties/x"
	base := with(items(hw), nil)
	for _, c := range []struct {
		name       string
		prev, next metadata.Definition
		want       []string // nil: Compatible
	}{
		{"unchanged", base, base, nil},
		{"add categories", with("", nil), base, nil},
		{"add an item", base, with(items(hw+`,"software":{"properties":{"y":{}},"required":["y"]}`), nil), nil},
		{"add a field", base, with(swap(`"properties":{`, `"properties":{"y":{"type":"string"},`), nil), nil},
		{"add a required field", base, with(items(strings.Replace(strings.Replace(hw, `"properties":{`, `"properties":{"y":{},`, 1), `["x"]`, `["x","y"]`, 1)), nil), nil},
		{"make a field optional", base, with(swap(`,"required":["x"]`, ""), nil), nil},
		{"make a field required", with(swap(`,"required":["x"]`, ""), nil), base, nil},
		{"retire an item", base, with(swap(`"required"`, `"retired":true,"required"`), nil), nil},
		{"undo retiring", with(swap(`"required"`, `"retired":true,"required"`), nil), base, nil},
		{"widen an enum", base, with(swap(`"b"]`, `"b","c"]`), nil), nil},
		{"change an annotation", base, with(swap(`"maxLength"`, `"title":"X","maxLength"`), nil), nil},
		{"unflag a field", base, with(swap(`,"x-nava-filterable":true`, ""), nil), nil},

		{"remove categories", base, with("", nil), []string{"/categories"}},
		{"remove an item", with(items(hw+`,"software":{"properties":{}}`), nil), base, []string{"/categories/items/software"}},
		{"remove a field", base, with(items(`"hardware":{"properties":{}}`), nil), []string{x}},
		{"change a type", with(oneField(`{"type":"string"}`), nil), with(oneField(`{"type":"integer"}`), nil), []string{x + "/type"}},
		{"narrow an enum", base, with(swap(`["a","b"]`, `["a"]`), nil), []string{x + "/enum"}},
		{"change a keyword", base, with(swap(`"maxLength":5`, `"maxLength":6`), nil), []string{x + "/maxLength"}},
		{"change the selector", with(items(hw), func(s map[string]any) { props(s)["kind"] = prop(s, "category") }),
			with(strings.Replace(items(hw), `"field":"category"`, `"field":"kind"`, 1), func(s map[string]any) { props(s)["kind"] = prop(s, "category") }), []string{"/categories/field"}},
		{"move a shared field into a category", with(items(hw), func(s map[string]any) { props(s)["y"] = map[string]any{"type": "string"} }),
			with(swap(`"properties":{`, `"properties":{"y":{"type":"string"},`), nil), []string{"/schema/properties/y"}},
		{"move a category field to the shared ones", base, with(items(`"hardware":{"properties":{}}`), func(s map[string]any) {
			props(s)["x"] = map[string]any{"type": "string", "enum": []any{"a", "b"}, "maxLength": 5, "x-nava-filterable": true}
		}), []string{x}},
		{"narrow the selector's enum", base, with(items(hw), func(s map[string]any) { prop(s, "category")["enum"] = []any{"hardware"} }), []string{"/schema/properties/category/enum"}},
	} {
		class, paths, err := metadata.Classify(mustCompileNew(t, c.prev), mustCompileNew(t, c.next))
		wantClass := metadata.Compatible
		if c.want != nil {
			wantClass = metadata.Breaking
		}
		if err != nil || class != wantClass || !slices.Equal(paths, c.want) {
			t.Errorf("%s: %s %q %v, want %s %q", c.name, class, paths, err, wantClass, c.want)
		}
	}

	// ADR-006 D8 holds for a flagged category field.
	_, _, err := metadata.Classify(mustCompileNew(t, with(oneField(`{"type":"string","x-nava-filterable":true}`), nil)),
		mustCompileNew(t, with(oneField(`{"type":"integer","x-nava-filterable":true}`), nil)))
	refused, ok := errors.AsType[*metadata.RefusalError](err)
	if !ok || refused.Code != metadata.RefusalFilterableTypeChange || !slices.Equal(refused.Paths, []string{x}) {
		t.Errorf("a flagged field's type change = %v", err)
	}
}

func TestLayoutWithCategories(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, layout string
		want         []string
	}{
		{"category fields placed", `{"format":1,"pinned":["model"],"sections":[{"key":"a","title":"A","fields":["vlan"]}]}`, nil},
		{"no portal form", `{"format":1}`, nil},
		{"portal with every required field", `{"format":1,"portal":{"fields":["title","model","release","vendor"]}}`, nil},
		{"portal missing some", `{"format":1,"portal":{"fields":["title","model"]}}`,
			[]string{"/layout/portal/fields required:release", "/layout/portal/fields required:vendor"}},
		{"unknown property", `{"format":1,"pinned":["nope"]}`, []string{"/layout/pinned/0 unknown_property"}},
	} {
		d := catDefinition(t, goodCategories)
		l, err := metadata.ParseLayout(json.RawMessage(c.layout))
		if err != nil {
			t.Fatal(err)
		}
		d.Layout = l
		_, err = metadata.CompileNew(d)
		if c.want == nil {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if got := layoutErrors(t, err); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCheckStorableRefusesNULInCategories(t *testing.T) {
	t.Parallel()
	err := metadata.CheckStorable([]byte(`{"title":"\u0000"}`), []byte(oneField(`{"title":"\u0000"}`)))
	if got, want := invalidPaths(t, err), []string{"/categories/items/hardware/properties/x/title", "/schema/title"}; !slices.Equal(got, want) {
		t.Errorf("paths = %q, want %q", got, want)
	}
}
