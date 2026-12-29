package entityactions

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// adrExample is the document of ADR-019-A3 "The document", with the two lists
// of ADR-019-A2 for its open_states, empty because publish refuses them until
// S82.
const adrExample = `{
  "format": "nava.actions/v1",
  "finished_states": [],
  "paused_states": [],
  "actions": {
    "assign_to_person": {
      "description": "Give the record to one person in a team.",
      "params": {
        "type": "object", "additionalProperties": false, "required": ["team", "person"],
        "properties": {
          "team":   { "type": "string", "format": "uuid", "x-nava-ref": "group" },
          "person": { "type": "string", "format": "uuid", "x-nava-ref": "principal" } } },
      "criteria": { "in_group_param": { "principal": "person", "group": "team" } },
      "edits": [ { "set": { "field": "assignment_group", "param": "team" } },
                 { "set": { "field": "assignee", "param": "person" } } ],
      "side_effects": []
    }
  },
  "rule_sets": {}
}`

const (
	noParams = `{"type":"object","additionalProperties":false,"properties":{}}`
	oneEdit  = `[{"set":{"field":"title","value":"x"}}]`
	teamID   = "7f0a1c9e-0000-4000-8000-000000000001"
	userID   = "7f0a1c9e-0000-4000-8000-000000000002"
)

// doc is a document with one action "a" of these members.
func doc(members string) string {
	return `{"format":"nava.actions/v1","actions":{"a":{` + members + `}}}`
}

// params is a parameter schema with these properties.
func params(props, required string) string {
	return `{"type":"object","additionalProperties":false,"properties":{` + props + `},"required":[` + required + `]}`
}

// input is a document whose action has the one input p with this schema.
func input(schema string) string {
	return doc(`"params":` + params(`"p":`+schema, ``) + `,"edits":` + oneEdit)
}

// texts is a document whose action also has these members.
func texts(members string) string {
	return doc(members + `,"params":` + noParams + `,"edits":` + oneEdit)
}

// criteria is a document whose action has these criteria, and the inputs p
// and opt (optional), team and person (required references).
func criteria(node string) string {
	return doc(`"params":` + params(`"p":{"type":"string"},"opt":{"type":"string","format":"uuid","x-nava-ref":"group"},`+
		`"team":{"type":"string","format":"uuid","x-nava-ref":"group"},"person":{"type":"string","format":"uuid","x-nava-ref":"principal"}`,
		`"team","person"`) + `,"edits":` + oneEdit + `,"criteria":` + node)
}

// edits is a document whose action has these edits and the optional input p.
func edits(list string) string {
	return doc(`"params":` + params(`"p":{"type":"string"}`, ``) + `,"edits":` + list)
}

// literal is a document whose action sets the field to the value.
func literal(field, value string) string {
	return edits(`[{"set":{"field":"` + field + `","value":` + value + `}}]`)
}

func effects(list string) string {
	return doc(`"params":` + noParams + `,"edits":[],"side_effects":` + list)
}

func mustParse(t *testing.T, s string) *Document {
	t.Helper()
	d, bad := Parse([]byte(s))
	if len(bad) > 0 || d == nil {
		t.Fatalf("Parse problems %+v in\n%s", bad, s)
	}
	return d
}

// parseAction is the action key of the document.
func parseAction(t *testing.T, s, key string) *Action {
	t.Helper()
	a := mustParse(t, s).Actions[key]
	if a == nil {
		t.Fatalf("no action %q", key)
	}
	return a
}

func repeat(n int, f func(i int) string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = f(i)
	}
	return strings.Join(parts, ",")
}

func number(i int) string { return fmt.Sprint(i) }

func TestParseADRExample(t *testing.T) {
	a := parseAction(t, adrExample, "assign_to_person")
	if a.Key != "assign_to_person" || a.Description != "Give the record to one person in a team." || a.Title != "" {
		t.Errorf("action = %+v", a)
	}
	want := []Input{{Name: "person", Required: true, Ref: RefPrincipal, uuid: true}, {Name: "team", Required: true, Ref: RefGroup, uuid: true}}
	if !reflect.DeepEqual(a.Inputs, want) {
		t.Errorf("Inputs = %+v, want %+v", a.Inputs, want)
	}
	if want := []Edit{{Field: "assignment_group", Param: "team"}, {Field: "assignee", Param: "person"}}; !reflect.DeepEqual(a.Edits, want) {
		t.Errorf("Edits = %+v, want %+v", a.Edits, want)
	}
	if a.Criteria == nil || a.Criteria.InGroupParam == nil || a.Criteria.InGroupParam.Group != "team" {
		t.Errorf("Criteria = %+v", a.Criteria)
	}
	if len(a.SideEffects) != 0 || !json.Valid(a.Params) {
		t.Errorf("SideEffects = %v, Params = %s", a.SideEffects, a.Params)
	}
}

