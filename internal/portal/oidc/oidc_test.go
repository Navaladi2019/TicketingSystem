package oidc_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portal"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc/oidctest"
)

const (
	settingsPath = "/.well-known/openid-configuration"
	redirectURI  = "https://acme.portal.test/portal/sso/callback/x"
)

// clock is a time tests can move.
type clock struct{ offset atomic.Int64 }

func (c *clock) now() time.Time          { return time.Now().Add(time.Duration(c.offset.Load())) }
func (c *clock) advance(d time.Duration) { c.offset.Add(int64(d)) }

type rig struct {
	*oidc.Adapter
	company *oidctest.Company
	c       portal.Company
	clock   *clock
}

func newRig(t *testing.T, change ...func(*oidc.Options)) *rig {
	t.Helper()
	r := &rig{company: oidctest.New(t), clock: &clock{}}
	r.company.Clock(r.clock.now)
	o := oidc.Options{Client: oidctest.Client(t, r.company), Now: r.clock.now}
	for _, f := range change {
		f(&o)
	}
	var err error
	if r.Adapter, err = oidc.New(o); err != nil {
		t.Fatal(err)
	}
	r.c = portal.Company{TenantID: uuid.New(), ID: uuid.New(), Issuer: r.company.Issuer, ClientID: oidctest.ClientID}
	return r
}

func ana(over map[string]any) map[string]any {
	claims := map[string]any{"sub": "ana-1", "email": "ana@acme.example"}
	for name, v := range over {
		claims[name] = v
	}
	return claims
}

// signIn goes to the company and back.
func (r *rig) signIn(t *testing.T, claims map[string]any) (portal.CompanyPerson, error) {
	t.Helper()
	a := portal.Attempt{RedirectURI: redirectURI, State: "s", Nonce: "n-1", Verifier: strings.Repeat("v", 43)}
	page, err := r.SignInPage(t.Context(), r.c, a)
	if err != nil {
		t.Fatalf("sign-in page: %v", err)
	}
	return r.Person(t.Context(), r.c, a, r.company.Approve(t, page, claims).Get("code"))
}

func wantUnreachable(t *testing.T, name string, err error, want bool) {
	t.Helper()
	if err == nil || errors.Is(err, portal.ErrCompanyUnreachable) != want {
		t.Errorf("%s: %v; unreachable should be %v", name, err, want)
	}
	if err != nil && strings.Contains(err.Error(), "company-error-text") {
		t.Errorf("%s: the error quotes the company: %v", name, err)
	}
}

