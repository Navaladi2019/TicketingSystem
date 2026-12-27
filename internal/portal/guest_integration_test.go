//go:build integration

// TICK-1725 (S72 P17-17c; ADR-017 D12, E1-3, E1-10, E2-2, E2-4): starting as a
// guest and coming back with the code. What nava-core does with the session is
// in internal/server/external_guest_integration_test.go.

package portal

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
)

const guestDoc = `{"enabled": true, "methods": {"guest": true}}`

func withConsent(version string) string {
	return `{"enabled": true, "methods": {"guest": true}, "consent": {"version": "` + version + `", "text": "I agree."}}`
}

// newGuestEnv is newEnv with guests on at both tenants.
func newGuestEnv(t *testing.T, change ...func(*Options)) *env {
	t.Helper()
	e := newEnv(t, change...)
	e.settings(t, e.a, guestDoc)
	e.settings(t, e.b, guestDoc)
	return e
}

// testGuestKey is the key of guests' codes from the same secret as testCodeKey.
func testGuestKey(t *testing.T, fill string) guestcode.Key {
	t.Helper()
	k, err := guestcode.ParseKey(base64.StdEncoding.EncodeToString([]byte(strings.Repeat(fill, 32))))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type fields = map[string]string

// guestCall is a call to a guest operation with a fresh solved puzzle.
func (e *env) guestCall(t *testing.T, host, path string, more fields) call {
	t.Helper()
	puzzle, solution := e.solved(t, host)
	f := fields{"puzzle": puzzle, "solution": solution}
	for k, v := range more {
		f[k] = v
	}
	return call{method: http.MethodPost, host: host, path: path, body: body(t, f)}
}

func (e *env) lookup(t *testing.T, host, code string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, e.h, e.guestCall(t, host, "/portal/guest/lookup", fields{"code": code}))
}

// startGuest starts a guest at host and returns the code and the session's value.
func (e *env) startGuest(t *testing.T, host string, consent ...string) (code, session string) {
	t.Helper()
	var more fields
	if len(consent) > 0 {
		more = fields{"consent_version": consent[0]}
	}
	w := e.do(t, e.h, e.guestCall(t, host, "/portal/guest", more))
	return startedGuest(t, w)
}

