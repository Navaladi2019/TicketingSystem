package portalsession_test

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
)

const (
	host   = "acme.portal.example"
	proxy  = "10.0.0.1:4000"
	origin = "https://acme.portal.example"
)

// fakeStore answers every token with one session and counts the calls: each
// stands for the database transaction the real store opens.
type fakeStore struct {
	calls   int
	host    string
	session portalsession.Session
	refusal string
	missing bool
	err     error
}

func (f *fakeStore) Check(_ context.Context, _ portalcookie.Token, h string) (portalsession.Session, string, bool, error) {
	f.calls++
	f.host = h
	return f.session, f.refusal, !f.missing, f.err
}

type env struct {
	h     http.Handler
	store *fakeStore
	value string
	now   time.Time
	// what the handlers behind Front saw
	api, staff int
	caller     identity.Principal
}

func newEnv(t *testing.T) *env {
	t.Helper()
	data, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	key, err := portalcookie.ParseKey(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	if err != nil {
		t.Fatal(err)
	}
	value, tok, err := key.New(uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	e := &env{value: value, now: time.Unix(1000, 0), store: &fakeStore{session: portalsession.Session{
		TenantID: tok.TenantID, IdentityID: uuid.New(), PrincipalID: uuid.New(), Method: "email",
	}}}
	c, err := portalsession.New(portalsession.Config{
		Rules: portalhost.Rules{Domain: "portal.example", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}, Key: key,
	}, e.store, reg, slog.New(slog.DiscardHandler), noop.NewMeterProvider(), func() time.Time { return e.now })
	if err != nil {
		t.Fatal(err)
	}
	e.h = c.Front(c.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		e.api++
		e.caller, _ = identity.FromContext(r.Context())
	})), http.HandlerFunc(func(http.ResponseWriter, *http.Request) { e.staff++ }))
	return e
}

type req struct {
	method, path, host, peer, ip, origin, cookie, bearer string
}

func (e *env) send(t *testing.T, q req) *httptest.ResponseRecorder {
	t.Helper()
	or := func(s, def string) string {
		if s == "" {
			return def
		}
		return s
	}
	r := httptest.NewRequestWithContext(t.Context(), or(q.method, http.MethodGet), or(q.path, "/api/v1/me"), nil)
	r.Host, r.RemoteAddr = or(q.host, host), or(q.peer, proxy)
	r.Header.Set("X-Real-IP", or(q.ip, "203.0.113.7"))
	if q.origin != "" {
		r.Header.Set("Origin", q.origin)
	}
	if q.cookie != "" {
		r.AddCookie(portalcookie.Cookie(q.cookie))
	}
	if q.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+q.bearer)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func TestASessionBecomesAnOutsideCaller(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if w := e.send(t, req{cookie: e.value, host: "ACME.portal.example:443"}); w.Code != http.StatusOK || e.api != 1 {
		t.Fatalf("status %d, %d calls", w.Code, e.api)
	}
	s := e.store.session
	want := identity.Principal{TenantID: s.TenantID, PrincipalID: s.PrincipalID, Kind: identity.PrincipalKindExternal,
		ClientID: identity.PortalClientID, ExternalIdentityID: s.IdentityID, ExternalMethod: "email"}
	if c := e.caller; c.Groups != nil || c.TenantID != want.TenantID || c.PrincipalID != want.PrincipalID || c.Kind != want.Kind ||
		c.ClientID != want.ClientID || c.ExternalIdentityID != want.ExternalIdentityID || c.ExternalMethod != want.ExternalMethod || c.IdPAlias != "" {
		t.Errorf("caller = %+v, want %+v", c, want)
	}
	if e.store.host != host {
		t.Errorf("the store was asked about host %q", e.store.host)
	}
}

