// Package oidctest is a fake company sign-in system for tests: an OpenID
// Connect provider on a loopback https server that a test can make misbehave.
package oidctest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jws"
	"github.com/lestrrat-go/jwx/v3/jwt"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// ClientID is the client every fake company knows us by.
const ClientID = "nava-portal-client"

// Calls counts the requests a company got.
type Calls struct{ Settings, Token, Keys int }

// Company is one fake sign-in system. Set its hooks before the request they
// are for.
type Company struct {
	Issuer string

	server *httptest.Server
	mu     sync.Mutex
	calls  Calls
	codes  map[string]grant
	key    jwk.Key
	alg    jwa.SignatureAlgorithm
	keyNo  int
	now    func() time.Time

	settings func(doc map[string]any)
	hooks    map[string]http.HandlerFunc
	before   map[string]func()
	aliases  []string
	form     url.Values
	auth     string
}

type grant struct {
	query  url.Values
	claims map[string]any
}

// New starts a company that signs with RS256.
func New(t testing.TB) *Company {
	t.Helper()
	c := &Company{codes: map[string]grant{}, hooks: map[string]http.HandlerFunc{}, before: map[string]func(){}, now: time.Now}
	mux := http.NewServeMux()
	c.handle(mux, "/.well-known/openid-configuration", func() { c.calls.Settings++ }, c.serveSettings)
	c.handle(mux, "/token", func() { c.calls.Token++ }, c.serveToken)
	c.handle(mux, "/keys", func() { c.calls.Keys++ }, c.serveKeys)
	c.server = httptest.NewTLSServer(c.unalias(mux))
	t.Cleanup(c.server.Close)
	c.Issuer = c.server.URL
	c.Rotate(t, jwa.RS256().String())
	return c
}

func (c *Company) handle(mux *http.ServeMux, path string, count func(), serve http.HandlerFunc) {
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		c.mu.Lock()
		count()
		if path == "/token" {
			c.form, c.auth = r.PostForm, r.Header.Get("Authorization")
		}
		hook, before := c.hooks[path], c.before[path]
		c.mu.Unlock()
		if before != nil {
			before()
		}
		if hook != nil {
			hook(w, r)
			return
		}
		serve(w, r)
	})
}

