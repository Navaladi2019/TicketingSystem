//go:build identitystack && ci5

package identitystack

// ADR-007-A1 (TICK-852, PLAN-008 P8-35): how Keycloak 26.8.1 answers an
// embedding client's organization:<alias> request, pinned so an upgrade that
// changes it goes red. D1-A1.4 (a)-(c), D1-A1.5, D1-A1.6; tests CI-E14a-d,
// the E14 invariant and CI-E15. S1b (docs/adr/ADR-007/spikes/
// s1b-hinted-wrong-alias.md) measured each answer; these tests hold it.
//
// They check Keycloak's behaviour, not the D1-A1.3 derivation, so they use
// the seed fixtures (tenant-a, tenant-b, idp-tenant-b). The attacker is a
// tenant-B user who asks for tenant-a's organization: no token may name an
// org they are not a member of (the E14 invariant, asserted on every token
// below), and no token may resolve to tenant A.
//
// TestE14 needs the platform database scripts/ci/identity-attacks.sh starts
// (Resolve runs as nava_app through pgstore, as in TestCI5), hence the ci5
// tag. It builds its own environment so CI-E15 can bind idp-tenant-b to
// tenant B without touching TestCI5's "idp not bound" case (CI-5.09).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

const e14Redirect = "http://localhost:9/cb"

// e14Client registers an embedding-shape client, as the operator route
// (TICK-814) will: public, PKCE S256, organization optional, not default.
// It is the S1b s1b-host shape. Deleted after the test.
func e14Client(t *testing.T) string {
	t.Helper()
	id := "e14-host-" + uuid.NewString()[:8]
	code, b := adminRealm(t, "nava", http.MethodPost, "/clients", map[string]any{
		"clientId": id, "enabled": true, "publicClient": true, "standardFlowEnabled": true,
		"directAccessGrantsEnabled": false, "implicitFlowEnabled": false, "redirectUris": []string{e14Redirect},
		"attributes":           map[string]string{"pkce.code.challenge.method": "S256"},
		"defaultClientScopes":  []string{"basic", "nava-idp", "nava-api-audience"},
		"optionalClientScopes": []string{"organization"},
	})
	if code != http.StatusCreated {
		t.Fatalf("register embedding client %s: %d %s", id, code, b)
	}
	_, b = adminRealm(t, "nava", http.MethodGet, "/clients?clientId="+url.QueryEscape(id), nil)
	var cs []struct{ ID string }
	if json.Unmarshal(b, &cs) != nil || len(cs) != 1 {
		t.Fatalf("look up embedding client %s: %s", id, b)
	}
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/clients/"+cs[0].ID, nil) })
	return id
}

// e14Flow is where one authorization request ended.
type e14Flow struct {
	Code, Err string // code and error of the redirect to e14Redirect
	Status    int    // last HTTP status
	Page      string // last page when the flow never reached e14Redirect
	Token     string // the access token the code was exchanged for
}

