// Package oidc is the adapter to the sign-in systems of connected companies
// (ADR-017 D11, ADR-017-E3 E3-4, E3-7): OpenID Connect discovery, the code
// flow with PKCE, and the check of the ID token. It is the only package besides
// the Keycloak adapter that knows a token's format.
//
// A company controls every address and every answer here. Addresses must be
// https and are fetched without redirects, through a client the caller builds
// to refuse private networks. No error holds text a company sent.
package oidc

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portal"
)

const (
	callTimeout  = 5 * time.Second
	maxBodyBytes = 1 << 20

	settingsRoute = "/.well-known/openid-configuration"
	tokenRoute    = "/{token_endpoint}" //nolint:gosec // G101: a route template, not a credential
	keysRoute     = "/{jwks_uri}"
)

// Doer sends a request. *telemetry.OutboundClient is one.
type Doer interface {
	Do(r *http.Request) (*http.Response, error)
}

// DevHost lets the local stack's stand-in company be plain http on a private
// address: a request for Host goes to Dial.
type DevHost struct{ Host, Dial string }

// Options configures New.
type Options struct {
	// Client makes every call. It must refuse private addresses
	// (telemetry.EgressPublicOnly) outside tests.
	Client  Doer
	Secrets Secrets
	// DevHosts, reached through DevClient, is empty outside the local stack.
	DevHosts  []DevHost
	DevClient Doer
	Now       func() time.Time // nil is time.Now
}

// Adapter implements portal.Companies.
type Adapter struct {
	client   Doer
	secrets  Secrets
	dev      map[string]string // host to dial address
	devHosts []string
	devDo    Doer
	now      func() time.Time
	settings *shared[settings]
	keys     *shared[keySet]
}

var _ portal.Companies = (*Adapter)(nil)

