//go:build integration

// TICK-1640 (S71 P17-14b; ADR-017-E3 E3-1 to E3-3): the ways into a company
// sign-in, and what the page and a typed address say about one.

package portal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc/oidctest"
)

func (e *env) post(t *testing.T, b *browser, host string, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	w := e.do(t, e.h, call{method: http.MethodPost, path: "/portal/sso/start", host: host, cookies: b.list(), body: body(t, fields)})
	b.keep(w)
	return w
}

// location is the address a 200 of POST /portal/sso/start gives.
func location(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var out map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK || len(out) != 1 {
		t.Fatalf("start = %d %s", w.Code, w.Body)
	}
	return out["location"]
}

func (e *env) attempts(t *testing.T) int {
	t.Helper()
	return scalar[int](t, e, "SELECT count(*) FROM external_login_state")
}

// CI-X24.
//
// covers: continuePortalCompanySignIn 200
// covers: continuePortalCompanySignIn 422
func TestCompanyConsent(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcConsent)
	c, id := e.company(t)
	b := &browser{}

	consent := pageConsent + "?connection=" + id.String()
	for _, extra := range []string{"", "&consent_version=1", "&consent=1&version=1", "&accepted=true"} {
		wantRedirect(t, "start"+extra, e.get(t, b, hostA, "/portal/sso/start?connection="+id.String()+extra), consent)
	}
	unknown := uuid.NewString()
	var want string
	for name, fields := range map[string]map[string]string{
		"no version": {"connection": id.String()}, "an old version": {"connection": id.String(), "consent_version": "0"},
		"no version, unknown connection": {"connection": unknown}, "an old version, unknown connection": {"connection": unknown, "consent_version": "0"},
		"nothing": {},
	} {
		w := e.post(t, b, hostA, fields)
		wantProblem(t, name, w, http.StatusUnprocessableEntity, "consent_required")
		if want == "" {
			want = answer(w)
		}
		if got := answer(w); got != want {
			t.Errorf("%s differs:\n%s\nwant\n%s", name, got, want)
		}
	}
	if n := e.attempts(t); n != 0 || c.Calls().Settings != 0 {
		t.Errorf("%d state rows and %d calls before consent", n, c.Calls().Settings)
	}
	accept := map[string]string{"connection": id.String(), "consent_version": "1"}
	agree := func(b *browser) url.Values {
		return c.Approve(t, location(t, e.post(t, b, hostA, accept)), anaClaims())
	}

	q := agree(b)
	e.settings(t, e.a, strings.Replace(oidcConsent, `"version": "1"`, `"version": "2"`, 1))
	e.refused(t, "the text changed meanwhile", reasonConsent, func() *httptest.ResponseRecorder { return e.back(t, b, hostA, id, q) })
	e.settings(t, e.a, oidcConsent)

	wantRedirect(t, "accepted", e.back(t, b, hostA, id, agree(b)), pageDone)
	if got := scalar[string](t, e, "SELECT string_agg(version, ' ') FROM external_consent"); got != "1" {
		t.Errorf("consent rows = %q, want one for version 1", got)
	}

	e.change(t, "DELETE FROM external_consent")
	q = agree(b)
	e.settings(t, e.a, oidcClosed)
	wantRedirect(t, "the text removed meanwhile", e.back(t, b, hostA, id, q), pageDone)
	if n := e.count(t, "external_consent", e.a); n != 0 {
		t.Errorf("%d consent rows for no text", n)
	}
	if page := e.begin(t, b, hostA, id); !strings.HasPrefix(page, c.Issuer+"/authorize?") {
		t.Errorf("without a text the start leads to %s", page)
	}
	// A version nobody asked for is not kept.
	location(t, e.post(t, b, hostA, accept))
	if n := scalar[int](t, e, "SELECT count(*) FROM external_login_state WHERE consent_version IS NOT NULL AND used_at IS NULL"); n != 0 {
		t.Errorf("%d state rows with a version of no text", n)
	}
}

