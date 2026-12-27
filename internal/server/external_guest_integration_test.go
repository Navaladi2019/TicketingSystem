//go:build integration

// TICK-1725 (S72 P17-17c; ADR-017 D12, E1-3, E2-4, E4-2, E4-3): a guest, an
// outside user who gave no email address, raises one ticket and comes back to
// it with a code. nava-portal's real handler makes the guest and takes the
// code, nava-core's real handler does the rest, on one PostgreSQL.

package server_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/portal"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy/tenancytest"
)

const (
	guestOn = `{"enabled": true, "methods": {"email": true, "guest": true}, "types": {"portal": {"read": ["short_description", "state", "requester"], "write": ["short_description"]}}}`
	aTicket = `{"data": {"short_description": "the lift is stuck"}}`
)

// noCompanies and noMail are what nava-portal needs and guests never use.
type (
	noCompanies struct{ portal.Companies }
	noMail      struct{}
)

func (noMail) Enqueue(context.Context, mail.Message) bool { return false }

type guestEnv struct {
	*sessionEnv
	signInPage http.Handler // nava-portal
	codes      guestcode.Key
	portalLogs *etLogBuf
	ip         int
}

type guest struct {
	code string
	outsideSession
}

func newGuestEnv(t *testing.T) *guestEnv {
	t.Helper()
	e := &guestEnv{sessionEnv: newSessionEnv(t), portalLogs: &etLogBuf{}}
	e.level.Set(slog.LevelDebug)
	e.setExternalAccess(t, guestOn)
	e.noTriggers(t, func() {
		e.superExec(t, "UPDATE external_access_settings SET doc = $2::text::jsonb WHERE tenant_id = $1", e.b.id, guestOn)
	})
	e.publishACL(t, e.a.id, "portal", acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID),
		authz.Rule{ID: "own", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Requester: true}})

	secret := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("g"), 32))
	puzzles, err := portal.ParseCodeKey(secret)
	if err != nil {
		t.Fatal(err)
	}
	if e.codes, err = guestcode.ParseKey(secret); err != nil {
		t.Fatal(err)
	}
	codes, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(codes)
	if err != nil {
		t.Fatal(err)
	}
	e.signInPage, err = portal.NewHandler(portal.Options{
		Pool: roleLoginPool(t, "nava_portal", 5), Hosts: portalConfig(t).Rules, SessionKey: e.key, CodeKey: puzzles, GuestKey: e.codes,
		PuzzleBits: 1, NewCodesPerDay: 1, Mail: noMail{}, Companies: noCompanies{}, Registry: reg,
		Log: slog.New(slog.NewTextHandler(testLogWriter{t, e.portalLogs}, nil)), Telemetry: e.tel, Now: e.clock.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// page sends one request to nava-portal, from a network of its own.
func (e *guestEnv) page(t *testing.T, method, host, path string, body map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	e.ip++
	r := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(raw))
	r.Host, r.RemoteAddr = host, portalProxy
	r.Header.Set("X-Real-IP", fmt.Sprintf("198.18.%d.%d", e.ip/250, e.ip%250))
	r.Header.Set("Origin", "https://"+host)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.signInPage.ServeHTTP(w, r)
	return w
}

// solved is a body with a fresh puzzle of host, solved.
func (e *guestEnv) solved(t *testing.T, host string) map[string]string {
	t.Helper()
	w := e.page(t, http.MethodGet, host, "/portal/puzzle", nil)
	var p struct{ Puzzle string }
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != http.StatusOK {
		t.Fatalf("puzzle = %d %s", w.Code, w.Body)
	}
	for i := 0; ; i++ {
		solution := strconv.Itoa(i)
		if sha256.Sum256([]byte(p.Puzzle + ":" + solution))[0] < 0x80 { // PuzzleBits is 1
			return map[string]string{"puzzle": p.Puzzle, "solution": solution}
		}
	}
}

func sessionCookie(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == portalcookie.Name {
			return c.Value
		}
	}
	return ""
}

