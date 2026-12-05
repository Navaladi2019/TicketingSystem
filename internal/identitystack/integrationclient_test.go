//go:build identitystack

package identitystack

// TICK-822 (S24 P8-17; ADR-007 D4, D13): the integration client the operator
// route creates and binds, against Keycloak 26.8.1 with the onboarding and
// runtime accounts the route runs as.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

func TestEnsureIntegrationClientAgainstKeycloak(t *testing.T) {
	d := newDirectory(t, newRegistry(), true, nil)
	spec := identity.IntegrationClientSpec{ClientID: "t822-backend-" + uuid.NewString()[:8], DisplayName: "Sample backend"}
	t.Cleanup(func() {
		for _, c := range hostClientByID(t, spec.ClientID) {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+c.ID, nil)
		}
	})

	// Create: the registration service accepts a confidential client with a
	// service account, and returns the secret once.
	ic, err := d.EnsureIntegrationClient(t.Context(), spec)
	if err != nil {
		t.Fatalf("create = %v", err)
	}
	if ic.Secret == "" || ic.ServiceAccountUserID == "" {
		t.Fatalf("create = %+v, want a secret and a service account", ic)
	}
	cs := hostClientByID(t, spec.ClientID)
	if len(cs) != 1 || cs[0].PublicClient || !cs[0].ServiceAccounts || cs[0].DirectAccess || cs[0].Implicit || cs[0].Attributes["nava.registered"] != "true" {
		t.Fatalf("client = %+v, want confidential, service account, no direct grants, marked", cs)
	}
	if !slices.Contains(cs[0].DefaultClientScopes, "organization") || !slices.Contains(cs[0].DefaultClientScopes, "nava-api-audience") {
		t.Errorf("default scopes = %v, want organization and the API audience", cs[0].DefaultClientScopes)
	}

	// Adopt: a replay finds the marked client, returns no secret and the same
	// service account.
	again, err := d.EnsureIntegrationClient(t.Context(), spec)
	if err != nil {
		t.Fatalf("adopt = %v", err)
	}
	if again.Secret != "" || again.ServiceAccountUserID != ic.ServiceAccountUserID {
		t.Errorf("adopt = %+v, want no secret and service account %s", again, ic.ServiceAccountUserID)
	}
	if n := len(hostClientByID(t, spec.ClientID)); n != 1 {
		t.Errorf("clients after replay = %d, want 1", n)
	}
}

// An unmarked client under the clientId, or a browser client, is never adopted.
func TestEnsureIntegrationClientNeverAdoptsAnUnmarkedOrBrowserClient(t *testing.T) {
	d := newDirectory(t, newRegistry(), true, nil)
	id := "t822-foreign-" + uuid.NewString()[:8]
	code, b := adminRealm(t, "nava", http.MethodPost, "/clients", map[string]any{
		"clientId": id, "enabled": true, "publicClient": false, "serviceAccountsEnabled": true,
		"defaultClientScopes": []string{"basic", "nava-idp", "nava-api-audience", "organization"},
	})
	if code != http.StatusCreated {
		t.Fatalf("setup: %d %s", code, b)
	}
	t.Cleanup(func() {
		for _, c := range hostClientByID(t, id) {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+c.ID, nil)
		}
	})
	if _, err := d.EnsureIntegrationClient(t.Context(), identity.IntegrationClientSpec{ClientID: id, DisplayName: "x"}); !errors.Is(err, identity.ErrClientConflict) {
		t.Errorf("unmarked = %v, want ErrClientConflict", err)
	}
	host := identity.HostClientSpec{ClientID: "t822-browser-" + uuid.NewString()[:8], DisplayName: "x",
		RedirectURIs: []string{"https://host.example/cb"}, WebOrigins: []string{"https://host.example"}}
	t.Cleanup(func() {
		for _, c := range hostClientByID(t, host.ClientID) {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+c.ID, nil)
		}
	})
	if err := d.EnsureHostClient(t.Context(), host); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnsureIntegrationClient(t.Context(), identity.IntegrationClientSpec{ClientID: host.ClientID, DisplayName: "x"}); !errors.Is(err, identity.ErrClientConflict) {
		t.Errorf("browser client = %v, want ErrClientConflict", err)
	}
}

