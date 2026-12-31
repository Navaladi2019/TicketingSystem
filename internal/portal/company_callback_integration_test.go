//go:build integration

// TICK-1640 (S71 P17-14b; ADR-017 D11, ADR-017-E3 E3-4 to E3-8): coming back
// from a company, against real PostgreSQL and fake companies.

package portal

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc/oidctest"
)

// covers: startPortalCompanySignIn 302
// covers: finishPortalCompanySignIn 302
func TestCompanySignIn(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	b := &browser{}
	page := e.begin(t, b, hostA, id)
	u, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := u.Query().Get("redirect_uri"), "https://"+hostA+"/portal/sso/callback/"+id.String(); got != want {
		t.Errorf("redirect_uri = %s, want %s", got, want)
	}
	if cookie := b.cookies[browserCookieName]; cookie == nil || cookie.SameSite != http.SameSiteLaxMode || !cookie.Secure || !cookie.HttpOnly {
		t.Errorf("browser cookie = %+v", cookie)
	}
	q := c.Approve(t, page, anaClaims())
	q.Set("iss", c.Issuer) // a company may say who it is
	q.Set("extra", "ignored")
	wantRedirect(t, "first sign-in", e.back(t, b, hostA, id, q), pageDone)
	if !e.sessionWorks(t, b, hostA) {
		t.Error("nava-core refuses the session")
	}
	if row := scalar[string](t, e, `SELECT method || ' ' || (connection_id = $1)::text || ' ' || subject || ' ' || email_domain || ' ' || state || ' ' || (customer_id IS NOT NULL)::text
		FROM external_identity WHERE tenant_id = $2`, id, e.a); row != "oidc true ana-1 acme.example active true" {
		t.Errorf("identity = %s", row)
	}

	// The same person comes back, with another address at the company, which
	// replaces the stored one (ADR-017-E5 E5-1).
	wantRedirect(t, "second sign-in", e.throughCompany(t, &browser{}, hostA, id, c, anaClaims(map[string]any{"email": "ANA.NEW@acme.example"})), pageDone)
	if n, s := e.count(t, "external_identity", e.a), e.count(t, "external_session", e.a); n != 1 || s != 2 {
		t.Errorf("%d people and %d sessions, want 1 and 2", n, s)
	}
	if got := scalar[string](t, e, "SELECT email FROM principals WHERE tenant_id = $1 AND kind = 'external'", e.a); got != "ana.new@acme.example" {
		t.Errorf("stored address = %s, want the one in use now", got)
	}
}

// RFC-039 section 5: 8 hours after a company sign-in, 168 after a code.
func TestSessionLength(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	c, id := e.company(t)
	length := func() string {
		return scalar[string](t, e, "SELECT string_agg((extract(epoch FROM expires_at - created_at)/3600)::int::text, ' ') FROM external_session WHERE tenant_id = $1", e.a)
	}
	wantRedirect(t, "company", e.throughCompany(t, &browser{}, hostA, id, c, anaClaims()), pageDone)
	if got := length(); got != "8" {
		t.Errorf("a company session lasts %s hours, want 8", got)
	}
	e.change(t, "DELETE FROM external_session")
	e.signIn(t, &browser{}, hostA, "ben@else.example")
	if got := length(); got != "168" {
		t.Errorf("an emailed-code session lasts %s hours, want 168", got)
	}
}

// CI-X8, E3-5: Mallory runs company A's system and Bob works at company B,
// both connected to one tenant. Bob starts a sign-in for A; A passes him on to
// B's real page with the values of Mallory's own sign-in for B. B sends Bob
// back to B's address with a real code of his.
func TestMixUp(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	evil, honest := oidctest.New(t), oidctest.New(t)
	ca, cb := e.customer(t, e.a, "evil.example"), e.customer(t, e.a, "honest.example")
	idA, idB := e.connect(t, e.a, evil.Issuer, conn{customer: &ca}), e.connect(t, e.a, honest.Issuer, conn{customer: &cb})
	e.reach(t, "", evil, honest)
	bobClaims := map[string]any{"sub": "bob", "email": "bob@honest.example"}

	mallory, bob := &browser{}, &browser{}
	malloryAtB := e.begin(t, mallory, hostA, idB)
	bobAtA, err := url.Parse(e.begin(t, bob, hostA, idA))
	if err != nil {
		t.Fatal(err)
	}
	bobState := bobAtA.Query().Get("state")

	// A swaps in Bob's own state, so that his browser accepts the answer.
	stolen := honest.Approve(t, malloryAtB, bobClaims)
	mixed := url.Values{"code": stolen["code"], "state": {bobState}}
	before := evil.Calls()
	e.refused(t, "Bob, back at B's address with A's state", reasonState, func() *httptest.ResponseRecorder { return e.back(t, bob, hostA, idB, mixed) })
	// Without the swap, the state is not of Bob's browser.
	e.refused(t, "Bob, back at B's address with Mallory's state", reasonState, func() *httptest.ResponseRecorder { return e.back(t, bob, hostA, idB, stolen) })

	if after := evil.Calls(); after != before {
		t.Errorf("A's system got requests: %+v, before %+v", after, before)
	}
	if n := honest.Calls().Token; n != 0 {
		t.Errorf("B's token address got %d requests", n)
	}
	if n := scalar[int](t, e, "SELECT count(*) FROM external_login_state WHERE used_at IS NOT NULL"); n != 0 {
		t.Errorf("%d state rows used, want Bob's and Mallory's both unused", n)
	}
	if n := e.count(t, "external_session", e.a); n != 0 {
		t.Errorf("%d sessions", n)
	}
	// Bob's own attempt at A still works for A.
	wantRedirect(t, "the attempt at A", e.back(t, bob, hostA, idA, evil.Approve(t, bobAtA.String(), map[string]any{"sub": "b", "email": "b@evil.example"})), pageDone)
}

