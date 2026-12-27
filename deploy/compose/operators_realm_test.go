package compose

// ADR-016 D12 (S67, TICK-1493): checks on the realm files themselves. The
// operators' realm requires password, the operator role, then a one-time code;
// the customers' realm holds no trace of the operator sign-in; both
// production files lock brute force and set a password policy (TICK-1477).

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

const (
	devOperatorsRealm   = "keycloak/import/realm-nava-operators.json"
	prodOperatorsRealm  = "../keycloak/realm-nava-operators.production.json"
	devCustomersRealm   = "keycloak/import/realm-nava.json"
	prodCustomersRealm  = "../keycloak/realm-nava.production.json"
	oldOperatorID       = "00000000-0000-4000-8000-00000000f001"
	devOperatorTOTPUser = "operator@nava.test"
)

func readRealm(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return m
}

func list(m map[string]any, key string) []map[string]any {
	var out []map[string]any
	l, _ := m[key].([]any)
	for _, e := range l {
		out = append(out, e.(map[string]any))
	}
	return out
}

func TestOperatorsRealmFiles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path string
		prod bool
	}{{devOperatorsRealm, false}, {prodOperatorsRealm, true}} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			r := readRealm(t, tc.path)
			if r["realm"] != "nava-operators" {
				t.Errorf("realm = %v", r["realm"])
			}
			if n := len(list(r, "identityProviders")); n != 0 {
				t.Errorf("%d identity providers, want none", n)
			}
			if r["organizationsEnabled"] == true || len(list(r, "organizations")) != 0 {
				t.Error("organizations are on")
			}
			if r["bruteForceProtected"] != true {
				t.Error("brute-force lock is off")
			}
			if r["registrationAllowed"] == true {
				t.Error("registration is allowed")
			}
			for _, u := range list(r, "users") {
				if strings.HasPrefix(u["username"].(string), "service-account-") {
					t.Errorf("service account %v in the operators' realm", u["username"])
				}
			}
			// The one-time code is not reusable in production.
			reusable, _ := r["otpPolicyCodeReusable"].(bool)
			if tc.prod && reusable {
				t.Error("production allows a one-time code to be reused")
			}
			if !tc.prod && !reusable {
				t.Error("development should allow a code to be reused, or the stack tests are flaky")
			}
			if r["otpPolicyType"] != "totp" || r["otpPolicyDigits"] != float64(6) || r["otpPolicyPeriod"] != float64(30) || r["otpPolicyAlgorithm"] != "HmacSHA1" {
				t.Errorf("one-time code settings are not Keycloak's defaults: %v %v %v %v", r["otpPolicyType"], r["otpPolicyDigits"], r["otpPolicyPeriod"], r["otpPolicyAlgorithm"])
			}
			// Role, audience scope and the one public client.
			// besides them only Keycloak's own (operator_profile_test.go).
			for _, role := range list(r["roles"].(map[string]any), "realm") {
				if !slices.Contains([]any{"nava-operator", "offline_access", "uma_authorization", "default-roles-nava-operators"}, role["name"]) {
					t.Errorf("unexpected realm role %v", role["name"])
				}
			}
			var cli map[string]any
			for _, c := range list(r, "clients") {
				switch c["clientId"] {
				case "nava-operator-cli":
					cli = c
				case "nava-operator-api", "nava-operator-web": // the web client: operator_web_test.go
				case "account", "account-console": // Keycloak's own: operator_profile_test.go
				default:
					t.Errorf("unexpected client %v", c["clientId"])
				}
			}
			if cli == nil || cli["publicClient"] != true || cli["directAccessGrantsEnabled"] != true || cli["standardFlowEnabled"] == true {
				t.Fatalf("nava-operator-cli is not a public, direct-grant-only client: %v", cli)
			}
			scopes := false
			for _, s := range list(r, "clientScopes") {
				scopes = scopes || s["name"] == "nava-operator-audience"
			}
			if !scopes {
				t.Error("scope nava-operator-audience missing")
			}
			assertOperatorFlow(t, r, cli)
			// Production holds no user and no credential.
			if tc.prod {
				raw, _ := os.ReadFile(tc.path)
				if len(list(r, "users")) != 0 || strings.Contains(string(raw), `"credentials"`) || strings.Contains(string(raw), "secretData") {
					t.Error("the production file holds a user or a credential")
				}
			}
		})
	}
}

