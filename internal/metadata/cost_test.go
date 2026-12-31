package metadata_test

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// allocated is the number of bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// longNumbers are 24 numbers of about 1,000 characters, and 0.
func longNumbers() []any {
	out := make([]any, 0, 25)
	for i := range 24 {
		out = append(out, json.Number(fmt.Sprintf("0.%0990d%d", 7, i+10)))
	}
	return append(out, json.Number("0"))
}

// The numbers a type allows are read when it is compiled, not once per
// comparison (TICK-1953): 2,000 zeros took 1.1 seconds, 60,000 took 33.
func TestComparingWithLongAllowedNumbersIsCheap(t *testing.T) {
	const zeros = 2000
	const most = 32 << 20 // 150 MB before; the library's 48,000 anyOf errors take 20 MB of the const case
	list := make([]any, zeros)
	for i := range list {
		list[i] = json.Number("0")
	}
	oneOf := make([]any, 0, 25)
	for _, n := range longNumbers() {
		oneOf = append(oneOf, map[string]any{"const": n})
	}
	for name, items := range map[string]map[string]any{
		"enum":  {"enum": longNumbers()},
		"const": {"anyOf": oneOf},
	} {
		t.Run(name, func(t *testing.T) {
			s := baseSchema()
			props(s)["l"] = map[string]any{"type": "array", "items": items}
			c, err := metadata.CompileNew(baseDefinition(t, s))
			if err != nil {
				t.Fatal(err)
			}
			var got []metadata.FieldError
			n := allocated(func() { got = c.Validate(map[string]any{"title": "x", "state": "open", "l": list}) })
			if len(got) != 0 {
				t.Errorf("Validate = %v, want none", got)
			}
			if n > most {
				t.Errorf("%d zeros allocate %d MB, want at most %d", zeros, n>>20, most>>20)
			}
		})
	}
}

// A value that can't equal an allowed one, whatever its numbers, is refused
// without reading them.
func TestValueOfAnotherShapeIsRefusedCheaply(t *testing.T) {
	const most = 8 << 20
	const branches = 25
	list := make([]any, 40_000)
	members := make(map[string]any, len(list))
	for i := range list {
		list[i] = json.Number("1")
		members[fmt.Sprint("m", i)] = list[i]
	}
	long := json.Number("7." + strings.Repeat("3", 900_000)) // the point makes reading it allocate
	for name, tc := range map[string]struct {
		value any
		allow func(i int) any
	}{
		"list, consts of one item":        {list, func(i int) any { return []any{i} }},
		"object, consts of one member":    {members, func(i int) any { return map[string]any{"m0": i} }},
		"list, consts are objects":        {list, func(i int) any { return map[string]any{"m0": i} }},
		"list in a list, same outer size": {[]any{list}, func(i int) any { return []any{[]any{i}} }},
		"object, consts of another name":  {map[string]any{"a": list}, func(i int) any { return map[string]any{"b": i} }},
		"long number, consts are strings": {long, func(i int) any { return fmt.Sprint(i) }},
		"long number in a list, strings":  {[]any{long}, func(i int) any { return []any{fmt.Sprint(i)} }},
	} {
		t.Run(name, func(t *testing.T) {
			anyOf := make([]any, branches)
			for i := range anyOf {
				anyOf[i] = map[string]any{"const": tc.allow(i)}
			}
			s := baseSchema()
			props(s)["l"] = map[string]any{"anyOf": anyOf}
			c, err := metadata.CompileNew(baseDefinition(t, s))
			if err != nil {
				t.Fatal(err)
			}
			var got []metadata.FieldError
			n := allocated(func() { got = c.Validate(map[string]any{"title": "x", "state": "open", "l": tc.value}) })
			if len(got) != 1 || got[0].Code != "const" {
				t.Errorf("Validate = %v, want one const problem", got)
			}
			if n > most {
				t.Errorf("allocates %d MB, want at most %d", n>>20, most>>20)
			}
		})
	}
}

