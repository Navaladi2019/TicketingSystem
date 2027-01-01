//go:build integration

package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// TICK-1685, Security review: the places that name a user besides member_of,
// a not and a read mask. Each answer for an app's or agent's id must equal the
// one for an unknown id.
//
// covers: putEntityTypeAccess 422
// covers: createAccessChangeRequest 422
// covers: evaluateEntityTypeAccess 200
func TestTick1685AppIdsAreRefusedInEveryOtherPlace(t *testing.T) {
	e := newAPIEnv(t)
	accounts := map[string]uuid.UUID{"app": e.installed(t, "app"), "agent": e.installed(t, "agent")}
	people := users(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.bob)
	doc := func(conds, when, masks string) string {
		return fmt.Sprintf(`"document": {"format": 2, "conditions": [%s], "policies": [{"name": "test_allow_users", "ops": ["read", "write"], "when": %s}]}, "masks": [%s]`, conds, when, masks)
	}
	places := map[string]func(id string) string{
		"cmp requester_id": func(id string) string {
			return doc("", `{"any": [`+people+`, {"cmp": {"column": "requester_id", "op": "eq", "values": ["`+id+`"]}}]}`, "")
		},
		"cmp assignee_id": func(id string) string {
			return doc("", `{"any": [`+people+`, {"cmp": {"column": "assignee_id", "op": "in", "values": ["`+e.bob.String()+`", "`+id+`"]}}]}`, "")
		},
		"a named condition": func(id string) string {
			return doc(`{"name": "named", "expr": {"member_of": {"users": ["`+id+`"]}}}`, `{"any": [`+people+`, {"ref": "named"}]}`, "")
		},
		"an unused condition": func(id string) string {
			return doc(`{"name": "unused", "expr": {"member_of": {"users": ["`+id+`"]}}}`, people, "")
		},
		"a write mask": func(id string) string {
			return doc("", people, `{"field": "note", "read": {"users": ["`+id+`"]}, "write": {"users": ["`+id+`"]}}`)
		},
		"format 1": func(id string) string {
			return fmt.Sprintf(`"document": [{"id": "test_allow_users", "ops": ["read", "write"], "who": {"users": [%s, "%s"]}}], "masks": []`, uuidList(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.bob), id)
		},
		"uppercase": func(id string) string {
			return doc("", `{"any": [`+people+`, {"member_of": {"users": ["`+strings.ToUpper(id)+`"]}}]}`, "")
		},
	}
	// Format 1 has its own code for the same refusal.
	refusedID := func(got string) bool {
		return strings.Contains(got, authz.RuleForeignID) || strings.Contains(got, authz.RuleNotTenant)
	}
	for where, body := range places {
		for kind, id := range accounts {
			t.Run(where+"/"+kind, func(t *testing.T) {
				before := e.written(t)
				dry := func(id uuid.UUID) string { return fmt.Sprintf("%+v", e.evaluate(t, "{"+body(id.String())+"}")) }
				if where != "format 1" { // the dry run takes format 2 only
					unknown := dry(uuid.New())
					if got := dry(id); got != unknown || !refusedID(got) {
						t.Errorf("dry run: %s, unknown id: %s", got, unknown)
					}
					if got := dry(e.a.user.PrincipalID); refusedID(got) {
						t.Errorf("control, a person: %s", got)
					}
				}
				for route, send := range map[string]func(id uuid.UUID) *httptest.ResponseRecorder{
					"publish": func(id uuid.UUID) *httptest.ResponseRecorder {
						return e.doIfMatch(t, http.MethodPut, crPutPath, "admin-a", uuid.NewString(), `W/"1"`, "{"+strings.Replace(body(id.String()), `"document"`, `"rules"`, 1)+"}")
					},
					"file": func(id uuid.UUID) *httptest.ResponseRecorder {
						return e.post(t, crFilePath, "admin-a", "{"+body(id.String())+`, "base_acl_version": 1}`)
					},
				} {
					errorsOf := func(id uuid.UUID) string {
						p := e.refused(t, func() *httptest.ResponseRecorder { return send(id) }, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
						return fmt.Sprintf("%+v", p.Errors)
					}
					got, want := errorsOf(id), errorsOf(uuid.New())
					if got != want || !refusedID(got) {
						t.Errorf("%s: %s, unknown id: %s", route, got, want)
					}
				}
				if after := e.written(t); after != before {
					t.Errorf("something was written: %s, then %s", before, after)
				}
			})
		}
	}
}

// Entity actions use the same lookup: an app's or agent's id is an unknown
// reference in an edit and in a criterion.
//
// covers: putEntityTypeActions 422
func TestTick1685AnActionCannotNameAnApp(t *testing.T) {
	e := newActionsEnv(t)
	docs := map[string]func(id uuid.UUID) string{
		"/actions/a/edits/0/set/value unknown_reference": func(id uuid.UUID) string {
			return actionsDoc(`"params":` + noInputs + `,"edits":[{"set":{"field":"owner","value":"` + id.String() + `"}}]`)
		},
		"/actions/a/criteria/member_of/users/0 unknown_reference": func(id uuid.UUID) string {
			return criteriaDoc(`{"member_of":{"users":["` + id.String() + `"]}}`)
		},
	}
	for _, kind := range []string{"app", "agent"} {
		id := apiEnv{&tpEnv{etEnv: e}}.installed(t, kind)
		for want, doc := range docs {
			for who, id := range map[string]uuid.UUID{kind: id, "unknown": uuid.New()} {
				rec := e.putActions(t, uuid.NewString(), `W/"0"`, doc(id))
				wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidActions)
				if got := strings.Join(pointerRules(t, rec), ", "); got != want {
					t.Errorf("%s: %q, want %q", who, got, want)
				}
			}
		}
	}
}
