package def

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
)

// A value PostgreSQL's jsonb cannot hold is a problem where it stands: the
// publish reads the stored body as jsonb. internal/server's
// TestWorkflowBodyValuesFitJSONB compares the same values with PostgreSQL.
func TestValuesJSONBCannotHoldAreInvalid(t *testing.T) {
	const body = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"a",
"steps":[{"key":"a","type":"update_record","set":{"f": [1, {"a/b": @}, "x"]},"next":"z"},{"key":"z","type":"end"}]}`
	raw, err := os.ReadFile("testdata/jsonb-values.json")
	if err != nil {
		t.Fatal(err)
	}
	var values []struct {
		Value string `json:"value"`
		Holds bool   `json:"holds"`
	}
	if err := json.Unmarshal(raw, &values); err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		_, problems, err := Check([]byte(strings.Replace(body, "@", v.Value, 1)))
		var want []condition.Problem
		if !v.Holds {
			want = []condition.Problem{{Pointer: "/steps/0/set/f/1/a~1b", Rule: condition.RuleInvalid}}
		}
		if err != nil || !slices.Equal(problems, want) {
			t.Errorf("%s: problems %v, %v; want %v", v.Value, problems, err, want)
		}
	}

	// A member's name, and a value in the trigger.
	_, problems, err := Check([]byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket",
"when":{"field":{"path":"/a","op":"eq","value":"\u0000"}}},"start":"a",
"steps":[{"key":"a","type":"update_record","set":{"f":{"\u0000":1}},"next":"z"},{"key":"z","type":"end"}]}`))
	want := []condition.Problem{{Pointer: "/steps/0/set/f/\x00", Rule: condition.RuleInvalid}, {Pointer: "/trigger/when/field/value", Rule: condition.RuleInvalid}}
	if err != nil || !slices.Equal(problems, want) {
		t.Errorf("problems %q, %v; want %q", problems, err, want)
	}
}