// Client reaches the fake companies: loopback, trusting their certificates.
func Client(t testing.TB, companies ...*Company) *telemetry.OutboundClient {
	t.Helper()
	pool := x509.NewCertPool()
	for _, c := range companies {
		pool.AddCert(c.server.Certificate())
	}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	client, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{TLSConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// Rotate replaces the signing key with one for alg. The old one is gone.
func (c *Company) Rotate(t testing.TB, alg string) {
	t.Helper()
	var (
		raw any
		err error
	)
	if alg == jwa.ES256().String() {
		raw, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	} else {
		raw, err = rsa.GenerateKey(rand.Reader, 2048)
	}
	if err != nil {
		t.Fatal(err)
	}
	k, err := jwk.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	sig, ok := jwa.LookupSignatureAlgorithm(alg)
	if !ok {
		t.Fatalf("no algorithm %s", alg)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keyNo++
	if err := k.Set(jwk.KeyIDKey, "key-"+strconv.Itoa(c.keyNo)); err != nil {
		t.Fatal(err)
	}
	c.key, c.alg = k, sig
}

// Clock sets the time the company puts in its tokens.
func (c *Company) Clock(now func() time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// Settings changes the discovery document before it is sent.
func (c *Company) Settings(change func(doc map[string]any)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settings = change
}

// Answer replaces the answer of a path: /.well-known/openid-configuration,
// /token or /keys. nil restores it.
func (c *Company) Answer(path string, h http.HandlerFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hooks[path] = h
}

// Before runs f at every request to a path, which then gets its usual answer.
// nil stops it.
func (c *Company) Before(path string, f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.before[path] = f
}

const aliasHeader = "Test-Alias"

// Alias makes the company answer under prefix too, as the issuer Issuer+prefix
// unless Issuer already ends in it.
func (c *Company) Alias(prefix string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.aliases = append(c.aliases, prefix)
}

func (c *Company) unalias(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		for _, a := range c.aliases {
			if rest, ok := strings.CutPrefix(r.URL.Path, a+"/"); ok {
				r.URL.Path = "/" + rest
				r.Header.Set(aliasHeader, a)
				break
			}
		}
		c.mu.Unlock()
		next.ServeHTTP(w, r)
	})
}

// Calls returns the requests so far.
func (c *Company) Calls() Calls {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// LastToken is the form and the Authorization header of the last request to the
// token address.
func (c *Company) LastToken() (form url.Values, authorization string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.form, c.auth
}

// Approve signs someone in on the company's page, whose address location is,
// and returns the query the company sends them back with. claims go into the ID
// token over the usual ones; nil removes one.
func (c *Company) Approve(t testing.TB, location string, claims map[string]any) url.Values {
	t.Helper()
	u, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != c.Issuer+"/authorize" {
		t.Fatalf("sent to %s, want this company's page", got)
	}
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	code := "code-" + base64.RawURLEncoding.EncodeToString(raw[:])
	c.mu.Lock()
	defer c.mu.Unlock()
	c.codes[code] = grant{query: u.Query(), claims: claims}
	return url.Values{"code": {code}, "state": {u.Query().Get("state")}}
}

// Sign returns an ID token with exactly these claims.
func (c *Company) Sign(claims map[string]any) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sign(claims)
}

func (c *Company) sign(claims map[string]any) (string, error) {
	tok := jwt.New()
	for name, v := range claims {
		if err := tok.Set(name, v); err != nil {
			return "", err
		}
	}
	h := jws.NewHeaders()
	out, err := jwt.Sign(tok, jwt.WithKey(c.alg, c.key, jws.WithProtectedHeaders(h)))
	return string(out), err
}

func (c *Company) serveSettings(w http.ResponseWriter, r *http.Request) {
	issuer := c.Issuer
	if a := r.Header.Get(aliasHeader); !strings.HasSuffix(issuer, a) {
		issuer += a
	}
	doc := map[string]any{
		"issuer": issuer, "authorization_endpoint": c.Issuer + "/authorize",
		"token_endpoint": c.Issuer + "/token", "jwks_uri": c.Issuer + "/keys",
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
	}
	c.mu.Lock()
	if c.settings != nil {
		c.settings(doc)
	}
	c.mu.Unlock()
	send(w, http.StatusOK, doc)
}

func (c *Company) serveKeys(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pub, err := c.key.PublicKey()
	if err != nil {
		send(w, http.StatusInternalServerError, nil)
		return
	}
	send(w, http.StatusOK, map[string]any{"keys": []any{
		map[string]any{"kty": "future", "kid": "a-kind-we-do-not-know"}, pub,
	}})
}

// serveToken checks what a real company does: the code once, the address, the
// client and the PKCE verifier.
func (c *Company) serveToken(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	g, ok := c.codes[r.PostForm.Get("code")]
	delete(c.codes, r.PostForm.Get("code"))
	client := r.PostForm.Get("client_id")
	if id, _, basic := r.BasicAuth(); basic {
		client, _ = url.QueryUnescape(id)
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !ok || r.PostForm.Get("grant_type") != "authorization_code" || client != g.query.Get("client_id") ||
		r.PostForm.Get("redirect_uri") != g.query.Get("redirect_uri") || g.query.Get("code_challenge_method") != "S256" ||
		base64.RawURLEncoding.EncodeToString(sum[:]) != g.query.Get("code_challenge") {
		send(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "company-error-text"})
		return
	}
	claims := map[string]any{
		"iss": c.Issuer, "aud": client, "nonce": g.query.Get("nonce"),
		"iat": c.now().Unix(), "exp": c.now().Add(5 * time.Minute).Unix(),
	}
	for name, v := range g.claims {
		if v == nil {
			delete(claims, name)
			continue
		}
		claims[name] = v
	}
	raw, err := c.sign(claims)
	if err != nil {
		send(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	send(w, http.StatusOK, map[string]any{"token_type": "Bearer", "access_token": "unused", "id_token": raw})
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
