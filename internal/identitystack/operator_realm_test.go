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
	for name, form := range map[string]url.Values{
		"no code":                 operatorForm("operator@nava.test", operatorPass, ""),
		"wrong code":              operatorForm("operator@nava.test", operatorPass, wrong),
		"no password, right code": operatorForm("operator@nava.test", "", good),
		"nava credentials":        operatorForm("alice@tenant-a.test", "dev-only-alice", good),
	} {
		t.Run(name, func(t *testing.T) {
			if name == "no code" {
				form.Del("totp")
			}
			if code, out := tokenForm(t, operatorRealm, form); code == http.StatusOK {
				t.Errorf("%s: got a token: %v", name, out["access_token"] != nil)
			}
		})
	}
	// The same sign-in at the customers' realm finds no such client.
	if code, _ := tokenForm(t, "nava", devOperatorForm()); code == http.StatusOK {
		t.Error("realm nava issued a token through nava-operator-cli")
	}
	if code, _ := tokenForm(t, operatorRealm, devOperatorForm()); code != http.StatusOK {
		t.Errorf("the right password and code were refused: %d", code)
	}
}

// userWithoutRole and a locked user are made in the operators' realm for the
// test and removed after it, so the development operator is never locked.
func newOperatorRealmUser(t *testing.T, withRole bool) (name string) {
	t.Helper()
	name = "ci12-" + uuid.NewString()[:8] + "@nava.test"
	cred := []map[string]any{
		{"type": "password", "value": "ci12-pass-" + uuid.NewString()[:8], "temporary": false},
		{"type": "otp", "secretData": `{"value":"` + operatorTOTPSecret + `"}`,
			"credentialData": `{"subType":"totp","digits":6,"period":30,"algorithm":"HmacSHA1","secretEncoding":"UTF-8"}`},
	}
	rep := map[string]any{"username": name, "email": name, "enabled": true, "emailVerified": true, "credentials": cred}
	if withRole {
		rep["realmRoles"] = []string{"nava-operator"}
	}
	if code, b := adminRealm(t, operatorRealm, http.MethodPost, "/users", rep); code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", name, code, b)
	}
	t.Cleanup(func() {
		_, b := adminRealm(t, operatorRealm, http.MethodGet, "/users?exact=true&username="+url.QueryEscape(name), nil)
		var us []struct{ ID string }
		if json.Unmarshal(b, &us) == nil && len(us) == 1 {
			adminRealm(t, operatorRealm, http.MethodDelete, "/users/"+us[0].ID, nil)
		}
	})
	return name
}

func TestOperatorWithoutRoleAndLockout(t *testing.T) {
	// A user with password and a valid code but no nava-operator role.
	noRole := newOperatorRealmUser(t, false)
	// The password is not known to the test after creation, so reset it.
	setPassword := func(user, pass string) {
		_, b := adminRealm(t, operatorRealm, http.MethodGet, "/users?exact=true&username="+url.QueryEscape(user), nil)
		var us []struct{ ID string }
		if json.Unmarshal(b, &us) != nil || len(us) != 1 {
			t.Fatalf("find %s: %s", user, b)
		}
		if code, rb := adminRealm(t, operatorRealm, http.MethodPut, "/users/"+us[0].ID+"/reset-password",
			map[string]any{"type": "password", "value": pass, "temporary": false}); code != http.StatusNoContent {
			t.Fatalf("reset password: %d %s", code, rb)
		}
	}
	const pw = "ci12-known-password-1"
	setPassword(noRole, pw)
	if code, _ := tokenForm(t, operatorRealm, operatorForm(noRole, pw, totpNow(operatorTOTPSecret, time.Now()))); code == http.StatusOK {
		t.Error("a user without nava-operator got an operator token")
	}

	// Repeated wrong codes lock the account: the right code is then refused.
	locked := newOperatorRealmUser(t, true)
	setPassword(locked, pw)
	if code, out := tokenForm(t, operatorRealm, operatorForm(locked, pw, totpNow(operatorTOTPSecret, time.Now()))); code != http.StatusOK {
		t.Fatalf("control: the new operator was refused: %d %v", code, out)
	}
	for range 8 {
		tokenForm(t, operatorRealm, operatorForm(locked, pw, "000000"))
	}
	if code, _ := tokenForm(t, operatorRealm, operatorForm(locked, pw, totpNow(operatorTOTPSecret, time.Now()))); code == http.StatusOK {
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
