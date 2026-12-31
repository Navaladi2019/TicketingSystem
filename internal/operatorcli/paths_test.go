package operatorcli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// createArgs is tenant create with only the addresses, so a test adds the rest.
func createArgs(f *fakeServer, extra ...string) []string {
	return append([]string{"tenant", "create", "--api-url", f.URL, "--issuer-url", f.URL + "/realms/nava"}, extra...)
}

// assertNoCall fails when the run reached the sign-in service or the API.
func assertNoCall(t *testing.T, f *fakeServer) {
	t.Helper()
	if f.tokenCalls.Load() != 0 || f.onboardCalls.Load() != 0 {
		t.Errorf("a usage error reached the network: %d sign-ins, %d API calls", f.tokenCalls.Load(), f.onboardCalls.Load())
	}
}

func TestUsageErrorsReachNoServer(t *testing.T) {
	const auth = "https://kc.example.com/realms/nava"
	cases := []struct {
		name string
		args []string // nil: baseArgs plus extra
		add  []string
		want string
	}{
		{"no API address", []string{"tenant", "create"}, nil, "--api-url is required"},
		{"no issuer address", []string{"tenant", "create", "--api-url", "https://api.example.com"}, nil, "--issuer-url is required"},
		{"not a URL", []string{"tenant", "create", "--api-url", "api.example.com", "--issuer-url", auth}, nil, "must be an http(s) URL"},
		{"query in URL", []string{"tenant", "create", "--api-url", "https://api.example.com/?a=b", "--issuer-url", auth}, nil, "must not have a query or fragment"},
		{"stray argument", nil, []string{"stray"}, "unexpected argument"},
		{"bad output", nil, []string{"--output", "yaml"}, "--output must be text or json"},
		{"key too long", nil, []string{"--idempotency-key", strings.Repeat("k", 256)}, "at most 255"},
		{"setting without a value", nil, []string{"--setting", "clientId"}, "--setting wants KEY=VALUE"},
		{"unknown provider", nil, []string{"--provider", "ldap"}, "--provider must be oidc or saml"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			args := c.args
			if args == nil {
				args = append(baseArgs(f), c.add...)
			}
			env := baseEnv()
			if c.name == "key too long" { // checked after sign-in; a token skips it
				env[tokenEnv] = testToken
			}
			r := run(t, env, nil, "", args...)
			if r.code != ExitUsage || !strings.Contains(r.stderr, c.want) {
				t.Errorf("exit %d, want 2 and %q: %s", r.code, c.want, r.stderr)
			}
			assertNoCall(t, f)
			noSecrets(t, r)
		})
	}
}

