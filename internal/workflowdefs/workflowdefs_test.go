package workflowdefs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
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
	_, err := (Store{}).Publish(context.Background(), nil, uuid.New(), PublishInput{Key: "triage", PublishedBy: uuid.New(), Body: []byte(`{"format":`)})
	var inv *InvalidError
	if !errors.As(err, &inv) || len(inv.Fields) == 0 || inv.Fields[0].Rule != RuleInvalid {
		t.Fatalf("err = %v, want InvalidError", err)
	}
}

const sample = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"incident"},"start":"wait",
"steps":[{"key":"wait","type":"timer","duration":"PT1H","next":"mark"},
{"key":"mark","type":"update_record","set":{"b_field":1,"a_field":2,"ok":3},"next":"done"},
{"key":"done","type":"end"}]}`

func TestCheckSetsNamesStepAndFieldInOrder(t *testing.T) {
	d, err := def.Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	got := checkSets(d, map[string]string{"ok": "string"})
	want := []FieldError{
		{Pointer: "/steps/mark/set/a_field", Rule: RuleUnknownField},
		{Pointer: "/steps/mark/set/b_field", Rule: RuleUnknownField},
	}
	if !slices.Equal(got, want) {
		t.Errorf("checkSets = %v, want %v", got, want)
	}
	if got := checkSets(d, map[string]string{"ok": "", "b_field": "", "a_field": ""}); len(got) != 0 {
		t.Errorf("every field present: %v", got)
	}
}

func TestParseFieldsNamesTheStepByKeyWhenItHasOne(t *testing.T) {
	body := []byte(`{"steps":[{"key":"wait","x":1},{"key":"Bad Key!"},{"key":7},{}]}`)
	got := parseFields(body, []string{"/steps/0/x", "/steps/1/key", "/steps/2", "/steps/3/key", "/steps/9", "/start", "", "/steps/0"})
	want := []string{"/steps/wait/x", "/steps/1/key", "/steps/2", "/steps/3/key", "/steps/9", "/start", "", "/steps/wait"}
	for i, f := range got {
		if f.Pointer != want[i] || f.Rule != RuleInvalid {
			t.Errorf("field %d = %+v, want pointer %q", i, f, want[i])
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
	if got := checkPolicyEntities(d); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	d.Trigger.Entity = "asset"
	if got := checkPolicyEntities(d); len(got) != 0 {
		t.Errorf("same entity type: %v", got)
	}
}

// P19-07 (ADR-019 D10, D11): a malformed when or trigger is refused before any
// database access (a nil tx would panic), as is include_already_due on a
// trigger that is not date.due.
func TestPublishRefusesBeforeTheDatabase(t *testing.T) {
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
			_, err := (Store{}).Publish(context.Background(), nil, uuid.New(), PublishInput{
				Key: "renewal", PublishedBy: uuid.New(), Body: body(tc.trigger), IncludeAlreadyDue: tc.include})
			inv, ok := errors.AsType[*InvalidError](err)
			if !ok {
				t.Fatalf("err = %v, want *InvalidError", err)
			}
			if !slices.Equal(inv.Fields, tc.want) {
				t.Fatalf("Fields = %+v, want %+v", inv.Fields, tc.want)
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
"plain":{"type":"string","format":"date"},"n":{"type":"integer"}}}`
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

// TICK-1574 review: one refused publish reports at most 100 problems, and the
// same body gives the same list.
func TestParseFieldsCapsTheList(t *testing.T) {
	paths := make([]string, 0, 300)
	for i := range 300 {
		paths = append(paths, fmt.Sprintf("/trigger/when/all/%03d", i))
	}
	got := parseFields([]byte(`{}`), paths)
	if len(got) != maxFieldErrors || got[0].Pointer != paths[0] || got[99].Pointer != paths[99] {
		t.Fatalf("len = %d, first %q, last %q; want 100 starting at %q", len(got), got[0].Pointer, got[len(got)-1].Pointer, paths[0])
	}
	if again := parseFields([]byte(`{}`), paths); !slices.Equal(got, again) {
		t.Fatal("a repeat gave another list")
	}
	if got := parseFields([]byte(`{}`), paths[:100]); len(got) != 100 {
		t.Fatalf("exactly 100 must all be kept, got %d", len(got))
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
		_, err := (Store{}).Publish(context.Background(), nil, uuid.New(), PublishInput{Key: "renewal", PublishedBy: uuid.New(), Body: body})
		inv, ok := errors.AsType[*InvalidError](err)
		if !ok {
			t.Fatalf("err = %v, want *InvalidError", err)
		}
		if len(inv.Fields) != maxFieldErrors {
			t.Fatalf("%d errors, want %d", len(inv.Fields), maxFieldErrors)
		}
		if first == nil {
			first = inv.Fields
		} else if !slices.Equal(first, inv.Fields) {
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

// ADR-024 D12, D14: the engine runs result and on_rejected, but no version may
// have them until their tables and screens are there. One entry for each place,
// by step key, on a dry run too, before any database access.
func TestPublishRefusesStepKeysThatAreNotAvailable(t *testing.T) {
	body := []byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"close_it","steps":[
		{"key":"close_it","type":"update_record","set":{"status":"closed"},"next":"done","on_rejected":"flag"},
		{"key":"flag","type":"update_record","set":{"flagged":true},"next":"refused"},
		{"key":"done","type":"end"},
		{"key":"refused","type":"end","result":"refused"}]}`)
	want := []FieldError{
		{"/steps/close_it/on_rejected", RuleNotAvailable},
		{"/steps/refused/result", RuleNotAvailable},
	}
	for _, dry := range []bool{false, true} {
		_, err := (Store{}).Publish(context.Background(), nil, uuid.New(), PublishInput{
			Key: "renewal", PublishedBy: uuid.New(), Body: body, DryRun: dry})
		inv, ok := errors.AsType[*InvalidError](err)
		if !ok {
			t.Fatalf("dry run %t: err = %v, want *InvalidError", dry, err)
		}
		if !slices.Equal(inv.Fields, want) {
			t.Errorf("dry run %t: Fields = %+v, want %+v", dry, inv.Fields, want)
		}
	}
}
