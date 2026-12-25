package def

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// withTrigger is base() with its trigger replaced.
func withTrigger(tr map[string]any) []byte {
	d := base()
	d["trigger"] = tr
	b, _ := json.Marshal(d)
	return b
}

const whenSrc = `{"all":[{"field":{"path":"/status","op":"eq","value":"active"}},{"not":{"field":{"path":"/team","op":"in","value":["a"]}}}]}`

func when(t *testing.T) json.RawMessage {
	t.Helper()
	return json.RawMessage(whenSrc)
}

func invalidPaths(t *testing.T, b []byte) []string {
	t.Helper()
	_, err := Parse(b)
	inv, ok := errors.AsType[*ErrInvalidDefinition](err)
	if !ok {
		t.Fatalf("Parse error = %v, want *ErrInvalidDefinition", err)
	}
	return inv.Paths
}

// ADR-019 D10, D11: the trigger table of P19-01.
func TestTriggerTable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tr    map[string]any
		paths []string // nil: accepted
	}{
		{"created without when", map[string]any{"on": "record.created", "entity": "ticket"}, nil},
		{"created with when", map[string]any{"on": "record.created", "entity": "ticket", "when": when(t)}, nil},
		{"updated without when", map[string]any{"on": "record.updated", "entity": "ticket"}, nil},
		{"updated with when", map[string]any{"on": "record.updated", "entity": "ticket", "when": when(t)}, nil},
		{"misspelled on reports only on", map[string]any{"on": "date.du", "entity": "ticket", "field": "end_date", "offset": "P1D"}, []string{"/trigger/on"}},
		{"unknown on without members", map[string]any{"on": "record.deleted", "entity": "ticket"}, []string{"/trigger/on"}},
		{"created with field", map[string]any{"on": "record.created", "entity": "ticket", "field": "end_date"}, []string{"/trigger/field"}},
		{"updated with offset", map[string]any{"on": "record.updated", "entity": "ticket", "offset": "P1D"}, []string{"/trigger/offset"}},
		{"created with both", map[string]any{"on": "record.created", "entity": "ticket", "field": "end_date", "offset": "P1D"}, []string{"/trigger/field", "/trigger/offset"}},
		{"due without when", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "-P30D"}, nil},
		{"due with when", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "-P30D", "when": when(t)}, nil},
		{"due without field", map[string]any{"on": "date.due", "entity": "ticket", "offset": "-P30D"}, []string{"/trigger/field"}},
		{"due without offset", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date"}, []string{"/trigger/offset"}},
		{"due without either", map[string]any{"on": "date.due", "entity": "ticket"}, []string{"/trigger/field", "/trigger/offset"}},
		{"due field is a pointer", map[string]any{"on": "date.due", "entity": "ticket", "field": "/end_date", "offset": "P1D"}, []string{"/trigger/field"}},
		{"due field upper case", map[string]any{"on": "date.due", "entity": "ticket", "field": "EndDate", "offset": "P1D"}, []string{"/trigger/field"}},
		{"unknown trigger member", map[string]any{"on": "record.created", "entity": "ticket", "cron": "* * * * *"}, []string{"/trigger/cron"}},
		{"when not an object", map[string]any{"on": "record.created", "entity": "ticket", "when": "status == 'a'"}, []string{"/trigger/when"}},
		{"when with no key", map[string]any{"on": "record.created", "entity": "ticket", "when": map[string]any{}}, []string{"/trigger/when"}},
		{"when unknown leaf", map[string]any{"on": "record.updated", "entity": "ticket", "when": json.RawMessage(`{"any":[{"cmp":{}}]}`)},
			[]string{"/trigger/when/any/0/cmp"}},
		{"when bad leaf on date.due", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "P1D",
			"when": json.RawMessage(`{"field":{"path":"status","op":"gt","value":1}}`)},
			[]string{"/trigger/when/field/op", "/trigger/when/field/path"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := withTrigger(tc.tr)
			if tc.paths == nil {
				if _, err := Parse(b); err != nil {
					t.Fatalf("Parse: %v", err)
				}
				return
			}
			if got := invalidPaths(t, b); !reflect.DeepEqual(got, tc.paths) {
				t.Fatalf("Paths = %q, want %q", got, tc.paths)
			}
		})
	}
}

// Every problem is reported: a bad when beside a bad step and a bad offset.
func TestTriggerProblemsJoinStepProblems(t *testing.T) {
	d := base()
	d["trigger"] = map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "P3651D",
		"when": json.RawMessage(`{"not":{"bogus":1}}`)}
	step(d, 0)["next"] = "nowhere"
	b, _ := json.Marshal(d)
	want := []string{"/steps/0/next", "/trigger/offset", "/trigger/when/not/bogus"}
	if got := invalidPaths(t, b); !reflect.DeepEqual(got, want) {
		t.Fatalf("Paths = %q, want %q", got, want)
	}
}

