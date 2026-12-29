// Package operatorcli is the nava-operator command (S62, TICK-1476): it signs
// an operator in through the Keycloak client nava-operator-cli and calls the
// one existing onboarding route, POST /api/v1/operator/tenants. It never opens
// the database or the Keycloak admin API.
//
// Secrets (the operator's password, the access token and the identity
// provider's clientSecret) are never read from a flag, never written to disk
// and never printed: not in output, not in errors, not with --verbose.
package operatorcli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// Exit codes, documented in --help.
const (
	ExitOK          = 0
	ExitRefused     = 1 // the server or the identity provider refused the request
	ExitUsage       = 2
	ExitRetry       = 3   // network, 5xx or 429: safe to retry with the same key and body
	ExitInterrupted = 130 // Ctrl-C at a prompt (during a call it is 3: a retry is safe)
)

const (
	operatorClientID = "nava-operator-cli"
	tenantsPath      = "/api/v1/operator/tenants"
	maxResponseBytes = 1 << 20
	tokenEnv         = "NAVA_OPERATOR_TOKEN"
	passwordEnv      = "NAVA_OPERATOR_PASSWORD"
	totpEnv          = "NAVA_OPERATOR_TOTP"
	userEnv          = "NAVA_OPERATOR_USERNAME"
	apiURLEnv        = "NAVA_OPERATOR_API_URL"
	issuerURLEnv     = "NAVA_OPERATOR_ISSUER_URL"
	idpSecretEnv     = "NAVA_IDP_CLIENT_SECRET" //nolint:gosec // G101: the name of a variable, not a credential
)

// Terminal is the interactive side: whether there is one, and hidden input.
type Terminal interface {
	Interactive() bool
	ReadSecret(ctx context.Context) (string, error)
}

// Env is everything Run needs from the outside, so tests can fake it.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	Term   Terminal
	HTTP   Doer             // the outbound client; it follows no redirect
	Rand   io.Reader        // nil: crypto/rand
	Now    func() time.Time // nil: time.Now; the age of a provisioning tenant
}

// Doer sends one HTTP request. telemetry.OutboundClient is the production one.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// OSEnv is the real process environment. The returned function releases the
// telemetry providers behind the HTTP client.
func OSEnv(ctx context.Context) (Env, func(), error) {
	tel, err := telemetry.New(ctx, config.Telemetry{})
	if err != nil {
		return Env{}, nil, errors.New("cannot start the HTTP client")
	}
	out, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{Timeout: 60 * time.Second})
	if err != nil {
		_ = tel.Shutdown(ctx)
		return Env{}, nil, errors.New("cannot start the HTTP client")
	}
	done := func() { _ = tel.Shutdown(context.WithoutCancel(ctx)) }
	return Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv, Term: osTerminal{}, HTTP: out}, done, nil
}

