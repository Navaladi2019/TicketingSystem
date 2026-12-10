package server

import (
	"encoding/json"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// An absent layout keeps the stored one, null removes it, and a layout that
// does not have the shape is invalid_layout at its place in the body
// (ADR-014 L1, L2).
func TestParsePublishLayout(t *testing.T) {
	t.Parallel()
	const def = `{"definition":{"schema":{},"fixed_columns":{},"states":{}`
	for name, c := range map[string]struct {
		member    string
		set, gone bool
	}{
		"absent": {``, false, false},
		"null":   {`,"layout": null `, false, true},
		"layout": {`,"layout":{"format":1}`, true, false},
	} {
		pr, perr := parsePublish(json.RawMessage(def + c.member + `}}`))
		if perr != nil || (pr.def.Layout != nil) != c.set || pr.clearLayout != c.gone {
			t.Errorf("%s: %+v, %v", name, pr, perr)
		}
	}
	_, perr := parsePublish(json.RawMessage(def + `,"layout":{"format":1,"pinned":7}}}`))
	if perr == nil || perr.code != problem.InvalidLayout || len(perr.fields) != 1 || perr.fields[0] != invalid("/definition/layout/pinned", "type") {
		t.Errorf("bad shape: %+v", perr)
	}
	// Another fault of the body comes first.
	if _, perr = parsePublish(json.RawMessage(`{"number_prefix":"X","definition":{"layout":7}}`)); perr == nil || perr.code != problem.InvalidDefinition {
		t.Errorf("two faults: %+v", perr)
	}
}