// authorize runs the authorization-code flow with PKCE on c (a fresh client
// has no SSO session; a reused one has). It signs in only on an IdP realm's
// form (idp-tenant-*), never on realm nava's: a nava form is a result.
func authorize(t *testing.T, c *http.Client, client, scope, hint, user, pass string) e14Flow {
	t.Helper()
	var final *url.URL
	c.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(req.URL.String(), e14Redirect) {
			final = req.URL
			return http.ErrUseLastResponse
		}
		return nil
	}
	vb := make([]byte, 32)
	_, _ = rand.Read(vb)
	verifier := base64.RawURLEncoding.EncodeToString(vb)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id": {client}, "response_type": {"code"}, "scope": {scope}, "redirect_uri": {e14Redirect},
		"state": {uuid.NewString()}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	if hint != "" {
		q.Set("kc_idp_hint", hint)
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet,
		baseURL()+"/realms/nava/protocol/openid-connect/auth?"+q.Encode(), nil)
	status, page := do(t, c, req)
	if final == nil {
		m := formAction.FindSubmatch(page)
		if m == nil {
			m = formActionAlt.FindSubmatch(page)
		}
		if m == nil || !strings.Contains(html.UnescapeString(string(m[1])), "/realms/idp-tenant-") {
			return e14Flow{Status: status, Page: string(page)}
		}
		post, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, html.UnescapeString(string(m[1])),
			strings.NewReader(url.Values{"username": {user}, "password": {pass}}.Encode()))
		post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		status, page = do(t, c, post)
	}
	if final == nil {
		return e14Flow{Status: status, Page: string(page)}
	}
	f := e14Flow{Code: final.Query().Get("code"), Err: final.Query().Get("error"), Status: http.StatusFound}
	if f.Code == "" {
		return f
	}
	st, out := tokenForm(t, "nava", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {client}, "code": {f.Code},
		"redirect_uri": {e14Redirect}, "code_verifier": {verifier},
	})
	if st != http.StatusOK {
		t.Fatalf("code exchange for %s: %d %v", client, st, out)
	}
	f.Token, _ = out["access_token"].(string)
	return f
}

// memberOrgs are the organizations a realm-nava user is a member of.
func memberOrgs(t *testing.T, kcUser string) []orgRef {
	t.Helper()
	code, b := adminRealm(t, "nava", http.MethodGet, "/organizations/members/"+kcUser+"/organizations", nil)
	var orgs []orgRef
	if code != http.StatusOK || json.Unmarshal(b, &orgs) != nil {
		t.Fatalf("organizations of %s: %d %s", kcUser, code, b)
	}
	return orgs
}

func aliases(orgs []orgRef) []string {
	var out []string
	for _, o := range orgs {
		out = append(out, o.Alias)
	}
	slices.Sort(out)
	return out
}

// assertE14Invariant is the E14 invariant: tok's organization claim names
// no org its subject is not a member of, by the admin API, now.
func assertE14Invariant(t *testing.T, label, tok string) {
	t.Helper()
	sub, _ := claims(t, tok)["sub"].(string)
	if sub == "" {
		t.Fatalf("%s: the token has no sub", label)
	}
	bad, err := nonMemberOrgs(tok, memberOrgs(t, sub))
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if len(bad) > 0 {
		t.Errorf("E14 invariant broken, %s: the token names %v, organizations user %s is not a member of", label, bad, sub)
	}
}

// wantClaimless fails unless tok has no organization claim and Resolve
// refuses it with tenant_unresolved (401): D1-A1.4 (b), D1-A1.6.
func wantClaimless(t *testing.T, e *ci5Env, label, tok string) {
	t.Helper()
	if org, has := claims(t, tok)["organization"]; has {
		t.Errorf("%s: organization claim %v, want none", label, org)
	}
	if p, err := e.resolver.Resolve(t.Context(), tok); !errors.Is(err, identity.ErrTenantUnresolved) {
		t.Errorf("%s: Resolve = %+v, %v; want tenant_unresolved", label, p, err)
	}
}

// e14IdPUser creates a user of tenant B's IdP with an in-domain address, so
// a first brokered sign-in joins tenant-b (the org linked to idp-tenant-b).
func e14IdPUser(t *testing.T, prefix string) (user, pass string) {
	t.Helper()
	user = prefix + "-" + uuid.NewString()[:8] + "@tenant-b.test"
	pass = "dev-only-" + prefix
	seedIdPUser(t, "idp-tenant-b", user, user, pass)
	return user, pass
}

