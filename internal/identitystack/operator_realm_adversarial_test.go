//go:build identitystack

package identitystack

// Adversarial half of CI-12 (ADR-016 D12, TICK-1493): someone who can write to
// the customers' realm (a stolen nava-platform or nava-onboarding secret,
// AR-030) rebuilds the old operator sign-in there. The token is genuine, signed
// by a realm nava-onboard trusts, and carries the operator audience and role.
// Only the issuer tells it apart, and that must be enough.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// navaOperatorShapedToken makes a role, a client and a user in realm nava, with
// the claims the operator sign-in gave there, and returns the user's token.
func navaOperatorShapedToken(t *testing.T) string {
	t.Helper()
	must := func(want int, method, path string, body any) []byte {
		t.Helper()
		code, b := adminRealm(t, "nava", method, path, body)
		if code != want {
			t.Fatalf("%s %s: %d %.300s, want %d", method, path, code, b, want)
		}
		return b
	}
	one := func(path string) string {
		t.Helper()
		var l []struct{ ID string }
		if b := must(http.StatusOK, http.MethodGet, path, nil); json.Unmarshal(b, &l) != nil || len(l) != 1 {
			t.Fatalf("GET %s: want one, got %.300s", path, b)
		}
		return l[0].ID
	}
	suffix := uuid.NewString()[:8]
	user, client, pass := "ci12-forge-"+suffix+"@nava.test", "ci12-forge-"+suffix, "ci12-forge-pass-"+suffix

	must(http.StatusCreated, http.MethodPost, "/roles", map[string]any{"name": "nava-operator"})
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/roles/nava-operator", nil) })
	mapper := func(name, kind string, cfg map[string]string) map[string]any {
		return map[string]any{"name": name, "protocol": "openid-connect", "protocolMapper": kind, "config": cfg}
	}
	must(http.StatusCreated, http.MethodPost, "/clients", map[string]any{
		"clientId": client, "publicClient": true, "standardFlowEnabled": false,
		"directAccessGrantsEnabled": true, "fullScopeAllowed": true,
		"protocolMappers": []map[string]any{
			mapper("aud", "oidc-audience-mapper", map[string]string{
				"included.custom.audience": "nava-operator-api", "access.token.claim": "true",
			}),
			mapper("roles", "oidc-usermodel-realm-role-mapper", map[string]string{
				"claim.name": "realm_access.roles", "multivalued": "true", "jsonType.label": "String", "access.token.claim": "true",
			}),
		},
	})
	cid := one("/clients?clientId=" + client)
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/clients/"+cid, nil) })
	must(http.StatusCreated, http.MethodPost, "/users", map[string]any{
		"username": user, "email": user, "emailVerified": true, "enabled": true, "firstName": "C", "lastName": "I",
		"credentials": []map[string]any{{"type": "password", "value": pass, "temporary": false}},
	})
	uid := one("/users?exact=true&username=" + url.QueryEscape(user))
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/users/"+uid, nil) })
	var role map[string]any
	if err := json.Unmarshal(must(http.StatusOK, http.MethodGet, "/roles/nava-operator", nil), &role); err != nil {
		t.Fatal(err)
	}
	must(http.StatusNoContent, http.MethodPost, "/users/"+uid+"/role-mappings/realm", []map[string]any{role})

	code, out := tokenForm(t, "nava", url.Values{
		"grant_type": {"password"}, "client_id": {client}, "username": {user}, "password": {pass}, "scope": {"openid"},
	})
	if code != http.StatusOK {
		t.Fatalf("control: no token from realm nava: %d %v", code, out)
	}
	tok := out["access_token"].(string)
	// Controls: without both claims a refusal proves nothing about the issuer.
	ra, _ := claims(t, tok)["realm_access"].(map[string]any)
	roles, _ := json.Marshal(ra["roles"])
	if !audHas(t, tok, "nava-operator-api") || !strings.Contains(string(roles), `"nava-operator"`) {
		t.Fatalf("control: the token is not operator-shaped: %v", claims(t, tok))
	}
	return tok
}

// The adapter refuses it on a real Keycloak token (AR-030: the role and the
// audience alone grant nothing).
func TestNavaTokenShapedLikeAnOperatorIsRefusedByTheAdapter(t *testing.T) {
	tok := navaOperatorShapedToken(t)
	if _, err := stackAdapter(t, tok).ResolveOperator(t.Context(), tok); !errors.Is(err, identity.ErrInvalidToken) {
		t.Errorf("ResolveOperator(nava token with the operator audience and role) = %v, want ErrInvalidToken", err)
	}
}

// The running nava-onboard, which trusts both issuers, refuses it too.
func TestNavaTokenShapedLikeAnOperatorIsRefusedByOnboard(t *testing.T) {
	tok := navaOperatorShapedToken(t)
	key, _, domain, email := newOnboarding(t)
	if code, b := onboardPost(t, tok, key, onboardBody(email, domain)); code != http.StatusForbidden && code != http.StatusUnauthorized {
		t.Errorf("nava-onboard answered a nava token with the operator audience and role with %d %.300s, want 401 or 403", code, b)
	}
}

// AR-030's old residual: nava-platform and nava-onboarding hold manage-users in
// realm nava, so a stolen secret could reset an operator's password there. In
// the operators' realm neither account may read or change anything.
func TestNavaServiceAccountsCannotReachTheOperatorsRealm(t *testing.T) {
	call := func(tok, method, path string, body any) int {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(t.Context(), method, baseURL()+"/admin/realms/"+operatorRealm+path, strings.NewReader(string(b)))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		code, _ := do(t, newClient(t), req)
		return code
	}
	// Control: the operator exists where the calls below look.
	if code, b := adminRealm(t, operatorRealm, http.MethodGet, "/users/"+stackOperatorID, nil); code != http.StatusOK {
		t.Fatalf("control: operator %s: %d %.200s", stackOperatorID, code, b)
	}
	for name, tok := range map[string]string{
		"nava-platform":   accountToken(t, runtimeCreds),
		"nava-onboarding": accountToken(t, onboardingCreds),
	} {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/users", nil},
			{http.MethodGet, "/users/" + stackOperatorID + "/credentials", nil},
			{http.MethodPut, "/users/" + stackOperatorID + "/reset-password", map[string]any{"type": "password", "value": operatorPass, "temporary": false}},
			{http.MethodPost, "/users", map[string]any{"username": "ci12-intruder", "enabled": true}},
			{http.MethodPost, "/components", map[string]any{"name": "ci12-key", "providerId": "rsa-generated", "providerType": "org.keycloak.keys.KeyProvider"}},
		} {
			if code := call(tok, c.method, c.path, c.body); code != http.StatusUnauthorized && code != http.StatusForbidden {
				t.Errorf("%s: %s %s in realm %s = %d, want 401 or 403", name, c.method, c.path, operatorRealm, code)
			}
		}
	}
}