// Validate refuses a value for the same reasons, in the same places, whoever
// compares it: a value outside its enum or const gives that problem and no
// other of the same schema.
func TestAllowedValueProblems(t *testing.T) {
	s := baseSchema()
	for name, p := range map[string]map[string]any{
		"num":    {"enum": []any{json.Number("1"), json.Number("2.50")}, "minimum": 2},
		"mixed":  {"enum": []any{nil, true, "1", json.Number("1e2"), []any{json.Number("1"), "a"}, map[string]any{"k": json.Number("1")}}},
		"id":     {"type": "string", "enum": []any{"x", "7b0c2a52-31b5-4f4e-8a3e-0f3e3f0a1b11"}, "format": "uuid"},
		"fixed":  {"const": json.Number("3")},
		"both":   {"const": "a", "enum": []any{"b"}},
		"viaRef": {"$ref": "#/$defs/small"},
		"choice": {"oneOf": []any{map[string]any{"enum": []any{1, 2}}, map[string]any{"enum": []any{2, 3}}}},
		"hugeXp": {"enum": []any{json.Number("1e2000000")}},
	} {
		props(s)[name] = p
	}
	s["$defs"] = map[string]any{"small": map[string]any{"enum": []any{1, 2}}}
	c := mustCompile(t, baseDefinition(t, s))
	for _, tc := range []struct{ field, value, want string }{
		{"num", `2.5`, ""},
		{"num", `25e-1`, ""},
		{"num", `1.0`, "minimum"},
		{"num", `0`, "enum"}, // and not minimum too
		{"num", `"2.5"`, "enum"},
		{"mixed", `null`, ""},
		{"mixed", `true`, ""},
		{"mixed", `false`, "enum"},
		{"mixed", `"1"`, ""},
		{"mixed", `1`, "enum"},
		{"mixed", `100.0`, ""},
		{"mixed", `[1.0,"a"]`, ""},
		{"mixed", `[1.0]`, "enum"},
		{"mixed", `["a",1]`, "enum"},
		{"mixed", `{"k":1.0}`, ""},
		{"mixed", `{"k":2}`, "enum"},
		{"mixed", `{"j":1}`, "enum"},
		{"id", `"7b0c2a52-31b5-4f4e-8a3e-0f3e3f0a1b11"`, ""},
		{"id", `"x"`, "format"},
		{"id", `"y"`, "enum"},
		{"id", `1`, "type"},
		{"fixed", `3.0`, ""},
		{"fixed", `4`, "const"},
		{"both", `"b"`, "const"},
		{"both", `"a"`, "enum"},
		{"viaRef", `2.0`, ""},
		{"viaRef", `3`, "enum"},
		{"choice", `1`, ""},
		{"choice", `2`, "oneOf"},
		{"choice", `4`, "enum"},
		{"hugeXp", `1e2000000`, "enum"}, // too large to compare: equals nothing
	} {
		var v any
		dec := json.NewDecoder(strings.NewReader(tc.value))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		var want []metadata.FieldError
		if tc.want != "" {
			want = []metadata.FieldError{{Path: "/" + tc.field, Code: tc.want}}
		}
		if got := c.Validate(map[string]any{"title": "x", "state": "open", tc.field: v}); !slices.Equal(got, want) {
			t.Errorf("%s = %s: %v, want %v", tc.field, tc.value, got, want)
		}
	}
}

// validateAgainst validates value against a type whose field l has the schema,
// and gives the problems and the bytes Validate allocates.
func validateAgainst(t *testing.T, schema map[string]any, value any) ([]metadata.FieldError, uint64) {
	t.Helper()
	s := baseSchema()
	props(s)["l"] = schema
	c, err := metadata.CompileNew(baseDefinition(t, s))
	if err != nil {
		t.Fatal(err)
	}
	var got []metadata.FieldError
	n := allocated(func() { got = c.Validate(map[string]any{"title": "x", "state": "open", "l": value}) })
	return got, n
}

// repeated has n subschemas under keyword, allOf or anyOf.
func repeated(keyword string, n int, branch func(i int) map[string]any) map[string]any {
	branches := make([]any, n)
	for i := range branches {
		branches[i] = branch(i)
	}
	return map[string]any{keyword: branches}
}

