package steptype_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
)

const sample = `{"a":1,"n":null,"b":{"c":2,"d":3},"list":[10,{"x":11,"y":12},13],"s/l~t":4}`

func record(t *testing.T) map[string]any {
	t.Helper()
	var r map[string]any
	if err := json.Unmarshal([]byte(sample), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// Every listed pointer finds what it finds in the record; nothing else is
// there; the record itself is not changed.
func TestOfHoldsTheListedFieldsOnly(t *testing.T) {
	all := []string{"/a", "/n", "/b", "/b/c", "/b/d", "/list", "/list/0", "/list/1", "/list/1/x", "/list/1/y", "/list/2", "/s~1l~0t", "/ghost", "/a/ghost", "/list/9"}
	for _, tc := range []struct {
		reads []string
		finds []string // of all, besides what lies above them
	}{
		{nil, nil},
		{[]string{"/a"}, []string{"/a"}},
		{[]string{"/n"}, []string{"/n"}},
		{[]string{"/b/c"}, []string{"/b/c"}},
		{[]string{"/b/c", "/b"}, []string{"/b", "/b/c", "/b/d"}},
		{[]string{"/b", "/b/c", "/b"}, []string{"/b", "/b/c", "/b/d"}},
		{[]string{"/list/1/x"}, []string{"/list/1/x"}},
		{[]string{"/list/0", "/list/2"}, []string{"/list/0", "/list/2"}},
		{[]string{"/s~1l~0t"}, []string{"/s~1l~0t"}},
		{[]string{"/ghost", "/a/ghost", "/list/9"}, nil},
	} {
		rec := record(t)
		got := steptype.Reads{Fields: tc.reads}.Of(rec)
		if !reflect.DeepEqual(rec, record(t)) {
			t.Fatalf("reads %q changed the record to %v", tc.reads, rec)
		}
		found := map[string]bool{}
		for _, p := range tc.finds {
			found[p] = true
		}
		for _, p := range all {
			whole, _ := condition.Lookup(rec, p)
			v, ok := condition.Lookup(got, p)
			switch {
			case found[p] && (!ok || !reflect.DeepEqual(v, whole)):
				t.Errorf("reads %q: %s = %v, %v; the record has %v", tc.reads, p, v, ok, whole)
			case !found[p] && ok && reflect.DeepEqual(v, whole):
				t.Errorf("reads %q: %s was found: %v", tc.reads, p, v)
			}
		}
	}
	if got := (steptype.Reads{Policy: &def.PolicyRef{}}).Of(record(t)); len(got) != 0 {
		t.Errorf("a policy test gets %v, want an empty record", got)
	}
	if got := (steptype.Reads{AllFields: true}).Of(record(t)); !reflect.DeepEqual(got, record(t)) {
		t.Errorf("all fields = %v, want the whole record", got)
	}
}

// CI-5: a decision that reads a field its Reads does not list finds nothing.
func TestAnUnlistedReadFindsNothing(t *testing.T) {
	sneaky := steptype.Type{
		Reads: func(*def.Step) steptype.Reads { return steptype.Reads{Fields: []string{"/a"}} },
		Decision: func(_ *def.Step, r map[string]any, _ bool) string {
			if _, ok := condition.Lookup(r, "/b/c"); ok {
				return "found"
			}
			if _, ok := condition.Lookup(r, "/a"); !ok {
				return "lost its own field"
			}
			return "nothing"
		},
	}
	if got := sneaky.Decide(&def.Step{}, record(t), false); got != "nothing" {
		t.Errorf("the decision %s, want nothing", got)
	}
}
