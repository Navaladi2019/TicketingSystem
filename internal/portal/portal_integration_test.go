//go:build integration

package portal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/purge"
)

const email = "ana@acme.example"

// operations is one well-formed request of each operation. The POST bodies
// pass the contract, so only what a test changes can refuse them.
func operations(t *testing.T) map[string]call {
	t.Helper()
	return map[string]call{
		"getPortalConfig":   {method: http.MethodGet, path: "/portal/config"},
		"getPortalPuzzle":   {method: http.MethodGet, path: "/portal/puzzle"},
		"requestPortalCode": {method: http.MethodPost, path: "/portal/code", body: body(t, map[string]string{"email": email, "puzzle": "x", "solution": "1"})},
		"verifyPortalCode":  {method: http.MethodPost, path: "/portal/code/verify", body: body(t, map[string]string{"email": email, "code": "7KQ4M2XR"})},
		"logoutPortal":      {method: http.MethodPost, path: "/portal/logout"},
		"startPortalGuest":  {method: http.MethodPost, path: "/portal/guest", body: body(t, map[string]string{"puzzle": "x", "solution": "1"})},
		"lookUpPortalGuest": {method: http.MethodPost, path: "/portal/guest/lookup", body: body(t, map[string]string{"code": "7KQ4M2XR0000", "puzzle": "x", "solution": "1"})},

		"startPortalCompanySignIn":    {method: http.MethodGet, path: "/portal/sso/start?connection=" + uuid.NewString()},
		"continuePortalCompanySignIn": {method: http.MethodPost, path: "/portal/sso/start", body: body(t, map[string]string{"connection": uuid.NewString()})},
		"finishPortalCompanySignIn":   {method: http.MethodGet, path: "/portal/sso/callback/" + uuid.NewString() + "?state=x&code=y"},
	}
}

// E1-9: the sign-in page gets these fields and no other setting.
//
// covers: getPortalConfig 200
func TestConfigHasOnlyItsFields(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, `{"enabled": true, "methods": {"email": true, "guest": false, "oidc": true}, "registration": "approval",
		"blocked_domains": ["blocked.example"], "public_domains": true, "types": {"incident": {"read": ["state"], "write": []}},
		"support": {"name": "Acme Support", "contact": "help@acme.example"}, "terms_url": "https://acme.example/t", "privacy_url": "https://acme.example/p",
		"consent": {"version": "3", "text": "I agree."}, "banner": "Outage", "new_codes_per_day": 7}`)
	w := e.do(t, e.h, call{method: http.MethodGet, path: "/portal/config"})
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("config = %d %s", w.Code, w.Body)
	}
	want := map[string]any{
		"tenant_name": "Acme", "support_contact": "help@acme.example", "terms_url": "https://acme.example/t", "privacy_url": "https://acme.example/p",
		"consent": map[string]any{"version": "3", "text": "I agree."}, "banner": "Outage", "emailed_code": true, "company_sign_in": true, "guest": false, "sign_in_buttons": []any{},
	}
	if a, b := fmt.Sprint(got), fmt.Sprint(want); a != b {
		t.Errorf("config = %v\nwant     %v", a, b)
	}
}

// Every way an address can be no portal answers every operation alike.
//
// covers: getPortalConfig 404
// covers: getPortalPuzzle 404
// covers: requestPortalCode 404
// covers: verifyPortalCode 404
// covers: logoutPortal 404
// covers: startPortalCompanySignIn 404
// covers: continuePortalCompanySignIn 404
// covers: finishPortalCompanySignIn 404
func TestAddressesThatAreNoPortalLookAlike(t *testing.T) {
	e := newEnv(t)
	tenant := func(host, state, doc string, retired bool) {
		id := uuid.New()
		e.seed(t, func() {
			if _, err := platformtest.ExecTenant(t.Context(), e.super, platformtest.Create, id,
				"INSERT INTO tenants (id, state, display_name) VALUES ($1, $2, 'X')", id, state); err != nil {
				t.Fatal(err)
			}
			e.exec(t, "INSERT INTO portal_address (host, tenant_id, retired_at) VALUES ($1, $2, CASE WHEN $3 THEN now() END)", host, id, retired)
			if doc != "" {
				e.exec(t, "INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1, $2::text::jsonb)", id, doc)
			}
		})
	}
	tenant("retired.portal.test", "active", openDoc, true)
	tenant("suspended.portal.test", "suspended", openDoc, false)
	tenant("off.portal.test", "active", `{"enabled": false, "methods": {"email": true}}`, false)
	tenant("unset.portal.test", "active", "", false)
	before := e.rows(t)
	for op, q := range operations(t) {
		want := ""
		for name, change := range map[string]func(*call){
			"unknown":              func(q *call) { q.host = "nobody.portal.test" },
			"retired":              func(q *call) { q.host = "retired.portal.test" },
			"suspended":            func(q *call) { q.host = "suspended.portal.test" },
			"switched off":         func(q *call) { q.host = "off.portal.test" },
			"no settings":          func(q *call) { q.host = "unset.portal.test" },
			"not under the domain": func(q *call) { q.host = "nava.test" },
			"not our proxy":        func(q *call) { q.peer = "192.0.2.9:1" },
		} {
			change(&q)
			w := e.do(t, e.h, q)
			q.host, q.peer = "", ""
			wantProblem(t, op+" "+name, w, http.StatusNotFound, "not_found")
			if want == "" {
				want = answer(w)
			}
			if got := answer(w); got != want {
				t.Errorf("%s %s differs:\n%s\nwant\n%s", op, name, got, want)
			}
		}
	}
	if after := e.rows(t); after != before {
		t.Errorf("a refused request wrote:\n%s\nbefore\n%s", after, before)
	}
}

// ADR-017 D18: 20 a second from one network, on all operations together; a
// neighbour is not affected.
//
// covers: getPortalConfig 429
// covers: getPortalPuzzle 429
// covers: requestPortalCode 429
// covers: verifyPortalCode 429
// covers: logoutPortal 429
// covers: startPortalCompanySignIn 429
// covers: continuePortalCompanySignIn 429
// covers: finishPortalCompanySignIn 429
// covers: startPortalGuest 429
// covers: lookUpPortalGuest 429
func TestNetworkCeiling(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.Now = func() time.Time { return time.Unix(1_800_000_000, 0) } })
	for i := range 20 {
		if w := e.do(t, e.h, call{method: http.MethodGet, path: "/portal/config", ip: fmt.Sprintf("2001:db8:1:2::%x", i)}); w.Code != http.StatusOK {
			t.Fatalf("request %d = %d", i+1, w.Code)
		}
	}
	before := e.rows(t)
	for op, q := range operations(t) {
		q.ip = "2001:db8:1:2:ffff::1" // the same /64
		w := e.do(t, e.h, q)
		wantProblem(t, op, w, http.StatusTooManyRequests, "rate_limited")
		if w.Header().Get("Retry-After") == "" {
			t.Errorf("%s: no Retry-After", op)
		}
	}
	if e.rows(t) != before {
		t.Error("a refused request wrote")
	}
	if w := e.do(t, e.h, call{method: http.MethodGet, path: "/portal/config", ip: "2001:db8:1:3::1"}); w.Code != http.StatusOK {
		t.Errorf("another network = %d", w.Code)
	}
}

