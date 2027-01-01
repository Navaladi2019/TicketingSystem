//go:build identitystack

package identitystack

// ADR-007-A4 A4-15 (TICK-1906; CI-N20, CI-N21): no client hands out a sign-in
// without a redirect address. Device login, CIBA and token exchange are off on
// every client, and a client with one of them on is never adopted. The realm
// files' own setting is checked in realm_test.go, without a container.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

const (
	productionRealm = "../../deploy/keycloak/realm-nava.production.json"
	// Keycloak 26.8.1's words for a client whose switch is off. The text counts:
	// device login answers a wrong secret with the same error code.
	deviceRefusal = "Client is not allowed to initiate OAuth 2.0 Device Authorization Grant. The flow is disabled for the client."
	cibaRefusal   = "Client not allowed OIDC CIBA Grant"
)

func switchSpec() identity.HostClientSpec {
	return identity.HostClientSpec{
		ClientID: "t1906-host-" + uuid.NewString()[:8], DisplayName: "Sample host app",
		RedirectURIs: []string{"https://host.example/cb"}, WebOrigins: []string{"https://host.example"},
	}
}

// registerHostClient creates spec's client through the registration route with
// the host-client settings, and extra on top of the attributes.
func registerHostClient(t *testing.T, spec identity.HostClientSpec, extra map[string]string) {
	t.Helper()
	attributes := map[string]string{"pkce.code.challenge.method": "S256", "nava.registered": "true"}
	maps.Copy(attributes, extra)
	removeHostClient(t, spec.ClientID)
	if code := registerAs(t, accountToken(t, onboardingCreds), map[string]any{
		"clientId": spec.ClientID, "name": spec.DisplayName, "enabled": true, "publicClient": true, "standardFlowEnabled": true,
		"redirectUris": spec.RedirectURIs, "webOrigins": spec.WebOrigins, "attributes": attributes,
		"defaultClientScopes":  []string{"basic", "nava-idp", "nava-api-audience"},
		"optionalClientScopes": []string{"organization"},
	}); code != http.StatusCreated {
		t.Fatalf("setup: registration = %d, want 201", code)
	}
}

func removeHostClient(t *testing.T, clientID string) {
	t.Helper()
	t.Cleanup(func() {
		for _, c := range hostClientByID(t, clientID) {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+c.ID, nil)
		}
	})
}

// clientState is everything the admin API says of a client, list order aside.
func clientState(t *testing.T, clientID string) string {
	t.Helper()
	fields := map[string]string{}
	for k, v := range clientNamed(t, "nava", clientID) {
		fields[k] = canon(v)
	}
	return fmt.Sprint(fields)
}