const usageText = `nava-operator: operator tools for the Nava platform.

Usage:
  nava-operator tenant create [flags]
  nava-operator tenant list [--state S] [--domain D] [--limit N] [--all] [flags]
  nava-operator tenant show <tenant-id> [flags]
  nava-operator tenant suspend <tenant-id> --reason CODE [--reference REF] [--confirm-domain D] [flags]
  nava-operator tenant reactivate <tenant-id> --reason CODE [--reference REF] [--yes] [flags]
  nava-operator tenant abandon <tenant-id> --reason CODE [--reference REF] [--confirm-domain D] [flags]
  nava-operator tenant history <tenant-id> [--limit N] [--all] [flags]

Flags:
  --api-url URL          onboarding API base URL (env NAVA_OPERATOR_API_URL)
  --issuer-url URL       Keycloak realm URL, e.g. https://keycloak.example/realms/nava
                         (env NAVA_OPERATOR_ISSUER_URL); not needed with NAVA_OPERATOR_TOKEN
  --username NAME        operator user name (env NAVA_OPERATOR_USERNAME; asked for on a terminal)
  --admin-email ADDR     the tenant's first admin
  --domain D             an email domain the tenant owns (repeat, or comma-separated)
  --display-name NAME    optional tenant display name
  --provider oidc|saml   identity provider type
  --idp-name NAME        optional identity provider display name
  --setting KEY=VALUE    a provider setting such as clientId or tokenUrl (repeatable);
                         secrets are refused here
  --file PATH            read the request body as JSON from PATH ("-" is standard input)
  --idempotency-key K    reuse a key to resume a failed run; generated and printed if absent
  --output text|json     json prints one object on standard output
  --state S              (tenant list) provisioning, active, suspended or abandoned
  --domain D             (tenant list) the tenant that owns this email domain
  --limit N              (tenant list) page size, 1 to 200 (default 50)
  --all                  (tenant list) follow every page
  --reason CODE          (suspend) nonpayment, security, customer_request or other;
                         (reactivate) payment_received, incident_resolved, customer_request or other;
                         (abandon) wrong_details, customer_withdrew, duplicate or other
  --reference REF        (suspend, reactivate, abandon) a ticket id: 1 to 64 of A-Z a-z 0-9 . _ / -
  --confirm-domain D     (suspend, abandon) one of the tenant's email domains (suspend: its id if it has none);
                         asked for on a terminal, required without one
  --yes                  (reactivate) answer the question; required without a terminal
  --limit N              (tenant history) page size, 1 to 200; --all follows every page
  --verbose              print method, URL and status to standard error (never secrets)

Secrets are never accepted as flags. The operator password is read with no echo
or from NAVA_OPERATOR_PASSWORD, and the one-time code the same way or from
NAVA_OPERATOR_TOTP; NAVA_OPERATOR_TOKEN skips sign-in; the identity
provider's clientSecret is read with no echo, or from NAVA_IDP_CLIENT_SECRET, or
from the --file body. Anything required and missing is asked for on a terminal;
with no terminal it is a usage error.

Plain http is refused unless the host is loopback. Redirects are not followed.

Exit codes:
  0  success (created, or already done)
  1  refused by the server (sign-in, 400, 401, 403, 409, 422, ...)
  2  usage error
  3  network or server error, or 429: safe to retry with the same --idempotency-key
  130  interrupted (Ctrl-C) at a prompt; Ctrl-C during the call is 3 (a retry with the same key is safe)
`

// Run executes the command and returns the process exit code.
func Run(ctx context.Context, args []string, env Env) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(env.Stderr, usageText)
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	c := &cmd{env: env}
	if len(args) >= 2 && args[0] == "tenant" {
		switch args[1] {
		case "create":
			return c.tenantCreate(ctx, args[2:])
		case "list":
			return c.tenantList(ctx, args[2:])
		case "show":
			return c.tenantShow(ctx, args[2:])
		case "suspend":
			return c.tenantSuspend(ctx, args[2:])
		case "reactivate":
			return c.tenantReactivate(ctx, args[2:])
		case "abandon":
			return c.tenantAbandon(ctx, args[2:])
		case "history":
			return c.tenantHistory(ctx, args[2:])
		}
	}
	fmt.Fprintf(env.Stderr, "nava-operator: unknown command (run it as: nava-operator tenant create|list|show|suspend|reactivate|abandon|history)\n\n%s", usageText)
	return ExitUsage
}

type cmd struct {
	env      Env
	verbose  bool
	json     bool
	fromFile bool     // the request is a --file body: sent as written
	noPrompt bool     // --file -: standard input is the request, nothing is asked
	secrets  []string // known secrets, hidden from anything a server echoes
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return usageError{fmt.Sprintf(format, a...)} }

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// onboardRequest mirrors OnboardTenantRequest in api/paths/operator.yaml.
type onboardRequest struct {
	AdminEmail       string     `json:"admin_email"`
	EmailDomains     []string   `json:"email_domains"`
	IdentityProvider idpRequest `json:"identity_provider"`
	DisplayName      string     `json:"display_name,omitempty"`
}

