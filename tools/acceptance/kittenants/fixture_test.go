//go:build identitystack && acceptance

package kittenants

// The stack part of the embedding kits' tenant fixture (TICK-853). Run it
// through scripts/acceptance/embedding-tenants.sh on a running compose stack;
// it skips unless NAVA_KIT_TENANTS_OUT names the output file.
//
// For each kit tenant it:
//  1. onboards it through nava-onboard as operator@nava.test, as
//     docs/acceptance/operator-onboards-tenant.md does (201, or 200 on a
//     replay with the same key and body);
//  2. creates the upstream IdP realm kit-idp-<x> with the broker client and an
//     admin and an agent user, and points idp-<uuid> at it;
//  3. creates both users in the nava realm as that IdP's users (a federated
//     link to idp-<uuid>, org member, no local password), puts the admin in
//     /t/<id> and /t/<id>/admins and the agent in /t/<id>, and runs
//     nava-groupsync --once until both are principals of the tenant.
//
// Every step reads first and writes only what is missing, so a second run
// creates nothing and prints the same lines. With NAVA_KIT_TENANTS_CHECK=1 it
// then signs each agent in with PKCE, organization:<alias> and
// kc_idp_hint=<hint>, and checks the organization claim and GET /api/v1/me.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP uses HMAC-SHA1
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
)

// repoRoot is the repository root from this package; docker compose runs
// there so COMPOSE_PROJECT_NAME and the compose file apply.
const repoRoot = "../../.."

const (
	operatorUser = "operator@nava.test"
	operatorPass = "dev-only-operator"
	brokerSecret = "dev-only-broker-secret"
	// webRedirect is a nava-web redirect URI (http://localhost:*) nobody
	// listens on: the code is read from the Location header.
	webRedirect = "http://localhost:9/cb"
)

type fixture struct {
	t        *testing.T
	kc       string // published Keycloak, scheme://host:port
	core     string // published nava-core
	pinned   string // KC_HOSTNAME, the issuer base browsers and tokens use
	pinnedHo string
	log      io.Writer
}

