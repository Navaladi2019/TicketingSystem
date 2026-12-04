//go:build identitystack

package identitystack

// TICK-814 (S23 P8-09; ADR-007 D1, D13; A1 D1-A1.1): the host-app client the
// operator route creates, against Keycloak 26.8.1 with the onboarding account
// the route runs as. The shape is the one S1 and S1b proved.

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

type kcHostClient struct {
	ID                   string
	ClientID             string
	PublicClient         bool
	DirectAccess         bool `json:"directAccessGrantsEnabled"`
	Implicit             bool `json:"implicitFlowEnabled"`
	ServiceAccounts      bool `json:"serviceAccountsEnabled"`
	RedirectURIs         []string
	WebOrigins           []string
	Attributes           map[string]string
	DefaultClientScopes  []string
	OptionalClientScopes []string
}

func hostClientByID(t *testing.T, clientID string) []kcHostClient {
	t.Helper()
	_, b := adminRealm(t, "nava", http.MethodGet, "/clients?clientId="+url.QueryEscape(clientID), nil)
	var cs []kcHostClient
	if err := json.Unmarshal(b, &cs); err != nil {
		t.Fatalf("clients %s: %s", clientID, b)
	}
	return cs
}

func TestEnsureHostClientAgainstKeycloak(t *testing.T) {
	d := newDirectory(t, newRegistry(), true, nil)
	spec := identity.HostClientSpec{
		ClientID: "t814-host-" + uuid.NewString()[:8], DisplayName: "Sample host app",
		RedirectURIs: []string{"https://host.example/cb"}, WebOrigins: []string{"https://host.example"},
		RegistrationHash: "hash-1",
	}
	t.Cleanup(func() {
		for _, c := range hostClientByID(t, spec.ClientID) {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+c.ID, nil)
		}
	})

	got, err := d.EnsureHostClient(t.Context(), spec)
	if err != nil || got != "hash-1" {
		t.Fatalf("create = %q, %v", got, err)
	}
	cs := hostClientByID(t, spec.ClientID)
	if len(cs) != 1 {
		t.Fatalf("clients = %d, want 1", len(cs))
	}
	c := cs[0]
	if !c.PublicClient || c.DirectAccess || c.Implicit || c.ServiceAccounts ||
		c.Attributes["pkce.code.challenge.method"] != "S256" || c.Attributes["nava.registered"] != "true" {
		t.Errorf("client = %+v, want public, PKCE S256, marked, no direct grants", c)
	}
	// organization is optional, never default (A1 D1-A1.1): the host asks for
	// organization:<alias>.
	if !slices.Contains(c.OptionalClientScopes, "organization") || slices.Contains(c.DefaultClientScopes, "organization") ||
		!slices.Contains(c.DefaultClientScopes, "nava-api-audience") || !slices.Contains(c.DefaultClientScopes, "nava-idp") {
		t.Errorf("scopes default %v optional %v", c.DefaultClientScopes, c.OptionalClientScopes)
	}

	// A replay adopts it: still one client.
	if got, err := d.EnsureHostClient(t.Context(), spec); err != nil || got != "hash-1" {
		t.Errorf("replay = %q, %v", got, err)
	}
	if n := len(hostClientByID(t, spec.ClientID)); n != 1 {
		t.Errorf("clients after replay = %d, want 1", n)
	}
	// Another configuration for the same clientId is a conflict, untouched.
	other := spec
	other.RedirectURIs = []string{"https://other.example/cb"}
	if _, err := d.EnsureHostClient(t.Context(), other); !errors.Is(err, identity.ErrClientConflict) {
		t.Errorf("other config = %v, want ErrClientConflict", err)
	}
	if after := hostClientByID(t, spec.ClientID); len(after) != 1 || !slices.Equal(after[0].RedirectURIs, spec.RedirectURIs) {
		t.Errorf("the client changed: %+v", after)
	}
}

// A client Keycloak already holds under the clientId, with no platform marker,
// is never adopted, whatever its configuration.
func TestEnsureHostClientNeverAdoptsAnUnmarkedKeycloakClient(t *testing.T) {
	d := newDirectory(t, newRegistry(), true, nil)
	id := "t814-foreign-" + uuid.NewString()[:8]
	code, b := adminRealm(t, "nava", http.MethodPost, "/clients", map[string]any{
		"clientId": id, "enabled": true, "publicClient": true, "standardFlowEnabled": true,
		"redirectUris": []string{"https://host.example/cb"}, "webOrigins": []string{"https://host.example"},
		"attributes":           map[string]string{"pkce.code.challenge.method": "S256"},
		"defaultClientScopes":  []string{"basic", "nava-idp", "nava-api-audience"},
		"optionalClientScopes": []string{"organization"},
	})
	if code != http.StatusCreated {
		t.Fatalf("setup: %d %s", code, b)
	}
	t.Cleanup(func() {
		for _, c := range hostClientByID(t, id) {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+c.ID, nil)
		}
	})
	_, err := d.EnsureHostClient(t.Context(), identity.HostClientSpec{
		ClientID: id, DisplayName: "x", RedirectURIs: []string{"https://host.example/cb"},
		WebOrigins: []string{"https://host.example"}, RegistrationHash: "h",
	})
	if !errors.Is(err, identity.ErrClientConflict) {
		t.Fatalf("err = %v, want ErrClientConflict", err)
	}
	if cs := hostClientByID(t, id); len(cs) != 1 || cs[0].Attributes["nava.registered"] != "" {
		t.Errorf("the foreign client changed: %+v", cs)
	}
}