// Steps b and c of the check, none of which reaches the database (CI-X14,
// CI-X15).
func TestRefusedBeforeAnyQuery(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		q    req
		both bool // send the genuine cookie
		want int
		code string
	}{
		"cookie and token":            {req{bearer: "x"}, true, 403, "forbidden"},
		"cookie, token and Origin":    {req{method: "POST", bearer: "x", origin: origin}, true, 403, "forbidden"},
		"write, no Origin":            {req{method: "POST"}, true, 403, "origin_not_allowed"},
		"write, sibling Origin":       {req{method: "POST", origin: "https://beta.portal.example"}, true, 403, "origin_not_allowed"},
		"write, null Origin":          {req{method: "DELETE", origin: "null"}, true, 403, "origin_not_allowed"},
		"preflight, sibling Origin":   {req{method: "OPTIONS", origin: "https://beta.portal.example"}, true, 403, "origin_not_allowed"},
		"write, no cookie, no Origin": {req{method: "PATCH"}, false, 403, "origin_not_allowed"},
		"token alone":                 {req{bearer: "x"}, false, 401, "invalid_token"},
		"token alone, write":          {req{method: "POST", bearer: "x", origin: origin}, false, 401, "invalid_token"},
		"nothing":                     {req{}, false, 401, "invalid_token"},
		"forged cookie":               {req{cookie: uuid.NewString() + "." + strings.Repeat("A", 43) + "." + strings.Repeat("A", 43)}, false, 401, "invalid_token"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			if c.both {
				c.q.cookie = e.value
			}
			w := e.send(t, c.q)
			if w.Code != c.want || !strings.Contains(w.Body.String(), `"code":"`+c.code+`"`) {
				t.Errorf("= %d %s, want %d %s", w.Code, w.Body, c.want, c.code)
			}
			if e.store.calls != 0 || e.api != 0 {
				t.Errorf("%d queries and %d handler calls, want none", e.store.calls, e.api)
			}
		})
	}
}

func TestTwoSessionCookiesAreRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	r.Host, r.RemoteAddr = host, proxy
	r.Header.Set("Cookie", portalcookie.Name+"="+e.value+"; "+portalcookie.Name+"="+e.value)
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || e.store.calls != 0 {
		t.Errorf("= %d with %d queries, want 401 and none", w.Code, e.store.calls)
	}
}

// A refused session, a missing one and a bad signature get one body; a store
// that cannot decide is 503, never a 401 that would end a good session.
func TestOneAnswerForEveryRefusedSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	forged := e.send(t, req{}).Body.String()
	e.store.refusal = "session expired"
	refused := e.send(t, req{cookie: e.value})
	e.store.refusal, e.store.missing = "", true
	missing := e.send(t, req{cookie: e.value})
	if refused.Code != 401 || missing.Code != 401 || refused.Body.String() != missing.Body.String() || refused.Body.String() != forged {
		t.Errorf("refused %d %s, missing %d %s, forged %s: want one 401 body", refused.Code, refused.Body, missing.Code, missing.Body, forged)
	}
	e.store.err = errors.New("connection refused: secret-host")
	down := e.send(t, req{cookie: e.value})
	if down.Code != http.StatusServiceUnavailable || down.Header().Get("Retry-After") == "" || strings.Contains(down.Body.String(), "secret-host") {
		t.Errorf("store down = %d %s", down.Code, down.Body)
	}
	if e.api != 0 {
		t.Error("a refused request reached the API")
	}
}