func TestCreateHelp(t *testing.T) {
	r := run(t, nil, nil, "", "tenant", "create", "--help")
	if r.code != ExitOK || !strings.Contains(r.stderr, "Exit codes:") {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestFileFromDisk(t *testing.T) {
	f := newFake(t)
	var got map[string]any
	f.onboard = func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
		got = body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	path := filepath.Join(t.TempDir(), "request.json")
	body := `{"admin_email":"a@acme.example","email_domains":["acme.example"],"identity_provider":{"provider_id":"oidc","config":{"clientId":"c","clientSecret":"` + testIdPSec + `","authorizationUrl":"https://a/auth","tokenUrl":"https://a/t","jwksUrl":"https://a/j","useJwksUrl":"true"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	r := run(t, map[string]string{passwordEnv: testPassword, totpEnv: testTOTP}, nil, "", createArgs(f, "--username", "o", "--file", path)...)
	if r.code != ExitOK || got["admin_email"] != "a@acme.example" {
		t.Errorf("exit %d: %s %v", r.code, r.stderr, got)
	}
	noSecrets(t, r)
}

// A request file that cannot be read says why, and never repeats its content:
// it may hold the client secret.
func TestBadFile(t *testing.T) {
	cases := map[string]struct{ body, want string }{
		"syntax":     {`{"admin_email": ` + testIdPSec + `}`, "JSON syntax error at byte"},
		"wrong type": {`{"admin_email":["` + testIdPSec + `"]}`, "wrong type"},
		"empty":      {"", "empty input"},
		"cut short":  {`{"admin_email":"` + testIdPSec, "invalid JSON"},
		"no config":  {`{"admin_email":"a@acme.example","email_domains":["acme.example"],"identity_provider":{"provider_id":"saml","config":null}}`, "idpEntityId"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			r := run(t, map[string]string{passwordEnv: testPassword, totpEnv: testTOTP}, nil, c.body, createArgs(f, "--username", "o", "--file", "-")...)
			if r.code != ExitUsage || !strings.Contains(r.stderr, c.want) {
				t.Errorf("exit %d, want 2 and %q: %s", r.code, c.want, r.stderr)
			}
			assertNoCall(t, f)
			noSecrets(t, r)
		})
	}
	f := newFake(t)
	r := run(t, baseEnv(), nil, "", createArgs(f, "--file", filepath.Join(t.TempDir(), "absent.json"))...)
	if r.code != ExitUsage || !strings.Contains(r.stderr, "cannot open --file") {
		t.Errorf("absent file: exit %d: %s", r.code, r.stderr)
	}
	assertNoCall(t, f)
}

func TestSAMLPromptsForItsSettings(t *testing.T) {
	f := newFake(t)
	var got map[string]any
	f.onboard = func(w http.ResponseWriter, _ *http.Request, body map[string]any) {
		got = body
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"tenant_id":"11111111-2222-4333-8444-555555555555","state":"active"}`)
	}
	term := &fakeTerm{interactive: true, secrets: []string{testPassword, testTOTP}}
	stdin := "a@acme.example\nacme.example\nsaml\nurn:acme\nurn:acme:login\nhttps://idp.acme.example/sso\nMIIB\noperator@nava.test\n"
	r := run(t, nil, term, stdin, createArgs(f, "--idp-name", "Acme SSO")...)
	idp, _ := got["identity_provider"].(map[string]any)
	cfg, _ := idp["config"].(map[string]any)
	if r.code != ExitOK || idp["display_name"] != "Acme SSO" || cfg["entityId"] != "urn:acme" || cfg["idpEntityId"] != "urn:acme:login" ||
		cfg["singleSignOnServiceUrl"] != "https://idp.acme.example/sso" || cfg["signingCertificate"] != "MIIB" {
		t.Errorf("exit %d: %s body %v", r.code, r.stderr, got)
	}
	noSecrets(t, r)
}

// Standard input that ends at a prompt is a usage error at every prompt, and
// nothing is sent.
func TestInputEndsAtAPrompt(t *testing.T) {
	answers := []string{"a@acme.example", "acme.example", "oidc", "cid", "https://a/auth", "https://a/token", "https://a/jwks"}
	for n := 0; n <= len(answers); n++ {
		f := newFake(t)
		stdin := ""
		if n > 0 {
			stdin = strings.Join(answers[:n], "\n") + "\n"
		}
		term := &fakeTerm{interactive: true, secrets: []string{testIdPSec}}
		r := run(t, nil, term, stdin, createArgs(f)...)
		if r.code != ExitUsage {
			t.Errorf("after %d answers: exit %d: %s", n, r.code, r.stderr)
		}
		assertNoCall(t, f)
		noSecrets(t, r)
	}
}

// A hidden prompt that cannot be read ends the run before any call.
func TestHiddenPromptFails(t *testing.T) {
	f := newFake(t)
	env := map[string]string{passwordEnv: testPassword, totpEnv: testTOTP}
	if r := run(t, env, &fakeTerm{interactive: true}, "", baseArgs(f)...); r.code != ExitUsage || !strings.Contains(r.stderr, "cannot read the client secret") {
		t.Errorf("client secret: exit %d: %s", r.code, r.stderr)
	}
	env = map[string]string{idpSecretEnv: testIdPSec}
	if r := run(t, env, &fakeTerm{interactive: true}, "", baseArgs(f)...); r.code != ExitUsage || !strings.Contains(r.stderr, "no operator password") {
		t.Errorf("password: exit %d: %s", r.code, r.stderr)
	}
	assertNoCall(t, f)
}

func TestMissingUserNameWithoutTerminal(t *testing.T) {
	f := newFake(t)
	args := baseArgs(f)
	args = append(args[:6:6], args[8:]...) // no --username
	r := run(t, baseEnv(), nil, "", args...)
	if r.code != ExitUsage || !strings.Contains(r.stderr, userEnv) {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
	assertNoCall(t, f)
}

// The tenant may exist although its answer is unusable: the run is retryable
// (exit 3) and names the key to resume with, in text and in JSON.
func TestUnusableSuccessAnswerIsRetryable(t *testing.T) {
	answers := map[string]func(http.ResponseWriter){
		"not JSON":     func(w http.ResponseWriter) { _, _ = io.WriteString(w, "<html>") },
		"no tenant id": func(w http.ResponseWriter) { _, _ = io.WriteString(w, `{"state":"active"}`) },
		"cut short": func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "500")
			_, _ = io.WriteString(w, `{"tenant_id":"t`)
		},
	}
	for name, answer := range answers {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { answer(w) }
			r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--idempotency-key", "k-resume", "--output", "json")...)
			if r.code != ExitRetry || !strings.Contains(r.stderr, "--idempotency-key k-resume") || !strings.Contains(r.stdout, `"exit_code":3`) {
				t.Errorf("exit %d: %s %s", r.code, r.stdout, r.stderr)
			}
			noSecrets(t, r)
		})
	}
}

