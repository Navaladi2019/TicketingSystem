package workflowdefs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
)

func TestPublishRefusesBeforeTouchingTheDatabase(t *testing.T) {
	// A nil tx would panic if either check let the call through.
	if _, err := (Store{}).Publish(context.Background(), nil, uuid.New(), PublishInput{Key: "triage", Body: []byte(`{}`)}); !errors.Is(err, ErrNoPublisher) {
		t.Errorf("no publisher: err = %v, want ErrNoPublisher", err)
	}
	_, err := (Store{}).Publish(context.Background(), nil, uuid.New(), PublishInput{Key: "Bad Key", PublishedBy: uuid.New(), Body: []byte(`{}`)})
	var inv *InvalidError
	if !errors.As(err, &inv) || len(inv.Fields) != 1 || inv.Fields[0].Pointer != "/key" || inv.Fields[0].Rule != RuleKey {
		t.Errorf("bad key: err = %v, want InvalidError at /key", err)
	}
	if _, err := (Store{}).GetCurrent(context.Background(), nil, uuid.New(), "Bad Key"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetCurrent with a malformed key: err = %v, want ErrNotFound", err)
	}
}

func TestPublishBodyThatDoesNotParseIsInvalidAndNamesNoValue(t *testing.T) {
	_, bad, err := (Store{}).checkBody([]byte(`{"format":`), true)
	if err != nil || !slices.Equal(bad, []FieldError{{"", RuleInvalid}}) {
		t.Fatalf("problems %v, %v; want one at the document", bad, err)
	}
}

const sample = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"incident"},"start":"wait",
"steps":[{"key":"wait","type":"timer","duration":"PT1H","next":"mark"},
{"key":"mark","type":"update_record","set":{"b_field":1,"a_field":2,"ok":3},"next":"done"},
{"key":"done","type":"end"}]}`

func TestCheckSetsNamesStepAndFieldInOrder(t *testing.T) {
	check := func(body string) []FieldError {
		t.Helper()
		d, err := def.Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		got, err := checkSets(d, namesOf([]byte(body)), compiled(t))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := check(strings.Replace(sample, `"ok"`, `"n"`, 1))
	want := []FieldError{
		{Pointer: "/steps/mark/set/a_field", Rule: RuleUnknownField},
		{Pointer: "/steps/mark/set/b_field", Rule: RuleUnknownField},
	}
	if !slices.Equal(got, want) {
		t.Errorf("checkSets = %v, want %v", got, want)
	}
	if got := check(strings.NewReplacer(`"ok"`, `"n"`, `"b_field"`, `"title"`, `"a_field"`, `"state"`).Replace(sample)); len(got) != 0 {
		t.Errorf("every field present: %v", got)
	}
}

// TICK-1903: "" is no value for a field whose schema refuses it. Another
// value is not checked, null and a blank included.
func TestCheckSetsRefusesABlankValue(t *testing.T) {
	body := `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"a","steps":[
{"key":"a","type":"update_record","set":{"title":"","state": "" ,"plain":"","n":"","ghost":""},"next":"b"},
{"key":"b","type":"update_record","set":{"state":null,"plain":" ","n":"x","seen":[""]},"next":"z"},
{"key":"z","type":"end"}]}`
	d, err := def.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := []FieldError{
		{"/steps/a/set/ghost", RuleUnknownField}, {"/steps/a/set/n", def.RuleRequired},
		{"/steps/a/set/plain", def.RuleRequired}, {"/steps/a/set/state", def.RuleRequired},
	}
	if got, err := checkSets(d, namesOf([]byte(body)), compiled(t)); err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}

// TICK-1903: a field marked as a secret, by either keyword, is refused wherever
// a step or the start uses it, whatever the value. No problem holds the value.
func TestCheckSecretFields(t *testing.T) {
	body := `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket",