func TestSignInPage(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.company.Settings(func(doc map[string]any) { doc["authorization_endpoint"] = r.company.Issuer + "/authorize?p=1" })
	page, err := r.SignInPage(t.Context(), r.c, portal.Attempt{RedirectURI: redirectURI, State: "st", Nonce: "no", Verifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	// The challenge is the one of RFC 7636, appendix B.
	want := url.Values{
		"p": {"1"}, "response_type": {"code"}, "response_mode": {"query"}, "scope": {"openid email"}, "client_id": {oidctest.ClientID},
		"redirect_uri": {redirectURI}, "state": {"st"}, "nonce": {"no"},
		"code_challenge": {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"}, "code_challenge_method": {"S256"},
	}
	if got := u.Query().Encode(); got != want.Encode() {
		t.Errorf("query = %s\nwant    %s", got, want.Encode())
	}
}

func TestPerson(t *testing.T) {
	t.Parallel()
	for _, alg := range []string{"RS256", "PS256", "ES256"} {
		r := newRig(t)
		r.company.Rotate(t, alg)
		r.c.OrgClaim = "hd"
		p, err := r.signIn(t, ana(map[string]any{"hd": "acme.example", "email_verified": false}))
		if want := (portal.CompanyPerson{Subject: "ana-1", Email: "ana@acme.example", Organization: "acme.example"}); err != nil || p != want {
			t.Errorf("%s: %+v, %v; want %+v", alg, p, err, want)
		}
	}
	r := newRig(t)
	if p, err := r.signIn(t, ana(map[string]any{"hd": "acme.example", "email": 7})); err != nil || p.Email != "" || p.Organization != "" {
		t.Errorf("an email that is no text, and a claim nobody asked for: %+v, %v", p, err)
	}
	if p, err := r.signIn(t, ana(map[string]any{"aud": []string{oidctest.ClientID, "other"}, "azp": oidctest.ClientID})); err != nil || p.Subject != "ana-1" {
		t.Errorf("two audiences with our azp: %+v, %v", p, err)
	}
}

func TestIDTokenRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	at := func(d time.Duration) int64 { return time.Now().Add(d).Unix() }
	for name, over := range map[string]map[string]any{
		"another issuer":               {"iss": "https://other.example"},
		"no issuer":                    {"iss": nil},
		"another audience":             {"aud": "other"},
		"no audience":                  {"aud": nil},
		"two audiences, no azp":        {"aud": []string{oidctest.ClientID, "other"}},
		"two audiences, another azp":   {"aud": []string{oidctest.ClientID, "other"}, "azp": "other"},
		"expired past the skew":        {"exp": at(-40 * time.Second)},
		"no expiry":                    {"exp": nil},
		"issued in the future":         {"iat": at(time.Minute)},
		"another nonce":                {"nonce": "n-2"},
		"no nonce":                     {"nonce": nil},
		"no subject":                   {"sub": nil},
		"empty subject":                {"sub": ""},
		"subject too long":             {"sub": strings.Repeat("s", 256)},
		"subject the store can't hold": {"sub": "a\x00b"},
	} {
		_, err := r.signIn(t, ana(over))
		wantUnreachable(t, name, err, false)
	}
	if _, err := r.signIn(t, ana(map[string]any{"exp": at(-20 * time.Second)})); err != nil {
		t.Errorf("expired within the skew: %v", err)
	}
}

// A token must not choose how it is checked.
func TestIDTokenAlgorithms(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	good, err := r.company.Sign(map[string]any{"iss": r.company.Issuer, "aud": oidctest.ClientID, "nonce": "n-1", "sub": "ana-1", "exp": time.Now().Add(time.Minute).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	part := strings.Split(good, ".")
	header := func(v string) string { return base64.RawURLEncoding.EncodeToString([]byte(v)) }
	for name, raw := range map[string]string{
		"none":              header(`{"alg":"none"}`) + "." + part[1] + ".",
		"HS256":             header(`{"alg":"HS256","kid":"key-1"}`) + "." + part[1] + "." + part[2],
		"RS512":             header(`{"alg":"RS512","kid":"key-1"}`) + "." + part[1] + "." + part[2],
		"ES256, an RSA key": header(`{"alg":"ES256","kid":"key-1"}`) + "." + part[1] + "." + part[2],
		"another signature": part[0] + "." + part[1] + "." + header("signature"),
		"another payload":   part[0] + "." + header(`{"sub":"eve"}`) + "." + part[2],
		"two parts":         part[0] + "." + part[1],
		"not a token":       "x",
		"empty":             "",
	} {
		r.company.Answer("/token", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"id_token":"` + raw + `"}`)) })
		_, err := r.Person(t.Context(), r.c, portal.Attempt{Nonce: "n-1"}, "c")
		wantUnreachable(t, name, err, false)
	}
	r.company.Answer("/token", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"id_token":"` + good + `"}`)) })
	if _, err := r.Person(t.Context(), r.c, portal.Attempt{Nonce: "n-1"}, "c"); err != nil {
		t.Errorf("the unchanged token: %v", err)
	}
	// An attempt with no nonce can match no token.
	_, err = r.Person(t.Context(), r.c, portal.Attempt{}, "c")
	wantUnreachable(t, "no nonce asked for", err, false)
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "company-error-text", code) }
}