// covers: getPortalConfig 500
// covers: getPortalPuzzle 500
// covers: requestPortalCode 500
// covers: verifyPortalCode 500
// covers: logoutPortal 500
// covers: startPortalCompanySignIn 500
// covers: continuePortalCompanySignIn 500
// covers: finishPortalCompanySignIn 500
// covers: startPortalGuest 500
// covers: lookUpPortalGuest 500
func TestDatabaseDown(t *testing.T) {
	e := newEnv(t)
	o := e.opts
	o.Pool = rolePool(t, e.as("nava_portal"))
	h := e.handler(t, o)
	o.Pool.Close()
	before := e.rows(t)
	for op, q := range operations(t) {
		wantProblem(t, op, e.do(t, h, q), http.StatusInternalServerError, "internal_error")
	}
	if e.rows(t) != before {
		t.Error("a failed request wrote")
	}
	if strings.Contains(e.log.String(), email) {
		t.Error("the log holds the address")
	}
}

// covers: requestPortalCode 403
// covers: verifyPortalCode 403
// covers: logoutPortal 403
// covers: continuePortalCompanySignIn 403
// covers: startPortalGuest 403
// covers: lookUpPortalGuest 403
func TestWritesNeedThisOrigin(t *testing.T) {
	e := newEnv(t)
	b := &browser{}
	e.signIn(t, b, hostA, email)
	before := e.rows(t)
	for op, q := range operations(t) {
		if q.method != http.MethodPost {
			continue
		}
		q.cookies = b.list()
		for name, origins := range map[string][]string{
			"none": {}, "another tenant": {"https://" + hostB}, "http": {"http://" + hostA}, "a port": {"https://" + hostA + ":8443"},
			"null": {"null"}, "two": {"https://" + hostA, "https://" + hostB},
		} {
			q.origins = origins
			wantProblem(t, op+", Origin "+name, e.do(t, e.h, q), http.StatusForbidden, "origin_not_allowed")
		}
	}
	if after := e.rows(t); after != before {
		t.Errorf("a refused request wrote:\n%s\nbefore\n%s", after, before)
	}
}

// covers: requestPortalCode 400
// covers: verifyPortalCode 400
// covers: continuePortalCompanySignIn 400
// covers: startPortalGuest 400
// covers: lookUpPortalGuest 400
func TestMalformedBodiesWriteNothing(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, `{"enabled": true, "methods": {"email": true, "guest": true}, "registration": "open"}`)
	before := e.rows(t)
	for path, bodies := range map[string][]string{
		"/portal/guest":        {"", "{", "[]", "{}", `{"puzzle":"x"}`, `{"puzzle":"x","solution":1}`, `{"puzzle":"x","solution":"1","consent_version":1}`, `{"puzzle":"x","solution":"1","email":"a@b.example"}`, `{"puzzle":"x","puzzle":"y","solution":"1"}`},
		"/portal/guest/lookup": {"", "{", "[]", `{"puzzle":"x","solution":"1"}`, `{"code":1,"puzzle":"x","solution":"1"}`, `{"code":null,"puzzle":"x","solution":"1"}`, `{"code":"x","puzzle":"x"}`, `{"code":"x","puzzle":"x","solution":"1","consent_version":"1"}`},
		"/portal/code":         {"", "{", "[]", `{"email":"a@b.example"}`, `{"email":1,"puzzle":"x","solution":"1"}`, `{"email":"a@b.example","email":"c@b.example","puzzle":"x","solution":"1"}`, `{"email":"a@b.example","puzzle":"x","solution":"1","more":1}`},
		"/portal/code/verify":  {"", "{", `{"email":"a@b.example"}`, `{"email":"a@b.example","code":8}`, `{"email":"a@b.example","code":"7KQ4M2XR","tenant_id":"x"}`},
		"/portal/sso/start":    {"", "{", "[]", `{"connection":7}`, `{"connection":null}`, `{"consent_version":1}`, `{"connection":"x","return_to":"https://evil.example"}`, `{"connection":"x","connection":"y"}`},
	} {
		for _, b := range bodies {
			wantProblem(t, path+" "+b, e.do(t, e.h, call{method: http.MethodPost, path: path, body: b}), http.StatusBadRequest, "validation_failed")
		}
	}
	if e.rows(t) != before {
		t.Error("a malformed request wrote")
	}
}