// Each check of a number reads a long one in linear time, and an exponent
// costs nothing (TICK-1953). With 900,000 digits each took 5 to 7 seconds, and
// each 1e999999 took 0.1.
func TestNumberChecksAreCheap(t *testing.T) {
	const most = 4 << 20
	digits := strings.Repeat("3", 20_000)
	distinct := make([]any, 20)
	for i := range distinct {
		distinct[i] = json.Number(fmt.Sprint(digits, i+10))
	}
	for name, tc := range map[string]struct {
		schema  map[string]any
		problem string // of both numbers
	}{
		"integer":          {map[string]any{"type": "integer"}, ""},
		"minimum":          {map[string]any{"minimum": 1}, ""},
		"maximum":          {map[string]any{"maximum": 1}, "maximum"},
		"exclusiveMinimum": {map[string]any{"exclusiveMinimum": 1}, ""},
		"exclusiveMaximum": {map[string]any{"exclusiveMaximum": 1}, "exclusiveMaximum"},
		"multipleOf":       {map[string]any{"multipleOf": 11}, "multipleOf"},
	} {
		for what, value := range map[string]json.Number{"digits": json.Number(digits + "4"), "exponent": "1e999999"} {
			t.Run(name+"/"+what, func(t *testing.T) {
				got, n := validateAgainst(t, repeated("allOf", 25, func(int) map[string]any { return tc.schema }), value)
				if (tc.problem == "") != (len(got) == 0) || len(got) > 0 && got[0].Code != tc.problem {
					t.Errorf("Validate = %v, want problem %q", got, tc.problem)
				}
				if n > most {
					t.Errorf("allocates %d MB, want at most %d", n>>20, most>>20)
				}
			})
		}
	}
	for name, value := range map[string]any{"distinct": distinct, "in lists": []any{distinct[:10], append(slices.Clone(distinct[:9]), distinct[10])}} {
		t.Run("uniqueItems/"+name, func(t *testing.T) {
			got, n := validateAgainst(t, map[string]any{"uniqueItems": true}, value)
			if len(got) != 0 {
				t.Errorf("Validate = %v, want none", got)
			}
			if n > most {
				t.Errorf("allocates %d MB, want at most %d", n>>20, most>>20)
			}
		})
	}
}

// A long number is read once per validation, not once per subschema: with
// 2,000 branches, 900,000 digits took 5.3 seconds.
func TestLongNumberIsReadOnceForAllBranches(t *testing.T) {
	const branches = 400
	const most = 2 << 20
	long := json.Number("7." + strings.Repeat("3", 30_000)) // the point makes reading it allocate
	for name, tc := range map[string]struct {
		value  any
		branch func(i int) map[string]any
		want   string
	}{
		"const":         {long, func(i int) map[string]any { return map[string]any{"const": i} }, "const"},
		"const in list": {[]any{long}, func(i int) map[string]any { return map[string]any{"const": []any{i}} }, "const"},
		"integer":       {long, func(int) map[string]any { return map[string]any{"type": "integer"} }, "type"},
		"multipleOf":    {long, func(i int) map[string]any { return map[string]any{"multipleOf": 2*i + 3} }, "multipleOf"},
		"minimum":       {long, func(i int) map[string]any { return map[string]any{"minimum": i + 8} }, "minimum"},
	} {
		t.Run(name, func(t *testing.T) {
			got, n := validateAgainst(t, repeated("anyOf", branches, tc.branch), tc.value)
			if len(got) != 1 || got[0].Code != tc.want {
				t.Errorf("Validate = %v, want one %s problem", got, tc.want)
			}
			if n > most {
				t.Errorf("allocates %d MB, want at most %d", n>>20, most>>20)
			}
		})
	}
}

// A list of long numbers against very many multipleOfs, 60 of 16,000 digits
// against the 1,650 that fit in a type, took 32 seconds and 2.1 GB: each
// branch read the rest of each number again, slowly.
func TestManyLongNumbersAgainstManyDivisorsAreCheap(t *testing.T) {
	const most = 128 << 20 // most of it is the library's 99,000 anyOf errors
	list := make([]any, 60)
	for i := range list {
		list[i] = json.Number(strconv.Itoa(i+1) + strings.Repeat("3", 16_000))
	}
	branches := repeated("anyOf", 1650, func(i int) map[string]any {
		return map[string]any{"multipleOf": json.Number(strconv.Itoa(1_000_000_000_000_000_001 + 2*i))}
	})
	got, n := validateAgainst(t, map[string]any{"type": "array", "items": branches}, list)
	if len(got) != len(list) || got[0].Code != "multipleOf" {
		t.Errorf("Validate gives %d problems, want one multipleOf for each of %d numbers", len(got), len(list))
	}
	if n > most {
		t.Errorf("allocates %d MB, want at most %d", n>>20, most>>20)
	}
}