func redirectTo(address string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, address, http.StatusFound) }
}

func hangUp(w http.ResponseWriter, _ *http.Request) { panic(http.ErrAbortHandler) }

// E3-4 step 3 and the readiness table: which failure is "unreachable" and which
// is a refusal, at each address.
func TestUnreachableOrFailed(t *testing.T) {
	t.Parallel()
	var elsewhere atomic.Int64
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	t.Cleanup(other.Close)
	for _, tc := range []struct {
		name, path  string
		answer      http.HandlerFunc
		unreachable bool
	}{
		{"settings 500", settingsPath, status(500), true},
		{"settings 404", settingsPath, status(404), true},
		{"settings redirect", settingsPath, redirectTo(other.URL), true},
		{"settings no answer", settingsPath, hangUp, true},
		{"settings not JSON", settingsPath, status(200), true},
		{"token 500", "/token", status(500), true},
		{"token 503", "/token", status(503), true},
		{"token no answer", "/token", hangUp, true},
		{"token 400", "/token", status(400), false},
		{"token redirect", "/token", redirectTo(other.URL), false},
		{"token not JSON", "/token", status(200), false},
		{"token too long", "/token", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 2<<20)) }, false},
		{"keys 500", "/keys", status(500), true},
		{"keys no answer", "/keys", hangUp, true},
		{"keys 404", "/keys", status(404), false},
		{"keys redirect", "/keys", redirectTo(other.URL), false},
		{"keys not JSON", "/keys", status(200), false},
	} {
		r := newRig(t)
		a := portal.Attempt{RedirectURI: redirectURI, Nonce: "n-1", Verifier: "v"}
		if tc.path == settingsPath {
			r.company.Answer(tc.path, tc.answer)
			_, err := r.SignInPage(t.Context(), r.c, a)
			wantUnreachable(t, tc.name+", at start", err, true)
			r.clock.advance(31 * time.Second)
			_, err = r.Person(t.Context(), r.c, a, "c")
			wantUnreachable(t, tc.name+", at callback", err, true)
			continue
		}
		page, err := r.SignInPage(t.Context(), r.c, a)
		if err != nil {
			t.Fatal(err)
		}
		code := r.company.Approve(t, page, ana(nil)).Get("code")
		r.company.Answer(tc.path, tc.answer)
		_, err = r.Person(t.Context(), r.c, a, code)
		wantUnreachable(t, tc.name, err, tc.unreachable)
	}
	if n := elsewhere.Load(); n != 0 {
		t.Errorf("%d redirects followed", n)
	}
}

func TestSettingsRefused(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(map[string]any){
		"another issuer":            func(d map[string]any) { d["issuer"] = "https://other.example" },
		"the issuer with a slash":   func(d map[string]any) { d["issuer"] = d["issuer"].(string) + "/" },
		"no issuer":                 func(d map[string]any) { delete(d, "issuer") },
		"http sign-in page":         func(d map[string]any) { d["authorization_endpoint"] = "http://127.0.0.1/a" },
		"http token address":        func(d map[string]any) { d["token_endpoint"] = "http://127.0.0.1/t" },
		"http keys":                 func(d map[string]any) { d["jwks_uri"] = "http://127.0.0.1/k" },
		"http in one we don't use":  func(d map[string]any) { d["userinfo_endpoint"] = "http://127.0.0.1/u" },
		"a relative address":        func(d map[string]any) { d["token_endpoint"] = "/token" },
		"a user name":               func(d map[string]any) { d["token_endpoint"] = "https://u@127.0.0.1/t" },
		"no token address":          func(d map[string]any) { delete(d, "token_endpoint") },
		"an address that is a list": func(d map[string]any) { d["jwks_uri"] = []string{"https://127.0.0.1/k"} },
	} {
		r := newRig(t)
		r.company.Settings(change)
		_, err := r.SignInPage(t.Context(), r.c, portal.Attempt{})
		wantUnreachable(t, name, err, true)
	}
}

