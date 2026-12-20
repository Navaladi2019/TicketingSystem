//go:build identitystack

package identitystack

// TICK-1277: the realm upgrade step (tools/realm-upgrade/realm-upgrade.mjs)
// against the real Keycloak. Keycloak imports realm-nava.json only into a new
// realm, so a stack upgraded from before S23 keeps a realm without S23's
// roles and registration policies. The step makes that realm match the
// shipped file, and a second run changes nothing.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"testing"
)

const (
	shippedRealm   = "../../deploy/compose/keycloak/import/realm-nava.json"
	preS23Realm    = "testdata/realm-nava-pre-s23.json"
	registryPolicy = "org.keycloak.services.clientregistration.policy.ClientRegistrationPolicy"
	onboardingSA   = "service-account-nava-onboarding"
	// fixedIDPrefix starts every fixed id in the realm files.
	fixedIDPrefix = "00000000-0000-4000-8000-"
)

// importRealmAs creates a throwaway realm from an import file, under another
// name, and deletes it when the test ends.
func importRealmAs(t *testing.T, name, file string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// Keycloak's ids are global: realm nava already holds the file's fixed ids
	// (users, organizations, the operator direct-grant flow), and a client's
	// authenticationFlowBindingOverrides points at the flow by id. So rewrite
	// the shared fixed-id prefix everywhere in the copy, which keeps every
	// reference intact and makes the ids unique to this realm.
	sum := sha256.Sum256([]byte(name))
	raw = bytes.ReplaceAll(raw, []byte(fixedIDPrefix), []byte(hex.EncodeToString(sum[:4])+fixedIDPrefix[8:]))
	var r map[string]any
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	r["realm"], r["id"] = name, name
	// The organizations (domains) have nothing to do with the step, so the
	// copy has none.
	delete(r, "organizations")
	adminRealm(t, name, http.MethodDelete, "", nil)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL()+"/admin/realms", jsonBody(r))
	req.Header.Set("Authorization", "Bearer "+masterToken(t))
	req.Header.Set("Content-Type", "application/json")
	if code, b := do(t, newClient(t), req); code != http.StatusCreated {
		t.Fatalf("import %s from %s: %d %s", name, file, code, b)
	}
	t.Cleanup(func() { adminRealm(t, name, http.MethodDelete, "", nil) })
}

// nodeURL is baseURL with localhost spelled 127.0.0.1: Node resolves localhost
// to ::1 first on some hosts, where Keycloak's published port does not listen.
func nodeURL() string { return strings.Replace(baseURL(), "//localhost", "//127.0.0.1", 1) }

func jsonBody(v any) *bytes.Reader {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b)
}

// runUpgrade runs the shipped step against the realm and returns its output.
func runUpgrade(t *testing.T, realm string) string {
	t.Helper()
	out, err := runUpgradeWith(t, realm, nil)
	if err != nil {
		t.Fatalf("realm-upgrade: %v\n%s", err, out)
	}
	return out
}

// runUpgradeWith runs the step with extra arguments and returns its output and
// its error, for a run that is meant to fail.
func runUpgradeWith(t *testing.T, realm string, args []string, extraEnv ...string) (string, error) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed: the realm upgrade step is a Node script")
	}
	cmd := exec.CommandContext(t.Context(), node, append([]string{"../../tools/realm-upgrade/realm-upgrade.mjs"}, args...)...)
	pass := os.Getenv("KEYCLOAK_ADMIN_PASSWORD")
	if pass == "" {
		pass = "dev-only-admin"
	}
	cmd.Env = append(os.Environ(), "KEYCLOAK_URL="+nodeURL(), "KEYCLOAK_ADMIN_PASSWORD="+pass,
		"REALM_FILE="+shippedRealm, "REALM="+realm)
	cmd.Env = append(cmd.Env, extraEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func saRoles(t *testing.T, realm string) []string {
	t.Helper()
	_, b := adminRealm(t, realm, http.MethodGet, "/users?exact=true&username="+onboardingSA, nil)
	var us []struct{ ID string }
	if err := json.Unmarshal(b, &us); err != nil || len(us) != 1 {
		t.Fatalf("user %s in %s: %s", onboardingSA, realm, b)
	}
	_, b = adminRealm(t, realm, http.MethodGet, "/clients?clientId=realm-management", nil)
	var cs []struct{ ID string }
	if err := json.Unmarshal(b, &cs); err != nil || len(cs) != 1 {
		t.Fatalf("realm-management in %s: %s", realm, b)
	}
	_, b = adminRealm(t, realm, http.MethodGet, "/users/"+us[0].ID+"/role-mappings/clients/"+cs[0].ID, nil)
	var rs []struct{ Name string }
	if err := json.Unmarshal(b, &rs); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range rs {
		names = append(names, r.Name)
	}
	sort.Strings(names)
	return names
}

// configSet sorts each multi-valued config entry. Keycloak stores a
// component's config as a multivalued map and returns the values of a key in
// no fixed order, so the order is not part of the value.
func configSet(cfg map[string]any) map[string]any {
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		if vs, ok := v.([]any); ok {
			ss := make([]string, 0, len(vs))
			for _, x := range vs {
				s, _ := x.(string)
				ss = append(ss, s)
			}
			sort.Strings(ss)
			out[k] = ss
			continue
		}
		out[k] = v
	}
	return out
}