// CI-N20.
func TestEnsureHostClientNeverAdoptsAClientWithASignInSwitchOn(t *testing.T) {
	d := newDirectory(t, newRegistry(), true, nil)
	for _, on := range signInSwitches {
		t.Run(on, func(t *testing.T) {
			spec := switchSpec()
			registerHostClient(t, spec, map[string]string{on: "true"})
			if got := hostClientByID(t, spec.ClientID)[0].Attributes[on]; got != "true" {
				t.Fatalf("setup: Keycloak stored %s = %q, want true", on, got)
			}
			before := clientState(t, spec.ClientID)
			if err := d.EnsureHostClient(t.Context(), spec); !errors.Is(err, identity.ErrClientConflict) {
				t.Errorf("EnsureHostClient = %v, want ErrClientConflict", err)
			}
			if after := clientState(t, spec.ClientID); after != before {
				t.Errorf("the client changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
	// The control: a client from before this change has none of the three.
	t.Run("all absent is adopted", func(t *testing.T) {
		spec := switchSpec()
		registerHostClient(t, spec, nil)
		stored := hostClientByID(t, spec.ClientID)[0].Attributes
		for _, s := range signInSwitches {
			if v, ok := stored[s]; ok {
				t.Fatalf("setup: Keycloak stored %s = %q, want it absent", s, v)
			}
		}
		if err := d.EnsureHostClient(t.Context(), spec); err != nil {
			t.Errorf("EnsureHostClient = %v, want the client adopted", err)
		}
	})
}

// CI-N20 through the API: nava-onboard's own route, Keycloak and database.
func TestRegisteringAClientWithASignInSwitchOnIs409(t *testing.T) {
	for _, on := range signInSwitches {
		t.Run(on, func(t *testing.T) {
			spec := switchSpec()
			registerHostClient(t, spec, map[string]string{on: "true"})
			before := clientState(t, spec.ClientID)

			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, operatorWebRedirect()+"api/v1/operator/embedding-clients",
				jsonBody(map[string]any{
					"client_id": spec.ClientID, "display_name": spec.DisplayName, "kind": "browser",
					"redirect_uris": spec.RedirectURIs, "web_origins": spec.WebOrigins,
				}))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+operatorToken(t))
			req.Header.Set("Idempotency-Key", uuid.NewString())
			req.Header.Set("Content-Type", "application/json")
			status, b := do(t, newClient(t), req)
			var p struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(b, &p)
			if status != http.StatusConflict || p.Code != "embedding_client_exists" {
				t.Errorf("register = %d %.300s, want 409 embedding_client_exists", status, b)
			}
			// platform-entry: none (a read)
			if n := psqlSuper(t, fmt.Sprintf("SELECT count(*) FROM embedding_client_registry WHERE client_id = '%s'", spec.ClientID)); n != "0" {
				t.Errorf("registry rows = %s, want 0", n)
			}
			if after := clientState(t, spec.ClientID); after != before {
				t.Errorf("the client changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

// CI-N21, the setting, on a client our code has just created.
func TestANewHostClientHasEverySignInSwitchOff(t *testing.T) {
	spec := switchSpec()
	removeHostClient(t, spec.ClientID)
	if err := newDirectory(t, newRegistry(), true, nil).EnsureHostClient(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	for _, p := range signInSwitchProblems("Keycloak", []any{clientNamed(t, "nava", spec.ClientID)}) {
		t.Error(p)
	}
}

type oauthAnswer struct {
	status             int
	Error, Description string
	raw                string
}

func (a oauthAnswer) String() string { return fmt.Sprintf("%d %.300s", a.status, a.raw) }

func postOIDC(t *testing.T, realm, path string, form url.Values) oauthAnswer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		baseURL()+"/realms/"+realm+"/protocol/openid-connect"+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, b := do(t, newClient(t), req)
	var e struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(b, &e)
	return oauthAnswer{status: status, Error: e.Error, Description: e.Description, raw: string(b)}
}

// noRedirectSignIns starts device login (with and without PKCE) and CIBA as
// client c, with the requests of the ADR-007-A4 spike
// (rfc-061-device-login-all-clients-spike.md), and returns the answers that
// are not the refusal the switch gives. secret is a confidential client's.
func noRedirectSignIns(t *testing.T, realm string, c map[string]any, secret string) []string {
	t.Helper()
	id := c["clientId"].(string)
	form := func() url.Values { return url.Values{"client_id": {id}, "scope": {"openid"}} }
	device, pkce, ciba := form(), form(), form()
	addPKCE(pkce)
	ciba.Set("login_hint", "alice@tenant-a.test")

	// A bearer-only or disabled client can't sign in at all, so Keycloak
	// refuses it before it reads the switch.
	cannotSignIn := c["bearerOnly"] == true || c["enabled"] != true
	if c["publicClient"] != true && !cannotSignIn {
		for _, f := range []url.Values{device, pkce, ciba} {
			f.Set("client_secret", secret)
		}
	}

	var problems []string
	for _, r := range []struct {
		name, path, code, text string
		form                   url.Values
	}{
		{"device login", "/auth/device", "unauthorized_client", deviceRefusal, device},
		{"device login with PKCE", "/auth/device", "unauthorized_client", deviceRefusal, pkce},
		{"CIBA", "/ext/ciba/auth", "invalid_grant", cibaRefusal, ciba},
	} {
		a := postOIDC(t, realm, r.path, r.form)
		if cannotSignIn {
			t.Logf("%s can't sign in at all; %s: %s", id, r.name, a)
			if a.status < 400 || a.status >= 500 || a.Error == "" {
				problems = append(problems, fmt.Sprintf("%s: %s = %s, want a refusal", id, r.name, a))
			}
			continue
		}
		if a.Error != r.code || a.Description != r.text {
			problems = append(problems, fmt.Sprintf("%s: %s = %s, want %s %s", id, r.name, a, r.code, r.text))
		}
	}
	return problems
}

func secretOf(t *testing.T, realm string, c map[string]any) string {
	t.Helper()
	if c["publicClient"] == true || c["bearerOnly"] == true {
		return ""
	}
	var secret struct{ Value string }
	mustAdmin(t, realm, http.MethodGet, "/clients/"+c["id"].(string)+"/client-secret", nil, &secret)
	return secret.Value
}

// CI-N21, the behaviour: every client the running Keycloak lists, its own
// included, so a client added later is covered here as it is.
func TestNoClientStartsASignInWithoutARedirect(t *testing.T) {
	const prod = "t1906-prod"
	importRealmAs(t, prod, productionRealm)
	// The production file refuses plain HTTP, which this test speaks.
	setRealm(t, prod, map[string]any{"sslRequired": "none"})

	for file, realm := range map[string]string{"development": "nava", "production": prod} {
		t.Run(file, func(t *testing.T) {
			var clients []map[string]any
			mustAdmin(t, realm, http.MethodGet, "/clients", nil, &clients)
			seen := map[string]bool{}
			for _, c := range clients {
				seen[c["clientId"].(string)] = true
				for _, p := range noRedirectSignIns(t, realm, c, secretOf(t, realm, c)) {
					t.Error(p)
				}
			}
			for _, id := range []string{"nava-web", "nava-api", "nava-platform", "nava-groupsync", "nava-onboarding", "account", "admin-cli", "broker"} {
				if !seen[id] {
					t.Errorf("client %s was not in the list", id)
				}
			}
		})
	}

	// The controls: with a switch on, or a wrong secret, the same requests are
	// reported.
	problems := func(t *testing.T, id, secret string) string {
		t.Helper()
		c := clientNamed(t, prod, id)
		if secret == "" {
			secret = secretOf(t, prod, c)
		}
		return strings.Join(noRedirectSignIns(t, prod, c, secret), "\n")
	}
	t.Run("device login on is found", func(t *testing.T) {
		addClient(t, prod, "t1906-device", map[string]any{"attributes": map[string]string{signInSwitches[0]: "true"}})
		if p := problems(t, "t1906-device", ""); !strings.Contains(p, `"device_code"`) || strings.Contains(p, "CIBA =") {
			t.Errorf("problems = %q, want a device code and nothing on CIBA", p)
		}
	})
	t.Run("CIBA on is found", func(t *testing.T) {
		addClient(t, prod, "t1906-ciba", map[string]any{"publicClient": false, "attributes": map[string]string{signInSwitches[1]: "true"}})
		if p := problems(t, "t1906-ciba", ""); !strings.Contains(p, "CIBA =") || strings.Contains(p, "device login") {
			t.Errorf("problems = %q, want CIBA alone", p)
		}
	})
	t.Run("a wrong secret is no refusal", func(t *testing.T) {
		p := problems(t, "nava-platform", "not-the-secret")
		for _, want := range []string{"device login =", "device login with PKCE =", "CIBA ="} {
			if !strings.Contains(p, want) {
				t.Errorf("problems = %q, want %q in it", p, want)
			}
		}
	})
}
