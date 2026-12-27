//go:build integration

package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// addExternal inserts an outside user in tenant A, a member of group.
func (e *etEnv) addExternal(t *testing.T, group uuid.UUID) uuid.UUID {
	t.Helper()
	x := uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES ($1, $2, 'external', NULL, 'outside@example.test', true, now())`, []any{e.a.id, x}},
		{`INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)`, []any{e.a.id, group, x}},
	} {
		if _, err := e.super.Exec(t.Context(), q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	return x
}

// TICK-1513 item 5: the answer to assigning a record to an outside user is the
// answer for a user id nobody has, byte for byte, and nothing is written.
//
// covers: createRecord 422
// covers: patchRecord 422
func TestExternalAssigneeAnswersAsAnUnknownUser(t *testing.T) {
	e := newRecEnv(t)
	x, unknown := e.addExternal(t, e.a.adminGroup), uuid.New()
	rec := e.mustCreateRec(t, "user-a", "ticket", "xa-seed", `{"short_description": "one"}`)
	records, audits := e.recordCount(t, "a"), e.auditCount(t, rec.ID)
	for name, send := range map[string]func(assignee uuid.UUID) *httptest.ResponseRecorder{
		"create": func(a uuid.UUID) *httptest.ResponseRecorder {
			return e.createRec(t, "user-a", "ticket", "xa-"+a.String(), fmt.Sprintf(`{"short_description": "two", "assignee": %q}`, a))
		},
		"patch": func(a uuid.UUID) *httptest.ResponseRecorder {
			return e.patch(t, "user-a", "ticket", rec.ID, `W/"1"`, fmt.Sprintf(`{"assignee": %q}`, a))
		},
	} {
		got, want := send(x), send(unknown)
		wantProblem(t, got, http.StatusUnprocessableEntity, problem.RecordInvalid)
		if got.Code != want.Code || withoutInstance(t, got) != withoutInstance(t, want) {
			t.Errorf("%s: external %d %s, unknown %d %s", name, got.Code, got.Body, want.Code, want.Body)
		}
	}
	if r, a := e.recordCount(t, "a"), e.auditCount(t, rec.ID); r != records || a != audits {
		t.Errorf("a refused write wrote: records %d -> %d, audit entries %d -> %d", records, r, audits, a)
	}
}

// The explainer, asked about an outside user: no staff group's rule and no
// everyone rule opens another person's record, and its own record opens.
//
// covers: explainAccess 200
func TestExplainAppliesTheOwnTicketsFloor(t *testing.T) {
	e := newRecEnv(t)
	x := e.addExternal(t, e.a.adminGroup)
	e.superExec(t, `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, state) VALUES ($1, $2, $3, 'email', 'outside@example.test', 'active')`, e.a.id, uuid.New(), x)
	staffs := e.mustCreateRec(t, "user-a", "ticket", "xf-1", `{"short_description": "staff's"}`)
	own := e.mustCreateRec(t, "user-a", "ticket", "xf-2", fmt.Sprintf(`{"short_description": "outside user's", "requester": %q}`, x))
	ops := []string{authz.OpRead, authz.OpWrite, authz.OpInternal}
	explain := func(id string) explanation {
		t.Helper()
		rec := e.explain(t, "admin-a", "ticket", id, x.String())
		if rec.Code != http.StatusOK {
			t.Fatalf("explain = %d: %s", rec.Code, rec.Body)
		}
		return decodeExplanation(t, rec)
	}
	admins := authz.Rule{ID: "admins", Ops: ops, Who: authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID}, Groups: []uuid.UUID{e.a.adminGroup}}}
	e.publishACL(t, e.a.id, "ticket", admins)
	if got := explain(own.ID); got.Decision != "deny" {
		t.Errorf("a staff group's rule on the outside user's own record: %+v, want deny (it carries no groups)", got)
	}
	named := authz.Rule{ID: "named", Ops: ops, Who: authz.Subject{Users: []uuid.UUID{x}}}
	e.publishACL(t, e.a.id, "ticket", admins, named)
	if got := explain(staffs.ID); got.Decision != "deny" || got.Policy != nil {
		t.Errorf("another person's record: %+v, want deny by no policy", got)
	}
	if got := explain(own.ID); got.Decision != "allow" {
		t.Errorf("its own record: %+v, want allow", got)
	}
}