var guestCodeShape = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{12}$`)

func startedGuest(t *testing.T, w *httptest.ResponseRecorder) (code, session string) {
	t.Helper()
	var got map[string]string
	b := &browser{}
	b.keep(w)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusCreated || len(got) != 1 || !guestCodeShape.MatchString(got["code"]) || b.session() == "" {
		t.Fatalf("start = %d %s, session %q; want 201 with only a code of 12 characters, and a session", w.Code, w.Body, b.session())
	}
	return got["code"], b.session()
}

// guestIn is a guest whose identity is in state, as after their ticket.
func (e *env) guestIn(t *testing.T, tenant uuid.UUID, host, state string, consent ...string) (code string) {
	t.Helper()
	code, _ = e.startGuest(t, host, consent...)
	e.exec(t, "UPDATE external_identity SET state = $3 WHERE tenant_id = $1 AND subject = $2", tenant, e.opts.GuestKey.Subject(tenant, code), state)
	return code
}

// What start writes, and that the code is nowhere in the database or the log.
//
// covers: startPortalGuest 201
func TestStartGuest(t *testing.T) {
	e := newGuestEnv(t)
	older := &http.Cookie{Name: portalcookie.Name, Value: "x"}
	_, first := e.startGuest(t, hostA)
	older.Value = first
	q := e.guestCall(t, hostA, "/portal/guest", nil)
	q.cookies = []*http.Cookie{older}
	code, session := startedGuest(t, e.do(t, e.h, q))
	if session == first || e.count(t, "external_session", e.a) != 2 {
		t.Errorf("%d sessions, want a new one and the older one left alone", e.count(t, "external_session", e.a))
	}

	subject := e.opts.GuestKey.Subject(e.a, code)
	got := scalar[string](t, e, `SELECT concat_ws(' ', p.kind, p.display_name, p.enabled, p.email IS NULL, p.keycloak_user_id IS NULL, i.method, i.state,
			i.customer_id IS NULL, i.email_domain IS NULL, i.connection_id IS NULL, s.expires_at - s.created_at)
		FROM external_identity i JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
		JOIN external_session s ON s.tenant_id = i.tenant_id AND s.identity_id = i.id
		WHERE i.tenant_id = $1 AND i.subject = $2`, e.a, subject)
	if want := "external Guest t t t guest unused t t t 01:00:00"; got != want {
		t.Errorf("rows = %q\nwant   %q", got, want)
	}
	tok, ok := e.opts.SessionKey.Parse(session)
	if !ok || tok.TenantID != e.a {
		t.Error("the cookie does not parse as one of this tenant")
	}
	if n := e.count(t, "external_consent", e.a) + e.count(t, "principals", e.b); n != 0 {
		t.Errorf("%d consents or rows of the other tenant, want none", n)
	}
	e.wantNowhere(t, code)
}

// wantNowhere checks that no row and no log line holds a code.
func (e *env) wantNowhere(t *testing.T, codes ...string) {
	t.Helper()
	for _, code := range codes {
		for _, table := range []string{"principals", "external_identity", "external_consent", "external_bot_proof", "external_session", "external_challenge", "audit_log", "idempotency_keys"} {
			if scalar[bool](t, e, "SELECT EXISTS (SELECT 1 FROM "+table+" x WHERE strpos(upper(x::text), $1) > 0)", code) {
				t.Errorf("%s holds a code", table)
			}
		}
		if strings.Contains(strings.ToUpper(e.log.String()), code) {
			t.Error("the log holds a code")
		}
	}
}

// The code opens the guest it was given to, however it is typed, with a
// session of an hour. It asks for no consent and records none.
//
// covers: lookUpPortalGuest 200
func TestLookUpGuest(t *testing.T) {
	e := newGuestEnv(t)
	code := e.guestIn(t, e.a, hostA, "active")
	e.guestIn(t, e.a, hostA, "active")
	e.settings(t, e.a, withConsent("1"))
	for _, typed := range []string{code, strings.ToLower(code), code[:4] + "-" + code[4:8] + " " + code[8:]} {
		w := e.lookup(t, hostA, typed)
		b := &browser{}
		b.keep(w)
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"status":"signed_in"}` || b.session() == "" {
			t.Fatalf("lookup of %q = %d %s, session %q", typed, w.Code, w.Body, b.session())
		}
		tok, _ := e.opts.SessionKey.Parse(b.session())
		if got := scalar[string](t, e, `SELECT concat_ws(' ', i.subject, s.expires_at - s.created_at) FROM external_session s
			JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id WHERE s.token_hash = $1`, tok.TokenHash[:]); got != e.opts.GuestKey.Subject(e.a, code)+" 01:00:00" {
			t.Errorf("session = %q, want the guest's, for an hour", got)
		}
	}
	if n := e.count(t, "external_consent", e.a); n != 0 {
		t.Errorf("a lookup recorded %d consents", n)
	}
}

// CI-X11: whatever is wrong with a code, the answer is the same, and nothing
// but the spent puzzle is written.
//
// covers: lookUpPortalGuest 401
func TestRefusedGuestCodesLookAlike(t *testing.T) {
	e := newGuestEnv(t)
	good := e.guestIn(t, e.a, hostA, "active")
	disabled, deleted := e.guestIn(t, e.a, hostA, "active"), e.guestIn(t, e.a, hostA, "active")
	person := func(code, set string) {
		e.exec(t, "UPDATE principals SET "+set+" WHERE id = (SELECT principal_id FROM external_identity WHERE subject = $1)", e.opts.GuestKey.Subject(e.a, code))
	}
	person(disabled, "enabled = false")
	person(deleted, "enabled = false, deleted_at = now()")
	// The hash of a guest's code under another way to sign in opens nothing.
	email := guestcode.New()
	e.person(t, e.a, e.opts.GuestKey.Subject(e.a, email), "active", nil)
	replaced := e.guestIn(t, e.a, hostA, "active")
	e.exec(t, "UPDATE external_identity SET subject = $2 WHERE subject = $1", e.opts.GuestKey.Subject(e.a, replaced), e.opts.GuestKey.Subject(e.a, guestcode.New()))

	unspent := func() string { // every row but the spent puzzles
		return regexp.MustCompile(`(?m)^external_bot_proof:.*\n`).ReplaceAllString(e.rows(t), "")
	}
	codes := fields{
		"wrong": guestcode.New(), "empty": "", "too short": good[:11], "too long": good + "0", "not a code": "ÜÜÜÜ-ÜÜÜÜ-ÜÜÜÜ", "very long": strings.Repeat("0", 5000), "a nul": good + "\x00",
		"unused": e.guestIn(t, e.a, hostA, "unused"), "retired": e.guestIn(t, e.a, hostA, "retired"), "pending": e.guestIn(t, e.a, hostA, "pending"),
		"another tenant's": e.guestIn(t, e.b, hostB, "active"), "disabled": disabled, "deleted": deleted, "an email identity's": email, "replaced": replaced,
	}
	before, proofs, from, want := unspent(), e.count(t, "external_bot_proof", e.a), len(e.log.String()), ""
	for name, code := range codes {
		w := e.lookup(t, hostA, code)
		wantProblem(t, name, w, http.StatusUnauthorized, "code_refused")
		if want == "" {
			want = answer(w)
		}
		if got := answer(w); got != want {
			t.Errorf("%s answers differently:\n%s\nwant\n%s", name, got, want)
		}
	}
	if after := unspent(); after != before {
		t.Errorf("a refused code wrote:\n%s\nbefore\n%s", after, before)
	}
	if n := e.count(t, "external_bot_proof", e.a) - proofs; n != len(codes) {
		t.Errorf("%d puzzles spent, want %d", n, len(codes))
	}
	if strings.Contains(e.log.String()[from:], "outside user") {
		t.Error("a refused code wrote a sign-in line")
	}
	if w := e.lookup(t, hostA, good); w.Code != http.StatusOK {
		t.Errorf("the right code = %d %s", w.Code, w.Body)
	}
}