func TestKitTenants(t *testing.T) {
	out := os.Getenv("NAVA_KIT_TENANTS_OUT")
	if out == "" {
		t.Skip("NAVA_KIT_TENANTS_OUT is not set; run scripts/acceptance/embedding-tenants.sh")
	}
	logw := io.Writer(os.Stderr)
	if p := os.Getenv("NAVA_KIT_TENANTS_LOG"); p != "" {
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		logw = f
	}
	f := newFixture(t, logw)

	op := f.operatorToken()
	sub, _ := claims(t, op)["sub"].(string)
	if sub == "" {
		t.Fatal("operator token has no sub")
	}
	var lines []byte
	var tenants []Tenant
	for _, s := range Specs() {
		ten := f.prepare(op, sub, s)
		tenants = append(tenants, ten)
		b, err := json.Marshal(ten)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(append(lines, b...), '\n')
	}
	f.syncUntilPrincipals(tenants)
	if err := os.WriteFile(out, lines, 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("NAVA_KIT_TENANTS_CHECK") == "1" {
		for i, s := range Specs() {
			f.check(s, tenants[i])
		}
	}
}

func newFixture(t *testing.T, logw io.Writer) *fixture {
	t.Helper()
	f := &fixture{t: t, log: logw}
	f.kc = "http://" + f.port("keycloak")
	f.core = "http://" + f.port("nava-core")
	cfg, err := f.compose("", "config", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Services map[string]struct {
			Environment map[string]*string `json:"environment"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(cfg), &c); err != nil {
		t.Fatalf("docker compose config: %v", err)
	}
	if h := c.Services["keycloak"].Environment["KC_HOSTNAME"]; h != nil && *h != "" {
		f.pinned = strings.TrimRight(*h, "/")
	} else {
		t.Fatal("keycloak has no KC_HOSTNAME in docker compose config")
	}
	u, err := url.Parse(f.pinned)
	if err != nil || u.Host == "" {
		t.Fatalf("KC_HOSTNAME %q has no host", f.pinned)
	}
	f.pinnedHo = u.Host
	f.logf("stack: keycloak %s (issuer base %s), nava-core %s", f.kc, f.pinned, f.core)
	return f
}

func (f *fixture) logf(format string, a ...any) { fmt.Fprintf(f.log, format+"\n", a...) }

// compose runs docker compose in the repository root.
func (f *fixture) compose(stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(f.t.Context()), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Dir = repoRoot
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return string(out), fmt.Errorf("docker compose %s: %w: %s", strings.Join(args[:min(len(args), 3)], " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// port is the published host:port of a service's port 8080.
func (f *fixture) port(service string) string {
	out, err := f.compose("", "port", service, "8080")
	hp := strings.TrimSpace(out)
	if err != nil || hp == "" {
		f.t.Fatalf("published port of %s: %q %v (is the stack up?)", service, out, err)
	}
	return strings.Replace(hp, "0.0.0.0:", "127.0.0.1:", 1)
}

// pinnedRoute sends requests for the pinned issuer host to the published
// Keycloak port, so issuers, redirects and cookies are the ones a browser sees.
type pinnedRoute struct{ pinned, published string }

func (r pinnedRoute) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == r.pinned {
		req = req.Clone(req.Context())
		req.URL.Host = r.published
		req.Host = r.pinned
	}
	return http.DefaultTransport.RoundTrip(req)
}

// secureJar keeps Keycloak's Secure cookies over plain http.
type secureJar struct{ http.CookieJar }

func asHTTPS(u *url.URL) *url.URL { c := *u; c.Scheme = "https"; return &c }

func (j secureJar) SetCookies(u *url.URL, cs []*http.Cookie) { j.CookieJar.SetCookies(asHTTPS(u), cs) }
func (j secureJar) Cookies(u *url.URL) []*http.Cookie        { return j.CookieJar.Cookies(asHTTPS(u)) }

func (f *fixture) client() *http.Client {
	jar, err := cookiejar.New(nil)
	if err != nil {
		f.t.Fatal(err)
	}
	pub, _ := url.Parse(f.kc)
	return &http.Client{Jar: secureJar{jar}, Timeout: 30 * time.Second, Transport: pinnedRoute{pinned: f.pinnedHo, published: pub.Host}}
}

func (f *fixture) do(c *http.Client, req *http.Request) (int, []byte, http.Header) {
	f.t.Helper()
	resp, err := c.Do(req)
	if err != nil {
		f.t.Fatalf("%s %s: %v", req.Method, req.URL.Redacted(), err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header
}

func (f *fixture) token(c *http.Client, base, realm string, form url.Values) string {
	f.t.Helper()
	req, _ := http.NewRequestWithContext(f.t.Context(), http.MethodPost, base+"/realms/"+realm+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	code, b, _ := f.do(c, req)
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if code != http.StatusOK || json.Unmarshal(b, &out) != nil || out.AccessToken == "" {
		f.t.Fatalf("token from realm %s (%s grant): %d %.300s", realm, form.Get("grant_type"), code, b)
	}
	return out.AccessToken
}

// masterToken is fetched per call: admin-cli tokens live 60 seconds.
func (f *fixture) masterToken() string {
	user, pass := os.Getenv("KEYCLOAK_ADMIN"), os.Getenv("KEYCLOAK_ADMIN_PASSWORD")
	if user == "" {
		user = "admin"
	}
	if pass == "" {
		pass = "dev-only-admin"
	}
	return f.token(f.client(), f.kc, "master", url.Values{
		"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {user}, "password": {pass},
	})
}

// operatorCode is the development operator's one-time code (RFC 6238, SHA-1,
// 30 s; the secret is the dev-only one in realm-nava-operators.json).
func operatorCode(at time.Time) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30))  //nolint:gosec // time is positive
	mac := hmac.New(sha1.New, []byte("NavaDevOperatorTotp1")) //nolint:gosec // RFC 6238 uses SHA-1
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1_000_000)
}

// operatorToken is fetched as the pinned issuer of the operators' realm, the
// one nava-onboard accepts for operators.
func (f *fixture) operatorToken() string {
	tok := f.token(f.client(), f.pinned, "nava-operators", url.Values{
		"grant_type": {"password"}, "client_id": {"nava-operator-cli"},
		"username": {operatorUser}, "password": {operatorPass}, "totp": {operatorCode(time.Now())}, "scope": {"openid"},
	})
	if iss, _ := claims(f.t, tok)["iss"].(string); iss != f.pinned+"/realms/nava-operators" {
		f.t.Fatalf("operator token iss = %q, want %s/realms/nava-operators", iss, f.pinned)
	}
	return tok
}

// admin calls the Keycloak admin API of realm ("" is /admin/realms itself).
func (f *fixture) admin(realm, method, path string, body any) (int, []byte, http.Header) {
	f.t.Helper()
	var rdr io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			f.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	u := f.kc + "/admin/realms"
	if realm != "" {
		u += "/" + url.PathEscape(realm) + path
	}
	req, _ := http.NewRequestWithContext(f.t.Context(), method, u, rdr)
	req.Header.Set("Authorization", "Bearer "+f.masterToken())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return f.do(f.client(), req)
}

func (f *fixture) adminJSON(realm, path string, out any) {
	f.t.Helper()
	code, b, _ := f.admin(realm, http.MethodGet, path, nil)
	if code != http.StatusOK || json.Unmarshal(b, out) != nil {
		f.t.Fatalf("GET %s%s: %d %.300s", realm, path, code, b)
	}
}

func (f *fixture) mustAdmin(want int, realm, method, path string, body any) {
	f.t.Helper()
	if code, b, _ := f.admin(realm, method, path, body); code != want {
		f.t.Fatalf("%s %s%s: %d %.300s, want %d", method, realm, path, code, b, want)
	}
}

// prepare makes sure s is onboarded and wired up, and returns its line.
func (f *fixture) prepare(op, operatorSub string, s Spec) Tenant {
	ten := Derive(operatorSub, s)
	f.onboard(op, s, ten.TenantID)
	f.ensureIdPRealm(s)
	upAdmin := f.ensureUser(s.Realm, s.AdminUser(), s.Password(), "Admin")
	upAgent := f.ensureUser(s.Realm, s.AgentUser(), s.Password(), "Agent")
	f.pointIdP(ten.IdPHint, s.Realm)

	orgID := f.orgID(ten.OrganizationAlias)
	root := f.groupID("/t/" + ten.TenantID)
	admins := f.groupID("/t/" + ten.TenantID + "/admins")
	f.ensureMember(s, ten, orgID, s.AdminUser(), upAdmin, []string{root, admins})
	f.ensureMember(s, ten, orgID, s.AgentUser(), upAgent, []string{root})
	return ten
}

// onboard returns the status: 201, or 200 for a replay.
func (f *fixture) onboard(op string, s Spec, tenantID string) int {
	body, _ := json.Marshal(map[string]any{
		"admin_email":   s.AdminUser(),
		"email_domains": []string{s.Domain},
		// Public address literals: nava-onboard refuses private hosts.
		// pointIdP replaces them with the kit realm afterwards, as the S4 kit
		// does.
		"identity_provider": map[string]any{
			"provider_id": "oidc", "display_name": s.Name,
			"config": map[string]string{
				"clientId": "nava-broker", "clientSecret": brokerSecret, "clientAuthMethod": "client_secret_post",
				"authorizationUrl": "https://93.184.216.34/auth", "tokenUrl": "https://93.184.216.34/token",
				"jwksUrl": "https://93.184.216.34/jwks", "useJwksUrl": "true", "defaultScope": "openid email profile",
			},
		},
	})
	code, resp := f.onboardPost(op, s.Key, body)
	var got struct {
		TenantID string `json:"tenant_id"`
		State    string `json:"state"`
	}
	if (code != http.StatusCreated && code != http.StatusOK) || json.Unmarshal(resp, &got) != nil || got.TenantID != tenantID || got.State != "active" {
		f.t.Fatalf("onboard %s: %d %.400s, want 201 or 200 with tenant %s active", s.Name, code, resp, tenantID)
	}
	what := "onboarded"
	if code == http.StatusOK {
		what = "already onboarded (replay 200)"
	}
	f.logf("%s: %s, tenant %s", s.Name, what, tenantID)
	return code
}

var statusLine = regexp.MustCompile(`HTTP/1\.[01] (\d{3})`)

// onboardPost sends POST /api/v1/operator/tenants to nava-onboard's own
// listener from inside its container (it publishes no port), with the token
// in the environment, never argv (docs/operator/onboarding.md).
func (f *fixture) onboardPost(op, key string, body []byte) (int, []byte) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(f.t.Context()), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "exec", "-T", "-e", "NAVA_OPERATOR_TOKEN", "nava-onboard", "sh", "-c",
		`exec wget -S -T 120 -O - --header "Authorization: Bearer $NAVA_OPERATOR_TOKEN" --header "Idempotency-Key: $1" `+
			`--header "Content-Type: application/json" --post-data "$2" http://127.0.0.1:8081/api/v1/operator/tenants`,
		"sh", key, string(body))
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "NAVA_OPERATOR_TOKEN="+op)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run() // non-zero for any error status; the status line decides
	m := statusLine.FindAllStringSubmatch(stderr.String(), -1)
	if m == nil {
		f.t.Fatalf("no HTTP response from nava-onboard: %.400s", stderr.String())
	}
	code, _ := strconv.Atoi(m[len(m)-1][1])
	return code, stdout.Bytes()
}

// ensureIdPRealm creates the stand-in company IdP realm with the broker
// client, unless it exists.
func (f *fixture) ensureIdPRealm(s Spec) {
	code, b, _ := f.admin(s.Realm, http.MethodGet, "", nil)
	switch code {
	case http.StatusOK:
		return
	case http.StatusNotFound:
	default:
		f.t.Fatalf("realm %s: %d %.300s", s.Realm, code, b)
	}
	f.mustAdmin(http.StatusCreated, "", http.MethodPost, "", map[string]any{
		"realm": s.Realm, "enabled": true, "sslRequired": "none",
		"clients": []map[string]any{{
			"clientId": "nava-broker", "enabled": true, "publicClient": false, "clientAuthenticatorType": "client-secret",
			"secret": brokerSecret, "standardFlowEnabled": true,
			"redirectUris": []string{f.pinned + "/realms/nava/broker/*"},
		}},
	})
	f.logf("%s: created IdP realm %s", s.Name, s.Realm)
}

type kcUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

func (f *fixture) userByName(realm, username string) (kcUser, bool) {
	var us []kcUser
	f.adminJSON(realm, "/users?exact=true&username="+url.QueryEscape(username), &us)
	for _, u := range us {
		if u.Username == username {
			return u, true
		}
	}
	return kcUser{}, false
}

// ensureUser makes sure the IdP realm has the user with this password.
func (f *fixture) ensureUser(realm, email, pass, first string) kcUser {
	if u, ok := f.userByName(realm, email); ok {
		return u
	}
	f.mustAdmin(http.StatusCreated, realm, http.MethodPost, "/users", map[string]any{
		"username": email, "email": email, "emailVerified": true, "enabled": true, "firstName": first, "lastName": "Kit",
		"credentials": []map[string]any{{"type": "password", "value": pass, "temporary": false}},
	})
	u, ok := f.userByName(realm, email)
	if !ok {
		f.t.Fatalf("user %s not found in %s after create", email, realm)
	}
	f.logf("created %s in %s", email, realm)
	return u
}

// pointIdP repoints the onboarded IdP's endpoints from the placeholder public
// addresses to the kit realm, as the S4 kit does (browser endpoint by the
// pinned name, back channel to Keycloak itself). Alias, organization link,
// first-login flow and the pinned validateSignature/syncMode stay as
// onboarding created them.
func (f *fixture) pointIdP(alias, realm string) {
	var idp map[string]any
	f.adminJSON("nava", "/identity-provider/instances/"+url.PathEscape(alias), &idp)
	cfg, _ := idp["config"].(map[string]any)
	if cfg == nil || cfg["validateSignature"] != "true" || cfg["syncMode"] != "IMPORT" {
		f.t.Fatalf("IdP %s config as onboarded = %v, want validateSignature=true and syncMode=IMPORT", alias, cfg)
	}
	want := map[string]string{
		"authorizationUrl": f.pinned + "/realms/" + realm + "/protocol/openid-connect/auth",
		"tokenUrl":         "http://localhost:8080/realms/" + realm + "/protocol/openid-connect/token",
		"jwksUrl":          "http://localhost:8080/realms/" + realm + "/protocol/openid-connect/certs",
	}
	same := true
	for k, v := range want {
		if cfg[k] != v {
			same = false
			cfg[k] = v
		}
	}
	if same {
		return
	}
	// The GET masks the secret; Keycloak wants it re-entered when the token
	// URL changes. The same value the onboarding request sent.
	cfg["clientSecret"] = brokerSecret
	f.mustAdmin(http.StatusNoContent, "nava", http.MethodPut, "/identity-provider/instances/"+url.PathEscape(alias), idp)
	f.logf("pointed %s at realm %s", alias, realm)
}

func (f *fixture) orgID(alias string) string {
	var orgs []struct{ ID, Alias string }
	f.adminJSON("nava", "/organizations?exact=true&search="+url.QueryEscape(alias), &orgs)
	var ids []string
	for _, o := range orgs {
		if o.Alias == alias {
			ids = append(ids, o.ID)
		}
	}
	if len(ids) != 1 {
		f.t.Fatalf("organizations with alias %s: %v, want exactly one", alias, ids)
	}
	return ids[0]
}

func (f *fixture) groupID(path string) string {
	var g struct{ ID string }
	f.adminJSON("nava", "/group-by-path"+path, &g)
	if g.ID == "" {
		f.t.Fatalf("group %s has no id", path)
	}
	return g.ID
}

// ensureMember makes the nava realm user for email what a first brokered
// sign-in through the tenant's IdP plus a placement would have left: a user
// with no local password, a federated link to idp-<uuid> for the upstream
// user, the admin-only verified-email attribute the IdP mapper sets, org
// membership, and the given groups.
func (f *fixture) ensureMember(s Spec, ten Tenant, orgID, email string, up kcUser, groups []string) {
	u, ok := f.userByName("nava", email)
	if !ok {
		f.mustAdmin(http.StatusCreated, "nava", http.MethodPost, "/users", map[string]any{
			"username": email, "email": email, "emailVerified": true, "enabled": true,
			"firstName": strings.SplitN(email, "@", 2)[0], "lastName": s.Name,
			"attributes": map[string][]string{keycloak.EmailVerifiedAttribute: {"true"}},
		})
		if u, ok = f.userByName("nava", email); !ok {
			f.t.Fatalf("user %s not found in nava after create", email)
		}
		f.logf("%s: created nava user %s", s.Name, email)
	}

	var links []struct {
		IdentityProvider string `json:"identityProvider"`
		UserID           string `json:"userId"`
	}
	f.adminJSON("nava", "/users/"+u.ID+"/federated-identity", &links)
	linked := false
	for _, l := range links {
		if l.IdentityProvider != ten.IdPHint {
			f.t.Fatalf("%s is linked to %s, want only %s", email, l.IdentityProvider, ten.IdPHint)
		}
		if l.UserID != up.ID {
			f.t.Fatalf("%s is linked to upstream user %s, want %s of %s", email, l.UserID, up.ID, s.Realm)
		}
		linked = true
	}
	if !linked {
		f.mustAdmin(http.StatusNoContent, "nava", http.MethodPost, "/users/"+u.ID+"/federated-identity/"+url.PathEscape(ten.IdPHint),
			map[string]string{"identityProvider": ten.IdPHint, "userId": up.ID, "userName": up.Username})
		f.logf("%s: linked %s to %s", s.Name, email, ten.IdPHint)
	}

	var orgs []struct{ ID string }
	f.adminJSON("nava", "/organizations/members/"+u.ID+"/organizations", &orgs)
	if !slices.ContainsFunc(orgs, func(o struct{ ID string }) bool { return o.ID == orgID }) {
		f.mustAdmin(http.StatusCreated, "nava", http.MethodPost, "/organizations/"+orgID+"/members", u.ID)
		f.logf("%s: added %s to organization %s", s.Name, email, ten.OrganizationAlias)
	}

	var in []struct{ ID string }
	f.adminJSON("nava", "/users/"+u.ID+"/groups?max=100", &in)
	for _, g := range groups {
		if !slices.ContainsFunc(in, func(x struct{ ID string }) bool { return x.ID == g }) {
			f.mustAdmin(http.StatusNoContent, "nava", http.MethodPut, "/users/"+u.ID+"/groups/"+g, nil)
			f.logf("%s: put %s in group %s", s.Name, email, g)
		}
	}
}

// psqlSuper runs sql as the superuser in the postgres container, tuples only.
func (f *fixture) psqlSuper(sql string) string {
	out, err := f.compose("", "exec", "-T", "postgres", "sh", "-c",
		`PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -X -q -t -A -v ON_ERROR_STOP=1 -U pgadmin -d nava -c "$0"`, sql)
	if err != nil {
		f.t.Fatalf("psql: %v", err)
	}
	return strings.TrimSpace(out)
}

// placed reports whether the tenant has both users as principals, the admin
// in the tenant's recorded admins group.
func (f *fixture) placed(ten Tenant) bool {
	// Inputs are a derived uuid and fixed addresses, never user text.
	q := fmt.Sprintf(`SELECT
  (SELECT count(*) FROM principals WHERE tenant_id = '%[1]s' AND email IN ('%[2]s', '%[3]s'))
  || '|' ||
  (SELECT count(*) FROM principals p
     JOIN group_members m ON m.tenant_id = p.tenant_id AND m.principal_id = p.id
     JOIN tenant_admin_group a ON a.tenant_id = m.tenant_id AND a.group_id = m.group_id
   WHERE p.tenant_id = '%[1]s' AND p.email = '%[2]s')`, uuid.MustParse(ten.TenantID), ten.AdminUser, ten.AgentUser)
	return f.psqlSuper(q) == "2|1"
}

// syncUntilPrincipals runs nava-groupsync --once until both tenants' users
// are principals. A cycle of the long-running nava-groupsync can hold a
// tenant's lock, and --once then skips that tenant and still exits 0, so it
// is checked and retried (bounded), never slept on.
func (f *fixture) syncUntilPrincipals(ts []Tenant) {
	done := func() bool {
		for _, ten := range ts {
			if !f.placed(ten) {
				return false
			}
		}
		return true
	}
	if done() {
		f.logf("groupsync: every kit user is already a principal")
		return
	}
	for round := 1; round <= 5; round++ {
		if out, err := f.compose("", "run", "--rm", "--no-deps", "-T", "nava-groupsync", "--once"); err != nil {
			f.t.Fatalf("nava-groupsync --once: %v\n%s", err, out)
		}
		if done() {
			f.logf("groupsync: one --once cycle (round %d) placed every kit user", round)
			return
		}
	}
	f.t.Fatal("after 5 nava-groupsync --once cycles the kit users are still not principals of their tenants")
}

var (
	formAction    = regexp.MustCompile(`<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`)
	formActionAlt = regexp.MustCompile(`<form[^>]*action="([^"]+)"[^>]*id="kc-form-login"`)
)

// check signs the agent in with PKCE through nava-web, the D1-A1.3 pair and
// the IdP's login form, then checks the organization claim and /me.
func (f *fixture) check(s Spec, ten Tenant) {
	f.signIn(s, ten, ten.AgentUser)
	f.logf("check %s: PASS", s.Name)
}

// signIn signs user (a user of s.Realm with s.Password) in with PKCE through
// nava-web, the D1-A1.3 pair and the IdP's login form, checks the
// organization claim and GET /api/v1/me, and returns the access token.
func (f *fixture) signIn(s Spec, ten Tenant, user string) string {
	c := f.client()
	var final *url.URL
	c.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(req.URL.String(), webRedirect) {
			final = req.URL
			return http.ErrUseLastResponse
		}
		return nil
	}
	verifier := strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id": {"nava-web"}, "response_type": {"code"}, "redirect_uri": {webRedirect},
		"scope":                 {"openid organization:" + ten.OrganizationAlias},
		"kc_idp_hint":           {ten.IdPHint},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	f.logf("check %s: GET %s/realms/nava/protocol/openid-connect/auth client_id=nava-web scope=%q kc_idp_hint=%s code_challenge_method=S256",
		s.Name, f.pinned, q.Get("scope"), ten.IdPHint)
	req, _ := http.NewRequestWithContext(f.t.Context(), http.MethodGet, f.pinned+"/realms/nava/protocol/openid-connect/auth?"+q.Encode(), nil)
	_, login, _ := f.do(c, req)
	m := formAction.FindSubmatch(login)
	if m == nil {
		m = formActionAlt.FindSubmatch(login)
	}
	if m == nil {
		f.t.Fatalf("check %s: no login form from %s: %.400s", s.Name, s.Realm, login)
	}
	action := html.UnescapeString(string(m[1]))
	if !strings.Contains(action, "/realms/"+s.Realm+"/") {
		f.t.Fatalf("check %s: the hint did not broker to %s; login form posts to %s", s.Name, s.Realm, action)
	}
	f.logf("check %s: brokered to %s's login form; signing in as %s", s.Name, s.Realm, user)
	post, _ := http.NewRequestWithContext(f.t.Context(), http.MethodPost, action,
		strings.NewReader(url.Values{"username": {user}, "password": {ten.Password}}.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	_, page, _ := f.do(c, post)
	if final == nil || final.Query().Get("code") == "" {
		f.t.Fatalf("check %s: no code at %s; last page: %.400s", s.Name, webRedirect, page)
	}
	tok := f.token(c, f.pinned, "nava", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {"nava-web"}, "code": {final.Query().Get("code")},
		"redirect_uri": {webRedirect}, "code_verifier": {verifier},
	})
	cl := claims(f.t, tok)
	org, _ := cl["organization"].(map[string]any)
	keys := make([]string, 0, len(org))
	for k := range org {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	f.logf("check %s: token iss=%v azp=%v organization=%v", s.Name, cl["iss"], cl["azp"], keys)
	if len(keys) != 1 || keys[0] != ten.OrganizationAlias {
		f.t.Fatalf("check %s: organization claim %v, want exactly [%s]", s.Name, keys, ten.OrganizationAlias)
	}

	meReq, _ := http.NewRequestWithContext(f.t.Context(), http.MethodGet, f.core+"/api/v1/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+tok)
	code, b, _ := f.do(&http.Client{Timeout: 30 * time.Second}, meReq)
	var me struct {
		TenantID string `json:"tenant_id"`
		IdPAlias string `json:"idp_alias"`
	}
	_ = json.Unmarshal(b, &me)
	f.logf("check %s: GET /api/v1/me -> %d tenant_id=%s idp_alias=%s", s.Name, code, me.TenantID, me.IdPAlias)
	if code != http.StatusOK || me.TenantID != ten.TenantID || me.IdPAlias != ten.IdPHint {
		f.t.Fatalf("check %s: /me = %d %.300s, want 200 for tenant %s via %s", s.Name, code, b, ten.TenantID, ten.IdPHint)
	}
	return tok
}

func claims(t *testing.T, jwt string) map[string]any {
	t.Helper()
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("JWT payload: %v", err)
	}
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("JWT payload: %v", err)
	}
	return c
}