// CI-X8 and CI-X27: every refusal is the same 302, writes nothing and is named
// only in the log.
func TestCallbackRefusals(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	e.settings(t, e.b, oidcClosed)
	c, id := e.company(t)
	atB := e.customer(t, e.b, "acme.example")
	idB := e.connect(t, e.b, c.Issuer, conn{customer: &atB})
	other := e.customer(t, e.a, "other.example")
	idOther := e.connect(t, e.a, c.Issuer, conn{customer: &other})

	type try struct {
		b    *browser
		q    url.Values
		id   uuid.UUID
		host string
	}
	for _, tc := range []struct {
		name, reason string
		claims       map[string]any
		change       func(x *try)
	}{
		{"no state", reasonState, nil, func(x *try) { x.q.Del("state") }},
		{"two states", reasonState, nil, func(x *try) { x.q.Add("state", x.q.Get("state")) }},
		{"another state", reasonState, nil, func(x *try) { x.q.Set("state", newBrowserValue()) }},
		{"a state that is none", reasonState, nil, func(x *try) { x.q.Set("state", "x") }},
		{"no browser cookie", reasonState, nil, func(x *try) { x.b = &browser{} }},
		{"another browser", reasonState, nil, func(x *try) { x.b = &browser{}; x.b.keepBrowser(newBrowserValue()) }},
		{"another connection", reasonState, nil, func(x *try) { x.id = idOther }},
		{"an unknown connection", reasonState, nil, func(x *try) { x.id = uuid.New() }},
		{"started at A, finished at B", reasonState, nil, func(x *try) { x.host, x.id = hostB, idB }},
		{"expired", reasonState, nil, func(*try) {
			e.exec(t, "UPDATE external_login_state SET created_at = created_at - interval '10 minutes', expires_at = expires_at - interval '10 minutes'")
		}},
		{"cancelled", reasonCompanyError, nil, func(x *try) { x.q.Del("code"); x.q.Set("error", "access_denied") }},
		{"an error beside a code", reasonCompanyError, nil, func(x *try) { x.q.Set("error", "") }},
		{"a wrong iss", reasonCompanyError, nil, func(x *try) { x.q.Set("iss", "https://other.example") }},
		{"two iss", reasonCompanyError, nil, func(x *try) { x.q["iss"] = []string{c.Issuer, c.Issuer} }},
		{"no code", reasonToken, nil, func(x *try) { x.q.Del("code") }},
		{"a code of nobody", reasonToken, nil, func(x *try) { x.q.Set("code", "guess") }},
		{"a token of another issuer", reasonToken, map[string]any{"iss": "https://other.example"}, nil},
		{"a wrong nonce", reasonToken, map[string]any{"nonce": "other"}, nil},
		{"another audience", reasonToken, map[string]any{"aud": "other"}, nil},
		{"an expired token", reasonToken, map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}, nil},
		{"no email", reasonDomain, map[string]any{"email": nil}, nil},
		{"a malformed email", reasonDomain, map[string]any{"email": "ana"}, nil},
		{"an email outside the accepted domains", reasonDomain, map[string]any{"email": "ana@else.example"}, nil},
		{"an email at another customer company", reasonDomain, map[string]any{"email": "ana@other.example"}, nil},
		{"a subdomain", reasonDomain, map[string]any{"email": "ana@sub.acme.example"}, nil},
	} {
		b := &browser{}
		q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims(tc.claims))
		x := try{b: b, q: q, id: id, host: hostA}
		if tc.change != nil {
			tc.change(&x)
		}
		calls := c.Calls()
		e.refused(t, tc.name, tc.reason, func() *httptest.ResponseRecorder { return e.back(t, x.b, x.host, x.id, x.q) })
		if after := c.Calls(); (tc.reason == reasonState || tc.reason == reasonCompanyError) && after != calls {
			t.Errorf("%s: the company was called", tc.name)
		}
	}

	// Another browser's try leaves the row usable by the right one; a replay
	// finds it used.
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
	stranger := &browser{}
	stranger.keepBrowser(newBrowserValue())
	e.refused(t, "a stranger first", reasonState, func() *httptest.ResponseRecorder { return e.back(t, stranger, hostA, id, q) })
	wantRedirect(t, "then the right browser", e.back(t, b, hostA, id, q), pageDone)
	e.refused(t, "a replayed callback", reasonState, func() *httptest.ResponseRecorder { return e.back(t, b, hostA, id, q) })

	if log := e.log.String(); strings.Contains(log, "company-error-text") || strings.Contains(log, "invalid_grant") {
		t.Error("the log quotes the company")
	}
}