// The tenant ingress answers the operator route 501: the hint names the fix.
// A long title is cut.
func TestWrongAddressHint(t *testing.T) {
	f := newFake(t)
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		problemJSON(w, http.StatusNotImplemented, "not_implemented", strings.Repeat("x", 300))
	}
	r := run(t, baseEnv(), nil, "", baseArgs(f)...)
	if r.code != ExitRetry || !strings.Contains(r.stderr, "use the nava-onboard address") || strings.Contains(r.stderr, strings.Repeat("x", 201)) {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

// Only a short OAuth error token from the sign-in service is shown.
func TestSignInErrorTextIsNotShown(t *testing.T) {
	for _, code := range []string{"Bad " + testPassword, strings.Repeat("a", 41)} {
		f := newFake(t)
		f.token = func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"`+code+`"}`)
		}
		r := run(t, baseEnv(), nil, "", baseArgs(f)...)
		if r.code != ExitRefused || strings.Contains(r.stderr, code) {
			t.Errorf("exit %d: %s", r.code, r.stderr)
		}
	}
}

type noRand struct{}

func (noRand) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

// Without a random key nothing is sent: a fixed key could replay another run.
func TestNoRandomKeyNoCall(t *testing.T) {
	f := newFake(t)
	env := baseEnv()
	var out, errb bytes.Buffer
	code := Run(t.Context(), baseArgs(f), Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string { return env[k] }, Term: &fakeTerm{}, HTTP: testDoer(t), Rand: noRand{},
	})
	if code == ExitOK || f.onboardCalls.Load() != 0 || !strings.Contains(errb.String(), "cannot generate an idempotency key") {
		t.Errorf("exit %d, %d API calls: %s", code, f.onboardCalls.Load(), errb.String())
	}
}

// OSEnv wires the process's own streams and an HTTP client.
func TestOSEnv(t *testing.T) {
	e, done, err := OSEnv(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if e.Stdin != os.Stdin || e.Stdout != os.Stdout || e.Stderr != os.Stderr || e.Getenv == nil || e.HTTP == nil || e.Term == nil {
		t.Errorf("env = %+v", e)
	}
}

// Standard input that is not a terminal: no prompt, and hidden input refuses
// to read rather than echo a secret.
func TestOSTerminalNeedsATerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; _ = r.Close(); _ = w.Close() })
	if (osTerminal{}).Interactive() {
		t.Error("a pipe is reported as a terminal")
	}
	if s, err := (osTerminal{}).ReadSecret(t.Context()); err == nil || s != "" {
		t.Errorf("ReadSecret on a pipe = %q, %v", s, err)
	}
}