// The whole way through: the puzzle, the code, a session, and out again.
//
// covers: getPortalPuzzle 200
// covers: requestPortalCode 202
// covers: verifyPortalCode 200
// covers: logoutPortal 204
func TestSignInAndOut(t *testing.T) {
	e := newEnv(t)
	customer := e.customer(t, e.a, "acme.example")
	p := e.do(t, e.h, call{method: http.MethodGet, path: "/portal/puzzle"})
	if p.Code != http.StatusOK || p.Header().Get("Cache-Control") != "no-store" || !strings.Contains(p.Body.String(), fmt.Sprintf(`"bits":%d`, testBits)) {
		t.Errorf("puzzle = %d %v %s", p.Code, p.Header(), p.Body)
	}

	b := &browser{}
	asked := e.ask(t, b, hostA, "Ana+Help@Acme.Example")
	if asked.Code != http.StatusAccepted || strings.TrimSpace(asked.Body.String()) != "{}" {
		t.Fatalf("ask = %d %s, want 202 {}", asked.Code, asked.Body)
	}
	sent := e.mail.take()
	if len(sent) != 1 || sent[0].To != "ana+help@acme.example" || sent[0].TenantID != e.a || !strings.Contains(sent[0].Subject+sent[0].Body, "Acme") {
		t.Fatalf("mails = %+v", sent)
	}
	code := codeInMail.FindString(sent[0].Body)
	if n := scalar[int](t, e, "SELECT count(*) FROM external_challenge WHERE tenant_id = $1 AND address_key = 'ana@acme.example' AND NOT over_limit AND expires_at = created_at + interval '10 minutes'", e.a); n != 1 {
		t.Errorf("%d challenge rows as expected, want 1", n)
	}
	if n := scalar[int](t, e, "SELECT count(*) FROM external_challenge x WHERE x::text ILIKE '%' || $1 || '%'", code); n != 0 {
		t.Error("the code is stored in clear text")
	}

	w := e.verify(t, b, hostA, " ANA+help@acme.example", strings.ToLower(code[:4])+"-"+code[4:])
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"status":"signed_in"}` {
		t.Fatalf("verify = %d %s", w.Code, w.Body)
	}
	c := b.cookies[portalcookie.Name]
	if c == nil || !c.Secure || !c.HttpOnly || c.Path != "/" || c.Domain != "" {
		t.Fatalf("cookie = %+v", c)
	}
	tok, ok := e.opts.SessionKey.Parse(c.Value)
	if !ok || tok.TenantID != e.a {
		t.Fatalf("token = %+v, %v", tok, ok)
	}
	if n := scalar[int](t, e, `SELECT count(*) FROM external_session s
		JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id
		JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
		WHERE s.tenant_id = $1 AND s.token_hash = $2 AND s.expires_at = s.created_at + interval '168 hours' AND s.idle_at = s.created_at
		  AND i.method = 'email' AND i.subject = 'ana+help@acme.example' AND i.email_domain = 'acme.example' AND i.state = 'active' AND i.customer_id = $3
		  AND p.kind = 'external' AND p.enabled AND p.email = 'ana+help@acme.example' AND p.keycloak_user_id IS NULL`, e.a, tok.TokenHash[:], customer); n != 1 {
		t.Errorf("the session, identity and principal are not as expected (%d)", n)
	}

	value := b.session()
	for range 2 { // the second is a replay
		out := e.do(t, e.h, call{method: http.MethodPost, path: "/portal/logout", cookies: b.list()})
		if out.Code != http.StatusNoContent || out.Body.Len() != 0 {
			t.Errorf("logout = %d %s", out.Code, out.Body)
		}
		b.keep(out)
		if b.session() != "" {
			t.Error("the browser keeps its session cookie")
		}
		if n := e.count(t, "external_session", e.a); n != 0 {
			t.Errorf("%d sessions after logout", n)
		}
		b.cookies[portalcookie.Name] = portalcookie.Cookie(value)
	}
}

// Logout touches the caller's own session at this address, and nothing else.
func TestLogoutNeverCrossesTenants(t *testing.T) {
	e := newEnv(t)
	a, other := &browser{}, &browser{}
	e.signIn(t, a, hostA, email)
	e.signIn(t, other, hostA, "bo@acme.example")
	swapped := e.b.String() + a.session()[36:]
	for name, q := range map[string]call{
		"A's session at B":          {host: hostB, cookies: a.list()},
		"A's secret with B's id":    {host: hostB, cookies: []*http.Cookie{portalcookie.Cookie(swapped)}},
		"no cookie":                 {},
		"a cookie we did not issue": {cookies: []*http.Cookie{portalcookie.Cookie("x")}},
	} {
		q.method, q.path = http.MethodPost, "/portal/logout"
		if w := e.do(t, e.h, q); w.Code != http.StatusNoContent {
			t.Errorf("%s = %d %s, want 204", name, w.Code, w.Body)
		}
	}
	if n := e.count(t, "external_session", e.a); n != 2 {
		t.Errorf("%d sessions left, want both", n)
	}
}

// covers: requestPortalCode 422
func TestNotAnAddress(t *testing.T) {
	e := newEnv(t)
	before := e.rows(t)
	for _, v := range []string{"", "ana", "ana@", "ana@acme", "<ana@acme.example>", "ana@acme.example\r\nBcc: x@y.example"} {
		b := &browser{}
		puzzle, solution := e.solved(t, hostA)
		w := e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code", cookies: b.list(), body: body(t, map[string]string{"email": v, "puzzle": puzzle, "solution": solution})})
		wantProblem(t, fmt.Sprintf("%q", v), w, http.StatusUnprocessableEntity, "invalid_email")
	}
	if e.rows(t) != before || len(e.mail.take()) != 0 {
		t.Error("a refused request wrote or mailed")
	}
}

// Rule 5, CI-X16 (proof part), CI-X21 (proof part): one puzzle, one request, at one tenant.
//
// covers: requestPortalCode 403
func TestBotProof(t *testing.T) {
	e := newEnv(t)
	n := 0
	post := func(host, puzzle, solution string) *httptest.ResponseRecorder {
		n++ // a new address each time, so no limit plays a part
		return e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code", host: host, body: body(t, map[string]string{"email": fmt.Sprintf("p%d@acme.example", n), "puzzle": puzzle, "solution": solution})})
	}
	refused := func(name, host, puzzle, solution string) {
		t.Helper()
		e.mail.take()
		before := e.rows(t)
		wantProblem(t, name, post(host, puzzle, solution), http.StatusForbidden, "bot_proof_refused")
		if e.rows(t) != before || len(e.mail.take()) != 0 {
			t.Errorf("%s: wrote or mailed", name)
		}
	}
	now := scalar[time.Time](t, e, "SELECT now()")

	puzzle, solution := e.solved(t, hostA)
	refused("solved at A, used at B", hostB, puzzle, solution)
	if w := post(hostA, puzzle, solution); w.Code != http.StatusAccepted {
		t.Fatalf("a solved puzzle = %d %s", w.Code, w.Body)
	}
	hash := sha256.Sum256([]byte(puzzle))
	if ok := scalar[bool](t, e, "SELECT count(*) = 1 FROM external_bot_proof WHERE tenant_id = $1 AND proof_hash = $2", e.a, hash[:]); !ok {
		t.Error("no proof row with the hash of the puzzle alone")
	}
	refused("replayed", hostA, puzzle, solution)
	refused("a second solution", hostA, puzzle, solve(t, puzzle, testBits, solution))
	refused("not a puzzle", hostA, "x", "1")
	expired := e.opts.CodeKey.newPuzzle(e.a, now.Add(-time.Second), testBits)
	refused("expired", hostA, expired, solve(t, expired, testBits))

	// Used, then its puzzle expires, then the purge runs: still refused.
	short := e.opts.CodeKey.newPuzzle(e.a, scalar[time.Time](t, e, "SELECT now()").Add(3*time.Second), testBits)
	answer := solve(t, short, testBits)
	if w := post(hostA, short, answer); w.Code != http.StatusAccepted {
		t.Fatalf("a short-lived puzzle = %d %s", w.Code, w.Body)
	}
	hash = sha256.Sum256([]byte(short))
	eventually(t, "the puzzle's expiry", func() bool {
		return scalar[bool](t, e, "SELECT now() > expires_at - interval '5 minutes' FROM external_bot_proof WHERE proof_hash = $1", hash[:])
	})
	e.purge(t)
	refused("used, just after its puzzle expired", hostA, short, answer)
}

// purge runs nava-purge's round once.
func (e *env) purge(t *testing.T) {
	t.Helper()
	p, err := purge.New(rolePool(t, e.as("nava_purge")), e.opts.Telemetry.MeterProvider, e.opts.Log, purge.Options{Windows: purge.DefaultWindows()})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range p.Once(t.Context()) {
		if r.Err != nil {
			t.Fatalf("purge: %v", r.Err)
		}
	}
}

// Rule 2: who gets a mail. Whoever it is, the answer is the same.
func TestWhoGetsMail(t *testing.T) {
	e := newEnv(t)
	e.customer(t, e.a, "accepted.example")
	off := e.customer(t, e.a, "off.example")
	e.seed(t, func() { e.exec(t, "UPDATE external_customer SET enabled = false WHERE id = $1", off) })
	e.person(t, e.a, "active@else.example", "active", nil)
	e.person(t, e.a, "active@blocked.example", "active", nil)
	disabled, _ := e.person(t, e.a, "disabled@accepted.example", "active", nil)
	e.exec(t, "UPDATE principals SET enabled = false WHERE id = $1", disabled)
	e.person(t, e.a, "staffoff@off.example", "active", &off)
	e.person(t, e.a, "retired@accepted.example", "retired", nil)
	e.person(t, e.a, "unused@accepted.example", "unused", nil) // a state of guests only
	e.person(t, e.a, "pending@else.example", "pending", nil)
	e.invite(t, e.a, "invited@else.example", nil)
	e.invite(t, e.a, "invited@blocked.example", nil)
	e.invite(t, e.a, "invited@off.example", &off)
	e.exec(t, "UPDATE external_invitation SET expires_at = now() - interval '1 second' WHERE id = $1", e.invite(t, e.a, "expired@else.example", nil))
	e.exec(t, "UPDATE external_invitation SET withdrawn_at = now() WHERE id = $1", e.invite(t, e.a, "withdrawn@else.example", nil))
	e.exec(t, "UPDATE external_invitation SET used_at = now() WHERE id = $1", e.invite(t, e.a, "used@else.example", nil))
	e.invite(t, e.b, "atb@else.example", nil)
	e.person(t, e.b, "alsoatb@else.example", "active", nil)

	const blocked = `"blocked_domains": ["blocked.example"]`
	doc := func(registration string) string {
		return `{"enabled": true, "methods": {"email": true}, "public_domains": false, "registration": "` + registration + `", ` + blocked + `}`
	}
	type who map[string]bool
	always := who{
		"active@else.example": true, "invited@else.example": true, "new@accepted.example": true,
		"active@blocked.example": false, "invited@blocked.example": false, "new@blocked.example": false,
		"disabled@accepted.example": false, "staffoff@off.example": false, "invited@off.example": false, "new@off.example": false,
		"retired@accepted.example": false, "unused@accepted.example": false,
	}
	onlyOpen := []string{
		"new@else.example", "someone@gmail.com", "expired@else.example", "withdrawn@else.example", "used@else.example",
		"atb@else.example", "alsoatb@else.example", "pending@else.example", "sub@x.accepted.example",
	}
	want := ""
	for _, registration := range []string{"invite_only", "approval", "open"} {
		e.settings(t, e.a, doc(registration))
		e.later(t, "2 minutes")
		cases := maps.Clone(always)
		for _, a := range onlyOpen {
			cases[a] = registration != "invite_only"
		}
		for a, mailed := range cases {
			w := e.ask(t, &browser{}, hostA, a)
			if got := len(e.mail.take()) == 1; got != mailed {
				t.Errorf("%s, %s: mailed %v, want %v", registration, a, got, mailed)
			}
			if want == "" {
				want = answer(w)
			}
			if got := answer(w); got != want || w.Code != http.StatusAccepted {
				t.Errorf("%s, %s answers differently:\n%s\nwant\n%s", registration, a, got, want)
			}
		}
	}

	e.settings(t, e.a, `{"enabled": true, "methods": {"email": false, "guest": true}, "registration": "open"}`)
	e.later(t, "2 minutes")
	if w := e.ask(t, &browser{}, hostA, "active@else.example"); answer(w) != want || len(e.mail.take()) != 0 {
		t.Errorf("emailed codes off: %s, want the same answer and no mail", answer(w))
	}
}

// CI-X7: known, unknown, blocked, uninvited and disabled addresses get one
// answer, asking and verifying, also past the cap; and the same rows.
//
// covers: requestPortalCode 202
// covers: verifyPortalCode 401
func TestAnswersSayNothingAboutTheAddress(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, `{"enabled": true, "methods": {"email": true}, "registration": "invite_only", "blocked_domains": ["blocked.example"], "new_codes_per_day": 1}`)
	e.customer(t, e.a, "accepted.example")
	e.person(t, e.a, "known@else.example", "active", nil)
	disabled, _ := e.person(t, e.a, "disabled@else.example", "active", nil)
	e.exec(t, "UPDATE principals SET enabled = false WHERE id = $1", disabled)
	e.invite(t, e.a, "invited@else.example", nil)
	addresses := []string{"known@else.example", "invited@else.example", "new@accepted.example", "unknown@else.example", "x@blocked.example", "disabled@else.example"}
	wantAsk, wantVerify := "", ""
	for _, capUsed := range []bool{false, true} {
		if capUsed {
			e.exec(t, "UPDATE external_code_day SET new_codes = 5 WHERE tenant_id = $1", e.a)
		}
		e.later(t, "2 minutes")
		for _, a := range addresses {
			for range 2 { // the second is over the one-a-minute limit
				b := &browser{}
				before := e.count(t, "external_challenge", e.a)
				asked := e.ask(t, b, hostA, a)
				if n := e.count(t, "external_challenge", e.a) - before; n != 1 {
					t.Errorf("%s: %d challenge rows, want 1 for every request", a, n)
				}
				verified := e.verify(t, b, hostA, a, "00000000")
				if wantAsk == "" {
					wantAsk, wantVerify = answer(asked), answer(verified)
				}
				if got := answer(asked); got != wantAsk {
					t.Errorf("cap used %v, asking for %s:\n%s\nwant\n%s", capUsed, a, got, wantAsk)
				}
				if got := answer(verified); got != wantVerify {
					t.Errorf("cap used %v, verifying %s:\n%s\nwant\n%s", capUsed, a, got, wantVerify)
				}
			}
		}
	}
	if !strings.HasPrefix(wantAsk, "202\n") || !strings.HasPrefix(wantVerify, "401\n") || !strings.Contains(wantVerify, "code_refused") {
		t.Errorf("answers are\n%s\nand\n%s", wantAsk, wantVerify)
	}
	if n := e.count(t, "external_session", e.a) + e.count(t, "external_consent", e.a); n != 0 {
		t.Errorf("%d sessions and consents from wrong codes", n)
	}
}

// CI-X16, CI-X17: the daily cap counts only new addresses that were eligible,
// so a flood of junk uses none of it, and known people are never held up.
func TestDailyCap(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.NewCodesPerDay = 3 })
	e.settings(t, e.a, closed)
	e.customer(t, e.a, "accepted.example")
	e.person(t, e.a, "known@else.example", "active", nil)
	e.invite(t, e.a, "invited@else.example", nil)
	mailed := func(a string) bool {
		t.Helper()
		if w := e.ask(t, &browser{}, hostA, a); w.Code != http.StatusAccepted {
			t.Fatalf("ask = %d %s", w.Code, w.Body)
		}
		return len(e.mail.take()) == 1
	}
	day := func() (codes [2]int) {
		if err := e.super.QueryRow(t.Context(), "SELECT new_codes, all_codes FROM external_code_day WHERE tenant_id = $1", e.a).Scan(&codes[0], &codes[1]); err != nil {
			t.Fatal(err)
		}
		return codes
	}
	for i := range 6 {
		if mailed(fmt.Sprintf("junk%d@nowhere.example", i)) {
			t.Error("junk was mailed")
		}
	}
	if got := day(); got != [2]int{0, 0} {
		t.Errorf("after junk only: %v, want nothing counted", got)
	}
	for i := range 3 {
		if !mailed(fmt.Sprintf("new%d@accepted.example", i)) {
			t.Errorf("new address %d not mailed below the cap", i+1)
		}
	}
	if mailed("new3@accepted.example") {
		t.Error("mailed past the cap")
	}
	if !mailed("known@else.example") || !mailed("invited@else.example") {
		t.Error("a known person got no code past the cap")
	}
	if got := day(); got != [2]int{3, 5} {
		t.Errorf("day = %v, want 3 new of 5 mails", got)
	}

	// A tenant may ask for less than the operator allows, never for more.
	for doc, want := range map[string]bool{`"new_codes_per_day": 0`: false, `"new_codes_per_day": 100`: false} {
		e.settings(t, e.a, `{"enabled": true, "methods": {"email": true}, `+doc+`}`)
		if got := mailed(uuid.NewString() + "@accepted.example"); got != want {
			t.Errorf("%s: mailed %v, want %v", doc, got, want)
		}
	}
	e.settings(t, e.a, closed)
	e.exec(t, "UPDATE external_code_day SET day = day - 1 WHERE tenant_id = $1", e.a)
	if !mailed("tomorrow@accepted.example") {
		t.Error("yesterday's codes count today")
	}
	// B has its own cap.
	if w := e.ask(t, &browser{}, hostB, "new@accepted.example"); w.Code != http.StatusAccepted || len(e.mail.take()) != 1 {
		t.Error("A's cap holds at B")
	}
}

// Simultaneous requests cannot slip past the cap.
func TestDailyCapHoldsUnderConcurrency(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.NewCodesPerDay = 2 })
	bodies := make([]string, 6)
	for i := range bodies {
		puzzle, solution := e.solved(t, hostA)
		bodies[i] = body(t, map[string]string{"email": fmt.Sprintf("n%d@x.example", i), "puzzle": puzzle, "solution": solution})
	}
	var wg sync.WaitGroup
	for _, b := range bodies {
		wg.Go(func() { e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code", body: b}) })
	}
	wg.Wait()
	if n := len(e.mail.take()); n != 2 {
		t.Errorf("%d mails, want 2", n)
	}
	if n := e.count(t, "external_challenge", e.a); n != 6 {
		t.Errorf("%d challenge rows, want 6", n)
	}
}

// Rule 2 and 4, CI-X21: one a minute and ten in 24 hours for one address,
// whatever its +tag, also after a purge.
func TestAddressLimits(t *testing.T) {
	e := newEnv(t)
	mailed := func(a string) bool {
		t.Helper()
		if w := e.ask(t, &browser{}, hostA, a); w.Code != http.StatusAccepted {
			t.Fatalf("ask = %d", w.Code)
		}
		return len(e.mail.take()) == 1
	}
	over := func() int {
		return scalar[int](t, e, "SELECT count(*) FROM external_challenge WHERE tenant_id = $1 AND over_limit", e.a)
	}
	if !mailed(email) || mailed(email) || mailed("ANA+other@acme.example") {
		t.Fatal("one a minute does not hold, or not across tags")
	}
	if over() != 2 {
		t.Errorf("%d rows over the limit, want 2", over())
	}
	e.later(t, "61 seconds") // the two refused rows do not count
	for i := 2; i <= 10; i++ {
		if !mailed(email) {
			t.Fatalf("code %d of 10 not mailed", i)
		}
		e.later(t, "61 seconds")
	}
	if mailed(email) {
		t.Error("an eleventh code in 24 hours")
	}
	e.exec(t, "UPDATE external_challenge SET created_at = now() - interval '23 hours', expires_at = now() - interval '22 hours'")
	e.purge(t)
	if n := e.count(t, "external_challenge", e.a); n != 13 {
		t.Errorf("%d rows after the purge, want all 13", n)
	}
	if mailed(email) {
		t.Error("mailed 23 hours after ten codes")
	}
	e.exec(t, "UPDATE external_challenge SET created_at = now() - interval '24 hours 1 second'")
	if !mailed(email) {
		t.Error("not mailed a day later")
	}
	if !mailed("bo@acme.example") {
		t.Error("another address is held up")
	}
}

func TestOneAMinuteHoldsUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	bodies := make([]string, 5)
	for i := range bodies {
		puzzle, solution := e.solved(t, hostA)
		bodies[i] = body(t, map[string]string{"email": email, "puzzle": puzzle, "solution": solution})
	}
	var wg sync.WaitGroup
	for _, b := range bodies {
		wg.Go(func() { e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code", body: b}) })
	}
	wg.Wait()
	if n := len(e.mail.take()); n != 1 {
		t.Errorf("%d mails for five requests at once, want 1", n)
	}
}

// CI-X16: five tries, also when six arrive at once.
func TestFiveTries(t *testing.T) {
	e := newEnv(t)
	b := &browser{}
	code := e.code(t, b, hostA, email)
	var wg sync.WaitGroup
	cookies := b.list()
	for range 6 {
		wg.Go(func() {
			w := e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code/verify", cookies: cookies, body: body(t, map[string]string{"email": email, "code": "00000000"})})
			if w.Code != http.StatusUnauthorized {
				t.Errorf("a wrong code = %d %s", w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	if n := scalar[int](t, e, "SELECT attempts FROM external_challenge WHERE tenant_id = $1", e.a); n != 5 {
		t.Errorf("%d tries counted, want 5", n)
	}
	before := e.rows(t)
	wantProblem(t, "the right code after five wrong ones", e.verify(t, b, hostA, email, code), http.StatusUnauthorized, "code_refused")
	if e.rows(t) != before {
		t.Error("a refused try wrote")
	}
}

// The right code as the fifth try still works.
func TestFifthTryCounts(t *testing.T) {
	e := newEnv(t)
	b := &browser{}
	code := e.code(t, b, hostA, email)
	for range 4 {
		wantProblem(t, "a wrong code", e.verify(t, b, hostA, email, "00000000"), http.StatusUnauthorized, "code_refused")
	}
	if w := e.verify(t, b, hostA, email, code); w.Code != http.StatusOK {
		t.Errorf("the fifth try = %d %s", w.Code, w.Body)
	}
}

// Rule 3, CI-X6 (last part): where and when a code works.
func TestWhereACodeWorks(t *testing.T) {
	e := newEnv(t)
	refused := func(name string, w *httptest.ResponseRecorder) {
		t.Helper()
		wantProblem(t, name, w, http.StatusUnauthorized, "code_refused")
		if n := e.count(t, "external_identity", e.a) + e.count(t, "external_identity", e.b); n != 0 {
			t.Errorf("%s: %d identities", name, n)
		}
	}
	b := &browser{}
	code := e.code(t, b, hostA, "a+x@acme.example")
	untouched := e.rows(t)
	refused("another browser", e.verify(t, &browser{}, hostA, "a+x@acme.example", code))
	stranger := &browser{}
	stranger.keepBrowser(newBrowserValue())
	refused("a browser that never asked", e.verify(t, stranger, hostA, "a+x@acme.example", code))
	refused("A's code at B", e.verify(t, b, hostB, "a+x@acme.example", code))
	refused("another address", e.verify(t, b, hostA, "c@acme.example", code))
	refused("not an address", e.verify(t, b, hostA, "nobody", code))
	if e.rows(t) != untouched {
		t.Error("a code used where it was not sent wrote something")
	}
	refused("the same key, another tag", e.verify(t, b, hostA, "a+y@acme.example", code))
	e.exec(t, "UPDATE external_challenge SET expires_at = now()")
	refused("ten minutes later", e.verify(t, b, hostA, "a+x@acme.example", code))

	// A second request within the minute sends nothing, so the first code stays good.
	first := e.code(t, b, hostA, "d@acme.example")
	e.ask(t, b, hostA, "d@acme.example")
	if len(e.mail.take()) != 0 {
		t.Error("two mails in a minute")
	}
	if w := e.verify(t, b, hostA, "d@acme.example", first); w.Code != http.StatusOK {
		t.Errorf("the code after a second request = %d %s", w.Code, w.Body)
	}
	before := e.rows(t)
	wantProblem(t, "used twice", e.verify(t, b, hostA, "d@acme.example", first), http.StatusUnauthorized, "code_refused")
	if e.rows(t) != before {
		t.Error("a used code wrote something")
	}
}

func newBrowserValue() string { v, _ := newToken(); return v }

func (b *browser) keepBrowser(value string) {
	b.cookies = map[string]*http.Cookie{browserCookieName: browserCookie(value)}
}

// CI-X6 (code part): one address at two tenants, in one browser, is two people.
func TestOneAddressAtTwoTenants(t *testing.T) {
	e := newEnv(t)
	a := &browser{}
	e.signIn(t, a, hostA, email)
	atA := a.session()
	b := &browser{cookies: maps.Clone(a.cookies)} // a browser keeps cookies per address
	delete(b.cookies, portalcookie.Name)
	e.signIn(t, b, hostB, email)
	if b.session() == atA {
		t.Error("one session for two tenants")
	}
	pa := scalar[uuid.UUID](t, e, "SELECT principal_id FROM external_identity WHERE tenant_id = $1", e.a)
	pb := scalar[uuid.UUID](t, e, "SELECT principal_id FROM external_identity WHERE tenant_id = $1", e.b)
	if pa == pb {
		t.Fatal("one principal for two tenants")
	}
	e.exec(t, "UPDATE principals SET enabled = false WHERE tenant_id = $1 AND id = $2", e.a, pa)
	e.later(t, "2 minutes")
	if e.ask(t, a, hostA, email); len(e.mail.take()) != 0 {
		t.Error("a disabled person was mailed")
	}
	e.signIn(t, b, hostB, email)
}

// Two verifications at once, in two browsers, make one person.
func TestTwoFirstSignInsAtOnce(t *testing.T) {
	e := newEnv(t)
	type try struct {
		cookies []*http.Cookie
		code    string
	}
	var tries []try
	for range 4 {
		b := &browser{}
		tries = append(tries, try{code: e.code(t, b, hostA, email), cookies: b.list()})
		e.later(t, "61 seconds")
	}
	e.exec(t, "UPDATE external_challenge SET expires_at = now() + interval '5 minutes'")
	var wg sync.WaitGroup
	for _, x := range tries {
		wg.Go(func() {
			w := e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code/verify", cookies: x.cookies, body: body(t, map[string]string{"email": email, "code": x.code})})
			if w.Code != http.StatusOK {
				t.Errorf("verify = %d %s", w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	if p, i, s := e.count(t, "principals", e.a), e.count(t, "external_identity", e.a), e.count(t, "external_session", e.a); p != 1 || i != 1 || s != 4 {
		t.Errorf("%d principals, %d identities, %d sessions, want 1, 1 and 4", p, i, s)
	}
}

// Rule 6: what changed after the code went out counts. The answer is a wrong
// code's, and so is the trace: one more try, and nothing else.
func TestSettingsChangedAfterTheCode(t *testing.T) {
	e := newEnv(t)
	const blocked = `{"enabled": true, "methods": {"email": true}, "registration": "open", "blocked_domains": ["acme.example"]}`
	var customer, invitation uuid.UUID
	for name, c := range map[string]struct {
		doc            string
		before, change func()
	}{
		"domain blocked":                  {doc: openDoc, change: func() { e.settings(t, e.a, blocked) }},
		"registration set to invite-only": {doc: openDoc, change: func() { e.settings(t, e.a, closed) }},
		"emailed codes off":               {doc: openDoc, change: func() { e.settings(t, e.a, `{"enabled": true, "registration": "open"}`) }},
		"domain removed": {
			doc: closed, before: func() { customer = e.customer(t, e.a, "acme.example") },
			change: func() {
				e.seed(t, func() { e.exec(t, "DELETE FROM external_customer_domain WHERE customer_id = $1", customer) })
			},
		},
		"invitation withdrawn": {
			doc: closed, before: func() { invitation = e.invite(t, e.a, email, nil) },
			change: func() {
				e.exec(t, "UPDATE external_invitation SET withdrawn_at = now() WHERE id = $1", invitation)
			},
		},
		"invitation expired": {
			doc: closed, before: func() { invitation = e.invite(t, e.a, email, nil) },
			change: func() {
				e.exec(t, "UPDATE external_invitation SET expires_at = now() WHERE id = $1", invitation)
			},
		},
	} {
		e.settings(t, e.a, c.doc)
		if c.before != nil {
			c.before()
		}
		e.later(t, "2 minutes")
		b := &browser{}
		code := e.code(t, b, hostA, email)
		wrong := e.verify(t, b, hostA, email, "00000000")
		c.change()
		before := e.rows(t)
		got := e.verify(t, b, hostA, email, code)
		if answer(got) != answer(wrong) || got.Code != http.StatusUnauthorized {
			t.Errorf("%s: %s\nwant a wrong code's answer\n%s", name, answer(got), answer(wrong))
		}
		if tries := scalar[int](t, e, "SELECT attempts FROM external_challenge ORDER BY created_at DESC LIMIT 1"); tries != 2 {
			t.Errorf("%s: %d tries after two refused codes, want 2", name, tries)
		}
		e.exec(t, "UPDATE external_challenge SET attempts = 1 WHERE id = (SELECT id FROM external_challenge ORDER BY created_at DESC LIMIT 1)")
		if after := e.rows(t); after != before {
			t.Errorf("%s wrote more than the try:\n%s\nbefore\n%s", name, after, before)
		}
		e.exec(t, "DELETE FROM external_invitation")
	}
}

// An administrator removes a domain while someone signs in for the first time:
// the sign-in waits for the outside-access lock and then sees the removal.
func TestRemovedDomainRacingAFirstSignIn(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, closed)
	customer := e.customer(t, e.a, "acme.example")
	b := &browser{}
	code := e.code(t, b, hostA, email)

	admin, err := pgx.ConnectConfig(t.Context(), e.as(""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(context.Background()) }()
	if _, err := admin.Exec(t.Context(), "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	tx, err := admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtextextended('external_access:' || $1::text, 0))", e.a.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "DELETE FROM external_customer_domain WHERE customer_id = $1", customer); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	cookies := b.list()
	go func() {
		done <- e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code/verify", cookies: cookies, body: body(t, map[string]string{"email": email, "code": code})})
	}()
	pid := admin.PgConn().PID()
	eventually(t, "the sign-in waiting for the administrator", func() bool {
		return scalar[bool](t, e, "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1::int = ANY (pg_blocking_pids(pid)))", int64(pid))
	})
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, "the sign-in", <-done, http.StatusUnauthorized, "code_refused")
	if n := e.count(t, "external_identity", e.a) + e.count(t, "external_session", e.a) + e.count(t, "principals", e.a); n != 0 {
		t.Errorf("%d identities, sessions and principals, want none", n)
	}
}

// Rule 6: who is active, who waits, which customer, and that an existing
// identity keeps its state. CI-X20 (pending part).
func TestFirstSignInState(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, approval)
	accepted := e.customer(t, e.a, "accepted.example")
	other := e.customer(t, e.a)
	invitation := e.invite(t, e.a, "invited@accepted.example", &other)
	e.invite(t, e.a, "plain@else.example", nil)
	for a, want := range map[string]struct {
		state    string
		customer *uuid.UUID
	}{
		"new@else.example":         {"pending", nil},
		"someone@gmail.com":        {"pending", nil},
		"new@accepted.example":     {"active", &accepted},
		"invited@accepted.example": {"active", &other},
		"plain@else.example":       {"active", nil},
	} {
		b := &browser{}
		w := e.verify(t, b, hostA, a, e.code(t, b, hostA, a))
		status, session := "signed_in", true
		if want.state == "pending" {
			status, session = "pending", false
		}
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"status":"`+status+`"}` || (b.session() != "") != session {
			t.Errorf("%s = %d %s, session %q", a, w.Code, w.Body, b.session())
		}
		var state string
		var customer *uuid.UUID
		var sessions int
		if err := e.super.QueryRow(t.Context(), `SELECT state, customer_id, (SELECT count(*) FROM external_session s WHERE s.tenant_id = i.tenant_id AND s.identity_id = i.id)
			FROM external_identity i WHERE tenant_id = $1 AND subject = $2`, e.a, a).Scan(&state, &customer, &sessions); err != nil {
			t.Errorf("%s: %v", a, err)
			continue
		}
		if state != want.state || (customer == nil) != (want.customer == nil) || customer != nil && *customer != *want.customer || (sessions == 1) != session {
			t.Errorf("%s: %s, customer %v, %d sessions, want %s, %v", a, state, customer, sessions, want.state, want.customer)
		}
	}
	if !scalar[bool](t, e, "SELECT used_at IS NOT NULL FROM external_invitation WHERE id = $1", invitation) {
		t.Error("the invitation is still open")
	}

	// Accepting the domain later approves nobody.
	e.later(t, "2 minutes")
	e.seed(t, func() {
		e.exec(t, "INSERT INTO external_customer_domain (tenant_id, domain, customer_id) VALUES ($1, 'else.example', $2)", e.a, other)
	})
	b := &browser{}
	if w := e.verify(t, b, hostA, "new@else.example", e.code(t, b, hostA, "new@else.example")); !strings.Contains(w.Body.String(), `"pending"`) || b.session() != "" {
		t.Errorf("a waiting person at an accepted domain = %d %s", w.Code, w.Body)
	}
	if s := scalar[string](t, e, "SELECT state FROM external_identity WHERE subject = 'new@else.example'"); s != "pending" {
		t.Errorf("state = %s", s)
	}
}