// session is the row behind a cookie of A.
func (e *guestEnv) session(t *testing.T, cookie string) outsideSession {
	t.Helper()
	tok, ok := e.key.Parse(cookie)
	if !ok {
		t.Fatalf("cookie %q does not parse", cookie)
	}
	s := outsideSession{cookie: cookie, hash: tok.TokenHash}
	if err := e.super.QueryRow(t.Context(), `SELECT i.id, i.principal_id FROM external_session s JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id
		WHERE s.token_hash = $1`, s.hash[:]).Scan(&s.identity, &s.principal); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *guestEnv) start(t *testing.T, host string) guest {
	t.Helper()
	w := e.page(t, http.MethodPost, host, "/portal/guest", e.solved(t, host))
	var got struct{ Code string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", w.Code, w.Body)
	}
	return guest{got.Code, e.session(t, sessionCookie(w))}
}

func (e *guestEnv) lookup(t *testing.T, host, code string) *httptest.ResponseRecorder {
	t.Helper()
	body := e.solved(t, host)
	body["code"] = code
	return e.page(t, http.MethodPost, host, "/portal/guest/lookup", body)
}

// comeBack looks the code up and wants a session.
func (e *guestEnv) comeBack(t *testing.T, code string) outsideSession {
	t.Helper()
	w := e.lookup(t, portalHostA, code)
	if w.Code != http.StatusOK {
		t.Fatalf("lookup = %d %s", w.Code, w.Body)
	}
	return e.session(t, sessionCookie(w))
}

func (e *guestEnv) raise(t *testing.T, s outsideSession, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.send(t, portalReq{method: http.MethodPost, path: "/api/v1/records/portal", cookie: s.cookie, idemKey: key, body: body})
}

func (e *guestEnv) mustRaise(t *testing.T, s outsideSession, key string) recBody {
	t.Helper()
	w := e.raise(t, s, key, aTicket)
	if w.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", w.Code, w.Body)
	}
	return decodeRec(t, w)
}

func (e *guestEnv) state(t *testing.T, g guest) string {
	t.Helper()
	return scalarOf[string](t, e, "SELECT state FROM external_identity WHERE id = $1", g.identity)
}

func (e *guestEnv) sessionRows(t *testing.T, s outsideSession) int {
	t.Helper()
	return scalarOf[int](t, e, "SELECT count(*)::int FROM external_session WHERE token_hash = $1", s.hash[:])
}

func (e *guestEnv) raisedBy(t *testing.T, s outsideSession) int {
	t.Helper()
	return scalarOf[int](t, e, "SELECT count(*)::int FROM records WHERE created_by = $1", s.principal)
}