func TestParseAccepts(t *testing.T) {
	for name, s := range map[string]string{
		"no actions":                             `{"format":"nava.actions/v1","actions":{}}`,
		"only a side effect":                     effects(`[{"start_workflow":{"workflow":"onboard"}}]`),
		"longest texts":                          texts(`"title":"` + strings.Repeat("é", 120) + `","description":"` + strings.Repeat("é", 1000) + `"`),
		"input named default":                    doc(`"params":` + params(`"default":{"type":"string"}`, `"default"`) + `,"edits":[{"set":{"field":"title","param":"default"}}]`),
		"nested property named default":          input(`{"type":"object","additionalProperties":false,"properties":{"default":{"type":"string"}},"required":["default"]}`),
		"enum value with a member named default": input(`{"type":"object","additionalProperties":false,"enum":[{"default":1}]}`),
		"every array and number keyword":         input(`{"type":"array","title":"t","description":"d","minItems":0,"maxItems":3,"items":{"type":"number","minimum":-1.5,"maximum":2e3,"enum":[1,2]}}`),
		"every string keyword":                   input(`{"type":"string","minLength":1,"maxLength":10,"format":"date-time"}`),
		"25 enum values":                         input(`{"type":"integer","enum":[` + repeat(25, number) + `]}`),
		"action key of 48":                       strings.Replace(edits(oneEdit), `"a"`, `"`+strings.Repeat("a", 48)+`"`, 1),
		"null literal":                           literal("title", `null`),
		"optional input in an edit":              edits(`[{"set":{"field":"title","param":"p"}}]`),
		"param":                                  criteria(`{"all":[{"param":{"name":"p","op":"in","value":["a",1]}},{"not":{"param":{"name":"p","op":"ne","value":null}}}]}`),
		"member_of":                              criteria(`{"any":[{"member_of":{"groups":["` + teamID + `"]}},{"member_of":{"groups":[],"users":["` + userID + `"]}}]}`),
		"escaped backslash is no NUL":            texts(`"title":"\\u0000"`),
		"surrogate pair":                         texts(`"title":"\ud83d\ude00"`),
		"64 levels":                              literal("o", strings.Repeat("[", 58)+strings.Repeat("]", 58)),
	} {
		t.Run(name, func(t *testing.T) { mustParse(t, s) })
	}
}

