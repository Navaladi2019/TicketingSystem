package operatorcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

const (
	testPassword = "pw-S3cret-operator"
	testToken    = "tok-eyJ-operator-token"
	testTOTP     = "493817"
	testIdPSec   = "idp-Sup3r-client-secret"
)

type fakeTerm struct {
	interactive bool
	secrets     []string
	started     chan struct{} // closed when a blocked ReadSecret starts
	block       bool          // ReadSecret waits for ctx, like a terminal nobody types on
}

func (f *fakeTerm) Interactive() bool { return f.interactive }
func (f *fakeTerm) ReadSecret(ctx context.Context) (string, error) {
	if f.block {
		close(f.started)
		<-ctx.Done()
		return "", ctx.Err()
	}
	if len(f.secrets) == 0 {
		return "", errors.New("no more secrets")
	}
	s := f.secrets[0]
	f.secrets = f.secrets[1:]
	return s, nil
}

type fakeServer struct {
	*httptest.Server
	onboardCalls atomic.Int32
	tokenCalls   atomic.Int32
	onboard      func(w http.ResponseWriter, r *http.Request, body map[string]any)
	token        func(w http.ResponseWriter, r *http.Request)
	lastKey      atomic.Value
	lastAuth     atomic.Value
}

func newFake(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, r *http.Request) {
		f.tokenCalls.Add(1)
		if f.token != nil {
			f.token(w, r)
			return
		}
		_ = r.ParseForm()
		if r.Form.Get("client_id") != "nava-operator-cli" || r.Form.Get("grant_type") != "password" || r.Form.Get("password") != testPassword || r.Form.Get("totp") != testTOTP {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"Invalid user credentials echo `+testPassword+`"}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"`+testToken+`"}`)
	})
	mux.HandleFunc(tenantsPath, func(w http.ResponseWriter, r *http.Request) {
		f.onboardCalls.Add(1)
		f.lastKey.Store(r.Header.Get("Idempotency-Key"))
		f.lastAuth.Store(r.Header.Get("Authorization"))
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if f.onboard != nil {
			f.onboard(w, r, body)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func problemJSON(w http.ResponseWriter, status int, code, title string, pointers ...string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	type fe struct {
		Pointer string `json:"pointer"`
		Rule    string `json:"rule,omitempty"`
	}
	var errs []fe
	for _, p := range pointers {
		errs = append(errs, fe{Pointer: p, Rule: "format"})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "urn:nava:problem:" + code, "title": title, "status": status, "code": code, "detail": "d", "instance": "urn:nava:request:r", "errors": errs})
}

type result struct {
	code   int
	stdout string
	stderr string
}

func run(t *testing.T, env map[string]string, term *fakeTerm, stdin string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	if term == nil {
		term = &fakeTerm{}
	}
	e := Env{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string { return env[k] },
		Term:   term,
		HTTP:   testDoer(t),
	}
	code := Run(context.Background(), args, e)
	return result{code, out.String(), errb.String()}
}

func baseArgs(f *fakeServer) []string {
	return []string{"tenant", "create",
		"--api-url", f.URL, "--issuer-url", f.URL + "/realms/nava", "--username", "operator@nava.test",
		"--admin-email", "admin@acme.example", "--domain", "acme.example", "--provider", "oidc", "--display-name", "Acme",
		"--setting", "clientId=cid", "--setting", "authorizationUrl=https://sso.acme.example/auth",
		"--setting", "tokenUrl=https://sso.acme.example/token", "--setting", "jwksUrl=https://sso.acme.example/jwks",
	}
}

func baseEnv() map[string]string {
	return map[string]string{passwordEnv: testPassword, totpEnv: testTOTP, idpSecretEnv: testIdPSec}
}

func noSecrets(t *testing.T, r result) {
	t.Helper()
	for _, s := range []string{testPassword, testTOTP, testToken, testIdPSec} {
		if strings.Contains(r.stdout, s) || strings.Contains(r.stderr, s) {
			t.Errorf("secret %q leaked.\nstdout: %s\nstderr: %s", s, r.stdout, r.stderr)
		}
	}
}

func TestCreated(t *testing.T) {
	f := newFake(t)
	var got map[string]any
	f.onboard = func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		got = body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k-1")...)
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "created") || !strings.Contains(r.stdout, "11111111-2222-4333-8444-555555555555") || !strings.Contains(r.stdout, "active") {
		t.Errorf("stdout = %q", r.stdout)
	}
	if f.lastKey.Load() != "k-1" || f.lastAuth.Load() != "Bearer "+testToken {
		t.Errorf("key %v auth %v", f.lastKey.Load(), f.lastAuth.Load())
	}
	idp := got["identity_provider"].(map[string]any)["config"].(map[string]any)
	if idp["clientSecret"] != testIdPSec || got["display_name"] != "Acme" || got["admin_email"] != "admin@acme.example" {
		t.Errorf("body = %v", got)
	}
	noSecrets(t, r)
}

func TestReplayed(t *testing.T) {
	f := newFake(t)
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k-1")...)
	if r.code != ExitOK || !strings.Contains(r.stdout, "already done, nothing new created") || !strings.Contains(r.stdout, "11111111-2222-4333-8444-555555555555") {
		t.Errorf("exit %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestJSONOutput(t *testing.T) {
	f := newFake(t)
	r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--output", "json", "--idempotency-key", "k-j")...)
	var v map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &v); err != nil {
		t.Fatalf("stdout not one JSON object: %q", r.stdout)
	}
	if v["result"] != "created" || v["tenant_id"] != "11111111-2222-4333-8444-555555555555" || v["idempotency_key"] != "k-j" || v["exit_code"] != float64(0) {
		t.Errorf("v = %v", v)
	}
}

func TestKeyPrintedBeforeCall(t *testing.T) {
	f := newFake(t)
	var stderrAtCall string
	var errb bytes.Buffer
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		stderrAtCall = errb.String()
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	env := baseEnv()
	var out bytes.Buffer
	code := Run(context.Background(), baseArgs(f), Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return env[k] }, Term: &fakeTerm{}, HTTP: testDoer(t)})
	if code != 0 {
		t.Fatal(errb.String())
	}
	if !strings.Contains(stderrAtCall, "Idempotency key: nava-operator-") {
		t.Errorf("key not printed before the call: %q", stderrAtCall)
	}
}

func TestEnvToken_SkipsSignIn(t *testing.T) {
	f := newFake(t)
	env := map[string]string{tokenEnv: testToken, idpSecretEnv: testIdPSec}
	args := baseArgs(f)
	args = append(args[:4], args[6:]...) // no --issuer-url / --username
	r := run(t, env, nil, "", args...)
	if r.code != ExitOK || f.tokenCalls.Load() != 0 {
		t.Errorf("exit %d token calls %d: %s", r.code, f.tokenCalls.Load(), r.stderr)
	}
	noSecrets(t, r)
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		code      string
		title     string
		pointers  []string
		exit      int
		wantWords []string
	}{
		{"domain_claimed", 409, "domain_claimed", "Email domain already claimed", nil, ExitRefused, []string{"domain_claimed", "Email domain already claimed", "owns one of these email domains"}},
		{"onboarding_conflict", 409, "onboarding_conflict", "Onboarding conflict", nil, ExitRefused, []string{"onboarding_conflict", "already exists"}},
		{"idempotency_key_reuse", 409, "idempotency_key_reuse", "Idempotency key reuse", nil, ExitRefused, []string{"idempotency_key_reuse", "different request"}},
		{"invalid_idp_config", 422, "invalid_idp_config", "Invalid identity provider settings", []string{"/identity_provider/config/tokenUrl"}, ExitRefused, []string{"invalid_idp_config", "/identity_provider/config/tokenUrl", "field:"}},
		{"unauthorized", 401, "unauthorized", "Unauthorized", nil, ExitRefused, []string{"HTTP 401", "Sign in again"}},
		{"forbidden", 403, "forbidden", "Forbidden", nil, ExitRefused, []string{"HTTP 403", "nava-operator role"}},
		{"too_many", 429, "rate_limited", "Too many requests", nil, ExitRetry, []string{"HTTP 429", "Safe to retry"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
				problemJSON(w, c.status, c.code, c.title, c.pointers...)
			}
			r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k-e")...)
			if r.code != c.exit {
				t.Errorf("exit = %d, want %d", r.code, c.exit)
			}
			for _, w := range c.wantWords {
				if !strings.Contains(r.stderr, w) {
					t.Errorf("stderr lacks %q: %s", w, r.stderr)
				}
			}
			if r.stdout != "" {
				t.Errorf("stdout should be empty in text mode: %q", r.stdout)
			}
			noSecrets(t, r)
		})
	}
}

func TestErrorJSON(t *testing.T) {
	f := newFake(t)
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		problemJSON(w, 409, "domain_claimed", "Email domain already claimed")
	}
	r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--output", "json", "--idempotency-key", "k")...)
	var v map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &v); err != nil || r.code != 1 || v["code"] != "domain_claimed" || v["exit_code"] != float64(1) {
		t.Errorf("exit %d stdout %q", r.code, r.stdout)
	}
}

func TestServerErrorThenResumeWithSameKey(t *testing.T) {
	f := newFake(t)
	var keys []string
	var bodies []string
	n := 0
	f.onboard = func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		b, _ := json.Marshal(body)
		bodies = append(bodies, string(b))
		n++
		if n == 1 {
			problemJSON(w, 503, "unavailable", "Service unavailable")
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	args := baseArgs(f)
	r1 := run(t, baseEnv(), nil, "", args...)
	if r1.code != ExitRetry {
		t.Fatalf("first exit = %d: %s", r1.code, r1.stderr)
	}
	const prefix = "Idempotency key: "
	i := strings.Index(r1.stderr, prefix)
	if i < 0 {
		t.Fatalf("no key printed: %s", r1.stderr)
	}
	key := strings.Fields(r1.stderr[i+len(prefix):])[0]
	if !strings.Contains(r1.stderr, "--idempotency-key "+key) {
		t.Errorf("resume hint missing: %s", r1.stderr)
	}
	r2 := run(t, baseEnv(), nil, "", append(args, "--idempotency-key", key)...)
	if r2.code != ExitOK {
		t.Fatalf("resume exit = %d: %s", r2.code, r2.stderr)
	}
	if keys[0] != keys[1] || bodies[0] != bodies[1] {
		t.Errorf("resume differed: %v %v", keys, bodies)
	}
}

func TestNetworkErrorIsRetryable(t *testing.T) {
	f := newFake(t)
	args := baseArgs(f)
	f.Close()
	r := run(t, baseEnv(), nil, "", args...)
	if r.code != ExitRetry {
		t.Errorf("exit = %d: %s", r.code, r.stderr)
	}
	noSecrets(t, r)
}

func TestSignInRefused(t *testing.T) {
	f := newFake(t)
	env := baseEnv()
	env[passwordEnv] = "wrong-password-xyz"
	r := run(t, env, nil, "", baseArgs(f)...)
	if r.code != ExitRefused || !strings.Contains(r.stderr, "sign-in refused") || !strings.Contains(r.stderr, "invalid_grant") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
	if f.onboardCalls.Load() != 0 {
		t.Error("onboarding called after a refused sign-in")
	}
	// The server echoed the password in error_description; it must not be shown.
	if strings.Contains(r.stderr, "wrong-password-xyz") || strings.Contains(r.stderr, "Invalid user credentials") {
		t.Errorf("server text echoed: %s", r.stderr)
	}
}

func TestSignInNonOperator(t *testing.T) {
	f := newFake(t)
	f.token = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"access_denied"}`)
	}
	r := run(t, baseEnv(), nil, "", baseArgs(f)...)
	if r.code != ExitRefused || !strings.Contains(r.stderr, "nava-operator role") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestPlainHTTPRefusedUnlessLoopback(t *testing.T) {
	var calls atomic.Int32
	tr := (func(*http.Request) (*http.Response, error) { calls.Add(1); return nil, errors.New("dialed") })
	for _, u := range []string{"http://api.example.com", "http://10.0.0.5:8081", "http://localhost.evil.example"} {
		var out, errb bytes.Buffer
		args := []string{"tenant", "create", "--api-url", u, "--issuer-url", "https://kc.example.com/realms/nava"}
		code := Run(context.Background(), args, Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Getenv: func(string) string { return "" }, Term: &fakeTerm{}, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) { return tr(r) })})
		if code != ExitUsage || !strings.Contains(errb.String(), "plain http is refused") {
			t.Errorf("%s: exit %d: %s", u, code, errb.String())
		}
	}
	// The issuer too.
	var errb bytes.Buffer
	code := Run(context.Background(), []string{"tenant", "create", "--api-url", "https://a.example.com", "--issuer-url", "http://kc.example.com/realms/nava"},
		Env{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: &errb, Getenv: func(string) string { return "" }, Term: &fakeTerm{}, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) { return tr(r) })})
	if code != ExitUsage || !strings.Contains(errb.String(), "plain http is refused") || calls.Load() != 0 {
		t.Errorf("issuer: exit %d calls %d: %s", code, calls.Load(), errb.String())
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

// testDoer is the production client, so the tests see its redirect policy.
func testDoer(t *testing.T) Doer {
	t.Helper()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.WithoutCancel(t.Context())) })
	out, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestURLWithCredentialsRefused(t *testing.T) {
	r := run(t, nil, nil, "", "tenant", "create", "--api-url", "https://u:p@api.example.com", "--issuer-url", "https://kc.example.com/realms/nava")
	if r.code != ExitUsage || strings.Contains(r.stderr, "u:p") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusCreated)
	}))
	defer target.Close()
	f := newFake(t)
	f.onboard = func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		http.Redirect(w, r, target.URL+"/steal", http.StatusTemporaryRedirect)
	}
	r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k")...)
	if hits.Load() != 0 {
		t.Fatal("the redirect was followed with the token")
	}
	if r.code == ExitOK {
		t.Errorf("a redirect must not succeed: %s", r.stderr)
	}
	noSecrets(t, r)
}