// E1-10, CI-X20 (consent part): the current text's version, checked before the
// code, the same for every address, using no try.
//
// covers: verifyPortalCode 422
func TestConsent(t *testing.T) {
	e := newEnv(t)
	doc := func(v, text string) string {
		return `{"enabled": true, "methods": {"email": true}, "registration": "open", "consent": {"version": "` + v + `", "text": "` + text + `"}}`
	}
	e.settings(t, e.a, doc("2", "I agree."))
	b := &browser{}
	code := e.code(t, b, hostA, email)
	before := e.rows(t)
	want := answer(e.verify(t, b, hostA, email, code))
	for name, w := range map[string]*httptest.ResponseRecorder{
		"old version":        e.verify(t, b, hostA, email, code, "1"),
		"empty version":      e.verify(t, b, hostA, email, code, ""),
		"a wrong code":       e.verify(t, b, hostA, email, "00000000"),
		"an unknown address": e.verify(t, b, hostA, "nobody@nowhere.example", code),
		"not an address":     e.verify(t, b, hostA, "nobody", code),
	} {
		wantProblem(t, name, w, http.StatusUnprocessableEntity, "consent_required")
		if got := answer(w); got != want {
			t.Errorf("%s answers differently:\n%s\nwant\n%s", name, got, want)
		}
	}
	if e.rows(t) != before {
		t.Error("a refusal for consent wrote something")
	}
	if w := e.verify(t, b, hostA, email, code, "2"); w.Code != http.StatusOK {
		t.Fatalf("with consent = %d %s", w.Code, w.Body)
	}
	e.settings(t, e.a, doc("3", "I agree again."))
	for range 2 {
		e.later(t, "2 minutes")
		if w := e.verify(t, b, hostA, email, e.code(t, b, hostA, email), "3"); w.Code != http.StatusOK {
			t.Fatalf("with the new version = %d %s", w.Code, w.Body)
		}
	}
	if v := scalar[string](t, e, "SELECT string_agg(version, ',' ORDER BY version) FROM external_consent WHERE tenant_id = $1", e.a); v != "2,3" {
		t.Errorf("consents = %s, want 2,3", v)
	}
	e.settings(t, e.a, doc("4", ""))
	e.later(t, "2 minutes")
	e.signIn(t, b, hostA, email)
}

