//go:build identitystack

package identitystack

// ADR-007-A3 A3-11, the handover check (TICK-1899): tools/realm-upgrade
// --show-staff-sign-in prints what Keycloak has now for one tenant's staff
// sign-in server, and only reads.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
)

const (
	showStaffSignIn = "--show-staff-sign-in"
	idpSecret       = "idp-secret-never-shown"
)

// staffSignInTenant makes a tenant's provider, organization and admins group.
func staffSignInTenant(t *testing.T, realm, provider string, config map[string]string) uuid.UUID {
	t.Helper()
	tenant := uuid.New()
	mustAdmin(t, realm, http.MethodPost, "/identity-provider/instances", map[string]any{
		"alias": keycloak.TenantIdPAlias(tenant), "providerId": provider, "enabled": true, "config": config,
	}, nil)
	org := "t-" + tenant.String()
	mustAdmin(t, realm, http.MethodPost, "/organizations", map[string]any{
		"name": org, "alias": org, "enabled": true,
		"domains": []map[string]any{{"name": "b-" + org + ".test"}, {"name": "a-" + org + ".test"}},
	}, nil)
	var top []struct{ ID, Name string }
	mustAdmin(t, realm, http.MethodGet, "/groups?search=t&exact=true", nil, &top)
	if len(top) == 0 {
		mustAdmin(t, realm, http.MethodPost, "/groups", map[string]any{"name": "t"}, nil)
	}
	parent := "/t"
	for _, name := range []string{tenant.String(), "admins"} {
		var g struct{ ID string }
		mustAdmin(t, realm, http.MethodGet, "/group-by-path"+parent, nil, &g)
		mustAdmin(t, realm, http.MethodPost, "/groups/"+g.ID+"/children", map[string]any{"name": name}, nil)
		parent += "/" + name
	}
	return tenant
}

func addTenantAdmin(t *testing.T, realm string, tenant uuid.UUID, user map[string]any) {
	t.Helper()
	body := map[string]any{"username": "u-" + uuid.NewString()[:8], "groups": []string{"/t/" + tenant.String() + "/admins"}}
	maps.Copy(body, user)
	mustAdmin(t, realm, http.MethodPost, "/users", body, nil)
}

// showSignIn returns the output's lines.
func showSignIn(t *testing.T, realm string, tenant uuid.UUID) []string {
	t.Helper()
	out, err := runUpgradeWith(t, realm, []string{showStaffSignIn, tenant.String()})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, idpSecret) || strings.Contains(out, "clientSecret =") || strings.Contains(out, "*****") {
		t.Errorf("the client secret is in the output:\n%s", out)
	}
	return strings.Split(strings.TrimSpace(strings.ReplaceAll(out, "\r", "")), "\n")
}

