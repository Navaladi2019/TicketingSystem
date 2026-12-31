//go:build integration

// TICK-1726 (S72 P17-17d; ADR-017-E1 E1-5, ADR-017-E2 E2-2, ADR-017-E4 E4-4):
// staff replace and cancel a guest's code, and a person with an account claims
// the ticket it opens. nava-portal's real handler looks the code up and
// nava-core's real handler does the rest, on one PostgreSQL.

package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// staffCode is one call of an operation of staff: suffix is "" for replace and
// "/revoke" for cancel.
func (e *guestEnv) staffCode(t *testing.T, token, id, suffix, key string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPost, "/api/v1/records/portal/"+id+"/guest-code"+suffix, token, key, "")
}

func (e *guestEnv) replace(t *testing.T, id string) string {
	t.Helper()
	return newCode(t, e.staffCode(t, "user-a", id, "", uuid.NewString()))
}

func newCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusCreated || len(got) != 1 || len(got["code"]) != 12 {
		t.Fatalf("replace = %d %s, want 201 and a code of 12 characters", w.Code, w.Body)
	}
	return got["code"]
}

// claimFrom claims with an own network, so that no test meets the limit of
// one network by accident.
func (e *guestEnv) claimFrom(t *testing.T, ip string, s outsideSession, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.send(t, portalReq{method: http.MethodPost, path: "/api/v1/guest-tickets:claim", cookie: s.cookie, idemKey: key, body: body, ip: ip})
}

func (e *guestEnv) claim(t *testing.T, s outsideSession, code string) *httptest.ResponseRecorder {
	t.Helper()
	e.ip++
	return e.claimFrom(t, fmt.Sprintf("198.19.%d.%d", e.ip/250, e.ip%250), s, uuid.NewString(), fmt.Sprintf(`{"code": %q}`, code))
}

