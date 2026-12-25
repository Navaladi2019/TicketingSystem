package condition

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func rec(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func mustParse(t *testing.T, s string) Node {
	t.Helper()
	n, bad := Parse(json.RawMessage(s))
	if len(bad) > 0 {
		t.Fatalf("Parse(%s) problems %q", s, bad)
	}
	return n
}

// leaf is a field leaf on /n that holds when n is 1.
const leaf = `{"field":{"path":"/n","op":"eq","value":1}}`

// nest wraps inner in levels-1 "not" nodes, so the tree has that many levels.
func nest(inner string, levels int) string {
	for range levels - 1 {
		inner = `{"not":` + inner + `}`
	}
	return inner
}

func list(key string, n int, child string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = child
	}
	return `{"` + key + `":[` + strings.Join(parts, ",") + `]}`
}

func TestHoldsOps(t *testing.T) {
	r := rec(t, `{"status":"active","n":1.0,"tags":["a"],"address":{"city":"Pune"},"a/b":true,"t~x":2,"nul":null}`)
	for _, tc := range []struct {
		node string
		want bool
	}{
		{`{"field":{"path":"/status","op":"eq","value":"active"}}`, true},
		{`{"field":{"path":"/status","op":"eq","value":"closed"}}`, false},
		{`{"field":{"path":"/status","op":"ne","value":"closed"}}`, true},
		{`{"field":{"path":"/status","op":"ne","value":"active"}}`, false},
		{`{"field":{"path":"/status","op":"in","value":["x","active"]}}`, true},
		{`{"field":{"path":"/status","op":"in","value":["x"]}}`, false},
		{`{"field":{"path":"/n","op":"eq","value":1}}`, true},        // numbers by value
		{`{"field":{"path":"/n","op":"eq","value":"1"}}`, false},     // no coercion
		{`{"field":{"path":"/tags","op":"eq","value":["a"]}}`, true}, // arrays element-wise
		{`{"field":{"path":"/address/city","op":"eq","value":"Pune"}}`, true},
		{`{"field":{"path":"/a~1b","op":"eq","value":true}}`, true},
		{`{"field":{"path":"/t~0x","op":"eq","value":2}}`, true},
		{`{"field":{"path":"/nul","op":"eq","value":null}}`, true},
		// A missing field equals nothing.
		{`{"field":{"path":"/missing","op":"eq","value":null}}`, false},
		{`{"field":{"path":"/missing","op":"ne","value":"x"}}`, true},
		{`{"field":{"path":"/missing","op":"in","value":[null]}}`, false},
		{`{"field":{"path":"/address/missing","op":"eq","value":"x"}}`, false},
	} {
		t.Run(tc.node, func(t *testing.T) {
			if got := mustParse(t, tc.node).Holds(r); got != tc.want {
				t.Errorf("Holds = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHoldsNesting(t *testing.T) {
	r := rec(t, `{"status":"active","n":1}`)
	yes := `{"field":{"path":"/status","op":"eq","value":"active"}}`
	no := `{"field":{"path":"/status","op":"eq","value":"closed"}}`
	for _, tc := range []struct {
		node string
		want bool
	}{
		{`{"all":[` + yes + `,` + yes + `]}`, true},
		{`{"all":[` + yes + `,` + no + `]}`, false},
		{`{"any":[` + no + `,` + yes + `]}`, true},
		{`{"any":[` + no + `,` + no + `]}`, false},
		{`{"not":` + no + `}`, true},
		{`{"not":` + yes + `}`, false},
		{`{"all":[{"any":[` + no + `,{"not":` + no + `}]},` + yes + `]}`, true},
		{`{"not":{"all":[` + yes + `,{"any":[` + no + `]}]}}`, true},
	} {
		if got := mustParse(t, tc.node).Holds(r); got != tc.want {
			t.Errorf("%s: Holds = %v, want %v", tc.node, got, tc.want)
		}
	}
}

func TestParseAcceptsLimits(t *testing.T) {
	for name, s := range map[string]string{
		"16 children":     list("all", MaxChildren, leaf),
		"1 child":         list("any", 1, leaf),
		"depth 8":         nest(leaf, MaxDepth),
		"64 leaves":       list("all", 4, list("any", 16, leaf)),
		"100 in values":   `{"field":{"path":"/n","op":"in","value":[` + strings.TrimSuffix(strings.Repeat("1,", MaxInValues), ",") + `]}}`,
		"any eq value":    `{"field":{"path":"/n","op":"eq","value":{"a":[1,null]}}}`,
		"ne null":         `{"field":{"path":"/n","op":"ne","value":null}}`,
		"deep path":       `{"field":{"path":"/address/city","op":"eq","value":"x"}}`,
		"empty segment":   `{"field":{"path":"//a","op":"eq","value":"x"}}`,
		"escaped segment": `{"field":{"path":"/~0~1","op":"eq","value":"x"}}`,
	} {
		t.Run(name, func(t *testing.T) { mustParse(t, s) })
	}
}

func TestParseRefuses(t *testing.T) {
	over := `{"all":[` + strings.TrimSuffix(strings.Repeat(list("any", 16, leaf)+",", 4), ",") + `,` + leaf + `]}`
	for _, tc := range []struct {
		name, node string
		want       []string
	}{
		{"not json", `{"all":`, []string{""}},
		{"not an object", `[]`, []string{""}},
		{"null", `null`, []string{""}},
		{"no key", `{}`, []string{""}},
		{"two keys", `{"all":[` + leaf + `],"any":[` + leaf + `]}`, []string{""}},
		{"repeated key", `{"not":` + leaf + `,"not":` + leaf + `}`, []string{""}},
		{"unknown key", `{"cmp":{"path":"/n","op":"gt","value":1}}`, []string{"/cmp"}},
		{"phase 2 leaf member_of", `{"member_of":{"groups":["a"]}}`, []string{"/member_of"}},
		{"phase 2 leaf linked", `{"all":[{"linked":{}}]}`, []string{"/all/0/linked"}},
		{"phase 2 leaf param", `{"not":{"param":{}}}`, []string{"/not/param"}},
		{"17 children", list("all", MaxChildren+1, leaf), []string{"/all"}},
		{"0 children", `{"any":[]}`, []string{"/any"}},
		{"children not an array", `{"all":{}}`, []string{"/all"}},
		{"depth 9", nest(leaf, MaxDepth+1), []string{"/not/not/not/not/not/not/not/not"}},
		{"depth 9 via all", `{"all":[` + nest(leaf, MaxDepth) + `]}`, []string{"/all/0/not/not/not/not/not/not/not"}},
		{"65 leaves", over, []string{""}},
		{"leaf not an object", `{"field":"x"}`, []string{"/field"}},
		{"leaf missing path", `{"field":{"op":"eq","value":1}}`, []string{"/field/path"}},
		{"leaf missing op", `{"field":{"path":"/n","value":1}}`, []string{"/field/op"}},
		{"leaf missing value", `{"field":{"path":"/n","op":"eq"}}`, []string{"/field/value"}},
		{"leaf unknown member", `{"field":{"path":"/n","op":"eq","value":1,"expr":"x"}}`, []string{"/field/expr"}},
		{"leaf repeated member", `{"field":{"path":"/n","op":"eq","op":"ne","value":1}}`, []string{"/field"}},
		{"leaf bad op", `{"field":{"path":"/n","op":"gt","value":1}}`, []string{"/field/op"}},
		{"leaf op not a string", `{"field":{"path":"/n","op":1,"value":1}}`, []string{"/field/op"}},
		{"path not a pointer", `{"field":{"path":"n","op":"eq","value":1}}`, []string{"/field/path"}},
		{"path whole document", `{"field":{"path":"","op":"eq","value":1}}`, []string{"/field/path"}},
		{"path only empty segments", `{"field":{"path":"//","op":"eq","value":1}}`, []string{"/field/path"}},
		{"path bad escape", `{"field":{"path":"/a~2","op":"eq","value":1}}`, []string{"/field/path"}},
		{"path too long", `{"field":{"path":"/` + strings.Repeat("a", MaxPathLength) + `","op":"eq","value":1}}`, []string{"/field/path"}},
		{"path not a string", `{"field":{"path":["/n"],"op":"eq","value":1}}`, []string{"/field/path"}},
		{"in not an array", `{"field":{"path":"/n","op":"in","value":1}}`, []string{"/field/value"}},
		{"in empty", `{"field":{"path":"/n","op":"in","value":[]}}`, []string{"/field/value"}},
		{"in 101 values", `{"field":{"path":"/n","op":"in","value":[` + strings.TrimSuffix(strings.Repeat("1,", MaxInValues+1), ",") + `]}}`, []string{"/field/value"}},
		{"every problem listed", `{"all":[{"cmp":1},{"field":{"path":"x","op":"gt","value":1}},` + leaf + `]}`,
			[]string{"/all/0/cmp", "/all/1/field/op", "/all/1/field/path"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, problems := Parse(json.RawMessage(tc.node))
			var got []string
			for _, p := range problems {
				got = append(got, p.Pointer)
				rule := RuleInvalid
				if strings.HasSuffix(p.Pointer, "/linked") {
					rule = RuleNotAvailable
				}
				if p.Rule != rule {
					t.Errorf("%s: rule %q, want %q", p.Pointer, p.Rule, rule)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("problems = %q, want %q", got, tc.want)
			}
		})
	}
}

// A problem names a position, never a value from the node.
func TestParseProblemsCarryNoValues(t *testing.T) {
	_, got := Parse(json.RawMessage(`{"all":[{"field":{"path":"secret_path","op":"secret_op","value":"secret_value"}},{"secret_key":1}]}`))
	if len(got) == 0 {
		t.Fatal("no problems")
	}
	for _, problem := range got {
		p := problem.Pointer
		if strings.Contains(p, "secret_path") || strings.Contains(p, "secret_op") || strings.Contains(p, "secret_value") {
			t.Errorf("problem %q carries a value", p)
		}
	}
}

func TestProperties(t *testing.T) {
	n := mustParse(t, `{"all":[
	  {"field":{"path":"/status","op":"eq","value":"a"}},
	  {"not":{"any":[{"field":{"path":"/address/city","op":"in","value":["x"]}},{"field":{"path":"/a~1b","op":"ne","value":1}}]}},
	  {"field":{"path":"//x","op":"eq","value":1}}]}`)
	want := []PathRef{
		{Property: "status", Pointer: "/all/0/field/path"},
		{Property: "address", Pointer: "/all/1/not/any/0/field/path"},
		{Property: "a/b", Pointer: "/all/1/not/any/1/field/path"},
		{Property: "", Pointer: "/all/2/field/path"},
	}
	if got := n.Properties(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Properties = %+v, want %+v", got, want)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	src := `{"all":[{"field":{"path":"/status","op":"eq","value":"a"}},{"not":{"any":[{"field":{"path":"/n","op":"in","value":[1,2]}}]}}]}`
	var n Node
	if err := json.Unmarshal([]byte(src), &n); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(n, mustParse(t, src)) {
		t.Fatalf("UnmarshalJSON = %+v, Parse = %+v", n, mustParse(t, src))
	}
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != src {
		t.Fatalf("Marshal = %s, want %s", b, src)
	}
	var bad Node
	err = json.Unmarshal([]byte(`{"cmp":1}`), &bad)
	var pe *Error
	if !errors.As(err, &pe) || !reflect.DeepEqual(pe.Pointers, []string{"/cmp"}) {
		t.Fatalf("Unmarshal error = %v, want *Error at /cmp", err)
	}
}

// The criteria leaves survive a round trip, and a when refuses each of them.
func TestCriteriaLeaves(t *testing.T) {
	const id = "7f0a1c9e-0000-4000-8000-000000000001"
	src := `{"all":[{"param":{"name":"p","op":"in","value":[1,"x"]}},{"not":{"member_of":{"groups":["` + id + `"]}}},` +
		`{"any":[{"in_group_param":{"principal":"a","group":"b"}},{"field":{"path":"/n","op":"eq","value":1}}]}]}`
	n, bad := ParseCriteria(json.RawMessage(src))
	if len(bad) > 0 {
		t.Fatal(bad)
	}
	if b, err := json.Marshal(n); err != nil || string(b) != src {
		t.Fatalf("Marshal = %s, %v", b, err)
	}
	var ptrs []string
	n.Leaves(func(ptr string, _ Node) { ptrs = append(ptrs, ptr) })
	if want := []string{"/all/0/param", "/all/1/not/member_of", "/all/2/any/0/in_group_param", "/all/2/any/1/field"}; !reflect.DeepEqual(ptrs, want) {
		t.Errorf("Leaves = %q, want %q", ptrs, want)
	}
	// Only the field leaf reads the record.
	if got, want := n.Properties(), []PathRef{{Property: "n", Pointer: "/all/2/any/1/field/path"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Properties = %+v, want %+v", got, want)
	}
	want := []Problem{{"/all/0/param", RuleInvalid}, {"/all/1/not/member_of", RuleInvalid}, {"/all/2/any/0/in_group_param", RuleInvalid}}
	if _, got := Parse(json.RawMessage(src)); !reflect.DeepEqual(got, want) {
		t.Errorf("as a when: %+v, want %+v", got, want)
	}
	// Without its two ids the pair does not hold; the empty node never does.
	if (Node{InGroupParam: &InGroupParam{"a", "b"}}).Eval(Env{Members: map[Pair]bool{{}: true}}) || (Node{}).Eval(Env{}) {
		t.Error("a leaf without ids, or no leaf, holds")
	}
	if _, bad := ParseCriteria(json.RawMessage(`{"param":{"name":"a","name":"b"}}`)); !reflect.DeepEqual(bad, []Problem{{"/param", RuleInvalid}}) {
		t.Errorf("a repeated member: %+v", bad)
	}
}

func FuzzParseCriteria(f *testing.F) {
	f.Add([]byte(`{"any":[{"param":{"name":"p","op":"eq","value":1}},{"not":{"member_of":{"users":["7f0a1c9e-0000-4000-8000-000000000001"]}}}]}`))
	f.Add([]byte(`{"in_group_param":{"principal":"a","group":"b"}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		n, bad := ParseCriteria(json.RawMessage(b))
		if len(bad) > 0 {
			return
		}
		n.Eval(Env{})
		out, err := json.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		if again, bad := ParseCriteria(out); len(bad) > 0 || !reflect.DeepEqual(again, n) {
			t.Fatalf("re-parse of %s: %q", out, bad)
		}
	})
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(leaf))
	f.Add([]byte(list("all", 3, nest(leaf, 3))))
	f.Add([]byte(`{"any":[{"field":{"path":"/a","op":"in","value":[1,"x",null]}}]}`))
	f.Add([]byte(`{"not":{"not":{"cmp":[]}}}`))
	f.Add([]byte(`{"field":{"path":"/n","op":"eq","op":"ne"}}`))
	f.Add([]byte(`[[[[{}]]]]`))
	r := map[string]any{"a": 1.0, "n": "x"}
	f.Fuzz(func(t *testing.T, b []byte) {
		n, bad := Parse(json.RawMessage(b))
		if len(bad) > 0 {
			return
		}
		// An accepted node is within every limit and evaluates without panic.
		n.Holds(r)
		if got := len(n.Properties()); got < 1 || got > MaxLeaves {
			t.Fatalf("accepted node with %d leaves", got)
		}
		if d := depth(n); d > MaxDepth {
			t.Fatalf("accepted node of depth %d", d)
		}
		out, err := json.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		again, bad := Parse(out)
		if len(bad) > 0 || !reflect.DeepEqual(again, n) {
			t.Fatalf("re-parse of %s: %v %q", out, fmt.Sprint(again), bad)
		}
	})
}

func depth(n Node) int {
	d := 0
	for _, c := range append(append([]Node{}, n.All...), n.Any...) {
		d = max(d, depth(c))
	}
	if n.Not != nil {
		d = max(d, depth(*n.Not))
	}
	return d + 1
}