// Ids that no route should ever turn into a 400, a 404 or the page.
func TestCallbackWithoutAnID(t *testing.T) {
	e := newEnv(t, func(o *Options) {
		o.Page = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("the page")) })
	})
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims()).Encode()
	for _, path := range []string{
		"", "/", "/x", "/" + id.String() + "/", "/" + id.String() + "/more", "/%2f", "/" + strings.ToUpper(id.String()), "/{" + id.String() + "}", "/urn:uuid:" + id.String(),
	} {
		wantRedirect(t, "callback"+path, e.get(t, b, hostA, "/portal/sso/callback"+path+"?"+q), pageFailed)
	}
	for _, query := range []string{"", "?" + "connection=", "?connection=x", "?connection=" + id.String() + "&connection=" + id.String(), "?connection=%zz", "?;"} {
		wantRedirect(t, "start"+query, e.get(t, &browser{}, hostA, "/portal/sso/start"+query), pageFailed)
	}
	if w := e.get(t, b, hostA, "/portal/sso/callbacks"); w.Body.String() != "the page" {
		t.Errorf("a path of the page = %d %s", w.Code, w.Body)
	}
	if w := e.do(t, e.h, call{method: http.MethodPost, path: "/portal/sso/callback/" + id.String()}); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST to the callback = %d", w.Code)
	}
	wantRedirect(t, "and with the id", e.get(t, b, hostA, "/portal/sso/callback/"+id.String()+"?"+q+"&%zz=1&;"), pageDone)
}

func TestTwoCallbacksAtOnce(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
	cookies := b.list()
	to := make([]string, 6)
	var wg sync.WaitGroup
	for i := range to {
		wg.Go(func() {
			w := e.do(t, e.h, call{method: http.MethodGet, path: "/portal/sso/callback/" + id.String() + "?" + q.Encode(), cookies: cookies})
			to[i] = w.Header().Get("Location")
		})
	}
	wg.Wait()
	if n := strings.Count(strings.Join(to, " "), pageDone); n != 1 || e.count(t, "external_session", e.a) != 1 {
		t.Errorf("answers %q, %d sessions, want one of each", to, e.count(t, "external_session", e.a))
	}
	// The company refuses a code sent twice; ours must not get that far.
	if n := c.Calls().Token; n != 1 {
		t.Errorf("the company was asked %d times, want once", n)
	}

	// Two attempts of a new person at once make one person.
	var qs [4]url.Values
	var bs [4]*browser
	for i := range qs {
		bs[i] = &browser{}
		qs[i] = c.Approve(t, e.begin(t, bs[i], hostA, id), map[string]any{"sub": "new", "email": "new@acme.example"})
	}
	for i := range qs {
		wg.Go(func() { wantRedirect(t, "a first sign-in", e.back(t, bs[i], hostA, id, qs[i]), pageDone) })
	}
	wg.Wait()
	if n := scalar[int](t, e, "SELECT count(*) FROM external_identity WHERE subject = 'new'"); n != 1 {
		t.Errorf("%d people, want 1", n)
	}
}