// assertOperatorFlow: password, the operator role, then the code (field totp),
// in that order. Password and code are REQUIRED; the role check keeps today's
// shape, a CONDITIONAL sub-flow that denies a user without nava-operator.
func assertOperatorFlow(t *testing.T, r, cli map[string]any) {
	t.Helper()
	var top map[string]any
	var role map[string]any
	for _, f := range list(r, "authenticationFlows") {
		switch f["alias"] {
		case "nava-operator-direct-grant":
			top = f
		case "nava-operator-direct-grant-role-check":
			role = f
		}
	}
	if top == nil || role == nil {
		t.Fatal("operator sign-in flow or its role check is missing")
	}
	if ov, _ := cli["authenticationFlowBindingOverrides"].(map[string]any); ov["direct_grant"] != top["id"] {
		t.Errorf("nava-operator-cli direct_grant = %v, want the flow %v", ov["direct_grant"], top["id"])
	}
	steps := list(top, "authenticationExecutions")
	want := []string{"direct-grant-validate-username", "direct-grant-validate-password", "role-check", "direct-grant-validate-otp"}
	if len(steps) != len(want) {
		t.Fatalf("flow has %d steps, want %v", len(steps), want)
	}
	last := -1.0
	for i, s := range steps {
		name, _ := s["authenticator"].(string)
		if s["flowAlias"] == "nava-operator-direct-grant-role-check" {
			name = "role-check"
		}
		if name != want[i] {
			t.Errorf("step %d = %q, want %q", i, name, want[i])
		}
		// Keycloak evaluates a role condition only inside a CONDITIONAL
		// sub-flow; in a REQUIRED one it skips the condition and always denies.
		wantReq := "REQUIRED"
		if name == "role-check" {
			wantReq = "CONDITIONAL"
		}
		if s["requirement"] != wantReq {
			t.Errorf("step %q requirement = %v, want %s", name, s["requirement"], wantReq)
		}
		if p, _ := s["priority"].(float64); p <= last {
			t.Errorf("step %q is not ordered after the one before it", name)
		} else {
			last = p
		}
	}
	re := list(role, "authenticationExecutions")
	if len(re) != 2 || re[0]["authenticator"] != "conditional-user-role" || re[1]["authenticator"] != "deny-access-authenticator" {
		t.Fatalf("role check = %v, want conditional-user-role then deny-access-authenticator", re)
	}
	for i, e := range re {
		if e["requirement"] != "REQUIRED" {
			t.Errorf("role check step %d requirement = %v, want REQUIRED", i, e["requirement"])
		}
	}
	if re[0]["authenticatorConfig"] != "nava-deny-non-operator" {
		t.Errorf("conditional-user-role config = %v, want nava-deny-non-operator", re[0]["authenticatorConfig"])
	}
	if p0, _ := re[0]["priority"].(float64); p0 >= re[1]["priority"].(float64) {
		t.Error("the role condition is not ordered before the deny step")
	}
	found := false
	for _, c := range list(r, "authenticatorConfig") {
		if c["alias"] == "nava-deny-non-operator" {
			found = true
			cfg := c["config"].(map[string]any)
			if cfg["condUserRole"] != "nava-operator" || cfg["negate"] != "true" {
				t.Errorf("role check config = %v", cfg)
			}
		}
	}
	if !found {
		t.Error("authenticatorConfig nava-deny-non-operator missing")
	}
}

func TestDevOperatorHasANewIDAndACode(t *testing.T) {
	t.Parallel()
	r := readRealm(t, devOperatorsRealm)
	us := list(r, "users")
	if len(us) != 1 || us[0]["username"] != devOperatorTOTPUser {
		t.Fatalf("users = %v, want only %s", us, devOperatorTOTPUser)
	}
	if us[0]["id"] == oldOperatorID {
		t.Error("the development operator kept its old id, which can clash on an upgraded stack")
	}
	otp := false
	for _, c := range list(us[0], "credentials") {
		otp = otp || c["type"] == "otp"
	}
	if !otp {
		t.Error("the development operator has no one-time-code credential")
	}
}

// Neither customers' realm file keeps any operator sign-in piece, and neither
// production file lets a password be guessed freely (TICK-1477).
func TestCustomersRealmHoldsNoOperatorAndProductionLocksBruteForce(t *testing.T) {
	t.Parallel()
	for _, path := range []string{devCustomersRealm, prodCustomersRealm} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"nava-operator", "operator@nava.test", oldOperatorID} {
			if strings.Contains(string(raw), s) {
				t.Errorf("%s still names %q", path, s)
			}
		}
	}
	for _, path := range []string{prodCustomersRealm, prodOperatorsRealm} {
		r := readRealm(t, path)
		if r["bruteForceProtected"] != true {
			t.Errorf("%s: brute-force lock is off", path)
		}
		if p, _ := r["passwordPolicy"].(string); !strings.Contains(p, "length(") {
			t.Errorf("%s: no password policy", path)
		}
	}
}