// E3-7: one fetch at a time, kept an hour, a failure 30 seconds.
func TestSettingsAreShared(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	release, arrived := make(chan struct{}), make(chan struct{}, 1)
	r.company.Answer(settingsPath, func(w http.ResponseWriter, _ *http.Request) {
		arrived <- struct{}{}
		<-release
		w.WriteHeader(http.StatusBadGateway)
	})
	// The first visitor leaves. The fetch goes on for the others.
	leaving, leave := context.WithCancel(t.Context())
	left := make(chan error, 1)
	go func() { _, err := r.SignInPage(leaving, r.c, portal.Attempt{}); left <- err }()
	<-arrived
	leave()
	wantUnreachable(t, "the visitor who left", <-left, true)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			_, err := r.SignInPage(t.Context(), r.c, portal.Attempt{})
			wantUnreachable(t, "a visitor who waited", err, true)
		})
	}
	close(release)
	wg.Wait()
	if n := r.company.Calls().Settings; n != 1 {
		t.Fatalf("%d calls for eleven visitors, want 1", n)
	}

	r.company.Answer(settingsPath, nil)
	r.clock.advance(29 * time.Second)
	_, err := r.SignInPage(t.Context(), r.c, portal.Attempt{})
	wantUnreachable(t, "29 seconds after a failure", err, true)
	if n := r.company.Calls().Settings; n != 1 {
		t.Errorf("%d calls within 30 seconds of a failure, want 1", n)
	}
	r.clock.advance(2 * time.Second)
	for _, step := range []struct {
		wait  time.Duration
		calls int
	}{{0, 2}, {59 * time.Minute, 2}, {2 * time.Minute, 3}} {
		r.clock.advance(step.wait)
		if _, err := r.SignInPage(t.Context(), r.c, portal.Attempt{}); err != nil {
			t.Fatal(err)
		}
		if n := r.company.Calls().Settings; n != step.calls {
			t.Errorf("after %s: %d calls, want %d", step.wait, n, step.calls)
		}
	}

	// Another connection to the same company, and the same id at another tenant,
	// have copies of their own.
	other, tenant := r.c, r.c
	other.ID, tenant.TenantID = uuid.New(), uuid.New()
	for _, c := range []portal.Company{other, tenant} {
		if _, err := r.SignInPage(t.Context(), c, portal.Attempt{}); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.company.Calls().Settings; n != 5 {
		t.Errorf("%d calls, want 5", n)
	}
}

func TestAStalledCompanyTimesOut(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	r.company.Answer(settingsPath, func(http.ResponseWriter, *http.Request) { <-done })
	start := time.Now()
	_, err := r.SignInPage(t.Context(), r.c, portal.Attempt{})
	wantUnreachable(t, "stalled", err, true)
	if d := time.Since(start); d < 4*time.Second || d > 9*time.Second {
		t.Errorf("gave up after %s, want about 5 seconds", d)
	}
}