func TestSignInRedirectNotFollowed(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer target.Close()
	f := newFake(t)
	f.token = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}
	r := run(t, baseEnv(), nil, "", baseArgs(f)...)
	if hits.Load() != 0 || r.code != ExitRefused {
		t.Errorf("hits %d exit %d: %s", hits.Load(), r.code, r.stderr)
	}
	noSecrets(t, r)
}

func TestMissingInputWithoutTerminalIsUsageError(t *testing.T) {
	f := newFake(t)
	r := run(t, baseEnv(), &fakeTerm{interactive: false}, "", "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--username", "o")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "--admin-email") || !strings.Contains(r.stderr, "no terminal") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
	if f.tokenCalls.Load() != 0 || f.onboardCalls.Load() != 0 {
		t.Error("the network was used before the input was complete")
	}
}

func TestMissingPasswordWithoutTerminal(t *testing.T) {
	f := newFake(t)
	env := baseEnv()
	delete(env, passwordEnv)
	r := run(t, env, nil, "", baseArgs(f)...)
	if r.code != ExitUsage || !strings.Contains(r.stderr, passwordEnv) {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestPromptsOnTerminal(t *testing.T) {
	f := newFake(t)
	var got map[string]any
	f.onboard = func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
		got = body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	term := &fakeTerm{interactive: true, secrets: []string{testIdPSec, testPassword, testTOTP}}
	stdin := "admin@acme.example\nacme.example, acme.test\noidc\ncid\nhttps://a/auth\nhttps://a/token\nhttps://a/jwks\noperator@nava.test\n"
	r := run(t, nil, term, stdin, "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	cfg := got["identity_provider"].(map[string]any)["config"].(map[string]any)
	if cfg["clientSecret"] != testIdPSec || cfg["clientId"] != "cid" || got["admin_email"] != "admin@acme.example" {
		t.Errorf("body = %v", got)
	}
	if d := got["email_domains"].([]any); len(d) != 2 || d[1] != "acme.test" {
		t.Errorf("domains = %v", d)
	}
	if !strings.Contains(r.stderr, "hidden") {
		t.Errorf("no hidden-input prompt: %s", r.stderr)
	}
	noSecrets(t, r)
}

func TestFileInput(t *testing.T) {
	f := newFake(t)
	var got map[string]any
	f.onboard = func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
		got = body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	body := `{"admin_email":"a@acme.example","email_domains":["acme.example"],"identity_provider":{"provider_id":"saml","config":{"entityId":"e","idpEntityId":"urn:acme:login","singleSignOnServiceUrl":"https://idp.acme.example/sso","signingCertificate":"MIIB"}}}`
	r := run(t, map[string]string{passwordEnv: testPassword, totpEnv: testTOTP}, nil, body, "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--username", "o", "--file", "-")
	if r.code != ExitOK || got["admin_email"] != "a@acme.example" {
		t.Errorf("exit %d: %s %v", r.code, r.stderr, got)
	}
}

func TestFileInvalidDoesNotEchoContent(t *testing.T) {
	f := newFake(t)
	r := run(t, baseEnv(), nil, `{"admin_email":"a","clientSecret":"`+testIdPSec+`"}`, "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--file", "-")
	if r.code != ExitUsage {
		t.Errorf("exit %d", r.code)
	}
	noSecrets(t, r)
}

func TestSecretAsFlagRefused(t *testing.T) {
	f := newFake(t)
	for _, s := range []string{"clientSecret=" + testIdPSec, "client_secret=" + testIdPSec, "password=x", "accessToken=x"} {
		r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--setting", s)...)
		if r.code != ExitUsage || strings.Contains(r.stderr, testIdPSec) {
			t.Errorf("%s: exit %d: %s", s, r.code, r.stderr)
		}
	}
	for _, flagName := range []string{"--password", "--token", "--client-secret"} {
		r := run(t, baseEnv(), nil, "", append(baseArgs(f), flagName, testPassword)...)
		if r.code != ExitUsage || strings.Contains(r.stderr, testPassword) {
			t.Errorf("%s: exit %d: %s", flagName, r.code, r.stderr)
		}
	}
}

func TestNoSecretInOutputOnAnyPath(t *testing.T) {
	// Every path with --verbose, with the server echoing secrets back.
	echo := func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		b, _ := json.Marshal(map[string]any{"title": "bad " + testPassword, "code": "invalid_idp_config", "detail": testIdPSec + testToken})
		_, _ = w.Write(b)
	}
	f := newFake(t)
	f.onboard = echo
	r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--verbose", "--output", "json")...)
	// Server-chosen text is the server's to echo; the CLI shows title and code
	// only. This asserts what the CLI itself adds: no request header, no body.
	for _, s := range []string{testIdPSec, testToken} {
		if strings.Contains(r.stdout, s) || strings.Contains(r.stderr, s) {
			t.Errorf("secret %q in output:\n%s\n%s", s, r.stdout, r.stderr)
		}
	}
	f2 := newFake(t)
	r2 := run(t, baseEnv(), nil, "", append(baseArgs(f2), "--verbose")...)
	noSecrets(t, r2)
	if !strings.Contains(r2.stderr, "> POST") || !strings.Contains(r2.stderr, "< HTTP 201") {
		t.Errorf("verbose lines missing: %s", r2.stderr)
	}
	f3 := newFake(t)
	f3.Close()
	noSecrets(t, run(t, baseEnv(), nil, "", append(baseArgs(f3), "--verbose")...))
	// Empty token answered by the sign-in.
	f4 := newFake(t)
	f4.token = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"access_token":""}`) }
	noSecrets(t, run(t, baseEnv(), nil, "", baseArgs(f4)...))
}

func TestFileCannotCombineWithDetailFlags(t *testing.T) {
	f := newFake(t)
	body := `{"admin_email":"a@acme.example","email_domains":["acme.example"],"identity_provider":{"provider_id":"oidc","config":{}}}`
	r := run(t, baseEnv(), nil, body, "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--file", "-", "--admin-email", "x@acme.example")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "cannot be combined") || f.tokenCalls.Load() != 0 {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestFileStdinNeverPrompts(t *testing.T) {
	f := newFake(t)
	// An incomplete body on a terminal: nothing is asked, it is a usage error.
	body := `{"admin_email":"a@acme.example","email_domains":["acme.example"],"identity_provider":{"provider_id":"oidc","config":{}}}`
	term := &fakeTerm{interactive: true, secrets: []string{testIdPSec}}
	r := run(t, baseEnv(), term, body, "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--username", "o", "--file", "-")
	if r.code != ExitUsage || strings.Contains(r.stderr, "(hidden)") || strings.Contains(r.stderr, "Provider setting") || strings.Contains(r.stderr, "Operator password") || strings.Contains(r.stderr, "Admin email") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestRetryAfterShownOn429(t *testing.T) {
	f := newFake(t)
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		w.Header().Set("Retry-After", "17")
		problemJSON(w, 429, "rate_limited", "Too many requests")
	}
	r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k")...)
	if r.code != ExitRetry || !strings.Contains(r.stderr, "Retry-After: 17") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestNonJSONErrorBodyShowsStatusOnly(t *testing.T) {
	f := newFake(t)
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "<html>upstream said "+testToken+"</html>")
	}
	r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k")...)
	if r.code != ExitRetry || !strings.Contains(r.stderr, "HTTP 502") || strings.Contains(r.stderr, "upstream") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
	noSecrets(t, r)
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "nope")
	}
	r = run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k")...)
	if r.code != ExitRefused || !strings.Contains(r.stderr, "HTTP 403") || strings.Contains(r.stderr, "nope") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestServerEchoedSecretsAreRedacted(t *testing.T) {
	f := newFake(t)
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		problemJSON(w, 422, "invalid_idp_config", "bad "+testIdPSec+" "+testToken+" "+testPassword, "/identity_provider/config/"+testIdPSec)
	}
	for _, out := range []string{"text", "json"} {
		r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k", "--output", out, "--verbose")...)
		noSecrets(t, r)
		if r.code != ExitRefused || !strings.Contains(r.stderr+r.stdout, "[redacted]") {
			t.Errorf("%s: exit %d: %s %s", out, r.code, r.stdout, r.stderr)
		}
	}
}

func TestKeycloakServerErrorIsRetryable(t *testing.T) {
	f := newFake(t)
	f.token = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }
	r := run(t, baseEnv(), nil, "", baseArgs(f)...)
	if r.code != ExitRetry || f.onboardCalls.Load() != 0 {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestSAMLFromFlags(t *testing.T) {
	f := newFake(t)
	var got map[string]any
	f.onboard = func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
		got = body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	r := run(t, map[string]string{passwordEnv: testPassword, totpEnv: testTOTP}, nil, "", "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--username", "o",
		"--admin-email", "a@acme.example", "--domain", "acme.example", "--provider", "saml", "--setting", "entityId=e", "--setting", "idpEntityId=urn:acme:login", "--setting", "singleSignOnServiceUrl=https://idp.acme.example/sso", "--setting", "signingCertificate=MIIB")
	idp, _ := got["identity_provider"].(map[string]any)
	if r.code != ExitOK || idp["provider_id"] != "saml" {
		t.Errorf("exit %d: %s %v", r.code, r.stderr, got)
	}
}

func TestHelpAndUnknown(t *testing.T) {
	if r := run(t, nil, nil, "", "--help"); r.code != 0 || !strings.Contains(r.stderr, "Exit codes:") {
		t.Errorf("help: %d %s", r.code, r.stderr)
	}
	if r := run(t, nil, nil, "", "tenant", "delete"); r.code != ExitUsage {
		t.Errorf("unknown: %d", r.code)
	}
	if r := run(t, nil, nil, ""); r.code != ExitUsage {
		t.Errorf("none: %d", r.code)
	}
}

func TestIsLoopback(t *testing.T) {
	for h, want := range map[string]bool{"localhost": true, "127.0.0.1": true, "127.5.5.5": true, "::1": true, "example.com": false, "10.0.0.1": false, "0.0.0.0": false} {
		if isLoopback(h) != want {
			t.Errorf("isLoopback(%q) != %v", h, want)
		}
	}
}

func TestInterruptAtPromptExitsAtOnce(t *testing.T) {
	f := newFake(t)
	ctx, cancel := context.WithCancel(context.Background())
	term := &fakeTerm{interactive: true, block: true, started: make(chan struct{})}
	var out, errb bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- Run(ctx, baseArgs(f), Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb,
			Getenv: func(k string) string { return map[string]string{idpSecretEnv: testIdPSec}[k] }, Term: term, HTTP: testDoer(t)})
	}()
	// The run is waiting for the operator's password: Ctrl-C ends it without Enter.
	select {
	case <-term.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the command never asked for the password")
	}
	cancel()
	select {
	case code := <-done:
		if code != ExitInterrupted {
			t.Errorf("exit %d: %s", code, errb.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting at the prompt after Ctrl-C")
	}
	if f.onboardCalls.Load() != 0 {
		t.Error("onboarding was called")
	}
}

func TestOIDCFromFlagsAndPromptsSendsUseJwksUrl(t *testing.T) {
	f := newFake(t)
	var got map[string]any
	f.onboard = func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
		got = body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	cfg := func() map[string]any { return got["identity_provider"].(map[string]any)["config"].(map[string]any) }
	if r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k1")...); r.code != ExitOK || cfg()["useJwksUrl"] != "true" {
		t.Errorf("flags: exit %d cfg %v", r.code, got)
	}
	// An operator's own value is kept.
	if r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k2", "--setting", "useJwksUrl=false")...); r.code != ExitOK || cfg()["useJwksUrl"] != "false" {
		t.Errorf("explicit: exit %d cfg %v", r.code, got)
	}
	// A --file body is sent as written.
	body := `{"admin_email":"a@acme.example","email_domains":["acme.example"],"identity_provider":{"provider_id":"oidc","config":{"clientId":"c","clientSecret":"s3cr3t-x","authorizationUrl":"https://a/auth","tokenUrl":"https://a/t","jwksUrl":"https://a/j"}}}`
	if r := run(t, baseEnv(), nil, body, "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--username", "o", "--file", "-"); r.code != ExitOK {
		t.Fatalf("file: exit %d: %s", r.code, r.stderr)
	}
	if _, ok := cfg()["useJwksUrl"]; ok {
		t.Errorf("file body was changed: %v", got)
	}
}

func TestSAMLNeedsItsSettings(t *testing.T) {
	f := newFake(t)
	r := run(t, map[string]string{passwordEnv: testPassword, totpEnv: testTOTP}, nil, "", "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--username", "o",
		"--admin-email", "a@acme.example", "--domain", "acme.example", "--provider", "saml", "--setting", "entityId=e")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "idpEntityId") || !strings.Contains(r.stderr, "singleSignOnServiceUrl") || !strings.Contains(r.stderr, "signingCertificate") || f.onboardCalls.Load() != 0 {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestMistypedCommandNeverEchoesArguments(t *testing.T) {
	r := run(t, baseEnv(), nil, "", "create", "--setting", "clientSecret="+testIdPSec)
	if r.code != ExitUsage {
		t.Errorf("exit %d", r.code)
	}
	noSecrets(t, r)
	f := newFake(t)
	r = run(t, baseEnv(), nil, "", "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", testIdPSec)
	if r.code != ExitUsage {
		t.Errorf("exit %d", r.code)
	}
	noSecrets(t, r)
}

func TestRedactionHappensBeforeTheCut(t *testing.T) {
	f := newFake(t)
	// The secret starts before byte 200 and ends after it.
	title := strings.Repeat("x", 190) + testIdPSec + " tail"
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		problemJSON(w, 422, "invalid_idp_config", title)
	}
	for _, out := range []string{"text", "json"} {
		r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k", "--output", out)...)
		noSecrets(t, r)
		if strings.Contains(r.stderr+r.stdout, testIdPSec[:8]) {
			t.Errorf("%s: part of the secret shown: %s %s", out, r.stdout, r.stderr)
		}
	}
}

func TestSAMLIgnoresIdPSecretEnv(t *testing.T) {
	f := newFake(t)
	var got map[string]any
	f.onboard = func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
		got = body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	r := run(t, baseEnv(), nil, "", "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--username", "o",
		"--admin-email", "a@acme.example", "--domain", "acme.example", "--provider", "saml", "--setting", "entityId=e", "--setting", "idpEntityId=urn:acme:login",
		"--setting", "singleSignOnServiceUrl=https://idp.acme.example/sso", "--setting", "signingCertificate=MIIB")
	cfg := got["identity_provider"].(map[string]any)["config"].(map[string]any)
	if _, ok := cfg["clientSecret"]; r.code != ExitOK || ok {
		t.Errorf("exit %d cfg %v", r.code, cfg)
	}
	// With a provider chosen at a prompt, OIDC still gets the secret.
	term := &fakeTerm{interactive: true}
	stdin := "a@acme.example\nacme.example\noidc\ncid\nhttps://a/auth\nhttps://a/token\nhttps://a/jwks\n"
	r = run(t, baseEnv(), term, stdin, "tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL+"/realms/nava", "--username", "o")
	cfg = got["identity_provider"].(map[string]any)["config"].(map[string]any)
	if r.code != ExitOK || cfg["clientSecret"] != testIdPSec {
		t.Errorf("oidc via prompt: exit %d cfg %v: %s", r.code, cfg, r.stderr)
	}
}

// ADR-016 D12: the one-time code is a second secret, never a flag.
func TestOneTimeCode(t *testing.T) {
	t.Run("missing, no terminal: usage error naming the variable", func(t *testing.T) {
		f := newFake(t)
		env := baseEnv()
		delete(env, totpEnv)
		r := run(t, env, nil, "", baseArgs(f)...)
		if r.code != ExitUsage || !strings.Contains(r.stderr, totpEnv) || f.tokenCalls.Load() != 0 {
			t.Errorf("exit %d, sign-ins %d: %s", r.code, f.tokenCalls.Load(), r.stderr)
		}
	})
	t.Run("wrong code: sign-in refused, exit 1, the code is not shown", func(t *testing.T) {
		f := newFake(t)
		env := baseEnv()
		env[totpEnv] = "000000"
		r := run(t, env, nil, "", baseArgs(f)...)
		if r.code != ExitRefused || !strings.Contains(r.stderr, "sign-in refused") || f.onboardCalls.Load() != 0 {
			t.Errorf("exit %d: %s", r.code, r.stderr)
		}
		if strings.Contains(r.stderr, "000000") {
			t.Errorf("the code is printed: %s", r.stderr)
		}
		noSecrets(t, r)
	})
	t.Run("no code in the form: refused", func(t *testing.T) {
		f := newFake(t)
		env := baseEnv()
		env[totpEnv] = "  "
		if r := run(t, env, nil, "", baseArgs(f)...); r.code != ExitUsage {
			t.Errorf("exit %d: %s", r.code, r.stderr)
		}
	})
	t.Run("a flag is not accepted", func(t *testing.T) {
		f := newFake(t)
		args := append(baseArgs(f), "--totp", testTOTP)
		if r := run(t, baseEnv(), nil, "", args...); r.code != ExitUsage || strings.Contains(r.stderr, testTOTP) {
			t.Errorf("exit %d: %s", r.code, r.stderr)
		}
	})
}
