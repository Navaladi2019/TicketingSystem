//go:build integration

// TICK-1535 (S70 P17-09; ADR-017 D5 to D7, D18): outside users' session
// cookies on portal addresses, through the real handler and PostgreSQL. The
// rows are the ones nava-portal writes at sign-in.

package server_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak/keycloaktest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const (
	portalHostA = "acme.portal.test"
	portalHostB = "beta.portal.test"
	portalProxy = "10.9.8.7:40000"
	// portalOn is the settings with emailed codes on; type portal is exposed
	// as portalOpen exposes it.
	portalOn = `{"enabled": true, "methods": {"email": true}, "types": {"portal": {"read": ["short_description", "state", "requester"], "write": ["short_description"]}}}`
)

// portalSecret is NAVA_PORTAL_SESSION_KEY's 32 bytes.
var portalSecret = []byte(strings.Repeat("p", 32)) //nolint:gochecknoglobals // a constant

// stepClock is the limits' clock. Each request of sessionEnv.send moves it one
// second, so only a test of a limit meets one.
type stepClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *stepClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *stepClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type outsideSession struct {
	principal, identity uuid.UUID
	cookie              string
	hash                [32]byte
}

type sessionEnv struct {
	*etEnv
	key      portalcookie.Key
	clock    *stepClock
	sa, sb   outsideSession // one person signed in at A, one at B
	customer uuid.UUID      // sa's
}

// portalConfig is an installation with portal addresses under portal.test.
func portalConfig(t *testing.T) portalsession.Config {
	t.Helper()
	key, err := portalcookie.ParseKey(base64.StdEncoding.EncodeToString(portalSecret))
	if err != nil {
		t.Fatal(err)
	}
	codes, err := guestcode.ParseKey(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("g"), 32)))
	if err != nil {
		t.Fatal(err)
	}
	return portalsession.Config{Key: key, CodeKey: codes, Rules: portalhost.Rules{
		Domain: "portal.test", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.9.0.0/16")},
	}}
}

