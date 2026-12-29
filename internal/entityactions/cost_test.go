package entityactions

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// One request must not keep a server busy for every other tenant. These tests
// count the bytes allocated, which don't depend on how busy the host is, where
// a path is built again for each of many values under it (security review of
// TICK-1646).

func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

const maxAllocated = 64 << 20

// Anyone who may run an action chooses the inputs, in a body of up to 1 MiB.
// With 1 MiB in the first shape one request took 140 seconds and 127 GB.
func TestInputsAreCheapToRefuse(t *testing.T) {
	name := strings.Repeat("k", MaxName)
	schema, open, end := `{"type":"array","items":{"type":"string"}}`, "", ""
	for range 14 {
		schema = `{"type":"object","additionalProperties":false,"properties":{"` + name + `":` + schema + `}}`
		open, end = open+`{"`+name+`":`, end+`}`
	}
	a := parseAction(t, doc(`"params":`+params(`"p":`+schema, ``)+`,"edits":`+oneEdit), "a")
	zeros := func(n int) string { return "[" + strings.Repeat("0,", n) + "0]" }
	for what, inputs := range map[string]string{
		"a long name that isn't declared":   `{"` + strings.Repeat("k", 32<<10) + `":` + zeros(16<<10) + `}`,
		"wrong values under declared names": `{"p":` + open + zeros(64<<10) + end + `}`,
	} {
		dec := json.NewDecoder(strings.NewReader(inputs))
		dec.UseNumber()
		var values map[string]any
		if err := dec.Decode(&values); err != nil {
			t.Fatal(err)
		}
		var problems []Problem
		if n := allocated(func() { _, problems = a.ValidateInputs(values) }); n > maxAllocated {
			t.Errorf("%s: %d bytes of inputs allocate %d MB, want at most %d", what, len(inputs), n>>20, maxAllocated>>20)
		}
		if len(problems) == 0 {
			t.Errorf("%s: accepted", what)
		}
	}
}

// A list of empty objects is short, but each lacks every required member. With
// 60,000 of them this took 30 seconds, 26 of them on problems that sort after
// the last one reported.
func TestManyMissingMembersAreCheapToRefuse(t *testing.T) {
	const names, objects = 500, 2000
	item := params(repeat(names, func(i int) string { return fmt.Sprintf(`"%d":{"type":"array"}`, i) }),
		repeat(names, func(i int) string { return fmt.Sprintf(`"%d"`, i) }))
	a := parseAction(t, input(`{"type":"array","items":`+item+`}`), "a")
	list := make([]any, objects)
	for i := range list {
		list[i] = map[string]any{}
	}
	var problems []Problem
	if n := testing.AllocsPerRun(1, func() { _, problems = a.ValidateInputs(map[string]any{"p": list}) }); n > names*objects/10 {
		t.Errorf("%.0f allocations for %d missing members", n, names*objects)
	}
	var want []Problem // of the first object: its names sort like numbers' texts
	for i := range names {
		want = append(want, Problem{fmt.Sprintf("/inputs/p/0/%d", i), RuleRequired})
	}
	slices.SortFunc(want, func(a, b Problem) int { return strings.Compare(a.Pointer, b.Pointer) })
	if !slices.Equal(problems, want[:MaxProblems]) {
		t.Errorf("problems = %+v, want the first %d", problems, MaxProblems)
	}
}

// A document that is refused before its params are read must be as cheap as
// one that MaxParamsPointers refuses.
func TestDocumentsAreCheapToRefuse(t *testing.T) {
	open, end := strings.Repeat(`{"`+strings.Repeat("~", MaxName)+`":`, 57), strings.Repeat("}", 57)
	for what, value := range map[string]string{"numbers out of range": `1e999`, "U+0000": `"\u0000"`} {
		s := input(open + "[" + strings.Repeat(value+",", 200_000/len(value)) + value + "]" + end)
		if len(s) > MaxBytes {
			t.Fatalf("%s: %d bytes, over the limit", what, len(s))
		}
		var problems []Problem
		if n := allocated(func() { _, problems = Parse([]byte(s)) }); n > maxAllocated {
			t.Errorf("%s: a document of %d bytes allocates %d MB, want at most %d", what, len(s), n>>20, maxAllocated>>20)
		}
		if len(problems) == 0 {
			t.Errorf("%s: accepted", what)
		}
	}
}