func scalarOf[T any](t *testing.T, e *guestEnv, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := e.super.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// guestTicket is the raw guest_ticket member of getMe, "" when absent.
func (e *guestEnv) guestTicket(t *testing.T, s outsideSession) string {
	t.Helper()
	w := e.send(t, portalReq{path: "/api/v1/me", cookie: s.cookie})
	if w.Code != http.StatusOK {
		t.Fatalf("me = %d %s", w.Code, w.Body)
	}
	return meMember(t, w)
}

func meMember(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return string(m["guest_ticket"])
}

// The whole way: start, raise the ticket, and find it again from elsewhere.
// Any later create is 409 and writes nothing, whatever its body.
//
// covers: getMe 200
// covers: createRecord 201 409
// covers: startPortalGuest 201
// covers: lookUpPortalGuest 200
func TestGuestRaisesOneTicketAndComesBack(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	if got := e.guestTicket(t, g.outsideSession); got != "null" {
		t.Errorf("guest_ticket before the ticket = %q, want null", got)
	}
	rec := e.mustRaise(t, g.outsideSession, "g-1")
	if s := e.state(t, g); s != "active" {
		t.Errorf("identity is %s after the ticket, want active", s)
	}
	want := fmt.Sprintf(`{"entity_type":"portal","id":%q,"number":%q}`, rec.ID, rec.Number)
	if got := e.guestTicket(t, g.outsideSession); got != want {
		t.Errorf("guest_ticket = %s, want %s", got, want)
	}

	before, next := e.tenantWrites(t), counterNext(t, e.etEnv, e.a.id, "portal")
	if w := e.raise(t, g.outsideSession, "g-1", aTicket); w.Code != http.StatusCreated || decodeRec(t, w).ID != rec.ID {
		t.Errorf("the same key again = %d %s, want the first ticket", w.Code, w.Body)
	}
	for name, body := range map[string]string{"valid": aTicket, "a field of the wrong type": `{"data": {"short_description": 1}}`, "an unknown field": `{"data": {"nope": 1}}`} {
		if p := wantProblem(t, e.raise(t, g.outsideSession, uuid.NewString(), body), http.StatusConflict, problem.GuestTicketExists); len(p.Errors) != 0 {
			t.Errorf("%s: the 409 names fields: %v", name, p.Errors)
		}
	}
	// A type they can't see is unknown first.
	if w := e.send(t, portalReq{method: http.MethodPost, path: "/api/v1/records/ticket", cookie: g.cookie, idemKey: "g-x", body: aTicket}); w.Code != http.StatusNotFound {
		t.Errorf("a type that is not exposed = %d, want 404", w.Code)
	}
	if after := e.tenantWrites(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("refused creates wrote: before %v, after %v", before, after)
	}
	if n := counterNext(t, e.etEnv, e.a.id, "portal"); n != next {
		t.Errorf("refused creates moved the counter from %d to %d", next, n)
	}

	back := e.comeBack(t, strings.ToLower(g.code[:4]+"-"+g.code[4:8]+" "+g.code[8:]))
	if back.identity != g.identity || back.cookie == g.cookie {
		t.Errorf("the code opened identity %s, want %s with a new session", back.identity, g.identity)
	}
	if got := e.guestTicket(t, back); got != want {
		t.Errorf("guest_ticket after the lookup = %s, want %s", got, want)
	}
	if w := e.send(t, portalReq{path: "/api/v1/records/portal/" + rec.ID, cookie: back.cookie}); w.Code != http.StatusOK {
		t.Errorf("the ticket = %d %s", w.Code, w.Body)
	}

	// CI-X18, X22: the code and its hash are in no row or line of nava-core's.
	hash := e.codes.Subject(e.a.id, g.code)
	for _, secret := range []string{g.code, hash, back.cookie, g.cookie} {
		for _, table := range []string{"audit_log", "idempotency_keys", "records", "outbox"} {
			if n := scalarOf[int](t, e, "SELECT count(*)::int FROM "+table+" x WHERE strpos(x::text, $1) > 0", secret); n != 0 {
				t.Errorf("%d rows of %s hold a secret", n, table)
			}
		}
		if strings.Contains(e.logs.String(), secret) || strings.Contains(e.portalLogs.String(), secret) {
			t.Error("a log line holds a secret")
		}
	}
}

// CI-X18: a create that fails leaves the guest as they were, so their code
// still opens nothing and a retry makes the one ticket.
//
// covers: lookUpPortalGuest 401
func TestGuestCreateThatFailsCanBeRetried(t *testing.T) {
	e := newGuestEnv(t)
	installTripFailures(t, e.etEnv)
	g := e.start(t, portalHostA)
	for name, c := range map[string]struct {
		key, body string
		status    int
	}{
		"the last round trip fails": {"k-692-rt4-guest", aTicket, http.StatusInternalServerError},
		"the body is refused":       {"g-bad", `{"data": {"short_description": 1}}`, http.StatusUnprocessableEntity},
	} {
		if w := e.raise(t, g.outsideSession, c.key, c.body); w.Code != c.status {
			t.Fatalf("%s: create = %d %s, want %d", name, w.Code, w.Body, c.status)
		}
		if s, n := e.state(t, g), e.raisedBy(t, g.outsideSession); s != "unused" || n != 0 {
			t.Errorf("%s: identity %s with %d tickets, want unused with none", name, s, n)
		}
		if w := e.lookup(t, portalHostA, g.code); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: lookup = %d %s, want 401", name, w.Code, w.Body)
		}
	}
	e.mustRaise(t, g.outsideSession, "g-again")
	if n := e.raisedBy(t, g.outsideSession); n != 1 {
		t.Errorf("%d tickets after the retry, want 1", n)
	}
	e.comeBack(t, g.code)
}

// CI-X18: two creates at once, with different keys, make one ticket and use
// one number.
func TestGuestRaisesOneTicketUnderConcurrency(t *testing.T) {
	e := newGuestEnv(t)
	for round := range 5 {
		g := e.start(t, portalHostA)
		next := counterNext(t, e.etEnv, e.a.id, "portal")
		got := make(chan int, 2)
		for i := range cap(got) {
			go func() {
				got <- e.raise(t, g.outsideSession, fmt.Sprintf("two-%d-%d", round, i), aTicket).Code
			}()
		}
		codes := []int{<-got, <-got}
		slices.Sort(codes)
		if !slices.Equal(codes, []int{http.StatusCreated, http.StatusConflict}) {
			t.Errorf("round %d: %v, want one 201 and one 409", round, codes)
		}
		if n := e.raisedBy(t, g.outsideSession); n != 1 {
			t.Errorf("round %d: %d tickets, want 1", round, n)
		}
		// The first number of a type moves next from 0 (no row) to 2.
		if n := counterNext(t, e.etEnv, e.a.id, "portal"); n != max(next, 1)+1 {
			t.Errorf("round %d: counter %d to %d, want one number used", round, next, n)
		}
	}
}