func newSessionEnv(t *testing.T) *sessionEnv {
	t.Helper()
	cfg := portalConfig(t)
	clock := &stepClock{t: time.Unix(1_800_000_000, 0)}
	e, x := newPortalEnvWith(t, server.WithClock(clock.now), server.WithPortal(cfg))
	s := &sessionEnv{etEnv: e, key: cfg.Key, clock: clock, customer: uuid.New()}
	e.setExternalAccess(t, portalOn)
	y := uuid.New()
	e.superExec(t, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES ($1, $2, 'external', NULL, 'y@example.test', true, now())`, e.b.id, y)
	// Rows an administrator or operator writes with an audit entry; the entry
	// is not what these tests are about.
	e.noTriggers(t, func() {
		e.superExec(t, "INSERT INTO portal_address (host, tenant_id) VALUES ($1, $2), ($3, $4)", portalHostA, e.a.id, portalHostB, e.b.id)
		e.superExec(t, "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1, $2, 'Customer')", e.a.id, s.customer)
		e.superExec(t, "INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1, $2::text::jsonb)", e.b.id, portalOn)
	})
	s.sa = s.signIn(t, e.a.id, x, &s.customer)
	s.sb = s.signIn(t, e.b.id, y, nil)
	return s
}

func (e *etEnv) noTriggers(t *testing.T, f func()) {
	t.Helper()
	e.superExec(t, "SET session_replication_role = replica")
	f()
	e.superExec(t, "RESET session_replication_role")
}

// signIn writes what nava-portal writes for an emailed-code sign-in.
func (e *sessionEnv) signIn(t *testing.T, tenant, principal uuid.UUID, customer *uuid.UUID) outsideSession {
	t.Helper()
	value, tok, err := e.key.New(tenant)
	if err != nil {
		t.Fatal(err)
	}
	s := outsideSession{principal: principal, identity: uuid.New(), cookie: value, hash: tok.TokenHash}
	e.superExec(t, `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, customer_id, email_domain, state)
		VALUES ($1, $2, $3, 'email', $4, $5, 'customer.test', 'active')`, tenant, s.identity, principal, principal.String()+"@customer.test", customer)
	e.superExec(t, `INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at)
		VALUES ($1, $2, $3, now() + interval '168 hours', now())`, tenant, s.hash[:], s.identity)
	return s
}

type portalReq struct {
	method, path, host, peer, cookie, bearer, idemKey, ifMatch, body string
	origin                                                           string // "" is the host's own on a write, "-" none
	forwardedHost                                                    string
	ip                                                               string // the caller's; "" is one fixed address
	still                                                            bool   // leave the clock alone
}

func (e *sessionEnv) send(t *testing.T, q portalReq) *httptest.ResponseRecorder {
	t.Helper()
	if !q.still {
		e.clock.add(time.Second)
	}
	if q.method == "" {
		q.method = http.MethodGet
	}
	if q.host == "" {
		q.host = portalHostA
	}
	if q.peer == "" {
		q.peer = portalProxy
	}
	r := httptest.NewRequestWithContext(t.Context(), q.method, q.path, strings.NewReader(q.body))
	r.Host, r.RemoteAddr = q.host, q.peer
	r.Header.Set("X-Real-IP", cmp.Or(q.ip, "203.0.113.7"))
	if q.origin == "" && q.method != http.MethodGet {
		q.origin = "https://" + q.host
	}
	for name, v := range map[string]string{"Origin": strings.TrimPrefix(q.origin, "-"), "Idempotency-Key": q.idemKey, "If-Match": q.ifMatch, "X-Forwarded-Host": q.forwardedHost} {
		if v != "" {
			r.Header.Set(name, v)
		}
	}
	if q.body != "" {
		r.Header.Set("Content-Type", "application/json")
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

// resign gives the secret of value to another tenant, with a genuine
// signature: what someone holding the key, or a service bug, could make.
func resign(value string, tenant uuid.UUID) string {
	signed := tenant.String() + "." + strings.Split(value, ".")[1]
	m := hmac.New(sha256.New, portalSecret)
	m.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// A signed-in outside user works as themselves on their tenant's address:
// they raise a ticket, and see it and no other.
//
// covers: getMe 200
// covers: createRecord 201
// covers: listRecords 200
func TestPortalSessionRaisesAndFollowsATicket(t *testing.T) {
	e := newSessionEnv(t)
	e.mustCreateRec(t, "user-a", "portal", "ps-staff", `{"short_description": "staff's"}`)
	me := e.send(t, portalReq{path: "/api/v1/me", cookie: e.sa.cookie})
	var who struct {
		UserID   uuid.UUID `json:"user_id"`
		TenantID uuid.UUID `json:"tenant_id"`
		Groups   []string  `json:"groups"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &who); err != nil || me.Code != http.StatusOK || who.UserID != e.sa.principal || who.TenantID != e.a.id || len(who.Groups) != 0 {
		t.Fatalf("me = %d %s", me.Code, me.Body)
	}
	made := e.send(t, portalReq{method: http.MethodPost, path: "/api/v1/records/portal", cookie: e.sa.cookie, idemKey: "ps-1", body: `{"data": {"short_description": "mine"}}`})
	if made.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", made.Code, made.Body)
	}
	var rec recBody
	if err := json.Unmarshal(made.Body.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	var requester uuid.UUID
	if err := e.super.QueryRow(t.Context(), "SELECT requester_id FROM records WHERE tenant_id = $1 AND id = $2", e.a.id, rec.ID).Scan(&requester); err != nil || requester != e.sa.principal {
		t.Errorf("the ticket's requester = %s, %v, want the caller", requester, err)
	}
	list := e.send(t, portalReq{path: "/api/v1/records/portal", cookie: e.sa.cookie})
	if ids := recordIDs(t, list); !slices.Equal(ids, []string{rec.ID}) {
		t.Errorf("list = %v, want only %s", ids, rec.ID)
	}
	if home := e.send(t, portalReq{path: "/"}); home.Code != http.StatusFound || home.Header().Get("Location") != "/portal/" {
		t.Errorf("GET / = %d to %q", home.Code, home.Header().Get("Location"))
	}
}