type idpRequest struct {
	ProviderID  string            `json:"provider_id"`
	DisplayName string            `json:"display_name,omitempty"`
	Config      map[string]string `json:"config"`
}

func (c *cmd) tenantCreate(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("tenant create", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		apiURL    = fs.String("api-url", "", "")
		issuerURL = fs.String("issuer-url", "", "")
		username  = fs.String("username", "", "")
		adminMail = fs.String("admin-email", "", "")
		display   = fs.String("display-name", "", "")
		provider  = fs.String("provider", "", "")
		idpName   = fs.String("idp-name", "", "")
		file      = fs.String("file", "", "")
		key       = fs.String("idempotency-key", "", "")
		output    = fs.String("output", "text", "")
		verbose   = fs.Bool("verbose", false, "")
		domains   multi
		settings  multi
	)
	fs.Var(&domains, "domain", "")
	fs.Var(&settings, "setting", "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(c.env.Stderr, usageText)
			return ExitOK
		}
		return c.fail(usagef("invalid flag or value (see --help)"))
	}
	if fs.NArg() > 0 {
		return c.fail(usagef("unexpected argument (flags look like --name value)"))
	}
	switch *output {
	case "text":
	case "json":
		c.json = true
	default:
		return c.fail(usagef("--output must be text or json"))
	}
	c.verbose = *verbose
	c.noPrompt = *file == "-"
	c.fromFile = *file != ""

	apiBase, err := c.baseURL("--api-url", *apiURL, apiURLEnv)
	if err != nil {
		return c.fail(err)
	}
	token := c.env.Getenv(tokenEnv)
	c.secrets = append(c.secrets, token, c.env.Getenv(passwordEnv), c.env.Getenv(totpEnv), c.env.Getenv(idpSecretEnv))
	var issuer string
	if token == "" {
		if issuer, err = c.baseURL("--issuer-url", *issuerURL, issuerURLEnv); err != nil {
			return c.fail(err)
		}
	}

	req, err := c.buildRequest(*file, *adminMail, *display, *provider, *idpName, domains, settings)
	if err != nil {
		return c.fail(err)
	}
	if err := c.complete(ctx, req); err != nil {
		return c.failOrInterrupt(ctx, err)
	}
	c.secrets = append(c.secrets, req.IdentityProvider.Config["clientSecret"])

	if token == "" {
		code, tok, err := c.signIn(ctx, issuer, *username)
		if err != nil {
			return c.failOrInterrupt(ctx, err)
		}
		if code != ExitOK {
			return code
		}
		token = tok
		c.secrets = append(c.secrets, tok)
	}

	idemKey := *key
	if idemKey == "" {
		if idemKey, err = c.newKey(); err != nil {
			return c.fail(err)
		}
	}
	if len(idemKey) > 255 {
		return c.fail(usagef("--idempotency-key is at most 255 characters"))
	}
	// Printed before the call, so a failed run can resume with the same key.
	fmt.Fprintf(c.env.Stderr, "Idempotency key: %s\n", idemKey)
	return c.onboard(ctx, apiBase, token, idemKey, req)
}

// canPrompt: a terminal, and standard input is not the request body.
func (c *cmd) canPrompt() bool {
	return !c.noPrompt && c.env.Term != nil && c.env.Term.Interactive()
}

