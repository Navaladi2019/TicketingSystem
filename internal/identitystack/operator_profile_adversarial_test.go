//go:build identitystack

package identitystack

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// ADR-029 D3a, the residue --lock-operator-profile leaves: it looks at the
// default role and at direct holders, not at groups or other composite roles.
// An operator who still holds manage-account that way must not reach the
// account API with any client open to them, nor change a field.
func TestIndirectAccountRolesReachNoProfile(t *testing.T) {
	inEachLockedRealm(t, func(t *testing.T, realm string) {
		acc := clientNamed(t, realm, "account")["id"].(string)
		var roles []any
		for _, name := range []string{"manage-account", "view-profile"} {
			var role map[string]any
			mustAdmin(t, realm, http.MethodGet, "/clients/"+acc+"/roles/"+name, nil, &role)
			roles = append(roles, role)
		}
		for via, grant := range map[string]func(t *testing.T, user string){
			"group": func(t *testing.T, user string) {
				name := "g-" + uuid.NewString()[:8]
				mustAdmin(t, realm, http.MethodPost, "/groups", map[string]any{"name": name}, nil)
				var gs []struct{ ID string }
				mustAdmin(t, realm, http.MethodGet, "/groups?exact=true&search="+name, nil, &gs)
				mustAdmin(t, realm, http.MethodPost, "/groups/"+gs[0].ID+"/role-mappings/clients/"+acc, roles, nil)
				mustAdmin(t, realm, http.MethodPut, "/users/"+user+"/groups/"+gs[0].ID, nil, nil)
			},
			"composite role": func(t *testing.T, user string) {
				name := "r-" + uuid.NewString()[:8]
				mustAdmin(t, realm, http.MethodPost, "/roles", map[string]any{"name": name}, nil)
				mustAdmin(t, realm, http.MethodPost, "/roles/"+name+"/composites", roles, nil)
				var role map[string]any
				mustAdmin(t, realm, http.MethodGet, "/roles/"+name, nil, &role)
				mustAdmin(t, realm, http.MethodPost, "/users/"+user+"/role-mappings/realm", []any{role}, nil)
			},
		} {
			t.Run(via, func(t *testing.T) {
				o := newProfileOperator(t, realm, nil)
				grant(t, o.id)
				var held []struct{ Name string }
				mustAdmin(t, realm, http.MethodGet, "/users/"+o.id+"/role-mappings/clients/"+acc+"/composite", nil, &held)
				if len(held) == 0 {
					t.Fatal("control: the operator holds no account role")
				}
				tokens := map[string]string{}
				for client, out := range operatorTokens(t, realm, o) {
					tokens[client] = out["access_token"].(string)
				}
				// The client account stays enabled and always has its own roles in scope.
				redirect := publicURL() + "/realms/" + realm + "/account/"
				if res := signInWithAction(t, newClient(t), realm, "account", redirect, "", o, nil); res.code != "" {
					status, out := tokenForm(t, realm, url.Values{"grant_type": {"authorization_code"}, "client_id": {"account"},
						"code": {res.code}, "redirect_uri": {redirect}, "code_verifier": {res.verifier}})
					if status == http.StatusOK {
						tokens["account"] = out["access_token"].(string)
					}
					t.Logf("client account: exchange %d", status)
				} else {
					t.Logf("client account: no code, page %.200s", strings.TrimSpace(res.page))
				}
				before := profileOf(t, realm, o.id)
				for client, tok := range tokens {
					for _, m := range []string{http.MethodGet, http.MethodPost} {
						post := map[string]string{"username": o.user, "email": forged("email"), "firstName": forged("firstName"), "lastName": forged("lastName")}
						code, b := accountAPI(t, realm, tok, m, post)
						if code != http.StatusUnauthorized && code != http.StatusForbidden {
							t.Errorf("%s account API with a %s token: %d %.200s, want 401 or 403", m, client, code, b)
						}
					}
				}
				for f, v := range profileOf(t, realm, o.id) {
					if v != before[f] {
						t.Errorf("the operator changed %s", f)
					}
				}
			})
		}
	})
}