// E3-4 step 4: what changed while the person was at the company.
func TestRulesChangedDuringASignIn(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	wantRedirect(t, "known person", e.throughCompany(t, &browser{}, hostA, id, c, anaClaims()), pageDone)
	for _, tc := range []struct {
		name, reason, change, restore string
	}{
		{"connection disabled", reasonConnectionOff, "UPDATE external_connection SET enabled = false", "UPDATE external_connection SET enabled = true"},
		{"issuer changed", reasonConnectionOff, "UPDATE external_connection SET issuer = issuer || '/x'", "UPDATE external_connection SET issuer = left(issuer, -2)"},
		{"client id changed", reasonConnectionOff, "UPDATE external_connection SET client_id = client_id || 'x'", "UPDATE external_connection SET client_id = left(client_id, -1)"},
		{"customer company off", reasonConnectionOff, "UPDATE external_customer SET enabled = false", "UPDATE external_customer SET enabled = true"},
		{"method off", reasonConnectionOff, `UPDATE external_access_settings SET doc = jsonb_set(doc, '{methods,oidc}', 'false')`, `UPDATE external_access_settings SET doc = jsonb_set(doc, '{methods,oidc}', 'true')`},
		{"domain blocked", reasonDomain, `UPDATE external_access_settings SET doc = doc || '{"blocked_domains": ["acme.example"]}'`, `UPDATE external_access_settings SET doc = doc - 'blocked_domains'`},
		{"domain removed", reasonDomain, "UPDATE external_customer_domain SET domain = 'gone.example'", "UPDATE external_customer_domain SET domain = 'acme.example'"},
		{"person disabled", reasonPerson, "UPDATE principals SET enabled = false WHERE kind = 'external'", "UPDATE principals SET enabled = true WHERE kind = 'external'"},
		{"person deleted", reasonPerson, "UPDATE principals SET deleted_at = now(), enabled = false WHERE kind = 'external'", "UPDATE principals SET deleted_at = NULL, enabled = true WHERE kind = 'external'"},
		{"person retired", reasonPerson, "UPDATE external_identity SET state = 'retired'", "UPDATE external_identity SET state = 'active'"},
		{"person unused", reasonPerson, "UPDATE external_identity SET state = 'unused'", "UPDATE external_identity SET state = 'active'"},
		{"consent text added", reasonConsent, `UPDATE external_access_settings SET doc = doc || '{"consent": {"version": "1", "text": "I agree."}}'`, `UPDATE external_access_settings SET doc = doc - 'consent'`},
	} {
		b := &browser{}
		page := e.begin(t, b, hostA, id)
		if !strings.HasPrefix(page, c.Issuer) {
			t.Fatalf("%s: start leads to %s", tc.name, page)
		}
		q := c.Approve(t, page, anaClaims())
		if tc.name == "issuer changed" || tc.name == "client id changed" {
			// Between step 1 and step 4: during the call to the company.
			c.Before("/token", func() { e.change(t, tc.change) })
		} else {
			e.change(t, tc.change)
		}
		e.refused(t, tc.name, tc.reason, func() *httptest.ResponseRecorder { return e.back(t, b, hostA, id, q) })
		e.change(t, tc.restore)
		c.Before("/token", nil)
	}
	wantRedirect(t, "all as before", e.throughCompany(t, &browser{}, hostA, id, c, anaClaims()), pageDone)
}

// CI-X9: a change that waits for the lock, or is committed first, leaves no
// session that works. sso_only is about emailed codes only.
func TestSwitchesRacingASignIn(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
	w := e.whileHeld(t, e.a, "UPDATE external_connection SET enabled = false WHERE id = $1", []any{id}, func() *httptest.ResponseRecorder { return e.back(t, b, hostA, id, q) })
	wantRedirect(t, "disabled during a callback", w, pageFailed)
	if n := e.count(t, "external_session", e.a); n != 0 {
		t.Errorf("%d sessions", n)
	}
	e.change(t, "UPDATE external_connection SET enabled = true")

	// The change comes just after: the session's next request fails.
	b = &browser{}
	wantRedirect(t, "before the change", e.throughCompany(t, b, hostA, id, c, anaClaims()), pageDone)
	if !e.sessionWorks(t, b, hostA) {
		t.Fatal("no working session")
	}
	e.change(t, "UPDATE external_connection SET enabled = false")
	if e.sessionWorks(t, b, hostA) {
		t.Error("the session survives its connection")
	}
	// With the connection off, the domain gets codes; one is on its way when
	// the connection comes back as company sign-in only.
	coder := &browser{}
	code := e.code(t, coder, hostA, "ben@acme.example")
	cookies := coder.list()
	w = e.whileHeld(t, e.a, "UPDATE external_connection SET enabled = true, sso_only = true WHERE id = $1", []any{id}, func() *httptest.ResponseRecorder {
		return e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code/verify", cookies: cookies, body: body(t, map[string]string{"email": "ben@acme.example", "code": code})})
	})
	wantProblem(t, "sso_only during a verify", w, http.StatusUnauthorized, "code_refused")

	e.change(t, "UPDATE external_connection SET sso_only = false")
	b = &browser{}
	q = c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
	w = e.whileHeld(t, e.a, "UPDATE external_connection SET sso_only = true WHERE id = $1", []any{id}, func() *httptest.ResponseRecorder { return e.back(t, b, hostA, id, q) })
	wantRedirect(t, "sso_only during a callback", w, pageDone)
	if !e.sessionWorks(t, b, hostA) {
		t.Error("sso_only ended a company session")
	}
}

