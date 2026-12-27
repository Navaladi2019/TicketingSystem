//go:build integration

// TICK-1724 (S72 P17-17b; ADR-017-E4 E4-1), CI-X29: a guest sees only the
// ticket they raised, through the real session check, handler and PostgreSQL.
// They insert the rows nava-portal writes when a guest starts.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
)

// guestFloorSettings is portalOn with guests on and type ticket exposed as well.
const guestFloorSettings = `{"enabled": true, "methods": {"email": true, "guest": true}, "types": {
	"portal": {"read": ["short_description", "state", "requester"], "write": ["short_description"]},
	"ticket": {"read": ["short_description", "state", "requester"], "write": ["short_description"]}}}`

type guestFloorEnv struct {
	*sessionEnv
	guest outsideSession
}

// newGuestFloorEnv is newSessionEnv with a guest signed in at tenant A. sa is a
// customer of the same tenant.
func newGuestFloorEnv(t *testing.T) *guestFloorEnv {
	t.Helper()
	e := &guestFloorEnv{sessionEnv: newSessionEnv(t)}
	e.setExternalAccess(t, guestFloorSettings)
	e.guest = outsideSession{principal: uuid.New(), identity: uuid.New()}
	e.superExec(t, `INSERT INTO principals (tenant_id, id, kind, enabled, synced_at) VALUES ($1, $2, 'external', true, now())`, e.a.id, e.guest.principal)
	e.superExec(t, `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, state)
		VALUES ($1, $2, $3, 'guest', $4, 'unused')`, e.a.id, e.guest.identity, e.guest.principal, "code-hash-"+e.guest.identity.String())
	e.signGuestIn(t)
	return e
}

// signGuestIn gives the guest a new session.
func (e *guestFloorEnv) signGuestIn(t *testing.T) {
	t.Helper()
	value, tok, err := e.key.New(e.a.id)
	if err != nil {
		t.Fatal(err)
	}
	e.guest.cookie, e.guest.hash = value, tok.TokenHash
	e.superExec(t, `INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at)
		VALUES ($1, $2, $3, now() + interval '168 hours', now())`, e.a.id, e.guest.hash[:], e.guest.identity)
}

// outsideRules publishes rules on both exposed types, after the staff's own.
func (e *guestFloorEnv) outsideRules(t *testing.T, rules ...authz.Rule) {
	t.Helper()
	for _, key := range []string{"portal", "ticket"} {
		e.publishACL(t, e.a.id, key, append([]authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID)}, rules...)...)
	}
}

func guestOps() []string { return []string{authz.OpRead, authz.OpWrite} }

// everyoneRule has no condition for the outside users of e, so it comes down
// to the floor alone.
func (e *guestFloorEnv) everyoneRule() authz.Rule {
	return authz.Rule{ID: "everyone", Ops: guestOps(), Who: authz.Subject{Users: []uuid.UUID{e.guest.principal, e.sa.principal}}}
}

func requesterRule() authz.Rule {
	return authz.Rule{ID: "requester", Ops: guestOps(), Who: authz.Subject{Requester: true}}
}

func (e *guestFloorEnv) as(t *testing.T, who outsideSession, method, path, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	q := portalReq{method: method, path: path, cookie: who.cookie, ifMatch: ifMatch, body: body}
	if method != http.MethodGet {
		q.idemKey = uuid.NewString()
	}
	return e.send(t, q)
}

// raise is who's own create through the API.
func (e *guestFloorEnv) raise(t *testing.T, who outsideSession) recBody {
	t.Helper()
	w := e.as(t, who, http.MethodPost, "/api/v1/records/portal", "", `{"data": {"short_description": "mine"}}`)
	var rec recBody
	if err := json.Unmarshal(w.Body.Bytes(), &rec); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("the outside user's own create = %d %s", w.Code, w.Body)
	}
	return rec
}

// staffRaise is a ticket staff raise in who's name.
func (e *guestFloorEnv) staffRaise(t *testing.T, typ string, who outsideSession) recBody {
	t.Helper()
	return e.mustCreateRec(t, "user-a", typ, uuid.NewString(), fmt.Sprintf(`{"short_description": "staff's", "requester": %q}`, who.principal))
}

