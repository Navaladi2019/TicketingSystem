package entityactions

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

const (
	otherTeamID = "7f0a1c9e-0000-4000-8000-000000000003"
	otherUserID = "7f0a1c9e-0000-4000-8000-000000000004"

	// inPair is A3-9's criterion on the inputs of criteria().
	inPair = `{"in_group_param":{"principal":"person","group":"team"}}`
	// legalHold is the ADR's criterion "legal hold is not true".
	legalHold = `{"field":{"path":"/legal_hold","op":"ne","value":true}}`
)

func id(s string) uuid.UUID { return uuid.MustParse(s) }

// incident is a type with a field for every check, one of them a category's.
func incident(t *testing.T) *metadata.Compiled {
	t.Helper()
	c, err := metadata.Compile(metadata.Definition{
		Key: "incident", NumberPrefix: "INC",
		Schema: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,
"properties":{"title":{"type":"string"},"state":{"type":"string","enum":["new","in_progress","closed"]},
"assignment_group":{"type":"string","format":"uuid"},"assignee":{"type":"string","format":"uuid"},"requester":{"type":"string","format":"uuid"},
"legal_hold":{"type":"boolean"},"count":{"type":"integer"},"amount":{"type":"number"},"tags":{"type":"array","items":{"type":"string"}},
"address":{"type":"object","additionalProperties":false,"properties":{"city":{"type":"string"}}},
"loose":{"type":["string","number"]},"category":{"type":"string","enum":["network"]},
"token":{"type":"string","x-nava-secret":true}}}`),
		FixedColumns: map[string]string{"state": metadata.ColumnState, "assignment_group": metadata.ColumnAssignmentGroupID,
			"assignee": metadata.ColumnAssigneeID, "requester": metadata.ColumnRequesterID},
		States: metadata.StateModel{Initial: "new", States: []string{"new", "in_progress", "closed"},
			Transitions: []metadata.Transition{{From: "new", To: "in_progress"}, {From: "in_progress", To: "closed"}}},
		Categories: json.RawMessage(`{"format":1,"field":"category","items":{"network":{"properties":{"vlan":{"type":"integer"}}}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReferences(t *testing.T) {
	s := `{"format":"nava.actions/v1","actions":{
"a":{"params":` + noParams + `,"criteria":{"any":[{"member_of":{"groups":["` + teamID + `"],"users":["` + userID + `"]}},{"not":{"member_of":{"groups":["` + strings.ToUpper(otherTeamID) + `","` + teamID + `"]}}}]},
 "edits":[{"set":{"field":"assignee","value":"` + otherUserID + `"}},{"set":{"field":"title","value":"7f0a1c9e-0000-4000-8000-000000000009"}}],
 "side_effects":[{"start_workflow":{"workflow":"w2"}},{"start_workflow":{"workflow":"w1"}}]},
"b":{"params":` + noParams + `,"edits":[{"set":{"field":"assignment_group","value":"` + teamID + `"}},{"set":{"field":"requester","value":"` + userID + `"}},{"set":{"field":"assignee","value":null}}],
 "side_effects":[{"start_workflow":{"workflow":"w1"}}]}}}`
	got := mustParse(t, s).References(incident(t))
	want := References{Groups: []uuid.UUID{id(teamID), id(otherTeamID)}, Principals: []uuid.UUID{id(userID), id(otherUserID)}, Workflows: []string{"w1", "w2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("References = %+v, want %+v", got, want)
	}
}

func TestCheck(t *testing.T) {
	const (
		a     = "/actions/a"
		field = a + "/edits/0/set/field"
		value = a + "/edits/0/set/value"
		enum  = a + "/params/properties/to/enum/"
	)
	state := func(enum string) string {
		return doc(`"params":` + params(`"to":{"type":"string"`+enum+`}`, ``) + `,"edits":[{"set":{"field":"state","param":"to"}}]`)
	}
	known := Known{Groups: map[uuid.UUID]bool{id(teamID): true}, Principals: map[uuid.UUID]bool{id(userID): true}, Workflows: map[string]bool{"onboard": true}}
	for _, tc := range []struct {
		name, doc string
		want      []Problem
	}{
		{"the ADR's example", adrExample, nil},
		{"a string", literal("title", `"x"`), nil},
		{"null clears", literal("count", `null`), nil},
		{"a whole number", literal("count", `3.0`), nil},
		{"a number", literal("amount", `3.5`), nil},
		{"a boolean", literal("legal_hold", `true`), nil},
		{"a list", literal("tags", `["a"]`), nil},
		{"an object", literal("address", `{"city":"Pune"}`), nil},
		{"anything fits a union", literal("loose", `[1]`), nil},
		{"a category's field", literal("vlan", `7`), nil},
		{"a known state", literal("state", `"closed"`), nil},
		{"a known team", literal("assignment_group", `"`+teamID+`"`), nil},
		{"a known person", literal("requester", `"`+userID+`"`), nil},
		{"nobody", literal("assignee", `null`), nil},
		{"a known workflow", effects(`[{"start_workflow":{"workflow":"onboard"}}]`), nil},
		{"a field below the top", criteria(`{"field":{"path":"/address/city","op":"eq","value":1}}`), nil},
		{"state input without enum", state(``), nil},
		{"state input with states", state(`,"enum":["new","closed"]`), nil},

		{"unknown field in an edit", literal("ghost", `1`), []Problem{{field, RuleUnknownField}}},
		{"a path in an edit", literal("/address/city", `"x"`), []Problem{{field, RuleUnknownField}}},
		{"a column in an edit", literal("assignment_group_id", `"x"`), []Problem{{field, RuleUnknownField}}},
		{"unknown field in a criterion", criteria(`{"not":{"field":{"path":"/ghost/x","op":"eq","value":1}}}`), []Problem{{a + "/criteria/not/field/path", RuleUnknownField}}},
		{"secret in an edit", literal("token", `"x"`), []Problem{{field, RuleSecretField}}},
		{"secret in a criterion", criteria(`{"any":[{"field":{"path":"/token","op":"eq","value":"x"}}]}`), []Problem{{a + "/criteria/any/0/field/path", RuleSecretField}}},
		{"unknown state", literal("state", `"open"`), []Problem{{value, RuleUnknownState}}},
		{"state cleared", literal("state", `null`), []Problem{{value, RuleUnknownState}}},
		{"state of another type", literal("state", `1`), []Problem{{value, RuleInvalidValue}, {value, RuleUnknownState}}},
		{"unknown state in an enum", state(`,"enum":["new","open",1]`), []Problem{{enum + "1", RuleUnknownState}, {enum + "2", RuleUnknownState}}},
		{"string for a boolean", literal("legal_hold", `"true"`), []Problem{{value, RuleInvalidValue}}},
		{"fraction for an integer", literal("count", `1.5`), []Problem{{value, RuleInvalidValue}}},
		{"number for a string", literal("title", `1`), []Problem{{value, RuleInvalidValue}}},
		{"object for a list", literal("tags", `{}`), []Problem{{value, RuleInvalidValue}}},
		{"list for an object", literal("address", `[]`), []Problem{{value, RuleInvalidValue}}},
		{"boolean for a number", literal("amount", `false`), []Problem{{value, RuleInvalidValue}}},
		{"unknown team", literal("assignment_group", `"`+otherTeamID+`"`), []Problem{{value, RuleUnknownReference}}},
		{"a person is no team", literal("assignment_group", `"`+userID+`"`), []Problem{{value, RuleUnknownReference}}},
		{"unknown person", literal("assignee", `"`+teamID+`"`), []Problem{{value, RuleUnknownReference}}},
		{"a name for a person", literal("requester", `"kim"`), []Problem{{value, RuleUnknownReference}}},
		{"a number for a person", literal("requester", `1`), []Problem{{value, RuleInvalidValue}}},
		{"unknown in member_of", criteria(`{"member_of":{"groups":["` + teamID + `","` + otherTeamID + `"],"users":["` + teamID + `"]}}`), []Problem{
			{a + "/criteria/member_of/groups/1", RuleUnknownReference}, {a + "/criteria/member_of/users/0", RuleUnknownReference}}},
		{"unknown workflow", effects(`[{"start_workflow":{"workflow":"onboard"}},{"start_workflow":{"workflow":"Other type's"}}]`), []Problem{
			{a + "/side_effects/1/start_workflow/workflow", RuleUnknownWorkflow}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustParse(t, tc.doc).Check(incident(t), known); !slices.Equal(got, tc.want) {
				t.Fatalf("Check = %+v\nwant    %+v", got, tc.want)
			}
		})
	}
}

// A3-T5, the names.
func TestHiddenFields(t *testing.T) {
	passes := `{"param":{"name":"p","op":"ne","value":"x"}}`
	city := `{"field":{"path":"/address/city","op":"ne","value":"x"}}`
	for _, tc := range []struct {
		name, node string
		hidden     []string
		want       []string
	}{
		{"directly", legalHold, []string{"legal_hold"}, []string{"legal_hold"}},
		{"inside not", `{"not":{"field":{"path":"/legal_hold","op":"eq","value":true}}}`, []string{"legal_hold"}, []string{"legal_hold"}},
		{"in an any whose other branch passes", `{"any":[` + passes + `,` + legalHold + `]}`, []string{"legal_hold"}, []string{"legal_hold"}},
		{"a path inside it", `{"all":[` + city + `]}`, []string{"address"}, []string{"address"}},
		{"an escaped name", `{"field":{"path":"/a~1b/c","op":"ne","value":"x"}}`, []string{"a/b"}, []string{"a/b"}},
		{"two, sorted, once", `{"all":[` + legalHold + `,` + city + `,` + legalHold + `]}`, []string{"legal_hold", "x", "address"}, []string{"address", "legal_hold"}},
		{"another field is hidden", legalHold, []string{"title"}, nil},
		{"nothing is hidden", legalHold, nil, nil},
		{"an input of that name", passes, []string{"p"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := parseAction(t, criteria(tc.node), "a")
			if got := a.HiddenFields(tc.hidden); !slices.Equal(got, tc.want) {
				t.Fatalf("HiddenFields = %q, want %q", got, tc.want)
			}
			// Every one of these criteria passes on an empty record, so running
			// refuses exactly when that list is not empty.
			if got, want := a.Evaluate(Inputs{}, Facts{Hidden: tc.hidden}), len(tc.want) == 0; got != want {
				t.Errorf("Evaluate = %v, want %v", got, want)
			}
		})
	}
	a := parseAction(t, edits(oneEdit), "a")
	if a.CriteriaFields() != nil || a.HiddenFields([]string{"title"}) != nil {
		t.Error("an action without criteria reads a field")
	}
}

// The bug A3-8 closes: with the hidden field left out of the record, today's
// evaluation passes "legal hold is not true". With the check, the answer is
// the same whatever the hidden value is.
func TestHiddenFieldWouldPassWithoutTheCheck(t *testing.T) {
	a := parseAction(t, criteria(legalHold), "a")
	if !a.Criteria.Holds(map[string]any{}) {
		t.Fatal("today's evaluation refuses a missing field: this test proves nothing")
	}
	for _, rec := range []map[string]any{{"legal_hold": true}, {"legal_hold": false}, {}} {
		if a.Evaluate(Inputs{}, Facts{Record: rec, Hidden: []string{"legal_hold"}}) {
			t.Errorf("record %v: passed", rec)
		}
	}
	// A field the caller can see but that is empty keeps today's meaning.
	if !a.Evaluate(Inputs{}, Facts{Record: map[string]any{}}) {
		t.Error("a visible empty field was refused")
	}
}

func TestEvaluate(t *testing.T) {
	member := map[condition.Pair]bool{{Principal: id(userID), Group: id(teamID)}: true}
	given := map[string]any{"team": teamID, "person": userID, "p": "x"}
	without := map[string]any{"team": teamID, "person": userID}
	param := func(op, value string) string { return `{"param":{"name":"p","op":"` + op + `","value":` + value + `}}` }
	title := `{"field":{"path":"/title","op":"eq","value":"x"}}`
	for _, tc := range []struct {
		name, node string
		in         map[string]any
		facts      Facts
		want       bool
	}{
		{"field", title, without, Facts{Record: map[string]any{"title": "x"}}, true},
		{"field, no", title, without, Facts{Record: map[string]any{"title": "y"}}, false},
		{"param eq", param("eq", `"x"`), given, Facts{}, true},
		{"param eq, no", param("eq", `"y"`), given, Facts{}, false},
		{"param ne", param("ne", `"y"`), given, Facts{}, true},
		{"param ne, no", param("ne", `"x"`), given, Facts{}, false},
		{"param in", param("in", `["y","x"]`), given, Facts{}, true},
		{"param in, no", param("in", `["y"]`), given, Facts{}, false},
		{"param is not coerced", param("eq", `1`), given, Facts{}, false},
		{"missing eq", param("eq", `null`), without, Facts{}, false},
		{"missing in", param("in", `[null]`), without, Facts{}, false},
		{"missing ne", param("ne", `"x"`), without, Facts{}, true},
		{"param does not read the record", param("eq", `"x"`), without, Facts{Record: map[string]any{"p": "x"}}, false},
		{"member_of by user", `{"member_of":{"groups":["` + otherTeamID + `"],"users":["` + userID + `"]}}`, without, Facts{Caller: id(userID)}, true},
		{"member_of by group", `{"member_of":{"groups":["` + teamID + `"]}}`, without, Facts{Caller: id(userID), Groups: []uuid.UUID{id(otherTeamID), id(teamID)}}, true},
		{"member_of, no", `{"member_of":{"groups":["` + teamID + `"],"users":["` + otherUserID + `"]}}`, without, Facts{Caller: id(userID), Groups: []uuid.UUID{id(otherTeamID)}}, false},
		{"pair", inPair, without, Facts{Members: member}, true},
		{"pair that doesn't hold", inPair, without, Facts{}, false},
		{"pair of another team", inPair, without, Facts{Members: map[condition.Pair]bool{{Principal: id(userID), Group: id(otherTeamID)}: true}}, false},
		{"not in the team, but is", `{"not":` + inPair + `}`, without, Facts{Members: member}, false},
		{"not in the team", `{"not":` + inPair + `}`, without, Facts{}, true},
		{"all", `{"all":[` + inPair + `,` + param("ne", `"x"`) + `]}`, given, Facts{Members: member}, false},
		{"any", `{"any":[` + inPair + `,` + param("eq", `"x"`) + `]}`, given, Facts{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := parseAction(t, criteria(tc.node), "a")
			in, bad := a.ValidateInputs(tc.in)
			if len(bad) > 0 {
				t.Fatal(bad)
			}
			if got := a.Evaluate(in, tc.facts); got != tc.want {
				t.Errorf("Evaluate = %v, want %v", got, tc.want)
			}
		})
	}
	if !parseAction(t, edits(oneEdit), "a").Evaluate(Inputs{}, Facts{}) {
		t.Error("an action without criteria was refused")
	}
	// Inputs nobody validated leave the pair unknown; "not in the team" must
	// not pass on that.
	if parseAction(t, criteria(`{"not":`+inPair+`}`), "a").Evaluate(Inputs{}, Facts{}) {
		t.Error("an unknown pair passed")
	}
}

func TestPairsAndInputReferences(t *testing.T) {
	a := parseAction(t, criteria(`{"any":[{"not":`+inPair+`},`+inPair+`]}`), "a")
	in, bad := a.ValidateInputs(map[string]any{"team": strings.ToUpper(teamID), "person": userID})
	if len(bad) > 0 {
		t.Fatal(bad)
	}
	if got, want := a.Pairs(in), []condition.Pair{{Principal: id(userID), Group: id(teamID)}}; !slices.Equal(got, want) {
		t.Errorf("Pairs = %v, want %v", got, want)
	}
	want := []InputReference{{"person", RefPrincipal, id(userID)}, {"team", RefGroup, id(teamID)}}
	if got := a.InputReferences(in); !slices.Equal(got, want) {
		t.Errorf("InputReferences = %v, want %v", got, want)
	}
	if b := parseAction(t, edits(oneEdit), "a"); b.Pairs(Inputs{}) != nil || b.InputReferences(Inputs{}) != nil {
		t.Error("an action without references names some")
	}
}

func TestValidateInputs(t *testing.T) {
	a := parseAction(t, doc(`"params":`+params(`
"s":{"type":"string","minLength":2,"maxLength":3},"e":{"type":"string","enum":["a","b"]},
"n":{"type":"number","minimum":1,"maximum":5},"i":{"type":"integer"},"b":{"type":"boolean"},
"u":{"type":"string","format":"uuid"},"d":{"type":"string","format":"date"},"dt":{"type":"string","format":"date-time"},
"l":{"type":"array","minItems":1,"maxItems":2,"items":{"type":"string","maxLength":1}},
"o":{"type":"object","additionalProperties":false,"required":["x"],"properties":{"x":{"type":"number"},"y":{"type":"string"}}}`,
		`"s"`)+`,"edits":`+oneEdit), "a")
	for _, tc := range []struct {
		name, in string
		want     []Problem
	}{
		{"all good", `{"s":"éé","e":"b","n":5,"i":2.0,"b":false,"u":"` + teamID + `","d":"2026-02-28","dt":"2026-02-28T10:00:00Z","l":["a","b"],"o":{"x":1}}`, nil},
		{"only the required one", `{"s":"abc"}`, nil},
		{"not declared", `{"s":"abc","a/b":1}`, []Problem{{"/inputs/a~1b", RuleUnknownInput}}},
		{"not declared below", `{"s":"abc","o":{"x":1,"z":1}}`, []Problem{{"/inputs/o/z", RuleUnknownInput}}},
		{"missing", `{}`, []Problem{{"/inputs/s", RuleRequired}}},
		{"missing below", `{"s":"abc","o":{}}`, []Problem{{"/inputs/o/x", RuleRequired}}},
		{"wrong type", `{"s":1}`, []Problem{{"/inputs/s", RuleType}}},
		{"null", `{"s":"abc","e":null}`, []Problem{{"/inputs/e", RuleType}}},
		{"fraction for an integer", `{"s":"abc","i":1.5}`, []Problem{{"/inputs/i", RuleType}}},
		{"not in the list", `{"s":"abc","e":"c"}`, []Problem{{"/inputs/e", RuleEnum}}},
		{"not a uuid", `{"s":"abc","u":"kim"}`, []Problem{{"/inputs/u", RuleFormat}}},
		{"not a date", `{"s":"abc","d":"2026-02-30"}`, []Problem{{"/inputs/d", RuleFormat}}},
		{"not a date-time", `{"s":"abc","dt":"2026-02-28"}`, []Problem{{"/inputs/dt", RuleFormat}}},
		{"too short", `{"s":"a"}`, []Problem{{"/inputs/s", RuleLength}}},
		{"too long", `{"s":"abcd"}`, []Problem{{"/inputs/s", RuleLength}}},
		{"too small", `{"s":"abc","n":0.5}`, []Problem{{"/inputs/n", RuleRange}}},
		{"too large", `{"s":"abc","n":6}`, []Problem{{"/inputs/n", RuleRange}}},
		{"no number we can store", `{"s":"abc","l":[1e999999999],"o":{"x":1e-99999}}`, []Problem{{"/inputs/l/0", RuleRange}, {"/inputs/o/x", RuleRange}}},
		{"no items", `{"s":"abc","l":[]}`, []Problem{{"/inputs/l", RuleItems}}},
		{"three items, one bad", `{"s":"abc","l":["a","bb","c"]}`, []Problem{{"/inputs/l", RuleItems}, {"/inputs/l/1", RuleLength}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dec := json.NewDecoder(strings.NewReader(tc.in))
			dec.UseNumber()
			var values map[string]any
			if err := dec.Decode(&values); err != nil {
				t.Fatal(err)
			}
			if _, got := a.ValidateInputs(values); !slices.Equal(got, tc.want) {
				t.Fatalf("problems = %+v, want %+v", got, tc.want)
			}
		})
	}
	many := map[string]any{"s": "abc"}
	for i := range 150 {
		many["x"+number(i)] = i
	}
	_, first := a.ValidateInputs(many)
	_, again := a.ValidateInputs(many)
	if len(first) != 100 || !slices.Equal(first, again) {
		t.Errorf("150 problems gave %d, the same twice: %v", len(first), slices.Equal(first, again))
	}
	if _, bad := a.ValidateInputs(nil); !slices.Equal(bad, []Problem{{"/inputs/s", RuleRequired}}) {
		t.Errorf("no values: %+v", bad)
	}
	if _, bad := a.ValidateInputs(map[string]any{"s": struct{}{}}); !slices.Equal(bad, []Problem{{"/inputs/s", RuleType}}) {
		t.Errorf("a Go value that is no JSON value: %+v", bad)
	}
}

func TestPatchAndFields(t *testing.T) {
	a := parseAction(t, doc(`"params":`+params(`"to":{"type":"string"},"note":{"type":"string"},"unused":{"type":"string"}`, `"to"`)+`,
"edits":[{"set":{"field":"title","param":"note"}},{"set":{"field":"assignee","value":null}},{"set":{"field":"assignment_group","param":"to"}},
{"set":{"field":"count","value":12345678901234567890}},{"set":{"field":"requester","param":"to"}}]`), "a")
	in, bad := a.ValidateInputs(map[string]any{"to": "x"})
	if len(bad) > 0 {
		t.Fatal(bad)
	}
	want := map[string]any{"assignee": nil, "assignment_group": "x", "count": json.Number("12345678901234567890"), "requester": "x"}
	if got := a.Patch(in); !reflect.DeepEqual(got, want) {
		t.Errorf("Patch = %#v, want %#v", got, want)
	}
	// The write right is checked on every field, given or not.
	if got, want := a.EditedFields(), []string{"assignee", "assignment_group", "count", "requester", "title"}; !slices.Equal(got, want) {
		t.Errorf("EditedFields = %q, want %q", got, want)
	}
	if got, want := a.InputFields(), (map[string][]string{"note": {"title"}, "to": {"assignment_group", "requester"}, "unused": nil}); !reflect.DeepEqual(got, want) {
		t.Errorf("InputFields = %v, want %v", got, want)
	}
	skipped := parseAction(t, edits(`[{"set":{"field":"title","param":"p"}}]`), "a").Patch(Inputs{})
	if b, _ := json.Marshal(skipped); string(b) != `{}` {
		t.Errorf("every edit skipped: %s, want {}", b)
	}
}

// The caller's map can change after validation without changing the inputs.
func TestInputsAreACopy(t *testing.T) {
	a := parseAction(t, edits(`[{"set":{"field":"title","param":"p"}}]`), "a")
	values := map[string]any{"p": "checked"}
	in, _ := a.ValidateInputs(values)
	values["p"] = "changed"
	if got := a.Patch(in)["title"]; got != "checked" {
		t.Errorf("Patch wrote %v", got)
	}
}