// CI-X27: the company does not answer.
func TestCompanyUnreachable(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	unreachable := pageUnreachable + "?connection=" + id.String()
	down := func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "company-error-text", http.StatusBadGateway)
	}
	const settings = "/.well-known/openid-configuration"

	c.Answer(settings, down)
	before, from := e.rows(t), len(e.log.String())
	wantRedirect(t, "start, settings 502", e.get(t, &browser{}, hostA, "/portal/sso/start?connection="+id.String()), unreachable)
	e.wantReason(t, "start", from, reasonUnreachable)
	c.Answer(settings, nil)
	wantRedirect(t, "start again within 30 seconds", e.get(t, &browser{}, hostA, "/portal/sso/start?connection="+id.String()), unreachable)
	if n := c.Calls().Settings; n != 1 {
		t.Errorf("%d calls, want 1", n)
	}
	if after := e.rows(t); after != before {
		t.Error("a start that reached nobody wrote a row")
	}

	for name, answer := range map[string]http.HandlerFunc{"token 502": down, "token stalls": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }} {
		e.reach(t, "", c)
		b := &browser{}
		q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
		c.Answer("/token", answer)
		people, from := e.people(t), len(e.log.String())
		wantRedirect(t, name, e.back(t, b, hostA, id, q), unreachable)
		e.wantReason(t, name, from, reasonUnreachable)
		if e.people(t) != people {
			t.Errorf("%s: something was written", name)
		}
		c.Answer("/token", nil)
	}
	// The settings are gone by the time of the callback.
	e.reach(t, "", c)
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
	e.reach(t, "", c)
	c.Answer(settings, down)
	wantRedirect(t, "callback, settings 502", e.back(t, b, hostA, id, q), unreachable)
	if strings.Contains(e.log.String(), "company-error-text") {
		t.Error("the log quotes the company")
	}
}

// Each call has 5 seconds, the whole request 10.
func TestCallbackTakesTenSeconds(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
	e.reach(t, "", c) // the settings are read again
	slow := func() { time.Sleep(4 * time.Second) }
	for _, path := range []string{"/.well-known/openid-configuration", "/token", "/keys"} {
		c.Before(path, slow)
	}
	start := time.Now()
	wantRedirect(t, "three slow answers", e.back(t, b, hostA, id, q), pageUnreachable+"?connection="+id.String())
	if d := time.Since(start); d < 9*time.Second || d > 11500*time.Millisecond {
		t.Errorf("took %s, want 10 seconds", d)
	}
}

// E3-7: a slow company holds nobody else up, and no database connection is
// held while we wait for one.
func TestSlowCompanyHoldsNobodyUp(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	release, arrived := make(chan struct{}), make(chan struct{}, 20)
	c.Before("/.well-known/openid-configuration", func() { arrived <- struct{}{}; <-release })
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if w := e.get(t, &browser{}, hostA, "/portal/sso/start?connection="+id.String()); !strings.HasPrefix(w.Header().Get("Location"), c.Issuer) {
				t.Errorf("start = %d to %s", w.Code, w.Header().Get("Location"))
			}
		})
	}
	<-arrived
	eventually(t, "every start waiting without a connection", func() bool { return e.opts.Pool.Stat().AcquiredConns() == 0 })
	if w := e.get(t, &browser{}, hostB, "/portal/config"); w.Code != http.StatusOK {
		t.Errorf("another tenant's config = %d", w.Code)
	}
	close(release)
	wg.Wait()
	if n := c.Calls().Settings; n != 1 {
		t.Errorf("%d calls for ten starts, want 1", n)
	}
	for _, path := range []string{"/token", "/keys"} {
		c.Before(path, func() {
			if n := e.opts.Pool.Stat().AcquiredConns(); n != 0 {
				t.Errorf("%s was called with %d database connections held", path, n)
			}
		})
	}
	wantRedirect(t, "sign-in", e.throughCompany(t, &browser{}, hostA, id, c, anaClaims()), pageDone)
}

// CI-X12 through the handler, with the client production uses.
func TestCompanyAtAPrivateAddress(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	c, id := e.company(t)
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
	calls := c.Calls()
	e.opts.Companies = testCompanies(t, guardedClient(t), "")
	e.h = e.handler(t, e.opts)
	unreachable := pageUnreachable + "?connection=" + id.String()
	wantRedirect(t, "start", e.get(t, &browser{}, hostA, "/portal/sso/start?connection="+id.String()), unreachable)
	wantRedirect(t, "callback", e.back(t, b, hostA, id, q), unreachable)
	if c.Calls() != calls {
		t.Error("the private address was connected to")
	}
}