// CI-X22 (log part): one line for a registration and for a sign-in, with who,
// where and how it went, and never an address, a code or a token.
func TestSignInLog(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, approval)
	e.customer(t, e.a, "acme.example")
	b, c := &browser{}, &browser{}
	code := e.code(t, b, hostA, email)
	e.verify(t, b, hostA, email, "00000000")
	e.verify(t, b, hostA, email, code)
	e.later(t, "2 minutes")
	second := e.code(t, b, hostA, email)
	e.verify(t, b, hostA, email, second)
	waiting := e.code(t, c, hostA, "waiting@else.example")
	e.verify(t, c, hostA, "waiting@else.example", waiting)

	principal := func(a string) string {
		return scalar[uuid.UUID](t, e, "SELECT principal_id FROM external_identity WHERE subject = $1", a).String()
	}
	var got []string
	log := e.log.String()
	for line := range strings.Lines(log) {
		var l map[string]any
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatal(err)
		}
		if m, _ := l["msg"].(string); m == "outside user registered" || m == "outside user signed in" {
			if l["tenant_id"] != e.a.String() || l["method"] != "email" {
				t.Errorf("line = %s", line)
			}
			got = append(got, fmt.Sprintf("%s %v %v", m, l["principal_id"], l["result"]))
		}
	}
	ana, w := principal(email), principal("waiting@else.example")
	want := []string{
		"outside user registered " + ana + " active", "outside user signed in " + ana + " signed_in",
		"outside user signed in " + ana + " signed_in",
		"outside user registered " + w + " pending", "outside user signed in " + w + " pending",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q\nwant    %q", got, want)
	}
	for _, secret := range []string{"ana@", "acme.example", "waiting@", code, second, waiting, b.session(), strings.Split(b.session(), ".")[1], b.cookies[browserCookieName].Value} {
		if strings.Contains(log, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}

type noRelay struct{}

func (noRelay) Send(context.Context, mail.Message) error { return errors.New("smtp: connect: refused") }

// Rule 8: with the relay down the visitor sees nothing of it, and the operator
// gets an error without the address.
func TestMailServerDown(t *testing.T) {
	e := newEnv(t)
	q, err := mail.NewQueue(noRelay{}, mail.QueueOptions{Log: e.opts.Log, Meter: e.opts.Telemetry.MeterProvider})
	if err != nil {
		t.Fatal(err)
	}
	up := answer(e.ask(t, &browser{}, hostA, "bo@acme.example"))
	o := e.opts
	o.Mail = q
	e.h = e.handler(t, o)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); q.Run(ctx) }()
	if down := answer(e.ask(t, &browser{}, hostA, email)); down != up || !strings.HasPrefix(down, "202\n") {
		t.Errorf("answer = %s, want %s", down, up)
	}
	eventually(t, "the error in the log", func() bool { return strings.Contains(e.log.String(), "mail not sent") })
	cancel()
	<-done
	if strings.Contains(e.log.String(), "ana@") {
		t.Error("the log holds the address")
	}
}

