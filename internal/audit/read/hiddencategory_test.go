package read

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// ADR-015 D7 (amends R7, TICK-1463): a record entry whose diff touches a
// hidden category's selector or field is redacted whole, with no salt.
func TestTouchesFields(t *testing.T) {
	fields := []string{"category", "model", "a/b"}
	for diff, want := range map[string]bool{
		`[{"op":"replace","path":"/category","value":"hardware"}]`:                              true,
		`[{"op":"remove","path":"/model"}]`:                                                     true,
		`[{"op":"add","path":"/model/0","value":1}]`:                                            true,
		`[{"op":"copy","from":"/model","path":"/title"}]`:                                       true,
		`[{"op":"move","from":"/title","path":"/model"}]`:                                       true,
		`[{"op":"add","path":"","value":{}}]`:                                                   true,
		`[{"op":"add","path":"/a~1b","value":1}]`:                                               true,
		`[{"op":"add","path":"/title","value":"model"}]`:                                        false,
		`[{"op":"add","path":"/modelx","value":1}]`:                                             false,
		`[{"op":"add","path":"/a","value":{"b":1}}]`:                                            false,
		`[{"op":"replace","path":"/title","value":"t"},{"op":"test","path":"/cost","value":1}]`: false,
		`not json`: true,
	} {
		if got := TouchesFields([]byte(diff), fields); got != want {
			t.Errorf("TouchesFields(%s) = %v, want %v", diff, got, want)
		}
	}
	if TouchesFields([]byte(`[{"op":"add","path":"","value":{}}]`), nil) {
		t.Error("no fields touched something")
	}
}

func TestMaskRedactsAWholeDiffTouchingAHiddenCategory(t *testing.T) {
	def, other := uuid.New(), uuid.New()
	r := (&Reader{Masker: StaticMasker{}}).WithFieldMasks(
		map[uuid.UUID][]string{def: {"category", "cost", "model"}},
		map[uuid.UUID][]string{def: {"category", "model"}})
	rec := func(d uuid.UUID, diff string) Entry {
		return Entry{Domain: "record", SubjectType: "record", EntityDefinitionID: &d, Diff: []byte(diff), DiffSalt: []byte{1}}
	}
	entries := []Entry{
		rec(def, `[{"op":"add","path":"","value":{"title":"t","category":"hardware","model":"m"}}]`),
		rec(def, `[{"op":"replace","path":"/category","value":"software"},{"op":"remove","path":"/model"}]`),
		rec(def, `[{"op":"remove","path":"/model"}]`),
		rec(def, `[{"op":"replace","path":"/title","value":"u"}]`),
		rec(def, `[{"op":"replace","path":"/cost","value":3}]`),
		rec(other, `[{"op":"replace","path":"/category","value":"software"}]`),
		{Domain: "config", SubjectType: "entity_definition", EntityDefinitionID: &def, Diff: []byte(`[{"op":"replace","path":"/category","value":1}]`), DiffSalt: []byte{1}},
	}
	if err := r.mask(t.Context(), nil, entries); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if e := entries[i]; string(e.Diff) != redactedDiff || !e.DiffRedacted || e.DiffSalt != nil {
			t.Errorf("entry %d: %s redacted %v salt %v, want the whole diff redacted, no salt", i, e.Diff, e.DiffRedacted, e.DiffSalt)
		}
	}
	if e := entries[3]; string(e.Diff) != `[{"op":"replace","path":"/title","value":"u"}]` || e.DiffRedacted || e.DiffSalt == nil {
		t.Errorf("a shared-field entry changed: %s %v %v", e.Diff, e.DiffRedacted, e.DiffSalt)
	}
	if e := entries[4]; !strings.Contains(string(e.Diff), MaskedValue) || strings.Contains(string(e.Diff), redactedDiff) {
		t.Errorf("a masked shared field: %s, want the value masked, not the whole diff", e.Diff)
	}
	for _, i := range []int{5, 6} {
		if e := entries[i]; e.DiffRedacted || e.DiffSalt == nil {
			t.Errorf("entry %d (another type, or not a record entry) was redacted: %s", i, e.Diff)
		}
	}
}
