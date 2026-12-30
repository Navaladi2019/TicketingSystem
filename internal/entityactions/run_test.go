package entityactions

import (
	"encoding/json"
	"fmt"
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

// Every id a criterion or an enum names is looked up too, not only edits'.
func TestReferencesInCriteriaAndEnums(t *testing.T) {
	const a, b, c, e = "7f0a1c9e-0000-4000-8000-00000000000a", "7f0a1c9e-0000-4000-8000-00000000000b", "7f0a1c9e-0000-4000-8000-00000000000c", "7f0a1c9e-0000-4000-8000-00000000000e"
	s := doc(`"params":` + params(`"g":{"type":"string","format":"uuid","x-nava-ref":"group","enum":["`+strings.ToUpper(a)+`"]},
"u":{"type":"string","format":"uuid","x-nava-ref":"principal"},"plain":{"type":"string","format":"uuid","enum":["`+e+`"]}`, ``) + `,"edits":` + oneEdit + `,
"criteria":{"all":[{"field":{"path":"/assignment_group","op":"in","value":["` + b + `",null,"` + a + `"]}},{"field":{"path":"/assignee","op":"ne","value":"` + userID + `"}},
{"not":{"field":{"path":"/requester","op":"eq","value":"` + otherUserID + `"}}},{"param":{"name":"u","op":"in","value":["` + c + `","kim"]}},
{"param":{"name":"plain","op":"eq","value":"` + e + `"}},{"field":{"path":"/title","op":"eq","value":"` + e + `"}},{"field":{"path":"/assignee/x","op":"eq","value":"` + e + `"}}]}`)
	got := mustParse(t, s).References(incident(t))
	want := References{Groups: []uuid.UUID{id(a), id(b)}, Principals: []uuid.UUID{id(userID), id(otherUserID), id(c)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("References = %+v, want %+v", got, want)
	}
}

// An id means the same in capitals: in a param leaf, in an enum and in the
// values given. All other text is compared exactly.
func TestIDsIgnoreLetterCase(t *testing.T) {
	const lower, other = "7f0a1c9e-0000-4000-8000-00000000abcd", "7f0a1c9e-0000-4000-8000-00000000abce"
	upper := strings.ToUpper(lower)
	document := func(schema, op, value string) string {
		return doc(`"params":` + params(`"v":`+schema, `"v"`) + `,"edits":[{"set":{"field":"assignment_group","param":"v"}}],
"criteria":{"param":{"name":"v","op":"` + op + `","value":` + value + `}}`)
	}
	const uuidInput = `{"type":"string","format":"uuid"}`
	for _, literal := range []string{lower, upper} {
		for _, given := range []string{lower, upper} {
			for _, tc := range []struct {
				op, value string
				want      bool
			}{
				{"eq", `"` + literal + `"`, true},
				{"ne", `"` + literal + `"`, false},
				{"in", `["` + other + `","` + literal + `"]`, true},
				{"in", `["` + other + `"]`, false},
			} {
				a := parseAction(t, document(uuidInput, tc.op, tc.value), "a")
				values := map[string]any{"v": given}
				in, bad := a.ValidateInputs(values)
				if len(bad) > 0 {
					t.Fatal(bad)
				}
				if got := a.Evaluate(in, Facts{}); got != tc.want {
					t.Errorf("%s %s, given %s: %v, want %v", tc.op, tc.value, given, got, tc.want)
				}
				if got := a.Patch(in)["assignment_group"]; got != lower {
					t.Errorf("Patch writes %v, want the id in lower case", got)
				}
				if values["v"] != given {
					t.Error("the caller's map was changed")
				}
			}
			a := parseAction(t, document(`{"type":"string","format":"uuid","enum":["`+literal+`"]}`, "ne", `null`), "a")
			if _, bad := a.ValidateInputs(map[string]any{"v": given}); len(bad) > 0 {
				t.Errorf("enum %s, given %s: %+v", literal, given, bad)
			}
			if _, bad := a.ValidateInputs(map[string]any{"v": other}); !slices.Equal(bad, []Problem{{"/inputs/v", RuleEnum}}) {
				t.Errorf("an id outside the enum: %+v", bad)
			}
			if !strings.Contains(string(a.Params), literal) {
				t.Error("Params is not as written")
			}
		}
	}

	// A plain string, also one that holds an id, and a date-time.
	for _, tc := range []struct{ schema, literal, given string }{
		{`{"type":"string"}`, "New", "new"},
		{`{"type":"string"}`, upper, lower},
		{`{"type":"string","format":"date-time"}`, "2026-02-28T10:00:00Z", "2026-02-28t10:00:00z"},
		{`{"type":"string","format":"date-time"}`, "2026-02-28T10:00:00Z", "2026-02-28T10:00:00.0Z"},
	} {
		a := parseAction(t, document(tc.schema, "eq", `"`+tc.literal+`"`), "a")
		in, bad := a.ValidateInputs(map[string]any{"v": tc.given})
		if len(bad) > 0 {
			t.Fatal(bad)
		}
		if a.Evaluate(in, Facts{}) {
			t.Errorf("%s equals %s", tc.given, tc.literal)
		}
		if got := a.Patch(in)["assignment_group"]; got != tc.given {
			t.Errorf("Patch writes %v, want %s", got, tc.given)
		}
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
	leaf := func(name, op, value string) string {
		return criteria(`{"field":{"path":"/` + name + `","op":"` + op + `","value":` + value + `}}`)
	}
	param := func(name, op, value string) string {
		return criteria(`{"param":{"name":"` + name + `","op":"` + op + `","value":` + value + `}}`)
	}
	// from sets a field from the optional input "to" of this schema.
	from := func(name, schema string) string {
		return doc(`"params":` + params(`"to":`+schema, ``) + `,"edits":[{"set":{"field":"` + name + `","param":"to"}}]`)
	}
	// toState sets the state from the input "to" and the title from "why", and
	// compares one of them with a literal.
	toState := func(name, op, value string) string {
		return doc(`"params":` + params(`"to":{"type":"string"},"why":{"type":"string"}`, `"to"`) +
			`,"edits":[{"set":{"field":"title","param":"why"}},{"set":{"field":"state","param":"to"}}],` +
			`"criteria":{"param":{"name":"` + name + `","op":"` + op + `","value":` + value + `}}`)
	}
	const (
		inField  = a + "/criteria/field/value"
		inParam  = a + "/criteria/param/value"
		setParam = a + "/edits/0/set/param"
		group    = `{"type":"string","format":"uuid","x-nava-ref":"group"`
		person   = `{"type":"string","format":"uuid","x-nava-ref":"principal"`
	)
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

		{"states in a criterion", leaf("state", "in", `["new","closed"]`), nil},
		{"below the state is not the state", leaf("state/x", "eq", `"closd"`), nil},
		{"any text on another field", leaf("title", "eq", `"closd"`), nil},
		{"misspelt state", leaf("state", "ne", `"closd"`), []Problem{{inField, RuleUnknownState}}},
		{"misspelt state in a list", leaf("state", "in", `["new","closd",null]`), []Problem{{inField + "/1", RuleUnknownState}, {inField + "/2", RuleNullComparison}}},
		{"no state", leaf("state", "eq", `null`), []Problem{{inField, RuleNullComparison}}},
		{"state in capitals", leaf("state", "eq", `"New"`), []Problem{{inField, RuleUnknownState}}},
		{"known team in a criterion", leaf("assignment_group", "eq", `"`+teamID+`"`), nil},
		{"no team in a criterion", leaf("assignment_group", "eq", `null`), []Problem{{inField, RuleNullComparison}}},
		{"known person or none", leaf("assignee", "in", `[null,"`+userID+`"]`), []Problem{{inField + "/0", RuleNullComparison}}},
		{"another tenant's team", leaf("assignment_group", "ne", `"`+otherTeamID+`"`), []Problem{{inField, RuleUnknownReference}}},
		{"another tenant's person in a list", leaf("requester", "in", `["`+userID+`","`+otherUserID+`"]`), []Problem{{inField + "/1", RuleUnknownReference}}},
		{"a team is no person", leaf("assignee", "eq", `"`+teamID+`"`), []Problem{{inField, RuleUnknownReference}}},
		{"a known team in capitals", leaf("assignment_group", "ne", `"`+strings.ToUpper(teamID)+`"`), []Problem{{inField, RuleUnknownReference}}},
		{"a number for a team", leaf("assignment_group", "eq", `1`), []Problem{{inField, RuleUnknownReference}}},
		{"a list for a team", leaf("assignment_group", "eq", `["`+teamID+`"]`), []Problem{{inField, RuleUnknownReference}}},
		{"known team of an input", param("team", "eq", `"`+strings.ToUpper(teamID)+`"`), nil},
		{"unknown team of an input", param("opt", "eq", `"`+otherTeamID+`"`), []Problem{{inParam, RuleUnknownReference}}},
		{"unknown person of an input", param("person", "in", `["`+userID+`","`+teamID+`","kim"]`), []Problem{{inParam + "/1", RuleUnknownReference}, {inParam + "/2", RuleUnknownReference}}},
		{"no input is null", param("team", "ne", `null`), []Problem{{inParam, RuleNullComparison}}},
		{"an input that names nobody", param("p", "eq", `"`+otherTeamID+`"`), nil},
		{"team enum", from("assignment_group", group+`,"enum":["`+strings.ToUpper(teamID)+`"]}`), nil},
		{"unknown in a team enum", from("assignment_group", group+`,"enum":["`+teamID+`","`+otherTeamID+`"]}`), []Problem{{enum + "1", RuleUnknownReference}}},
		{"unknown in an enum of an input that sets another field", from("title", person+`,"enum":["`+teamID+`"]}`), []Problem{{enum + "0", RuleUnknownReference}}},
		{"optional team input", from("assignment_group", group+`}`), nil},
		{"optional person input", from("requester", person+`}`), nil},
		{"team from plain text", from("assignment_group", `{"type":"string"}`), []Problem{{setParam, RuleRequiredReferenceInput}}},
		{"person from an unmarked id", from("assignee", `{"type":"string","format":"uuid"}`), []Problem{{setParam, RuleRequiredReferenceInput}}},
		{"requester from a team", from("requester", group+`}`), []Problem{{setParam, RuleRequiredReferenceInput}}},
		{"team from a person", from("assignment_group", person+`}`), []Problem{{setParam, RuleRequiredReferenceInput}}},

		{"input that sets the state, real states", toState("to", "in", `["new","closed"]`), nil},
		{"input that sets the state, misspelt", toState("to", "ne", `"closd"`), []Problem{{inParam, RuleUnknownState}}},
		{"input that sets the state, null", toState("to", "ne", `null`), []Problem{{inParam, RuleNullComparison}}},
		{"input that sets the state, one misspelt in a list", toState("to", "in", `["new","closd","closed"]`), []Problem{{inParam + "/1", RuleUnknownState}}},
		{"input that doesn't set the state", toState("why", "ne", `"closd"`), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustParse(t, tc.doc).Check(incident(t), known); !slices.Equal(got, tc.want) {
				t.Fatalf("Check = %+v\nwant    %+v", got, tc.want)
			}
		})
	}
}

// A missing value equals nothing, not even null, so a leaf that compares with
// null never does what it seems to say. Check refuses it, with that one problem
// at that place. Parse accepts it: a stored document must stay readable.
func TestCheckRefusesComparingWithNull(t *testing.T) {
	known := Known{Groups: map[uuid.UUID]bool{id(teamID): true}, Principals: map[uuid.UUID]bool{id(userID): true}}
	// "to" sets the state; "note" is an ordinary input.
	document := func(node string) string {
		return doc(`"params":` + params(`"to":{"type":"string"},"note":{"type":"string"},
"team":{"type":"string","format":"uuid","x-nava-ref":"group"},"person":{"type":"string","format":"uuid","x-nava-ref":"principal"}`, ``) +
			`,"edits":[{"set":{"field":"state","param":"to"}}],"criteria":` + node)
	}
	for _, target := range []struct{ kind, name, valid string }{
		{"field", `"path":"/state"`, `"new"`},
		{"field", `"path":"/assignment_group"`, `"` + teamID + `"`},
		{"field", `"path":"/assignee"`, `"` + userID + `"`},
		{"field", `"path":"/title"`, `"x"`},
		{"field", `"path":"/address/city"`, `"x"`},
		{"param", `"name":"to"`, `"new"`},
		{"param", `"name":"team"`, `"` + teamID + `"`},
		{"param", `"name":"person"`, `"` + userID + `"`},
		{"param", `"name":"note"`, `"x"`},
	} {
		for _, tc := range []struct {
			op, value string
			at        []string // of the problems, below the leaf's value
		}{
			{"eq", `null`, []string{""}},
			{"ne", `null`, []string{""}},
			{"in", `[null]`, []string{"/0"}},
			{"in", `[ null , ` + target.valid + `, null ]`, []string{"/0", "/2"}},
			{"eq", target.valid, nil},
			{"in", `[` + target.valid + `]`, nil},
		} {
			leaf := `{"` + target.kind + `":{` + target.name + `,"op":"` + tc.op + `","value": ` + tc.value + ` }}`
			for _, around := range []struct{ open, end, ptr string }{
				{``, ``, ``},
				{`{"not":`, `}`, "/not"},
				{`{"any":[{"all":[{"not":`, `}]}]}`, "/any/0/all/0/not"},
			} {
				node := around.open + leaf + around.end
				t.Run(node, func(t *testing.T) {
					var want []Problem
					for _, at := range tc.at {
						want = append(want, Problem{"/actions/a/criteria" + around.ptr + "/" + target.kind + "/value" + at, RuleNullComparison})
					}
					if got := mustParse(t, document(node)).Check(incident(t), known); !slices.Equal(got, want) {
						t.Fatalf("Check = %+v\nwant    %+v", got, want)
					}
				})
			}
		}
	}

	// null that isn't compared with, or stands deeper in the value.
	for name, s := range map[string]string{
		"in a list value":        document(`{"field":{"path":"/tags","op":"eq","value":[null]}}`),
		"in an object value":     document(`{"field":{"path":"/address","op":"ne","value":{"city":null}}}`),
		"in a list in an in":     document(`{"field":{"path":"/tags","op":"in","value":[[null],["a"]]}}`),
		"the text null":          document(`{"field":{"path":"/title","op":"eq","value":"null"}}`),
		"in an enum":             doc(`"params":` + params(`"x":{"type":"string","enum":["a",null]}`, ``) + `,"edits":` + oneEdit),
		"an edit clears a field": literal("assignee", `null`),
	} {
		t.Run(name, func(t *testing.T) {
			if got := mustParse(t, s).Check(incident(t), known); got != nil {
				t.Fatalf("Check = %+v, want none", got)
			}
		})
	}
	// The enum of an input with x-nava-ref keeps the answer it had.
	s := doc(`"params":` + params(`"g":{"type":"string","format":"uuid","x-nava-ref":"group","enum":["`+teamID+`",null]}`, ``) + `,"edits":` + oneEdit)
	if got, want := mustParse(t, s).Check(incident(t), known), []Problem{{"/actions/a/params/properties/g/enum/1", RuleUnknownReference}}; !slices.Equal(got, want) {
		t.Fatalf("Check = %+v, want %+v", got, want)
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
"free":{"type":"array"},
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
		{"NUL in a string", `{"s":"a\u0000"}`, []Problem{{"/inputs/s", RuleFormat}}},
		{"NUL in an id", `{"s":"abc","u":"\u0000"}`, []Problem{{"/inputs/u", RuleFormat}}},
		{"NUL in a list", `{"s":"abc","l":["a","\u0000"]}`, []Problem{{"/inputs/l/1", RuleFormat}}},
		{"NUL in an object", `{"s":"abc","o":{"x":1,"y":"a\u0000b"}}`, []Problem{{"/inputs/o/y", RuleFormat}}},
		{"NUL deep in a list without items", `{"s":"abc","free":[{"k":[{"z":"\u0000"}]}]}`, []Problem{{"/inputs/free/0/k/0/z", RuleFormat}}},
		{"NUL in a name", `{"s":"abc","free":[{"a\u0000":1}]}`, []Problem{{"/inputs/free/0", RuleFormat}}},
		{"NUL in an input's name", `{"s":"abc","a\u0000":1}`, []Problem{{"/inputs", RuleFormat}}},
		{"the text \\u0000 is no NUL", `{"s":"abc","free":["\\u0000"]}`, nil},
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

// The pointers of all values given are limited together, exactly: a refusal
// builds each of them, and names chosen by the caller make them long.
func TestValidateInputsLimitsPointers(t *testing.T) {
	if MaxInputPointers > 65_536 {
		t.Errorf("MaxInputPointers = %d, want at most 65,536", MaxInputPointers)
	}
	// given has pointers of this total: "/inputs", "/inputs/p", one for each
	// value in the list, and "/inputs/" with a name that uses up the rest.
	given := func(total int) (*Action, map[string]any) {
		rest := total - len("/inputs") - len("/inputs/p") - len("/inputs/")
		var list []any
		for {
			next := len(fmt.Sprintf("/inputs/p/%d", len(list)))
			if rest-next < 1 {
				break
			}
			list, rest = append(list, "x"), rest-next
		}
		name := strings.Repeat("n", rest)
		a := parseAction(t, doc(`"params":`+params(`"p":{"type":"array","items":{"type":"string"}},"`+name+`":{"type":"boolean"}`, ``)+`,"edits":`+oneEdit), "a")
		return a, map[string]any{"p": list, name: true}
	}
	a, values := given(MaxInputPointers)
	if _, bad := a.ValidateInputs(values); len(bad) > 0 {
		t.Errorf("at the limit: %+v", bad)
	}
	if n := len(values["p"].([]any)); n < 4_700 {
		t.Errorf("a list of %d values reaches the limit, want room for 4,700", n)
	}
	// One byte more; nothing else is checked then.
	a, values = given(MaxInputPointers + 1)
	values["p"].([]any)[0] = json.Number("1e999")
	want := []Problem{{"/inputs", RuleLimitExceeded}}
	if _, bad := a.ValidateInputs(values); !slices.Equal(bad, want) {
		t.Errorf("one over: %+v, want %+v", bad, want)
	}
	// Names count as they are written in a pointer: "~" and "/" take two.
	for _, name := range []string{"~", "/"} {
		n := MaxInputPointers/2 - 5 // over the limit only if each takes two
		values := map[string]any{strings.Repeat(name, n): true}
		if _, bad := a.ValidateInputs(values); !slices.Equal(bad, want) {
			t.Errorf("a name of %d %q: %d problems, want %+v", n, name, len(bad), want)
		}
	}
}

// Numbers compared by the schema library are short and have a small exponent:
// those in a document's enum, minimum and maximum, and every number given.
func TestComparedNumbersAreSmall(t *testing.T) {
	const at = "/actions/a/params/properties/p/items/"
	items := func(schema string) string { return input(`{"type":"array","items":{"type":"number",` + schema + `}}`) }
	keywords := map[string]struct{ before, after, pointer string }{
		"enum":    {`"enum":[1,`, `]`, at + "enum/1"},
		"minimum": {`"minimum":`, ``, at + "minimum"},
		"maximum": {`"maximum":`, ``, at + "maximum"},
	}
	a := parseAction(t, items(`"title":"any"`), "a")
	for number, allowed := range map[string]bool{
		"0." + strings.Repeat("1", MaxNumber-2): true,
		"0." + strings.Repeat("1", MaxNumber-1): false,
		"-" + strings.Repeat("7", MaxNumber-1):  true,
		"-" + strings.Repeat("7", MaxNumber):    false,
		"1e32":                                  true,
		"1E+32":                                 true,
		"1e33":                                  false,
		"1E33":                                  false,
		"1E+0308":                               false,
		"1e-32":                                 true,
		"1e-33":                                 false,
		"1e308":                                 false,
		"1e-7":                                  true,
	} {
		for keyword, k := range keywords {
			var want []Problem
			if !allowed {
				want = []Problem{{k.pointer, RuleLimitExceeded}}
			}
			if _, got := Parse([]byte(items(k.before + number + k.after))); !slices.Equal(got, want) {
				t.Errorf("%s of %s: %+v, want %+v", keyword, number, got, want)
			}
		}
		var want []Problem
		if !allowed {
			want = []Problem{{"/inputs/p/0", RuleRange}}
		}
		if _, got := a.ValidateInputs(map[string]any{"p": []any{json.Number(number)}}); !slices.Equal(got, want) {
			t.Errorf("input %s: %+v, want %+v", number, got, want)
		}
	}
	// A number that isn't compared keeps the limit of comparableNumber.
	long := "0." + strings.Repeat("1", 900)
	mustParse(t, literal("n", long))
	mustParse(t, criteria(`{"param":{"name":"p","op":"eq","value":`+long+`}}`))
}

// A value in an enum is a scalar: with lists, each level of nesting would
// compare the same input values again.
func TestEnumsHoldScalarsOnly(t *testing.T) {
	const p = "/actions/a/params/properties/p"
	for schema, want := range map[string][]Problem{
		`{"type":"string","enum":["a",1,-1.5,true,false,null]}`:   nil,
		`{"type":"array","items":{"type":"string","enum":["a"]}}`: nil,
		`{"type":"array","enum":["a",[],{}]}`:                     {{p + "/enum/1", RuleInvalid}, {p + "/enum/2", RuleInvalid}},
		`{"type":"array","items":{"type":"object","additionalProperties":false,"properties":{"q":{"type":"array","enum":[[1e99]]}}}}`: {
			{p + "/items/properties/q/enum/0", RuleInvalid}},
	} {
		if _, got := Parse([]byte(input(schema))); !slices.Equal(got, want) {
			t.Errorf("%s: %+v, want %+v", schema, got, want)
		}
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
