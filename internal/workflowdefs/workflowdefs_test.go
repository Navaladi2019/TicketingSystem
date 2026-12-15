package workflowdefs

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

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

// P19-01 (ADR-019 D14): date.due and when parse everywhere, but publish
// refuses them with not_available, before any database access (a nil tx
// would panic), and lists both when both are there.
func TestPublishRefusesDateDueAndWhenAsNotAvailable(t *testing.T) {
	const when = `{"field":{"path":"/status","op":"eq","value":"active"}}`
	body := func(trigger string) []byte {
		return []byte(`{"format":"nava.workflow/v1","trigger":` + trigger + `,"start":"done","steps":[{"key":"done","type":"end"}]}`)
	}
	for _, tc := range []struct {
		name, trigger string
		want          []FieldError
	}{
		{"date.due", `{"on":"date.due","entity":"ticket","field":"end_date","offset":"-P30D"}`,
			[]FieldError{{"/trigger/on", RuleNotAvailable}}},
		{"when on record.created", `{"on":"record.created","entity":"ticket","when":` + when + `}`,
			[]FieldError{{"/trigger/when", RuleNotAvailable}}},
		{"when on record.updated", `{"on":"record.updated","entity":"ticket","when":` + when + `}`,
			[]FieldError{{"/trigger/when", RuleNotAvailable}}},
		{"both", `{"on":"date.due","entity":"ticket","field":"end_date","offset":"P0D","when":` + when + `}`,
			[]FieldError{{"/trigger/on", RuleNotAvailable}, {"/trigger/when", RuleNotAvailable}}},
		// A malformed when is invalid, not not_available.
		{"malformed when", `{"on":"record.created","entity":"ticket","when":{"cmp":{}}}`,
			[]FieldError{{"/trigger/when/cmp", RuleInvalid}}},
		{"malformed when on date.due", `{"on":"date.due","entity":"ticket","field":"end_date","offset":"P0D","when":{}}`,
			[]FieldError{{"/trigger/when", RuleInvalid}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := (Store{}).Publish(context.Background(), nil, uuid.New(), PublishInput{Key: "renewal", PublishedBy: uuid.New(), Body: body(tc.trigger)})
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
