package metadata

import (
	"encoding/json"
	"runtime"
	"testing"
)

func TestInWrittenOrder(t *testing.T) {
	t.Parallel()
	values := map[string]json.RawMessage{"b": json.RawMessage(`1`), "a": json.RawMessage(`2`), "c": json.RawMessage(`3`)}
	for _, c := range []struct {
		name, src string
		values    map[string]json.RawMessage
		want      string
	}{
		{"the source's order", `{"c":0,"hidden":0,"a":0,"b":0}`, values, `{"c":3,"a":2,"b":1}`},
		{"a name the source lacks comes last", `{"b":0}`, values, `{"b":1,"a":2,"c":3}`},
		{"a source that is no object", `[]`, values, `{"a":2,"b":1,"c":3}`},
		{"nothing kept", `{"a":0}`, map[string]json.RawMessage{}, `{}`},
		{"null stays null", `{}`, nil, `null`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := InWrittenOrder(json.RawMessage(c.src), c.values)
			if err != nil || string(got) != c.want {
				t.Errorf("InWrittenOrder = %s, %v, want %s", got, err, c.want)
			}
		})
	}
	if _, err := InWrittenOrder(json.RawMessage(`{"a":0}`), map[string]json.RawMessage{"a": json.RawMessage(`{`)}); err == nil {
		t.Error("InWrittenOrder of a broken value: no error")
	}
}

// What can't be read keeps no order, and rewriting still works.
func TestMemberOrderOfWhatItCantRead(t *testing.T) {
	t.Parallel()
	o := memberOrder{}
	o.read([]byte(`[]`), map[string]any{})
	o.read([]byte(`{}`), []any{1})
	o.read([]byte(`[1,2]`), []any{1})
	if len(o) != 0 {
		t.Errorf("order = %v, want none", o)
	}
}

// Go gives the address of a freed map to a later one: the order of an earlier
// property never shows in a later one.
func TestMemberOrderOfAReusedAddress(t *testing.T) {
	t.Parallel()
	s, err := NewVisibleSchema(json.RawMessage(`{"type":"object","properties":{}}`), func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	groups := []string{
		`{"properties":{"a":{},"b":{},"c":{}},"type":"object"}`,
		`{"properties":{"c":{},"b":{},"a":{}},"type":"object"}`,
	}
	for i := range 200 {
		want := groups[i%2]
		got, err := s.Property(json.RawMessage(want))
		if err != nil || string(got) != want {
			t.Fatalf("call %d: Property = %s, %v, want %s", i, got, err, want)
		}
		runtime.GC()
	}
}