// Another transaction holds the identity's row: the create gives up after 2
// seconds with 503 and writes nothing. The same key then works.
//
// covers: createRecord 503
func TestGuestCreateDoesNotWaitForever(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	before, next := e.tenantWrites(t), counterNext(t, e.etEnv, e.a.id, "portal")
	other, err := pgx.ConnectConfig(t.Context(), e.super.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close(context.WithoutCancel(t.Context())) }()
	tx, err := other.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT 1 FROM external_identity WHERE id = $1 FOR UPDATE", g.identity); err != nil {
		t.Fatal(err)
	}
	asked := time.Now()
	w := e.raise(t, g.outsideSession, "held", aTicket)                                  // the row stays held until it answers
	if waited := time.Since(asked); waited < 2*time.Second || waited > 10*time.Second { // far above 2 s for a slow host
		t.Errorf("answered after %v, want the 2 seconds of the bound", waited)
	}
	wantProblem(t, w, http.StatusServiceUnavailable, problem.RetryLater)
	if ra := w.Header().Get("Retry-After"); ra != "2" {
		t.Errorf("Retry-After = %q, want 2", ra)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if after := e.tenantWrites(t); fmt.Sprint(after) != fmt.Sprint(before) || e.state(t, g) != "unused" || counterNext(t, e.etEnv, e.a.id, "portal") != next {
		t.Errorf("the refused create wrote: before %v, after %v, identity %s", before, after, e.state(t, g))
	}
	e.mustRaise(t, g.outsideSession, "held")
}

// CI-X23: the code works while the guest's ticket is theirs, exposed and
// live. When it is not, the next request is 401 and that session is gone.
func TestGuestSessionEndsWithItsTicket(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	rec := e.mustRaise(t, g.outsideSession, "x23")
	ticket := func(state, ago string, requester uuid.UUID) func() {
		return func() {
			e.noTriggers(t, func() {
				e.superExec(t, "UPDATE records SET state = $2, updated_at = now() - $3::text::interval, requester_id = $4 WHERE id = $1", rec.ID, state, ago, requester)
			})
		}
	}
	fresh := ticket("new", "0", g.principal)
	unexposed := `{"enabled": true, "methods": {"email": true, "guest": true}, "types": {}}`
	refused := withoutInstance(t, e.send(t, portalReq{path: "/api/v1/me"})) // no cookie at all
	for _, c := range []struct {
		name      string
		off, undo func()
		works     bool
	}{
		{"final, changed 29 days ago", ticket("closed", "29 days", g.principal), fresh, true},
		{"has a way out, changed 31 days ago", ticket("new", "31 days", g.principal), fresh, true},
		{"final, changed 31 days ago", ticket("closed", "31 days", g.principal), fresh, false},
		{"given to someone else", ticket("new", "0", e.sa.principal), fresh, false},
		{"type no longer exposed", func() { e.setExternalAccess(t, unexposed) }, func() { e.setExternalAccess(t, guestOn) }, false},
	} {
		s, other := e.comeBack(t, g.code), e.comeBack(t, g.code)
		c.off()
		w := e.send(t, portalReq{path: "/api/v1/me", cookie: s.cookie})
		if c.works {
			if w.Code != http.StatusOK || e.sessionRows(t, s) != 1 {
				t.Errorf("%s: %d %s with %d sessions, want 200 and the session", c.name, w.Code, w.Body, e.sessionRows(t, s))
			}
			c.undo()
			continue
		}
		if w.Code != http.StatusUnauthorized || withoutInstance(t, w) != refused {
			t.Errorf("%s: %d %s, want the 401 of no session", c.name, w.Code, w.Body)
		}
		if n, m := e.sessionRows(t, s), e.sessionRows(t, other); n != 0 || m != 1 {
			t.Errorf("%s: %d rows of the session and %d of another one left, want 0 and 1", c.name, n, m)
		}
		// nava-portal can't read tickets, so the code still gives a session,
		// which ends at its first use (E2-4).
		again := e.comeBack(t, g.code)
		e.wantSession(t, again, c.name+", a new lookup", http.StatusUnauthorized)
		c.undo()
		e.wantSession(t, s, c.name+", undone, the ended session", http.StatusUnauthorized)
		e.wantSession(t, e.comeBack(t, g.code), c.name+", undone, a new lookup", http.StatusOK)
	}
}