// One refused document for each rule of the task's tables, and for each shape
// that could be read two ways, with its exact pointer.
func TestParseRefuses(t *testing.T) {
	const (
		a     = "/actions/a"
		p     = a + "/params/properties/p"
		value = a + "/edits/0/set/value"
	)
	one := func(pointer, rule string) []Problem { return []Problem{{pointer, rule}} }
	id := func(int) string { return `"` + teamID + `"` }
	leaf := func(int) string { return `{"param":{"name":"p","op":"eq","value":1}}` }
	for _, tc := range []struct {
		name, doc string
		want      []Problem
	}{
		// The document.
		{"not JSON", `{"format":`, one("", RuleInvalid)},
		{"trailing data", `{"format":"nava.actions/v1","actions":{}} 1`, one("", RuleInvalid)},
		{"not UTF-8", "{\"format\":\"nava.actions/v1\",\"actions\":{},\"\xff\":1}", one("", RuleInvalid)},
		{"not an object", `[]`, one("", RuleInvalid)},
		{"nothing in it", `{}`, []Problem{{"/actions", RuleRequired}, {"/format", RuleRequired}}},
		{"another format", `{"format":"nava.actions/v2","actions":{}}`, one("/format", RuleInvalid)},
		{"unknown member", `{"format":"nava.actions/v1","actions":{},"link/s":1}`, one("/link~1s", RuleUnknownMember)},
		{"actions not an object", `{"format":"nava.actions/v1","actions":[]}`, one("/actions", RuleInvalid)},
		{"rule sets", `{"format":"nava.actions/v1","actions":{},"rule_sets":{"r":[]}}`, one("/rule_sets", RuleNotAvailable)},
		{"rule sets of another type", `{"format":"nava.actions/v1","actions":{},"rule_sets":[]}`, one("/rule_sets", RuleInvalid)},
		// ADR-019-A2 A2-9: two lists in the place of open_states.
		{"finished states", `{"format":"nava.actions/v1","actions":{},"finished_states":["closed"]}`, one("/finished_states", RuleNotAvailable)},
		{"finished states of another type", `{"format":"nava.actions/v1","actions":{},"finished_states":null}`, one("/finished_states", RuleInvalid)},
		{"paused states", `{"format":"nava.actions/v1","actions":{},"paused_states":["on_hold"]}`, one("/paused_states", RuleNotAvailable)},
		{"paused states of another type", `{"format":"nava.actions/v1","actions":{},"paused_states":{}}`, one("/paused_states", RuleInvalid)},
		{"open states are gone", `{"format":"nava.actions/v1","actions":{},"open_states":["new"]}`, one("/open_states", RuleUnknownMember)},
		{"open states are gone, empty too", `{"format":"nava.actions/v1","actions":{},"open_states":[]}`, one("/open_states", RuleUnknownMember)},
		{"duplicate key", `{"format":"nava.actions/v1","actions":{"a":{},"a":{}}}`, one("/actions/a", RuleDuplicateKey)},
		{"duplicate key, spelled otherwise", `{"format":"nava.actions/v1","actions":{},"\u0061ctions":{}}`, one("/actions", RuleDuplicateKey)},
		{"duplicate key in a literal", literal("o", `[{"x":1,"x":2}]`), one(value+"/0/x", RuleDuplicateKey)},
		{"NUL in a string", texts(`"title":"a\u0000"`), one(a+"/title", RuleNulCharacter)},
		{"NUL in a name", literal("o", `{"a\u0000":1}`), one(value, RuleNulCharacter)},
		{"lone surrogate", texts(`"title":"\ud800"`), one(a+"/title", RuleInvalid)},
		{"lone low surrogate", texts(`"title":"\udc00"`), one(a+"/title", RuleInvalid)},
		{"broken surrogate pair", texts(`"title":"\ud800\u0041"`), one(a+"/title", RuleInvalid)},
		{"lone surrogate in a name", literal("o", `{"\ud800":1}`), one(value, RuleInvalid)},
		{"number too large to store", literal("n", `1e400`), one(value, RuleInvalid)},
		{"number too small to store", literal("n", `1e-99999`), one(value, RuleInvalid)},
		{"number too long to store", literal("n", `0.`+strings.Repeat("1", 20000)), one(value, RuleInvalid)},
		{"name too long", literal("o", `{"`+strings.Repeat("k", MaxName+1)+`":1}`), one(value, RuleInvalid)},
		{"65 levels", literal("o", strings.Repeat("[", 59)+strings.Repeat("]", 59)), one(value+strings.Repeat("/0", 58), RuleInvalid)},

		{"65 levels, brackets in a string below", literal("o", strings.Repeat("[", 59)+`"]\"[",{"a":[1]}`+strings.Repeat("]", 59)), one(value+strings.Repeat("/0", 58), RuleInvalid)},

		// Actions.
		{"action key", strings.Replace(edits(oneEdit), `"a"`, `"A"`, 1), one("/actions/A", RuleInvalid)},
		{"action key of 49", strings.Replace(edits(oneEdit), `"a"`, `"`+strings.Repeat("a", 49)+`"`, 1), one("/actions/"+strings.Repeat("a", 49), RuleInvalid)},
		{"action not an object", `{"format":"nava.actions/v1","actions":{"a":1}}`, one(a, RuleInvalid)},
		{"action with nothing", doc(``), []Problem{{a + "/edits", RuleRequired}, {a + "/params", RuleRequired}}},
		{"targets are gone", texts(`"targets":["incident"]`), one(a+"/targets", RuleUnknownMember)},
		{"empty title", texts(`"title":""`), one(a+"/title", RuleInvalid)},
		{"title of 121", texts(`"title":"` + strings.Repeat("é", 121) + `"`), one(a+"/title", RuleInvalid)},
		{"title null", texts(`"title":null`), one(a+"/title", RuleInvalid)},
		{"description of 1001", texts(`"description":"` + strings.Repeat("d", 1001) + `"`), one(a+"/description", RuleInvalid)},
		{"empty", edits(`[]`), one(a, RuleEmpty)},
		{"empty with an empty list", effects(`[]`), one(a, RuleEmpty)},

		// Inputs.
		{"params not an object", doc(`"params":[],"edits":` + oneEdit), one(a+"/params", RuleInvalid)},
		{"params with nothing", doc(`"params":{},"edits":` + oneEdit),
			[]Problem{{a + "/params/additionalProperties", RuleRequired}, {a + "/params/properties", RuleRequired}, {a + "/params/type", RuleRequired}}},
		{"params of another type", doc(`"params":{"type":"array","additionalProperties":true,"properties":[]},"edits":` + oneEdit),
			[]Problem{{a + "/params/additionalProperties", RuleInvalid}, {a + "/params/properties", RuleInvalid}, {a + "/params/type", RuleInvalid}}},
		{"params keyword", doc(`"params":{"type":"object","additionalProperties":false,"properties":{},"$defs":{}},"edits":` + oneEdit), one(a+"/params/$defs", RuleUnsupportedKeyword)},
		{"required names no input", doc(`"params":` + params(``, `"ghost"`) + `,"edits":` + oneEdit), one(a+"/params/required/0", RuleUnknownInput)},
		{"required repeats", doc(`"params":` + params(`"p":{"type":"string"}`, `"p","p"`) + `,"edits":` + oneEdit), one(a+"/params/required/1", RuleInvalid)},
		{"required not a string", doc(`"params":` + params(``, `1`) + `,"edits":` + oneEdit), one(a+"/params/required/0", RuleInvalid)},
		{"required not a list", input(`{"type":"object","additionalProperties":false,"required":"x"}`), one(p+"/required", RuleInvalid)},
		{"input name", doc(`"params":` + params(`"P/x":{"type":"string"}`, ``) + `,"edits":` + oneEdit), one(a+"/params/properties/P~1x", RuleInvalid)},
		{"input not an object", input(`true`), one(p, RuleInvalid)},
		{"no type", input(`{}`), one(p+"/type", RuleRequired)},
		{"two types", input(`{"type":["string","null"]}`), one(p+"/type", RuleInvalid)},
		{"type null", input(`{"type":"null"}`), one(p+"/type", RuleInvalid)},
		{"unsupported keyword", input(`{"type":"string","pattern":"a"}`), one(p+"/pattern", RuleUnsupportedKeyword)},
		{"unsupported keyword nested", input(`{"type":"array","items":{"type":"string","$ref":"#"}}`), one(p+"/items/$ref", RuleUnsupportedKeyword)},
		{"title not a string", input(`{"type":"string","title":1}`), one(p+"/title", RuleInvalid)},
		{"enum empty", input(`{"type":"string","enum":[]}`), one(p+"/enum", RuleInvalid)},
		{"enum of 26", input(`{"type":"integer","enum":[` + repeat(26, number) + `]}`), one(p+"/enum", RuleInvalid)},
		{"format", input(`{"type":"string","format":"email"}`), one(p+"/format", RuleInvalid)},
		{"minLength negative", input(`{"type":"string","minLength":-1}`), one(p+"/minLength", RuleInvalid)},
		{"maxLength fraction", input(`{"type":"string","maxLength":1.5}`), one(p+"/maxLength", RuleInvalid)},
		{"maxItems too large", input(`{"type":"array","maxItems":99999999999}`), one(p+"/maxItems", RuleInvalid)},
		{"minimum a string", input(`{"type":"number","minimum":"1"}`), one(p+"/minimum", RuleInvalid)},
		{"nested object left open", input(`{"type":"object","properties":{}}`), one(p+"/additionalProperties", RuleRequired)},
		{"nested object opened", input(`{"type":"object","additionalProperties":{"type":"string"}}`), one(p+"/additionalProperties", RuleInvalid)},
		{"nested required unknown", input(`{"type":"object","additionalProperties":false,"properties":{},"required":["x"]}`), one(p+"/required/0", RuleInvalid)},
		{"default", input(`{"type":"string","default":"x"}`), one(p+"/default", RuleInputDefault)},
		{"default of params", doc(`"params":{"type":"object","additionalProperties":false,"properties":{},"default":{}},"edits":` + oneEdit), one(a+"/params/default", RuleInputDefault)},
		{"default in items", input(`{"type":"array","items":{"type":"string","default":"x"}}`), one(p+"/items/default", RuleInputDefault)},
		{"default in a nested object", input(`{"type":"object","additionalProperties":false,"properties":{"q":{"type":"string","default":null}}}`), one(p+"/properties/q/default", RuleInputDefault)},
		{"reference to another kind", input(`{"type":"string","format":"uuid","x-nava-ref":"asset"}`), one(p+"/x-nava-ref", RuleNotAvailable)},
		{"reference not a string", input(`{"type":"string","format":"uuid","x-nava-ref":true}`), one(p+"/x-nava-ref", RuleInvalid)},
		{"reference without format", input(`{"type":"string","x-nava-ref":"group"}`), one(p+"/x-nava-ref", RuleInvalid)},
		{"reference in items", input(`{"type":"array","items":{"type":"string","format":"uuid","x-nava-ref":"group"}}`), one(p+"/items/x-nava-ref", RuleInvalid)},

		// Edits.
		{"edits not a list", edits(`{}`), one(a+"/edits", RuleInvalid)},
		{"edit not an object", edits(`[1]`), one(a+"/edits/0", RuleInvalid)},
		{"edit with nothing", edits(`[{}]`), one(a+"/edits/0/set", RuleRequired)},
		{"edit member", edits(`[{"set":{"field":"title","value":1},"if":1}]`), one(a+"/edits/0/if", RuleUnknownMember)},
		{"link", edits(`[{"link":{}}]`), one(a+"/edits/0/link", RuleNotAvailable)},
		{"unlink", edits(`[{"unlink":{}}]`), one(a+"/edits/0/unlink", RuleNotAvailable)},
		{"set not an object", edits(`[{"set":1}]`), one(a+"/edits/0/set", RuleInvalid)},
		{"set with nothing", edits(`[{"set":{}}]`), []Problem{{a + "/edits/0/set/field", RuleRequired}, {value, RuleRequired}}},
		{"set with both", edits(`[{"set":{"field":"title","param":"p","value":1}}]`), one(value, RuleInvalid)},
		{"set member", edits(`[{"set":{"field":"title","param":"p","op":1}}]`), one(a+"/edits/0/set/op", RuleUnknownMember)},
		{"set field not a string", edits(`[{"set":{"field":1,"value":1}}]`), one(a+"/edits/0/set/field", RuleInvalid)},
		{"set field empty", edits(`[{"set":{"field":"","value":1}}]`), one(a+"/edits/0/set/field", RuleInvalid)},
		{"set param not a string", edits(`[{"set":{"field":"title","param":null}}]`), one(a+"/edits/0/set/param", RuleInvalid)},
		{"unknown input in an edit", edits(`[{"set":{"field":"title","param":"ghost"}}]`), one(a+"/edits/0/set/param", RuleUnknownInput)},
		{"one field twice", edits(`[{"set":{"field":"title","value":"x"}},{"set":{"field":"title","param":"p"}}]`), one(a+"/edits/1/set/field", RuleDuplicateField)},

		// Side effects.
		{"effects not a list", effects(`{}`), one(a+"/side_effects", RuleInvalid)},
		{"effect not an object", effects(`["x"]`), one(a+"/side_effects/0", RuleInvalid)},
		{"effect with nothing", effects(`[{}]`), one(a+"/side_effects/0/start_workflow", RuleRequired)},
		{"another effect", effects(`[{"webhook":{}}]`), one(a+"/side_effects/0/webhook", RuleNotAvailable)},
		{"workflow missing", effects(`[{"start_workflow":{}}]`), one(a+"/side_effects/0/start_workflow/workflow", RuleRequired)},
		{"workflow member", effects(`[{"start_workflow":{"workflow":"w","input":1}}]`), one(a+"/side_effects/0/start_workflow/input", RuleUnknownMember)},
		{"start_workflow not an object", effects(`[{"start_workflow":"w"}]`), one(a+"/side_effects/0/start_workflow", RuleInvalid)},
		{"workflow twice", effects(`[{"start_workflow":{"workflow":"w"}},{"start_workflow":{"workflow":"w"}}]`), one(a+"/side_effects/1/start_workflow/workflow", RuleDuplicateWorkflow)},

		// Criteria.
		{"criteria null", criteria(`null`), one(a+"/criteria", RuleInvalid)},
		{"two conditions in a node", criteria(`{"any":[],"all":[]}`), one(a+"/criteria", RuleInvalid)},
		{"unknown condition", criteria(`{"not":{"weekday":1}}`), one(a+"/criteria/not/weekday", RuleUnknownCondition)},
		{"linked", criteria(`{"all":[{"linked":{}}]}`), one(a+"/criteria/all/0/linked", RuleNotAvailable)},
		{"17 children", criteria(`{"all":[` + repeat(17, leaf) + `]}`), one(a+"/criteria/all", RuleInvalid)},
		{"65 leaves", criteria(`{"all":[` + repeat(5, func(int) string { return `{"any":[` + repeat(13, leaf) + `]}` }) + `]}`), one(a+"/criteria", RuleInvalid)},
		{"9 levels", criteria(strings.Repeat(`{"not":`, 8) + leaf(0) + strings.Repeat(`}`, 8)), one(a+"/criteria"+strings.Repeat("/not", 8), RuleInvalid)},
		{"field with nothing", criteria(`{"field":{}}`), []Problem{{a + "/criteria/field/op", RuleRequired}, {a + "/criteria/field/path", RuleRequired}, {a + "/criteria/field/value", RuleRequired}}},
		{"field member", criteria(`{"field":{"path":"/a","op":"eq","value":1,"x":1}}`), one(a+"/criteria/field/x", RuleUnknownMember)},
		{"field not an object", criteria(`{"field":1}`), one(a+"/criteria/field", RuleInvalid)},
		{"param with nothing", criteria(`{"param":{}}`), []Problem{{a + "/criteria/param/name", RuleRequired}, {a + "/criteria/param/op", RuleRequired}, {a + "/criteria/param/value", RuleRequired}}},
		{"param op", criteria(`{"param":{"name":"p","op":"gt","value":1}}`), one(a+"/criteria/param/op", RuleInvalid)},
		{"param in nothing", criteria(`{"param":{"name":"p","op":"in","value":[]}}`), one(a+"/criteria/param/value", RuleInvalid)},
		{"param in 101", criteria(`{"param":{"name":"p","op":"in","value":[` + repeat(101, number) + `]}}`), one(a+"/criteria/param/value", RuleInvalid)},
		{"unknown input in a leaf", criteria(`{"param":{"name":"ghost","op":"eq","value":1}}`), one(a+"/criteria/param/name", RuleUnknownInput)},
		{"member_of nobody", criteria(`{"member_of":{"groups":[],"users":[]}}`), one(a+"/criteria/member_of", RuleInvalid)},
		{"member_of 101", criteria(`{"member_of":{"groups":[` + repeat(50, id) + `],"users":[` + repeat(51, id) + `]}}`), one(a+"/criteria/member_of", RuleInvalid)},
		{"member_of 101 groups", criteria(`{"member_of":{"groups":[` + repeat(101, id) + `]}}`), one(a+"/criteria/member_of", RuleInvalid)},
		{"member_of a name", criteria(`{"member_of":{"groups":["network"]}}`), one(a+"/criteria/member_of/groups/0", RuleInvalid)},
		{"member_of null", criteria(`{"member_of":{"users":null}}`), one(a+"/criteria/member_of/users", RuleInvalid)},
		{"member_of member", criteria(`{"member_of":{"users":["` + userID + `"],"roles":[]}}`), one(a+"/criteria/member_of/roles", RuleUnknownMember)},
		{"member_of not an object", criteria(`{"member_of":[]}`), one(a+"/criteria/member_of", RuleInvalid)},
		{"criteria leaf that names nothing", criteria(`{"param":{"name":"","op":"eq","value":1}}`), one(a+"/criteria/param/name", RuleInvalid)},
		{"inputs that can't be read name nothing unknown", doc(`"params":1,"edits":[{"set":{"field":"title","param":"p"}}],"criteria":` + inPair), one(a+"/params", RuleInvalid)},
		{"a wrong input is reported once", doc(`"params":` + params(`"person":{"type":"string","x-nava-ref":"principal"},"team":{"type":"string","format":"uuid","x-nava-ref":"group"}`, `"team"`) + `,"edits":` + oneEdit + `,"criteria":` + inPair), one(a+"/params/properties/person/x-nava-ref", RuleInvalid)},
		{"in_group_param not an object", criteria(`{"in_group_param":1}`), one(a+"/criteria/in_group_param", RuleInvalid)},
		{"in_group_param with nothing", criteria(`{"in_group_param":{}}`), []Problem{{a + "/criteria/in_group_param/group", RuleRequired}, {a + "/criteria/in_group_param/principal", RuleRequired}}},
		{"in_group_param unknown", criteria(`{"in_group_param":{"principal":"ghost","group":"team"}}`), one(a+"/criteria/in_group_param/principal", RuleUnknownInput)},
		// A3-T6, the publish part.
		{"in_group_param optional", criteria(`{"in_group_param":{"principal":"person","group":"opt"}}`), one(a+"/criteria/in_group_param/group", RuleRequiredReferenceInput)},
		{"in_group_param the wrong way round", criteria(`{"in_group_param":{"principal":"team","group":"person"}}`),
			[]Problem{{a + "/criteria/in_group_param/group", RuleRequiredReferenceInput}, {a + "/criteria/in_group_param/principal", RuleRequiredReferenceInput}}},
		// CI-8, the publish part: an input compared with a stored field.
		{"field with param", criteria(`{"field":{"path":"/amount","op":"eq","param":"p"}}`), one(a+"/criteria/field", RuleInputFieldComparison)},
		{"param with field", criteria(`{"not":{"param":{"name":"p","op":"eq","field":"amount"}}}`), one(a+"/criteria/not/param", RuleInputFieldComparison)},
		{"param with path", criteria(`{"param":{"name":"p","op":"eq","path":"/amount"}}`), one(a+"/criteria/param", RuleInputFieldComparison)},
		// A3-T5: conditions that read the record without naming a field.
		{"cmp", criteria(`{"not":{"cmp":{"column":"assignment_group_id","op":"eq","value":"x"}}}`), one(a+"/criteria/not/cmp", RuleConditionNotAllowed)},
		{"ref", criteria(`{"ref":"mine"}`), one(a+"/criteria/ref", RuleConditionNotAllowed)},
		{"under", criteria(`{"under":{}}`), one(a+"/criteria/under", RuleConditionNotAllowed)},
		{"shared", criteria(`{"any":[{"shared":{}}]}`), one(a+"/criteria/any/0/shared", RuleConditionNotAllowed)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, got := Parse([]byte(tc.doc))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("problems = %+v\nwant       %+v", got, tc.want)
			}
			if d != nil {
				t.Error("a refused document was returned")
			}
		})
	}
}