// CI-X1: on every /api/v1 operation, A's secret under B's tenant id, signed or
// not, and A's session on B's address are 401. X-Forwarded-Host changes
// nothing, and a portal host from a peer that is not our proxy is 404.
func TestPortalSessionNeverCrossesTenants(t *testing.T) {
	e := newSessionEnv(t)
	swapped := e.b.id.String() + e.sa.cookie[36:]
	before := e.tenantWrites(t)
	for _, op := range tenantOps(t) {
		for name, q := range map[string]portalReq{
			"A's secret with B's id":         {host: portalHostB, cookie: swapped},
			"the same, signed":               {host: portalHostB, cookie: resign(e.sa.cookie, e.b.id)},
			"signed, on A's address":         {cookie: resign(e.sa.cookie, e.b.id)},
			"A's session on B's address":     {host: portalHostB, cookie: e.sa.cookie},
			"with a forged X-Forwarded-Host": {host: portalHostB, cookie: e.sa.cookie, forwardedHost: portalHostA},
			"on an address nobody has":       {host: "nobody.portal.test", cookie: e.sa.cookie},
			"no cookie":                      {},
		} {
			q.method, q.path, q.idemKey = op.Method, op.url(), uuid.NewString()
			if w := e.send(t, q); w.Code != http.StatusUnauthorized {
				t.Errorf("%s: %s = %d %s, want 401", op, name, w.Code, w.Body)
			}
		}
		if w := e.send(t, portalReq{method: op.Method, path: op.url(), cookie: e.sa.cookie, peer: "192.0.2.4:1"}); w.Code != http.StatusNotFound {
			t.Errorf("%s: from an untrusted peer = %d, want 404", op, w.Code)
		}
	}
	if after := e.tenantWrites(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("refused requests wrote: before %v, after %v", before, after)
	}
	if w := e.send(t, portalReq{path: "/api/v1/me", cookie: e.sa.cookie, forwardedHost: portalHostB}); w.Code != http.StatusOK {
		t.Errorf("A's session on A's address with a forged X-Forwarded-Host = %d, want 200", w.Code)
	}
	if w := e.send(t, portalReq{path: "/api/v1/me", cookie: e.sb.cookie, host: portalHostB}); w.Code != http.StatusOK || strings.Contains(w.Body.String(), e.a.id.String()) {
		t.Errorf("B's session on B's address = %d %s", w.Code, w.Body)
	}
}

// CI-X9: each recheck, switched off under a live session, makes the next
// request 401 with one body; switched back on, the session works again.
func TestPortalSessionIsRecheckedOnEveryRequest(t *testing.T) {
	e := newSessionEnv(t)
	a, id := e.a.id, e.sa.identity
	untriggered := func(sql string, args ...any) func() {
		return func() { e.noTriggers(t, func() { e.superExec(t, sql, args...) }) }
	}
	settings := func(doc string) func() { return func() { e.setExternalAccess(t, doc) } }
	state := func(s string) func() {
		return func() {
			execTenant(t, e.super, platformtest.StateChange, a, "UPDATE tenants SET state = $2 WHERE id = $1", a, s)
		}
	}
	session := func(set string) func() {
		return func() {
			e.superExec(t, "UPDATE external_session SET "+set+" WHERE tenant_id = $1 AND token_hash = $2", a, e.sa.hash[:])
		}
	}
	var body string
	for _, c := range []struct {
		name    string
		off, on func()
	}{
		{"tenant suspended", state("suspended"), state("active")},
		{"address retired", untriggered("UPDATE portal_address SET retired_at = now() WHERE host = $1", portalHostA), untriggered("UPDATE portal_address SET retired_at = NULL WHERE host = $1", portalHostA)},
		{"access off", settings(strings.Replace(portalOn, `"enabled": true`, `"enabled": false`, 1)), settings(portalOn)},
		{"method off", settings(strings.Replace(portalOn, `"email": true`, `"email": false, "oidc": true, "guest": true`, 1)), settings(portalOn)},
		{"domain blocked", settings(strings.Replace(portalOn, `{`, `{"blocked_domains": ["customer.test"], `, 1)), settings(portalOn)},
		{"customer off", untriggered("UPDATE external_customer SET enabled = false WHERE id = $1", e.customer), untriggered("UPDATE external_customer SET enabled = true WHERE id = $1", e.customer)},
		{"identity pending", untriggered("UPDATE external_identity SET state = 'pending' WHERE id = $1", id), untriggered("UPDATE external_identity SET state = 'active' WHERE id = $1", id)},
		{"identity retired", untriggered("UPDATE external_identity SET state = 'retired' WHERE id = $1", id), untriggered("UPDATE external_identity SET state = 'active' WHERE id = $1", id)},
		{"principal disabled", untriggered("UPDATE principals SET enabled = false WHERE id = $1", e.sa.principal), untriggered("UPDATE principals SET enabled = true WHERE id = $1", e.sa.principal)},
		{"expired", session("expires_at = now()"), session("expires_at = now() + interval '1 hour'")},
		{"idle", session("idle_at = now() - interval '12 hours'"), session("idle_at = now() - interval '11 hours 59 minutes'")},
	} {
		c.off()
		w := e.send(t, portalReq{path: "/api/v1/me", cookie: e.sa.cookie})
		wantProblem(t, w, http.StatusUnauthorized, problem.InvalidToken)
		if b := withoutInstance(t, w); body == "" {
			body = b
		} else if b != body {
			t.Errorf("%s: body %s, want the same as the others %s", c.name, b, body)
		}
		c.on()
		if w := e.send(t, portalReq{path: "/api/v1/me", cookie: e.sa.cookie}); w.Code != http.StatusOK {
			t.Fatalf("%s undone = %d %s, want 200", c.name, w.Code, w.Body)
		}
	}
	// A session that was never there reads the same.
	unknown, _, err := e.key.New(a)
	if err != nil {
		t.Fatal(err)
	}
	if b := withoutInstance(t, e.send(t, portalReq{path: "/api/v1/me", cookie: unknown})); b != body {
		t.Errorf("unknown session: body %s, want %s", b, body)
	}
}