// CI-X27: whatever is wrong with the connection, the answer is one.
func TestUnusableConnections(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	e.settings(t, e.b, oidcOpen)
	c := oidctest.New(t)
	e.reach(t, "", c)
	off, dark := e.customer(t, e.a, "off.example"), e.customer(t, e.a, "dark.example")
	disabled, ofOff := e.connect(t, e.a, c.Issuer, conn{customer: &dark}), e.connect(t, e.a, c.Issuer, conn{customer: &off})
	atB, own := e.connect(t, e.b, c.Issuer, conn{admits: true}), e.connect(t, e.a, c.Issuer, conn{admits: true, listed: true})
	e.change(t, "UPDATE external_connection SET enabled = false WHERE id = $1", disabled)
	e.change(t, "UPDATE external_customer SET enabled = false WHERE id = $1", off)
	try := func(name, id string) {
		t.Helper()
		from := len(e.log.String())
		wantRedirect(t, "GET "+name, e.get(t, &browser{}, hostA, "/portal/sso/start?connection="+url.QueryEscape(id)), pageFailed)
		e.wantReason(t, name, from, reasonConnectionOff)
		w := e.post(t, &browser{}, hostA, map[string]string{"connection": id})
		if got := location(t, w); got != pageFailed || len(w.Result().Cookies()) != 0 {
			t.Errorf("POST %s = %s", name, got)
		}
	}
	for name, id := range map[string]string{
		"unknown": uuid.NewString(), "malformed": "x", "empty": "", "disabled": disabled.String(), "of a customer company that is off": ofOff.String(),
		"another tenant's": atB.String(), "the nil id": uuid.Nil.String(), "in capitals": strings.ToUpper(own.String()),
	} {
		try(name, id)
	}
	if got := location(t, e.post(t, &browser{}, hostA, map[string]string{})); got != pageFailed {
		t.Errorf("POST with no id = %s", got)
	}
	e.settings(t, e.a, openDoc) // company sign-in off
	try("with the method off", own.String())
	if n := e.attempts(t); n != 0 || c.Calls() != (oidctest.Calls{}) {
		t.Errorf("%d state rows, calls %+v", n, c.Calls())
	}
}

func TestStartKeepsTheBrowser(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	c, id := e.company(t)
	b := &browser{}
	code := e.code(t, b, hostA, "ben@else.example")
	before := b.cookies[browserCookieName].Value
	e.begin(t, b, hostA, id)
	location(t, e.post(t, b, hostA, map[string]string{"connection": id.String()}))
	if got := b.cookies[browserCookieName].Value; got != before {
		t.Error("the browser cookie changed")
	}
	if w := e.verify(t, b, hostA, "ben@else.example", code); w.Code != http.StatusOK {
		t.Errorf("a code asked for earlier = %d %s", w.Code, w.Body)
	}
	// Each start is an attempt of its own, ten minutes long, with nothing of a
	// person in it.
	if n := e.attempts(t); n != 2 {
		t.Errorf("%d state rows, want 2", n)
	}
	if got := scalar[string](t, e, "SELECT string_agg(DISTINCT (expires_at - created_at)::text, ' ') FROM external_login_state"); got != "00:10:00" {
		t.Errorf("a state lives %s", got)
	}
	_ = c
}

