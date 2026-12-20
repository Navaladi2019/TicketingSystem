//go:build identitystack

package identitystack

// CI-12, command part, on the real stack (ADR-016 D12, TICK-1493): an operator
// token needs the password and the one-time code, in the operators' realm
// only, and each realm's tokens are useless at the other realm's service.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOperatorSignInNeedsTheCode(t *testing.T) {
	good := totpNow(operatorTOTPSecret, time.Now())
	wrong := "000000"
	if wrong == good {
		wrong = "000001"
	}
	// Refused cases use throwaway users: two failures within a second start
	// Keycloak's quick lock, and the shared development operator must stay usable.
	for name, mk := range map[string]func(user, pass string) url.Values{
		"no code":                 func(u, p string) url.Values { f := operatorForm(u, p, ""); f.Del("totp"); return f },
		"wrong code":              func(u, p string) url.Values { return operatorForm(u, p, wrong) },
		"wrong password":          func(u, p string) url.Values { return operatorForm(u, p+"x", good) },
		"no password, right code": func(u, _ string) url.Values { return operatorForm(u, "", good) },
	} {
		t.Run(name, func(t *testing.T) {
			user, pass := newOperatorRealmUser(t, true)
			if code, out := tokenForm(t, operatorRealm, mk(user, pass)); code == http.StatusOK {
				t.Errorf("%s: got a token: %v", name, out["access_token"] != nil)
			}
		})
	}
	t.Run("nava credentials", func(t *testing.T) {
		if code, _ := tokenForm(t, operatorRealm, operatorForm("alice@tenant-a.test", "dev-only-alice", good)); code == http.StatusOK {
			t.Error("a customers' realm user got an operator token")
		}
	})
	// The same sign-in at the customers' realm finds no such client.
	if code, _ := tokenForm(t, "nava", devOperatorForm()); code == http.StatusOK {
		t.Error("realm nava issued a token through nava-operator-cli")
	}
	if code, _ := tokenForm(t, operatorRealm, devOperatorForm()); code != http.StatusOK {
		t.Errorf("the right password and code were refused: %d", code)
	}
}

// newOperatorRealmUser makes a user in the operators' realm for the test, with
// a known password and the dev code secret, and removes it after the test, so
// the development operator is never locked. withRole gives nava-operator.
func newOperatorRealmUser(t *testing.T, withRole bool) (name, pass string) {
	t.Helper()
	name = "ci12-" + uuid.NewString()[:8] + "@nava.test"
	pass = "ci12-pass-" + uuid.NewString()[:8]
	cred := []map[string]any{
		{"type": "password", "value": pass, "temporary": false},
		{"type": "otp", "secretData": `{"value":"` + operatorTOTPSecret + `"}`,
			"credentialData": `{"subType":"totp","digits":6,"period":30,"algorithm":"HmacSHA1"}`},
	}
	// A first and last name are needed, or sign-in answers "Account is not
	// fully set up"; realmRoles is ignored on create, so the role is mapped next.
	rep := map[string]any{"username": name, "email": name, "firstName": "Ci", "lastName": "Twelve", "enabled": true, "emailVerified": true, "credentials": cred}
	if code, b := adminRealm(t, operatorRealm, http.MethodPost, "/users", rep); code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", name, code, b)
	}
	if withRole {
		mapOperatorRole(t, name)
	}
	t.Cleanup(func() {
		_, b := adminRealm(t, operatorRealm, http.MethodGet, "/users?exact=true&username="+url.QueryEscape(name), nil)
		var us []struct{ ID string }
		if json.Unmarshal(b, &us) == nil && len(us) == 1 {
			adminRealm(t, operatorRealm, http.MethodDelete, "/users/"+us[0].ID, nil)
		}
	})
	return name, pass
}

