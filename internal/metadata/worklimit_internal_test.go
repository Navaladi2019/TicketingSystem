package metadata

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// limitedType is a type whose field l has the schema.
func limitedType(t testing.TB, schema string) *Compiled {
	t.Helper()
	c, err := CompileNew(Definition{
		Key: "ticket", NumberPrefix: "TKT", FixedColumns: map[string]string{"state": ColumnState},
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"state":{"type":"string","enum":["open"]},"l":` + schema + `},
			"$defs":{"many":{"allOf":[` + strings.Repeat(`{"maxProperties":9},`, 999) + `{}]},"any":{},"deep":{"type":"array","items":{"anyOf":[{"$ref":"#/$defs/deep"},{"type":"number"}]}},"dyn":{"$dynamicAnchor":"dyn","$ref":"#/$defs/many"}}}`),
		States: StateModel{Initial: "open", States: []string{"open"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func decoded(t testing.TB, text string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// repeatedText is n copies of text with commas in between.
func repeatedText(text string, n int) string {
	return strings.TrimSuffix(strings.Repeat(text+",", n), ",")
}

// A record at the limit is checked in full. With one step less it is refused,
// the count stops there, and that is the only problem.
func TestWorkStopsAtTheLimit(t *testing.T) {
	numbers := make([]string, 300)
	for i := range numbers {
		numbers[i] = strconv.Itoa(i)
	}
	short := "[" + strings.Join(numbers, ",") + "]"
	long := "[" + repeatedText("1"+strings.Repeat("3", 2000), 5) + "]"
	for name, tc := range map[string]struct {
		schema, value string
		want          []FieldError
	}{
		"wrong items in every branch": {`{"anyOf":[` + repeatedText(`{"items":{"type":"string"}}`, 25) + `]}`, "[1,2]",
			[]FieldError{{"/l/0", "type"}, {"/l/1", "type"}}},
		"every branch reads the list": {`{"anyOf":[` + repeatedText(`{"uniqueItems":true,"maxItems":1}`, 20) + `]}`, short,
			[]FieldError{{"/l", "maxItems"}}},
		"divisors above 64 bits": {`{"items":{"anyOf":[` + repeatedText(`{"multipleOf":1000000000000000000000000000000000000003}`, 20) + `]}}`, long,
			[]FieldError{{"/l/0", "multipleOf"}, {"/l/1", "multipleOf"}, {"/l/2", "multipleOf"}, {"/l/3", "multipleOf"}, {"/l/4", "multipleOf"}}},
		"nothing wrong": {`{"uniqueItems":true}`, short, nil},
	} {
		t.Run(name, func(t *testing.T) {
			c := limitedType(t, tc.schema)
			record := map[string]any{"l": decoded(t, tc.value)}
			all := c.schema.work(record, maxWork)
			c.schema.limit = all
			if got := c.Validate(record); !slices.Equal(got, tc.want) {
				t.Errorf("at the limit: %v, want %v", got, tc.want)
			}
			c.schema.limit--
			if got := c.Validate(record); !slices.Equal(got, []FieldError{notChecked()}) {
				t.Errorf("over the limit: %v, want only %v", got, notChecked())
			}
			// One step past a tenth of the work, plus at most what one rule adds.
			if got := c.schema.work(record, all/10); got <= all/10 || got > all*6/10 {
				t.Errorf("counts %d of %d steps with a limit of %d", got, all, all/10)
			}
		})
	}
}

// The count follows every keyword that applies a schema: here one that costs
// at least 999 visits.
func TestWorkFollowsEveryKeyword(t *testing.T) {
	const many = `{"$ref":"#/$defs/many"}`
	for schema, value := range map[string]string{
		many:                                       `1`,
		`{"$dynamicRef":"#dyn"}`:                   `1`,
		`{"allOf":[` + many + `]}`:                 `1`,
		`{"anyOf":[false,` + many + `]}`:           `1`,
		`{"oneOf":[` + many + `]}`:                 `1`,
		`{"not":` + many + `}`:                     `1`,
		`{"if":` + many + `}`:                      `1`,
		`{"if":true,"then":` + many + `}`:          `1`,
		`{"if":false,"else":` + many + `}`:         `1`,
		`{"items":` + many + `}`:                   `[1]`,
		`{"prefixItems":[true,` + many + `]}`:      `[1,2]`,
		`{"contains":` + many + `}`:                `[1]`,
		`{"unevaluatedItems":` + many + `}`:        `[1]`,
		`{"properties":{"a":` + many + `}}`:        `{"a":1}`,
		`{"patternProperties":{"a":` + many + `}}`: `{"a":1}`,
		`{"additionalProperties":` + many + `}`:    `{"a":1}`,
		`{"unevaluatedProperties":` + many + `}`:   `{"a":1}`,
		`{"propertyNames":` + many + `}`:           `{"a":1}`,
		`{"dependentSchemas":{"a":` + many + `}}`:  `{"a":1}`,
	} {
		c := limitedType(t, schema)
		if got := c.schema.work(map[string]any{"l": decoded(t, value)}, maxWork); got < 999*visitWork {
			t.Errorf("%s on %s: %d steps, want at least %d", schema, value, got, 999*visitWork)
		}
	}
}

// The rules that read a whole value cost more for a longer one.
func TestWorkGrowsWithTheValue(t *testing.T) {
	text := strings.Repeat("a", 10_000)
	for schema, value := range map[string]string{
		`{"maxLength":9}`:    `"` + text + `"`,
		`{"pattern":"a+$"}`:  `"` + text + `"`,
		`{"format":"uri"}`:   `"` + text + `"`,
		`{"format":"regex"}`: `"` + text + `"`,
		`{"const":"a"}`:      `"` + strings.Repeat(text, 10) + `"`,
		`{"const":[` + repeatedText("1", 1000) + `]}`:                `[1]`,
		`{"patternProperties":{"a+$":true}}`:                         `{"` + text + `":1}`,
		`{"unevaluatedItems":true}`:                                  `[` + repeatedText("1", 1000) + `]`,
		`{"unevaluatedProperties":true,"minProperties":1}`:           `{"` + text + `":1,"` + text + `b":1}`,
		`{"required":[` + `"` + text[:5000] + `"` + `,"b","c","d"]}`: `{}`,
		`{"dependentRequired":{"a":["b","c","d","e","f"]}}`:          `{"a":1}`,
		`{"dependentRequired":{"` + text + `":[]}}`:                  `{"a":1}`,
		`{"dependentSchemas":{"` + text + `":true}}`:                 `{"a":1}`,
	} {
		c := limitedType(t, schema)
		base := c.schema.work(map[string]any{"l": nil}, maxWork)
		if got := c.schema.work(map[string]any{"l": decoded(t, value)}, maxWork); got < base+100 {
			t.Errorf("%.60s: %d steps, %d for null", schema, got, base)
		}
	}
}

// References that multiply, or nest deeper than the stack allows, are refused;
// before, the first never ended and the second ended the process. A reference
// to itself ends where the library ends it.
func TestReferencesThatMultiplyOrNestAreRefused(t *testing.T) {
	chain := func(length int, link func(next string) string, last string) string {
		schemas := map[string]json.RawMessage{}
		for i := range length {
			schemas["s"+strconv.Itoa(i)] = json.RawMessage(link("#/properties/l/$defs/s" + strconv.Itoa(i+1)))
		}
		schemas["s"+strconv.Itoa(length)] = json.RawMessage(last)
		defs, err := json.Marshal(schemas)
		if err != nil {
			t.Fatal(err)
		}
		return `{"$ref":"#/properties/l/$defs/s0","$defs":` + string(defs) + `}`
	}
	twice := chain(100, func(next string) string { return `{"allOf":[{"$ref":"` + next + `"},{"$ref":"` + next + `"}]}` }, `{}`)
	deep := chain(1000, func(next string) string { return `{"$ref":"` + next + `"}` }, `{"items":{"$ref":"#/properties/l/$defs/s0"}}`)
	nested := func(depth int) string { return strings.Repeat("[", depth) + strings.Repeat("]", depth) }
	for name, tc := range map[string]struct {
		schema, value string
		want          []FieldError
	}{
		"multiply":           {twice, `1`, []FieldError{notChecked()}},
		"nest":               {deep, nested(9000), []FieldError{notChecked()}},
		"nest less":          {deep, nested(50), nil},
		"a deep value alone": {`{"items":{"$ref":"#/properties/l"}}`, nested(3000), nil},
		"itself":             {`{"allOf":[{"$ref":"#/properties/l"}]}`, `1`, []FieldError{{"/l", "schema"}}},
		"itself, dependent":  {`{"dependentSchemas":{"a":{"$ref":"#/properties/l"}}}`, `{"a":1}`, []FieldError{{"/l", "schema"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := limitedType(t, tc.schema).Validate(map[string]any{"l": decoded(t, tc.value)}); !slices.Equal(got, tc.want) {
				t.Errorf("Validate = %v, want %v", got, tc.want)
			}
		})
	}
}

// The library can go as deep as maxNested allows without using up the stack.
func TestDeepestNestingIsSafe(t *testing.T) {
	c := limitedType(t, `{"items":{"$ref":"#/properties/l"}}`)
	c.schema.limit = 1 << 40
	var v any = "x"
	for range maxNested/2 - 10 {
		v = []any{v}
	}
	if got := c.Validate(map[string]any{"l": v}); got != nil {
		t.Errorf("Validate = %v, want none", got)
	}
	for range 20 {
		v = []any{v}
	}
	if got := c.Validate(map[string]any{"l": v}); !slices.Equal(got, []FieldError{notChecked()}) {
		t.Errorf("nested deeper: %v, want only %v", got, notChecked())
	}
}

// For a $dynamicRef the library looks at every open schema, also those around
// other values.
func TestDynamicReferenceCountsTheOpenSchemas(t *testing.T) {
	nested := func(depth int) any { return decoded(t, strings.Repeat("[", depth)+strings.Repeat("]", depth)) }
	work := func(schema string, depth int) int64 {
		return limitedType(t, schema).schema.work(map[string]any{"l": nested(depth)}, maxWork)
	}
	const dynamic, plain = `{"items":{"$ref":"#/properties/l"},"allOf":[{"$dynamicRef":"#dyn"}]}`, `{"items":{"$ref":"#/properties/l"},"allOf":[{"$ref":"#/$defs/dyn"}]}`
	if d, p := work(dynamic, 100), work(plain, 100); d < p+100*100*scopeWork {
		t.Errorf("$dynamicRef: %d steps, $ref: %d, want at least %d more", d, p, 100*100*scopeWork)
	}
}

// A category's own schema has the limit too.
func TestWorkLimitCoversCategories(t *testing.T) {
	c, err := CompileNew(Definition{
		Key: "ticket", NumberPrefix: "TKT", FixedColumns: map[string]string{"state": ColumnState},
		Schema:     json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"state":{"type":"string","enum":["open"]},"kind":{"type":"string","enum":["a"]}}}`),
		States:     StateModel{Initial: "open", States: []string{"open"}},
		Categories: json.RawMessage(`{"format":1,"field":"kind","items":{"a":{"properties":{"l":{"allOf":[` + repeatedText(`{"uniqueItems":true}`, 1000) + `]}}}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	list := decoded(t, "["+repeatedText("1", 100_000)+"]")
	if got := c.Validate(map[string]any{"kind": "a", "l": list}); !slices.Equal(got, []FieldError{notChecked()}) {
		t.Errorf("Validate = %v, want only %v", got, notChecked())
	}
}

// A type with ordinary rules and the longest record the API takes stays far
// below the limit.
func TestOrdinaryRecordsAreFarBelowTheLimit(t *testing.T) {
	const size = 1 << 20
	for name, tc := range map[string]struct{ schema, value string }{
		"tags":        {`{"type":"array","items":{"type":"string"}}`, "[" + repeatedText(`""`, size/3) + "]"},
		"numbers":     {`{"type":"array","items":{"type":"integer"}}`, "[" + repeatedText(`1`, size/2) + "]"},
		"description": {`{"type":"string","minLength":1,"pattern":"^[^<>]*$"}`, `"` + strings.Repeat("a", size) + `"`},
	} {
		used := limitedType(t, tc.schema).schema.work(map[string]any{"l": decoded(t, tc.value)}, maxWork)
		t.Logf("%s: %d steps, %.1f%% of the limit", name, used, float64(used)*100/maxWork)
		if used > maxWork/10 {
			t.Errorf("%s: %d steps, more than a tenth of the limit", name, used)
		}
	}
}

// The seed types cap every text, so their longest records are short.
func TestSeedTypesAreFarBelowTheLimit(t *testing.T) {
	for _, key := range TemplateKeys() {
		d, err := Template(key)
		if err != nil {
			t.Fatal(err)
		}
		c, err := CompileNew(d)
		if err != nil {
			t.Fatal(err)
		}
		record := map[string]any{"short_description": strings.Repeat("a", 160), "description": strings.Repeat("a", 32_000)}
		if got := c.schema.work(record, maxWork); got > maxWork/1000 {
			t.Errorf("%s: %d steps, more than a thousandth of the limit", key, got)
		}
	}
}

// The defaults of a type share the limit of one validation. A new type over it
// is refused at the default that goes over, where a wrong default is reported
// too. A published one is still read, without checking that default: here one
// is wrong, which shows that nothing checked it.
func TestDefaultsOverTheWorkLimit(t *testing.T) {
	// The library stops at the first branch of the anyOf; the count goes on.
	heavy := func(levels int) string {
		schemas := `"s` + strconv.Itoa(levels) + `":{}`
		for i := range levels {
			next := `{"$ref":"#/$defs/s` + strconv.Itoa(i+1) + `"}`
			schemas += `,"s` + strconv.Itoa(i) + `":{"allOf":[` + next + `,` + next + `]}`
		}
		return schemas
	}
	const field = `{"anyOf":[true,{"$ref":"#/$defs/s0"}],"default":1}`
	const wrong = `{"const":2,"anyOf":[true,{"$ref":"#/$defs/s0"}],"default":1}`
	definition := func(levels int, fields ...string) Definition {
		properties := `"state":{"type":"string","enum":["open"]}`
		for i, schema := range fields {
			properties += `,"f` + strconv.Itoa(i) + `":` + schema
		}
		return Definition{
			Key: "ticket", NumberPrefix: "TKT", FixedColumns: map[string]string{"state": ColumnState},
			Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` + properties + `},"$defs":{` + heavy(levels) + `}}`),
			States: StateModel{Initial: "open", States: []string{"open"}},
		}
	}
	for name, tc := range map[string]struct {
		new, published Definition
		refused        bool
	}{
		"one default over the limit":     {definition(100, field), definition(100, wrong), true},
		"one default below it":           {definition(15, field), definition(15, field), false},
		"many that are over it in total": {definition(15, slices.Repeat([]string{field}, 64)...), definition(15, append(slices.Repeat([]string{field}, 63), wrong)...), true},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := CompileNew(tc.new)
			invalid, _ := errors.AsType[*ErrInvalidDefinition](err)
			switch {
			case !tc.refused && err != nil:
				t.Errorf("a new type: %v, want no error", err)
			case tc.refused && (invalid == nil || len(invalid.Paths) != 1 || !strings.HasPrefix(invalid.Paths[0], "/schema/properties/f") || !strings.HasSuffix(invalid.Paths[0], "/default")):
				t.Errorf("a new type: %v, want one default refused", err)
			}
			if again, _ := errors.AsType[*ErrInvalidDefinition](func() error { _, err := CompileNew(tc.new); return err }()); invalid != nil && !slices.Equal(again.Paths, invalid.Paths) {
				t.Errorf("a new type: %v, then %v", invalid.Paths, again.Paths)
			}
			c, err := Compile(tc.published)
			if err != nil {
				t.Fatalf("a published type: %v, want no error", err)
			}
			if got := c.ApplyDefaults(nil)["f0"]; got != json.Number("1") {
				t.Errorf("a published type gives the default %v, want 1", got)
			}
		})
	}
}

