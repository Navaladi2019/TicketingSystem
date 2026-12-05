//go:build identitystack && ci5

package identitystack

// TICK-821 (S24, PLAN-008 P8-16, ADR-007 D4) against the compose Keycloak and
// a real PostgreSQL (the CI-5 environment): a host backend's confidential
// client, registered as an integration client in embedding_client_registry,
// authenticates with client_credentials; its service-account user is a
// member of one organization and placed in that tenant's root group (spike
// S2's provisioning step). One real group sync records it as a
// kind = integration principal with known, empty links, and the production
// resolver, unchanged, resolves its token to that tenant. A second tenant
// (organization or group) refuses it on the next sync and the next token.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// hostBackend registers a confidential client with only the service-account
// grant and the default scopes spike S2 proved (basic, roles, organization,
// nava-api-audience), as the operator route (TICK-822) will. It returns the
// clientId, its secret and the service-account user's id; the client, and
// with it the user, are deleted after the test.
func hostBackend(t *testing.T) (clientID, secret, saUser string) {
	t.Helper()
	clientID = "tick821-host-" + uuid.NewString()[:8]
	code, b := adminRealm(t, "nava", http.MethodPost, "/clients", map[string]any{
		"clientId": clientID, "protocol": "openid-connect", "enabled": true,
		"publicClient": false, "serviceAccountsEnabled": true, "clientAuthenticatorType": "client-secret",
		"standardFlowEnabled": false, "implicitFlowEnabled": false, "directAccessGrantsEnabled": false,
		"fullScopeAllowed":     false,
		"defaultClientScopes":  []string{"basic", "roles", "organization", "nava-api-audience"},
		"optionalClientScopes": []string{},
	})
	if code != http.StatusCreated {
		t.Fatalf("register host backend %s: %d %s", clientID, code, b)
	}
	_, b = adminRealm(t, "nava", http.MethodGet, "/clients?clientId="+url.QueryEscape(clientID), nil)
	var cs []struct{ ID string }
	if json.Unmarshal(b, &cs) != nil || len(cs) != 1 {
		t.Fatalf("look up host backend %s: %s", clientID, b)
	}
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/clients/"+cs[0].ID, nil) })
	var sec struct{ Value string }
	if code, b := adminRealm(t, "nava", http.MethodGet, "/clients/"+cs[0].ID+"/client-secret", nil); code != http.StatusOK || json.Unmarshal(b, &sec) != nil || sec.Value == "" {
		t.Fatalf("read the host backend's secret: %d", code)
	}
	var sa struct{ ID string }
	if code, b := adminRealm(t, "nava", http.MethodGet, "/clients/"+cs[0].ID+"/service-account-user", nil); code != http.StatusOK || json.Unmarshal(b, &sa) != nil || sa.ID == "" {
		t.Fatalf("read the service-account user: %d %s", code, b)
	}
	return clientID, sec.Value, sa.ID
}

func TestIntegrationPrincipalSync(t *testing.T) {
	e := newCI5Env(t)
	rootA, rootB := "/t/"+tenantA.String(), "/t/"+tenantB.String()
	clientID, secret, sa := hostBackend(t)
	// The operator route (TICK-822) records the client in the registry after
	// Keycloak created it; sync confirms the service account against it.
	mustExec(t, e.super, `INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by)
		VALUES ($1, $1, 'integration', 'tick-821-test')`, clientID)
	token := func(scope string) string {
		t.Helper()
		form := url.Values{"grant_type": {"client_credentials"}, "client_id": {clientID}, "client_secret": {secret}}
		if scope != "" {
			form.Set("scope", scope)
		}
		return mustToken(t, form)
	}
	group := func(method, path string) {
		t.Helper()
		if code, b := adminRealm(t, "nava", method, "/users/"+sa+"/groups/"+kcGroupID(t, path), nil); code != http.StatusNoContent {
			t.Fatalf("%s service account in %s: %d %s", method, path, code, b)
		}
	}
	// What a later step would leave behind in the shared realm.
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/users/"+sa+"/groups/"+kcGroupID(t, rootB), nil) })

	// Provisioning (spike S2): one organization and that tenant's root group.
	addOrgMember(t, e.orgA, sa)
	group(http.MethodPut, rootA)
	e.sync(t)

	var kind, links string
	var email *string
	if err := e.super.QueryRow(t.Context(), `SELECT kind, federated_links::text, email FROM principals
		WHERE tenant_id = $1 AND keycloak_user_id = $2 AND enabled AND deleted_at IS NULL`, tenantA, sa).Scan(&kind, &links, &email); err != nil {
		t.Fatalf("the service account's principal in tenant A: %v", err)
	}
	if kind != identity.PrincipalKindIntegration || links != "[]" || email != nil {
		t.Fatalf("principal kind=%q federated_links=%s email=%v, want integration, [], NULL", kind, links, email)
	}
	p, err := e.resolver.Resolve(t.Context(), token(""))
	if err != nil {
		t.Fatalf("Resolve the service-account token: %v", err)
	}
	if p.TenantID != tenantA || p.PrincipalID != e.principalID(t, tenantA, sa) || p.ClientID != clientID {
		t.Fatalf("Resolve = %+v, want tenant A, the integration principal, azp %s", p, clientID)
	}

	// A second organization: the next sync tombstones the principal and the
	// next token is refused (Keycloak also leaves the organization claim out).
	addOrgMember(t, e.orgB, sa)
	e.sync(t)
	var n int
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM principals WHERE keycloak_user_id = $1
		AND deleted_at IS NULL`, sa).Scan(&n); err != nil || n != 0 {
		t.Fatalf("live principals of a two-organization service account = %d (%v), want 0", n, err)
	}
	if _, err := e.resolver.Resolve(t.Context(), token("")); !errors.Is(err, identity.ErrTenantUnresolved) {
		t.Fatalf("two organizations: Resolve err = %v, want ErrTenantUnresolved (401)", err)
	}
	if _, err := e.resolver.Resolve(t.Context(), token("organization:tenant-a")); !errors.Is(err, identity.ErrTenantUnresolved) {
		t.Fatalf("two organizations, organization:tenant-a: Resolve err = %v, want ErrTenantUnresolved (401)", err)
	}

	// Back to one organization: the same principal is revived.
	if code, b := adminRealm(t, "nava", http.MethodDelete, "/organizations/"+e.orgB+"/members/"+sa, nil); code != http.StatusNoContent {
		t.Fatalf("remove the service account from tenant-b: %d %s", code, b)
	}
	e.sync(t)
	if p, err := e.resolver.Resolve(t.Context(), token("")); err != nil || p.TenantID != tenantA {
		t.Fatalf("one organization again: Resolve = %+v, %v, want tenant A", p, err)
	}

	// Spike S2 finding 3: the group placement is what keeps tenant B closed.
	// A service account also placed in tenant B's root group is refused in
	// both tenants, whatever organization it asks for.
	group(http.MethodPut, rootB)
	e.sync(t)
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM principals WHERE keycloak_user_id = $1
		AND deleted_at IS NULL`, sa).Scan(&n); err != nil || n != 0 {
		t.Fatalf("live principals of a service account in two tenants' groups = %d (%v), want 0", n, err)
	}
	for _, scope := range []string{"", "organization:tenant-a"} {
		if _, err := e.resolver.Resolve(t.Context(), token(scope)); !errors.Is(err, identity.ErrTenantUnresolved) {
			t.Fatalf("two tenants' groups, scope %q: Resolve err = %v, want ErrTenantUnresolved (401)", scope, err)
		}
	}
}