func TestTriggerOffset(t *testing.T) {
	for off, days := range map[string]int{"-P30D": -30, "P0D": 0, "+P3650D": 3650, "-P3650D": -3650, "P7D": 7, "+P1D": 1} {
		t.Run("accept "+off, func(t *testing.T) {
			d, err := Parse(withTrigger(map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": off}))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got := d.Trigger.OffsetDays(); got != days {
				t.Errorf("OffsetDays = %d, want %d", got, days)
			}
		})
	}
	for _, off := range []string{"P3651D", "-P3651D", "P9999D", "-P030D", "P00D", "P1M", "P1W", "P1Y", "P1DT1H", "PT24H", "P-1D", "-30", "", "p1d", " P1D"} {
		t.Run("refuse "+off, func(t *testing.T) {
			got := invalidPaths(t, withTrigger(map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": off}))
			if !reflect.DeepEqual(got, []string{"/trigger/offset"}) {
				t.Fatalf("Paths = %q, want [/trigger/offset]", got)
			}
		})
	}
	// Other triggers have no offset.
	d, err := Parse(withTrigger(map[string]any{"on": "record.created", "entity": "ticket"}))
	if err != nil || d.Trigger.OffsetDays() != 0 {
		t.Fatalf("record.created: OffsetDays = %v, %v", d, err)
	}
}

func TestTriggerWhenIsParsed(t *testing.T) {
	d, err := Parse(withTrigger(map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "-P30D", "when": when(t)}))
	if err != nil {
		t.Fatal(err)
	}
	if d.Trigger.When == nil || d.Trigger.Field != "end_date" || d.Trigger.Offset != "-P30D" {
		t.Fatalf("Trigger = %+v", d.Trigger)
	}
	if !d.Trigger.When.Holds(map[string]any{"status": "active", "team": "b"}) || d.Trigger.When.Holds(map[string]any{"status": "active", "team": "a"}) {
		t.Error("When does not evaluate as written")
	}
	if p := d.Trigger.When.Properties(); len(p) != 2 || p[0].Property != "status" || p[1].Property != "team" {
		t.Errorf("Properties = %+v", p)
	}
	// It marshals back to the same tree.
	b, err := json.Marshal(d.Trigger.When)
	if err != nil || string(b) != whenSrc {
		t.Fatalf("Marshal = %s, %v", b, err)
	}
}

// Every stored fixture still parses, and to the same value: re-encoding the
// parsed definition gives back the document (no new member appears, none is
// lost), and a trigger without when has When nil.
func TestStoredFixturesParseToTheSameValue(t *testing.T) {
	files, err := filepath.Glob("testdata/fixture-*.json")
	if err != nil {
		t.Fatal(err)
	}
	more, err := filepath.Glob("../../configsurface/testdata/fixtures/workflow/*.json")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, more...)
	if len(files) < 8 {
		t.Fatalf("found only %d fixtures", len(files))
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			if filepath.Ext(f) != ".json" || filepath.Base(f) == "fixture-v1.ids.json" || filepath.Base(f) == "fixture-v2.ids.json" {
				t.Skip("not a definition")
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			d, err := Parse(b)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			out, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			var want, got any
			if err := json.Unmarshal(b, &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("re-encoded\n%s\nwant\n%s", out, b)
			}
			if _, has := want.(map[string]any)["trigger"].(map[string]any)["when"]; !has && d.Trigger.When != nil {
				t.Error("When set for a trigger without when")
			}
		})
	}
}

// TICK-1576 build step 8 (the Technical Architect's finding on PR #1322): a
// plain json.Unmarshal of a trigger gives the same trigger as Parse, or fails.
// It must never quietly drop when or the offset ("no condition, due today").
func TestTriggerPlainUnmarshal(t *testing.T) {
	for _, tc := range []struct {
		name string
		tr   map[string]any
		bad  []string // nil: decodes to Parse's trigger
	}{
		{"good when", map[string]any{"on": "record.updated", "entity": "ticket", "when": when(t)}, nil},
		{"good offset", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "-P30D"}, nil},
		{"good offset and when", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "+P7D", "when": when(t)}, nil},
		{"no when", map[string]any{"on": "record.created", "entity": "ticket"}, nil},
		{"bad when", map[string]any{"on": "record.created", "entity": "ticket", "when": map[string]any{}}, []string{"/trigger/when"}},
		{"bad when leaf", map[string]any{"on": "record.created", "entity": "ticket", "when": map[string]any{"field": map[string]any{"path": "/a", "op": "nope", "value": 1}}}, nil},
		{"bad offset", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "P3651D"}, []string{"/trigger/offset"}},
		{"bad offset form", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "P1M"}, []string{"/trigger/offset"}},
		{"missing offset", map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date"}, []string{"/trigger/offset"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := json.Marshal(tc.tr)
			var got Trigger
			err := json.Unmarshal(b, &got)
			d, perr := Parse(withTrigger(tc.tr))
			if perr == nil {
				if err != nil {
					t.Fatalf("Unmarshal: %v, Parse accepted it", err)
				}
				if !reflect.DeepEqual(got, d.Trigger) {
					t.Fatalf("Unmarshal = %+v (offset %d)\nParse     = %+v (offset %d)", got, got.OffsetDays(), d.Trigger, d.Trigger.OffsetDays())
				}
				return
			}
			if err == nil {
				t.Fatalf("Unmarshal accepted a trigger Parse refuses (%v): %+v", perr, got)
			}
			inv, ok := errors.AsType[*ErrInvalidDefinition](err)
			if !ok {
				t.Fatalf("Unmarshal error = %T %v, want *ErrInvalidDefinition", err, err)
			}
			for _, want := range tc.bad {
				found := false
				for _, p := range inv.Paths {
					found = found || p == want || len(p) > len(want) && p[:len(want)+1] == want+"/"
				}
				if !found {
					t.Errorf("Paths = %q, want %s", inv.Paths, want)
				}
			}
		})
	}
	// Inside a Definition too: a stored document decoded without Parse.
	var d Definition
	if err := json.Unmarshal(withTrigger(map[string]any{"on": "date.due", "entity": "ticket", "field": "end_date", "offset": "-P30D", "when": when(t)}), &d); err != nil {
		t.Fatal(err)
	}
	if d.Trigger.When == nil || d.Trigger.OffsetDays() != -30 {
		t.Fatalf("Definition decode lost when or offset: %+v offset %d", d.Trigger, d.Trigger.OffsetDays())
	}
}