func TestE14(t *testing.T) {
	e := newCI5Env(t)
	host := e14Client(t)

	// The existing tenant-B user: an IdP user brokered in once with the
	// right alias, which is also the SSO session the "with SSO" cases reuse.
	// The control shows the client shape works: right alias, one claim.
	bUser, bPass := e14IdPUser(t, "e14-b")
	sso := newClient(t)
	control := authorize(t, sso, host, "openid organization:tenant-b", "idp-tenant-b", bUser, bPass)
	if control.Token == "" {
		t.Fatalf("control: the right alias with the hint gave no token: %+v", control)
	}
	if ids := orgIDs(t, control.Token); !slices.Equal(ids, []string{e.orgB}) {
		t.Fatalf("control: organization = %s, want tenant-b only", describeOrgs(ids))
	}
	assertE14Invariant(t, "control", control.Token)
	bKC, _ := claims(t, control.Token)["sub"].(string)
	if got := aliases(memberOrgs(t, bKC)); !slices.Equal(got, []string{"tenant-b"}) {
		t.Fatalf("control: the tenant-B user is a member of %v, want [tenant-b]", got)
	}

	t.Run("CI-E14a no hint, organization:tenant-a: the realm sign-in form, no code", func(t *testing.T) {
		for name, c := range map[string]*http.Client{"without SSO": newClient(t), "with SSO": sso} {
			f := authorize(t, c, host, "openid organization:tenant-a", "", bUser, bPass)
			if f.Token != "" {
				assertE14Invariant(t, "E14a "+name, f.Token)
				wantNotTenant(t, e, f.Token, tenantA)
			}
			if f.Code != "" || f.Token != "" {
				t.Errorf("E14a %s: a code was issued (D1-A1.4 a: the sign-in form, no code)", name)
				continue
			}
			// UX check, apart from the invariant: realm nava's form.
			if f.Status != http.StatusOK || !strings.Contains(f.Page, `id="kc-form-login"`) || strings.Contains(f.Page, "/realms/idp-tenant-") {
				t.Errorf("E14a %s: want realm nava's sign-in form, got %d error=%q %.400s", name, f.Status, f.Err, f.Page)
			}
		}
	})

	t.Run("CI-E14b hint idp-tenant-b, organization:tenant-a: code, claimless, 401", func(t *testing.T) {
		for _, client := range []string{host, "nava-web"} {
			f := authorize(t, newClient(t), client, "openid organization:tenant-a", "idp-tenant-b", bUser, bPass)
			if f.Token == "" {
				t.Errorf("E14b %s: no token (D1-A1.4 b: a code is issued): %+v", client, f)
				continue
			}
			assertE14Invariant(t, "E14b "+client, f.Token)
			wantClaimless(t, e, "E14b "+client, f.Token)
			wantNotTenant(t, e, f.Token, tenantA)
		}
		// With the SSO session: whatever Keycloak answers, the invariant holds.
		if f := authorize(t, sso, host, "openid organization:tenant-a", "idp-tenant-b", bUser, bPass); f.Token != "" {
			assertE14Invariant(t, "E14b with SSO", f.Token)
			wantNotTenant(t, e, f.Token, tenantA)
		}
	})

	t.Run("CI-E14c organization:no-such-org: invalid_scope, no code", func(t *testing.T) {
		for _, hint := range []string{"", "idp-tenant-b"} {
			f := authorize(t, newClient(t), host, "openid organization:no-such-org", hint, bUser, bPass)
			if f.Token != "" {
				assertE14Invariant(t, "E14c hint="+hint, f.Token)
			}
			if f.Code != "" || f.Err != "invalid_scope" {
				t.Errorf("E14c hint=%q: code=%q error=%q status=%d, want a redirect with error=invalid_scope and no code (D1-A1.4 c)",
					hint, f.Code, f.Err, f.Status)
			}
		}
	})

	t.Run("CI-E14d fresh user, first sign-in via idp-tenant-b with organization:tenant-a", func(t *testing.T) {
		user, pass := e14IdPUser(t, "e14-fresh")
		f := authorize(t, newClient(t), host, "openid organization:tenant-a", "idp-tenant-b", user, pass)
		if f.Token == "" {
			t.Fatalf("E14d: no token for the first brokered sign-in (S1b: a code is issued): %+v", f)
		}
		assertE14Invariant(t, "E14d", f.Token)
		wantClaimless(t, e, "E14d", f.Token)
		kc, _ := claims(t, f.Token)["sub"].(string)
		switch got := aliases(memberOrgs(t, kc)); {
		case slices.Contains(got, "tenant-a"):
			t.Errorf("E14d: isolation break: the first sign-in made the tenant-B user a member of %v", got)
		case len(got) == 0:
			t.Errorf("E14d: the user is in no organization after the first sign-in. Keycloak behaviour changed: re-open RR-A1-5")
		case !slices.Equal(got, []string{"tenant-b"}):
			t.Errorf("E14d: memberships %v, want [tenant-b] only", got)
		}
	})

	t.Run("CI-E15 two-org user: organization:tenant-b resolves B, bare organization fails closed", func(t *testing.T) {
		// Tenant B binds idp-tenant-b here (TestCI5 leaves it unbound for
		// CI-5.09), so the chosen path can resolve.
		mustExec(t, e.super, "UPDATE tenant_identity_binding SET idp_aliases = '{idp-tenant-b}' WHERE tenant_id = $1", tenantB)

		// A realm-nava user in both organizations and tenant B's subtree,
		// linked to an idp-tenant-b user: its next brokered sign-in is its
		// first, and finds the link (no first-broker-login).
		kc, _, _ := ci5User(t, "e15-two", []string{e.orgA, e.orgB}, []string{"/t/" + tenantB.String()})
		idpUser, idpPass := e14IdPUser(t, "e15-two")
		_, b := adminRealm(t, "idp-tenant-b", http.MethodGet, "/users?exact=true&username="+url.QueryEscape(idpUser), nil)
		var us []struct{ ID string }
		if json.Unmarshal(b, &us) != nil || len(us) != 1 {
			t.Fatalf("setup: look up %s in idp-tenant-b: %s", idpUser, b)
		}
		if code, b := adminRealm(t, "nava", http.MethodPost, "/users/"+kc+"/federated-identity/idp-tenant-b", map[string]any{
			"identityProvider": "idp-tenant-b", "userId": us[0].ID, "userName": idpUser,
		}); code != http.StatusNoContent && code != http.StatusCreated {
			t.Fatalf("setup: link the user to idp-tenant-b: %d %s", code, b)
		}
		if got := aliases(memberOrgs(t, kc)); !slices.Equal(got, []string{"tenant-a", "tenant-b"}) {
			t.Fatalf("setup: memberships %v, want [tenant-a tenant-b]", got)
		}
		e.sync(t)

		f := authorize(t, newClient(t), host, "openid organization:tenant-b", "idp-tenant-b", idpUser, idpPass)
		if f.Token == "" {
			t.Fatalf("E15: the chosen path (hint + organization:tenant-b) gave no token: %+v", f)
		}
		assertE14Invariant(t, "E15 organization:tenant-b", f.Token)
		if sub, _ := claims(t, f.Token)["sub"].(string); sub != kc {
			t.Fatalf("E15: the brokered sign-in is user %s, want the linked user %s", sub, kc)
		}
		if ids := orgIDs(t, f.Token); !slices.Equal(ids, []string{e.orgB}) {
			t.Errorf("E15: organization = %s, want exactly tenant-b", describeOrgs(ids))
		}
		p, err := e.resolver.Resolve(t.Context(), f.Token)
		if err != nil || p.TenantID != tenantB || p.PrincipalID != e.principalID(t, tenantB, kc) {
			t.Errorf("E15: Resolve = %+v, %v; want tenant B's principal", p, err)
		}

		// D1-A1.6 backstop: bare organization from a two-org user.
		bare := authorize(t, newClient(t), host, "openid organization", "idp-tenant-b", idpUser, idpPass)
		if bare.Token == "" {
			t.Fatalf("E15 bare organization: no token (code=%q error=%q status=%d); D1-A1.6 expects a claimless token: %.400s",
				bare.Code, bare.Err, bare.Status, bare.Page)
		}
		assertE14Invariant(t, "E15 bare organization", bare.Token)
		wantClaimless(t, e, "E15 bare organization", bare.Token)
	})
}