func TestSigningKeys(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	calls := func(name string, want int) {
		t.Helper()
		if n := r.company.Calls().Keys; n != want {
			t.Errorf("%s: %d key fetches, want %d", name, n, want)
		}
	}
	works := func(name string) {
		t.Helper()
		if _, err := r.signIn(t, ana(nil)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	works("first")
	works("second")
	calls("two sign-ins", 1)

	r.clock.advance(time.Second)
	r.company.Rotate(t, "RS256")
	works("a key changed since our fetch")
	calls("after the change", 2)

	r.clock.advance(10 * time.Second)
	r.company.Rotate(t, "ES256")
	_, err := r.signIn(t, ana(nil))
	wantUnreachable(t, "a second change within 30 seconds", err, false)
	calls("no second refetch within 30 seconds", 2)

	r.clock.advance(21 * time.Second)
	works("30 seconds after the refetch")
	calls("after the second change", 3)

	// A key set that can't be read is remembered for 30 seconds too.
	r.clock.advance(61 * time.Minute)
	r.company.Answer("/keys", status(404))
	_, err = r.signIn(t, ana(nil))
	wantUnreachable(t, "keys answer 404", err, false)
	r.company.Answer("/keys", nil)
	_, err = r.signIn(t, ana(nil))
	wantUnreachable(t, "a remembered failure", err, true)
	calls("a remembered failure", 4)
	r.clock.advance(31 * time.Second)
	works("after 30 seconds")
}

// A key its company marks for something else signs nothing.
func TestKeyMarkedForAnotherUse(t *testing.T) {
	t.Parallel()
	for use, ok := range map[string]bool{"sig": true, "enc": false} {
		r := newRig(t)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.company.Issuer+"/keys", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := oidctest.Client(t, r.company).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var set struct {
			Keys []map[string]any `json:"keys"`
		}
		err = json.NewDecoder(resp.Body).Decode(&set)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range set.Keys {
			k["use"] = use
		}
		body, err := json.Marshal(set)
		if err != nil {
			t.Fatal(err)
		}
		r.company.Answer("/keys", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) })
		_, err = r.signIn(t, ana(nil))
		if ok && err != nil || !ok && (err == nil || !strings.Contains(err.Error(), "unknown key")) {
			t.Errorf("a key for %q: %v", use, err)
		}
	}
}

// How the client proves itself at the token address.
func TestClientSecret(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	secrets, err := oidc.OpenSecrets(dir)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "s3cret +/:"
	for _, tc := range []struct {
		name    string
		ref     string
		methods any
		basic   bool
		inForm  bool
	}{
		{"no secret", "", []string{"client_secret_basic"}, false, false},
		{"basic", "ref", []string{"client_secret_post", "client_secret_basic"}, true, false},
		{"methods not said", "ref", nil, true, false},
		{"post only", "ref", []string{"client_secret_post", "private_key_jwt"}, false, true},
	} {
		r := newRig(t, func(o *oidc.Options) { o.Secrets = secrets })
		r.c.SecretRef = tc.ref
		if err := os.MkdirAll(filepath.Join(dir, r.c.TenantID.String()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, r.c.TenantID.String(), "ref"), []byte(secret+"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.company.Settings(func(d map[string]any) {
			if d["token_endpoint_auth_methods_supported"] = tc.methods; tc.methods == nil {
				delete(d, "token_endpoint_auth_methods_supported")
			}
		})
		if _, err := r.signIn(t, ana(nil)); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		form, auth := r.company.LastToken()
		wantAuth := ""
		if tc.basic {
			wantAuth = "Basic " + base64.StdEncoding.EncodeToString([]byte(oidctest.ClientID+":s3cret+%2B%2F%3A"))
		}
		if auth != wantAuth {
			t.Errorf("%s: Authorization %q, want %q", tc.name, auth, wantAuth)
		}
		if got := form.Get("client_secret"); (got == secret) != tc.inForm || (got == "") == tc.inForm {
			t.Errorf("%s: client_secret %q in the form", tc.name, got)
		}
		if form.Has("client_id") == tc.basic {
			t.Errorf("%s: client_id in the form is %v", tc.name, form.Has("client_id"))
		}
		if form.Get("code_verifier") == "" {
			t.Errorf("%s: no PKCE verifier", tc.name)
		}
	}
}