// A3-T12: each limit is accepted, one over is refused.
func TestParseLimits(t *testing.T) {
	act := `{"params":` + noParams + `,"edits":` + oneEdit + `}`
	for _, tc := range []struct {
		name    string
		limit   int
		doc     func(n int) string
		pointer string
	}{
		{"bytes", 262144, func(n int) string { s := edits(oneEdit); return s + strings.Repeat(" ", n-len(s)) }, ""},
		{"actions", 50, func(n int) string {
			return `{"format":"nava.actions/v1","actions":{` + repeat(n, func(i int) string { return fmt.Sprintf(`"a%d":%s`, i, act) }) + `}}`
		}, "/actions"},
		{"inputs", 20, func(n int) string {
			return doc(`"params":` + params(repeat(n, func(i int) string { return fmt.Sprintf(`"p%d":{"type":"string"}`, i) }), ``) + `,"edits":` + oneEdit)
		}, "/actions/a/params/properties"},
		{"edits", 20, func(n int) string {
			return edits(`[` + repeat(n, func(i int) string { return fmt.Sprintf(`{"set":{"field":"f%d","value":1}}`, i) }) + `]`)
		}, "/actions/a/edits"},
		{"side effects", 5, func(n int) string {
			return effects(`[` + repeat(n, func(i int) string { return fmt.Sprintf(`{"start_workflow":{"workflow":"w%d"}}`, i) }) + `]`)
		}, "/actions/a/side_effects"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mustParse(t, tc.doc(tc.limit))
			_, got := Parse([]byte(tc.doc(tc.limit + 1)))
			if want := []Problem{{tc.pointer, RuleLimitExceeded}}; !slices.Equal(got, want) {
				t.Fatalf("one over: %+v, want %+v", got, want)
			}
		})
	}
}