// CI-X14, CI-X20: the two ways in never mix, and a portal address serves
// nothing but the tenant API.
func TestPortalAndStaffAddressesStayApart(t *testing.T) {
	e := newSessionEnv(t)
	create := portalReq{method: http.MethodPost, path: "/api/v1/records/portal", cookie: e.sa.cookie, body: `{"data": {"short_description": "x"}}`}
	before := e.tenantWrites(t)
	for name, c := range map[string]struct {
		change func(*portalReq)
		status int
	}{
		"sibling's Origin": {func(q *portalReq) { q.origin = "https://" + portalHostB }, 403},
		"no Origin":        {func(q *portalReq) { q.origin = "-" }, 403},
		"cookie and token": {func(q *portalReq) { q.bearer = "user-a" }, 403},
		"token alone":      {func(q *portalReq) { q.cookie, q.bearer = "", "user-a" }, 401},
		"cookie on staff's address": {func(q *portalReq) {
			q.host = "nava.test"
		}, 401},
	} {
		q := create
		q.idemKey = uuid.NewString()
		c.change(&q)
		if w := e.send(t, q); w.Code != c.status {
			t.Errorf("%s = %d %s, want %d", name, w.Code, w.Body, c.status)
		}
	}
	if after := e.tenantWrites(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("refused creates wrote: before %v, after %v", before, after)
	}
	for _, path := range []string{"/api/v1/operator/tenants", "//api/v1/operator/tenants", "/api/v1%2foperator/tenants",
		"/api/v1/operator/tenants/..%2f..%2fme", "/api/v1/operator/tenants/%2e%2e%2f..%2fme", "/in/v1/x", "/", "/embed/v1/nava.js"} {
		want := http.StatusNotFound
		if path == "/" {
			want = http.StatusFound
		}
		if w := e.send(t, portalReq{path: path, cookie: e.sa.cookie}); w.Code != want {
			t.Errorf("%s = %d, want %d", path, w.Code, want)
		}
	}
	// On a staff address a token works as ever, with or without a cookie.
	for _, cookie := range []string{"", e.sa.cookie} {
		if w := e.send(t, portalReq{path: "/api/v1/me", host: "nava.test", cookie: cookie, bearer: "user-a"}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), e.a.user.PrincipalID.String()) {
			t.Errorf("staff token with cookie %q = %d %s", cookie, w.Code, w.Body)
		}
	}
	// An operation outside E1-6 stays closed to a real session.
	wantProblem(t, e.send(t, portalReq{path: "/api/v1/groups", cookie: e.sa.cookie}), http.StatusForbidden, problem.ExternalNotAllowed)
}

