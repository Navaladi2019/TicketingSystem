//go:build integration

// TICK-1504 (S69) whole-story security review: what only shows once the gate,
// the floor and the field lists are together, through the real handler.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
)

// caseTypeBody is a type whose close needs a field no outside user sees
// (fraud_note), and which a category of ticket (urgent) needs on create.
func caseTypeBody() string {
	schema := `{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "additionalProperties": false,
  "required": ["title", "state"],
  "properties": {"title": {"type": "string", "minLength": 1}, "urgent": {"type": "boolean"}, "fraud_note": {"type": "string"},
    "state": {"type": "string", "enum": ["new", "closed"], "default": "new"},
    "requester": {"type": "string", "format": "uuid"}},
  "allOf": [
    {"if": {"properties": {"state": {"const": "closed"}}, "required": ["state"]}, "then": {"required": ["fraud_note"]}},
    {"if": {"properties": {"urgent": {"const": true}}, "required": ["urgent"]}, "then": {"required": ["fraud_note"]}}]}`
	return fmt.Sprintf(`{"key": "case", "name": "Case", "number_prefix": "CSE", "definition": {"schema": %s,
  "fixed_columns": {"state": "state", "requester": "requester_id"},
  "states": {"initial": "new", "states": ["new", "closed"], "transitions": [{"from": "new", "to": "closed"}]}}}`, schema)
}

func newCaseEnv(t *testing.T) (*etEnv, uuid.UUID) {
	t.Helper()
	e := newRecEnv(t)
	x := e.addOutsideToken(t)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "t-case", caseTypeBody()); rec.Code != http.StatusCreated {
		t.Fatalf("case type = %d %s", rec.Code, rec.Body)
	}
	// The widest staff rule there is, given to the outside user by name.
	e.publishACL(t, e.a.id, "case", acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID),
		authz.Rule{ID: "outside", Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Users: []uuid.UUID{x}}})
	e.setExternalAccess(t, `{"enabled": true, "types": {"case": {"read": ["title", "state", "urgent", "requester"], "write": ["title", "state", "urgent"]}}}`)
	return e, x
}

// No refusal names a field the outside user may neither read nor write
// (ADR-017 D9, E1-6).
func TestExternalRefusalsNameNoHiddenField(t *testing.T) {
	e, _ := newCaseEnv(t)
	own := e.mustCreateRec(t, "outside-a", "case", "xs-own", `{"title": "mine"}`)
	created := e.createRec(t, "outside-a", "case", "xs-urgent", `{"title": "two", "urgent": true}`)
	moved := e.doIfMatch(t, http.MethodPost, "/api/v1/records/case/"+own.ID+"/transitions", "outside-a", "xs-move", `W/"1"`, `{"to": "closed"}`)
	schema := e.do(t, http.MethodGet, "/api/v1/entity-types/case", "outside-a", "", "")
	for name, rec := range map[string]struct {
		code int
		body string
	}{"create": {created.Code, created.Body.String()}, "transition": {moved.Code, moved.Body.String()}, "type": {schema.Code, schema.Body.String()}} {
		t.Logf("%s = %d %s", name, rec.code, rec.body)
		if rec.code >= 500 {
			t.Errorf("%s = %d", name, rec.code)
		}
		if strings.Contains(rec.body, "fraud_note") {
			t.Errorf("%s names the hidden field: %d %s", name, rec.code, rec.body)
		}
	}
}

// The floor follows requester_id: an outside user with the widest rule cannot
// comment on, move or list another person's ticket, a transition's comment
// included, and loses a ticket at once when staff move it to someone else.
func TestExternalFloorHoldsOnEveryWriteAndAfterAMove(t *testing.T) {
	e, _ := newCaseEnv(t)
	own := e.mustCreateRec(t, "outside-a", "case", "xm-own", `{"title": "mine"}`)
	other := e.mustCreateRec(t, "user-a", "case", "xm-other", `{"title": "staff's"}`)
	comments := func(id string) (n int) {
		if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM comments WHERE tenant_id = $1 AND record_id = $2`, e.a.id, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	refused := func(when, id, ifMatch string) {
		t.Helper()
		before := comments(id)
		base := "/api/v1/records/case/" + id
		for name, code := range map[string]int{
			"get":        e.do(t, http.MethodGet, base, "outside-a", "", "").Code,
			"comments":   e.do(t, http.MethodGet, base+"/comments", "outside-a", "", "").Code,
			"history":    e.do(t, http.MethodGet, base+"/history", "outside-a", "", "").Code,
			"moves":      e.do(t, http.MethodGet, base+"/transitions", "outside-a", "", "").Code,
			"comment":    e.do(t, http.MethodPost, base+"/comments", "outside-a", uuid.NewString(), `{"visibility": "public", "body": "x"}`).Code,
			"transition": e.doIfMatch(t, http.MethodPost, base+"/transitions", "outside-a", uuid.NewString(), ifMatch, `{"to": "closed", "comment": "x"}`).Code,
		} {
			if code != http.StatusNotFound {
				t.Errorf("%s: %s = %d, want 404", when, name, code)
			}
		}
		if n := comments(id); n != before {
			t.Errorf("%s: refused writes left %d comments", when, n-before)
		}
		list := e.do(t, http.MethodGet, "/api/v1/records/case", "outside-a", "", "")
		var page struct {
			Total *int `json:"total"`
		}
		if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || list.Code != http.StatusOK {
			t.Fatalf("list = %d %s", list.Code, list.Body)
		}
		if strings.Contains(list.Body.String(), id) || page.Total == nil || *page.Total != len(recordIDs(t, list)) {
			t.Errorf("%s: list shows or counts it: %s", when, list.Body)
		}
	}
	refused("another person's", other.ID, `W/"1"`)
	if rec := e.do(t, http.MethodPost, "/api/v1/records/case/"+own.ID+"/comments", "outside-a", "xm-int", `{"visibility": "internal", "body": "x"}`); rec.Code != http.StatusForbidden || comments(own.ID) != 0 {
		t.Errorf("internal comment = %d %s, want 403 and nothing written", rec.Code, rec.Body)
	}
	if rec := e.patch(t, "user-a", "case", own.ID, `W/"1"`, fmt.Sprintf(`{"data": {"requester": %q}}`, e.a.user.PrincipalID)); rec.Code != http.StatusOK {
		t.Fatalf("staff move = %d %s", rec.Code, rec.Body)
	}
	refused("moved away", own.ID, `W/"2"`)
}