// ordinaryActions is a document at every limit of counts, each input with a
// title, a description and two lengths, each action with ten conditions.
func ordinaryActions() string {
	return `{"format":"nava.actions/v1","actions":{` + repeat(MaxActions, func(i int) string {
		inputs := repeat(MaxInputs, func(j int) string {
			return fmt.Sprintf(`"input_name_%02d":{"type":"string","title":"The title","description":"What to put here, in a line or so","minLength":1,"maxLength":200}`, j)
		})
		return fmt.Sprintf(`"assign_to_person_%02d":{"title":"Assign","description":"Assigns it","params":%s,"criteria":%s,"edits":[%s],"side_effects":[%s]}`, i,
			params(inputs, `"input_name_00","input_name_01","input_name_02","input_name_03","input_name_04"`),
			`{"all":[`+repeat(10, func(int) string { return `{"field":{"path":"/state","op":"eq","value":"new"}}` })+`]}`,
			repeat(MaxEdits, func(j int) string {
				return fmt.Sprintf(`{"set":{"field":"some_field_%02d","param":"input_name_%02d"}}`, j, j)
			}),
			repeat(MaxSideEffects, func(j int) string {
				return fmt.Sprintf(`{"start_workflow":{"workflow":"some_workflow_%d"}}`, j)
			}))
	}) + `}}`
}

