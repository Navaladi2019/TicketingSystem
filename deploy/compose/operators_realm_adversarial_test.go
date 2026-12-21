package compose

// Security review of TICK-1493 (ADR-016 D12): three ways the operators' realm
// file imports cleanly on an empty Keycloak and still fails for real. Each was
// reproduced on Keycloak 26.8.1.

import (
	"strings"
	"testing"
)

// Keycloak's ids are global, not per realm. An installation that moves its
// operators still has the old realm nava when it imports the new realm (runbook
// step 1), so a shared id makes the import fail (409), and with --import-realm
// Keycloak does not start at all.
func TestOperatorsRealmSharesNoIDWithTheOldCustomersRealm(t *testing.T) {
	t.Parallel()
	ids := func(v any) map[string]bool {
		out := map[string]bool{}
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case map[string]any:
				if id, ok := x["id"].(string); ok {
					out[id] = true
				}
				for _, c := range x {
					walk(c)
				}
			case []any:
				for _, c := range x {
					walk(c)
				}
			}
		}
		walk(v)
		return out
	}
	old := ids(readRealm(t, "../../internal/identitystack/testdata/realm-nava-pre-s23.json"))
	if !old[oldOperatorID] {
		t.Fatal("control: the old realm file does not hold the old operator id")
	}
	for _, path := range []string{devOperatorsRealm, prodOperatorsRealm} {
		for id := range ids(readRealm(t, path)) {
			if old[id] {
				t.Errorf("%s reuses id %s of the old realm nava: the import fails on an upgraded Keycloak", path, id)
			}
		}
	}
}

// Keycloak evaluates a condition only in a CONDITIONAL sub-flow. In a REQUIRED
// one it skips the condition and runs the deny step for everyone.
func TestOperatorRoleCheckIsConditional(t *testing.T) {
	t.Parallel()
	for _, path := range []string{devOperatorsRealm, prodOperatorsRealm} {
		found := false
		for _, f := range list(readRealm(t, path), "authenticationFlows") {
			for _, e := range list(f, "authenticationExecutions") {
				if e["flowAlias"] != "nava-operator-direct-grant-role-check" {
					continue
				}
				found = true
				if e["requirement"] != "CONDITIONAL" {
					t.Errorf("%s: role check is %v, want CONDITIONAL: every operator is refused", path, e["requirement"])
				}
			}
		}
		if !found {
			t.Errorf("%s: no role check in the operator sign-in", path)
		}
	}
}

// Keycloak 26.8.1 knows one secretEncoding, BASE32. Leaving it out means the
// secret's raw bytes; "UTF-8" makes every sign-in with a code a 500.
func TestDevOperatorCodeHasNoUnknownEncoding(t *testing.T) {
	t.Parallel()
	for _, u := range list(readRealm(t, devOperatorsRealm), "users") {
		for _, c := range list(u, "credentials") {
			if d, _ := c["credentialData"].(string); strings.Contains(d, "secretEncoding") && !strings.Contains(d, "BASE32") {
				t.Errorf("user %v: one-time-code credentialData %s names an encoding Keycloak does not know", u["username"], d)
			}
		}
	}
}