"when":{"any":[{"field":{"path":"/title","op":"eq","value":"x"}},{"not":{"field":{"path":"/code/deep","op":"eq","value":"hunter2"}}}]}},"start":"a","steps":[
{"key":"a","type":"condition","field":"/pin","op":"in","value":["hunter2"],"then":"b","else":"b"},
{"key":"b","type":"branch","cases":[{"field":"/title","op":"eq","value":"pin","next":"c"},{"field":"/code/deep","op":"ne","value":null,"next":"c"}],"default":"c"},
{"key":"c","type":"update_record","set":{"title":"pin","pin":"","code":"hunter2"},"next":"d"},
{"key":"d","type":"condition","field":"/title","op":"eq","value":"/pin","then":"z","else":"z"},
{"key":"z","type":"end"}]}`
	d, err := def.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := []FieldError{
		{"/steps/a/field", RuleSecretField}, {"/steps/b/cases/1/field", RuleSecretField},
		{"/steps/c/set/code", RuleSecretField}, {"/steps/c/set/pin", RuleSecretField},
		{"/trigger/when/any/1/not/field/path", RuleSecretField},
	}
	names := namesOf([]byte(body))
	if got := checkSecretFields(d, names, compiled(t).SecretProperties()); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := checkSecretFields(d, names, nil); len(got) != 0 {
		t.Errorf("a record type without a secret field: %v", got)
	}
	if got := checkSecretFields(d, names, []string{"a/b~c"}); len(got) != 0 {
		t.Errorf("a secret field that is not used: %v", got)
	}
}

// TICK-1966 (ADR-019-E2 E2-4): publish refuses null as a compared value and as
// an element of an in list, in the start's when, a condition step and a branch
// case. null deeper in a value is a value like any other.
func TestCheckNullComparison(t *testing.T) {
	for _, tc := range []struct {
		op, value string
		at        []string // of the problems, below the value
	}{
		{"eq", `null`, []string{""}},
		{"ne", `null`, []string{""}},
		{"in", `[null]`, []string{"/0"}},
		{"in", `[ null , "x", null ]`, []string{"/0", "/2"}},
		{"eq", `"null"`, nil},
		{"ne", `""`, nil},
		{"eq", `[null]`, nil},
		{"ne", `{"a":null}`, nil},
		{"in", `[[null],{"a":null},"null"]`, nil},
	} {
		test := `"op":"` + tc.op + `","value": ` + tc.value + ` `
		leaf := `{"field":{"path":"/title",` + test + `}}`
		const end = `{"key":"z","type":"end"}`
		for _, place := range []struct{ name, when, steps, at string }{
			{"when", leaf, end, "/trigger/when/field/value"},
			{"when, under not", `{"not":` + leaf + `}`, end, "/trigger/when/not/field/value"},
			{"when, deep", `{"any":[{"all":[{"not":` + leaf + `}]}]}`, end, "/trigger/when/any/0/all/0/not/field/value"},
			{"condition", "", `{"key":"a","type":"condition","field":"/title",` + test + `,"then":"z","else":"z"},` + end, "/steps/a/value"},
			{"second case of a branch", "", `{"key":"a","type":"branch","cases":[{"field":"/title","op":"eq","value":"y","next":"z"},{"field":"/title",` + test + `,"next":"z"}],"default":"z"},` + end, "/steps/a/cases/1/value"},
		} {
			t.Run(place.name+" "+tc.op+" "+tc.value, func(t *testing.T) {
				when, start := "", "a"
				if place.when != "" {
					when, start = `,"when":`+place.when, "z"
				}
				body := `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"` + when + `},"start":"` + start + `","steps":[` + place.steps + `]}`
				var want []FieldError
				for _, at := range tc.at {
					want = append(want, FieldError{place.at + at, RuleNullComparison})
				}
				if _, got, err := (Store{}).checkBody([]byte(body), false); err != nil || !slices.Equal(got, want) {
					t.Errorf("problems %v, %v; want %v", got, err, want)
				}
				if _, err := def.Parse([]byte(body)); err != nil {
					t.Errorf("a stored version no longer parses: %v", err)
				}
			})
		}
	}
}