// mapOperatorRole gives the user the realm role nava-operator.
func mapOperatorRole(t *testing.T, user string) {
	t.Helper()
	_, b := adminRealm(t, operatorRealm, http.MethodGet, "/users?exact=true&username="+url.QueryEscape(user), nil)
	var us []struct{ ID string }
	if json.Unmarshal(b, &us) != nil || len(us) != 1 {
		t.Fatalf("find %s: %s", user, b)
	}
	_, rb := adminRealm(t, operatorRealm, http.MethodGet, "/roles/nava-operator", nil)
	var role map[string]any
	if json.Unmarshal(rb, &role) != nil {
		t.Fatalf("role nava-operator: %s", rb)
	}
	if code, b := adminRealm(t, operatorRealm, http.MethodPost, "/users/"+us[0].ID+"/role-mappings/realm", []map[string]any{role}); code != http.StatusNoContent {
		t.Fatalf("map the role to %s: %d %s", user, code, b)
	}
}

func TestOperatorWithoutRoleOrCodeAndLockout(t *testing.T) {
	good := func() string { return totpNow(operatorTOTPSecret, time.Now()) }
	// Password and a valid code, but no nava-operator role.
	noRole, pw := newOperatorRealmUser(t, false)
	if code, _ := tokenForm(t, operatorRealm, operatorForm(noRole, pw, good())); code == http.StatusOK {
		t.Error("a user without nava-operator got an operator token")
	}
	// The role and the password, but no code set up for the user.
	noCode := "ci12-nocode-" + uuid.NewString()[:8] + "@nava.test"
	if code, b := adminRealm(t, operatorRealm, http.MethodPost, "/users", map[string]any{
		"username": noCode, "email": noCode, "firstName": "Ci", "lastName": "Twelve", "enabled": true, "emailVerified": true,
		"credentials": []map[string]any{{"type": "password", "value": "ci12-nocode-pw", "temporary": false}},
	}); code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", noCode, code, b)
	}
	mapOperatorRole(t, noCode)
	t.Cleanup(func() {
		_, b := adminRealm(t, operatorRealm, http.MethodGet, "/users?exact=true&username="+url.QueryEscape(noCode), nil)
		var us []struct{ ID string }
		if json.Unmarshal(b, &us) == nil && len(us) == 1 {
			adminRealm(t, operatorRealm, http.MethodDelete, "/users/"+us[0].ID, nil)
		}
	})
	if code, out := tokenForm(t, operatorRealm, operatorForm(noCode, "ci12-nocode-pw", good())); code == http.StatusOK {
		t.Errorf("a user with no code set up got a token: %v", out["access_token"] != nil)
	}

	// Repeated wrong codes lock the account: the right code is then refused.
	locked, lpw := newOperatorRealmUser(t, true)
	if code, out := tokenForm(t, operatorRealm, operatorForm(locked, lpw, good())); code != http.StatusOK {
		t.Fatalf("control: the new operator was refused: %d %v", code, out)
	}
	for range 8 {
		tokenForm(t, operatorRealm, operatorForm(locked, lpw, "000000"))
	}
	if code, _ := tokenForm(t, operatorRealm, operatorForm(locked, lpw, good())); code == http.StatusOK {
		t.Error("the account was not locked after repeated wrong codes")
	}
}

// Neither realm trusts the other's tokens at the other's service: an operator
// token at nava-core is refused, a tenant token at nava-onboard is 403.
func TestEachRealmsTokenIsRefusedAtTheOtherService(t *testing.T) {
	op := operatorRealmToken(t)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, coreURL()+"/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+op)
	if code, b := do(t, newClient(t), req); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Errorf("nava-core accepted an operator-realm token: %d %s", code, b)
	}
	tenant := passwordToken(t, "nava-test", "alice@tenant-a.test", "dev-only-alice")
	key, _, domain, email := newOnboarding(t)
	if code, b := onboardPost(t, tenant, key, onboardBody(email, domain)); code != http.StatusForbidden {
		t.Errorf("nava-onboard answered a tenant token with %d %s, want 403", code, b)
	}
}

// Neither shipped realm has an identity provider that could federate an
// operator login, checked on the running realm, not only the file.
func TestOperatorRealmHasNoIdentityProvider(t *testing.T) {
	_, b := adminRealm(t, operatorRealm, http.MethodGet, "/identity-provider/instances", nil)
	if string(b) != "[]" {
		t.Errorf("realm %s identity providers = %s, want none", operatorRealm, b)
	}
}