// CI-X28: who a connection with no customer company lets in, by its own setting
// and the tenant's.
func TestWhoAConnectionLetsIn(t *testing.T) {
	e := newEnv(t)
	c := oidctest.New(t)
	e.reach(t, "", c)
	customer := e.customer(t, e.a, "customer.example")
	n := 0
	for _, tc := range []struct {
		settings string
		admits   bool
		want     string
		state    string
	}{
		{oidcClosed, true, pageDone, "active"}, {oidcApproval, true, pageDone, "active"}, {oidcOpen, true, pageDone, "active"},
		{oidcClosed, false, pageFailed, ""}, {oidcApproval, false, pagePending, "pending"}, {oidcOpen, false, pageDone, "active"},
	} {
		e.change(t, "DELETE FROM external_connection WHERE id NOT IN (SELECT connection_id FROM external_identity WHERE connection_id IS NOT NULL)")
		e.settings(t, e.a, tc.settings)
		n++
		id := e.connect(t, e.a, fmt.Sprintf("%s/%d", c.Issuer, n), conn{admits: tc.admits, listed: true})
		// One issuer path per row, all the same fake.
		c.Alias(fmt.Sprintf("/%d", n))
		// Three addresses: anyone's, an invited one, and one at a customer
		// company's domain. The last two change nothing.
		for i, address := range []string{"any@else.example", "invited@else.example", "someone@customer.example"} {
			invitation := e.invite(t, e.a, fmt.Sprintf("invited%d@else.example", n), &customer)
			if i == 1 {
				address = fmt.Sprintf("invited%d@else.example", n)
			}
			name := fmt.Sprintf("row %d, %s", n, address)
			subject := fmt.Sprintf("%d-%d", n, i)
			b := &browser{}
			w := e.throughCompany(t, b, hostA, id, c, map[string]any{"sub": subject, "email": address, "iss": fmt.Sprintf("%s/%d", c.Issuer, n)})
			wantRedirect(t, name, w, tc.want)
			got := scalar[string](t, e, "SELECT coalesce((SELECT state || (customer_id IS NULL)::text FROM external_identity WHERE subject = $1), '')", subject)
			want := ""
			if tc.state != "" {
				want = tc.state + "true"
			}
			if got != want {
				t.Errorf("%s: identity %q, want %q", name, got, want)
			}
			if scalar[bool](t, e, "SELECT used_at IS NOT NULL FROM external_invitation WHERE id = $1", invitation) {
				t.Errorf("%s used an invitation", name)
			}
			e.exec(t, "DELETE FROM external_invitation")
		}
	}
}

// CI-X20: pending stays pending until an administrator approves, whatever the
// settings become.
func TestPendingStaysPending(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcApproval)
	c := oidctest.New(t)
	id := e.connect(t, e.a, c.Issuer, conn{})
	e.reach(t, "", c)
	who := map[string]any{"sub": "p", "email": "p@else.example"}
	b := &browser{}
	wantRedirect(t, "new", e.throughCompany(t, b, hostA, id, c, who), pagePending)
	if b.session() != "" || e.count(t, "external_session", e.a) != 0 {
		t.Error("a pending person has a session")
	}
	e.settings(t, e.a, oidcOpen)
	e.change(t, "UPDATE external_connection SET admits_new_people = true")
	wantRedirect(t, "the connection now lets people in", e.throughCompany(t, &browser{}, hostA, id, c, who), pagePending)
	e.exec(t, "UPDATE external_identity SET state = 'active'")
	wantRedirect(t, "approved", e.throughCompany(t, &browser{}, hostA, id, c, who), pageDone)
	// Pending and failed leave a session cookie alone.
	w := e.back(t, b, hostA, id, url.Values{})
	for _, cookie := range w.Result().Cookies() {
		t.Errorf("a refusal set %s", cookie.Name)
	}
}

// The Solution Architect's ruling on TICK-1506: an address at a customer company
// that is switched off is refused, also through the tenant's own sign-in.
func TestSwitchedOffCustomerThroughAnotherConnection(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	c := oidctest.New(t)
	off := e.customer(t, e.a, "off.example")
	id := e.connect(t, e.a, c.Issuer, conn{admits: true})
	e.reach(t, "", c)
	e.change(t, "UPDATE external_customer SET enabled = false WHERE id = $1", off)
	e.refused(t, "an address at a switched-off company", reasonDomain, func() *httptest.ResponseRecorder {
		return e.throughCompany(t, &browser{}, hostA, id, c, map[string]any{"sub": "x", "email": "x@off.example"})
	})
	wantRedirect(t, "another address", e.throughCompany(t, &browser{}, hostA, id, c, map[string]any{"sub": "y", "email": "y@else.example"}), pageDone)
}