// The null check runs beside the others, on what has the right shape, and
// names the second step with a key by its position.
func TestCheckNullComparisonBesideOtherProblems(t *testing.T) {
	body := `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket","when":{"field":{"path":"/n","op":"ne","value":null}}},"start":"a","steps":[
{"key":"a","type":"condition","field":"/n","op":"eq","value":null,"then":"w","else":"w"},
{"key":"w","type":"timer","next":"d"},
{"key":"a","type":"condition","field":"/n","op":"in","value":[1,null],"then":"d","else":"d"},
{"key":"p","type":"condition","policy":{"entity_type":"ticket","name":"p"},"who":"requester","op":"read","then":"d","else":"d"},
{"key":"d","type":"end"}]}`
	want := []FieldError{
		{"/steps/w/duration", def.RuleRequired}, {"/steps/2/key", def.RuleDuplicateKey},
		{"/trigger/when/field/value", RuleNullComparison}, {"/steps/a/value", RuleNullComparison}, {"/steps/2/value/1", RuleNullComparison},
	}
	if _, got, err := (Store{}).checkBody([]byte(body), false); err != nil || !slices.Equal(got, want) {
		t.Errorf("problems %v, %v; want %v", got, err, want)
	}
}

func TestTopLevel(t *testing.T) {
	for pointer, want := range map[string]string{"": "", "/pin": "pin", "/pin/0/x": "pin", "/a~1b~0c": "a/b~c", "/a~01": "a~1"} {
		if got := topLevel(pointer); got != want {
			t.Errorf("topLevel(%q) = %q, want %q", pointer, got, want)
		}
	}
}

// countingType counts how often a field is checked for the empty text.
type countingType struct {
	recordType
	asked map[string]int
}

func (c countingType) AcceptsEmptyText(name string) (bool, error) {
	c.asked[name]++
	return c.recordType.AcceptsEmptyText(name)
}