// policies returns "name|subType" -> config, as canonical JSON (encoding/json
// sorts map keys, so key order cannot matter).
func policies(t *testing.T, realm string) map[string]string {
	t.Helper()
	_, b := adminRealm(t, realm, http.MethodGet, "/components?type="+url.QueryEscape(registryPolicy), nil)
	var cs []struct {
		Name, SubType string
		Config        map[string]any
	}
	if err := json.Unmarshal(b, &cs); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, c := range cs {
		cfg, _ := json.Marshal(configSet(c.Config))
		out[c.Name+"|"+c.SubType] = string(cfg)
	}
	return out
}

// shipped reads the roles and policies the shipped realm file declares.
func shipped(t *testing.T) (roles []string, pol map[string]string) {
	t.Helper()
	raw, err := os.ReadFile(shippedRealm)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Users []struct {
			Username    string
			ClientRoles map[string][]string
		}
		Components map[string][]struct {
			Name, SubType string
			Config        map[string]any
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, u := range f.Users {
		if u.Username == onboardingSA {
			roles = slices.Clone(u.ClientRoles["realm-management"])
		}
	}
	sort.Strings(roles)
	pol = map[string]string{}
	for _, c := range f.Components[registryPolicy] {
		cfg, _ := json.Marshal(configSet(c.Config))
		pol[c.Name+"|"+c.SubType] = string(cfg)
	}
	return roles, pol
}

func TestRealmUpgradeBringsPreS23RealmToTheShippedFile(t *testing.T) {
	const realm = "nava-upgrade-s23"
	wantRoles, wantPol := shipped(t)
	if !slices.Contains(wantRoles, "create-client") || !slices.Contains(wantRoles, "view-clients") {
		t.Fatalf("shipped file roles %v lack create-client/view-clients", wantRoles)
	}
	importRealmAs(t, realm, preS23Realm)
	if got := saRoles(t, realm); slices.Contains(got, "create-client") || slices.Contains(got, "view-clients") {
		t.Fatalf("the pre-S23 fixture already has the S23 roles: %v", got)
	}

	first := runUpgrade(t, realm)
	if !strings.Contains(first, "added") {
		t.Errorf("first run reported no role change:\n%s", first)
	}
	if got := saRoles(t, realm); !slices.Equal(got, wantRoles) {
		t.Errorf("roles after the step = %v, want the shipped file's %v", got, wantRoles)
	}
	got := policies(t, realm)
	for k, want := range wantPol {
		if got[k] != want {
			t.Errorf("policy %s config = %s, want %s", k, got[k], want)
		}
	}

	if second := runUpgrade(t, realm); !strings.Contains(second, "no changes") || strings.Contains(second, "added") || strings.Contains(second, "created") || strings.Contains(second, "->") {
		t.Errorf("second run changed something:\n%s", second)
	}
	if after := saRoles(t, realm); !slices.Equal(after, wantRoles) {
		t.Errorf("roles after the second run = %v", after)
	}
}

func TestRealmUpgradeChangesNothingOnAFreshS23Realm(t *testing.T) {
	const realm = "nava-fresh-s23"
	importRealmAs(t, realm, shippedRealm)
	if out := runUpgrade(t, realm); !strings.Contains(out, "no changes") {
		t.Errorf("a fresh S23 realm was changed:\n%s", out)
	}
}

func TestRealmUpgradeFailsWithoutAdminPassword(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	cmd := exec.CommandContext(t.Context(), node, "../../tools/realm-upgrade/realm-upgrade.mjs")
	cmd.Env = append(os.Environ(), "KEYCLOAK_ADMIN_PASSWORD=")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "KEYCLOAK_ADMIN_PASSWORD is required") {
		t.Errorf("want a refusal naming the missing password, got err=%v out=%s", err, out)
	}
}

