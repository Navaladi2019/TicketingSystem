//go:build integration

package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// transitionPolicy is a publish body with one transition policy.
func transitionPolicy(to, when string) string {
	return `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "reopen", "ops": ["transition"], "to": ` + to + `, "when": ` + when + `}]}}`
}

const requesterWhen = `{"cmp": {"column": "requester_id", "op": "eq", "caller": "self"}}`

// ADR-010-A6 A6-1: a transition policy is published, stored and read back
// with its target states, in either format.
// covers: putEntityTypeAccess 200
func TestPutAccessStoresTransitionPolicies(t *testing.T) {
	e := newPatchEnv(t)
	for i, body := range []string{
		transitionPolicy(`["closed"]`, requesterWhen),
		`{"rules": [{"id": "reopen", "ops": ["transition"], "to": ["closed"], "who": {"requester": true}}]}`,
	} {
		rec := e.access(t, http.MethodPut, accessPath, "admin-a", fmt.Sprintf("tr-ok-%d", i), fmt.Sprintf(`W/"%d"`, i+1), body)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT %s = %d: %s", body, rec.Code, rec.Body)
		}
		got := e.access(t, http.MethodGet, accessPath, "admin-a", "", "", "")
		if p := decodeAccess(t, got).Rules.Policies; len(p) != 1 || fmt.Sprint(p[0]["to"]) != "[closed]" || fmt.Sprint(p[0]["ops"]) != "[transition]" {
			t.Errorf("GET after %s = %s", body, got.Body)
		}
	}
}

// A6-3, test 1: each malformed transition policy is refused at its pointer
// and writes nothing. A group or user of another tenant (I1) is the same 422
// as an unknown id, and the id is not echoed.
// covers: putEntityTypeAccess 422
func TestPutAccessRefusesMalformedTransitionPolicies(t *testing.T) {
	e := newPatchEnv(t)
	group := func(id string) string { return `{"member_of": {"groups": ["` + id + `"]}}` }
	user := func(id string) string { return `{"member_of": {"users": ["` + id + `"]}}` }
	one := transitionPolicy(`["closed"]`, requesterWhen)
	for i, tc := range []struct{ name, body, want string }{
		{"to with another op", strings.Replace(one, `"transition"`, `"read"`, 1), "/rules/policies/0/to value"},
		{"no to", strings.Replace(one, `"to": ["closed"], `, "", 1), "/rules/policies/0/to required"},
		{"an empty to", transitionPolicy(`[]`, requesterWhen), "/rules/policies/0/to empty"},
		{"a state the type does not have", transitionPolicy(`["closed", "gone"]`, requesterWhen), "/rules/policies/0/to/1 unknown_state"},
		{"the same in format 1", `{"rules": [{"id": "r", "ops": ["transition"], "to": ["gone"], "who": {"requester": true}}]}`, "/rules/0/to/0 unknown_state"},
		{"another tenant's group", transitionPolicy(`["closed"]`, group(e.b.adminGroup.String())), "/rules/policies/0/when/member_of/groups/0 foreign_id"},
		{"another tenant's user", transitionPolicy(`["closed"]`, user(e.b.user.PrincipalID.String())), "/rules/policies/0/when/member_of/users/0 foreign_id"},
	} {
		versions, entries := e.aclCounts(t)
		rec := e.access(t, http.MethodPut, accessPath, "admin-a", fmt.Sprintf("tr-bad-%d", i), `W/"1"`, tc.body)
		wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
		if got := pointerRules(t, rec); len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s: errors %v, want only %q", tc.name, got, tc.want)
		}
		if v, n := e.aclCounts(t); v != versions || n != entries {
			t.Errorf("%s: wrote versions %d -> %d, entries %d -> %d", tc.name, versions, v, entries, n)
		}
	}
	for i, when := range []func(string) string{group, user} {
		foreign := []string{e.b.adminGroup.String(), e.b.user.PrincipalID.String()}[i]
		other := e.access(t, http.MethodPut, accessPath, "admin-a", fmt.Sprintf("tr-other-%d", i), `W/"1"`, transitionPolicy(`["closed"]`, when(foreign)))
		none := e.access(t, http.MethodPut, accessPath, "admin-a", fmt.Sprintf("tr-none-%d", i), `W/"1"`, transitionPolicy(`["closed"]`, when(uuid.NewString())))
		if sameProblem(t, other) != sameProblem(t, none) || strings.Contains(other.Body.String(), foreign) {
			t.Errorf("another tenant's id %s differs from an unknown id %s, or is echoed", other.Body, none.Body)
		}
	}
}

// A coupled publish checks the target states against the state model it
// publishes, not the one it replaces (TICK-681, A6-3).
// covers: putEntityTypeAccess 200
func TestPutAccessChecksTransitionTargetsAgainstTheCoupledDefinition(t *testing.T) {
	e := newPatchEnv(t)
	with := func(body, def string) string { return strings.TrimSuffix(body, "}") + `, "definition": ` + def + `}` }
	def := `{"schema": ` + strings.Replace(patchSchema, `["new", "closed"]`, `["new", "closed", "reopened"]`, 1) + `, "fixed_columns": {"state": "state"}, "states": {"initial": "new", "states": ["new", "closed", "reopened"],
		"transitions": [{"from": "new", "to": "closed"}, {"from": "closed", "to": "reopened"}]}}`
	body := transitionPolicy(`["reopened"]`, requesterWhen)
	wantProblem(t, e.access(t, http.MethodPut, accessPath, "admin-a", "tr-cpl-0", `W/"1"`, body), http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
	rec := e.access(t, http.MethodPut, accessPath, "admin-a", "tr-cpl-1", `W/"1"`, with(body, def))
	if rec.Code != http.StatusOK {
		t.Fatalf("coupled PUT = %d: %s", rec.Code, rec.Body)
	}
}
