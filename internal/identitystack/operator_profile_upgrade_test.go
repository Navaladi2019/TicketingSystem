//go:build identitystack

package identitystack

// ADR-029 D3a (TICK-1776): what tools/realm-upgrade --lock-operator-profile
// does to a realm that already exists. That the upgraded realm then behaves as
// a fresh import is in operator_profile_test.go (D3a test 4).

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// realmState is what the step may change, as the admin API reports it.
func realmState(t *testing.T, realm string) string {
	t.Helper()
	out := map[string]any{}
	for _, path := range []string{"/users/profile", "/client-scopes", "/clients", defaultRoleComposites(t, realm)} {
		var v any
		mustAdmin(t, realm, http.MethodGet, path, nil, &v)
		if l, ok := v.([]any); ok { // Keycloak lists these in no fixed order
			lines := make([]string, len(l))
			for i, e := range l {
				b, _ := json.Marshal(e)
				lines[i] = string(b)
			}
			slices.Sort(lines)
			v = lines
		}
		out[path] = v
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func defaultRoleComposites(t *testing.T, realm string) string {
	t.Helper()
	var r struct{ DefaultRole struct{ ID string } }
	mustAdmin(t, realm, http.MethodGet, "", nil, &r)
	return "/roles-by-id/" + r.DefaultRole.ID + "/composites"
}

func wantNoChanges(t *testing.T, realm string) {
	t.Helper()
	if out := mustLock(t, realm); strings.TrimSpace(out) != "realm-upgrade: no changes" {
		t.Errorf("the run changed something:\n%s", out)
	}
}

func TestLockOperatorProfileFindsNothingToDo(t *testing.T) {
	inEachLockedRealm(t, func(t *testing.T, realm string) {
		wantNoChanges(t, realm)
	})
}

// Everything of the installer's own in the user profile stays, and a user who
// holds the account roles directly loses them.
func TestLockOperatorProfileKeepsTheRestOfTheRealm(t *testing.T) {
	const realm = "p29-custom"
	importOperatorsRealm(t, realm, preP29ProductionRealm)
	holder := newProfileOperator(t, realm, nil)
	giveAccountRoles(t, realm, holder.id)

	var before map[string]any
	mustAdmin(t, realm, http.MethodGet, "/users/profile", nil, &before)
	before["unmanagedAttributePolicy"] = "ADMIN_VIEW"
	before["attributes"] = append(before["attributes"].([]any), map[string]any{
		"name": "team", "displayName": "Team", "permissions": map[string]any{"view": []string{"admin"}, "edit": []string{"admin"}},
	})
	find(before["attributes"], "name", "firstName")["annotations"] = map[string]any{"inputHelperTextBefore": "As on the badge"}
	mustAdmin(t, realm, http.MethodPut, "/users/profile", before, nil)
	mustAdmin(t, realm, http.MethodGet, "/users/profile", nil, &before)

	out := mustLock(t, realm)
	for _, want := range []string{"email, firstName, lastName", "removed manage-account", "user " + holder.id, "account-console: disabled", "nava-operator-cli: added", "nava-operator-web: added"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not report %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, holder.user) {
		t.Errorf("the output names the operator:\n%s", out)
	}

	var after map[string]any
	mustAdmin(t, realm, http.MethodGet, "/users/profile", nil, &after)
	for _, f := range []string{"email", "firstName", "lastName"} {
		a := find(after["attributes"], "name", f)
		if p := a["permissions"].(map[string]any); sortedStrings(p["edit"]) != "admin" || sortedStrings(p["view"]) != "admin,user" {
			t.Errorf("%s permissions = %v", f, p)
		}
		// Take the intended change out; what is left must be as it was.
		b := find(before["attributes"], "name", f)
		delete(a, "permissions")
		delete(b, "permissions")
		if f == "email" {
			if a["required"] != nil {
				t.Errorf("email is still required: %v", a["required"])
			}
			delete(b, "required")
		}
	}
	a, _ := json.Marshal(after)
	b, _ := json.Marshal(before)
	if string(a) != string(b) {
		t.Errorf("the step changed more of the user profile:\nbefore %s\nafter  %s", b, a)
	}

	var roles []struct{ Name string }
	mustAdmin(t, realm, http.MethodGet, "/users/"+holder.id+"/role-mappings/clients/"+clientNamed(t, realm, "account")["id"].(string)+"/composite", nil, &roles)
	if len(roles) != 0 {
		t.Errorf("the operator still holds %v", roles)
	}
	roles = nil
	mustAdmin(t, realm, http.MethodGet, defaultRoleComposites(t, realm), nil, &roles)
	names := []string{}
	for _, r := range roles {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"offline_access", "uma_authorization"}) {
		t.Errorf("default role = %v, want its other roles kept", names)
	}
	wantNoChanges(t, realm)
}

// What an interrupted run leaves is finished by the next one.
func TestLockOperatorProfileFinishesAPartialRun(t *testing.T) {
	const realm = "p29-partial"
	importOperatorsRealm(t, realm, preP29OperatorsRealm)
	mustLock(t, realm)
	done := clientNamed(t, realm, operatorWebClient)
	var scopes []map[string]any
	mustAdmin(t, realm, http.MethodGet, "/client-scopes", nil, &scopes)
	scope := find(asAny(scopes), "name", operatorProfileScope)
	id := scope["id"].(string)
	mustAdmin(t, realm, http.MethodDelete, "/clients/"+done["id"].(string)+"/default-client-scopes/"+id, nil, nil)
	mustAdmin(t, realm, http.MethodPut, "/clients/"+done["id"].(string)+"/optional-client-scopes/"+id, nil, nil)
	mapper := maps.Clone(find(scope["protocolMappers"], "name", "email"))
	mapper["config"].(map[string]any)["user.attribute"] = "username"
	mustAdmin(t, realm, http.MethodPut, "/client-scopes/"+id+"/protocol-mappers/models/"+mapper["id"].(string), mapper, nil)

	out := mustLock(t, realm)
	if strings.Contains(out, "user profile") || strings.Contains(out, "nava-operator-cli") {
		t.Errorf("the run repeated what was done:\n%s", out)
	}
	o := newProfileOperator(t, realm, nil)
	for client, tok := range operatorTokens(t, realm, o) {
		if got := claims(t, tok["access_token"].(string))["email"]; got != o.user+"@nava.test" {
			t.Errorf("%s: email = %v after the second run", client, got)
		}
	}
	wantNoChanges(t, realm)
}

func TestLockOperatorProfileRefusals(t *testing.T) {
	t.Run("missing realm", func(t *testing.T) {
		out, err := lockProfile(t, "p29-no-such-realm")
		if err == nil || !strings.Contains(out, "does not exist") || !strings.Contains(out, "nothing was changed") {
			t.Errorf("a missing realm: %v\n%s", err, out)
		}
		if code, _ := adminRealm(t, "p29-no-such-realm", http.MethodGet, "", nil); code != http.StatusNotFound {
			t.Errorf("the realm answers %d now, want 404", code)
		}
	})
	t.Run("missing nava-operator-cli", func(t *testing.T) {
		const realm = "p29-no-cli"
		importOperatorsRealm(t, realm, preP29OperatorsRealm)
		mustAdmin(t, realm, http.MethodDelete, "/clients/"+clientNamed(t, realm, "nava-operator-cli")["id"].(string), nil, nil)
		before := realmState(t, realm)
		out, err := lockProfile(t, realm)
		if err == nil || !strings.Contains(out, "nava-operator-cli does not exist") {
			t.Errorf("a missing nava-operator-cli: %v\n%s", err, out)
		}
		if realmState(t, realm) != before {
			t.Error("the refused run changed the realm")
		}
	})
	t.Run("with another option", func(t *testing.T) {
		if out, err := runUpgradeWith(t, "nava", []string{lockOperatorProfile, "--add-operator-web"}); err == nil {
			t.Errorf("two options at once were accepted:\n%s", out)
		}
	})
}

// A realm from before S65 has no web client: the step skips it, and both
// orders of the two steps end the same.
func TestLockOperatorProfileWithoutTheWebClient(t *testing.T) {
	addWeb := func(t *testing.T, realm string) {
		t.Helper()
		if out, err := runUpgradeWith(t, "nava", []string{"--add-operator-web"}, "OPERATORS_REALM="+realm); err != nil {
			t.Fatalf("--add-operator-web: %v\n%s", err, out)
		}
	}
	for name, steps := range map[string]func(t *testing.T, realm string){
		"lock-first": func(t *testing.T, realm string) {
			if out := mustLock(t, realm); !strings.Contains(out, "nava-operator-web does not exist, skipped") {
				t.Errorf("the missing web client is not reported:\n%s", out)
			}
			addWeb(t, realm)
		},
		"web-first": func(t *testing.T, realm string) {
			addWeb(t, realm)
			addWeb(t, realm) // not yet locked is no difference
			mustLock(t, realm)
		},
	} {
		t.Run(name, func(t *testing.T) {
			realm := "p29-" + name
			importOperatorsRealm(t, realm, preP29OperatorsRealm)
			mustAdmin(t, realm, http.MethodDelete, "/clients/"+clientNamed(t, realm, operatorWebClient)["id"].(string), nil, nil)
			steps(t, realm)
			o := newProfileOperator(t, realm, nil)
			for client, tok := range operatorTokens(t, realm, o) {
				if claims(t, tok["access_token"].(string))["name"] != "Pat Nine" {
					t.Errorf("%s: the token carries no name", client)
				}
			}
			wantNoChanges(t, realm)
			addWeb(t, realm)
		})
	}
}

// Where the realm lets users change their username, the step locks it too.
func TestLockOperatorProfileLocksAnEditableUsername(t *testing.T) {
	const realm = "p29-username"
	importOperatorsRealm(t, realm, preP29OperatorsRealm)
	mustAdmin(t, realm, http.MethodPut, "", map[string]any{"realm": realm, "editUsernameAllowed": true}, nil)
	mustLock(t, realm)
	o := newProfileOperator(t, realm, nil)
	openAccountAPI(t, realm, o)
	if got := editRoutes(t, realm, o, true); len(got) != 0 {
		t.Errorf("the operator changed their profile by: %v", got)
	}
}

// An installer may have deleted one of the account roles: there is nothing to
// remove then, and the rest of the step still runs.
func TestLockOperatorProfileWithoutAnAccountRole(t *testing.T) {
	const realm = "p29-no-role"
	importOperatorsRealm(t, realm, preP29OperatorsRealm)
	account := clientNamed(t, realm, "account")["id"].(string)
	mustAdmin(t, realm, http.MethodDelete, "/clients/"+account+"/roles/view-profile", nil, nil)

	mustLock(t, realm)
	if clientNamed(t, realm, "account-console")["enabled"] != false {
		t.Error("account-console is still enabled")
	}
	for _, id := range []string{"nava-operator-cli", operatorWebClient} {
		if s := sortedStrings(clientNamed(t, realm, id)["defaultClientScopes"]); !strings.Contains(s, operatorProfileScope) {
			t.Errorf("client %s default scopes = %s", id, s)
		}
	}
	wantNoChanges(t, realm)
}

// A role that Keycloak still reports after its removal stops the run; it does
// not repeat for ever. The proxy accepts the removal and drops it.
func TestLockOperatorProfileStopsWhenARoleStays(t *testing.T) {
	const realm = "p29-role-stays"
	importOperatorsRealm(t, realm, preP29OperatorsRealm)
	holder := newProfileOperator(t, realm, nil)
	giveAccountRoles(t, realm, holder.id)
	target, err := url.Parse(nodeURL())
	if err != nil {
		t.Fatal(err)
	}
	keycloak := httputil.NewSingleHostReverseProxy(target)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/users/"+holder.id+"/role-mappings/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		keycloak.ServeHTTP(w, r)
	}))
	defer proxy.Close()
	out, err := runUpgradeWith(t, "nava", []string{lockOperatorProfile}, "OPERATORS_REALM="+realm, "KEYCLOAK_URL="+proxy.URL)
	if err == nil || !strings.Contains(out, holder.id+" still hold manage-account") {
		t.Errorf("a role that stays: %v\n%s", err, out)
	}
	// Without the fault, the next run finishes the work.
	mustLock(t, realm)
	wantNoChanges(t, realm)
}