// ADR-016 D12 (TICK-1493): --remove-operators takes the operator role, user,
// clients, audience scope and flow out of a customers' realm. It refuses when
// the operators' realm does not exist, and a second run changes nothing.
func TestRealmUpgradeRemovesOperators(t *testing.T) {
	const realm = "nava-upgrade-rmops"
	importRealmAs(t, realm, preS23Realm)
	has := func(path string) bool {
		code, _ := adminRealm(t, realm, http.MethodGet, path, nil)
		return code == http.StatusOK
	}
	if !has("/roles/nava-operator") {
		t.Fatal("control: the old realm has no operator role to remove")
	}

	// No operators' realm: refused, nothing removed.
	out, err := runUpgradeWith(t, realm, []string{"--remove-operators"}, "OPERATORS_REALM=nava-operators-absent")
	if err == nil || !strings.Contains(out, "refused") {
		t.Fatalf("ran without the operators' realm: %v\n%s", err, out)
	}
	if !has("/roles/nava-operator") {
		t.Error("the refused run still removed the operator role")
	}

	// A real installation has operators besides the development user: only
	// that one is deleted, so the others must be named in the output.
	const leftover = "real.operator@corp.test"
	if code, b := adminRealm(t, realm, http.MethodPost, "/users", map[string]any{
		"username": leftover, "email": leftover, "firstName": "Real", "lastName": "Operator", "enabled": true,
	}); code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", leftover, code, b)
	}
	_, ub := adminRealm(t, realm, http.MethodGet, "/users?exact=true&username="+leftover, nil)
	var us []struct{ ID string }
	if json.Unmarshal(ub, &us) != nil || len(us) != 1 {
		t.Fatalf("find %s: %s", leftover, ub)
	}
	_, rb := adminRealm(t, realm, http.MethodGet, "/roles/nava-operator", nil)
	var role map[string]any
	if json.Unmarshal(rb, &role) != nil {
		t.Fatalf("role: %s", rb)
	}
	if code, b := adminRealm(t, realm, http.MethodPost, "/users/"+us[0].ID+"/role-mappings/realm", []map[string]any{role}); code != http.StatusNoContent {
		t.Fatalf("map the role to %s: %d %s", leftover, code, b)
	}

	out, err = runUpgradeWith(t, realm, []string{"--remove-operators"})
	if err != nil {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	if !strings.Contains(out, "still hold nava-operator") || !strings.Contains(out, leftover) {
		t.Errorf("the output does not name the account that still held the role (%s):\n%s", leftover, out)
	}
	if strings.Contains(out, "operator@nava.test,") || strings.Contains(out, ": operator@nava.test") {
		t.Errorf("the output lists the development operator, which was deleted first:\n%s", out)
	}
	if has("/roles/nava-operator") {
		t.Error("the operator role is still there")
	}
	_, b := adminRealm(t, realm, http.MethodGet, "/users?exact=true&username=operator@nava.test", nil)
	if strings.TrimSpace(string(b)) != "[]" {
		t.Errorf("the operator user is still there: %s", b)
	}
	for _, id := range []string{"nava-operator-cli", "nava-operator-api"} {
		_, b := adminRealm(t, realm, http.MethodGet, "/clients?clientId="+id, nil)
		if strings.TrimSpace(string(b)) != "[]" {
			t.Errorf("client %s is still there: %s", id, b)
		}
	}
	_, b = adminRealm(t, realm, http.MethodGet, "/authentication/flows", nil)
	if strings.Contains(string(b), "nava-operator-direct-grant") {
		t.Error("the operator sign-in flow is still there")
	}
	_, b = adminRealm(t, realm, http.MethodGet, "/client-scopes", nil)
	if strings.Contains(string(b), "nava-operator-audience") {
		t.Error("the operator audience scope is still there")
	}

	// A second run changes nothing.
	out, err = runUpgradeWith(t, realm, []string{"--remove-operators"})
	if err != nil || !strings.Contains(out, "no changes") {
		t.Errorf("second run: %v\n%s, want \"no changes\"", err, out)
	}
}
