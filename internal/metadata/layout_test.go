package metadata_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// goodLayout fits baseSchema: title is required with no default, state is
// required and mapped to the state column.
const goodLayout = `{"format":1,"pinned":["priority"],"sections":[
  {"key":"main","title":"Main","fields":["title","state"]},
  {"key":"more","title":"More","fields":["code"]}],
  "portal":{"fields":["title","code","priority"],"steps":["main","more"]}}`

// compileLayout parses raw and compiles a definition holding it, as a publish does.
func compileLayout(t *testing.T, schema map[string]any, raw string) error {
	t.Helper()
	l, err := metadata.ParseLayout(json.RawMessage(raw))
	if err != nil {
		return err
	}
	d := baseDefinition(t, schema)
	d.Layout = l
	_, err = metadata.CompileNew(d)
	return err
}

// layoutErrors is "path rule" of each error of a refused layout.
func layoutErrors(t *testing.T, err error) []string {
	t.Helper()
	inv, ok := errors.AsType[*metadata.ErrInvalidLayout](err)
	if !ok {
		t.Fatalf("err = %v, want *ErrInvalidLayout", err)
	}
	out := make([]string, len(inv.Errors))
	for i, e := range inv.Errors {
		out[i] = e.Path + " " + e.Code
	}
	return out
}

func sectionsJSON(n int) string {
	s := make([]string, n)
	for i := range s {
		s[i] = fmt.Sprintf(`{"key":"s%d","title":"S","fields":[]}`, i)
	}
	return "[" + strings.Join(s, ",") + "]"
}

// manyProps is baseSchema with optional properties f0..f<n-1>.
func manyProps(n int) map[string]any {
	s := baseSchema()
	for i := range n {
		props(s)[fmt.Sprintf("f%d", i)] = map[string]any{"type": "string"}
	}
	return s
}