// One puzzle, one request, for both operations: a refused code spends its
// puzzle too, or one puzzle would buy endless guesses.
//
// covers: startPortalGuest 403
// covers: lookUpPortalGuest 403
func TestGuestPuzzleIsSpent(t *testing.T) {
	e := newGuestEnv(t)
	good := e.guestIn(t, e.a, hostA, "active")
	for name, c := range map[string]struct {
		q      call
		status int
	}{
		"start":          {e.guestCall(t, hostA, "/portal/guest", nil), http.StatusCreated},
		"a refused code": {e.guestCall(t, hostA, "/portal/guest/lookup", fields{"code": guestcode.New()}), http.StatusUnauthorized},
		"a right code":   {e.guestCall(t, hostA, "/portal/guest/lookup", fields{"code": good}), http.StatusOK},
	} {
		if w := e.do(t, e.h, c.q); w.Code != c.status {
			t.Fatalf("%s = %d %s, want %d", name, w.Code, w.Body, c.status)
		}
		before := e.rows(t)
		wantProblem(t, name+", the same puzzle again", e.do(t, e.h, c.q), http.StatusForbidden, "bot_proof_refused")
		q := c.q
		q.body = strings.Replace(q.body, `"solution":"`, `"solution":"x`, 1)
		wantProblem(t, name+", not solved", e.do(t, e.h, q), http.StatusForbidden, "bot_proof_refused")
		atB := e.guestCall(t, hostB, c.q.path, fields{"code": good})
		if c.q.path == "/portal/guest" {
			atB = e.guestCall(t, hostB, c.q.path, nil)
		}
		atB.host = hostA
		wantProblem(t, name+", another tenant's puzzle", e.do(t, e.h, atB), http.StatusForbidden, "bot_proof_refused")
		if after := e.rows(t); after != before {
			t.Errorf("%s: a refused puzzle wrote:\n%s\nbefore\n%s", name, after, before)
		}
	}
}

// E1-10: without the current consent, start writes nothing and leaves the
// puzzle unspent; with it, one consent row.
//
// covers: startPortalGuest 422
func TestGuestConsent(t *testing.T) {
	e := newGuestEnv(t)
	e.settings(t, e.a, withConsent("2"))
	q := e.guestCall(t, hostA, "/portal/guest", nil)
	with := func(version string) call {
		p := q
		p.body = strings.TrimSuffix(p.body, "}") + `,"consent_version":` + strconv.Quote(version) + "}"
		return p
	}
	before := e.rows(t)
	for name, c := range map[string]call{"missing": q, "old": with("1"), "empty": with("")} {
		wantProblem(t, name, e.do(t, e.h, c), http.StatusUnprocessableEntity, "consent_required")
	}
	if e.rows(t) != before {
		t.Error("a refusal for consent wrote something")
	}
	startedGuest(t, e.do(t, e.h, with("2")))
	if v := scalar[string](t, e, "SELECT string_agg(version, ',') FROM external_consent WHERE tenant_id = $1", e.a); v != "2" {
		t.Errorf("consents = %s, want 2", v)
	}
}

