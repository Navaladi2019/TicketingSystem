//go:build integration

// TICK-1399 (S50), Security: the story's parts taken together, with the
// default incident rules. Whatever a requester sends, a transition changes
// their own ticket's state and adds their public comment, and nothing else.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/google/uuid"
)

// storedRow is the whole stored record as JSON, read past RLS.
func (e *etEnv) storedRow(t *testing.T, id string) map[string]any {
	t.Helper()
	var b []byte
	if err := e.super.QueryRow(t.Context(), "SELECT to_jsonb(r) FROM records r WHERE tenant_id = $1 AND id = $2", e.a.id, id).Scan(&b); err != nil {
		t.Fatal(err)
	}
	var row map[string]any
	if err := json.Unmarshal(b, &row); err != nil {
		t.Fatal(err)
	}
	return row
}

// Attack: a requester reopens, then uses the in-progress ticket as a way to
// write anything else: fields, links, work notes, a state no rule grants.
// covers: transitionRecord 200 403
func TestTransitionGivesARequesterNothingButTheMove(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "resolved")
	target := e.mustCreateRec(t, "user-a", "incident", "atk-target", `{"short_description": "mine too"}`)
	before := e.storedRow(t, id)
	if rec := e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress", "comment": "again"}`); rec.Code != http.StatusOK {
		t.Fatalf("reopen = %d: %s", rec.Code, rec.Body)
	}
	v++
	// Every stored column but these three is as it was.
	after := e.storedRow(t, id)
	if after["state"] != "in_progress" {
		t.Errorf("state = %v", after["state"])
	}
	moved := map[string]bool{"state": true, "version": true, "updated_at": true}
	for col, want := range before {
		// The causation id is the write's own (I9).
		if !moved[col] && col != "causation_origin_id" && !reflect.DeepEqual(after[col], want) {
			t.Errorf("the move changed %s: %v -> %v", col, want, after[col])
		}
	}
	for _, body := range []string{
		`{"state": "resolved"}`, `{"state": "cancelled"}`, `{"data": {"priority": 1}}`, `{"data": {"short_description": "x"}}`,
		`{"data": {"requester": "` + e.a.lookalike.PrincipalID.String() + `"}}`, `{"data": {"assignee": "` + e.a.user.PrincipalID.String() + `"}}`,
	} {
		nfProblem(t, e.patch(t, "user-a", "incident", id, etag1(v), body), http.StatusForbidden, "forbidden")
	}
	path := "/api/v1/records/incident/" + id
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"work note": e.do(t, http.MethodPost, path+"/comments", "user-a", "atk-note", `{"visibility": "internal", "body": "x"}`),
		"link":      e.do(t, http.MethodPost, path+"/links", "user-a", "atk-link", fmt.Sprintf(`{"target_entity": "incident", "target_id": %q, "link_type": "relates_to"}`, target.ID)),
	} {
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d: %s; want 403", name, rec.Code, rec.Body)
		}
	}
	nfProblem(t, e.transition(t, "user-a", id, etag1(v), `{"to": "resolved"}`), http.StatusForbidden, "forbidden")
	if got := e.storedRow(t, id); !reflect.DeepEqual(got, after) {
		t.Errorf("a refused request changed the record: %v -> %v", after, got)
	}
	// Cancelled is final for the requester.
	if rec := e.transition(t, "user-a", id, etag1(v), `{"to": "cancelled"}`); rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d: %s", rec.Code, rec.Body)
	}
	if got := e.listTransitions(t, "user-a", id, ""); len(got) != 0 {
		t.Errorf("a cancelled ticket offers %v", got)
	}
	nfProblem(t, e.transition(t, "user-a", id, etag1(v+1), `{"to": "in_progress"}`), http.StatusForbidden, "forbidden")
}

// Attack: tenant B's admin and requester hold tenant A's real id and version.
// Every answer is an unknown id's 404 and tenant A's row and comments do not
// move, replayed key included.
// covers: listRecordTransitions 404
// covers: transitionRecord 404
func TestTransitionsFromAnotherTenantChangeNothing(t *testing.T) {
	e := newTransitionEnv(t)
	for state, moves := range map[string][]string{"new": {"cancelled"}, "in_progress": {"cancelled"}, "resolved": {"in_progress"}} {
		id, v := e.incidentAt(t, "user-a", state)
		before := e.storedRow(t, id)
		for _, tok := range []string{"admin-b", "user-b"} {
			missing := uuid.NewString()
			got, want := e.listTransitionsRaw(t, tok, id, ""), e.listTransitionsRaw(t, tok, missing, "")
			if got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() {
				t.Errorf("%s GET %s = %d %s", tok, state, got.Code, got.Body)
			}
			for _, to := range moves {
				for _, ifMatch := range []string{etag1(v), etag1(v + 9), ""} {
					body := `{"to": "` + to + `", "comment": "from b"}`
					got, want := e.transition(t, tok, id, ifMatch, body), e.transition(t, tok, missing, ifMatch, body)
					if got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() || got.Header().Get("ETag") != "" {
						t.Errorf("%s POST %s from %s If-Match %q = %d %s", tok, to, state, ifMatch, got.Code, got.Body)
					}
				}
			}
		}
		if after := e.storedRow(t, id); !reflect.DeepEqual(after, before) {
			t.Errorf("tenant B changed tenant A's record: %v -> %v", before, after)
		}
		var n int
		if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM comments WHERE record_id = $1", id).Scan(&n); err != nil || n != 0 {
			t.Errorf("comments = %d, %v", n, err)
		}
	}
	// Tenant A's stored answer is not tenant B's: the key is the tenant's.
	id, v := e.incidentAt(t, "user-a", "resolved")
	body := `{"to": "in_progress"}`
	if rec := e.transitionKeyed(t, "user-a", id, etag1(v), "atk-shared-key", body); rec.Code != http.StatusOK {
		t.Fatalf("reopen = %d: %s", rec.Code, rec.Body)
	}
	for _, tok := range []string{"user-b", "lookalike-a"} {
		if rec := e.transitionKeyed(t, tok, id, etag1(v), "atk-shared-key", body); rec.Code != http.StatusNotFound {
			t.Errorf("%s replays user-a's key = %d: %s; want 404", tok, rec.Code, rec.Body)
		}
	}
}
