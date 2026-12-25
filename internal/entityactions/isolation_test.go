package entityactions

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// An attacker who holds a valid token of one tenant, or a caller whose mask
// hides a field, must learn nothing from an action document or from running
// one (ADR-019-A3 A3-8, A3-9).

// A caller who can't read legal_hold gets one answer whatever its value is,
// for any shape of criteria, and that answer is a refusal.
func TestAnswerNeverDependsOnAHiddenValue(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1643, 8))
	leaves := []string{
		`{"field":{"path":"/legal_hold","op":"eq","value":true}}`,
		`{"field":{"path":"/legal_hold","op":"ne","value":true}}`,
		`{"field":{"path":"/legal_hold","op":"in","value":[true,null]}}`,
		`{"field":{"path":"/legal_hold/x/0","op":"ne","value":1}}`,
		`{"field":{"path":"/title","op":"eq","value":"x"}}`,
		`{"param":{"name":"p","op":"ne","value":"x"}}`,
		`{"member_of":{"users":["` + userID + `"]}}`,
		inPair,
	}
	var tree func(level int) string
	tree = func(level int) string {
		switch k := rnd.IntN(4); {
		case level >= 4 || k == 0:
			return leaves[rnd.IntN(len(leaves))]
		case k == 1:
			return `{"not":` + tree(level+1) + `}`
		default:
			return fmt.Sprintf(`{%q:[%s,%s]}`, []string{"all", "any"}[k-2], tree(level+1), tree(level+1))
		}
	}
	hiddenRead := 0
	for range 2000 {
		node := tree(1)
		a := parseAction(t, criteria(node), "a")
		in, bad := a.ValidateInputs(map[string]any{"team": teamID, "person": userID})
		if len(bad) > 0 {
			t.Fatal(bad)
		}
		reads := slices.Contains(a.CriteriaFields(), "legal_hold")
		if reads {
			hiddenRead++
		}
		var answers []bool
		for _, held := range []any{true, false, nil, map[string]any{"x": []any{json.Number("1")}}, "absent"} {
			rec := map[string]any{"title": "x", "legal_hold": held}
			if held == "absent" {
				delete(rec, "legal_hold")
			}
			answers = append(answers, a.Evaluate(in, Facts{Record: rec, Hidden: []string{"legal_hold"}, Caller: id(userID)}))
		}
		if len(slices.Compact(slices.Clone(answers))) != 1 {
			t.Fatalf("%s: the answers %v tell the hidden value", node, answers)
		}
		if reads && answers[0] {
			t.Fatalf("%s: passed although it reads a hidden field", node)
		}
	}
	if hiddenRead == 0 {
		t.Fatal("no tree read the hidden field: this test proves nothing")
	}
}

// Another tenant's id and one that exists nowhere give the same problems, at
// every position of a document that takes an id or a workflow key.
func TestAnotherTenantsIDLooksUnknown(t *testing.T) {
	foreign, nowhere := otherTeamID, uuid.NewString()
	known := Known{Groups: map[uuid.UUID]bool{id(teamID): true}, Principals: map[uuid.UUID]bool{id(userID): true}}
	leaf := func(kind, member, name, op, value string) string {
		return criteria(`{"not":{"` + kind + `":{"` + member + `":"` + name + `","op":"` + op + `","value":` + value + `}}}`)
	}
	enum := func(kind, value string) string {
		return doc(`"params":` + params(`"r":{"type":"string","format":"uuid","x-nava-ref":"`+kind+`","enum":["`+value+`"]}`, ``) + `,"edits":` + oneEdit)
	}
	for name, doc := range map[string]func(string) string{
		"member_of groups": func(x string) string { return criteria(`{"not":{"member_of":{"groups":["` + x + `"]}}}`) },
		"member_of users":  func(x string) string { return criteria(`{"member_of":{"users":["` + x + `"]}}`) },
		"team literal":     func(x string) string { return literal("assignment_group", `"`+x+`"`) },
		"assignee literal": func(x string) string { return literal("assignee", `"`+x+`"`) },
		"requester":        func(x string) string { return literal("requester", `"`+x+`"`) },
		"team field":       func(x string) string { return leaf("field", "path", "/assignment_group", "eq", `"`+x+`"`) },
		"assignee field":   func(x string) string { return leaf("field", "path", "/assignee", "ne", `"`+x+`"`) },
		"requester field":  func(x string) string { return leaf("field", "path", "/requester", "in", `[null,"`+x+`"]`) },
		"team input":       func(x string) string { return leaf("param", "name", "team", "ne", `"`+x+`"`) },
		"person input":     func(x string) string { return leaf("param", "name", "person", "in", `["`+x+`"]`) },
		"team enum":        func(x string) string { return enum("group", x) },
		"person enum":      func(x string) string { return enum("principal", x) },
		"workflow":         func(x string) string { return effects(`[{"start_workflow":{"workflow":"` + x + `"}}]`) },
	} {
		t.Run(name, func(t *testing.T) {
			a := mustParse(t, doc(foreign)).Check(incident(t), known)
			b := mustParse(t, doc(nowhere)).Check(incident(t), known)
			if len(a) != 1 || !slices.Equal(a, b) {
				t.Errorf("another tenant's: %+v, unknown: %+v; want the same one problem", a, b)
			}
			refs := mustParse(t, doc(foreign)).References(incident(t))
			if len(refs.Groups)+len(refs.Principals)+len(refs.Workflows) != 1 {
				t.Errorf("References = %+v: the caller isn't asked to look the id up", refs)
			}
		})
	}
}