// wantSection wants exactly these lines, in this order, below the heading.
func wantSection(t *testing.T, lines []string, heading string, want ...string) {
	t.Helper()
	at := slices.Index(lines, heading)
	if at < 0 {
		t.Errorf("no line %q in\n%s", heading, strings.Join(lines, "\n"))
		return
	}
	var got []string
	for _, l := range lines[at+1:] {
		if !strings.HasPrefix(l, "  ") {
			break
		}
		got = append(got, strings.TrimSpace(l))
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s\ngot  %s\nwant %s", heading, strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

// fingerprintOf returns the printed fingerprint, checked against the one the
// Go function gives for what Keycloak holds.
func fingerprintOf(t *testing.T, realm string, tenant uuid.UUID, lines []string) string {
	t.Helper()
	var idp struct{ Config map[string]string }
	mustAdmin(t, realm, http.MethodGet, "/identity-provider/instances/"+keycloak.TenantIdPAlias(tenant), nil, &idp)
	got, ok := strings.CutPrefix(lines[len(lines)-1], "Fingerprint of the settings (SHA-256): ")
	if want := keycloak.IdPSettingsFingerprint(idp.Config); !ok || got != want {
		t.Errorf("last line = %q, want the fingerprint %s", lines[len(lines)-1], want)
	}
	return got
}

const (
	mustMatchHeading = "Settings that must match the customer's own system:"
	otherHeading     = "Other settings:"
	domainsHeading   = "Email domains:"
	adminsHeading    = "Administrators:"
)

func TestShowStaffSignInOIDC(t *testing.T) {
	const realm = "ssi-oidc"
	importRealmAs(t, realm, shippedRealm)
	tenant := staffSignInTenant(t, realm, "oidc", map[string]string{
		"clientId": "nava", "clientSecret": idpSecret, "authorizationUrl": "https://login.example/auth",
		"tokenUrl": "https://login.example/token", "jwksUrl": "https://login.example/jwks", "useJwksUrl": "true",
		"defaultScope": "openid email", "syncMode": "IMPORT",
	})
	alias, org := keycloak.TenantIdPAlias(tenant), "t-"+tenant.String()
	wantSection(t, showSignIn(t, realm, tenant), adminsHeading, "(none)")
	addTenantAdmin(t, realm, tenant, map[string]any{"enabled": true, "email": "zoe@customer.test", "firstName": "Zoë", "lastName": "One"})
	addTenantAdmin(t, realm, tenant, map[string]any{"enabled": false, "email": "amy@customer.test", "firstName": "Amy", "lastName": "Two"})

	lines := showSignIn(t, realm, tenant)
	if want := "Identity provider " + alias + ", type oidc"; lines[0] != want {
		t.Errorf("first line = %q, want %q", lines[0], want)
	}
	wantSection(t, lines, mustMatchHeading,
		`authorizationUrl = "https://login.example/auth"`, `clientId = "nava"`, `issuer = (empty)`, `jwksUrl = "https://login.example/jwks"`,
		`logoutUrl = (empty)`, `metadataDescriptorUrl = (empty)`, `tokenUrl = "https://login.example/token"`, `userInfoUrl = (empty)`)
	wantSection(t, lines, otherHeading, `defaultScope = "openid email"`, `syncMode = "IMPORT"`, `useJwksUrl = "true"`)
	wantSection(t, lines, domainsHeading, `"a-`+org+`.test"`, `"b-`+org+`.test"`)
	wantSection(t, lines, adminsHeading, `"Amy Two", "amy@customer.test", disabled`, `"Zoë One", "zoe@customer.test", enabled`)
	before := fingerprintOf(t, realm, tenant, lines)

	wantOnlyReads(t, realm, []string{showStaffSignIn, tenant.String()}, []string{
		"/identity-provider/instances", "/organizations?briefRepresentation=false", "/groups", "/users",
		"/group-by-path/t/" + tenant.String() + "/admins",
	})

	// Only the token address changes, to a look-alike with a Cyrillic letter.
	var idp map[string]any
	mustAdmin(t, realm, http.MethodGet, "/identity-provider/instances/"+alias, nil, &idp)
	// Keycloak wants the secret again with a new address.
	maps.Copy(idp["config"].(map[string]any), map[string]any{"tokenUrl": "https://l\u043egin.example/token", "clientSecret": idpSecret})
	mustAdmin(t, realm, http.MethodPut, "/identity-provider/instances/"+alias, idp, nil)
	lines = showSignIn(t, realm, tenant)
	if want := `  tokenUrl = "https://l\u043egin.example/token"`; !slices.Contains(lines, want) {
		t.Errorf("no line %q in\n%s", want, strings.Join(lines, "\n"))
	}
	if after := fingerprintOf(t, realm, tenant, lines); after == before {
		t.Errorf("the fingerprint stayed %s after tokenUrl changed", after)
	}
}

// newCert returns a certificate as Keycloak stores it, and its fingerprint.
func newCert(t *testing.T) (text, fingerprint string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	var hex []string
	for _, b := range sha256.Sum256(der) {
		hex = append(hex, fmt.Sprintf("%02X", b))
	}
	return base64.StdEncoding.EncodeToString(der), strings.Join(hex, ":")
}

func TestShowStaffSignInSAML(t *testing.T) {
	const realm = "ssi-saml"
	importRealmAs(t, realm, shippedRealm)
	one, oneSum := newCert(t)
	two, twoSum := newCert(t)
	tenant := staffSignInTenant(t, realm, "saml", map[string]string{
		"entityId": "https://login.example/saml", "singleSignOnServiceUrl": "https://login.example/sso",
		"signingCertificate": one + "," + two, "validateSignature": "true",
	})
	lines := showSignIn(t, realm, tenant)
	if want := "Identity provider " + keycloak.TenantIdPAlias(tenant) + ", type saml"; lines[0] != want {
		t.Errorf("first line = %q, want %q", lines[0], want)
	}
	wantSection(t, lines, mustMatchHeading,
		`entityId = "https://login.example/saml"`, `idpEntityId = (empty)`, `metadataDescriptorUrl = (empty)`, `principalAttribute = (empty)`, `principalType = (empty)`,
		`signingCertificate 1 = SHA-256 `+oneSum, `signingCertificate 2 = SHA-256 `+twoSum,
		`singleLogoutServiceUrl = (empty)`, `singleSignOnServiceUrl = "https://login.example/sso"`)
	wantSection(t, lines, otherHeading, `validateSignature = "true"`)
	if all := strings.Join(lines, "\n"); strings.Contains(all, one) || strings.Contains(all, two) {
		t.Errorf("a certificate's text is in the output:\n%s", all)
	}
	fingerprintOf(t, realm, tenant, lines)

	// Without idpEntityId Keycloak doesn't check who issued a SAML answer, so
	// it must be compared, never listed under the other settings.
	tenant = staffSignInTenant(t, realm, "saml", map[string]string{
		"entityId": "https://login.example/saml", "idpEntityId": "https://idp.customer.example/metadata",
		"singleSignOnServiceUrl": "https://login.example/sso", "signingCertificate": one, "validateSignature": "true",
	})
	lines = showSignIn(t, realm, tenant)
	wantSection(t, lines, mustMatchHeading,
		`entityId = "https://login.example/saml"`, `idpEntityId = "https://idp.customer.example/metadata"`,
		`metadataDescriptorUrl = (empty)`, `principalAttribute = (empty)`, `principalType = (empty)`, `signingCertificate 1 = SHA-256 `+oneSum,
		`singleLogoutServiceUrl = (empty)`, `singleSignOnServiceUrl = "https://login.example/sso"`)
	wantSection(t, lines, otherHeading, `validateSignature = "true"`)
	fingerprintOf(t, realm, tenant, lines)
}

func TestShowStaffSignInFailsWhenItCannotRead(t *testing.T) {
	const realm = "ssi-unread"
	importRealmAs(t, realm, shippedRealm)
	tenant := staffSignInTenant(t, realm, "oidc", map[string]string{
		"clientId": "nava", "clientSecret": idpSecret, "authorizationUrl": "https://login.example/auth", "tokenUrl": "https://login.example/token",
	})
	never := []string{"login.example", idpSecret, "Fingerprint of"}
	args := []string{showStaffSignIn, tenant.String()}
	t.Run("unknown tenant", func(t *testing.T) {
		wantUnread(t, realm, []string{showStaffSignIn, uuid.NewString()}, never)
	})
	t.Run("wrong password", func(t *testing.T) { wantUnread(t, realm, args, never, "KEYCLOAK_ADMIN_PASSWORD=wrong") })

	admin := "/admin/realms/" + realm
	var g struct{ ID string }
	mustAdmin(t, realm, http.MethodGet, "/group-by-path/t/"+tenant.String()+"/admins", nil, &g)
	idpPath := admin + "/identity-provider/instances/" + keycloak.TenantIdPAlias(tenant)
	idp := func(provider string, config map[string]string) string {
		b, _ := json.Marshal(map[string]any{"alias": keycloak.TenantIdPAlias(tenant), "providerId": provider, "config": config})
		return string(b)
	}
	for name, a := range map[string]struct {
		path string
		code int
		body string
	}{
		"provider refused":       {idpPath, http.StatusForbidden, `{}`},
		"provider not JSON":      {idpPath, http.StatusOK, `x ` + idpSecret},
		"no settings":            {idpPath, http.StatusOK, `{"alias":"` + keycloak.TenantIdPAlias(tenant) + `","providerId":"oidc"}`},
		"another type":           {idpPath, http.StatusOK, idp("google", map[string]string{"clientId": "x"})},
		"no certificate":         {idpPath, http.StatusOK, idp("saml", map[string]string{"signingCertificate": "AAAA"})},
		"organizations refused":  {admin + "/organizations", http.StatusForbidden, `{}`},
		"no organization":        {admin + "/organizations", http.StatusOK, `[]`},
		"group refused":          {admin + "/group-by-path/t/" + tenant.String() + "/admins", http.StatusForbidden, `{}`},
		"members refused":        {admin + "/groups/" + g.ID + "/members", http.StatusForbidden, `{}`},
		"a member without state": {admin + "/groups/" + g.ID + "/members", http.StatusOK, `[{"email":"x@login.example"}]`},
	} {
		t.Run(name, func(t *testing.T) {
			var asked bool
			proxy := keycloakProxy(t, func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != a.path {
					return false
				}
				asked = true
				w.WriteHeader(a.code)
				_, _ = w.Write([]byte(a.body))
				return true
			})
			wantUnread(t, realm, args, never, "KEYCLOAK_URL="+proxy)
			if !asked {
				t.Errorf("control: %s was never read", a.path)
			}
		})
	}
}

func TestShowStaffSignInArguments(t *testing.T) {
	id := uuid.NewString()
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no tenant":              {[]string{showStaffSignIn}, "needs a tenant id"},
		"an option as tenant":    {[]string{showStaffSignIn, "--remove-operators"}, "nothing was changed"},
		"no tenant id":           {[]string{showStaffSignIn, "../clients"}, "needs a tenant id"},
		"two tenants":            {[]string{showStaffSignIn, id, uuid.NewString()}, "unknown option"},
		"with another option":    {[]string{showStaffSignIn, id, "--remove-operators"}, "runs alone, nothing was changed"},
		"after another option":   {[]string{"--add-operator-web", showStaffSignIn, id}, "runs alone, nothing was changed"},
		"beside the other check": {[]string{checkIntegrationClients, showStaffSignIn, id}, "runs alone, nothing was changed"},
	} {
		t.Run(name, func(t *testing.T) {
			asked := false
			proxy := keycloakProxy(t, func(http.ResponseWriter, *http.Request) bool { asked = true; return false })
			out, err := runUpgradeWith(t, "ssi-no-such-realm", c.args, "KEYCLOAK_URL="+proxy)
			if err == nil || !strings.Contains(out, c.want) || asked {
				t.Errorf("%v (asked Keycloak: %v), want a refusal with %q:\n%s", err, asked, c.want, out)
			}
		})
	}
}
