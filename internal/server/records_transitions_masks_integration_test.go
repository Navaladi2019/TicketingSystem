//go:build integration

// TICK-1405 security review: a field mask on the state property holds on the
// transitions routes as it does on PATCH and GET (ADR-001 I5, ADR-007-A2:
// "Masks and ACLs still apply on the server").

package server_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Attack: user-a may write every incident row, but a mask keeps state from
// everyone outside the desk group (lookalike-a). PATCH of state is refused,
// and a read blanks state; the transitions routes must not be the way around
// either mask, by a write grant or by a transition rule.
// covers: listRecordTransitions 200
// covers: transitionRecord 403
func TestTransitionsHonourAMaskOnState(t *testing.T) {
	e := newTransitionEnv(t)
	desk := authz.Subject{Groups: []uuid.UUID{e.a.lookalikeGroup}}
	everyone := acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID)
	readOnly := authz.Rule{ID: "read", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}}
	cancel := authz.Rule{ID: "cancel", Ops: []string{authz.OpTransition}, To: []string{"cancelled"}, Who: authz.Subject{Requester: true}}
	for name, c := range map[string]struct {
		rules      []authz.Rule
		mask       authz.Mask
		hidesState bool
	}{
		"write holder, state not writable":    {[]authz.Rule{everyone}, authz.Mask{Field: "state", Read: authz.Subject{Groups: desk.Groups, Users: []uuid.UUID{e.a.user.PrincipalID}}, Write: desk}, false},
		"write holder, state hidden":          {[]authz.Rule{everyone}, authz.Mask{Field: "state", Read: desk, Write: desk}, true},
		"transition rule, state not writable": {[]authz.Rule{readOnly, cancel}, authz.Mask{Field: "state", Read: authz.Subject{Groups: desk.Groups, Users: []uuid.UUID{e.a.user.PrincipalID}}, Write: desk}, false},
		"transition rule, state hidden":       {[]authz.Rule{readOnly, cancel}, authz.Mask{Field: "state", Read: desk, Write: desk}, true},
		// The list would tell the hidden state, so a move needs both masks.
		"write holder, state hidden but writable": {[]authz.Rule{everyone}, authz.Mask{Field: "state", Read: desk, Write: authz.Subject{Groups: desk.Groups, Users: []uuid.UUID{e.a.user.PrincipalID}}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			e.publishACL(t, e.a.id, "incident", everyone)
			id, v := e.incidentAt(t, "user-a", "new")
			if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
				_, err := acltest.PublishPolicy(t.Context(), tx, "incident", c.rules, []authz.Mask{c.mask})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			// The control: PATCH holds a write mask.
			if len(c.mask.Write.Users) == 0 {
				wantNotWritable(t, "PATCH state", e.patch(t, "user-a", "incident", id, etag1(v), `{"state": "cancelled"}`), "/data/state")
			}

			if got := e.listTransitions(t, "user-a", id, ""); len(got) != 0 {
				t.Errorf("GET lists %v: moves the caller's mask forbids (state hidden: %v)", got, c.hidesState)
			}
			rec := e.transition(t, "user-a", id, etag1(v), `{"to": "cancelled", "comment": "mask probe"}`)
			nfProblem(t, rec, http.StatusForbidden, "forbidden")
			var n int
			if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM comments WHERE tenant_id = $1 AND record_id = $2", e.a.id, id).Scan(&n); err != nil || n != 0 {
				t.Errorf("comments = %d, %v: a refused move wrote", n, err)
			}
			if ver, _ := e.recordVersionAndAudit(t, id); ver != v {
				t.Errorf("version %d, want %d: a refused move wrote", ver, v)
			}
		})
	}
}

// Attack: a requester names another requester's record of the same tenant.
// Every answer is the missing id's 404, whatever the precondition or body, so
// none tells that the record exists.
// covers: listRecordTransitions 404
// covers: transitionRecord 404
func TestTransitionsOfAnotherRequestersRecordAreNotFound(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "in_progress")
	missing := uuid.NewString()
	want := e.listTransitionsRaw(t, "lookalike-a", missing, "")
	if got := e.listTransitionsRaw(t, "lookalike-a", id, ""); got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() {
		t.Errorf("GET = %d %s; a missing id = %d %s", got.Code, got.Body, want.Code, want.Body)
	}
	for name, c := range map[string]struct{ ifMatch, body string }{
		"a legal move":     {etag1(v), `{"to": "cancelled"}`},
		"with a comment":   {etag1(v), `{"to": "cancelled", "comment": "x"}`},
		"no If-Match":      {"", `{"to": "cancelled"}`},
		"stale":            {etag1(v + 7), `{"to": "cancelled"}`},
		"an unknown field": {etag1(v), `{"to": "cancelled", "priority": 1}`},
		"no such state":    {etag1(v), `{"to": "ghost"}`},
	} {
		got, want := e.transition(t, "lookalike-a", id, c.ifMatch, c.body), e.transition(t, "lookalike-a", missing, c.ifMatch, c.body)
		if got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() || got.Header().Get("ETag") != "" {
			t.Errorf("%s: %d %s; a missing id = %d %s", name, got.Code, got.Body, want.Code, want.Body)
		}
	}
}