func TestLayoutAccepted(t *testing.T) {
	t.Parallel()
	for name, raw := range map[string]string{
		"every member":                goodLayout,
		"only the format":             `{"format":1}`,
		"unplaced properties":         `{"format":1,"pinned":["priority"],"sections":[]}`,
		"six pinned":                  `{"format":1,"pinned":["f0","f1","f2","f3","f4","f5"]}`,
		"fifty sections":              `{"format":1,"sections":` + sectionsJSON(50) + `}`,
		"41 character key":            `{"format":1,"sections":[{"key":"` + strings.Repeat("a", 41) + `","title":"T","fields":[]}]}`,
		"one character key":           `{"format":1,"sections":[{"key":"a","title":"T","fields":[]}]}`,
		"80 character title":          `{"format":1,"sections":[{"key":"a","title":"` + strings.Repeat("é", 80) + `","fields":[]}]}`,
		"portal with no steps":        `{"format":1,"portal":{"fields":["title","code"]}}`,
		"portal without state":        `{"format":1,"portal":{"fields":["title"]}}`,
		"pinned portal field, a step": `{"format":1,"pinned":["title"],"sections":[{"key":"a","title":"A","fields":["code"]}],"portal":{"fields":["title","code"],"steps":["a"]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := compileLayout(t, manyProps(7), raw); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

func TestLayoutRequiredExemptions(t *testing.T) {
	t.Parallel()
	s := baseSchema()
	props(s)["impact"] = map[string]any{"type": "integer", "default": 3}
	s["required"] = []any{"title", "state", "requester", "impact"}
	// impact has a default; state and requester map to exempt fixed columns.
	if err := compileLayout(t, s, `{"format":1,"portal":{"fields":["title"]}}`); err != nil {
		t.Errorf("refused: %v", err)
	}
	// assignee_id is a fixed column too, but not an exempt one.
	props(s)["owner"] = map[string]any{"type": "string", "format": "uuid"}
	s["required"] = []any{"title", "state", "owner"}
	d := baseDefinition(t, s)
	d.FixedColumns["owner"] = metadata.ColumnAssigneeID
	d.Layout = &metadata.Layout{Format: 1, Portal: &metadata.LayoutPortal{Fields: []string{"title"}}}
	_, err := metadata.CompileNew(d)
	if got, want := layoutErrors(t, err), []string{"/layout/portal/fields required:owner"}; !slices.Equal(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
}

func TestLayoutRefused(t *testing.T) {
	t.Parallel()
	section := func(key, title string) string {
		return `{"format":1,"sections":[{"key":` + key + `,"title":` + title + `,"fields":[]}]}`
	}
	for name, c := range map[string]struct {
		raw  string
		want []string
	}{
		"not an object":       {`[]`, []string{"/layout type"}},
		"not JSON":            {`{`, []string{"/layout type"}},
		"no format":           {`{}`, []string{"/layout/format required"}},
		"format 2":            {`{"format":2}`, []string{"/layout/format unsupported"}},
		"format is a string":  {`{"format":"1"}`, []string{"/layout/format type"}},
		"unknown member":      {`{"format":1,"a/b":1}`, []string{"/layout/a~1b unknown_member"}},
		"pinned type":         {`{"format":1,"pinned":"title"}`, []string{"/layout/pinned type"}},
		"pinned item type":    {`{"format":1,"pinned":[1]}`, []string{"/layout/pinned/0 type"}},
		"sections type":       {`{"format":1,"sections":{}}`, []string{"/layout/sections type"}},
		"section type":        {`{"format":1,"sections":[1]}`, []string{"/layout/sections/0 type"}},
		"section members":     {`{"format":1,"sections":[{"x":1}]}`, []string{"/layout/sections/0/fields required", "/layout/sections/0/key required", "/layout/sections/0/title required", "/layout/sections/0/x unknown_member"}},
		"section key type":    {section(`1`, `"T"`), []string{"/layout/sections/0/key type"}},
		"portal type":         {`{"format":1,"portal":null}`, []string{"/layout/portal type"}},
		"portal members":      {`{"format":1,"portal":{"x":1}}`, []string{"/layout/portal/fields required", "/layout/portal/x unknown_member"}},
		"pinned unknown":      {`{"format":1,"pinned":["nope"]}`, []string{"/layout/pinned/0 unknown_property"}},
		"section unknown":     {`{"format":1,"sections":[{"key":"a","title":"A","fields":["title","nope"]}]}`, []string{"/layout/sections/0/fields/1 unknown_property"}},
		"pinned twice":        {`{"format":1,"pinned":["title","title"]}`, []string{"/layout/pinned/1 duplicate"}},
		"pinned and section":  {`{"format":1,"pinned":["title"],"sections":[{"key":"a","title":"A","fields":["title"]}]}`, []string{"/layout/sections/0/fields/0 duplicate"}},
		"in two sections":     {`{"format":1,"sections":[{"key":"a","title":"A","fields":["title"]},{"key":"b","title":"B","fields":["title"]}]}`, []string{"/layout/sections/1/fields/0 duplicate"}},
		"seven pinned":        {`{"format":1,"pinned":["f0","f1","f2","f3","f4","f5","f6"]}`, []string{"/layout/pinned max_items"}},
		"51 sections":         {`{"format":1,"sections":` + sectionsJSON(51) + `}`, []string{"/layout/sections max_items"}},
		"42 character key":    {section(`"`+strings.Repeat("a", 42)+`"`, `"T"`), []string{"/layout/sections/0/key pattern"}},
		"upper case key":      {section(`"Main"`, `"T"`), []string{"/layout/sections/0/key pattern"}},
		"key, line feed":      {section(`"a\n"`, `"T"`), []string{"/layout/sections/0/key pattern"}},
		"section key twice":   {`{"format":1,"sections":[{"key":"a","title":"A","fields":[]},{"key":"a","title":"B","fields":[]}]}`, []string{"/layout/sections/1/key duplicate"}},
		"empty title":         {section(`"a"`, `""`), []string{"/layout/sections/0/title length"}},
		"81 character title":  {section(`"a"`, `"`+strings.Repeat("é", 81)+`"`), []string{"/layout/sections/0/title length"}},
		"NUL in a title":      {section(`"a"`, `"a\u0000b"`), []string{"/layout/sections/0/title invalid_character"}},
		"portal unknown":      {`{"format":1,"portal":{"fields":["title","nope"]}}`, []string{"/layout/portal/fields/1 unknown_property"}},
		"portal twice":        {`{"format":1,"portal":{"fields":["title","title"]}}`, []string{"/layout/portal/fields/1 duplicate"}},
		"portal not required": {`{"format":1,"portal":{"fields":["code"]}}`, []string{"/layout/portal/fields required:title"}},
		"unknown step":        {`{"format":1,"pinned":["title"],"portal":{"fields":["title"],"steps":["a"]}}`, []string{"/layout/portal/steps/0 unknown_section"}},
		"step twice":          {`{"format":1,"sections":[{"key":"a","title":"A","fields":["title"]}],"portal":{"fields":["title"],"steps":["a","a"]}}`, []string{"/layout/portal/steps/1 duplicate"}},
		"field in no step":    {`{"format":1,"sections":[{"key":"a","title":"A","fields":["title"]},{"key":"b","title":"B","fields":["code"]}],"portal":{"fields":["title","code"],"steps":["a"]}}`, []string{"/layout/portal/fields/1 not_in_step"}},
		"unplaced, in steps":  {`{"format":1,"sections":[{"key":"a","title":"A","fields":["title"]}],"portal":{"fields":["title","code"],"steps":["a"]}}`, []string{"/layout/portal/fields/1 not_in_step"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := layoutErrors(t, compileLayout(t, manyProps(7), c.raw))
			if !slices.Equal(got, c.want) {
				t.Errorf("errors = %q, want %q", got, c.want)
			}
		})
	}
}

// A layout of thousands of bad names answers a bounded number of errors.
func TestLayoutErrorsAreCapped(t *testing.T) {
	t.Parallel()
	raw := `{"format":1,"portal":{"fields":["x"` + strings.Repeat(`,"x"`, 5000) + `]}}`
	if got := layoutErrors(t, compileLayout(t, baseSchema(), raw)); len(got) != 100 {
		t.Errorf("%d errors, want 100", len(got))
	}
}

func TestLayoutRoundTrips(t *testing.T) {
	t.Parallel()
	l, err := metadata.ParseLayout(json.RawMessage(goodLayout))
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if json.Unmarshal(out, &got) != nil || json.Unmarshal([]byte(goodLayout), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("round trip = %s, want %s", out, goodLayout)
	}
	// Members left out are stored as empty lists, and no portal as no member.
	if l, err = metadata.ParseLayout(json.RawMessage(`{"format":1}`)); err != nil {
		t.Fatal(err)
	}
	if out, _ = json.Marshal(l); string(out) != `{"format":1,"pinned":[],"sections":[]}` {
		t.Errorf("minimal layout = %s", out)
	}
}

func TestInvalidLayoutErrorNamesThePaths(t *testing.T) {
	t.Parallel()
	got := (&metadata.ErrInvalidLayout{Errors: []metadata.FieldError{{Path: "/layout/a", Code: "x"}, {Path: "/layout/b", Code: "y"}}}).Error()
	if got != "metadata: invalid layout at /layout/a, /layout/b" {
		t.Errorf("Error() = %q", got)
	}
}

// L3: a layout never changes the class, and never hides another change.
func TestClassifyIgnoresTheLayout(t *testing.T) {
	t.Parallel()
	one, err := metadata.ParseLayout(json.RawMessage(goodLayout))
	if err != nil {
		t.Fatal(err)
	}
	two := &metadata.Layout{Format: 1, Pinned: []string{"code"}}
	breaking := baseSchema()
	prop(breaking, "priority")["type"] = "number"
	backfill := baseSchema()
	prop(backfill, "priority")["default"] = 2
	for name, c := range map[string]struct {
		prev, next *metadata.Layout
		schema     map[string]any
		want       metadata.Compat
	}{
		"added":               {nil, one, baseSchema(), metadata.Compatible},
		"changed":             {one, two, baseSchema(), metadata.Compatible},
		"removed":             {one, nil, baseSchema(), metadata.Compatible},
		"added, breaking":     {nil, one, breaking, metadata.Breaking},
		"changed, backfilled": {one, two, backfill, metadata.NeedsBackfill},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			compiled := func(s map[string]any, l *metadata.Layout) *metadata.Compiled {
				d := baseDefinition(t, s)
				d.Layout = l
				c, err := metadata.CompileNew(d)
				if err != nil {
					t.Fatal(err)
				}
				return c
			}
			got, _, err := metadata.Classify(compiled(baseSchema(), c.prev), compiled(c.schema, c.next))
			if err != nil || got != c.want {
				t.Errorf("Classify = %v, %v; want %v", got, err, c.want)
			}
		})
	}
}

// A later version that adds a property keeps the old layout valid (L2).
func TestLayoutStaysValidWhenAPropertyIsAdded(t *testing.T) {
	t.Parallel()
	s := baseSchema()
	props(s)["impact"] = map[string]any{"type": "integer", "default": 3}
	s["required"] = []any{"title", "state", "impact"}
	if err := compileLayout(t, s, goodLayout); err != nil {
		t.Errorf("refused: %v", err)
	}
}