// wantList checks who's list of typ and its count.
func (e *guestFloorEnv) wantList(t *testing.T, what string, who outsideSession, typ string, want ...string) {
	t.Helper()
	w := e.as(t, who, http.MethodGet, "/api/v1/records/"+typ, "", "")
	var page struct {
		Total *int `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK || page.Total == nil {
		t.Fatalf("%s: list %s = %d %s", what, typ, w.Code, w.Body)
	}
	got := slices.Sorted(slices.Values(recordIDs(t, w)))
	if slices.Sort(want); !slices.Equal(got, want) || *page.Total != len(want) {
		t.Errorf("%s: list %s = %v, total %d; want %v", what, typ, got, *page.Total, want)
	}
}

func (e *guestFloorEnv) decision(t *testing.T, typ, id string, who outsideSession) string {
	t.Helper()
	w := e.explain(t, "admin-a", typ, id, who.principal.String())
	if w.Code != http.StatusOK {
		t.Fatalf("explain = %d %s", w.Code, w.Body)
	}
	return decodeExplanation(t, w).Decision
}

// CI-X29: staff name the guest on more tickets, of the same type and of
// another exposed one. The guest still has the one they raised, and nothing
// that asks about the others is answered or written.
//
// covers: createRecord 201
// covers: listRecords 200
// covers: getRecord 200 404
// covers: listRecordComments 200 404
// covers: addRecordComment 201 404
// covers: getRecordHistory 200 404
// covers: listRecordTransitions 200 404
// covers: transitionRecord 404
func TestGuestSeesOnlyTheTicketTheyRaised(t *testing.T) {
	e := newGuestFloorEnv(t)
	e.outsideRules(t, requesterRule(), e.everyoneRule())
	// The portal offers a type to raise a ticket in only when ops has create.
	rec := e.as(t, e.guest, http.MethodGet, "/api/v1/entity-types/portal/capabilities", "", "")
	var caps struct {
		Ops []string `json:"ops"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &caps); err != nil || rec.Code != http.StatusOK || !slices.Contains(caps.Ops, "create") {
		t.Errorf("the guest's capabilities = %d %s, %v; want create in ops", rec.Code, rec.Body, err)
	}
	a := e.raise(t, e.guest)
	var requester, creator uuid.UUID
	if err := e.super.QueryRow(t.Context(), "SELECT requester_id, created_by FROM records WHERE tenant_id = $1 AND id = $2", e.a.id, a.ID).Scan(&requester, &creator); err != nil ||
		requester != e.guest.principal || creator != e.guest.principal {
		t.Fatalf("the guest's ticket: requester %s, creator %s, %v; want the guest twice", requester, creator, err)
	}
	written := func(id string) (n int) {
		t.Helper()
		if err := e.super.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM comments WHERE tenant_id = $1 AND record_id = $2)
			+ (SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND subject_id = $2)
			+ (SELECT sum(version) FROM records WHERE tenant_id = $1 AND id = $2)`, e.a.id, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, typ := range []string{"portal", "ticket"} {
		b := e.staffRaise(t, typ, e.guest)
		link := fmt.Sprintf(`{"target_entity": %q, "target_id": %q, "link_type": "relates_to"}`, typ, b.ID)
		if w := e.addLink(t, "admin-a", "portal", a.ID, "", link); w.Code != http.StatusCreated {
			t.Fatalf("staff link = %d %s", w.Code, w.Body)
		}
		before := written(b.ID)
		base := "/api/v1/records/" + typ + "/" + b.ID
		for _, q := range []struct{ method, path, ifMatch, body string }{
			{http.MethodGet, base, "", ""},
			{http.MethodGet, base + "/comments", "", ""},
			{http.MethodGet, base + "/history", "", ""},
			{http.MethodGet, base + "/transitions", "", ""},
			{http.MethodPost, base + "/comments", "", `{"visibility": "public", "body": "x"}`},
			{http.MethodPost, base + "/transitions", `W/"1"`, `{"to": "closed", "comment": "x"}`},
		} {
			if w := e.as(t, e.guest, q.method, q.path, q.ifMatch, q.body); w.Code != http.StatusNotFound {
				t.Errorf("%s %s = %d %s, want 404", q.method, strings.Replace(q.path, b.ID, "B", 1), w.Code, w.Body)
			}
		}
		if n := written(b.ID); n != before {
			t.Errorf("%s: the refused requests wrote: %d -> %d", typ, before, n)
		}
		// The linked ticket leaves no trace in the guest's own.
		for _, suffix := range []string{"", "/comments", "/history", "/transitions"} {
			w := e.as(t, e.guest, http.MethodGet, "/api/v1/records/portal/"+a.ID+suffix, "", "")
			if w.Code != http.StatusOK {
				t.Errorf("the guest's own %q = %d %s, want 200", suffix, w.Code, w.Body)
			}
			if strings.Contains(w.Body.String(), b.ID) || strings.Contains(w.Body.String(), b.Number) || strings.Contains(w.Body.String(), `"record_link"`) {
				t.Errorf("the guest's own %q shows the linked ticket: %s", suffix, w.Body)
			}
		}
	}
	e.wantList(t, "guest", e.guest, "portal", a.ID)
	e.wantList(t, "guest", e.guest, "ticket")
	if w := e.as(t, e.guest, http.MethodPost, "/api/v1/records/portal/"+a.ID+"/comments", "", `{"visibility": "public", "body": "thanks"}`); w.Code != http.StatusCreated {
		t.Errorf("the guest's comment on their own ticket = %d %s, want 201", w.Code, w.Body)
	}
}

// CI-X29, both orders: a list's rules are ORed behind the floor, so a rule
// that comes down to the floor alone must not let the others open B. The list,
// its count, opening B and the explainer all agree. A customer in the same
// place has both tickets.
//
// covers: listRecords 200
// covers: getRecord 200 404
// covers: explainAccess 200
func TestGuestFloorHoldsForEveryRuleOrder(t *testing.T) {
	e := newGuestFloorEnv(t)
	open := e.everyoneRule()
	open.ID, open.Where = "open", []authz.Cond{{Column: "state", Op: authz.CondIn, Values: []string{"new"}}}
	e.outsideRules(t, e.everyoneRule())
	type pair struct {
		who  outsideSession
		a, b string
	}
	guest := pair{e.guest, e.raise(t, e.guest).ID, e.staffRaise(t, "portal", e.guest).ID}
	customer := pair{e.sa, e.raise(t, e.sa).ID, e.staffRaise(t, "portal", e.sa).ID}
	for name, rules := range map[string][]authz.Rule{
		"requester, everyone": {requesterRule(), e.everyoneRule()},
		"everyone, requester": {e.everyoneRule(), requesterRule()},
		"open, everyone":      {open, e.everyoneRule()},
		"everyone, open":      {e.everyoneRule(), open},
		"open, requester":     {open, requesterRule()},
	} {
		e.outsideRules(t, rules...)
		e.wantList(t, name+", guest", guest.who, "portal", guest.a)
		e.wantList(t, name+", customer", customer.who, "portal", customer.a, customer.b)
		for _, c := range []struct {
			what   string
			who    outsideSession
			id     string
			status int
			decide string
		}{
			{"guest's own", guest.who, guest.a, http.StatusOK, "allow"},
			{"guest named by staff", guest.who, guest.b, http.StatusNotFound, "deny"},
			{"customer's own", customer.who, customer.a, http.StatusOK, "allow"},
			{"customer named by staff", customer.who, customer.b, http.StatusOK, "allow"},
		} {
			if w := e.as(t, c.who, http.MethodGet, "/api/v1/records/portal/"+c.id, "", ""); w.Code != c.status {
				t.Errorf("%s, %s: open = %d %s, want %d", name, c.what, w.Code, w.Body, c.status)
			}
			if got := e.decision(t, "portal", c.id, c.who); got != c.decide {
				t.Errorf("%s, %s: explained as %s, want %s", name, c.what, got, c.decide)
			}
		}
	}
}

// Staff who make someone else the requester take the ticket away from the
// guest, though the guest raised it: the rules deny it, and the guest's session
// ends (ADR-017-E2 E2-4). Giving it back brings it back.
//
// covers: patchRecord 200
// covers: listRecords 200 401
// covers: explainAccess 200
func TestGuestLosesATicketGivenToSomeoneElse(t *testing.T) {
	e := newGuestFloorEnv(t)
	e.outsideRules(t, requesterRule(), e.everyoneRule())
	a := e.raise(t, e.guest)
	give := func(version int, to outsideSession) {
		t.Helper()
		if w := e.patch(t, "user-a", "portal", a.ID, fmt.Sprintf(`W/"%d"`, version), fmt.Sprintf(`{"data": {"requester": %q}}`, to.principal)); w.Code != http.StatusOK {
			t.Fatalf("staff change the requester = %d %s", w.Code, w.Body)
		}
	}
	give(1, e.sa)
	if got := e.decision(t, "portal", a.ID, e.guest); got != "deny" {
		t.Errorf("given away: explained as %s, want deny", got)
	}
	if w := e.as(t, e.guest, http.MethodGet, "/api/v1/records/portal", "", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("given away: the guest's list = %d %s, want 401", w.Code, w.Body)
	}
	give(2, e.guest)
	if got := e.decision(t, "portal", a.ID, e.guest); got != "allow" {
		t.Errorf("given back: explained as %s, want allow", got)
	}
	e.signGuestIn(t)
	e.wantList(t, "given back", e.guest, "portal", a.ID)
}
