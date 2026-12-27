package compose

// ADR-029 D3a (TICK-1776): what both operators' realm files say about the
// operator's name and email. That it holds on a real Keycloak is proven in
// internal/identitystack/operator_profile_test.go.

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

const operatorProfileScope = "nava-operator-profile"

func TestOperatorsRealmLocksTheProfile(t *testing.T) {
	t.Parallel()
	for _, path := range []string{devOperatorsRealm, prodOperatorsRealm} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			r := readRealm(t, path)
			for _, a := range list(userProfile(t, r), "attributes") {
				p := a["permissions"].(map[string]any)
				switch a["name"] {
				case "email", "firstName", "lastName":
					if !reflect.DeepEqual(p["edit"], []any{"admin"}) || !reflect.DeepEqual(p["view"], []any{"admin", "user"}) {
						t.Errorf("%v permissions = %v", a["name"], p)
					}
				}
				if a["name"] == "email" && a["required"] != nil {
					t.Error("email is required: an account without one could not sign in")
				}
			}
			if r["editUsernameAllowed"] == true {
				t.Error("a user may change their username")
			}
			for _, role := range list(r["roles"].(map[string]any), "realm") {
				if want := map[string]any{"realm": []any{"offline_access", "uma_authorization"}}; role["name"] == "default-roles-nava-operators" && !reflect.DeepEqual(role["composites"], want) {
					t.Errorf("default role = %v, want no role of the account client", role["composites"])
				}
			}
			if d, _ := r["defaultRole"].(map[string]any); d["name"] != "default-roles-nava-operators" {
				t.Errorf("defaultRole = %v", d)
			}
			for _, c := range list(r, "clients") {
				id := c["clientId"].(string)
				scopes, _ := c["defaultClientScopes"].([]any)
				operator := id == "nava-operator-cli" || id == "nava-operator-web"
				if slices.Contains(scopes, any(operatorProfileScope)) != operator {
					t.Errorf("client %s default scopes = %v", id, scopes)
				}
				if id == "account-console" && c["enabled"] != false {
					t.Error("account-console is enabled")
				}
			}
			if d, _ := r["defaultDefaultClientScopes"].([]any); slices.Contains(d, any(operatorProfileScope)) {
				t.Error("every new client would get the operator's name and email")
			}
			assertOperatorProfileScope(t, r)
		})
	}
}

// assertOperatorProfileScope: two claims, in the access token only.
func assertOperatorProfileScope(t *testing.T, r map[string]any) {
	t.Helper()
	var mappers []map[string]any
	for _, s := range list(r, "clientScopes") {
		switch s["name"] {
		case operatorProfileScope:
			mappers = list(s, "protocolMappers")
		case "profile", "email":
			t.Errorf("the built-in scope %v is in the file", s["name"])
		}
	}
	if len(mappers) != 2 {
		t.Fatalf("scope %s has %d mappers, want 2", operatorProfileScope, len(mappers))
	}
	for _, m := range mappers {
		cfg := m["config"].(map[string]any)
		for k, want := range map[string]string{"access.token.claim": "true", "id.token.claim": "false", "userinfo.token.claim": "false", "introspection.token.claim": "false"} {
			if cfg[k] != want {
				t.Errorf("mapper %v: %s = %v, want %s", m["name"], k, cfg[k], want)
			}
		}
	}
}

func userProfile(t *testing.T, r map[string]any) map[string]any {
	t.Helper()
	components, _ := r["components"].(map[string]any)
	providers := list(components, "org.keycloak.userprofile.UserProfileProvider")
	if len(providers) != 1 {
		t.Fatalf("%d user profile components, want 1", len(providers))
	}
	raw := providers[0]["config"].(map[string]any)["kc.user.profile.config"].([]any)[0].(string)
	var p map[string]any
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// The upgrade step reads these pieces from whichever file it is given.
func TestOperatorsRealmFilesAgreeOnTheProfile(t *testing.T) {
	t.Parallel()
	dev, prod := readRealm(t, devOperatorsRealm), readRealm(t, prodOperatorsRealm)
	for _, k := range []string{"components", "clientScopes", "roles", "defaultRole", "clientScopeMappings"} {
		if !reflect.DeepEqual(dev[k], prod[k]) {
			t.Errorf("%s differs between the development and the production file", k)
		}
	}
}