// On a staff address every token, good or bad, gets the same answer with
// NAVA_PORTAL_DOMAIN set as without it, through the real token validation.
func TestStaffSignInIsTheSameWithPortalAddresses(t *testing.T) {
	v := newIDEnv(t, nil)
	cfg := portalConfig(t)
	cookie, _, err := cfg.Key.New(v.e.a.id)
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	handler := func(extra ...server.Option) http.Handler {
		store := pgstore.New(v.e.pool)
		h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, v.realm.Resolver(t, store), store, append(extra,
			server.WithFirstPartyClients([]string{testFirstParty}), server.WithPool(v.e.pool), server.WithAllocatorPool(etAllocPool(t, v.e.pool)))...)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	unset, set := handler(), handler(server.WithPortal(cfg))
	token := v.realm.Mint(t, keycloaktest.Token{Subject: "a-user", Orgs: map[string]string{"tenant-a": "org-a"}, AuthorizedParty: testFirstParty})
	check := func(name, authorization string, status int, code problem.Code) {
		t.Helper()
		for _, c := range []string{"", cookie} {
			send := func(h http.Handler) *httptest.ResponseRecorder {
				r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
				r.Host, r.RemoteAddr = "nava.test", portalProxy
				if authorization != "" {
					r.Header.Set("Authorization", authorization)
				}
				if c != "" {
					r.AddCookie(portalcookie.Cookie(c))
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}
			was, is := send(unset), send(set)
			if code != "" {
				wantProblem(t, was, status, code)
			} else if was.Code != status {
				t.Fatalf("%s, domain unset = %d %s, want %d", name, was.Code, was.Body, status)
			}
			if is.Code != was.Code || withoutInstance(t, is) != withoutInstance(t, was) || is.Header().Get("WWW-Authenticate") != was.Header().Get("WWW-Authenticate") {
				t.Errorf("%s (cookie %t): domain set = %d %s, unset = %d %s", name, c != "", is.Code, is.Body, was.Code, was.Body)
			}
		}
	}
	check("valid token", "Bearer "+token, http.StatusOK, "")
	check("no token", "", http.StatusUnauthorized, problem.InvalidToken)
	check("invalid token", "Bearer "+token+"x", http.StatusUnauthorized, problem.InvalidToken)
	v.setState(t, roleLoginPool(t, "nava_onboard", 2), v.e.a.id, "suspended")
	check("suspended tenant", "Bearer "+token, http.StatusForbidden, problem.TenantSuspended)
}

// idle_at moves at most every 5 minutes, and never for a refused request.
func TestPortalSessionMarksItselfUsed(t *testing.T) {
	e := newSessionEnv(t)
	set := func(ago string) {
		e.superExec(t, "UPDATE external_session SET idle_at = now() - $3::text::interval WHERE tenant_id = $1 AND token_hash = $2", e.a.id, e.sa.hash[:], ago)
	}
	age := func() (s float64) {
		if err := e.super.QueryRow(t.Context(), "SELECT extract(epoch FROM now() - idle_at)::float8 FROM external_session WHERE tenant_id = $1 AND token_hash = $2", e.a.id, e.sa.hash[:]).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	use := func(host string) { e.send(t, portalReq{path: "/api/v1/me", cookie: e.sa.cookie, host: host}) }
	set("4 minutes")
	if use(portalHostA); age() < 230 {
		t.Errorf("used 4 minutes ago: idle_at moved to %.0f s ago", age())
	}
	set("6 minutes")
	if use(portalHostB); age() < 350 {
		t.Errorf("a refused request moved idle_at to %.0f s ago", age())
	}
	if use(portalHostA); age() > 60 {
		t.Errorf("used 6 minutes ago: idle_at still %.0f s ago", age())
	}
}

// Twenty requests a second from one network, on portal addresses only.
func TestPortalNetworkCeiling(t *testing.T) {
	e := newSessionEnv(t)
	for i := range 20 {
		if w := e.send(t, portalReq{path: "/api/v1/me", still: i > 0}); w.Code != http.StatusUnauthorized {
			t.Fatalf("request %d = %d", i+1, w.Code)
		}
	}
	w := e.send(t, portalReq{path: "/api/v1/me", cookie: e.sa.cookie, still: true})
	wantProblem(t, w, http.StatusTooManyRequests, problem.RateLimited)
	if w.Header().Get("Retry-After") == "" {
		t.Error("429 with no Retry-After")
	}
	for i := range 40 {
		if w := e.send(t, portalReq{path: "/api/v1/me", host: "nava.test", bearer: "user-a", still: true}); w.Code != http.StatusOK {
			t.Fatalf("staff request %d = %d %s", i+1, w.Code, w.Body)
		}
	}
}

// Ten new tickets in any hour for one outside user: the eleventh is 429 and
// writes nothing. A refused create and a replay use none of the ten.
//
// covers: createRecord 429
func TestOutsideUserRaisesTenTicketsAnHour(t *testing.T) {
	e := newSessionEnv(t)
	create := func(cookie, key, body string) *httptest.ResponseRecorder {
		return e.send(t, portalReq{method: http.MethodPost, path: "/api/v1/records/portal", cookie: cookie, idemKey: key, body: body})
	}
	const ok = `{"data": {"short_description": "x"}}`
	for i := range 12 {
		if w := create(e.sa.cookie, fmt.Sprintf("bad-%d", i), `{"data": {"short_description": 1}}`); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid create = %d %s", w.Code, w.Body)
		}
	}
	for i := range 10 {
		if w := create(e.sa.cookie, fmt.Sprintf("t-%d", i), ok); w.Code != http.StatusCreated {
			t.Fatalf("ticket %d = %d %s", i+1, w.Code, w.Body)
		}
	}
	before := e.tenantWrites(t)
	w := create(e.sa.cookie, "t-10", ok)
	wantProblem(t, w, http.StatusTooManyRequests, problem.RateLimited)
	if ra := w.Header().Get("Retry-After"); len(ra) != 4 { // just under an hour, in seconds
		t.Errorf("Retry-After = %q, want the time until the first ticket is an hour old", ra)
	}
	if after := e.tenantWrites(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("the eleventh ticket wrote: before %v, after %v", before, after)
	}
	if w := create(e.sa.cookie, "t-3", ok); w.Code != http.StatusCreated {
		t.Errorf("a replay over the limit = %d, want the stored 201", w.Code)
	}
	if rec := e.createRec(t, "user-a", "portal", "staff-1", `{"short_description": "x"}`); rec.Code != http.StatusCreated {
		t.Errorf("staff create = %d", rec.Code)
	}
	e.clock.add(time.Hour)
	if w := create(e.sa.cookie, "t-10", ok); w.Code != http.StatusCreated {
		t.Errorf("an hour later, with the refused key = %d %s", w.Code, w.Body)
	}
}

// With the database gone a portal request is 503 on every operation open to
// outside users, and the session is still there.
//
// covers: getMe 503
// covers: listEntityTypes 503
// covers: getEntityType 503
// covers: getEntityTypeCapabilities 503
// covers: listRecords 503
// covers: getRecord 503
// covers: getRecordHistory 503
// covers: listRecordComments 503
// covers: listRecordTransitions 503
// covers: getTenantTheme 503
func TestPortalSessionSurvivesADatabaseFailure(t *testing.T) {
	e := newSessionEnv(t)
	e.pool.Close()
	for _, op := range tenantOps(t) {
		if !op.marked {
			continue
		}
		w := e.send(t, portalReq{method: op.Method, path: op.url(), cookie: e.sa.cookie, idemKey: uuid.NewString()})
		wantProblem(t, w, http.StatusServiceUnavailable, problem.RetryLater)
		if w.Header().Get("Retry-After") == "" {
			t.Errorf("%s: 503 with no Retry-After", op)
		}
	}
	var n int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM external_session").Scan(&n); err != nil || n != 2 {
		t.Errorf("%d sessions left, %v, want both", n, err)
	}
}