// The checks of a number give these problems, on long numbers too. The last
// ones are numbers too large to read: they made the library panic.
func TestNumberCheckProblems(t *testing.T) {
	zeros := strings.Repeat("0", 100)
	for _, tc := range []struct{ schema, value, want string }{
		{`{"type":"integer"}`, `1.0`, ""},
		{`{"type":"integer"}`, `15e-1`, "type"},
		{`{"type":"integer"}`, `1.` + zeros, ""},
		{`{"type":"integer"}`, `1.` + zeros + `1`, "type"},
		{`{"type":"integer"}`, `"1"`, "type"},
		{`{"type":"integer","enum":[1.5]}`, `1.5`, "type"}, // and not enum
		{`{"type":["integer","string"]}`, `"1"`, ""},
		{`{"type":["integer","string"]}`, `1.5`, "type"},
		{`{"type":["integer","number"]}`, `1.5`, ""},
		{`{"minimum":-1.5}`, `-1.5`, ""},
		{`{"minimum":-1.5}`, `-1.50` + zeros + `1`, "minimum"},
		{`{"minimum":-1.5}`, `"x"`, ""},
		{`{"exclusiveMinimum":0}`, `-0.0`, "exclusiveMinimum"},
		{`{"maximum":100}`, `1e2`, ""},
		{`{"maximum":100}`, `1` + zeros, "maximum"},
		{`{"exclusiveMaximum":100}`, `99.9` + zeros, ""},
		{`{"exclusiveMaximum":100}`, `100`, "exclusiveMaximum"},
		{`{"multipleOf":0.01}`, `4.35`, ""},
		{`{"multipleOf":0.01}`, `4.355`, "multipleOf"},
		{`{"multipleOf":7}`, `7` + zeros, ""},
		{`{"multipleOf":7}`, `7` + zeros + `1`, "multipleOf"},
		{`{"uniqueItems":true}`, `[1,1.` + zeros + `]`, "uniqueItems"},
		{`{"uniqueItems":true}`, `[1,"1",true,null,[1],{"a":1}]`, ""},
		{`{"uniqueItems":true}`, `[{"a":1,"b":[2]},{"b":[2.0],"a":1.0}]`, "uniqueItems"},
		{`{"uniqueItems":true}`, `[["a","b"],["a,b"],["ab"]]`, ""},
		{`{"minimum":1}`, `1e2000000`, "minimum"},
		{`{"multipleOf":2}`, `[1e2000000]`, ""},
		{`{"items":{"multipleOf":2}}`, `[1e2000000]`, "multipleOf"},
		{`{"uniqueItems":true}`, `[1e2000000,1e2000000]`, ""},
	} {
		var schema map[string]any
		var value any
		for text, into := range map[string]any{tc.schema: &schema, tc.value: &value} {
			dec := json.NewDecoder(strings.NewReader(text))
			dec.UseNumber()
			if err := dec.Decode(into); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := validateAgainst(t, schema, value)
		var code string
		if len(got) > 0 {
			code = got[0].Code
		}
		if len(got) > 1 || code != tc.want {
			t.Errorf("%s on %.40s: %v, want %q", tc.schema, tc.value, got, tc.want)
		}
	}
}

// Every rule finds its number in the document, whatever the property is
// called, and a long default is checked as a long value is.
func TestNumberRulesAnywhere(t *testing.T) {
	long := json.Number("7" + strings.Repeat("0", 100))
	s := baseSchema()
	names := []string{"a/b", "a~b", "a~1b", "a%2Fb", "a b", "ü", "0", ""}
	for _, name := range names {
		props(s)[name] = map[string]any{"allOf": []any{map[string]any{"minimum": 5, "multipleOf": 7}}, "default": long}
	}
	c := mustCompile(t, baseDefinition(t, s))
	for _, name := range names {
		for value, want := range map[json.Number]int{long: 0, "7": 0, "8": 1, "4": 2, long[:100] + "1": 1} {
			if got := c.Validate(map[string]any{"title": "x", "state": "open", name: value}); len(got) != want {
				t.Errorf("%q = %.10s: %v, want %d problems", name, value, got, want)
			}
		}
	}
	s["$id"] = "urn:example:ticket"
	s["$defs"] = map[string]any{"by pointer": map[string]any{"minimum": 5}, "by anchor": map[string]any{"$anchor": "seven", "multipleOf": 7}}
	props(s)["refs"] = map[string]any{"allOf": []any{map[string]any{"$ref": "#/$defs/by%20pointer"}, map[string]any{"$ref": "#seven"}}}
	c = mustCompile(t, baseDefinition(t, s))
	if got := c.Validate(map[string]any{"title": "x", "state": "open", "refs": json.Number("4")}); len(got) != 2 {
		t.Errorf("through $ref: %v, want 2 problems", got)
	}
	prop(s, "ü")["default"] = long[:100] + "1"
	_, err := metadata.Compile(baseDefinition(t, s))
	wantPath(t, err, "/schema/properties/ü/default")
}