// What a portal address serves (CI-X14, CI-X20): paths are matched cleaned and
// decoded.
func TestPathsOnAPortalAddress(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]int{
		"/api/v1/me":                         200,
		"/api/v1/records/ticket":             200,
		"/api/v1/operatorish":                200, // no such route: the API's own 404
		"/":                                  302,
		"//":                                 302,
		"/api/v1/operator":                   404,
		"/api/v1/operator/":                  404,
		"/api/v1/operator/tenants":           404,
		"//api/v1/operator/tenants":          404,
		"/api//v1/operator/tenants":          404,
		"/api/v1%2foperator/tenants":         404,
		"/api%2Fv1%2Foperator%2Ftenants":     404,
		"/api/v1/me/../operator/tenants":     404,
		"/api/v1/me/%2e%2e/operator/tenants": 404,
		"/api/v1/me%2f..%2foperator":         404,
		// The router matches these undecoded, as an operator route.
		"/api/v1/operator/tenants/..%2f..%2fme":     404,
		"/api/v1/operator/tenants/%2e%2e%2f..%2fme": 404,
		"/api/v1/./me":              404,
		"/in/v1/hooks":              404,
		"/api/v1/../../in/v1/hooks": 404,
		"/portal/":                  404,
		"/embed/v1/nava.js":         404,
		"/console/config.json":      404,
		"/healthz":                  404,
		"/metrics":                  404,
		"/api/v2/me":                404,
		"/api/v1":                   404,
	} {
		e := newEnv(t)
		w := e.send(t, req{path: path, cookie: e.value})
		if w.Code != want || (want != 200) != (e.api == 0) || e.staff != 0 {
			t.Errorf("%s = %d (api %d, staff %d), want %d", path, w.Code, e.api, e.staff, want)
		}
		if want == 302 && w.Header().Get("Location") != "/portal/" {
			t.Errorf("%s redirects to %q", path, w.Header().Get("Location"))
		}
	}
	e := newEnv(t)
	if w := e.send(t, req{method: http.MethodPost, path: "/", cookie: e.value, origin: origin}); w.Code != http.StatusNotFound {
		t.Errorf("POST / = %d, want 404", w.Code)
	}
}

// A portal host is believed only from our proxies; other hosts go to staff.
func TestWhoMayNameAPortalAddress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if w := e.send(t, req{cookie: e.value, peer: "192.0.2.1:4000"}); w.Code != http.StatusNotFound || e.api+e.staff+e.store.calls != 0 {
		t.Errorf("an untrusted peer = %d, want 404 and nothing run", w.Code)
	}
	if e.send(t, req{cookie: e.value, host: "nava.example"}); e.staff != 1 || e.api+e.store.calls != 0 {
		t.Errorf("a staff address: staff %d, api %d, queries %d", e.staff, e.api, e.store.calls)
	}
}

func TestNetworkCeiling(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// Refused requests count: the ceiling comes first.
	for i := range 20 {
		if w := e.send(t, req{path: "/nothing"}); w.Code != http.StatusNotFound {
			t.Fatalf("request %d = %d", i+1, w.Code)
		}
	}
	w := e.send(t, req{cookie: e.value})
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" || e.store.calls != 0 {
		t.Errorf("request 21 = %d, Retry-After %q, %d queries", w.Code, w.Header().Get("Retry-After"), e.store.calls)
	}
	if w := e.send(t, req{cookie: e.value, ip: "203.0.113.8"}); w.Code != http.StatusOK {
		t.Errorf("another address = %d", w.Code)
	}
	for range 40 {
		e.send(t, req{host: "nava.example"})
	}
	if e.staff != 40 {
		t.Errorf("%d of 40 staff requests served", e.staff)
	}
	e.now = e.now.Add(time.Second)
	if w := e.send(t, req{cookie: e.value}); w.Code != http.StatusOK {
		t.Errorf("a second later = %d", w.Code)
	}
}

func TestCookieCeiling(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ip := func(i int) string { return netip.AddrFrom4([4]byte{203, 0, 113, byte(i)}).String() }
	for i := range 20 {
		if w := e.send(t, req{cookie: e.value, ip: ip(i)}); w.Code != http.StatusOK {
			t.Fatalf("request %d = %d", i+1, w.Code)
		}
	}
	if w := e.send(t, req{cookie: e.value, ip: ip(99)}); w.Code != http.StatusTooManyRequests || e.store.calls != 20 {
		t.Errorf("request 21 = %d with %d queries, want 429 and 20", w.Code, e.store.calls)
	}
	e.now = e.now.Add(100 * time.Millisecond)
	if w := e.send(t, req{cookie: e.value, ip: ip(99)}); w.Code != http.StatusOK {
		t.Errorf("0.1 s later = %d", w.Code)
	}
}

func TestNewNeedsADomainAndAKey(t *testing.T) {
	t.Parallel()
	if _, err := portalsession.New(portalsession.Config{Rules: portalhost.Rules{Domain: "portal.example"}}, &fakeStore{}, &problem.Registry{},
		slog.New(slog.DiscardHandler), noop.NewMeterProvider(), nil); err == nil {
		t.Error("New accepted a config with no key")
	}
}