// CI-X25.
//
// covers: requestPortalCode 200
func TestTypedAddress(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	e.settings(t, e.b, oidcOpen)
	_, id := e.company(t)
	e.person(t, e.a, "known@acme.example", stateActive, nil)
	atB := e.customer(t, e.b, "only-b.example")
	e.connect(t, e.b, "https://b.example", conn{customer: &atB})

	var want string
	for _, who := range []string{"known@acme.example", "unknown@acme.example", "ANY+tag@Acme.Example"} {
		w := e.ask(t, &browser{}, hostA, who)
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"connection":"`+id.String()+`"}` {
			t.Errorf("%s = %d %s", who, w.Code, w.Body)
		}
		if want == "" {
			want = answer(w)
		}
		if got := answer(w); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", who, got, want)
		}
	}
	if n := e.count(t, "external_challenge", e.a) + e.count(t, "external_code_day", e.a) + len(e.mail.take()); n != 0 {
		t.Errorf("%d challenges, days and mails", n)
	}
	// The puzzle is spent.
	puzzle, solution := e.solved(t, hostA)
	q := call{method: http.MethodPost, path: "/portal/code", body: body(t, map[string]string{"email": "a@acme.example", "puzzle": puzzle, "solution": solution})}
	if w := e.do(t, e.h, q); w.Code != http.StatusOK {
		t.Errorf("a fresh puzzle = %d", w.Code)
	}
	wantProblem(t, "a reused puzzle", e.do(t, e.h, q), http.StatusForbidden, "bot_proof_refused")

	// No connection is reached: the same bytes as for any address.
	plain := answer(e.ask(t, &browser{}, hostA, "x@else.example"))
	if !strings.HasPrefix(plain, "202\n") {
		t.Fatalf("an address with no connection = %s", plain)
	}
	same := func(name, address string) {
		t.Helper()
		e.later(t, "2 minutes")
		if got := answer(e.ask(t, &browser{}, hostA, address)); got != plain {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, plain)
		}
	}
	same("connected only at another tenant", "x@only-b.example")
	for _, tc := range []struct{ name, change, restore string }{
		{"method off", `UPDATE external_access_settings SET doc = jsonb_set(doc, '{methods,oidc}', 'false')`, `UPDATE external_access_settings SET doc = jsonb_set(doc, '{methods,oidc}', 'true')`},
		{"domain blocked", `UPDATE external_access_settings SET doc = doc || '{"blocked_domains": ["acme.example"]}'`, `UPDATE external_access_settings SET doc = doc - 'blocked_domains'`},
		{"customer company off", "UPDATE external_customer SET enabled = false", "UPDATE external_customer SET enabled = true"},
		{"connection off", "UPDATE external_connection SET enabled = false", "UPDATE external_connection SET enabled = true"},
	} {
		e.change(t, tc.change)
		same(tc.name, "unknown@acme.example")
		e.change(t, tc.restore)
	}
}

// E3-2: while a domain's connection is sso_only, no emailed code works there,
// even with company sign-in off.
func TestCompanyOnlyDomainGetsNoCode(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, openDoc) // company sign-in off
	_, id := e.company(t)
	e.person(t, e.a, "known@acme.example", stateActive, nil)
	b := &browser{}
	code := e.code(t, b, hostA, "known@acme.example")
	e.change(t, "UPDATE external_connection SET sso_only = true WHERE id = $1", id)
	wantProblem(t, "a code sent before", e.verify(t, b, hostA, "known@acme.example", code), http.StatusUnauthorized, "code_refused")
	e.later(t, "2 minutes")
	e.mail.take()
	plain := answer(e.ask(t, &browser{}, hostA, "x@else.example"))
	if len(e.mail.take()) != 1 {
		t.Fatal("no mail for another domain")
	}
	for _, who := range []string{"known@acme.example", "new@acme.example"} {
		if got := answer(e.ask(t, &browser{}, hostA, who)); got != plain {
			t.Errorf("%s:\n%s\nwant\n%s", who, got, plain)
		}
		if n := len(e.mail.take()); n != 0 {
			t.Errorf("%s got a code", who)
		}
	}
	// Off again, or with the connection off, codes are back.
	e.change(t, "UPDATE external_connection SET enabled = false")
	e.later(t, "2 minutes")
	e.signIn(t, &browser{}, hostA, "known@acme.example")
	if n := e.count(t, "external_session", e.a); n != 1 {
		t.Errorf("%d sessions, want 1", n)
	}
}

// CI-X26: the page learns the tenant's own setting and its listed buttons, never
// whether an unlisted connection exists.
func TestConfigCompanySignIn(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	config := func() string {
		w := e.get(t, &browser{}, hostA, "/portal/config")
		if w.Code != http.StatusOK {
			t.Fatalf("config = %d", w.Code)
		}
		return w.Body.String()
	}
	none := config()
	if !strings.Contains(none, `"company_sign_in":true`) || !strings.Contains(none, `"sign_in_buttons":[]`) {
		t.Errorf("config = %s", none)
	}
	customer := e.customer(t, e.a, "acme.example")
	e.connect(t, e.a, "https://one.example", conn{customer: &customer})
	e.connect(t, e.a, "https://two.example", conn{})
	e.connect(t, e.b, "https://three.example", conn{listed: true, name: "Of B"})
	off := e.connect(t, e.a, "https://four.example", conn{listed: true, name: "Off"})
	e.change(t, "UPDATE external_connection SET enabled = false WHERE id = $1", off)
	if got := config(); got != none {
		t.Errorf("an unlisted connection shows:\n%s\nwant\n%s", got, none)
	}
	z, a := e.connect(t, e.a, "https://five.example", conn{listed: true, name: "Zeta"}), e.connect(t, e.a, "https://six.example", conn{listed: true, admits: true, name: "Alpha"})
	if got, want := config(), `"sign_in_buttons":[{"id":"`+a.String()+`","label":"Alpha"},{"id":"`+z.String()+`","label":"Zeta"}]`; !strings.Contains(got, want) {
		t.Errorf("config = %s, want %s", got, want)
	}
	e.settings(t, e.a, openDoc)
	if got := config(); !strings.Contains(got, `"company_sign_in":false`) || !strings.Contains(got, `"sign_in_buttons":[]`) {
		t.Errorf("with the method off, config = %s", got)
	}
}

// A tenant's lock held for long holds up nobody else, and costs nobody a try.
//
// covers: verifyPortalCode 503
func TestLockHeldTooLong(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	c, id := e.company(t)
	b, viaCompany := &browser{}, &browser{}
	code := e.code(t, b, hostA, "ben@else.example")
	q := c.Approve(t, e.begin(t, viaCompany, hostA, id), anaClaims())
	_, tx := e.hold(t, e.a)

	before := e.rows(t)
	start := time.Now()
	waiting := make(chan *httptest.ResponseRecorder, 6)
	cookies := b.list()
	for range cap(waiting) { // more than there are database connections
		go func() {
			waiting <- e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code/verify", cookies: cookies, body: body(t, map[string]string{"email": "ben@else.example", "code": code})})
		}()
	}
	if w := e.get(t, &browser{}, hostB, "/portal/config"); w.Code != http.StatusOK {
		t.Errorf("another tenant's config = %d", w.Code)
	}
	for range cap(waiting) {
		w := <-waiting
		wantProblem(t, "verify while the lock is held", w, http.StatusServiceUnavailable, "retry_later")
		if w.Header().Get("Retry-After") != "2" {
			t.Errorf("Retry-After = %q", w.Header().Get("Retry-After"))
		}
	}
	if d := time.Since(start); d > 9*time.Second {
		t.Errorf("waited %s", d)
	}
	if !strings.Contains(e.log.String(), "lock timeout") {
		t.Error("the log does not say why")
	}
	if after := e.rows(t); after != before {
		t.Errorf("a try was used:\n%s\nbefore\n%s", after, before)
	}
	people, from := e.people(t), len(e.log.String())
	wantRedirect(t, "callback while the lock is held", e.back(t, viaCompany, hostA, id, q), pageUnreachable+"?connection="+id.String())
	e.wantReason(t, "callback while the lock is held", from, reasonUnreachable)
	if e.people(t) != people {
		t.Error("the callback wrote")
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w := e.verify(t, b, hostA, "ben@else.example", code); w.Code != http.StatusOK {
		t.Errorf("verify afterwards = %d %s", w.Code, w.Body)
	}
	// The bound was the transaction's own.
	conn, err := e.opts.Pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var left string
	if err := conn.QueryRow(t.Context(), "SHOW lock_timeout").Scan(&left); err != nil || left != "0" {
		t.Errorf("lock_timeout = %q, %v on a returned connection", left, err)
	}
}
