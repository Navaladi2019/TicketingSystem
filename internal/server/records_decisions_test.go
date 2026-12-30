package server

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// What no run through the API leaves behind: a listed field that the type no
// longer has, and entries that say less, or more, than today's writer does.
func TestDecisionFromAnUnusualEntry(t *testing.T) {
	t.Parallel()
	visible := func(field string) bool { return field == "note" }
	const head = `{"op":"add","path":"/action_run","value":{"action":"go","document_version":3,"outcome":"ran","started":["w"],"refused":[],"inputs":{}}}`
	for name, c := range map[string]struct {
		diff, want string
		truncated  bool
	}{
		"by name, a field the type lacks": {
			`[` + head + `,{"op":"add","path":"/action_run/inputs/b","value":{"value":1,"fields":["note"]}},{"op":"add","path":"/action_run/inputs/a","value":{"value":2,"fields":["note","gone"]}}]`,
			`{"action":"go","actor_id":null,"at":"0001-01-01T00:00:00Z","document_version":3,"inputs":[{"hidden":true,"name":"a"},{"name":"b","value":1}],"inputs_truncated":false,"outcome":"ran","record_version":0,"source":""}`, false,
		},
		"an unknown op, no fields member": {
			`[` + head + `,{"op":"add","path":"/action_run/links","value":["x"]},{"op":"add","path":"/action_run/inputs/a","value":{"value":2}}]`,
			`{"action":"go","actor_id":null,"at":"0001-01-01T00:00:00Z","document_version":3,"inputs":[{"hidden":true,"name":"a"}],"inputs_truncated":false,"outcome":"ran","record_version":0,"source":""}`, false,
		},
		"a null value": {
			`[` + head + `,{"op":"add","path":"/action_run/inputs/a","value":{"value":null,"fields":["note"]}}]`,
			`{"action":"go","actor_id":null,"at":"0001-01-01T00:00:00Z","document_version":3,"inputs":[{"name":"a","value":null}],"inputs_truncated":false,"outcome":"ran","record_version":0,"source":""}`, false,
		},
		"cut to nothing": {`[]`,
			`{"action":null,"actor_id":null,"at":"0001-01-01T00:00:00Z","document_version":null,"inputs":[],"inputs_truncated":true,"outcome":null,"record_version":0,"source":""}`, true},
		"erased": {``,
			`{"action":null,"actor_id":null,"at":"0001-01-01T00:00:00Z","document_version":null,"inputs":[],"inputs_truncated":true,"outcome":null,"record_version":0,"source":""}`, false},
	} {
		e := read.Entry{DiffTruncated: c.truncated}
		if c.diff != "" {
			e.Diff = json.RawMessage(c.diff)
		}
		got, err := decisionBody(e, visible)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		b, err := json.Marshal(got)
		if err != nil || string(b) != c.want {
			t.Errorf("%s:\n%s (%v)\nwant\n%s", name, b, err, c.want)
		}
	}
	for _, diff := range []string{`{`, `[{"op":"add","path":"/action_run","value":[]}]`, `[{"op":"add","path":"/action_run/inputs/a","value":[]}]`} {
		if got, err := decisionBody(read.Entry{Diff: json.RawMessage(diff)}, visible); err == nil {
			t.Errorf("%s = %+v, want an error", diff, got)
		}
	}
}

func TestVisibleFieldsFailsClosed(t *testing.T) {
	t.Parallel()
	def := listTestDef(t) // "token" is x-nava-secret
	p := identity.Principal{PrincipalID: uuid.New()}
	visible := visibleFields(def, &authz.Policy{}, p)
	for field, want := range map[string]bool{"cost": true, "token": false, "gone": false} {
		if got := visible(field); got != want {
			t.Errorf("%s visible = %t, want %t", field, got, want)
		}
	}
	if visibleFields(def, nil, p)("cost") {
		t.Error("without a policy a field is visible")
	}
}
