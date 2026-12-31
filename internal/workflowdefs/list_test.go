package workflowdefs

import (
	"encoding/json"
	"testing"
)

// TICK-1903: what the list says starts a draft. The body may be anything that
// PostgreSQL stores as json.
func TestDraftTrigger(t *testing.T) {
	const incident = `"entity": "incident"`
	for _, tc := range []struct{ name, body, want string }{
		{"created", `{"trigger": {"on": "record.created", ` + incident + `}}`, `["incident",{"On":"record.created","Field":null,"Offset":null}]`},
		{"updated, after the steps", `{"steps": [{"trigger": 1}], "trigger": {"on": "record.updated", ` + incident + `, "when": 7}}`, `["incident",{"On":"record.updated","Field":null,"Offset":null}]`},
		{"date", `{"trigger": {"on": "date.due", ` + incident + `, "field": "due", "offset": "-P3D"}}`, `["incident",{"On":"date.due","Field":"due","Offset":"-P3D"}]`},
		{"a record event has no field", `{"trigger": {"on": "record.created", ` + incident + `, "field": "due", "offset": "P1D"}}`, `["incident",{"On":"record.created","Field":null,"Offset":null}]`},
		{"U+0000 and half a surrogate pair elsewhere", `{"n": "\u0000 \ud800", "trigger": {"on": "record.created", ` + incident + `, "x": "\u0000"}}`, `["incident",{"On":"record.created","Field":null,"Offset":null}]`},
		{"no trigger", `{}`, `[null,null]`},
		{"trigger null", `{"trigger": null}`, `[null,null]`},
		{"trigger no object", `{"trigger": ["on"]}`, `[null,null]`},
		{"names are case-sensitive", `{"Trigger": {"on": "record.created", ` + incident + `}}`, `[null,null]`},
		{"no entity", `{"trigger": {"on": "record.created"}}`, `[null,{"On":"record.created","Field":null,"Offset":null}]`},
		{"entity malformed", `{"trigger": {"on": "record.created", "entity": 7}}`, `[null,{"On":"record.created","Field":null,"Offset":null}]`},
		{"U+0000 in the entity", `{"trigger": {"on": "record.created", "entity": "inc\u0000ident"}}`, `[null,{"On":"record.created","Field":null,"Offset":null}]`},
		{"no on", `{"trigger": {` + incident + `}}`, `["incident",null]`},
		{"an unknown on", `{"trigger": {"on": "record.deleted", ` + incident + `}}`, `["incident",null]`},
		{"U+0000 in on", `{"trigger": {"on": "record.created\u0000", ` + incident + `}}`, `["incident",null]`},
		{"date without a field", `{"trigger": {"on": "date.due", ` + incident + `, "offset": "P1D"}}`, `["incident",null]`},
		{"date with a bad field", `{"trigger": {"on": "date.due", ` + incident + `, "field": "Due date", "offset": "P1D"}}`, `["incident",null]`},
		{"date without an offset", `{"trigger": {"on": "date.due", ` + incident + `, "field": "due"}}`, `["incident",null]`},
		{"date with an offset out of range", `{"trigger": {"on": "date.due", ` + incident + `, "field": "due", "offset": "P3651D"}}`, `["incident",null]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entity, trigger := draftTrigger([]byte(tc.body))
			got, err := json.Marshal([]any{entity, trigger})
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}