// nested is a document whose input holds this many small schemas under
// levels names of 128 characters.
func nested(name string, levels, schemas int) string {
	object := func(props string) string {
		return `{"type":"object","additionalProperties":false,"properties":{` + props + `}}`
	}
	s := object(repeat(schemas, func(i int) string { return fmt.Sprintf(`"%x":{"type":"array"}`, i) }))
	for range levels {
		s = object(`"` + strings.Repeat(name, MaxName) + `":` + s)
	}
	return input(s)
}

// A compiled schema keeps its whole path, and compiling one searches those
// before it, so the paths in the params of an action are limited together,
// before they are compiled. Without the limit the first document took 105
// seconds and 188 MB (TICK-1646).
func TestParseLimitsPointersOfParams(t *testing.T) {
	refused := func(what, s string) {
		t.Helper()
		start := time.Now()
		_, got := Parse([]byte(s))
		if want := []Problem{{"/actions/a/params", RuleLimitExceeded}}; !slices.Equal(got, want) {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s: refused after %s", what, took)
		}
	}
	costly := nested("~", 28, 10800)
	if len(costly) > MaxBytes || len(costly) < MaxBytes*9/10 {
		t.Fatalf("%d bytes, want just under %d", len(costly), MaxBytes)
	}
	refused("long paths", costly)

	mustParse(t, ordinaryActions())

	// exactly is an action whose params have pointers of this total. A
	// character more in a name adds two, one for its schema and one for its
	// type, and a title makes an odd rest even.
	exactly := func(total int) string {
		build := func(title string, extra int) (whole string, sum int) {
			p := params(`"p":{`+title+`"type":"object","additionalProperties":false,"properties":{`+repeat(1000, func(i int) string {
				return fmt.Sprintf(`"%0*d":{"type":"array"}`, 4+(extra+999-i)/1000, i)
			})+`}}`, ``)
			return doc(`"params":` + p + `,"edits":` + oneEdit), pointersOf(t, p)
		}
		title := ""
		_, sum := build(title, 0)
		if (total-sum)%2 != 0 {
			title = `"title":"t",`
			_, sum = build(title, 0)
		}
		whole, sum := build(title, (total-sum)/2)
		if sum != total {
			t.Fatalf("pointers of %d, want %d", sum, total)
		}
		return whole
	}
	mustParse(t, exactly(MaxParamsPointers))
	refused("one over", exactly(MaxParamsPointers+1))

	// Each action has the limit to itself, and an edit's value has none.
	half := `"params":` + params(`"p":{"type":"object","additionalProperties":false,"properties":{`+
		repeat(900, func(i int) string { return fmt.Sprintf(`"%d":{"type":"array"}`, i) })+`}}`, ``)
	mustParse(t, `{"format":"nava.actions/v1","actions":{`+repeat(3, func(i int) string {
		return fmt.Sprintf(`"a%d":{%s,"edits":%s}`, i, half, oneEdit)
	})+`}}`)
	mustParse(t, edits(`[{"set":{"field":"o","value":`+strings.Repeat(`{"`+strings.Repeat("k", MaxName)+`":`, 20)+
		`[`+repeat(1000, number)+`]`+strings.Repeat("}", 20)+`}}]`))
}

