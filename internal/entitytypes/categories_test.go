package entitytypes

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// catDefinition is a definition with the selector "category" and these
// categories ("" for none); extra goes first among the shared properties.
func catDefinition(extra, categories string) metadata.Definition {
	d := metadata.Definition{
		Key: "incident", NumberPrefix: "INC", NumberingMode: metadata.NumberingGaps,
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` + extra + `
		  "state":{"type":"string","enum":["new"]},"category":{"type":"string","enum":["hardware","software","network"]}}}`),
		FixedColumns: map[string]string{"state": "state"},
		States:       metadata.StateModel{Initial: "new", States: []string{"new"}},
	}
	if categories != "" {
		d.Categories = json.RawMessage(categories)
	}
	return d
}

func catItems(s string) string { return `{"format":1,"field":"category","items":{` + s + `}}` }

// flagged is n flagged string properties, <prefix>0 and up, as JSON members.
func flagged(prefix string, n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf(`"%s%d":{"type":"string","x-nava-filterable":true}`, prefix, i)
	}
	return strings.Join(out, ",")
}

func stored(d metadata.Definition) *Version {
	return &Version{Key: d.Key, Version: 1, Schema: d.Schema, NumberPrefix: d.NumberPrefix, NumberingMode: d.NumberingMode,
		FixedColumns: d.FixedColumns, States: d.States, Categories: d.Categories}
}

// ADR-015 D10, not to be cut: the cache is every tenant's. Two definitions
// that differ in their categories only are each checked by their own, whichever
// is loaded first.
func TestCompileCacheSeparatesCategories(t *testing.T) {
	t.Parallel()
	field := func(schema string) string { return catItems(`"hardware":{"properties":{"x":` + schema + `}}`) }
	for i, order := range [][]int{{0, 1, 2}, {2, 1, 0}} {
		extra := fmt.Sprintf(`"order%d":{},`, i) // a schema no other test or order has cached
		defs := []metadata.Definition{
			catDefinition(extra, field(`{"type":"string"}`)),
			catDefinition(extra, field(`{"type":"integer"}`)),
			catDefinition(extra, ""),
		}
		compiled := make([]*metadata.Compiled, len(defs))
		for _, j := range order {
			c, err := compile(stored(defs[j]))
			if err != nil {
				t.Fatal(err)
			}
			compiled[j] = c
		}
		for j, want := range []string{"", "/x type", "/x additionalProperties"} {
			var got []string
			for _, e := range compiled[j].Validate(map[string]any{"category": "hardware", "x": "a"}) {
				got = append(got, e.Path+" "+e.Code)
			}
			if strings.Join(got, ",") != want {
				t.Errorf("order %v: definition %d answers %q, want %q", order, j, got, want)
			}
		}
	}
}

// ADR-015 D10: every field of metadata.Definition is in compileKey, or exempt
// here with the reason.
func TestCompileKeyCoversEveryDefinitionField(t *testing.T) {
	t.Parallel()
	exempt := map[string]string{"Layout": "Compile ignores it: a Compiled holds none"}
	change := map[string]func(*Version){
		"Key":           func(v *Version) { v.Key += "x" },
		"Schema":        func(v *Version) { v.Schema = append(slices.Clone(v.Schema), ' ') },
		"NumberPrefix":  func(v *Version) { v.NumberPrefix += "X" },
		"FixedColumns":  func(v *Version) { v.FixedColumns = map[string]string{} },
		"States":        func(v *Version) { v.States.Initial += "x" },
		"NumberingMode": func(v *Version) { v.NumberingMode = metadata.NumberingGapless },
		"Categories":    func(v *Version) { v.Categories = append(slices.Clone(v.Categories), ' ') },
	}
	d := catDefinition("", catItems(`"hardware":{"properties":{}}`))
	base, _ := compileKey(stored(d))
	for f := range reflect.TypeFor[metadata.Definition]().Fields() {
		if exempt[f.Name] != "" {
			continue
		}
		mutate, ok := change[f.Name]
		if !ok {
			t.Errorf("metadata.Definition.%s is neither in compileKey nor exempt", f.Name)
			continue
		}
		v := stored(d)
		mutate(v)
		if k, _ := compileKey(v); k == base {
			t.Errorf("compileKey ignores %s", f.Name)
		}
	}
	none, empty := stored(catDefinition("", "")), stored(catDefinition("", ""))
	empty.Categories = json.RawMessage{}
	a, _ := compileKey(none)
	if b, _ := compileKey(empty); a == b {
		t.Error("no categories and empty categories have one key")
	}
}

func TestQuotaFields(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, extra, categories string
		want                    int
	}{
		{"none", "", "", 0},
		{"shared only", flagged("s", 3) + ",", "", 3},
		{"the largest category", flagged("s", 2) + ",", catItems(`"hardware":{"properties":{` + flagged("h", 3) + `}},"software":{"properties":{` + flagged("w", 1) + `}}`), 5},
		{"five in each of two", "", catItems(`"hardware":{"properties":{` + flagged("h", 5) + `}},"software":{"properties":{` + flagged("w", 5) + `}}`), 5},
		{"a shared name counts in each", "", catItems(`"hardware":{"properties":{` + flagged("x", 2) + `}},"software":{"properties":{` + flagged("x", 3) + `}}`), 3},
		{"retired counts", "", catItems(`"hardware":{"properties":{` + flagged("h", 4) + `},"retired":true}`), 4},
		{"unflagged does not", "", catItems(`"hardware":{"properties":{"p":{},` + flagged("h", 1) + `}}`), 1},
	} {
		if got := quotaFields(mustCompile(t, catDefinition(c.extra, c.categories))); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if quotaFields(nil) != 0 {
		t.Error("no version counts fields")
	}
}

func mustCompile(t *testing.T, d metadata.Definition) *metadata.Compiled {
	t.Helper()
	c, err := metadata.CompileNew(d)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFieldPointerOfACategoryField(t *testing.T) {
	t.Parallel()
	c := mustCompile(t, catDefinition("", catItems(`"software":{"properties":{"a/b":{}}},"hardware":{"properties":{"a/b":{}}}`)))
	if got := fieldPointer(c, "a/b"); got != "/categories/items/hardware/properties/a~1b" {
		t.Errorf("fieldPointer = %q", got)
	}
	if got := fieldPointer(c, "state"); got != "/schema/properties/state" {
		t.Errorf("fieldPointer = %q", got)
	}
}

// A version can pass the limit while it flags nothing new: one category takes
// up a field another already has.
func TestTakenUpFieldsNamesThem(t *testing.T) {
	t.Parallel()
	prev := mustCompile(t, catDefinition("", catItems(`"hardware":{"properties":{`+flagged("h", 2)+`}},"software":{"properties":{"p":{}}}`)))
	next := mustCompile(t, catDefinition("", catItems(`"hardware":{"properties":{`+flagged("h", 2)+`}},"software":{"properties":{"p":{},"q":{},`+flagged("h", 1)+`}}`)))
	if got, want := takenUpFields(prev, next), []string{"/categories/items/software/properties/h0"}; !slices.Equal(got, want) {
		t.Errorf("takenUpFields = %q, want %q", got, want)
	}
	if got := takenUpFields(next, next); got != nil {
		t.Errorf("takenUpFields of no change = %q", got)
	}
}

func TestCheckSchemaSecretsInCategories(t *testing.T) {
	t.Parallel()
	for _, kw := range []string{"default", "const", "enum", "examples"} {
		for _, marker := range []string{"x-nava-secret", "writeOnly"} {
			cats := catItems(`"hardware":{"properties":{"pw":{"` + marker + `":true,"` + kw + `":["hunter2"]}}}`)
			err := CheckSchemaSecrets(json.RawMessage(`{"properties":{}}`), json.RawMessage(cats))
			secret, ok := errors.AsType[*SecretInContentError](err)
			if !ok || !strings.HasPrefix(secret.Path, "/categories/items/hardware/properties/pw/"+kw) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%s with %s: err = %v", marker, kw, err)
			}
		}
	}
	for _, cats := range []string{"", "null", "{", "[]", `{"items":1}`, `{"items":{"a":1}}`, catItems(`"hardware":{"properties":{"p":{"default":"x"}}}`)} {
		if err := CheckSchemaSecrets(json.RawMessage(`{}`), json.RawMessage(cats)); err != nil {
			t.Errorf("%s: %v", cats, err)
		}
	}
}

func TestCheckSchemaSecretRequiredInCategories(t *testing.T) {
	t.Parallel()
	const schema = `{"properties":{"pw":{"x-nava-secret":true}}}`
	for _, c := range []struct {
		name, categories string
		want             []string
	}{
		{"its own", catItems(`"hardware":{"properties":{"tok":{"writeOnly":true}},"required":["tok"]}`), []string{"/categories/items/hardware/required/0"}},
		{"a shared one", catItems(`"hardware":{"properties":{"x":{}},"required":["x","pw"]}`), []string{"/categories/items/hardware/required/1"}},
		{"another category's", catItems(`"hardware":{"properties":{"tok":{"writeOnly":true}}},"software":{"properties":{"tok":{}},"required":["tok"]}`), nil},
		{"none", catItems(`"hardware":{"properties":{"x":{}},"required":["x"]}`), nil},
		{"another shape", `{"items":{"hardware":[1]}}`, nil},
	} {
		err := CheckSchemaSecretRequired(json.RawMessage(schema), json.RawMessage(c.categories))
		required, refused := errors.AsType[*SecretRequiredError](err)
		if refused != (c.want != nil) || refused && !slices.Equal(required.Paths, c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestSeedRefusesCategories(t *testing.T) {
	t.Parallel()
	in := SeedInput{Definition: catDefinition("", catItems(`"hardware":{"properties":{}}`))}
	if _, err := (Store{}).Seed(t.Context(), &fakeTx{t: t}, uuid.New(), in); !errors.Is(err, errSeedCategories) {
		t.Errorf("Seed = %v, want errSeedCategories", err)
	}
}

// Every refusal comes before the first write: the fake allows none.
func TestPublishRefusesCategories(t *testing.T) {
	t.Parallel()
	const hw = `"hardware":{"properties":{"x":{"type":"string"}}}`
	has, none := catDefinition("", catItems(hw)), catDefinition("", "")
	invalid := func(err error) []string {
		e, _ := errors.AsType[*metadata.ErrInvalidDefinition](err)
		if e == nil {
			return nil
		}
		return e.Paths
	}
	breaking := func(err error) []string {
		e, _ := errors.AsType[*BreakingError](err)
		if e == nil {
			return nil
		}
		return e.Paths
	}
	conflict := func(err error) []string {
		e, _ := errors.AsType[*metadata.CategoryFieldConflictError](err)
		if e == nil {
			return nil
		}
		return e.Paths
	}
	secret := func(err error) []string {
		e, _ := errors.AsType[*SecretInContentError](err)
		if e == nil {
			return nil
		}
		return []string{e.Path}
	}
	layout := func(err error) []string {
		e, _ := errors.AsType[*metadata.ErrInvalidLayout](err)
		if e == nil {
			return nil
		}
		return []string{e.Errors[0].Path}
	}
	const x = "/categories/items/hardware/properties/x"
	for _, c := range []struct {
		name   string
		prev   metadata.Definition
		in     PublishInput
		refuse func(error) []string
		want   string
	}{
		{"clear", has, PublishInput{Definition: none, ClearCategories: true}, breaking, "/categories"},
		{"remove a field", has, PublishInput{Definition: catDefinition("", catItems(`"hardware":{"properties":{}}`))}, breaking, x},
		{"a kept field that clashes with a new shared one", has, PublishInput{Definition: catDefinition(`"x":{"type":"string"},`, "")}, conflict, x},
		{"not an object", none, PublishInput{Definition: catDefinition("", "null")}, invalid, "/categories"},
		{"a NUL", none, PublishInput{Definition: catDefinition("", catItems(`"hardware":{"properties":{"x":{"title":"\u0000"}}}`))}, invalid, x + "/title"},
		{"a secret", none, PublishInput{Definition: catDefinition("", catItems(`"hardware":{"properties":{"x":{"x-nava-secret":true,"default":"v"}}}`))}, secret, x + "/default"},
		{"a portal form missing a required field", none, PublishInput{Definition: func() metadata.Definition {
			d := catDefinition("", catItems(`"hardware":{"properties":{"x":{}},"required":["x"]}`))
			d.Layout = &metadata.Layout{Format: 1, Portal: &metadata.LayoutPortal{Fields: []string{"category"}}}
			return d
		}()}, layout, "/layout/portal/fields"},
	} {
		lock := step{scan: func(dest []any) error {
			*dest[1].(*string) = c.prev.NumberPrefix
			*dest[2].(*metadata.NumberingMode) = metadata.NumberingGaps
			*dest[3].(*int) = 1
			return nil
		}}
		c.in.Key, c.in.PublishedBy = c.prev.Key, uuid.New()
		_, err := Store{}.Publish(t.Context(), &fakeTx{t: t, steps: []step{lock, versionRow(c.prev, 1, 1, false), {query: &fakeRows{}}, {}, fail(pgx.ErrNoRows)}}, uuid.New(), c.in)
		if got := c.refuse(err); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s: err = %v, want it refused at %s", c.name, err, c.want)
		}
	}
}