// The check of a field may be slow, and a workflow may set it in many steps.
func TestCheckSetsChecksEachFieldOnce(t *testing.T) {
	body := `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"a","steps":[
{"key":"a","type":"update_record","set":{"title":"","n":""},"next":"b"},
{"key":"b","type":"update_record","set":{"title":"","n":""},"next":"z"},
{"key":"z","type":"end"}]}`
	d, err := def.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	counting := countingType{compiled(t), map[string]int{}}
	got, err := checkSets(d, namesOf([]byte(body)), counting)
	want := []FieldError{{"/steps/a/set/n", def.RuleRequired}, {"/steps/b/set/n", def.RuleRequired}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
	if want := map[string]int{"title": 1, "n": 1}; !maps.Equal(counting.asked, want) {
		t.Errorf("checked %v times, want %v", counting.asked, want)
	}
}

func TestNameStepsUsesTheKeyWhenThereIsOne(t *testing.T) {
	body := []byte(`{"steps":[{"key":"wait","x":1},{"key":"Bad Key!"},{"key":7},{},{"key":"wait"},7]}`)
	at := []string{"/steps/0/x", "/steps/1/key", "/steps/2", "/steps/3/key", "/steps/9", "/start", "", "/steps/0", "/steps/4/key", "/steps/5"}
	want := []string{"/steps/wait/x", "/steps/1/key", "/steps/2", "/steps/3/key", "/steps/9", "/start", "", "/steps/wait", "/steps/4/key", "/steps/5"}
	steps := []string{"wait", "", "", "", "", "", "", "wait", "wait", ""}
	in := make([]condition.Problem, len(at))
	for i, p := range at {
		in[i] = condition.Problem{Pointer: p, Rule: "loop"}
	}
	got := nameSteps(namesOf(body), in)
	for i, p := range problems(namesOf(body), got) {
		step := ""
		if p.Step != nil {
			step = *p.Step
		}
		if p.Pointer != want[i] || p.Code != "loop" || step != steps[i] {
			t.Errorf("problem %d = %q in step %q, want %q in %q", i, p.Pointer, step, want[i], steps[i])
		}
	}
}

func TestEscapeIsRFC6901(t *testing.T) {
	if got := escape("a/b~c"); got != "a~1b~0c" {
		t.Errorf("escape = %q", got)
	}
}

func TestCheckPolicyEntitiesRefusesOtherEntityType(t *testing.T) {
	body := `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"c","steps":[
{"key":"c","type":"condition","policy":{"entity_type":"asset","name":"p"},"who":"requester","op":"read","then":"d","else":"d"},
{"key":"d","type":"end"}]}`
	d, err := def.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := []FieldError{{Pointer: "/steps/c/policy/entity_type", Rule: RuleEntityTypeMismatch}}
	if got := checkPolicyEntities(d, namesOf([]byte(body))); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	d.Trigger.Entity = "asset"
	if got := checkPolicyEntities(d, namesOf([]byte(body))); len(got) != 0 {
		t.Errorf("same entity type: %v", got)
	}
}

// P19-07 (ADR-019 D10, D11): a malformed when or trigger is refused, as is
// include_already_due on a trigger that is not date.due.
func TestCheckBodyOfTheTrigger(t *testing.T) {
	body := func(trigger string) []byte {
		return []byte(`{"format":"nava.workflow/v1","trigger":` + trigger + `,"start":"done","steps":[{"key":"done","type":"end"}]}`)
	}
	for _, tc := range []struct {
		name, trigger string
		include       bool
		want          []FieldError
	}{
		{"malformed when", `{"on":"record.created","entity":"ticket","when":{"cmp":{}}}`, false,
			[]FieldError{{"/trigger/when/cmp", RuleInvalid}}},
		// TICK-1643 (ADR-019 A3-4, D-19-11): linked is a part not built yet,
		// so it says so; every other key when does not know stays invalid.
		{"linked", `{"on":"record.created","entity":"ticket","when":{"linked":{}}}`, false,
			[]FieldError{{"/trigger/when/linked", RuleNotAvailable}}},
		{"linked nested", `{"on":"record.updated","entity":"ticket","when":{"all":[{"field":{"path":"/a","op":"eq","value":1}},{"not":{"any":[{"linked":{"type":"x"}}]}}]}}`, false,
			[]FieldError{{"/trigger/when/all/1/not/any/0/linked", RuleNotAvailable}}},
		{"linked beside other problems", `{"on":"date.due","entity":"ticket","field":"end_date","offset":"P3651D","when":{"any":[{"linked":1},{"cmp":{}}]}}`, false,
			[]FieldError{{"/trigger/offset", RuleInvalid}, {"/trigger/when/any/0/linked", RuleNotAvailable}, {"/trigger/when/any/1/cmp", RuleInvalid}}},
		{"param", `{"on":"record.created","entity":"ticket","when":{"param":{"name":"a","op":"eq","value":1}}}`, false,
			[]FieldError{{"/trigger/when/param", RuleInvalid}}},
		{"member_of", `{"on":"record.created","entity":"ticket","when":{"member_of":{"groups":["7f0a1c9e-0000-4000-8000-000000000001"]}}}`, false,
			[]FieldError{{"/trigger/when/member_of", RuleInvalid}}},
		// A3-T6, the publish part.
		{"in_group_param", `{"on":"record.created","entity":"ticket","when":{"not":{"in_group_param":{"principal":"p","group":"g"}}}}`, false,
			[]FieldError{{"/trigger/when/not/in_group_param", RuleInvalid}}},
		{"malformed when on date.due", `{"on":"date.due","entity":"ticket","field":"end_date","offset":"P0D","when":{}}`, false,
			[]FieldError{{"/trigger/when", RuleInvalid}}},
		{"bad offset", `{"on":"date.due","entity":"ticket","field":"end_date","offset":"P3651D"}`, false,
			[]FieldError{{"/trigger/offset", RuleInvalid}}},
		{"include with record.created", `{"on":"record.created","entity":"ticket"}`, true,
			[]FieldError{{"/trigger/on", RuleInvalid}}},
		{"include with record.updated and when", `{"on":"record.updated","entity":"ticket","when":{"field":{"path":"/a","op":"eq","value":1}}}`, true,
			[]FieldError{{"/trigger/on", RuleInvalid}}},
		// A misspelled on reports only /trigger/on (the schema's else branch
		// no longer applies to it).
		{"misspelled on", `{"on":"date.du","entity":"ticket","field":"end_date","offset":"P1D"}`, false,
			[]FieldError{{"/trigger/on", RuleInvalid}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got, err := (Store{}).checkBody(body(tc.trigger), tc.include)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("problems = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func compiled(t *testing.T) *metadata.Compiled {
	t.Helper()
	schema := `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,
"required":["title","state"],"properties":{"title":{"type":"string"},"state":{"type":"string","enum":["open","closed"]},
"due":{"type":"string","format":"date","x-nava-filterable":true},
"seen":{"type":"string","format":"date-time","x-nava-filterable":true},
"plain":{"type":"string","format":"date"},"n":{"type":"integer"},
"pin":{"type":"string","x-nava-secret":true},"code":{"type":"string","writeOnly":true}}}`
	c, err := metadata.CompileNew(metadata.Definition{Key: "ticket", Schema: json.RawMessage(schema), NumberPrefix: "TKT",
		FixedColumns: map[string]string{"state": metadata.ColumnState},
		States:       metadata.StateModel{Initial: "open", States: []string{"open", "closed"}, Transitions: []metadata.Transition{{From: "open", To: "closed"}}}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCheckTrigger(t *testing.T) {
	c := compiled(t)
	parse := func(trigger string) *def.Definition {
		t.Helper()
		d, err := def.Parse([]byte(`{"format":"nava.workflow/v1","trigger":` + trigger + `,"start":"done","steps":[{"key":"done","type":"end"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, tc := range []struct {
		name, trigger string
		want          []FieldError
	}{
		{"known when", `{"on":"record.created","entity":"ticket","when":{"field":{"path":"/title","op":"eq","value":"x"}}}`, nil},
		{"wrong type value is accepted", `{"on":"record.created","entity":"ticket","when":{"field":{"path":"/n","op":"eq","value":"not a number"}}}`, nil},
		{"unknown leaf", `{"on":"record.updated","entity":"ticket","when":{"all":[{"field":{"path":"/title","op":"eq","value":"x"}},{"not":{"field":{"path":"/ghost/a","op":"ne","value":1}}}]}}`,
			[]FieldError{{"/trigger/when/all/1/not/field/path", RuleUnknownField}}},
		{"date field ok", `{"on":"date.due","entity":"ticket","field":"due","offset":"-P30D"}`, nil},
		{"date-time is not a date", `{"on":"date.due","entity":"ticket","field":"seen","offset":"P0D"}`, []FieldError{{"/trigger/field", RuleDateFieldRequired}}},
		{"not filterable", `{"on":"date.due","entity":"ticket","field":"plain","offset":"P0D"}`, []FieldError{{"/trigger/field", RuleDateFieldRequired}}},
		{"not a date", `{"on":"date.due","entity":"ticket","field":"n","offset":"P0D"}`, []FieldError{{"/trigger/field", RuleDateFieldRequired}}},
		{"missing field", `{"on":"date.due","entity":"ticket","field":"ghost","offset":"P0D"}`, []FieldError{{"/trigger/field", RuleDateFieldRequired}}},
		{"both", `{"on":"date.due","entity":"ticket","field":"ghost","offset":"P0D","when":{"field":{"path":"/x","op":"eq","value":1}}}`,
			[]FieldError{{"/trigger/when/field/path", RuleUnknownField}, {"/trigger/field", RuleDateFieldRequired}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := checkTrigger(parse(tc.trigger), c); !slices.Equal(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A 240 KB when of empty nodes is refused with at most 100 errors, the same
// every time (it returned 65,536).
func TestHugeWhenGivesOneHundredErrors(t *testing.T) {
	leaf := "{}"
	for range 3 { // 16 x 16 x 16 empty nodes
		leaf = `{"all":[` + strings.TrimSuffix(strings.Repeat(leaf+",", 16), ",") + `]}`
	}
	when := leaf
	body := []byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket","when":` + when + `},"start":"done","steps":[{"key":"done","type":"end"}]}`)
	var first []FieldError
	for range 2 {
		_, got, err := (Store{}).checkBody(body, false)
		if err != nil || len(got) != maxFieldErrors {
			t.Fatalf("%d problems, %v; want %d", len(got), err, maxFieldErrors)
		}
		if first == nil {
			first = got
		} else if !slices.Equal(first, got) {
			t.Fatal("a repeat gave another list")
		}
	}
}

func TestWithIncludeOp(t *testing.T) {
	got, err := withIncludeOp([]byte(`[{"op":"add","path":"/a","value":1}]`), true)
	if err != nil || string(got) != `[{"op":"add","path":"/a","value":1},{"op":"add","path":"/include_already_due","value":true}]` {
		t.Fatalf("got %s, %v", got, err)
	}
	got, err = withIncludeOp(nil, false)
	if err != nil || string(got) != `[{"op":"add","path":"/include_already_due","value":false}]` {
		t.Fatalf("empty diff: got %s, %v", got, err)
	}
}

// ADR-024 D12, D14: both values of PublishResultAndOnRejected. When it is off,
// there is one entry for each place, by step key.
func TestResultAndOnRejectedBehindTheConstant(t *testing.T) {
	body := []byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"close_it","steps":[
		{"key":"close_it","type":"update_record","set":{"status":"closed"},"next":"done","on_rejected":"flag"},
		{"key":"flag","type":"update_record","set":{"flagged":true},"next":"refused"},
		{"key":"done","type":"end"},
		{"key":"refused","type":"end","result":"refused"}]}`)
	d, err := def.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if got := checkAvailable(d, namesOf(body), registry.All(), true); len(got) != 0 {
		t.Errorf("on: %v", got)
	}
	want := []FieldError{{"/steps/close_it/on_rejected", RuleNotAvailable}, {"/steps/refused/result", RuleNotAvailable}}
	if got := checkAvailable(d, namesOf(body), registry.All(), false); !slices.Equal(got, want) {
		t.Errorf("off: %v, want %v", got, want)
	}
	if !PublishResultAndOnRejected {
		t.Error("PublishResultAndOnRejected is off")
	}
}

// A type marked not publishable is refused (ADR-024 D13).
func TestATypeThatIsNotPublishableIsRefused(t *testing.T) {
	s := Store{StepTypes: func() []steptype.Type {
		types := registry.All()
		for i := range types {
			types[i].Publishable = types[i].Name != def.TypeTimer
		}
		return types
	}}
	_, got, err := s.checkBody([]byte(sample), false)
	if want := []FieldError{{"/steps/wait/type", RuleNotAvailable}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("problems %v, %v; want %v", got, err, want)
	}
}

// Every check that can run runs: a step of the wrong shape, a policy of
// another type and an unavailable part of when are reported together. A second
// step with a key is named by its position.
func TestCheckBodyReportsEveryStage(t *testing.T) {
	body := `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket","when":{"linked":{}}},"start":"c","steps":[
{"key":"c","type":"condition","policy":{"entity_type":"asset","name":"p"},"who":"requester","op":"read","then":"d","else":"d"},
{"key":"w","type":"timer","next":"d"},{"key":"d","type":"end"},
{"key":"c","type":"condition","policy":{"entity_type":"asset","name":"p"},"who":"requester","op":"read","then":"d","else":"d"}]}`
	want := []FieldError{
		{"/steps/w/duration", def.RuleRequired}, {"/steps/3/key", def.RuleDuplicateKey}, {"/trigger/when/linked", RuleNotAvailable},
		{"/steps/c/policy/entity_type", RuleEntityTypeMismatch}, {"/steps/3/policy/entity_type", RuleEntityTypeMismatch},
	}
	if _, got, err := (Store{}).checkBody([]byte(body), false); err != nil || !slices.Equal(got, want) {
		t.Errorf("problems %v, %v; want %v", got, err, want)
	}
}

// Two steps have the key a and the first has the wrong shape: a problem of the
// second is not put on the first.
func TestAProblemNamesTheRightStepOfTwoWithOneKey(t *testing.T) {
	body := `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"a","steps":[
{"key":"a","type":"timer","next":"d"},
{"key":"a","type":"condition","policy":{"entity_type":"asset","name":"p"},"who":"requester","op":"read","then":"d","else":"d"},
{"key":"d","type":"end"}]}`
	want := []FieldError{{"/steps/a/duration", def.RuleRequired}, {"/steps/1/key", def.RuleDuplicateKey}, {"/steps/1/policy/entity_type", RuleEntityTypeMismatch}}
	if _, got, err := (Store{}).checkBody([]byte(body), false); err != nil || !slices.Equal(got, want) {
		t.Errorf("problems %v, %v; want %v", got, err, want)
	}
}

// A body of the largest size with nothing but malformed steps: the problems
// are cut before they are named, and each names its own step.
func TestThousandsOfMalformedStepsGiveOneHundredProblems(t *testing.T) {
	const n = 45000
	var b strings.Builder
	b.WriteString(`{"steps":[{"key":"s0"}`)
	in := []condition.Problem{{Pointer: "/steps/0/type", Rule: def.RuleRequired}}
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, `,{"key":"s%d"}`, i/2)
		in = append(in, condition.Problem{Pointer: fmt.Sprintf("/steps/%d/type", i), Rule: def.RuleRequired})
	}
	b.WriteString(`]}`)
	got := nameSteps(namesOf([]byte(b.String())), in)
	if len(got) != maxFieldErrors {
		t.Fatalf("%d problems named, want %d", len(got), maxFieldErrors)
	}
	for i, f := range got {
		// s0 is the key of steps 0 and 1, s1 of 2 and 3, and so on.
		want := fmt.Sprintf("/steps/%d/type", i)
		if i%2 == 0 {
			want = fmt.Sprintf("/steps/s%d/type", i/2)
		}
		if f.Pointer != want {
			t.Errorf("problem %d at %s, want %s", i, f.Pointer, want)
		}
	}
}

func TestKeptByLeavesOutLabelsOfWhatIsGone(t *testing.T) {
	d, err := def.Parse([]byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"a","steps":[
		{"key":"a","type":"timer","duration":"PT1S","next":"b"},{"key":"b","type":"end","result":"ok"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	name := "Renewal"
	got := Shown{Name: &name, Layout: json.RawMessage(`{ "x": 1 }`), Labels: map[string]string{"a": "A", "gone": "G"},
		ResultLabels: map[string]string{"ok": "Fine", "bad": "B", "": "none"}}.keptBy(d)
	if *got.Name != name || string(got.Layout) != `{ "x": 1 }` || !maps.Equal(got.Labels, map[string]string{"a": "A"}) || !maps.Equal(got.ResultLabels, map[string]string{"ok": "Fine"}) {
		t.Errorf("kept %+v", got)
	}
}

// aiBody is a workflow with an AI step of type typ and a condition on applied.
func aiBody(typ def.StepType) []byte {
	return fmt.Appendf(nil, `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"help","steps":[
{"key":"help","type":%q,"agent":{"key":"triage","version":1},"apply":{"actions":["triage"]},"next":"end","on_rejected":"end","on_timeout":"end","on_error":"acted"},
{"key":"acted","type":"condition","applied":"help","then":"end","else":"end"},{"key":"end","type":"end"}]}`, typ)
}

// ADR-012 D7, ADR-012-A3 CI-1: a worker of this release runs AI steps, but none
// can be published, nor can a condition on one.
func TestAIStepsAreNotPublishedYet(t *testing.T) {
	want := []FieldError{{"/steps/help/type", RuleNotAvailable}, {"/steps/acted/applied", RuleNotAvailable}}
	for _, typ := range []def.StepType{def.TypeAIClassify, def.TypeAIDecide, def.TypeAIDraft, def.TypeAgent} {
		body := aiBody(typ)
		if _, err := def.Parse(body); err != nil {
			t.Errorf("%s: a worker can't load it: %v", typ, err)
		}
		if _, got, err := (Store{}).checkBody(body, false); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: problems %v, %v; want %v", typ, got, err, want)
		}
	}
	// Once one AI type can be published, so can the condition.
	s := Store{StepTypes: func() []steptype.Type {
		types := registry.All()
		for i := range types {
			types[i].Publishable = types[i].Publishable || types[i].Name == def.TypeAgent
		}
		return types
	}}
	if _, got, err := s.checkBody(aiBody(def.TypeAgent), false); err != nil || len(got) != 0 {
		t.Errorf("with agent turned on: problems %v, %v", got, err)
	}
}