// CI-X28: through an issuer that serves many organisations, the claim that names
// the managing one must be one of the customer company's domains.
func TestSharedIssuer(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	google := oidctest.New(t)
	fake := strings.TrimPrefix(google.Issuer, "https://")
	e.opts.Companies = testCompanies(t, named{next: oidctest.Client(t, google), hosts: map[string]string{
		"accounts.google.com": fake, "login.microsoftonline.com": fake,
	}}, "")
	e.h = e.handler(t, e.opts)
	google.Issuer = "https://accounts.google.com"
	customer := e.customer(t, e.a, "acme.example", "acme-main.example")
	e.customer(t, e.a, "other.example")
	id := e.connect(t, e.a, google.Issuer, conn{customer: &customer})
	for name, hd := range map[string]any{"no hd": nil, "another organisation's": "else.example", "another customer company's": "other.example", "empty": "", "not text": 7} {
		e.refused(t, name, reasonDomain, func() *httptest.ResponseRecorder {
			return e.throughCompany(t, &browser{}, hostA, id, google, anaClaims(map[string]any{"hd": hd, "email_verified": true}))
		})
	}
	e.refused(t, "the right hd, another address", reasonDomain, func() *httptest.ResponseRecorder {
		return e.throughCompany(t, &browser{}, hostA, id, google, anaClaims(map[string]any{"hd": "acme.example", "email": "ana@gmail.com"}))
	})
	for _, hd := range []string{"acme.example", "ACME-main.example"} {
		wantRedirect(t, "hd "+hd, e.throughCompany(t, &browser{}, hostA, id, google, anaClaims(map[string]any{"hd": hd})), pageDone)
	}

	// The operator's routes refuse a customer company's connection to an issuer
	// with no such claim. If one is there anyway, nobody gets in.
	google.Issuer = "https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0"
	google.Alias("/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0")
	personal := e.customer(t, e.a, "personal.example")
	id = e.connect(t, e.a, google.Issuer, conn{customer: &personal})
	e.refused(t, "no claim known", reasonDomain, func() *httptest.ResponseRecorder {
		return e.throughCompany(t, &browser{}, hostA, id, google, map[string]any{"sub": "m", "email": "m@personal.example", "hd": "personal.example"})
	})
}

// CI-X6: one address at two tenants, and by code beside company, is as many
// people. Disabling one leaves the others.
func TestOneAddressThroughCompanies(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	e.settings(t, e.b, oidcOpen)
	c := oidctest.New(t)
	idA, idB := e.connect(t, e.a, c.Issuer, conn{admits: true}), e.connect(t, e.b, c.Issuer, conn{admits: true})
	e.reach(t, "", c)
	// One browser: __Host- cookies belong to one address each.
	atA, atB, coder := &browser{}, &browser{}, &browser{}
	wantRedirect(t, "at A", e.throughCompany(t, atA, hostA, idA, c, anaClaims()), pageDone)
	wantRedirect(t, "at B", e.throughCompany(t, atB, hostB, idB, c, anaClaims()), pageDone)
	e.signIn(t, coder, hostA, email)
	if n := scalar[int](t, e, "SELECT count(DISTINCT principal_id) FROM external_identity"); n != 3 {
		t.Fatalf("%d people, want 3", n)
	}
	e.exec(t, "UPDATE principals SET enabled = false WHERE id = (SELECT principal_id FROM external_identity WHERE tenant_id = $1 AND method = 'oidc')", e.a)
	if e.sessionWorks(t, atA, hostA) || !e.sessionWorks(t, atB, hostB) || !e.sessionWorks(t, coder, hostA) {
		t.Error("disabling the person of A's company must end that session alone")
	}
	e.refused(t, "the disabled one again", reasonPerson, func() *httptest.ResponseRecorder { return e.throughCompany(t, atA, hostA, idA, c, anaClaims()) })
	wantRedirect(t, "the one at B again", e.throughCompany(t, atB, hostB, idB, c, anaClaims()), pageDone)

	// Two companies may give the same subject to different people.
	other := oidctest.New(t)
	e.reach(t, "", c, other)
	second := e.connect(t, e.a, other.Issuer, conn{admits: true})
	wantRedirect(t, "the same subject at another company", e.throughCompany(t, &browser{}, hostA, second, other, anaClaims()), pageDone)
	if n := scalar[int](t, e, "SELECT count(DISTINCT principal_id) FROM external_identity"); n != 4 {
		t.Errorf("%d people, want 4", n)
	}
}