// With guests off, both look like an address with no portal.
//
// covers: startPortalGuest 404
// covers: lookUpPortalGuest 404
func TestGuestsOff(t *testing.T) {
	e := newGuestEnv(t)
	code := e.guestIn(t, e.a, hostA, "active")
	for _, q := range []call{e.guestCall(t, hostA, "/portal/guest", nil), e.guestCall(t, hostA, "/portal/guest/lookup", fields{"code": code})} {
		for name, doc := range (fields{"guests off": openDoc, "guests off, with a consent text": `{"enabled": true, "methods": {"email": true}, "consent": {"version": "1", "text": "I agree."}}`, "access off": `{"enabled": false, "methods": {"guest": true}}`}) {
			e.settings(t, e.a, doc)
			before := e.rows(t)
			w := e.do(t, e.h, q)
			wantProblem(t, q.path+" "+name, w, http.StatusNotFound, "not_found")
			nobody := q
			nobody.host = "nobody.portal.test"
			if got, want := answer(w), answer(e.do(t, e.h, nobody)); got != want {
				t.Errorf("%s %s:\n%s\nwant, as at an unknown address,\n%s", q.path, name, got, want)
			}
			if e.rows(t) != before {
				t.Errorf("%s %s: wrote", q.path, name)
			}
		}
	}
}

// 10 lookups an hour from one network, right or wrong code alike. The next is
// 429 and writes nothing, so its puzzle still works later.
//
// covers: lookUpPortalGuest 429
func TestGuestLookupLimitOfANetwork(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	e := newGuestEnv(t, func(o *Options) { o.Now = func() time.Time { return now } })
	good := e.guestIn(t, e.a, hostA, "active")
	look := func(ip, code string) call {
		q := e.guestCall(t, hostA, "/portal/guest/lookup", fields{"code": code})
		q.ip = ip
		return q
	}
	unsolved := look("2001:db8:7:7::1", good)
	unsolved.body = strings.Replace(unsolved.body, `"solution":"`, `"solution":"x`, 1)
	for range 5 { // counts for nothing: the puzzle did not pass
		wantProblem(t, "not solved", e.do(t, e.h, unsolved), http.StatusForbidden, "bot_proof_refused")
	}
	for i := range 10 {
		code, want := good, http.StatusOK
		if i%2 == 0 {
			code, want = guestcode.New(), http.StatusUnauthorized
		}
		if w := e.do(t, e.h, look(fmt.Sprintf("2001:db8:7:7::%x", i), code)); w.Code != want {
			t.Fatalf("lookup %d = %d %s, want %d", i+1, w.Code, w.Body, want)
		}
	}
	before, eleventh := e.rows(t), look("2001:db8:7:7:ffff::1", good) // the same /64
	now = now.Add(10 * time.Minute)
	w := e.do(t, e.h, eleventh)
	wantProblem(t, "the 11th", w, http.StatusTooManyRequests, "rate_limited")
	if ra := w.Header().Get("Retry-After"); ra != "3000" {
		t.Errorf("Retry-After = %q, want the 50 minutes left", ra)
	}
	if e.rows(t) != before {
		t.Error("a 429 wrote")
	}
	if w := e.do(t, e.h, look("2001:db8:7:8::1", good)); w.Code != http.StatusOK {
		t.Errorf("another network = %d %s", w.Code, w.Body)
	}
	now = now.Add(50 * time.Minute)
	if w := e.do(t, e.h, eleventh); w.Code != http.StatusOK {
		t.Errorf("an hour later, with the puzzle of the 429 = %d %s", w.Code, w.Body)
	}
}

// 1,000 lookups an hour at one tenant. The next is 429, takes nothing from its
// network's own ten, and another tenant is not affected.
//
// covers: lookUpPortalGuest 429
func TestGuestLookupLimitOfATenant(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	e := newGuestEnv(t, func(o *Options) { o.Now = clock; o.lookups = newLookupLimits(clock) })
	atA, atB := e.guestIn(t, e.a, hostA, "active"), e.guestIn(t, e.b, hostB, "active")
	for i := range 999 { // from other networks, without the database
		if _, err := e.opts.lookups.take(netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64, byte(i / 250), byte(i % 250)}), 32), e.a); err != nil {
			t.Fatalf("lookup %d: %v", i+1, err)
		}
	}
	if w := e.lookup(t, hostA, atA); w.Code != http.StatusOK {
		t.Fatalf("the 1,000th = %d %s", w.Code, w.Body)
	}
	const ip = "203.0.113.50"
	for range 10 {
		q := e.guestCall(t, hostA, "/portal/guest/lookup", fields{"code": atA})
		q.ip = ip
		before := e.rows(t)
		w := e.do(t, e.h, q)
		wantProblem(t, "past the tenant's 1,000", w, http.StatusTooManyRequests, "rate_limited")
		if w.Header().Get("Retry-After") != "3600" {
			t.Errorf("Retry-After = %q, want an hour", w.Header().Get("Retry-After"))
		}
		if e.rows(t) != before {
			t.Error("a 429 wrote")
		}
	}
	now = now.Add(time.Second) // the ceiling's 20 a second
	for i := range 10 {
		q := e.guestCall(t, hostB, "/portal/guest/lookup", fields{"code": atB})
		q.ip = ip
		if w := e.do(t, e.h, q); w.Code != http.StatusOK {
			t.Fatalf("lookup %d at the other tenant from that network = %d %s", i+1, w.Code, w.Body)
		}
	}
}

