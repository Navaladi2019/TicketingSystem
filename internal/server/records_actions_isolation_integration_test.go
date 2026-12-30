//go:build integration

// Adversarial isolation tests of runRecordAction (TICK-1646), from the
// security review of PR #1577: a stored answer belongs to one caller, and no
// answer depends on what a hidden field holds.

package server_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
)

// The same key, path and body from someone else is their own request: a
// stored 200 never reaches another person or another tenant.
//
// covers: runRecordAction 200 404 412
func TestActionReplayBelongsToItsCaller(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	req := arReq{id: r.ID, action: "rename", key: "ar-shared-key", body: `{"inputs": {"text": "scanner"}}`}
	e.ran(t, req)

	// A colleague who may run it too: their run is stale, not a replay.
	colleague := req
	colleague.token = "lookalike-a"
	e.refused(t, "a colleague with the same key", colleague, http.StatusPreconditionFailed, "version_conflict")

	// Tenant B: exactly what an unknown record answers, first and again.
	theirs := req
	theirs.token = "admin-b"
	got := arSame(t, e.refused(t, "tenant B with the same key", theirs, http.StatusNotFound, "not_found"))
	theirs.id, theirs.key = uuid.NewString(), "ar-shared-key-2"
	if want := arSame(t, e.refused(t, "tenant B, unknown record", theirs, http.StatusNotFound, "not_found")); got != want {
		t.Errorf("tenant B can tell A's record from an unknown one:\n%s\n%s", got, want)
	}

	// Neither try took the key away from the caller who holds it.
	if w := e.send(t, req); w.Code != http.StatusOK {
		t.Errorf("the caller's own replay = %d %s", w.Code, w.Body)
	}
}

// A caller who may write a field but not read it learns nothing by guessing:
// an action that sets the value the field already holds answers as one that
// changes it. And with inputs that are refused, the answer is the same
// whatever a hidden criterion field holds.
//
// covers: runRecordAction 200 422
func TestActionAnswersDoNotDependOnAHiddenValue(t *testing.T) {
	e := newAREnv(t)
	open := e.hidden("cost")
	open.Write = authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID}}
	e.masks(t, open, e.hidden("legal_hold"))

	for name, stored := range map[string]string{"right guess": "5", "wrong guess": "6"} {
		r := e.job(t, "")
		if w := e.patch(t, "lookalike-a", "job", r.ID, `W/"1"`, `{"data": {"cost": `+stored+`}}`); w.Code != http.StatusOK {
			t.Fatalf("patch = %d %s", w.Code, w.Body)
		}
		if got := e.ran(t, arReq{id: r.ID, action: "price", ifMatch: `W/"2"`, body: `{"inputs": {"cost": 5}}`}); got.Version != 3 {
			t.Errorf("%s: version %d, want 3", name, got.Version)
		}
	}

	first := ""
	for _, hold := range []string{"", `, "legal_hold": true`, `, "legal_hold": false`} {
		e.keys++
		r := e.mustCreateRec(t, "lookalike-a", "job", "ar-hold-"+uuid.NewString(), `{"short_description": "x"`+hold+`}`)
		got := arSame(t, e.refused(t, "unknown input"+hold, arReq{id: r.ID, action: "no_hold", body: `{"inputs": {"zz": 1}}`},
			http.StatusUnprocessableEntity, "action_inputs_invalid", "/inputs/zz unknown_input"))
		if first == "" {
			first = got
		}
		if got != first {
			t.Errorf("the refusal depends on the hidden field:\n%s\n%s", got, first)
		}
	}
}