// The client secret of a connection comes from its own tenant's folder or from
// nowhere (TICK-1506, decided by Security).
func TestClientSecretOfTheTenant(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcOpen)
	c := oidctest.New(t)
	dir := t.TempDir()
	folderA, folderB := filepath.Join(dir, e.a.String()), filepath.Join(dir, e.b.String())
	const secretB = "the-secret-of-b"
	for path, content := range map[string]string{filepath.Join(folderB, "key"): secretB, filepath.Join(folderA, "own"): "the-secret-of-a\n", filepath.Join(folderA, "empty"): "", filepath.Join(folderA, "long"): strings.Repeat("z", 5000)} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.reach(t, dir, c)
	id := e.connect(t, e.a, c.Issuer, conn{admits: true, secretRef: "own"})
	wantRedirect(t, "its own", e.throughCompany(t, &browser{}, hostA, id, c, anaClaims()), pageDone)
	if _, auth := c.LastToken(); !strings.HasPrefix(auth, "Basic ") {
		t.Errorf("Authorization = %q", auth)
	}
	refused := func(name, ref string) {
		t.Helper()
		e.change(t, "UPDATE external_connection SET client_secret_ref = $1", ref)
		calls, from := c.Calls().Token, len(e.log.String())
		e.refused(t, name, reasonToken, func() *httptest.ResponseRecorder { return e.throughCompany(t, &browser{}, hostA, id, c, anaClaims()) })
		if c.Calls().Token != calls {
			t.Errorf("%s: the company was asked", name)
		}
		if log := e.log.String()[from:]; !strings.Contains(log, `"level":"ERROR"`) || !strings.Contains(log, e.a.String()) || !strings.Contains(log, id.String()) {
			t.Errorf("%s: no error line with tenant and connection in\n%s", name, log)
		}
	}
	refused("a name only B has", "key")
	refused("an empty file", "empty")
	refused("a file over 4 KB", "long")
	if err := os.Symlink(filepath.Join("..", e.b.String(), "key"), filepath.Join(folderA, "linked")); err == nil {
		refused("a link to B's file", "linked")
		if err := os.RemoveAll(folderA); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(e.b.String(), folderA); err != nil {
			t.Fatal(err)
		}
		refused("A's folder is a link to B's", "key")
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	e.reach(t, "", c)
	refused("no directory set", "own")
	e.change(t, "UPDATE external_connection SET client_secret_ref = NULL")
	wantRedirect(t, "no directory and no secret", e.throughCompany(t, &browser{}, hostA, id, c, anaClaims()), pageDone)
	for _, secret := range []string{secretB, "the-secret-of-a", "zzzz"} {
		if strings.Contains(e.log.String(), secret) {
			t.Error("the log holds a secret")
		}
	}
}

// CI-X22: what a company sign-in leaves in the log and in traces.
func TestCompanySignInLog(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tel, err := telemetry.New(t.Context(), config.Telemetry{}, telemetry.WithSpanExporter(spans), telemetry.WithSampler(trace.AlwaysSample()))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(o *Options) { o.Telemetry = tel })
	e.settings(t, e.a, oidcApproval)
	c := oidctest.New(t)
	customer := e.customer(t, e.a, "acme.example")
	id, own := e.connect(t, e.a, c.Issuer, conn{customer: &customer}), e.connect(t, e.a, c.Issuer, conn{})
	e.reach(t, "", c)
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaClaims())
	q.Set("iss", c.Issuer)
	wantRedirect(t, "sign-in", e.back(t, b, hostA, id, q), pageDone)
	wantRedirect(t, "pending", e.throughCompany(t, &browser{}, hostA, own, c, map[string]any{"sub": "waiting-1", "email": "waiting@else.example"}), pagePending)
	bad := url.Values{"state": {"bad-state"}, "code": {"bad-code"}, "error": {"bad-error"}, "error_description": {"bad-text"}}
	wantRedirect(t, "refused", e.back(t, b, hostA, id, bad), pageFailed)

	log := e.log.String()
	for subject, results := range map[string][]string{"ana-1": {"active", "signed_in"}, "waiting-1": {"pending", "pending"}} {
		who := scalar[uuid.UUID](t, e, "SELECT principal_id FROM external_identity WHERE subject = $1", subject)
		for i, msg := range []string{"outside user registered", "outside user signed in"} {
			line := fmt.Sprintf(`"msg":%q,"tenant_id":%q,"principal_id":%q,"method":"oidc","result":%q}`, msg, e.a, who, results[i])
			if strings.Count(log, line) != 1 {
				t.Errorf("want once: %s", line)
			}
		}
	}
	if !strings.Contains(log, `"route":"GET /portal/sso/callback/{connection_id}"`) || !strings.Contains(log, `"route":"GET /portal/sso/start"`) {
		t.Error("the access log does not name the routes")
	}
	if err := tel.TracerProvider.(*trace.TracerProvider).ForceFlush(t.Context()); err != nil {
		t.Fatal(err)
	}
	traces := fmt.Sprintf("%+v", spans.GetSpans())
	if !strings.Contains(traces, "/portal/sso/callback/{connection_id}") {
		t.Fatal("no span of a callback")
	}
	for _, secret := range []string{
		q.Get("code"), q.Get("state"), url.QueryEscape(c.Issuer), "bad-state", "bad-code", "bad-error", "bad-text", "ana@", "waiting@", "ana-1", "acme.example",
		b.session(), b.cookies[browserCookieName].Value,
	} {
		if strings.Contains(log, secret) {
			t.Errorf("the log holds %q", secret)
		}
		if strings.Contains(traces, secret) {
			t.Errorf("a trace holds %q", secret)
		}
	}
}
