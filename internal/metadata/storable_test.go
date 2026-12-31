package metadata_test

import (
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// TICK-1121: PostgreSQL's jsonb refuses a \u0000 escape (22P05). The audit
// entry of a create or publish reads the schema back as jsonb, so a NUL that
// reached the insert gave a 500. CheckStorable refuses it with the pointer.
func TestCheckStorableRefusesNUL(t *testing.T) {
	const tail = `,"properties":{"state":{"type":"string","enum":["open","closed"]}}}`
	cases := []struct {
		name, raw string
		want      []string
	}{
		{"in a description", `{"type":"object","description":"x\u0000y"` + tail, []string{"/schema/description"}},
		{"in an enum value", `{"type":"object","properties":{"state":{"type":"string","enum":["open","cl\u0000sed"]}}}`, []string{"/schema/properties/state/enum/1"}},
		{"in a property name", `{"type":"object","properties":{"a\u0000b":{"type":"string"}}}`, []string{"/schema/properties/a\x00b"}},
		{"in a name with a slash", `{"type":"object","properties":{"a/\u0000":{"type":"string"}}}`, []string{"/schema/properties/a~1\x00"}},
		{"two of them", `{"type":"object","title":"\u0000","description":"\u0000"` + tail, []string{"/schema/description", "/schema/title"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := metadata.CheckStorable([]byte(c.raw), nil)
			var ie *metadata.ErrInvalidDefinition
			if !errors.As(err, &ie) {
				t.Fatalf("CheckStorable = %v, want *ErrInvalidDefinition", err)
			}
			if !slices.Equal(ie.Paths, c.want) {
				t.Errorf("paths = %q, want %q", ie.Paths, c.want)
			}
		})
	}
}

// TICK-1956: so does a number outside PostgreSQL's numeric.
func TestCheckStorableRefusesNumbersOutOfRange(t *testing.T) {
	err := metadata.CheckStorable(
		[]byte(`{"properties":{"n":{"maximum":1e999999,"minimum":-1e131071,"enum":[1,1e-16384]}}}`),
		[]byte(oneField(`{"maximum":1e131072}`)))
	ie, ok := errors.AsType[*metadata.ErrInvalidDefinition](err)
	if !ok {
		t.Fatalf("CheckStorable = %v, want *ErrInvalidDefinition", err)
	}
	if len(ie.Paths) != 3 || !strings.HasPrefix(ie.Paths[0], "/categories/") || !strings.HasSuffix(ie.Paths[0], "/maximum") ||
		ie.Paths[1] != "/schema/properties/n/enum/1" || ie.Paths[2] != "/schema/properties/n/maximum" {
		t.Errorf("paths = %q", ie.Paths)
	}
}

// A pointer can be as long as the schema, so only so many are built.
func TestCheckStorableReportsAtMostMaxFieldErrors(t *testing.T) {
	err := metadata.CheckStorable([]byte(`{"enum":[`+strings.Repeat("1e999999,", 500)+`1]}`), nil)
	ie, ok := errors.AsType[*metadata.ErrInvalidDefinition](err)
	if !ok || len(ie.Paths) != metadata.MaxFieldErrors {
		t.Errorf("CheckStorable = %v, want %d paths", err, metadata.MaxFieldErrors)
	}
}

// A value jsonb can't hold is an error in a field with any schema, next to
// what Validate finds, and at most MaxFieldErrors are reported.
func TestAddUnstorable(t *testing.T) {
	s := baseSchema()
	props(s)["any"] = map[string]any{}
	props(s)["small"] = map[string]any{"type": "number", "maximum": 10}
	c := mustCompile(t, baseDefinition(t, s))
	check := func(d map[string]any) []metadata.FieldError { return metadata.AddUnstorable(c.Validate(d), d) }
	data := func(name string, v any) map[string]any {
		return map[string]any{"title": "x", "state": "open", name: v}
	}
	huge := json.Number("1e999999")
	for _, tc := range []struct {
		name string
		data map[string]any
		want []metadata.FieldError
	}{
		{"any type", data("any", huge), []metadata.FieldError{{Path: "/any", Code: "range"}}},
		{"nested", data("any", []any{"x", map[string]any{"a/b": []any{json.Number("1e-16384")}}}), []metadata.FieldError{{Path: "/any/1/a~1b/0", Code: "range"}}},
		{"with a limit of its own", data("small", huge), []metadata.FieldError{{Path: "/small", Code: "maximum"}, {Path: "/small", Code: "range"}}},
		{"a NUL in a text", data("any", []any{"x", "a\x00"}), []metadata.FieldError{{Path: "/any/1", Code: "characters"}}},
		{"a NUL in a name and below it", data("any", map[string]any{"a\x00": huge}), []metadata.FieldError{{Path: "/any/a\x00", Code: "characters"}, {Path: "/any/a\x00", Code: "range"}}},
		{"the text of an escape", data("any", `\u0000`), nil},
		{"the largest and smallest", data("any", []any{json.Number("-1e131071"), json.Number("1e-16383"), 1.5}), nil},
	} {
		if got := check(tc.data); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := check(data("any", slices.Repeat([]any{huge}, 500))); len(got) != metadata.MaxFieldErrors {
		t.Errorf("%d problems, want %d", len(got), metadata.MaxFieldErrors)
	}
}

// Many such numbers below a long name don't write the name out for each: 5,000
// pointers of 100,000 characters are 500 MB.
func TestAddUnstorableIsCheap(t *testing.T) {
	data := map[string]any{strings.Repeat("n", 100_000): slices.Repeat([]any{json.Number("1e999999")}, 5000)}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	metadata.AddUnstorable(nil, data)
	runtime.ReadMemStats(&after)
	if n := (after.TotalAlloc - before.TotalAlloc) >> 20; n > 100 {
		t.Errorf("allocates %d MB, want at most 100", n)
	}
}

func TestCheckStorableAccepts(t *testing.T) {
	for name, raw := range map[string]string{
		"an escaped backslash then u0000": `{"description":"x\\u0000y"}`,
		"a surrogate pair":                `{"description":"😀"}`,
		"a literal NUL-free schema":       `{"type":"object","properties":{}}`,
		// Not JSON, or a lone surrogate: Compile reports these, not us.
		"malformed":      `{"description":`,
		"lone surrogate": `{"description":"\ud800"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := metadata.CheckStorable([]byte(raw), nil); err != nil {
				t.Errorf("CheckStorable = %v, want nil", err)
			}
		})
	}
}

// The stored-version path (Compile) must keep accepting a NUL: a version
// stored before 2026-11-03 may hold one and must still load.
func TestCompileStillAcceptsNUL(t *testing.T) {
	s := baseSchema()
	s["description"] = "x\x00y"
	mustCompile(t, baseDefinition(t, s))
}

// A type's numbers, its categories' included, may take 1 MiB written out
// (TICK-1967): each new record copies those in defaults.
func TestCheckStorableLimitsNumbersWrittenOut(t *testing.T) {
	doc := func(n int) []byte {
		return []byte(`{"default":[` + strings.Repeat("1e131071,", n) + `""]}`)
	}
	for _, tc := range []struct {
		schema, categories int
		want               []string
	}{
		{8, 0, nil},
		{0, 8, nil},
		{4, 4, nil},
		{9, 0, []string{"/schema"}},
		{0, 9, []string{"/categories"}},
		{5, 4, []string{"/schema"}},
		{4, 5, []string{"/categories"}},
	} {
		err := metadata.CheckStorable(doc(tc.schema), doc(tc.categories))
		var got []string
		if ie, ok := errors.AsType[*metadata.ErrInvalidDefinition](err); ok {
			got = ie.Paths
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%d numbers in the schema and %d in the categories: %v, want %v", tc.schema, tc.categories, err, tc.want)
		}
	}
}