// When the ticket can't be read, nothing is decided: 503, and the session
// stays (E2-4).
//
// covers: getMe 503
func TestGuestSessionSurvivesAFailedCheck(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	e.mustRaise(t, g.outsideSession, "f-1")
	staff := e.mustCreateRec(t, "user-a", "portal", "f-staff", `{"short_description": "staff's"}`)
	for name, c := range map[string][2]string{
		"the query fails": {"ALTER TABLE records RENAME TO records_away", "ALTER TABLE records_away RENAME TO records"},
		"two tickets": {
			fmt.Sprintf("UPDATE records SET created_by = '%s', requester_id = '%[1]s' WHERE id = '%s'", g.principal, staff.ID),
			fmt.Sprintf("UPDATE records SET created_by = '%s', requester_id = '%[1]s' WHERE id = '%s'", e.a.user.PrincipalID, staff.ID),
		},
	} {
		e.noTriggers(t, func() { e.superExec(t, c[0]) })
		w := e.send(t, portalReq{path: "/api/v1/me", cookie: g.cookie})
		e.noTriggers(t, func() { e.superExec(t, c[1]) })
		if p := wantProblem(t, w, http.StatusServiceUnavailable, problem.RetryLater); w.Header().Get("Retry-After") == "" {
			t.Errorf("%s: %v with no Retry-After", name, p)
		}
		if n := e.sessionRows(t, g.outsideSession); n != 1 {
			t.Errorf("%s: %d sessions left, want 1", name, n)
		}
		e.wantSession(t, g.outsideSession, name+", undone", http.StatusOK)
	}
}

// Only a guest may be unused: with any other method the session is refused.
func TestOnlyAGuestMayBeUnused(t *testing.T) {
	e := newGuestEnv(t)
	e.setExternalAccess(t, strings.Replace(guestOn, `"guest": true`, `"guest": true, "oidc": true`, 1))
	connection := e.addConnection(t, e.a.id, nil, true, false)
	e.superExec(t, "UPDATE external_identity SET state = 'unused' WHERE id = $1", e.sa.identity)
	e.wantSession(t, e.sa, "an unused email identity", http.StatusUnauthorized)
	e.superExec(t, "UPDATE external_identity SET method = 'oidc', connection_id = $2 WHERE id = $1", e.sa.identity, connection)
	e.wantSession(t, e.sa, "an unused company identity", http.StatusUnauthorized)
	e.superExec(t, "UPDATE external_identity SET state = 'active' WHERE id = $1", e.sa.identity)
	e.wantSession(t, e.sa, "the same, active", http.StatusOK)

	g := e.start(t, portalHostA)
	e.superExec(t, "UPDATE external_identity SET state = 'retired' WHERE id = $1", g.identity)
	e.wantSession(t, g.outsideSession, "a retired guest", http.StatusUnauthorized)
}

// CI-X9: a switch turned off under a live session ends access at the next
// request, before and after the ticket.
func TestGuestSessionIsRecheckedOnEveryRequest(t *testing.T) {
	e := newGuestEnv(t)
	unused, active := e.start(t, portalHostA), e.start(t, portalHostA)
	e.mustRaise(t, active.outsideSession, "x9")
	settings := func(from, to string) func() {
		return func() { e.setExternalAccess(t, strings.Replace(guestOn, from, to, 1)) }
	}
	people := func(set string) func() {
		return func() {
			e.noTriggers(t, func() {
				e.superExec(t, "UPDATE principals SET "+set+" WHERE id = ANY($1)", []uuid.UUID{unused.principal, active.principal})
			})
		}
	}
	for _, c := range []struct {
		name    string
		off, on func()
	}{
		{"guests off", settings(`"guest": true`, `"guest": false`), settings("", "")},
		{"access off", settings(`"enabled": true`, `"enabled": false`), settings("", "")},
		{"person disabled", people("enabled = false"), people("enabled = true")},
	} {
		c.off()
		e.wantSession(t, unused.outsideSession, c.name+", unused", http.StatusUnauthorized)
		e.wantSession(t, active.outsideSession, c.name+", active", http.StatusUnauthorized)
		c.on()
		e.wantSession(t, unused.outsideSession, c.name+" undone, unused", http.StatusOK)
		e.wantSession(t, active.outsideSession, c.name+" undone, active", http.StatusOK)
	}
}

