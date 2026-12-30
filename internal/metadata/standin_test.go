package metadata_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// numberKeywords are the keywords the jsonschema library reads a number from.
func numberKeywords() []string {
	return []string{
		"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf",
		"minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties",
	}
}

// compileWith compiles a type whose property n has the schema.
func compileWith(t *testing.T, schema map[string]any) (*metadata.Compiled, error) {
	t.Helper()
	s := baseSchema()
	props(s)["n"] = schema
	return metadata.CompileNew(baseDefinition(t, s))
}

// Compiling a type costs little whatever numbers its rules have (TICK-1953):
// the library took 0.1 seconds or more for each 1e999999.
func TestCompilingLongNumbersIsCheap(t *testing.T) {
	const most = 8 << 20
	for _, kw := range numberKeywords() {
		t.Run(kw, func(t *testing.T) {
			var err error
			schema := repeated("anyOf", 8, func(int) map[string]any { return map[string]any{kw: json.Number("1e999999")} })
			if got := allocated(func() { _, err = compileWith(t, schema) }); got > most {
				t.Errorf("allocates %d MB, want at most %d", got>>20, most>>20)
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
	// The library also reads the numbers of a list that must be unique, and
	// those of schemas nothing refers to.
	for name, schema := range map[string]map[string]any{
		"required":          {"required": slices.Repeat([]any{json.Number("1e999999")}, 25)},
		"type":              {"type": slices.Repeat([]any{json.Number("1e999999")}, 25)},
		"dependentRequired": {"dependentRequired": map[string]any{"a": slices.Repeat([]any{json.Number("1e999999")}, 25)}},
		"definitions":       {"definitions": map[string]any{"a": repeated("anyOf", 8, func(int) map[string]any { return map[string]any{"multipleOf": json.Number("1e999999")} })}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := allocated(func() { _, _ = compileWith(t, schema) }); got > most {
				t.Errorf("allocates %d MB, want at most %d", got>>20, most>>20)
			}
		})
	}
}

// A type is accepted or refused, in the same places, however its numbers are
// written: short, as the library reads them itself, or long.
func TestLongNumbersInATypeAreJudgedByValue(t *testing.T) {
	zeros := strings.Repeat("0", 100)
	spellings := map[string][]string{
		"0":    {"0e5", "0." + zeros, "-0." + zeros},
		"3":    {"3e0", "3." + zeros, "300e-2"},
		"-3":   {"-3e0", "-3." + zeros},
		"2.5":  {"25e-1", "2.5" + zeros},
		"-2.5": {"-25e-1", "-2.5" + zeros},
	}
	for _, kw := range numberKeywords() {
		for short, long := range spellings {
			_, want := compileWith(t, map[string]any{kw: json.Number(short)})
			for _, n := range long {
				if _, got := compileWith(t, map[string]any{kw: json.Number(n)}); fmt.Sprint(got) != fmt.Sprint(want) {
					t.Errorf("%s: %.20s: %v, want %v as for %s", kw, n, got, want, short)
				}
			}
		}
	}
	const at = "/schema/properties/n"
	for name, tc := range map[string]struct {
		schema map[string]any
		want   []string
	}{
		"equal in required": {
			map[string]any{"required": []any{json.Number("1e70"), json.Number("10e69")}},
			[]string{at + "/required", at + "/required/0", at + "/required/1"},
		},
		"different in required": {
			map[string]any{"required": []any{json.Number("1e70"), json.Number("1e71")}},
			[]string{at + "/required/0", at + "/required/1"},
		},
		"equal to a short number": {
			map[string]any{"required": []any{json.Number("100"), json.Number("1e2")}},
			[]string{at + "/required", at + "/required/0", at + "/required/1"},
		},
		"no schema":                   {map[string]any{"not": json.Number("1e70")}, []string{at + "/not"}},
		"no text":                     {map[string]any{"title": json.Number("1e70")}, []string{at + "/title"}},
		"too large to read, length":   {map[string]any{"maxLength": json.Number("1e2000000")}, []string{at + "/maxLength"}},
		"too large to read, multiple": {map[string]any{"multipleOf": json.Number("1e2000000")}, []string{at + "/multipleOf"}}, // the library panics
	} {
		t.Run(name, func(t *testing.T) {
			_, err := compileWith(t, tc.schema)
			if err == nil {
				t.Fatal("the type is accepted")
			}
			if got := invalidPaths(t, err); !slices.Equal(got, tc.want) {
				t.Errorf("paths %v, want %v", got, tc.want)
			}
		})
	}
	if _, err := compileWith(t, map[string]any{"minimum": json.Number("1e2000000")}); err != nil {
		t.Errorf("a minimum too large to read: %v, want no problem", err)
	}
}

// The rules of a type keep their real numbers, also a const, an enum, a
// default and lengths.
func TestLongNumbersInATypeStillHold(t *testing.T) {
	list := func(n int) []any { return slices.Repeat([]any{"x"}, n) }
	for name, tc := range map[string]struct {
		schema    map[string]any
		good, bad any
	}{
		"minimum":    {map[string]any{"minimum": json.Number("1e70")}, json.Number("1e70"), json.Number("9e69")},
		"multipleOf": {map[string]any{"multipleOf": json.Number("3e70")}, json.Number("6e70"), json.Number("4e70")},
		"const":      {map[string]any{"const": json.Number("1e70")}, json.Number("10e69"), json.Number("1")},
		"const list": {map[string]any{"const": []any{map[string]any{"minimum": json.Number("1e70")}}}, []any{map[string]any{"minimum": json.Number("1e70")}}, []any{map[string]any{"minimum": json.Number("1")}}},
		"enum":       {map[string]any{"enum": []any{json.Number("1e70"), json.Number("1e71")}}, json.Number("1e71"), json.Number("1e72")},
		"maxLength":  {map[string]any{"maxLength": json.Number("0.2e1")}, "ab", "abc"},
		"minItems":   {map[string]any{"minItems": json.Number("2." + strings.Repeat("0", 90))}, list(2), list(1)},
		"named as keywords": {
			map[string]any{"type": "object", "properties": map[string]any{"maxLength": map[string]any{"const": json.Number("1e70")}}},
			map[string]any{"maxLength": json.Number("1e70")}, map[string]any{"maxLength": json.Number("0")},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got, _ := validateAgainst(t, tc.schema, tc.good); len(got) != 0 {
				t.Errorf("%v: %v, want no problem", tc.good, got)
			}
			if got, _ := validateAgainst(t, tc.schema, tc.bad); len(got) != 1 {
				t.Errorf("%v: %v, want one problem", tc.bad, got)
			}
		})
	}
	c, err := compileWith(t, map[string]any{"type": "number", "minimum": json.Number("1e70"), "default": json.Number("2e70")})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.ApplyDefaults(map[string]any{})["n"]; got != json.Number("2e70") {
		t.Errorf("default %v, want 2e70", got)
	}
	if _, err := compileWith(t, map[string]any{"type": "number", "minimum": json.Number("1e70"), "default": json.Number("1")}); err == nil {
		t.Error("a default below the minimum is accepted")
	}
}