// baseURL resolves and checks a base URL from a flag or the environment.
func (c *cmd) baseURL(flagName, val, envName string) (string, error) {
	if val == "" {
		val = c.env.Getenv(envName)
	}
	if val == "" {
		return "", usagef("%s is required (or set %s)", flagName, envName)
	}
	u, err := url.Parse(val)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", usagef("%s must be an http(s) URL", flagName)
	}
	if u.User != nil {
		return "", usagef("%s must not carry credentials", flagName)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", usagef("%s must not have a query or fragment", flagName)
	}
	if u.Scheme == "http" && !isLoopback(u.Hostname()) {
		return "", usagef("%s: plain http is refused for %q; use https (loopback hosts may use http)", flagName, u.Hostname())
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (c *cmd) buildRequest(file, adminMail, display, provider, idpName string, domains, settings multi) (*onboardRequest, error) {
	req := &onboardRequest{IdentityProvider: idpRequest{Config: map[string]string{}}}
	if file != "" {
		if adminMail != "" || display != "" || provider != "" || idpName != "" || len(domains) > 0 || len(settings) > 0 {
			return nil, usagef("--file holds the whole request and cannot be combined with --admin-email, --domain, --display-name, --provider, --idp-name or --setting")
		}
		var r io.Reader
		if file == "-" {
			r = c.env.Stdin
		} else {
			f, err := os.Open(file) //nolint:gosec // G304: a CLI reads the path its caller names
			if err != nil {
				return nil, usagef("cannot open --file: %v", errors.Unwrap(err))
			}
			defer f.Close()
			r = f
		}
		dec := json.NewDecoder(io.LimitReader(r, maxResponseBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(req); err != nil {
			return nil, usagef("--file is not a valid onboarding request: %v", sanitizeJSONErr(err))
		}
		if req.IdentityProvider.Config == nil {
			req.IdentityProvider.Config = map[string]string{}
		}
	}
	if adminMail != "" {
		req.AdminEmail = adminMail
	}
	if len(domains) > 0 {
		var ds []string
		for _, d := range domains {
			for _, p := range strings.Split(d, ",") {
				if p = strings.TrimSpace(p); p != "" {
					ds = append(ds, p)
				}
			}
		}
		req.EmailDomains = ds
	}
	if display != "" {
		req.DisplayName = display
	}
	if provider != "" {
		req.IdentityProvider.ProviderID = provider
	}
	if idpName != "" {
		req.IdentityProvider.DisplayName = idpName
	}
	for _, s := range settings {
		k, v, ok := strings.Cut(s, "=")
		if !ok || k == "" {
			return nil, usagef("--setting wants KEY=VALUE")
		}
		if isSecretKey(k) {
			return nil, usagef("--setting %s: a secret is never accepted as a flag; set %s, put it in the --file body, or answer the prompt", k, idpSecretEnv)
		}
		req.IdentityProvider.Config[k] = v
	}
	return req, nil
}

func isSecretKey(k string) bool {
	l := strings.ToLower(k)
	return strings.Contains(l, "secret") || strings.Contains(l, "password") || strings.HasSuffix(l, "token")
}

// sanitizeJSONErr keeps the position and kind of a decode error and drops
// anything that could echo a value from the body.
func sanitizeJSONErr(err error) string {
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syn):
		return fmt.Sprintf("JSON syntax error at byte %d", syn.Offset)
	case errors.As(err, &typ):
		return fmt.Sprintf("field %q has the wrong type", typ.Field)
	case errors.Is(err, io.EOF):
		return "empty input"
	case strings.HasPrefix(err.Error(), "json: unknown field"):
		return "unknown field"
	}
	return "invalid JSON"
}

// oidcRequired are the provider settings the form asks for with provider oidc.
// requiredSettings are the provider settings the command insists on: without
// them Keycloak may accept the provider and nobody can sign in.
func requiredSettings(provider string) []string {
	switch provider {
	case "oidc":
		return []string{"clientId", "clientSecret", "authorizationUrl", "tokenUrl", "jwksUrl"}
	case "saml":
		return []string{"entityId", "idpEntityId", "singleSignOnServiceUrl", "signingCertificate"}
	}
	return nil
}

// complete asks for what is missing on a terminal, and refuses without one.
func (c *cmd) complete(ctx context.Context, r *onboardRequest) error {
	interactive := c.canPrompt()
	var missing []string
	ask := func(label, what string) (string, error) {
		if !interactive {
			missing = append(missing, what)
			return "", nil
		}
		fmt.Fprintf(c.env.Stderr, "%s: ", label)
		line, err := readLineCtx(ctx, c.env.Stdin)
		if err != nil {
			return "", usagef("no answer for %s", what)
		}
		return strings.TrimSpace(line), nil
	}
	var err error
	if r.AdminEmail == "" {
		if r.AdminEmail, err = ask("Admin email", "--admin-email"); err != nil {
			return err
		}
	}
	if len(r.EmailDomains) == 0 {
		var line string
		if line, err = ask("Email domains (comma-separated)", "--domain"); err != nil {
			return err
		}
		for _, p := range strings.Split(line, ",") {
			if p = strings.TrimSpace(p); p != "" {
				r.EmailDomains = append(r.EmailDomains, p)
			}
		}
	}
	if r.IdentityProvider.ProviderID == "" {
		if r.IdentityProvider.ProviderID, err = ask("Identity provider (oidc or saml)", "--provider"); err != nil {
			return err
		}
	}
	if p := r.IdentityProvider.ProviderID; p != "" && p != "oidc" && p != "saml" {
		return usagef("--provider must be oidc or saml")
	}
	// The client secret from the environment is for OIDC only: the SAML
	// allow-list has no clientSecret. The provider may have come from a prompt.
	if v := c.env.Getenv(idpSecretEnv); v != "" && r.IdentityProvider.ProviderID == "oidc" && r.IdentityProvider.Config["clientSecret"] == "" {
		r.IdentityProvider.Config["clientSecret"] = v
	}
	{
		for _, k := range requiredSettings(r.IdentityProvider.ProviderID) {
			if r.IdentityProvider.Config[k] != "" {
				continue
			}
			var v string
			if k == "clientSecret" && interactive {
				fmt.Fprint(c.env.Stderr, "Identity provider client secret (hidden): ")
				v, err = c.env.Term.ReadSecret(ctx)
				fmt.Fprintln(c.env.Stderr)
				if err != nil {
					return usagef("cannot read the client secret")
				}
			} else if k == "clientSecret" {
				// Never suggest a flag for a secret: it would land in shell history.
				missing = append(missing, "clientSecret (set "+idpSecretEnv+" or use --file)")
			} else if v, err = ask("Provider setting "+k, "--setting "+k+"=..."); err != nil {
				return err
			}
			if v != "" {
				r.IdentityProvider.Config[k] = v
			}
		}
	}
	// The platform always turns signature checking on, and Keycloak then
	// requires useJwksUrl=true for OIDC. A --file body is sent as written.
	if !c.fromFile && r.IdentityProvider.ProviderID == "oidc" && r.IdentityProvider.Config["useJwksUrl"] == "" {
		r.IdentityProvider.Config["useJwksUrl"] = "true"
	}
	if len(missing) > 0 {
		return usagef("missing input and nothing to ask on (no terminal, or --file -): %s", strings.Join(missing, ", "))
	}
	return nil
}

func (c *cmd) newKey() (string, error) {
	rd := c.env.Rand
	if rd == nil {
		rd = rand.Reader
	}
	b := make([]byte, 16)
	if _, err := io.ReadFull(rd, b); err != nil {
		return "", errors.New("cannot generate an idempotency key")
	}
	return "nava-operator-" + hex.EncodeToString(b), nil
}

// signIn runs the password grant. It returns an exit code when the sign-in
// itself ends the run (refused or unreachable).
func (c *cmd) signIn(ctx context.Context, issuer, username string) (int, string, error) {
	if username == "" {
		username = c.env.Getenv(userEnv)
	}
	interactive := c.canPrompt()
	if username == "" {
		if !interactive {
			return 0, "", usagef("operator user name is required: --username or %s", userEnv)
		}
		fmt.Fprint(c.env.Stderr, "Operator user name: ")
		line, err := readLineCtx(ctx, c.env.Stdin)
		if err != nil || strings.TrimSpace(line) == "" {
			return 0, "", usagef("no operator user name")
		}
		username = strings.TrimSpace(line)
	}
	password := c.env.Getenv(passwordEnv)
	if password == "" {
		if !interactive {
			return 0, "", usagef("operator password is required: set %s, or run in a terminal", passwordEnv)
		}
		fmt.Fprint(c.env.Stderr, "Operator password (hidden): ")
		p, err := c.env.Term.ReadSecret(ctx)
		fmt.Fprintln(c.env.Stderr)
		if err != nil || p == "" {
			return 0, "", usagef("no operator password")
		}
		password = p
		c.secrets = append(c.secrets, p)
	}
	totp := strings.TrimSpace(c.env.Getenv(totpEnv))
	if totp == "" {
		if !interactive {
			return 0, "", usagef("the one-time code is required: set %s, or run in a terminal", totpEnv)
		}
		fmt.Fprint(c.env.Stderr, "One-time code (hidden): ")
		p, err := c.env.Term.ReadSecret(ctx)
		fmt.Fprintln(c.env.Stderr)
		if err != nil || strings.TrimSpace(p) == "" {
			return 0, "", usagef("no one-time code")
		}
		totp = strings.TrimSpace(p)
		c.secrets = append(c.secrets, totp)
	}
	// However it was supplied, the code is never printed (tenant list and show
	// reach this path without create's secrets list).
	c.secrets = append(c.secrets, password, totp)
	form := url.Values{
		"grant_type": {"password"},
		"client_id":  {operatorClientID},
		"username":   {username},
		"password":   {password},
		"totp":       {totp},
	}
	endpoint := issuer + "/protocol/openid-connect/token"
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, "", usagef("--issuer-url is not usable")
	}
	hr.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	hr.Header.Set("Accept", "application/json")
	status, _, body, err := c.do(hr)
	if errors.Is(err, errRedirect) {
		fmt.Fprintf(c.env.Stderr, "nava-operator: sign-in: %s\n", err)
		return ExitRefused, "", nil
	}
	if err != nil {
		fmt.Fprintf(c.env.Stderr, "nava-operator: cannot reach the sign-in service: %s\n", err)
		return ExitRetry, "", nil
	}
	if status == http.StatusOK {
		var t struct {
			AccessToken string `json:"access_token"`
		}
		if json.Unmarshal(body, &t) != nil || t.AccessToken == "" {
			fmt.Fprintln(c.env.Stderr, "nava-operator: the sign-in service answered 200 without an access token")
			return ExitRetry, "", nil
		}
		return ExitOK, t.AccessToken, nil
	}
	if status >= 500 || status == http.StatusTooManyRequests {
		fmt.Fprintf(c.env.Stderr, "nava-operator: the sign-in service failed (HTTP %d); try again\n", status)
		return ExitRetry, "", nil
	}
	if status >= 300 && status < 400 {
		fmt.Fprintf(c.env.Stderr, "nava-operator: the sign-in service answered a redirect (HTTP %d); redirects are not followed, check --issuer-url\n", status)
		return ExitRefused, "", nil
	}
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	fmt.Fprintf(c.env.Stderr, "nava-operator: sign-in refused (HTTP %d%s). Check the user name, the password and the one-time code (repeated wrong codes lock the account), and that the account holds the nava-operator role.\n", status, errSuffix(e.Error))
	return ExitRefused, "", nil
}