// person adds a customer of A who signed in with an emailed code.
func (e *guestEnv) person(t *testing.T, email string) outsideSession {
	t.Helper()
	id := uuid.New()
	e.superExec(t, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES ($1, $2, 'external', NULL, $3, true, now())`, e.a.id, id, email)
	return e.signIn(t, e.a.id, id, nil)
}

type codeEntry struct {
	action, source, diff string
	actor                uuid.UUID
}

// personEntries are the audit entries about a person, oldest first.
func (e *guestEnv) personEntries(t *testing.T, person uuid.UUID) []codeEntry {
	t.Helper()
	rows, err := e.super.Query(t.Context(), `SELECT action, source, diff::text, actor_principal_id FROM audit_log
		WHERE tenant_id = $1 AND subject_type = 'external_user' AND subject_id = $2 ORDER BY seq NULLS LAST, id`, e.a.id, person)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c codeEntry, err error) {
		return c, r.Scan(&c.action, &c.source, &c.diff, &c.actor)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *guestEnv) recordEntries(t *testing.T, id string) int {
	t.Helper()
	return scalarOf[int](t, e, "SELECT count(*)::int FROM audit_log WHERE subject_type = 'record' AND subject_id = $1", id)
}

func (e *guestEnv) requester(t *testing.T, id string) uuid.UUID {
	t.Helper()
	return scalarOf[uuid.UUID](t, e, "SELECT requester_id FROM records WHERE id = $1", id)
}

// setTicket puts the ticket in a state it reached ago, without an entry.
func (e *guestEnv) setTicket(t *testing.T, id, state, ago string) {
	t.Helper()
	e.noTriggers(t, func() {
		e.superExec(t, "UPDATE records SET state = $2, updated_at = now() - $3::text::interval WHERE id = $1", id, state, ago)
	})
}

// unwritten fails when f writes any row of a tenant's.
func (e *guestEnv) unwritten(t *testing.T, what string, f func()) {
	t.Helper()
	count := func() string {
		return fmt.Sprint(e.tenantWrites(t)) + scalarOf[string](t, e, `SELECT concat_ws(' ', (SELECT string_agg(subject || state, ',' ORDER BY id) FROM external_identity),
			(SELECT count(*) FROM external_session), (SELECT string_agg(version::text || requester_id, ',' ORDER BY id) FROM records))`)
	}
	before := count()
	f()
	if after := count(); after != before {
		t.Errorf("%s wrote:\nbefore %s\nafter  %s", what, before, after)
	}
}

// CI-X18, CI-X22: after a replace or a cancel the old code and every session
// of the guest are dead, and only a replace gives a code that works. One
// entry each, naming the staff user.
//
// covers: reissueGuestCode 201
// covers: revokeGuestCode 204
func TestStaffReplaceAndCancelAGuestCode(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	rec := e.mustRaise(t, g.outsideSession, "rc")
	ticketEntries := e.recordEntries(t, rec.ID)
	second := e.comeBack(t, g.code)

	code := e.replace(t, rec.ID)
	for name, s := range map[string]outsideSession{"the first session": g.outsideSession, "the second session": second} {
		e.wantSession(t, s, name+" after a replace", http.StatusUnauthorized)
	}
	if w := e.lookup(t, portalHostA, g.code); w.Code != http.StatusUnauthorized {
		t.Errorf("the old code = %d %s, want 401", w.Code, w.Body)
	}
	third := e.comeBack(t, code)
	if third.principal != g.principal {
		t.Errorf("the new code opened %s, want the same guest %s", third.principal, g.principal)
	}
	e.wantSession(t, third, "a session of the new code", http.StatusOK)

	w := e.staffCode(t, "user-a", rec.ID, "/revoke", "rc-cancel")
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("cancel = %d %s, want 204 and no body", w.Code, w.Body)
	}
	e.wantSession(t, third, "a session after a cancel", http.StatusUnauthorized)
	if w := e.lookup(t, portalHostA, code); w.Code != http.StatusUnauthorized {
		t.Errorf("the cancelled code = %d %s, want 401", w.Code, w.Body)
	}
	if s := e.state(t, g); s != "active" {
		t.Errorf("identity is %s after a cancel, want active", s)
	}
	if again := e.staffCode(t, "user-a", rec.ID, "/revoke", "rc-cancel"); again.Code != http.StatusNoContent {
		t.Errorf("the cancel again = %d %s, want 204", again.Code, again.Body)
	}
	e.wantSession(t, e.comeBack(t, e.replace(t, rec.ID)), "a session of a code given after a cancel", http.StatusOK)

	got := e.personEntries(t, g.principal)
	if len(got) < 3 {
		t.Fatalf("entries = %+v, want three of staff", got)
	}
	for i, want := range []string{"replaced", "revoked", "replaced"} {
		c := got[len(got)-3+i]
		if c.action != "update" || c.source != "user" || c.actor != e.a.user.PrincipalID || !strings.Contains(c.diff, "guest_code") || !strings.Contains(c.diff, want) {
			t.Errorf("entry %d = %+v, want guest_code %s by the staff user", i, c, want)
		}
	}
	if n := e.recordEntries(t, rec.ID); n != ticketEntries {
		t.Errorf("the ticket has %d entries, want still %d", n, ticketEntries)
	}
}

// A replay of a replace never shows the code: it is 409 code_already_issued,
// writes nothing and leaves the code working. No code and no hash of one is in
// a stored answer, an entry or a log line (CI-X18, CI-X22).
//
// covers: reissueGuestCode 409
func TestAReplacedCodeIsShownOnce(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	rec := e.mustRaise(t, g.outsideSession, "once")
	code := newCode(t, e.staffCode(t, "user-a", rec.ID, "", "once-r"))
	e.unwritten(t, "a replay", func() {
		wantProblem(t, e.staffCode(t, "user-a", rec.ID, "", "once-r"), http.StatusConflict, problem.CodeAlreadyIssued)
	})
	back := e.comeBack(t, code)
	claimed := e.claim(t, e.sa, code)
	if claimed.Code != http.StatusOK {
		t.Fatalf("claim = %d %s", claimed.Code, claimed.Body)
	}
	for _, secret := range []string{g.code, code, e.codes.Subject(e.a.id, g.code), e.codes.Subject(e.a.id, code), back.cookie} {
		for _, table := range []string{"audit_log", "records", "outbox"} {
			if n := scalarOf[int](t, e, "SELECT count(*)::int FROM "+table+" x WHERE strpos(x::text, $1) > 0", secret); n != 0 {
				t.Errorf("%d rows of %s hold a secret", n, table)
			}
		}
		if n := scalarOf[int](t, e, "SELECT count(*)::int FROM idempotency_keys x WHERE strpos(x::text, $1) > 0 OR position(convert_to($1, 'UTF8') IN coalesce(response_body, '')) > 0", secret); n != 0 {
			t.Errorf("%d stored answers hold a secret", n)
		}
		if strings.Contains(e.logs.String(), secret) || strings.Contains(e.portalLogs.String(), secret) {
			t.Error("a log line holds a secret")
		}
	}
}

// Who may change a code, and of which ticket. Nothing refused writes a row.
//
// covers: reissueGuestCode 400 401 403 404 409 429
// covers: revokeGuestCode 400 401 403 404 409 429
func TestStaffGuestCodeRefusals(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	rec := e.mustRaise(t, g.outsideSession, "ref")
	staffs := e.mustCreateRec(t, "user-a", "portal", "ref-staff", `{"short_description": "staff's"}`)
	naming := e.mustCreateRec(t, "user-a", "portal", "ref-naming", fmt.Sprintf(`{"short_description": "for the guest", "requester": %q}`, g.principal))
	customers := decodeRec(t, e.send(t, portalReq{method: http.MethodPost, path: "/api/v1/records/portal", cookie: e.sa.cookie, idemKey: "ref-c", body: aTicket}))
	inB := e.mustCreateRec(t, "user-b", "incident", "ref-b", `{"short_description": "b"}`)

	for _, suffix := range []string{"", "/revoke"} {
		path := "/api/v1/records/portal/" + rec.ID + "/guest-code" + suffix
		for name, c := range map[string]struct {
			send   func() *httptest.ResponseRecorder
			status int
			code   problem.Code
		}{
			"no key":           {func() *httptest.ResponseRecorder { return e.do(t, http.MethodPost, path, "user-a", "", "") }, 400, problem.ValidationFailed},
			"no token":         {func() *httptest.ResponseRecorder { return e.do(t, http.MethodPost, path, "", uuid.NewString(), "") }, 401, problem.InvalidToken},
			"another tenant's": {func() *httptest.ResponseRecorder { return e.staffCode(t, "user-b", rec.ID, suffix, uuid.NewString()) }, 404, problem.NotFound},
			"B's ticket":       {func() *httptest.ResponseRecorder { return e.staffCode(t, "user-a", inB.ID, suffix, uuid.NewString()) }, 404, problem.NotFound},
			"no ticket": {func() *httptest.ResponseRecorder {
				return e.staffCode(t, "user-a", uuid.NewString(), suffix, uuid.NewString())
			}, 404, problem.NotFound},
			"no uuid": {func() *httptest.ResponseRecorder { return e.staffCode(t, "user-a", "x", suffix, uuid.NewString()) }, 404, problem.NotFound},
			"another type": {func() *httptest.ResponseRecorder {
				return e.do(t, http.MethodPost, strings.Replace(path, "/portal/", "/ticket/", 1), "user-a", uuid.NewString(), "")
			}, 404, problem.NotFound},
			"no such type": {func() *httptest.ResponseRecorder {
				return e.do(t, http.MethodPost, strings.Replace(path, "/portal/", "/nope/", 1), "user-a", uuid.NewString(), "")
			}, 404, problem.NotFound},
			"staff's ticket": {func() *httptest.ResponseRecorder {
				return e.staffCode(t, "user-a", staffs.ID, suffix, uuid.NewString())
			}, 409, problem.NotAGuestTicket},
			"names the guest": {func() *httptest.ResponseRecorder {
				return e.staffCode(t, "user-a", naming.ID, suffix, uuid.NewString())
			}, 409, problem.NotAGuestTicket},
			"a customer's": {func() *httptest.ResponseRecorder {
				return e.staffCode(t, "user-a", customers.ID, suffix, uuid.NewString())
			}, 409, problem.NotAGuestTicket},
			"the guest asks": {func() *httptest.ResponseRecorder {
				return e.send(t, portalReq{method: http.MethodPost, path: path, cookie: g.cookie, idemKey: uuid.NewString()})
			}, 403, problem.ExternalNotAllowed},
			"the customer asks": {func() *httptest.ResponseRecorder {
				return e.send(t, portalReq{method: http.MethodPost, path: path, cookie: e.sa.cookie, idemKey: uuid.NewString()})
			}, 403, problem.ExternalNotAllowed},
		} {
			t.Run(strings.TrimPrefix(suffix+" "+name, "/"), func(t *testing.T) { wantProblem(t, c.send(), c.status, c.code) })
		}
	}
	e.wantSession(t, g.outsideSession, "the guest after every refusal", http.StatusOK)
	e.comeBack(t, g.code)

	// CI-X18: a user who may write another ticket but only read this one.
	e.publishACL(t, e.a.id, "portal", acltest.AllowUsers(e.a.admin.PrincipalID),
		authz.Rule{ID: "reads", Ops: []string{authz.OpRead}, Who: authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}},
		authz.Rule{ID: "own", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Requester: true}})
	mine := e.mustCreateRec(t, "admin-a", "portal", "ref-mine", fmt.Sprintf(`{"short_description": "user's", "requester": %q}`, e.a.user.PrincipalID))
	for _, suffix := range []string{"", "/revoke"} {
		wantProblem(t, e.staffCode(t, "user-a", rec.ID, suffix, uuid.NewString()), http.StatusForbidden, problem.Forbidden)
		wantProblem(t, e.staffCode(t, "user-a", mine.ID, suffix, uuid.NewString()), http.StatusConflict, problem.NotAGuestTicket)
	}
	e.comeBack(t, g.code)
	// Any write rule that matches is enough, whatever fields it names.
	e.publishACL(t, e.a.id, "portal", acltest.AllowUsers(e.a.admin.PrincipalID),
		authz.Rule{ID: "one field", Ops: []string{authz.OpRead, authz.OpWrite}, Fields: []string{"description"}, Who: authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}},
		authz.Rule{ID: "own", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Requester: true}})
	e.replace(t, rec.ID)

	e.lim.reset(false)
	defer e.lim.reset(true)
	for _, suffix := range []string{"", "/revoke"} {
		wantProblem(t, e.staffCode(t, "user-a", rec.ID, suffix, uuid.NewString()), http.StatusTooManyRequests, problem.RateLimited)
	}
}

// CI-X23: a ticket in a final state for 31 days is closed for its code. It
// can't be claimed or get a new code, but a leaked code can still be
// cancelled. 29 days, or a way out of the state, is fine.
//
// covers: reissueGuestCode 409
// covers: claimGuestTicket 404
func TestGuestCodeOfAnOldTicket(t *testing.T) {
	e := newGuestEnv(t)
	for name, c := range map[string]struct {
		state, ago string
		live       bool
	}{
		"final for 31 days":   {"closed", "31 days", false},
		"final for 29 days":   {"closed", "29 days", true},
		"a way out, 31 days":  {"new", "31 days", true},
		"a way out, just now": {"new", "0", true},
	} {
		t.Run(name, func(t *testing.T) {
			g := e.start(t, portalHostA)
			rec := e.mustRaise(t, g.outsideSession, uuid.NewString())
			e.setTicket(t, rec.ID, c.state, c.ago)
			if !c.live {
				e.unwritten(t, "a refused claim", func() { wantProblem(t, e.claim(t, e.sa, g.code), http.StatusNotFound, problem.NotFound) })
				wantProblem(t, e.staffCode(t, "user-a", rec.ID, "", uuid.NewString()), http.StatusConflict, problem.GuestTicketClosed)
				if w := e.lookup(t, portalHostA, g.code); w.Code != http.StatusOK {
					t.Errorf("the refused replace changed the code: lookup = %d %s", w.Code, w.Body)
				}
				if w := e.staffCode(t, "user-a", rec.ID, "/revoke", uuid.NewString()); w.Code != http.StatusNoContent {
					t.Errorf("cancel = %d %s, want 204", w.Code, w.Body)
				}
				if w := e.lookup(t, portalHostA, g.code); w.Code != http.StatusUnauthorized {
					t.Errorf("lookup after the cancel = %d %s, want 401", w.Code, w.Body)
				}
				return
			}
			code := e.replace(t, rec.ID)
			if w := e.claim(t, e.sa, code); w.Code != http.StatusOK {
				t.Errorf("claim = %d %s, want 200", w.Code, w.Body)
			}
		})
	}
}

// Staff can replace and cancel while guests are switched off. A claim is the
// usual 404 until they are on again.
func TestGuestCodesWhileGuestsAreOff(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	rec := e.mustRaise(t, g.outsideSession, "off")
	e.setExternalAccess(t, strings.Replace(guestOn, `"guest": true`, `"guest": false`, 1))
	if w := e.staffCode(t, "user-a", rec.ID, "/revoke", "off-c"); w.Code != http.StatusNoContent {
		t.Errorf("cancel = %d %s, want 204", w.Code, w.Body)
	}
	code := e.replace(t, rec.ID)
	e.unwritten(t, "a claim while guests are off", func() {
		w, wrong := e.claim(t, e.sa, code), e.claim(t, e.sa, "0123456789AB")
		if w.Code != http.StatusNotFound || w.Body.String() != wrong.Body.String() {
			t.Errorf("claim while guests are off = %d %s, want the 404 of a wrong code: %s", w.Code, w.Body, wrong.Body)
		}
	})
	e.setExternalAccess(t, guestOn)
	if w := e.claim(t, e.sa, code); w.Code != http.StatusOK {
		t.Errorf("claim once guests are on = %d %s, want 200", w.Code, w.Body)
	}
}

// CI-X11, CI-X9, CI-X22: a claim moves the guest's ticket and nothing else,
// ends the guest, and writes one entry for the ticket and one for the guest,
// both naming the caller.
//
// covers: claimGuestTicket 200 404
func TestClaimMovesTheGuestsTicket(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	a := e.mustRaise(t, g.outsideSession, "cl")
	b := e.mustCreateRec(t, "user-a", "portal", "cl-b", fmt.Sprintf(`{"short_description": "for the guest", "requester": %q}`, g.principal))
	comments := "/api/v1/records/portal/" + a.ID + "/comments"
	if w := e.send(t, portalReq{method: http.MethodPost, path: comments, cookie: g.cookie, idemKey: "cl-g", body: `{"visibility": "public", "body": "from the guest"}`}); w.Code != http.StatusCreated {
		t.Fatalf("comment = %d %s", w.Code, w.Body)
	}
	version := scalarOf[int64](t, e, "SELECT version FROM records WHERE id = $1", a.ID)
	ticketEntries, personEntries := e.recordEntries(t, a.ID), len(e.personEntries(t, g.principal))

	typed := strings.ToLower(g.code[:4] + "-" + g.code[4:8] + " " + g.code[8:])
	w := e.claimFrom(t, "198.51.100.1", e.sa, "cl-1", fmt.Sprintf(`{"code": %q}`, typed))
	want := fmt.Sprintf(`{"entity_type":"portal","id":%q,"number":%q}`, a.ID, a.Number)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != want {
		t.Fatalf("claim = %d %s, want 200 %s", w.Code, w.Body, want)
	}
	if got := e.requester(t, a.ID); got != e.sa.principal {
		t.Errorf("A's requester = %s, want the caller", got)
	}
	if got := e.requester(t, b.ID); got != g.principal {
		t.Errorf("B's requester = %s, want still the guest", got)
	}
	if by := scalarOf[uuid.UUID](t, e, "SELECT created_by FROM records WHERE id = $1", a.ID); by != g.principal {
		t.Errorf("A was created by %s, want still the guest", by)
	}
	if v := scalarOf[int64](t, e, "SELECT version FROM records WHERE id = $1", a.ID); v != version+1 {
		t.Errorf("A is at version %d, want %d", v, version+1)
	}
	if s := e.state(t, g); s != "retired" {
		t.Errorf("identity is %s, want retired", s)
	}
	e.wantSession(t, g.outsideSession, "the guest's session after the claim", http.StatusUnauthorized)
	if w := e.lookup(t, portalHostA, g.code); w.Code != http.StatusUnauthorized {
		t.Errorf("the code after the claim = %d %s, want 401", w.Code, w.Body)
	}
	if n := e.recordEntries(t, a.ID); n != ticketEntries+1 {
		t.Errorf("the ticket got %d entries, want 1", n-ticketEntries)
	}
	if by := scalarOf[uuid.UUID](t, e, "SELECT actor_principal_id FROM audit_log WHERE subject_type = 'record' AND subject_id = $1 AND version_after = $2", a.ID, version+1); by != e.sa.principal {
		t.Errorf("the ticket's entry names %s, want the caller", by)
	}
	entries := e.personEntries(t, g.principal)
	if len(entries) != personEntries+1 {
		t.Fatalf("the guest got %d entries, want 1", len(entries)-personEntries)
	}
	if last := entries[len(entries)-1]; last.action != "update" || last.actor != e.sa.principal || !strings.Contains(last.diff, "retired") {
		t.Errorf("the guest's entry = %+v, want state retired by the caller", last)
	}

	// A replay is the stored answer and writes nothing.
	e.unwritten(t, "a replay", func() {
		if again := e.claimFrom(t, "198.51.100.1", e.sa, "cl-1", fmt.Sprintf(`{"code": %q}`, typed)); again.Code != http.StatusOK || strings.TrimSpace(again.Body.String()) != want {
			t.Errorf("the claim again = %d %s", again.Code, again.Body)
		}
	})
	// The claimer reads the ticket; the guest's words are a guest's (E1-7).
	if w := e.send(t, portalReq{path: "/api/v1/records/portal/" + a.ID, cookie: e.sa.cookie}); w.Code != http.StatusOK {
		t.Errorf("the claimed ticket = %d %s", w.Code, w.Body)
	}
	page := oaDecode[struct{ Items []commentAnswer }](t, e.send(t, portalReq{path: comments, cookie: e.sa.cookie}), http.StatusOK)
	if len(page.Items) != 1 || page.Items[0].AuthorID != nil || page.Items[0].AuthorLabel == nil || *page.Items[0].AuthorLabel != "Guest" {
		t.Errorf("comments = %+v, want one of \"Guest\" with no id", page.Items)
	}
	// Staff see who a person is, a retired guest too.
	names := e.do(t, http.MethodGet, "/api/v1/principals?id="+g.principal.String()+","+e.sa.principal.String()+","+e.a.user.PrincipalID.String(), "user-a", "", "")
	people := oaDecode[struct {
		Items []map[string]any `json:"items"`
	}](t, names, http.StatusOK)
	if len(people.Items) != 3 {
		t.Fatalf("names = %s", names.Body)
	}
	for _, p := range people.Items {
		if guest, has := p["guest"]; has != (p["id"] == g.principal.String()) || has && guest != true {
			t.Errorf("name = %v, want guest: true for the guest alone", p)
		}
	}

	// Making the guest the requester again brings no code back.
	if w := e.patch(t, "user-a", "portal", a.ID, fmt.Sprintf(`W/"%d"`, version+1), fmt.Sprintf(`{"data": {"requester": %q}}`, g.principal)); w.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", w.Code, w.Body)
	}
	for _, suffix := range []string{"", "/revoke"} {
		wantProblem(t, e.staffCode(t, "user-a", a.ID, suffix, uuid.NewString()), http.StatusConflict, problem.NotAGuestTicket)
	}
	wantProblem(t, e.claim(t, e.sa, g.code), http.StatusNotFound, problem.NotFound)
}

// CI-X11: every code that moves nothing gets one identical 404, and a refused
// claim leaves no row, not even its key.
//
// covers: claimGuestTicket 404
func TestAClaimThatMovesNothingSaysNothing(t *testing.T) {
	e := newGuestEnv(t)
	raised := func(host string) (guest, string) {
		g := e.start(t, host)
		if host == portalHostB {
			return g, ""
		}
		return g, e.mustRaise(t, g.outsideSession, uuid.NewString()).ID
	}
	given, givenID := raised(portalHostA)
	other := e.person(t, "other@customer.test")
	e.noTriggers(t, func() { e.superExec(t, "UPDATE records SET requester_id = $2 WHERE id = $1", givenID, other.principal) })
	disabled, _ := raised(portalHostA)
	e.noTriggers(t, func() { e.superExec(t, "UPDATE principals SET enabled = false WHERE id = $1", disabled.principal) })
	invalid, invalidID := raised(portalHostA)
	e.noTriggers(t, func() {
		e.superExec(t, `UPDATE records SET data = data || '{"short_description": 7}' WHERE id = $1`, invalidID)
	})
	unused := e.start(t, portalHostA)
	atB, _ := raised(portalHostB)

	want := ""
	for _, c := range []struct{ name, code string }{
		{"a code nobody has", "0123456789AB"}, {"no code at all", ""}, {"text that is no code", "hello, world"}, {"given to someone else", given.code},
		{"a disabled guest", disabled.code}, {"the write is refused", invalid.code}, {"a guest with no ticket", unused.code}, {"another tenant's guest", atB.code},
	} {
		e.unwritten(t, c.name, func() {
			w := e.claim(t, e.sa, c.code)
			if w.Code != http.StatusNotFound {
				t.Fatalf("%s = %d %s, want 404", c.name, w.Code, w.Body)
			}
			if want == "" {
				want = w.Body.String()
			}
			if w.Body.String() != want {
				t.Errorf("%s = %s, want %s", c.name, w.Body, want)
			}
		})
	}
	if !strings.Contains(e.logs.String(), "guest ticket not claimed: the write was refused") {
		t.Error("no log line says why the write was refused")
	}
	e.setExternalAccess(t, `{"enabled": true, "methods": {"email": true, "guest": true}, "types": {}}`)
	good, _ := func() (guest, string) { e.setExternalAccess(t, guestOn); return raised(portalHostA) }()
	e.setExternalAccess(t, `{"enabled": true, "methods": {"email": true, "guest": true}, "types": {}}`)
	if w := e.claim(t, e.sa, good.code); w.Code != http.StatusNotFound || w.Body.String() != want {
		t.Errorf("a type that is not exposed = %d %s, want the same 404", w.Code, w.Body)
	}
}

// Who may claim, and what a body must be.
//
// covers: claimGuestTicket 400 401 403 422
func TestClaimRefusals(t *testing.T) {
	e := newGuestEnv(t)
	g, asker := e.start(t, portalHostA), e.start(t, portalHostA)
	e.mustRaise(t, g.outsideSession, "cr")
	body := fmt.Sprintf(`{"code": %q}`, g.code)
	const path = "/api/v1/guest-tickets:claim"
	for name, c := range map[string]struct {
		w      func() *httptest.ResponseRecorder
		status int
		code   problem.Code
	}{
		"no session": {func() *httptest.ResponseRecorder { return e.claimFrom(t, "198.51.100.2", outsideSession{}, "r1", body) }, 401, problem.InvalidToken},
		"a guest": {func() *httptest.ResponseRecorder {
			return e.claimFrom(t, "198.51.100.2", asker.outsideSession, "r2", body)
		}, 403, problem.ExternalNotAllowed},
		"staff":            {func() *httptest.ResponseRecorder { return e.do(t, http.MethodPost, path, "user-a", "r3", body) }, 403, problem.Forbidden},
		"no key":           {func() *httptest.ResponseRecorder { return e.claimFrom(t, "198.51.100.2", e.sa, "", body) }, 400, problem.ValidationFailed},
		"no body":          {func() *httptest.ResponseRecorder { return e.claimFrom(t, "198.51.100.2", e.sa, "r4", "") }, 400, problem.ValidationFailed},
		"no code":          {func() *httptest.ResponseRecorder { return e.claimFrom(t, "198.51.100.2", e.sa, "r5", `{}`) }, 400, problem.ValidationFailed},
		"code is a number": {func() *httptest.ResponseRecorder { return e.claimFrom(t, "198.51.100.2", e.sa, "r6", `{"code": 1}`) }, 400, problem.ValidationFailed},
		"another member": {func() *httptest.ResponseRecorder {
			return e.claimFrom(t, "198.51.100.2", e.sa, "r7", `{"code": "x", "id": "y"}`)
		}, 400, problem.ValidationFailed},
		"a member twice": {func() *httptest.ResponseRecorder {
			return e.claimFrom(t, "198.51.100.2", e.sa, "r8", `{"code": "x", "code": "y"}`)
		}, 422, problem.RecordInvalid},
		"B's customer, at A": {func() *httptest.ResponseRecorder { return e.claimFrom(t, "198.51.100.2", e.sb, "r9", body) }, 401, problem.InvalidToken},
	} {
		t.Run(name, func(t *testing.T) { e.unwritten(t, name, func() { wantProblem(t, c.w(), c.status, c.code) }) })
	}
	if w := e.claim(t, e.sa, g.code); w.Code != http.StatusOK {
		t.Errorf("the claim after all = %d %s, want 200", w.Code, w.Body)
	}
}

// A claim is counted right or wrong, per network and per tenant, and a replay
// or a claim over the tenant's limit is not.
//
// covers: claimGuestTicket 429
func TestClaimLimits(t *testing.T) {
	e := newGuestEnv(t)
	g, h := e.start(t, portalHostA), e.start(t, portalHostA)
	e.mustRaise(t, g.outsideSession, "li-1")
	e.mustRaise(t, h.outsideSession, "li-2")
	wrong := func(ip string) *httptest.ResponseRecorder {
		return e.claimFrom(t, ip, e.sa, uuid.NewString(), `{"code": "0123456789AB"}`)
	}
	first := func() *httptest.ResponseRecorder {
		return e.claimFrom(t, "198.51.100.3", e.sa, "li-g", fmt.Sprintf(`{"code": %q}`, g.code))
	}
	if w := first(); w.Code != http.StatusOK {
		t.Fatalf("claim = %d %s", w.Code, w.Body)
	}
	for i := range 9 {
		if w := wrong("198.51.100.3"); w.Code != http.StatusNotFound {
			t.Fatalf("claim %d = %d %s, want 404", i+2, w.Code, w.Body)
		}
	}
	over := e.claimFrom(t, "198.51.100.3", e.sa, "li-h", fmt.Sprintf(`{"code": %q}`, h.code))
	wantProblem(t, over, http.StatusTooManyRequests, problem.RateLimited)
	if ra := over.Header().Get("Retry-After"); len(ra) != 4 || ra[0] != '3' {
		t.Errorf("Retry-After = %q, want nearly an hour", ra)
	}
	if w := first(); w.Code != http.StatusOK {
		t.Errorf("a replay over the limit = %d %s, want 200", w.Code, w.Body)
	}
	// 10 are counted at A. 990 more from other networks fill the tenant's.
	for i := range 990 {
		if w := wrong(fmt.Sprintf("198.18.%d.%d", 100+i/200, i%200)); w.Code != http.StatusNotFound {
			t.Fatalf("claim %d = %d %s, want 404", i+11, w.Code, w.Body)
		}
	}
	wantProblem(t, wrong("198.51.100.4"), http.StatusTooManyRequests, problem.RateLimited)
	atB := portalReq{method: http.MethodPost, path: "/api/v1/guest-tickets:claim", host: portalHostB, cookie: e.sb.cookie, body: `{"code": "0123456789AB"}`, ip: "198.51.100.5"}
	for range 10 { // the 429s of A's did not count against a network
		atB.idemKey = uuid.NewString()
		if w := e.send(t, atB); w.Code != http.StatusNotFound {
			t.Fatalf("a claim at B = %d %s, want 404", w.Code, w.Body)
		}
	}
	e.clock.add(time.Hour)
	if w := e.claimFrom(t, "198.51.100.3", e.sa, "li-h", fmt.Sprintf(`{"code": %q}`, h.code)); w.Code != http.StatusOK {
		t.Errorf("the refused claim an hour later = %d %s, want 200", w.Code, w.Body)
	}
}

// Without portal addresses there are no guests: every operation is 501.
//
// covers: reissueGuestCode 501
// covers: revokeGuestCode 501
// covers: claimGuestTicket 501
func TestGuestCodesNeedAPortal(t *testing.T) {
	e := newGuestEnv(t)
	bare := e.handlerOn(t, e.tel, e.pool, server.WithClock(e.clock.now))
	for _, path := range []string{"/api/v1/records/portal/" + uuid.NewString() + "/guest-code", "/api/v1/records/portal/" + uuid.NewString() + "/guest-code/revoke", "/api/v1/guest-tickets:claim"} {
		body := ""
		if strings.HasSuffix(path, "claim") {
			body = `{"code": "x"}`
		}
		if w := bare.do(t, http.MethodPost, path, "user-a", uuid.NewString(), body); w.Code != http.StatusNotImplemented {
			t.Errorf("%s = %d %s, want 501", path, w.Code, w.Body)
		}
	}
}

// trigger adds a trigger to a table, to hold a transaction open or to make a
// write fail. The database is this test's own.
func (e *guestEnv) trigger(t *testing.T, name, table, when, body string) {
	t.Helper()
	e.superExec(t, fmt.Sprintf(`CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $f$ BEGIN %s END $f$`, name, body))
	e.superExec(t, fmt.Sprintf(`CREATE TRIGGER %s %s ON %s FOR EACH ROW EXECUTE FUNCTION %[1]s()`, name, when, table))
}

func (e *guestEnv) dropTrigger(t *testing.T, name, table string) {
	t.Helper()
	e.superExec(t, fmt.Sprintf("DROP TRIGGER %s ON %s", name, table))
	e.superExec(t, fmt.Sprintf("DROP FUNCTION %s()", name))
}

// CI-X22: when the entry can't be written, the change is not made. That is
// the 500 of each operation; the same key then works.
//
// covers: reissueGuestCode 500
// covers: revokeGuestCode 500
// covers: claimGuestTicket 500
func TestAGuestCodeChangesOnlyWithItsEntry(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	rec := e.mustRaise(t, g.outsideSession, "en")
	calls := []struct {
		name string
		send func() *httptest.ResponseRecorder
		ok   int
	}{
		{"claim", func() *httptest.ResponseRecorder { return e.claim(t, e.sa, g.code) }, http.StatusOK},
		{"replace", func() *httptest.ResponseRecorder { return e.staffCode(t, "user-a", rec.ID, "", uuid.NewString()) }, http.StatusCreated},
		{"cancel", func() *httptest.ResponseRecorder {
			return e.staffCode(t, "user-a", rec.ID, "/revoke", uuid.NewString())
		}, http.StatusNoContent},
	}
	e.trigger(t, "zz_no_entry", "audit_log", "BEFORE INSERT", "IF NEW.subject_type = 'external_user' THEN RAISE EXCEPTION 'no entry'; END IF; RETURN NEW;")
	subject := scalarOf[string](t, e, "SELECT subject || state FROM external_identity WHERE id = $1", g.identity)
	for _, c := range calls {
		if w := c.send(); w.Code != http.StatusInternalServerError {
			t.Errorf("%s = %d %s, want 500", c.name, w.Code, w.Body)
		}
	}
	e.dropTrigger(t, "zz_no_entry", "audit_log")
	if now := scalarOf[string](t, e, "SELECT subject || state FROM external_identity WHERE id = $1", g.identity); now != subject || e.requester(t, rec.ID) != g.principal {
		t.Error("a change without its entry was kept")
	}
	e.wantSession(t, g.outsideSession, "the guest after the failures", http.StatusOK)
	for _, c := range calls[1:] {
		if w := c.send(); w.Code != c.ok {
			t.Errorf("%s afterwards = %d %s, want %d", c.name, w.Code, w.Body, c.ok)
		}
	}
}

// waitFor waits until n statements wait for a lock.
func (e *guestEnv) waitFor(t *testing.T, n int) {
	t.Helper()
	for range 500 {
		if scalarOf[int](t, e, "SELECT count(DISTINCT pid)::int FROM pg_locks WHERE NOT granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database()) OR (NOT granted AND locktype = 'transactionid')") >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %d statements wait for a lock", n)
}

// other is a second superuser connection, for a transaction held open.
func (e *guestEnv) other(t *testing.T) *pgx.Conn {
	t.Helper()
	c, err := pgx.ConnectConfig(t.Context(), e.super.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(context.WithoutCancel(t.Context())) })
	return c
}

const holdLock = 1726

// A lookup and a change of the code at once, in both orders, with the first
// transaction held open after its write: either way no session of the old code
// is left. This is what the second read in internal/portal is for.
func TestALookupNeverOutlivesItsCode(t *testing.T) {
	for _, suffix := range []string{"", "/revoke"} {
		for _, lookupFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("guest-code%s, lookup first %t", suffix, lookupFirst), func(t *testing.T) {
				e := newGuestEnv(t)
				g := e.start(t, portalHostA)
				rec := e.mustRaise(t, g.outsideSession, "race")
				gate := e.other(t)
				if _, err := gate.Exec(t.Context(), "SELECT pg_advisory_lock($1)", holdLock); err != nil {
					t.Fatal(err)
				}
				hold := fmt.Sprintf("PERFORM pg_advisory_xact_lock(%d); RETURN NULL;", holdLock)
				if lookupFirst {
					e.trigger(t, "zz_hold", "external_session", "AFTER INSERT", hold)
				} else {
					e.trigger(t, "zz_hold", "external_identity", "AFTER UPDATE OF subject", hold)
				}
				looked, changed := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
				body := e.solved(t, portalHostA)
				body["code"] = g.code
				lookup := func() { looked <- e.page(t, http.MethodPost, portalHostA, "/portal/guest/lookup", body) }
				change := func() { changed <- e.staffCode(t, "user-a", rec.ID, suffix, "race-c") }
				first, second := lookup, change
				if !lookupFirst {
					first, second = change, lookup
				}
				go first()
				e.waitFor(t, 1)
				go second()
				e.waitFor(t, 2)
				if _, err := gate.Exec(t.Context(), "SELECT pg_advisory_unlock($1)", holdLock); err != nil {
					t.Fatal(err)
				}
				l, c := <-looked, <-changed
				want := http.StatusUnauthorized
				if lookupFirst {
					want = http.StatusOK
				}
				if l.Code != want || c.Code >= 300 {
					t.Errorf("lookup = %d %s, change = %d %s; want %d and a success", l.Code, l.Body, c.Code, c.Body, want)
				}
				if n := scalarOf[int](t, e, "SELECT count(*)::int FROM external_session WHERE identity_id = $1", g.identity); n != 0 {
					t.Errorf("%d sessions of the old code are left, want none", n)
				}
				if !lookupFirst {
					// The puzzle was spent all the same.
					wantProblem(t, e.page(t, http.MethodPost, portalHostA, "/portal/guest/lookup", body), http.StatusForbidden, problem.BotProofRefused)
				}
			})
		}
	}
}

// Two people claim one code: one gets the ticket, the other the 404.
func TestTwoClaimsOfOneCode(t *testing.T) {
	e := newGuestEnv(t)
	other := e.person(t, "two@customer.test")
	for round := range 5 {
		g := e.start(t, portalHostA)
		rec := e.mustRaise(t, g.outsideSession, fmt.Sprintf("two-%d", round))
		got := make(chan *httptest.ResponseRecorder, 2)
		for i, s := range []outsideSession{e.sa, other} {
			go func() {
				got <- e.claimFrom(t, fmt.Sprintf("198.51.%d.%d", 101+i, round), s, fmt.Sprintf("two-c-%d-%d", round, i), fmt.Sprintf(`{"code": %q}`, g.code))
			}()
		}
		codes := []int{(<-got).Code, (<-got).Code}
		slices.Sort(codes)
		if !slices.Equal(codes, []int{http.StatusOK, http.StatusNotFound}) {
			t.Errorf("round %d: %v, want one 200 and one 404", round, codes)
		}
		if who := e.requester(t, rec.ID); who != e.sa.principal && who != other.principal {
			t.Errorf("round %d: the requester is %s", round, who)
		}
	}
}

// A claim against a replace: exactly one takes effect.
func TestAClaimAgainstAReplace(t *testing.T) {
	e := newGuestEnv(t)
	for round := range 6 {
		g := e.start(t, portalHostA)
		rec := e.mustRaise(t, g.outsideSession, fmt.Sprintf("cvr-%d", round))
		claimed, replaced := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
		go func() {
			claimed <- e.claimFrom(t, fmt.Sprintf("198.51.103.%d", round), e.sa, fmt.Sprintf("cvr-c-%d", round), fmt.Sprintf(`{"code": %q}`, g.code))
		}()
		go func() { replaced <- e.staffCode(t, "user-a", rec.ID, "", fmt.Sprintf("cvr-r-%d", round)) }()
		c, r := <-claimed, <-replaced
		moved := e.requester(t, rec.ID) == e.sa.principal
		switch {
		case c.Code == http.StatusOK && r.Code == http.StatusConflict && moved:
		case c.Code == http.StatusNotFound && r.Code == http.StatusCreated && !moved:
			e.wantSession(t, e.comeBack(t, newCode(t, r)), "the new code", http.StatusOK)
		default:
			t.Errorf("round %d: claim %d %s, replace %d %s, moved %t", round, c.Code, c.Body, r.Code, r.Body, moved)
		}
	}
}

// Staff change the ticket while it is claimed: the claim reads it again, so
// neither change is lost.
func TestAClaimKeepsAStaffEdit(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	rec := e.mustRaise(t, g.outsideSession, "edit")
	c := e.other(t)
	if _, err := c.Exec(t.Context(), "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	tx, err := c.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `UPDATE records SET data = data || '{"short_description": "edited"}', version = version + 1 WHERE id = $1`, rec.ID); err != nil {
		t.Fatal(err)
	}
	got := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		got <- e.claimFrom(t, "198.51.104.1", e.sa, "edit-c", fmt.Sprintf(`{"code": %q}`, g.code))
	}()
	e.waitFor(t, 1)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w := <-got; w.Code != http.StatusOK {
		t.Fatalf("claim = %d %s, want 200", w.Code, w.Body)
	}
	if s := scalarOf[string](t, e, "SELECT data->>'short_description' FROM records WHERE id = $1", rec.ID); s != "edited" || e.requester(t, rec.ID) != e.sa.principal {
		t.Errorf("the ticket says %q for %s, want the edit and the new requester", s, e.requester(t, rec.ID))
	}
}

// A ticket that changes under every try, or a guest whose row someone holds,
// is 503, and the claim can be sent again at once with the same key.
//
// covers: claimGuestTicket 503
func TestAClaimThatCannotSettleIsRetried(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	rec := e.mustRaise(t, g.outsideSession, "busy")
	send := func() *httptest.ResponseRecorder {
		return e.claimFrom(t, "198.51.104.2", e.sa, "busy-c", fmt.Sprintf(`{"code": %q}`, g.code))
	}
	refused := func(name string) {
		w := send()
		wantProblem(t, w, http.StatusServiceUnavailable, problem.RetryLater)
		if ra := w.Header().Get("Retry-After"); ra != "2" {
			t.Errorf("%s: Retry-After = %q, want 2", name, ra)
		}
	}
	// The row an UPDATE meets is no longer at the version that was read.
	e.trigger(t, "zz_conflict", "records", "BEFORE UPDATE", "RETURN NULL;")
	e.unwritten(t, "a conflict", func() { refused("a conflict") })
	e.dropTrigger(t, "zz_conflict", "records")

	tx, err := e.other(t).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT 1 FROM external_identity WHERE id = $1 FOR UPDATE", g.identity); err != nil {
		t.Fatal(err)
	}
	refused("a held row")
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w := send(); w.Code != http.StatusOK || e.requester(t, rec.ID) != e.sa.principal {
		t.Errorf("the same key afterwards = %d %s, want 200", w.Code, w.Body)
	}
}

// Two claims with one key: while the first is under way the second is told so,
// and afterwards it gets the first one's answer. Another body is refused.
//
// covers: claimGuestTicket 409
func TestAClaimUnderWay(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	e.mustRaise(t, g.outsideSession, "uw")
	gate := e.other(t)
	if _, err := gate.Exec(t.Context(), "SELECT pg_advisory_lock($1)", holdLock); err != nil {
		t.Fatal(err)
	}
	e.trigger(t, "zz_hold", "external_identity", "AFTER UPDATE OF state", fmt.Sprintf("PERFORM pg_advisory_xact_lock(%d); RETURN NULL;", holdLock))
	send := func(code string) *httptest.ResponseRecorder {
		return e.claimFrom(t, "198.51.104.3", e.sa, "uw-1", fmt.Sprintf(`{"code": %q}`, code))
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- send(g.code) }()
	e.waitFor(t, 1)
	wantProblem(t, send(g.code), http.StatusConflict, problem.IdempotencyInFlight)
	if _, err := gate.Exec(t.Context(), "SELECT pg_advisory_unlock($1)", holdLock); err != nil {
		t.Fatal(err)
	}
	if w := <-first; w.Code != http.StatusOK {
		t.Fatalf("claim = %d %s, want 200", w.Code, w.Body)
	}
	if w := send(g.code); w.Code != http.StatusOK {
		t.Errorf("the claim again = %d %s, want 200", w.Code, w.Body)
	}
	wantProblem(t, send("0123456789AB"), http.StatusConflict, problem.IdempotencyKeyReuse)
}

// An administrator can switch guests on, and it changes no other tenant.
//
// covers: putExternalAccessSettings 200
func TestSettingsTakeGuests(t *testing.T) {
	e := newGuestEnv(t)
	settingsOfB := func() string {
		return scalarOf[string](t, e, "SELECT doc::text || version FROM external_access_settings WHERE tenant_id = $1", e.b.id)
	}
	before := settingsOfB()
	put := e.oaMustPut(t, `{"enabled": true, "methods": {"guest": true}, "types": {"portal": {"read": ["short_description"], "write": ["short_description"]}}}`)
	for _, w := range put.Warnings {
		if w.Code == "no_method" {
			t.Errorf("warnings = %+v, want no no_method when guests are on", put.Warnings)
		}
	}
	got := oaDecode[oaSettingsBody](t, e.do(t, http.MethodGet, oaSettings, "admin-a", "", ""), http.StatusOK)
	if m, _ := got.Settings["methods"].(map[string]any); m["guest"] != true || m["email"] != false {
		t.Errorf("methods = %v, want guest alone", m)
	}
	if after := settingsOfB(); after != before {
		t.Errorf("B's settings were %s, now %s", before, after)
	}
	e.start(t, portalHostA)
}