// A field that takes too much work to check accepts no empty text: a record
// that holds one is refused as well. The library would stop at the first branch.
func TestAcceptsEmptyTextIsLimited(t *testing.T) {
	c := limitedType(t, `{"anyOf":[true,`+repeatedText(`{"$ref":"#/$defs/many"}`, 1500)+`]}`)
	if ok, err := c.AcceptsEmptyText("l"); ok || err != nil {
		t.Errorf("too much work: %v, %v; want false", ok, err)
	}
	c = limitedType(t, `{"anyOf":[true,{"$ref":"#/$defs/many"}]}`)
	if ok, err := c.AcceptsEmptyText("l"); !ok || err != nil {
		t.Errorf("a schema of 1,000 branches: %v, %v; want true", ok, err)
	}
}

// The order in which Go gives a map's members doesn't change the count.
func TestWorkIsTheSameEveryTime(t *testing.T) {
	c := limitedType(t, `{"patternProperties":{"a":{"type":"string"},"b":{"minimum":1}},"additionalProperties":{"enum":[1,[2]]},"dependentRequired":{"a":["x"],"b":["y"]}}`)
	record := map[string]any{"l": decoded(t, `{"a":1,"b":2,"ab":[3],"c":"x","d":[2],"e":{"f":1}}`)}
	want := c.schema.work(record, maxWork)
	for range 50 {
		if got := c.schema.work(maps.Clone(record), maxWork); got != want {
			t.Fatalf("%d steps, then %d", want, got)
		}
	}
}