// pointersOf adds up the pointers of all values in s, as they are written.
func pointersOf(t *testing.T, s string) int {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	var sum func(pointer string, v any) int
	sum = func(pointer string, v any) int {
		total := len(pointer)
		switch v := v.(type) {
		case map[string]any:
			for name, m := range v {
				total += sum(pointer+"/"+strings.NewReplacer("~", "~0", "/", "~1").Replace(name), m)
			}
		case []any:
			for i, m := range v {
				total += sum(fmt.Sprintf("%s/%d", pointer, i), m)
			}
		}
		return total
	}
	return sum("", v)
}

func TestProblemListIsStable(t *testing.T) {
	// 50 actions with three problems each.
	s := `{"format":"nava.actions/v1","actions":{` + repeat(50, func(i int) string {
		return fmt.Sprintf(`"a%02d":{"title":"","params":1,"edits":1}`, i)
	}) + `}}`
	_, first := Parse([]byte(s))
	if len(first) != 100 || first[0] != (Problem{"/actions/a00/edits", RuleInvalid}) || first[99] != (Problem{"/actions/a33/edits", RuleInvalid}) {
		t.Fatalf("%d problems, %+v", len(first), first)
	}
	if !slices.IsSortedFunc(first, func(a, b Problem) int { return strings.Compare(a.Pointer, b.Pointer) }) {
		t.Error("not sorted by pointer")
	}
	for range 5 {
		if _, again := Parse([]byte(s)); !slices.Equal(first, again) {
			t.Fatal("a repeat gave another list")
		}
	}
}

