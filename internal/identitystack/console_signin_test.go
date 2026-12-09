//go:build identitystack

package identitystack

// The realm contract of the browser console (ADR-013 D3): CI-C11 and CI-C12.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/contracttest"
)

func TestConsoleRefreshTokenIsSingleUse(t *testing.T) {
	res := orgPicker(t, newClient(t), baseURL(), "nava", "nava-web", "alice@tenant-a.test", "dev-only-alice", "tenant-a")
	contracttest.RefreshReuseRefused(t, res.Refresh, func(token string) bool {
		code, _ := tokenForm(t, "nava", url.Values{"grant_type": {"refresh_token"}, "client_id": {"nava-web"}, "refresh_token": {token}})
		return code == http.StatusOK
	})
}

func TestConsoleSessionLimitsMatchTheTemplate(t *testing.T) {
	raw, err := os.ReadFile(shippedRealm)
	if err != nil {
		t.Fatal(err)
	}
	code, live := adminRealm(t, "nava", http.MethodGet, "", nil)
	if code != http.StatusOK {
		t.Fatalf("realm: %d %s", code, live)
	}
	for name, b := range map[string][]byte{"template": raw, "running realm": live} {
		var got contracttest.SessionPolicy
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if want := contracttest.ConsoleSessionPolicy(); got != want {
			t.Errorf("CI-C11 %s: session policy = %+v, want %+v", name, got, want)
		}
	}
}

// authorizeError sends one authorization request, without following the
// redirect, and returns its "error" parameter.
func authorizeError(t *testing.T, redirect string) func(string, bool) string {
	return func(client string, challenge bool) string {
		t.Helper()
		q := url.Values{"client_id": {client}, "response_type": {"code"}, "scope": {"openid"}, "redirect_uri": {redirect}}
		if challenge {
			addPKCE(q)
		}
		c := newJarClient(t)
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet,
			baseURL()+"/realms/nava/protocol/openid-connect/auth?"+q.Encode(), nil)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if loc, err := resp.Location(); err == nil {
			return loc.Query().Get("error")
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("authorize %s: HTTP %d and no redirect", client, resp.StatusCode)
		}
		return ""
	}
}

func TestConsoleClientRequiresPKCEAndRefusesThePasswordGrant(t *testing.T) {
	contracttest.PKCERequired(t, "nava-web", authorizeError(t, "http://localhost:18080/callback"))
	code, out := tokenForm(t, "nava", url.Values{
		"grant_type": {"password"}, "client_id": {"nava-web"}, "scope": {"openid"},
		"username": {"alice@tenant-a.test"}, "password": {"dev-only-alice"},
	})
	if code == http.StatusOK || out["error"] != "unauthorized_client" {
		t.Errorf("CI-C12: password grant on nava-web = %d %v, want unauthorized_client", code, out["error"])
	}
}

// removeClient deletes a client this test made.
func removeClient(t *testing.T, clientID string) {
	t.Cleanup(func() {
		for _, c := range hostClientByID(t, clientID) {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+c.ID, nil)
		}
	})
}

func TestHostClientsRequirePKCE(t *testing.T) {
	const redirect = "https://host.example/cb"
	t.Run("created by EnsureHostClient", func(t *testing.T) {
		id := "t1374-new-" + uuid.NewString()[:8]
		removeClient(t, id)
		if err := newDirectory(t, newRegistry(), true, nil).EnsureHostClient(t.Context(), identity.HostClientSpec{
			ClientID: id, DisplayName: "Host", RedirectURIs: []string{redirect},
		}); err != nil {
			t.Fatal(err)
		}
		contracttest.PKCERequired(t, id, authorizeError(t, redirect))
	})
	t.Run("registered earlier, after the realm upgrade step", func(t *testing.T) {
		id, foreign := "t1374-old-"+uuid.NewString()[:8], "t1374-foreign-"+uuid.NewString()[:8]
		for client, attrs := range map[string]map[string]string{id: {"nava.registered": "true"}, foreign: {}} {
			removeClient(t, client)
			if code, b := adminRealm(t, "nava", http.MethodPost, "/clients", map[string]any{
				"clientId": client, "publicClient": true, "standardFlowEnabled": true,
				"redirectUris": []string{redirect}, "attributes": attrs,
			}); code != http.StatusCreated {
				t.Fatalf("create %s: %d %s", client, code, b)
			}
		}
		authorize := authorizeError(t, redirect)
		if e := authorize(id, false); e != "" {
			t.Fatalf("the earlier client already requires PKCE: %s", e)
		}
		runUpgrade(t, "nava")
		contracttest.PKCERequired(t, id, authorize)
		if e := authorize(foreign, false); e != "" {
			t.Errorf("the step changed a client the platform did not register: %s", e)
		}
	})
}
