package metadata_test

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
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