// Thousands of problems below one long path must not cost a long pointer
// built from nothing each: this took 27 seconds.
func TestManyDeepProblemsAreCheap(t *testing.T) {
	deep := strings.Repeat(`{"`+strings.Repeat("k", MaxName)+`":`, 50) + `[` + repeat(25000, func(int) string { return `"\u0000"` }) + `]` + strings.Repeat(`}`, 50)
	var bad []Problem
	if n := testing.AllocsPerRun(1, func() { _, bad = Parse([]byte(literal("o", deep))) }); n > 500_000 {
		t.Errorf("%.0f allocations for 25,000 problems", n)
	}
	if len(bad) != 100 {
		t.Errorf("%d problems, want 100", len(bad))
	}
}

// Reading stops after MaxProblems problems, so the list holds the first ones
// of the document, sorted, whatever comes after them.
func TestReadingStopsAfterTheLastProblem(t *testing.T) {
	list := func(n int) string { return "[" + repeat(n, func(int) string { return "1e999" }) + "]" }
	var want []Problem
	for i := range MaxProblems {
		want = append(want, Problem{fmt.Sprintf("/actions/a/edits/0/set/value/z/%d", i), RuleInvalid})
	}
	slices.SortFunc(want, func(a, b Problem) int { return strings.Compare(a.Pointer, b.Pointer) })
	_, got := Parse([]byte(literal("o", `{"z":`+list(MaxProblems+50)+`,"a":`+list(5)+`}`)))
	if !slices.Equal(got, want) {
		t.Errorf("problems = %+v, want the first %d of the document", got, MaxProblems)
	}
}

// A problem names a position, never a value.
func TestProblemsCarryNoValues(t *testing.T) {
	_, got := Parse([]byte(criteria(`{"any":[{"param":{"name":"p","op":"hush1","value":1}},{"field":{"path":"hush2","op":"eq","value":1}},{"member_of":{"users":["hush3"]}}]}`)))
	if len(got) != 3 {
		t.Fatalf("problems = %+v, want 3", got)
	}
	for _, p := range got {
		if strings.Contains(p.Pointer+p.Rule, "hush") {
			t.Errorf("%+v carries a value", p)
		}
	}
}

// The example in docs/architecture/entity-actions.md is one Parse accepts.
func TestDocumentedExampleParses(t *testing.T) {
	b, err := os.ReadFile("../../docs/architecture/entity-actions.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(strings.ReplaceAll(string(b), "\r\n", "\n"), "```json\n")
	example, _, closed := strings.Cut(rest, "```")
	if !ok || !closed {
		t.Fatal("no json example")
	}
	if len(mustParse(t, example).Actions) == 0 {
		t.Error("the example has no action")
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(adrExample))
	f.Add([]byte(criteria(`{"any":[{"not":{"param":{"name":"p","op":"ne","value":{"a":[1e5]}}}},{"member_of":{"users":["` + userID + `"]}}]}`)))
	f.Add([]byte(input(`{"type":"object","additionalProperties":false,"properties":{"q":{"type":"array","items":{"type":"integer","minimum":1}}}}`)))
	f.Add([]byte(`{"a\u0000":"\ud800","a":[[[1e999]]]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		d, bad := Parse(b)
		if (d == nil) != (len(bad) > 0) || len(bad) > MaxProblems {
			t.Fatalf("document %v with %d problems", d != nil, len(bad))
		}
		if d == nil {
			return
		}
		// An accepted document can be run without a panic.
		for _, a := range d.Actions {
			in, _ := a.ValidateInputs(map[string]any{"p": "x", "team": teamID, "person": userID})
			a.Evaluate(in, Facts{})
			a.Patch(in)
			a.InputFields()
		}
	})
}
