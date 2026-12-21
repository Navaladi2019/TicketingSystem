//go:build identitystack

package identitystack

// Attacks on ADR-016 D11/D12 (TICK-1498): the operator web client's session,
// and tools/realm-upgrade --add-operator-web on a live operators' realm.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// A refresh token works once, as nava-web's does, and no offline token, which
// would outlive the session limits, is given.
func TestOperatorWebRefreshIsSingleUseAndNeverOffline(t *testing.T) {
	user, pass := newOperatorRealmUser(t, true)
	code, verifier := operatorWebSignIn(t, newJarClient(t), user, pass, totpNow(operatorTOTPSecret, time.Now()))
	status, out := exchangeOperatorWebCode(t, code, verifier)
	if status != http.StatusOK {
		t.Fatalf("control: exchange: %d %v", status, out)
	}
	first, _ := out["refresh_token"].(string)
	refresh := func() (int, map[string]any) {
		return tokenForm(t, operatorRealm, url.Values{"grant_type": {"refresh_token"}, "client_id": {operatorWebClient}, "refresh_token": {first}})
	}
	if status, out := refresh(); status != http.StatusOK {
		t.Fatalf("control: first refresh: %d %v", status, out)
	}
	if status, _ := refresh(); status == http.StatusOK {
		t.Error("a used refresh token was accepted again")
	}

	q := url.Values{"client_id": {operatorWebClient}, "response_type": {"code"}, "scope": {"openid offline_access"}, "redirect_uri": {operatorWebRedirect()}}
	addPKCE(q)
	c := newJarClient(t)
	var refused string
	c.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		refused = r.URL.Query().Get("error")
		return http.ErrUseLastResponse
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL()+"/realms/"+operatorRealm+"/protocol/openid-connect/auth?"+q.Encode(), nil)
	do(t, c, req)
	if refused != "invalid_scope" {
		t.Errorf("offline_access: error = %q, want invalid_scope", refused)
	}
}

// An existing nava-operator-web that skips the one-time code must stop the
// upgrade. Reporting success leaves a live realm where a password is enough.
func TestRealmUpgradeRefusesAnUnsafeOperatorWebClient(t *testing.T) {
	const realm = "nava-operators-unsafe"
	preS65OperatorsRealm(t, realm)
	if code, b := adminRealm(t, realm, http.MethodPost, "/clients", map[string]any{
		"clientId": operatorWebClient, "publicClient": true, "standardFlowEnabled": true,
		"directAccessGrantsEnabled": true, "fullScopeAllowed": false, "redirectUris": []string{"*"},
		"defaultClientScopes": []string{"basic", "roles", "nava-operator-audience"},
	}); code != http.StatusCreated {
		t.Fatalf("control: create the client: %d %s", code, b)
	}
	out, err := runUpgradeWith(t, "nava", []string{"--add-operator-web"}, "OPERATORS_REALM="+realm)
	if err != nil {
		return
	}
	t.Errorf("realm-upgrade accepted a client with no PKCE, a wildcard redirect and the default flow:\n%s", out)

	// What it left behind: an operator with no code yet, and only a password.
	const user, pass = "unsafe-op@nava.test", "unsafe-op-password-1"
	if code, b := adminRealm(t, realm, http.MethodPost, "/users", map[string]any{
		"username": user, "email": user, "firstName": "A", "lastName": "B", "enabled": true, "emailVerified": true,
		"credentials": []map[string]any{{"type": "password", "value": pass, "temporary": false}},
	}); code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", user, code, b)
	}
	var us []struct{ ID string }
	_, b := adminRealm(t, realm, http.MethodGet, "/users?exact=true&username="+url.QueryEscape(user), nil)
	if json.Unmarshal(b, &us) != nil || len(us) != 1 {
		t.Fatalf("find %s: %s", user, b)
	}
	var role map[string]any
	if _, b = adminRealm(t, realm, http.MethodGet, "/roles/nava-operator", nil); json.Unmarshal(b, &role) != nil {
		t.Fatalf("role: %s", b)
	}
	adminRealm(t, realm, http.MethodPost, "/users/"+us[0].ID+"/role-mappings/realm", []map[string]any{role})
	status, tok := tokenForm(t, realm, url.Values{"grant_type": {"password"}, "client_id": {operatorWebClient}, "username": {user}, "password": {pass}})
	if status == http.StatusOK {
		cl := claims(t, tok["access_token"].(string))
		t.Errorf("a password alone then gave an operator token: aud=%v realm_access=%v", cl["aud"], cl["realm_access"])
	}
}

// Leaving out OPERATORS_REALM_FILE on a production realm (sslRequired "all")
// must not give its client the development file's http://localhost addresses.
func TestRealmUpgradeKeepsDevelopmentAddressesOutOfProduction(t *testing.T) {
	const realm = "nava-operators-prodlike"
	preS65OperatorsRealm(t, realm)
	if code, b := adminRealm(t, realm, http.MethodPut, "", map[string]any{"sslRequired": "all"}); code != http.StatusNoContent {
		t.Fatalf("control: sslRequired: %d %s", code, b)
	}
	out, _ := runUpgradeWith(t, "nava", []string{"--add-operator-web"}, "OPERATORS_REALM="+realm)
	_, b := adminRealm(t, realm, http.MethodGet, "/clients?clientId="+operatorWebClient, nil)
	if strings.Contains(string(b), `"http://`) {
		t.Errorf("a production realm's client accepts plain-http localhost addresses:\n%s", out)
	}
}