// A lookup we could not finish does not count.
func TestAFailedLookupDoesNotCount(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	e := newGuestEnv(t, func(o *Options) { o.Now = func() time.Time { return now } })
	code := e.guestIn(t, e.a, hostA, "active")
	h, b := e.breakable(t)
	q := e.guestCall(t, hostA, "/portal/guest/lookup", fields{"code": code})
	q.ip = "203.0.113.51"
	failed := 0
	for n := int64(1); n < 60; n++ {
		b.arm(n)
		w := e.do(t, h, q)
		now = now.Add(time.Second)
		if !b.fired() {
			if w.Code != http.StatusOK {
				t.Fatalf("with no failure, after %d = %d %s", failed, w.Code, w.Body)
			}
			break
		}
		failed++
		b.arm(n) // and once more, so that the failures pass ten
		wantProblem(t, fmt.Sprintf("statement %d", n), e.do(t, h, q), http.StatusInternalServerError, "internal_error")
		b.fired()
	}
	if 2*failed <= 10 {
		t.Errorf("only %d failures, too few to meet the limit", 2*failed)
	}
}

// While an administrator's change holds the tenant's rules, both give up after
// 2 seconds and write nothing. The same request then works.
//
// covers: startPortalGuest 503
// covers: lookUpPortalGuest 503
func TestGuestWaitsForTheRulesOnlySoLong(t *testing.T) {
	e := newGuestEnv(t)
	code := e.guestIn(t, e.a, hostA, "active")
	calls := map[int]call{
		http.StatusCreated: e.guestCall(t, hostA, "/portal/guest", nil),
		http.StatusOK:      e.guestCall(t, hostA, "/portal/guest/lookup", fields{"code": code}),
	}
	_, tx := e.hold(t, e.a)
	before := e.rows(t)
	for _, q := range calls {
		w := e.do(t, e.h, q)
		wantProblem(t, q.path, w, http.StatusServiceUnavailable, "retry_later")
		if w.Header().Get("Retry-After") != "2" {
			t.Errorf("%s: Retry-After = %q, want 2", q.path, w.Header().Get("Retry-After"))
		}
	}
	if e.rows(t) != before {
		t.Error("a 503 wrote")
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	for status, q := range calls {
		if w := e.do(t, e.h, q); w.Code != status {
			t.Errorf("%s afterwards = %d %s, want %d", q.path, w.Code, w.Body, status)
		}
	}
}

// CI-X22 (log part): one line for each, with who, where and how it went.
func TestGuestLog(t *testing.T) {
	e := newGuestEnv(t)
	code, session := e.startGuest(t, hostA)
	subject := e.opts.GuestKey.Subject(e.a, code)
	e.lookup(t, hostA, code) // refused: no ticket yet
	e.exec(t, "UPDATE external_identity SET state = 'active' WHERE subject = $1", subject)
	w := e.lookup(t, hostA, code)
	b := &browser{}
	b.keep(w)
	who := scalar[uuid.UUID](t, e, "SELECT principal_id FROM external_identity WHERE subject = $1", subject).String()
	var got []string
	log := e.log.String()
	for line := range strings.Lines(log) {
		var l map[string]any
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatal(err)
		}
		if m, _ := l["msg"].(string); strings.HasPrefix(m, "outside user") {
			got = append(got, fmt.Sprint(m, "|", l["tenant_id"], "|", l["principal_id"], "|", l["method"], "|", l["result"]))
		}
	}
	at := "|" + e.a.String() + "|" + who + "|guest|"
	if want := []string{"outside user registered" + at + "unused", "outside user signed in" + at + "signed_in"}; !slices.Equal(got, want) {
		t.Errorf("lines = %q\nwant    %q", got, want)
	}
	for _, secret := range []string{code, subject, session, b.session(), strings.Split(b.session(), ".")[1]} {
		if secret == "" || strings.Contains(log, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
	e.wantNowhere(t, code)
}