// New returns the adapter. It calls nobody.
func New(o Options) (*Adapter, error) {
	if o.Client == nil || (len(o.DevHosts) > 0 && o.DevClient == nil) {
		return nil, errors.New("oidc: a client is required, and one more with dev hosts")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	a := &Adapter{
		client: o.Client, secrets: o.Secrets, dev: map[string]string{}, devDo: o.DevClient, now: o.Now,
		settings: newShared[settings](o.Now), keys: newShared[keySet](o.Now),
	}
	for _, h := range o.DevHosts {
		a.dev[h.Host] = h.Dial
		a.devHosts = append(a.devHosts, h.Host)
	}
	return a, nil
}

// callError is why a call to a company did not give what was asked for. Its
// text is fixed: err, which can quote the company, is only for errors.Is.
type callError struct {
	step, cause string
	unreachable bool
	err         error
}

func (e *callError) Error() string { return "oidc: " + e.step + ": " + e.cause }

func (e *callError) Unwrap() []error {
	var out []error
	if e.unreachable {
		out = append(out, portal.ErrCompanyUnreachable)
	}
	if e.err != nil {
		out = append(out, e.err)
	}
	return out
}

// settings is the part of a company's discovery document we use.
type settings struct {
	authorize *url.URL
	token     string
	keys      string
	postOnly  bool // the token address takes a client secret in the form only
}

func keyOf(c portal.Company) key { return key{c.TenantID, c.ID, c.Issuer} }

type key struct {
	tenant, connection uuid.UUID
	issuer             string
}

// settingsOf reads the company's settings. Every failure is unreachable.
func (a *Adapter) settingsOf(ctx context.Context, c portal.Company) (settings, error) {
	s, err := a.settings.get(ctx, keyOf(c), func(ctx context.Context) (settings, error) { return a.fetchSettings(ctx, c.Issuer) })
	if err != nil {
		return settings{}, &callError{step: "settings", cause: causeOf(err), unreachable: true, err: err}
	}
	return s, nil
}

func (a *Adapter) fetchSettings(ctx context.Context, issuer string) (settings, error) {
	const step = "settings"
	refuse := func(cause string) (settings, error) {
		return settings{}, &callError{step: step, cause: cause, unreachable: true}
	}
	body, err := a.call(ctx, step, settingsRoute, http.MethodGet, strings.TrimSuffix(issuer, "/")+settingsRoute, nil, nil)
	if err != nil {
		return settings{}, err
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(body, &doc) != nil {
		return refuse("not JSON")
	}
	text := func(name string) string {
		var v string
		_ = json.Unmarshal(doc[name], &v) // missing or no text is ""
		return v
	}
	if text("issuer") != issuer {
		return refuse("another issuer")
	}
	// Every address in it, not only the three we use (E3-1).
	for name := range doc {
		if (strings.HasSuffix(name, "_endpoint") || strings.HasSuffix(name, "_uri")) && !a.addressOK(text(name)) {
			return refuse("an address that is not https")
		}
	}
	s := settings{token: text("token_endpoint"), keys: text("jwks_uri")}
	authorize := text("authorization_endpoint")
	if authorize == "" || s.token == "" || s.keys == "" {
		return refuse("an address is missing")
	}
	if s.authorize, err = url.Parse(authorize); err != nil {
		return refuse("an address that is not https")
	}
	var methods []string
	_ = json.Unmarshal(doc["token_endpoint_auth_methods_supported"], &methods) // missing means client_secret_basic
	s.postOnly = slices.Contains(methods, "client_secret_post") && !slices.Contains(methods, "client_secret_basic")
	return s, nil
}

// addressOK reports whether raw is an absolute https address, or one of the
// local stack's stand-in company.
func (a *Adapter) addressOK(raw string) bool {
	if keycloak.DevIdPHostAllowed(raw, a.devHosts) {
		return true
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Opaque == "" && u.Fragment == ""
}

// SignInPage implements portal.Companies.
func (a *Adapter) SignInPage(ctx context.Context, c portal.Company, t portal.Attempt) (string, error) {
	s, err := a.settingsOf(ctx, c)
	if err != nil {
		return "", err
	}
	challenge := sha256.Sum256([]byte(t.Verifier))
	u := *s.authorize
	q := u.Query()
	for name, v := range map[string]string{
		"response_type": "code", "response_mode": "query", "scope": "openid email",
		"client_id": c.ClientID, "redirect_uri": t.RedirectURI, "state": t.State, "nonce": t.Nonce,
		"code_challenge": base64.RawURLEncoding.EncodeToString(challenge[:]), "code_challenge_method": "S256",
	} {
		q.Set(name, v)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Person implements portal.Companies.
func (a *Adapter) Person(ctx context.Context, c portal.Company, t portal.Attempt, code string) (portal.CompanyPerson, error) {
	s, err := a.settingsOf(ctx, c)
	if err != nil {
		return portal.CompanyPerson{}, err
	}
	raw, err := a.exchange(ctx, c, s, t, code)
	if err != nil {
		return portal.CompanyPerson{}, err
	}
	return a.checkToken(ctx, c, s, t.Nonce, raw)
}

// exchange trades the code for an ID token. The secret is read each time, so a
// new file needs no restart.
func (a *Adapter) exchange(ctx context.Context, c portal.Company, s settings, t portal.Attempt, code string) (string, error) {
	const step = "token"
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {t.RedirectURI}, "code_verifier": {t.Verifier}}
	header := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	switch {
	case c.SecretRef == "":
		form.Set("client_id", c.ClientID)
	default:
		secret, err := a.secrets.read(c.TenantID, c.SecretRef)
		if err != nil {
			return "", fmt.Errorf("oidc: %w: %w", portal.ErrCompanySecret, err)
		}
		if s.postOnly {
			form.Set("client_id", c.ClientID)
			form.Set("client_secret", secret)
			break
		}
		// RFC 6749 section 2.3.1: both are form-encoded first.
		pair := url.QueryEscape(c.ClientID) + ":" + url.QueryEscape(secret)
		header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(pair)))
	}
	body, err := a.call(ctx, step, tokenRoute, http.MethodPost, s.token, header, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	var out struct {
		IDToken string `json:"id_token"`
	}
	if json.Unmarshal(body, &out) != nil || out.IDToken == "" {
		return "", &callError{step: step, cause: "no ID token"}
	}
	return out.IDToken, nil
}

// call makes one request, for at most callTimeout, and returns the body of a
// 200.
func (a *Adapter) call(ctx context.Context, step, route, method, address string, header http.Header, body io.Reader) ([]byte, error) {
	ctx, cancel := context.WithTimeout(telemetry.WithoutRedirects(telemetry.WithRoute(ctx, route)), callTimeout)
	defer cancel()
	if !a.addressOK(address) {
		return nil, &callError{step: step, cause: "an address that is not https", unreachable: true}
	}
	r, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, &callError{step: step, cause: "bad address", unreachable: true}
	}
	for name, v := range header {
		r.Header[name] = v
	}
	r.Header.Set("Accept", "application/json")
	do := a.client
	if keycloak.DevIdPHostAllowed(address, a.devHosts) {
		do = a.devDo
		r.Host = r.URL.Host
		r.URL.Host = a.dev[strings.ToLower(r.URL.Host)]
	}
	resp, err := do.Do(r)
	if err != nil {
		// A redirect is an answer; every other error is no connection.
		return nil, &callError{step: step, cause: causeOf(err), unreachable: !errors.Is(err, telemetry.ErrRedirectRefused), err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, &callError{step: step, cause: fmt.Sprintf("status %d", resp.StatusCode), unreachable: resp.StatusCode >= http.StatusInternalServerError}
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, &callError{step: step, cause: causeOf(err), unreachable: true, err: err}
	}
	if len(out) > maxBodyBytes {
		return nil, &callError{step: step, cause: "answer too long"}
	}
	return out, nil
}

// causeOf names err in words of ours.
func causeOf(err error) string {
	var call *callError
	switch {
	case errors.As(err, &call):
		return call.cause
	case errors.Is(err, errRemembered):
		return "failed a moment ago"
	case errors.Is(err, telemetry.ErrRedirectRefused):
		return "redirect"
	case errors.Is(err, telemetry.ErrEgressRefused):
		return "address refused"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	}
	return "no connection"
}