type afterReply struct {
	t *testing.T
	w *httptest.ResponseRecorder
	n int
}

func (a *afterReply) Enqueue(context.Context, mail.Message) bool {
	a.n++
	if a.w.Code != http.StatusAccepted || !a.w.Flushed || strings.TrimSpace(a.w.Body.String()) != "{}" {
		a.t.Errorf("mail queued before the reply was sent: %d, flushed %v", a.w.Code, a.w.Flushed)
	}
	return true
}

func TestMailFollowsTheReply(t *testing.T) {
	e := newEnv(t)
	puzzle, solution := e.solved(t, hostA)
	a := &afterReply{t: t, w: httptest.NewRecorder()}
	o := e.opts
	o.Mail = a
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/portal/code", strings.NewReader(body(t, map[string]string{"email": email, "puzzle": puzzle, "solution": solution})))
	r.Host, r.RemoteAddr = hostA, proxyIP
	r.Header.Set("X-Real-IP", "198.51.100.1")
	r.Header.Set("Origin", "https://"+hostA)
	r.Header.Set("Content-Type", "application/json")
	e.handler(t, o).ServeHTTP(a.w, r)
	if a.n != 1 {
		t.Errorf("%d mails, want 1", a.n)
	}
}

// As a superuser row-level security is off, so nobody is served.
func TestWrongRoleServesNobody(t *testing.T) {
	e := newEnv(t)
	before := e.rows(t)
	for _, role := range []string{"", "nava_app"} {
		o := e.opts
		o.Pool = rolePool(t, e.as(role))
		h := e.handler(t, o)
		for op, q := range operations(t) {
			wantProblem(t, fmt.Sprintf("%s as %q", op, role), e.do(t, h, q), http.StatusInternalServerError, "internal_error")
		}
	}
	if e.rows(t) != before {
		t.Error("a refused request wrote")
	}
}

func TestAssertRole(t *testing.T) {
	e := newEnv(t)
	if err := AssertRole(t.Context(), e.opts.Pool); err != nil {
		t.Errorf("as nava_portal: %v", err)
	}
	if err := AssertRole(t.Context(), rolePool(t, e.as("nava_app"))); err == nil {
		t.Error("accepted nava_app")
	}
}
