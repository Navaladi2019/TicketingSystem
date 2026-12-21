//go:build identitystack

package identitystack

// ADR-016 D11 (TICK-1498): importing never changes a realm that exists, so
// tools/realm-upgrade --add-operator-web gives an operators' realm imported
// before S65 the web client and its browser flow.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const shippedOperatorsRealm = "../../deploy/compose/keycloak/import/realm-nava-operators.json"

// preS65OperatorsRealm imports the shipped operators' realm, without the web
// client, its scope mapping and its flows, under another name.
func preS65OperatorsRealm(t *testing.T, name string) {
	t.Helper()
	raw, err := os.ReadFile(shippedOperatorsRealm)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(name))
	text := strings.ReplaceAll(string(raw), fixedIDPrefix, hex.EncodeToString(sum[:4])+fixedIDPrefix[8:])
	var r map[string]any
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		t.Fatal(err)
	}
	keep := func(key, field string, drop func(string) bool) {
		var out []any
		for _, e := range r[key].([]any) {
			if v, _ := e.(map[string]any)[field].(string); !drop(v) {
				out = append(out, e)
			}
		}
		r[key] = out
	}
	isWeb := func(v string) bool { return v == operatorWebClient }
	keep("clients", "clientId", isWeb)
	keep("scopeMappings", "client", isWeb)
	keep("authenticationFlows", "alias", func(v string) bool { return strings.HasPrefix(v, "nava-operator-browser") })
	r["realm"], r["id"] = name, name
	adminRealm(t, name, http.MethodDelete, "", nil)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL()+"/admin/realms", jsonBody(r))
	req.Header.Set("Authorization", "Bearer "+masterToken(t))
	req.Header.Set("Content-Type", "application/json")
	if code, b := do(t, newClient(t), req); code != http.StatusCreated {
		t.Fatalf("import %s: %d %s", name, code, b)
	}
	t.Cleanup(func() { adminRealm(t, name, http.MethodDelete, "", nil) })
}

func TestRealmUpgradeAddsTheOperatorWebClient(t *testing.T) {
	const realm = "nava-operators-upgrade"
	preS65OperatorsRealm(t, realm)
	run := func() string {
		out, err := runUpgradeWith(t, "nava", []string{"--add-operator-web"}, "OPERATORS_REALM="+realm)
		if err != nil {
			t.Fatalf("realm-upgrade: %v\n%s", err, out)
		}
		return out
	}
	if out := run(); !strings.Contains(out, "nava-operator-web") {
		t.Fatalf("first run did not add the client:\n%s", out)
	}
	if out := run(); !strings.Contains(out, "no changes") {
		t.Errorf("second run changed something:\n%s", out)
	}

	// The added flow behaves as the imported one: all three, or no code.
	code, verifier := operatorWebSignInAt(t, realm, newJarClient(t), "operator@nava.test", operatorPass, totpNow(operatorTOTPSecret, time.Now()))
	if code == "" {
		t.Fatal("an operator with password and code got no authorization code")
	}
	status, out := tokenForm(t, realm, url.Values{"grant_type": {"authorization_code"}, "client_id": {operatorWebClient},
		"code": {code}, "redirect_uri": {operatorWebRedirect()}, "code_verifier": {verifier}})
	if status != http.StatusOK {
		t.Fatalf("exchange: %d %v", status, out)
	}
	if c, _ := operatorWebSignInAt(t, realm, newJarClient(t), "operator@nava.test", operatorPass, ""); c != "" {
		t.Error("password alone gave an authorization code")
	}
}

// An existing client is compared with the file before anything is written. The
// installer's own exact redirect URI is theirs; a change to the sign-in is not.
func TestRealmUpgradeChecksAnExistingOperatorWebClient(t *testing.T) {
	const realm = "nava-operators-existing"
	preS65OperatorsRealm(t, realm)
	run := func() (string, error) {
		return runUpgradeWith(t, "nava", []string{"--add-operator-web"}, "OPERATORS_REALM="+realm)
	}
	if out, err := run(); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	_, b := adminRealm(t, realm, http.MethodGet, "/clients?clientId="+operatorWebClient, nil)
	var clients []map[string]any
	if json.Unmarshal(b, &clients) != nil || len(clients) != 1 {
		t.Fatalf("client: %s", b)
	}
	c := clients[0]
	path := "/clients/" + c["id"].(string)
	c["redirectUris"], c["webOrigins"] = []string{"https://ops.example.test/"}, []string{"https://ops.example.test"}
	if code, b := adminRealm(t, realm, http.MethodPut, path, c); code != http.StatusNoContent {
		t.Fatalf("set the installer's address: %d %s", code, b)
	}
	if out, err := run(); err != nil || !strings.Contains(out, "no changes") {
		t.Fatalf("the installer's exact redirect URI was not accepted: %v\n%s", err, out)
	}

	// The code made optional in the client's flow.
	const executions = "/authentication/flows/nava-operator-browser/executions"
	_, b = adminRealm(t, realm, http.MethodGet, executions, nil)
	var steps []map[string]any
	if json.Unmarshal(b, &steps) != nil {
		t.Fatalf("executions: %s", b)
	}
	changed := false
	for _, s := range steps {
		if s["providerId"] == "auth-otp-form" {
			s["requirement"] = "DISABLED"
			if code, b := adminRealm(t, realm, http.MethodPut, executions, s); code >= http.StatusMultipleChoices {
				t.Fatalf("disable the code: %d %s", code, b)
			}
			changed = true
		}
	}
	if !changed {
		t.Fatal("control: no code step in the flow")
	}
	if out, err := run(); err == nil || !strings.Contains(out, "browser flow") {
		t.Errorf("a client whose flow skips the code was accepted: %v\n%s", err, out)
	}
}

// The development stack imports the client; the step finds nothing to do.
func TestRealmUpgradeAcceptsTheImportedOperatorWebClient(t *testing.T) {
	out, err := runUpgradeWith(t, "nava", []string{"--add-operator-web"})
	if err != nil || !strings.Contains(out, "no changes") {
		t.Errorf("on the imported realm: %v\n%s", err, out)
	}
}