func TestIntegrationClientBindingAgainstKeycloak(t *testing.T) {
	d := newDirectory(t, newRegistry(), true, nil)
	spec := identity.IntegrationClientSpec{ClientID: "t822-bind-" + uuid.NewString()[:8], DisplayName: "Sample backend"}
	t.Cleanup(func() {
		for _, c := range hostClientByID(t, spec.ClientID) {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+c.ID, nil)
		}
	})
	ic, err := d.EnsureIntegrationClient(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}

	// TenantOrgID: an exact alias search, ErrNotFound for a tenant with none.
	tenant := uuid.New()
	alias := "t-" + tenant.String()
	if code, b := adminRealm(t, "nava", http.MethodPost, "/organizations", map[string]any{
		"name": alias, "alias": alias, "enabled": true, "domains": []map[string]any{{"name": alias + ".invalid", "verified": false}},
	}); code != http.StatusCreated {
		t.Fatalf("create organization: %d %s", code, b)
	}
	want := orgID(t, masterToken(t), alias)
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/organizations/"+want, nil) })
	got, err := d.TenantOrgID(t.Context(), tenant)
	if err != nil || got != want {
		t.Fatalf("TenantOrgID = %q, %v, want %q", got, err, want)
	}
	if _, err := d.TenantOrgID(t.Context(), uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("unknown tenant = %v, want ErrNotFound", err)
	}

	// TenantGroupIDs: a group of the tenant resolves; the root, another
	// tenant's group and a missing group are ErrNotFound.
	adminPath := "/t/" + tenantA.String() + "/admins"
	ids, err := d.TenantGroupIDs(t.Context(), tenantA, []string{adminPath})
	if err != nil || len(ids) != 1 || ids[0] != kcGroupID(t, adminPath) {
		t.Fatalf("TenantGroupIDs = %v, %v", ids, err)
	}
	for name, p := range map[string]string{
		"root": "/t/" + tenantA.String(), "other tenant": "/t/" + tenantB.String() + "/admins", "missing": "/t/" + tenantA.String() + "/nope", "dotdot": "/t/" + tenantA.String() + "/../" + tenantB.String(),
	} {
		if _, err := d.TenantGroupIDs(t.Context(), tenantA, []string{p}); !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("%s = %v, want ErrNotFound", name, err)
		}
	}

	// Bind twice: the second org add is a 409 in Keycloak and still success.
	for i := range 2 {
		if err := d.BindServiceAccount(t.Context(), ic.ServiceAccountUserID, want, ids); err != nil {
			t.Fatalf("bind %d = %v", i+1, err)
		}
	}
	orgs := userOrgs(t, ic.ServiceAccountUserID)
	if len(orgs) != 1 || orgs[0] != want {
		t.Errorf("organizations = %v, want only %s", orgs, want)
	}
	if foreign, err := d.HasForeignMembership(t.Context(), tenantA, want, ic.ServiceAccountUserID); err != nil || foreign {
		t.Errorf("own org and group: foreign = %v, %v, want false", foreign, err)
	}

	// Foreign membership: another organization, then another tenant's group.
	other := ci5Org(t)
	if code, b := adminRealm(t, "nava", http.MethodPost, "/organizations/"+other+"/members", ic.ServiceAccountUserID); code != http.StatusCreated {
		t.Fatalf("add to other org: %d %s", code, b)
	}
	if foreign, err := d.HasForeignMembership(t.Context(), tenantA, want, ic.ServiceAccountUserID); err != nil || !foreign {
		t.Errorf("other organization: foreign = %v, %v, want true", foreign, err)
	}
	adminRealm(t, "nava", http.MethodDelete, "/organizations/"+other+"/members/"+ic.ServiceAccountUserID, nil)
	if code, b := adminRealm(t, "nava", http.MethodPut, "/users/"+ic.ServiceAccountUserID+"/groups/"+kcGroupID(t, "/t/"+tenantB.String()+"/admins"), nil); code != http.StatusNoContent {
		t.Fatalf("add to other tenant's group: %d %s", code, b)
	}
	if foreign, err := d.HasForeignMembership(t.Context(), tenantA, want, ic.ServiceAccountUserID); err != nil || !foreign {
		t.Errorf("other tenant's group: foreign = %v, %v, want true", foreign, err)
	}
}

func userOrgs(t *testing.T, userID string) []string {
	t.Helper()
	code, b := adminRealm(t, "nava", http.MethodGet, "/organizations/members/"+url.PathEscape(userID)+"/organizations", nil)
	if code != http.StatusOK {
		t.Fatalf("user organizations: %d %s", code, b)
	}
	var orgs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(b, &orgs); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(orgs))
	for _, o := range orgs {
		ids = append(ids, o.ID)
	}
	return ids
}