// errSuffix keeps an OAuth error code (a short token such as invalid_grant)
// and nothing else the server sent.
func errSuffix(code string) string {
	if code == "" || len(code) > 40 {
		return ""
	}
	for _, r := range code {
		if r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return ", " + code
}

var errRedirect = errors.New("the server answered with a redirect, which is not followed (check the URL)")

// do sends a request and reads a bounded body. It never logs headers or bodies.
func (c *cmd) do(hr *http.Request) (int, http.Header, []byte, error) {
	if c.verbose {
		fmt.Fprintf(c.env.Stderr, "> %s %s\n", hr.Method, hr.URL.Redacted())
	}
	resp, err := c.env.HTTP.Do(hr)
	if err != nil {
		// Only the cause, never the request: a url.Error repeats the URL only,
		// but keep it to the bare reason.
		if errors.Is(err, telemetry.ErrRedirectRefused) {
			return 0, nil, nil, errRedirect
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if c.verbose {
		fmt.Fprintf(c.env.Stderr, "< HTTP %d\n", resp.StatusCode)
	}
	if err != nil {
		return 0, nil, nil, errors.New("the response ended early")
	}
	return resp.StatusCode, resp.Header, body, nil
}

type problem struct {
	Title  string `json:"title"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Errors []struct {
		Pointer string `json:"pointer"`
		Rule    string `json:"rule"`
	} `json:"errors"`
}

func (c *cmd) onboard(ctx context.Context, apiBase, token, idemKey string, r *onboardRequest) int {
	body, err := json.Marshal(r)
	if err != nil {
		return c.fail(usagef("cannot encode the request"))
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+tenantsPath, bytes.NewReader(body))
	if err != nil {
		return c.fail(usagef("--api-url is not usable"))
	}
	hr.Header.Set("Authorization", "Bearer "+token)
	hr.Header.Set("Idempotency-Key", idemKey)
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "application/json, application/problem+json")
	status, hdr, rb, err := c.do(hr)
	if errors.Is(err, errRedirect) {
		fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", err)
		return c.result(ExitRefused, map[string]any{"result": "redirect_refused", "idempotency_key": idemKey})
	}
	if err != nil {
		fmt.Fprintf(c.env.Stderr, "nava-operator: cannot reach the onboarding API: %s\nThe request may or may not have been applied. Run it again with --idempotency-key %s and the same input.\n", err, idemKey)
		return c.result(ExitRetry, map[string]any{"result": "network_error", "idempotency_key": idemKey})
	}
	switch status {
	case http.StatusCreated, http.StatusOK:
		var t struct {
			TenantID string `json:"tenant_id"`
			State    string `json:"state"`
		}
		if json.Unmarshal(rb, &t) != nil || uuid.Validate(t.TenantID) != nil {
			fmt.Fprintf(c.env.Stderr, "nava-operator: the API answered %d with an unreadable body. Run it again with --idempotency-key %s.\n", status, idemKey)
			return c.result(ExitRetry, map[string]any{"result": "unreadable_response", "idempotency_key": idemKey})
		}
		t.TenantID, t.State = c.clean(t.TenantID), c.clean(t.State)
		word, res := "created", "created"
		if status == http.StatusOK {
			word, res = "already done, nothing new created", "already_done"
		}
		if c.json {
			return c.result(ExitOK, map[string]any{"result": res, "tenant_id": t.TenantID, "state": t.State, "idempotency_key": idemKey})
		}
		fmt.Fprintf(c.env.Stdout, "Tenant %s\n  tenant id: %s\n  state:     %s\n", word, t.TenantID, t.State)
		return ExitOK
	}
	var p problem
	jsonBody := json.Unmarshal(rb, &p) == nil
	if !jsonBody {
		p = problem{}
	}
	exit := ExitRefused
	if status >= 500 || status == http.StatusTooManyRequests {
		exit = ExitRetry
	}
	msg := c.explain(status, &p, jsonBody)
	if status == http.StatusTooManyRequests {
		if ra := c.clean(hdr.Get("Retry-After")); ra != "" {
			msg += "\n  Retry-After: " + ra
		}
	}
	fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", msg)
	if exit == ExitRetry {
		fmt.Fprintf(c.env.Stderr, "Safe to retry: run it again with --idempotency-key %s and the same input.\n", idemKey)
	}
	out := map[string]any{"result": "refused", "http_status": status, "code": c.clean(p.Code), "title": c.clean(p.Title), "idempotency_key": idemKey}
	if exit == ExitRetry {
		out["result"] = "retry"
	}
	var ptrs []string
	for _, e := range p.Errors {
		ptrs = append(ptrs, c.clean(e.Pointer))
	}
	if len(ptrs) > 0 {
		out["pointers"] = ptrs
	}
	return c.result(exit, out)
}

// explain turns a problem into words: the title, the code and the field pointer.
func (c *cmd) explain(status int, p *problem, jsonBody bool) string {
	var hint string
	switch p.Code {
	case "domain_claimed":
		hint = "Another tenant already owns one of these email domains. Nothing was created."
	case "onboarding_conflict":
		hint = "The organization or identity provider for this tenant already exists and is not this tenant's. Nothing was changed."
	case "idempotency_key_reuse":
		hint = "This idempotency key was used with a different request. Use a new key, or send the original request again."
	case "invalid_idp_config":
		hint = "The identity provider settings were not accepted."
	default:
		if !jsonBody {
			break
		}
		switch status {
		case http.StatusUnauthorized:
			hint = "The token was not accepted. Sign in again."
		case http.StatusForbidden:
			hint = "This account is not an operator (it needs the nava-operator role)."
		case http.StatusTooManyRequests:
			hint = "Too many requests. Wait a moment and try again."
		case http.StatusNotImplemented:
			hint = "This address does not serve operator routes; use the nava-onboard address."
		}
	}
	parts := []string{fmt.Sprintf("HTTP %d", status)}
	if t := c.clean(p.Title); t != "" {
		parts = append(parts, t)
	}
	if p.Code != "" {
		parts = append(parts, "code "+c.clean(p.Code))
	}
	s := strings.Join(parts, ": ")
	if len(p.Errors) > 0 {
		var fields []string
		for _, e := range p.Errors {
			f := c.clean(e.Pointer)
			if e.Rule != "" {
				f += " (" + c.clean(e.Rule) + ")"
			}
			fields = append(fields, f)
		}
		sort.Strings(fields)
		s += "\n  field: " + strings.Join(fields, ", ")
	}
	if hint != "" {
		s += "\n  " + hint
	}
	return s
}

// redact hides every secret this run knows from text a server sent.
func (c *cmd) redact(s string) string {
	// Longest first: a secret that starts with a shorter one must go whole.
	secs := slices.SortedFunc(slices.Values(c.secrets), func(a, b string) int { return len(b) - len(a) })
	for _, sec := range secs {
		if len(sec) >= 4 {
			s = strings.ReplaceAll(s, sec, "[redacted]")
		}
	}
	return s
}

// clean drops control characters from text a server sent, hides every known
// secret, then cuts it to 200 bytes. The order matters: a control character
// inside a secret would hide it from redact, and a cut before redact would
// show part of a secret that crosses it.
func (c *cmd) clean(s string) string {
	// Control characters go first: one inside a secret would hide it from redact.
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	s = c.redact(s)
	if len(s) > 200 {
		s = strings.ToValidUTF8(s[:200], "")
	}
	return s
}

// result prints the JSON object when --output json, and returns the code.
func (c *cmd) result(code int, v map[string]any) int {
	if c.json {
		v["exit_code"] = code
		b, _ := json.Marshal(v)
		fmt.Fprintln(c.env.Stdout, string(b))
	}
	return code
}

func (c *cmd) failOrInterrupt(ctx context.Context, err error) int {
	if ctx.Err() != nil {
		fmt.Fprintln(c.env.Stderr, "\nnava-operator: interrupted")
		return ExitInterrupted
	}
	return c.fail(err)
}

func (c *cmd) fail(err error) int {
	var ue usageError
	if errors.As(err, &ue) {
		fmt.Fprintf(c.env.Stderr, "nava-operator: %s\nRun nava-operator --help for usage.\n", ue.msg)
		return ExitUsage
	}
	fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", err)
	return ExitUsage
}
