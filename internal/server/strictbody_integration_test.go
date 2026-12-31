//go:build integration

// TICK-964: every tenant write refuses a body with a duplicate member name or
// invalid UTF-8 with a 422 and its own code, through the real handler against
// a real PostgreSQL, and writes nothing. The bodies are the TICK-510 refusal
// bodies (refusals_integration_test.go), which succeed as sent, with one
// offending member added.

package server_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// covers: createEntityType 422
// covers: publishEntityTypeVersion 422
// covers: createRecord 422
// covers: patchRecord 422
// covers: putEntityTypeAccess 422
// covers: putEntityTypeActions 422
// covers: publishWorkflowDefinitionVersion 422
// covers: putWorkflowDefinitionDraft 422
// covers: putWorkflowDefinitionState 422
// covers: publishWorkflowDefinitionDraft 422
func TestEveryTenantWriteRefusesNonStrictJSONAndWritesNothing(t *testing.T) {
	e := newRecEnv(t)
	r := e.mustCreateRec(t, "user-a", "ticket", "seed", `{"short_description": "seed"}`)
	codes := map[string]problem.Code{
		"createEntityType":                 problem.InvalidDefinition,
		"publishEntityTypeVersion":         problem.InvalidDefinition,
		"createRecord":                     problem.RecordInvalid,
		"patchRecord":                      problem.RecordInvalid,
		"putEntityTypeAccess":              problem.InvalidAccessPolicy,
		"putEntityTypeActions":             problem.InvalidActions,
		"publishWorkflowDefinitionVersion": problem.WorkflowDefinitionInvalid,
		"putWorkflowDefinitionDraft":       problem.WorkflowDefinitionInvalid,
		"putWorkflowDefinitionState":       problem.WorkflowDefinitionInvalid,
		"publishWorkflowDefinitionDraft":   problem.WorkflowDefinitionInvalid,
	}
	// Each variant goes in front of the body's first member.
	bs := `\`
	variants := []struct {
		name, member, pointer, rule string
	}{
		{"duplicate", `"zz":{"k":1,"k":2},`, "/body/zz/k", "duplicate"},
		{"lone surrogate", `"zz":"` + bs + `ud800",`, "/body/zz", "invalid_utf8"},
		{"overlong UTF-8", "\"zz\":\"\xc0\xaf\",", "/body/zz", "invalid_utf8"},
	}
	// An action document is the body itself, and names the places and rules of
	// docs/architecture/entity-actions.md: pointers into the document, and none
	// for bytes that aren't UTF-8.
	actionProblems := map[string]problem.FieldError{
		"duplicate":      {Pointer: "/zz/k", Rule: "duplicate_key"},
		"lone surrogate": {Pointer: "/zz", Rule: "invalid"},
		"overlong UTF-8": {Pointer: "", Rule: "invalid"},
	}
	seen := 0
	ops := refusalOps(e, r.ID)
	before := withoutIdempotencyKeys(e.rowCounts(t))
	for _, op := range ops {
		code, ok := codes[op.id]
		if !op.write || op.method == http.MethodDelete || op.body == "" { // no body to be strict about
			continue
		}
		if !ok {
			t.Errorf("write %s has no expected code in this test", op.id)
			continue
		}
		seen++
		for _, v := range variants {
			bad := op
			bad.body = strings.Replace(op.body, "{", "{"+v.member, 1)
			// The key must be printable ASCII without spaces (idempotency.validKey).
			rec := e.send(t, bad, "admin-a", "strict-"+op.id+"-"+strings.ReplaceAll(v.name, " ", "-"))
			p := wantProblem(t, rec, http.StatusUnprocessableEntity, code)
			pointer, rule := v.pointer, v.rule
			if op.id == "putEntityTypeActions" {
				pointer, rule = actionProblems[v.name].Pointer, actionProblems[v.name].Rule
			}
			if len(p.Errors) != 1 || p.Errors[0].Pointer != pointer || p.Errors[0].Rule != rule {
				t.Errorf("%s %s: errors = %+v, want %s (%s)", op.id, v.name, p.Errors, pointer, rule)
			}
		}
	}
	if seen != len(codes) {
		t.Errorf("checked %d writes, want %d", seen, len(codes))
	}
	if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(before, after) {
		t.Errorf("refused requests changed rows:\nbefore %v\nafter  %v", before, after)
	}
}