// A guest of A is nobody at B: neither the cookie nor the code opens
// anything there, and nothing but B's spent puzzle is written.
func TestGuestNeverCrossesTenants(t *testing.T) {
	e := newGuestEnv(t)
	g := e.start(t, portalHostA)
	e.mustRaise(t, g.outsideSession, "cross")
	atB := func() string {
		return scalarOf[string](t, e, `SELECT concat_ws(' ', (SELECT count(*) FROM records WHERE tenant_id = $1), (SELECT count(*) FROM external_session WHERE tenant_id = $1),
			(SELECT count(*) FROM external_identity WHERE tenant_id = $1), (SELECT count(*) FROM idempotency_keys WHERE tenant_id = $1), (SELECT count(*) FROM audit_log WHERE tenant_id = $1))`, e.b.id)
	}
	before := atB()
	for name, cookie := range map[string]string{"A's cookie": g.cookie, "A's secret signed for B": resign(g.cookie, e.b.id)} {
		for _, q := range []portalReq{{path: "/api/v1/me"}, {method: http.MethodPost, path: "/api/v1/records/incident", idemKey: uuid.NewString(), body: aTicket}} {
			q.host, q.cookie = portalHostB, cookie
			if w := e.send(t, q); w.Code != http.StatusUnauthorized {
				t.Errorf("%s at B, %s = %d %s, want 401", name, q.path, w.Code, w.Body)
			}
		}
	}
	if w := e.lookup(t, portalHostB, g.code); w.Code != http.StatusUnauthorized || sessionCookie(w) != "" {
		t.Errorf("A's code at B = %d %s, want 401", w.Code, w.Body)
	}
	if after := atB(); after != before {
		t.Errorf("B had %s rows, now %s", before, after)
	}
	e.comeBack(t, g.code)
}

// The check costs a guest with a ticket one query, and everyone else none.
// Only a guest's getMe has guest_ticket.
func TestOnlyAGuestPaysForTheTicketCheck(t *testing.T) {
	e := newGuestEnv(t)
	unused, active := e.start(t, portalHostA), e.start(t, portalHostA)
	e.mustRaise(t, active.outsideSession, "cost")
	traced := e.handlerOn(t, e.tel, e.tracedPool(t, &tenancytest.Guard{}, 0), server.WithClock(e.clock.now), server.WithPortal(portalConfig(t)))
	me := func(s outsideSession) (statements, finds int, member string) {
		ctx, rec := tenancytest.Record(t.Context())
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/me", nil)
		r.Host, r.RemoteAddr = portalHostA, portalProxy
		r.Header.Set("X-Real-IP", "203.0.113.7")
		r.AddCookie(portalcookie.Cookie(s.cookie))
		w := httptest.NewRecorder()
		traced.h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("me = %d %s", w.Code, w.Body)
		}
		for _, trip := range rec.Trips() {
			for _, sql := range trip.SQL {
				if strings.Contains(sql, "FROM records") {
					finds++
				}
			}
		}
		return rec.Statements(), finds, meMember(t, w)
	}
	customer, finds, member := me(e.sa)
	if finds != 0 || member != "" {
		t.Errorf("a customer: %d reads of records, guest_ticket %q; want none and absent", finds, member)
	}
	if customer != customerMeStatements {
		t.Errorf("a customer's getMe ran %d statements, want the %d it ran before guests", customer, customerMeStatements)
	}
	if n, finds, member := me(unused.outsideSession); n != customer || finds != 0 || member != "null" {
		t.Errorf("an unused guest: %d statements, %d reads of records, guest_ticket %s; want %d, 0, null", n, finds, member, customer)
	}
	if n, finds, _ := me(active.outsideSession); n != customer+1 || finds != 1 {
		t.Errorf("a guest with a ticket: %d statements, %d reads of records; want %d and 1", n, finds, customer+1)
	}
	if w := e.send(t, portalReq{path: "/api/v1/me", host: "nava.test", bearer: "user-a"}); w.Code != http.StatusOK || meMember(t, w) != "" {
		t.Errorf("staff's me = %d %s, want no guest_ticket", w.Code, w.Body)
	}
}

// customerMeStatements is what one getMe of an emailed-code customer sent
// before TICK-1725, counted on 9abfe75a6.
const customerMeStatements = 8