// CI-X12: with the client production uses, no private address is connected to,
// named or resolved.
func TestPrivateAddresses(t *testing.T) {
	t.Parallel()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	guarded, err := telemetry.NewOutboundClient(tel, telemetry.OutboundOptions{Egress: telemetry.EgressPublicOnly})
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(o *oidc.Options) { o.Client = guarded })
	for _, issuer := range []string{"https://127.0.0.1", "https://localhost", "https://10.0.0.1", "https://[::1]", "https://169.254.169.254", r.company.Issuer} {
		c := r.c
		c.Issuer = issuer
		_, err := r.SignInPage(t.Context(), c, portal.Attempt{})
		wantUnreachable(t, issuer+", at start", err, true)
		if !errors.Is(err, telemetry.ErrEgressRefused) {
			t.Errorf("%s, at start: %v, want the guard's refusal", issuer, err)
		}
		r.clock.advance(31 * time.Second)
		_, err = r.Person(t.Context(), c, portal.Attempt{}, "c")
		wantUnreachable(t, issuer+", at callback", err, true)
		if !errors.Is(err, telemetry.ErrEgressRefused) {
			t.Errorf("%s, at callback: %v, want the guard's refusal", issuer, err)
		}
	}
	if n := r.company.Calls().Settings; n != 0 {
		t.Errorf("%d requests reached the private address", n)
	}
}

// The token and key addresses of a public company can be private too.
func TestPrivateTokenAddress(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(o *oidc.Options) {
		inner := o.Client
		o.Client = doer(func(q *http.Request) (*http.Response, error) {
			if strings.HasSuffix(q.URL.Path, "/token") {
				return nil, &url.Error{Op: "Post", URL: "https://x", Err: telemetry.ErrEgressRefused}
			}
			return inner.Do(q)
		})
	})
	_, err := r.signIn(t, ana(nil))
	wantUnreachable(t, "private token address", err, true)
}

type doer func(*http.Request) (*http.Response, error)

func (d doer) Do(r *http.Request) (*http.Response, error) { return d(r) }

// NAVA_PORTAL_DEV_IDP_HOSTS opens the stand-in company's realm at the listed
// host, and nothing else.
func TestDevHosts(t *testing.T) {
	t.Parallel()
	const issuer = "http://localhost:18081/realms/standin-company"
	var dialled []string
	dev := doer(func(q *http.Request) (*http.Response, error) {
		dialled = append(dialled, q.URL.Host+" as "+q.Host)
		w := httptest.NewRecorder()
		_, _ = w.WriteString(`{"issuer":"` + issuer + `","authorization_endpoint":"` + issuer + `/auth","token_endpoint":"` + issuer + `/token","jwks_uri":"` + issuer + `/certs"}`)
		return w.Result(), nil
	})
	guarded := 0
	r := newRig(t, func(o *oidc.Options) {
		o.Client = doer(func(*http.Request) (*http.Response, error) { guarded++; return nil, telemetry.ErrEgressRefused })
		o.DevHosts, o.DevClient = []oidc.DevHost{{Host: "localhost:18081", Dial: "keycloak:8080"}}, dev
	})
	r.c.Issuer = issuer
	page, err := r.SignInPage(t.Context(), r.c, portal.Attempt{})
	if err != nil || !strings.HasPrefix(page, issuer+"/auth?") {
		t.Errorf("stand-in: %q, %v", page, err)
	}
	if len(dialled) != 1 || dialled[0] != "keycloak:8080 as localhost:18081" {
		t.Errorf("dialled %q", dialled)
	}
	for _, other := range []string{"http://localhost:18081/realms/nava", "http://localhost:18082/realms/standin-company", "http://127.0.0.1/realms/standin-company"} {
		c := r.c
		c.Issuer = other
		_, err := r.SignInPage(t.Context(), c, portal.Attempt{})
		wantUnreachable(t, other, err, true)
	}
	c := r.c
	c.Issuer = "https://localhost:18081/realms/nava"
	_, err = r.SignInPage(t.Context(), c, portal.Attempt{})
	wantUnreachable(t, c.Issuer, err, true)
	if len(dialled) != 1 || guarded != 1 {
		t.Errorf("%d dev calls and %d guarded ones, want one of each", len(dialled), guarded)
	}
}
