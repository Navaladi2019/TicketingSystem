//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// A result behind a choice that a mask hides from somebody is a warning, never
// a problem, and the draft still publishes (ADR-024 D5).
// covers: checkWorkflowDefinitionDraft 200
// covers: publishWorkflowDefinitionDraft 201
func TestDraftCheckWarnsOfAResultHiddenForSome(t *testing.T) {
	e := newDateEnv(t)
	body := stepsBody(`{"key": "a", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "yes", "else": "no"},
		{"key": "yes", "type": "end", "result": "approved"}, {"key": "no", "type": "end"}`)
	etag := e.mustDraft(t, "admin-a", "w_result", draftOf(body, 0))

	warnings := func(want string) {
		t.Helper()
		c := e.mustCheck(t, "w_result")
		if len(c.Problems) != 0 {
			t.Errorf("problems = %+v, want none", c.Problems)
		}
		var got, exp any
		if json.Unmarshal(c.Warnings, &got) != nil || json.Unmarshal([]byte(want), &exp) != nil || fmt.Sprint(got) != fmt.Sprint(exp) {
			t.Errorf("warnings = %s, want %s", c.Warnings, want)
		}
	}
	mask := func(field string) {
		t.Helper()
		only := authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}
		if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
			_, err := acltest.PublishPolicy(t.Context(), tx, "incident",
				[]authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID)},
				[]authz.Mask{{Field: field, Read: only, Write: only}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	warnings(`[]`)
	mask("due") // the choice doesn't read it
	warnings(`[]`)
	mask("note")
	warnings(`[{"step": "yes", "pointer": "/steps/yes/result", "code": "result_hidden_for_some"}]`)
	if rec := e.publishDraft(t, "admin-a", "w_result", "", etag, `{}`); rec.Code != http.StatusCreated {
		t.Errorf("publish = %d: %s", rec.Code, rec.Body)
	}
}
