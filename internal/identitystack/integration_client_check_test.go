//go:build identitystack

package identitystack

// ADR-007-A3 step 5, CI-N3 (TICK-1899): tools/realm-upgrade
// --check-integration-clients fails while a client an operator registered for
// a customer's program is left in Keycloak, and only reads.

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	checkIntegrationClients = "--check-integration-clients"
	noIntegrationClients    = "no integration clients left"
)

// keycloakProxy forwards to the Keycloak under test. answer, when not nil, may
// answer a request itself and then returns true.
func keycloakProxy(t *testing.T, answer func(http.ResponseWriter, *http.Request) bool) string {
	t.Helper()
	target, err := url.Parse(nodeURL())
	if err != nil {
		t.Fatal(err)
	}
	keycloak := httputil.NewSingleHostReverseProxy(target)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answer != nil && answer(w, r) {
			return
		}
		keycloak.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	return proxy.URL
}

// wantOnlyReads runs the option through a recording proxy: the sign-in is the
// only request that is no GET, and what each path answers stays the same.
func wantOnlyReads(t *testing.T, realm string, args, paths []string) {
	t.Helper()
	state := func() string {
		var all []string
		for _, p := range paths {
			var v any
			mustAdmin(t, realm, http.MethodGet, p, nil, &v)
			all = append(all, p+" "+canon(v))
		}
		return strings.Join(all, "\n")
	}
	var mu sync.Mutex
	var reads int
	var writes []string
	proxy := keycloakProxy(t, func(_ http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodGet {
			reads++
		} else {
			writes = append(writes, r.Method+" "+r.URL.Path)
		}
		return false
	})
	before := state()
	out, _ := runUpgradeWith(t, realm, args, "KEYCLOAK_URL="+proxy)
	if after := state(); after != before {
		t.Errorf("the realm changed:\nbefore %s\nafter  %s", before, after)
	}
	mu.Lock()
	defer mu.Unlock()
	if reads == 0 {
		t.Errorf("control: no read went through the proxy:\n%s", out)
	}
	if len(writes) != 1 || writes[0] != "POST /realms/master/protocol/openid-connect/token" {
		t.Errorf("requests that are no read = %v, want only the sign-in", writes)
	}
}

// addIntegrationClient adds what the operator route of S24 created.
func addIntegrationClient(t *testing.T, realm, id, secret string, fields map[string]any) {
	t.Helper()
	body := map[string]any{
		"publicClient": false, "serviceAccountsEnabled": true, "standardFlowEnabled": false, "secret": secret,
		"attributes": map[string]string{"nava.registered": "true"},
	}
	maps.Copy(body, fields)
	addClient(t, realm, id, body)
}

func wantNoIntegrationClients(t *testing.T, realm string) {
	t.Helper()
	out, err := runUpgradeWith(t, realm, []string{checkIntegrationClients})
	if err != nil || !strings.Contains(out, noIntegrationClients) {
		t.Errorf("the check did not pass: %v\n%s", err, out)
	}
}

func wantIntegrationClients(t *testing.T, realm string, ids ...string) string {
	t.Helper()
	out, err := runUpgradeWith(t, realm, []string{checkIntegrationClients})
	if err == nil || strings.Contains(out, noIntegrationClients) {
		t.Errorf("the check passed, want %v found:\n%s", ids, out)
	}
	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	var got []string
	for _, l := range lines {
		if id, ok := strings.CutPrefix(l, "realm-upgrade: integration client "); ok {
			got = append(got, id)
		}
	}
	var want []string
	for _, id := range ids {
		want = append(want, fmt.Sprintf("%q", id))
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("clients named = %v, want %v:\n%s", got, want, out)
	}
	return out
}

func TestCheckIntegrationClientsUntilTheLastIsDeleted(t *testing.T) {
	const realm, id, secret = "ic-one", "ic-backend", "ic-secret-never-shown"
	importRealmAs(t, realm, shippedRealm)
	// The shipped realm has service clients of its own; a host application has
	// the mark and no service account; a third has a service account, no mark.
	addClient(t, realm, "ic-host", map[string]any{"attributes": map[string]string{"nava.registered": "true"}, "redirectUris": []string{"https://host.example/cb"}})
	addIntegrationClient(t, realm, "ic-unmarked", secret, map[string]any{"attributes": map[string]string{"nava.registered": "false"}})
	wantNoIntegrationClients(t, realm)

	addIntegrationClient(t, realm, id, secret, nil)
	if out := wantIntegrationClients(t, realm, id); strings.Contains(out, secret) {
		t.Errorf("the client's secret is in the output:\n%s", out)
	}
	wantOnlyReads(t, realm, []string{checkIntegrationClients}, []string{"", "/clients", "/users"})

	c := clientNamed(t, realm, id)
	c["enabled"] = false
	mustAdmin(t, realm, http.MethodPut, "/clients/"+c["id"].(string), c, nil)
	wantIntegrationClients(t, realm, id)

	mustAdmin(t, realm, http.MethodDelete, "/clients/"+c["id"].(string), nil, nil)
	wantNoIntegrationClients(t, realm)
}

// Keycloak lists clients by id, so zz-last is on the second page.
func TestCheckIntegrationClientsReadsEveryPage(t *testing.T) {
	const realm = "ic-pages"
	raw, err := os.ReadFile(shippedRealm)
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]any
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	clients := r["clients"].([]any)
	for i := range 120 {
		clients = append(clients, map[string]any{"clientId": fmt.Sprintf("ic-host-%03d", i), "publicClient": true, "attributes": map[string]string{"nava.registered": "true"}})
	}
	r["clients"] = clients
	b, _ := json.Marshal(r)
	file := filepath.Join(t.TempDir(), "realm.json")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	importRealmAs(t, realm, file)
	addIntegrationClient(t, realm, "aa-first", "x", nil)
	addIntegrationClient(t, realm, "zz-last", "x", nil)
	var first []struct{ ClientID string }
	mustAdmin(t, realm, http.MethodGet, "/clients?first=0&max=100", nil, &first)
	for _, c := range first {
		if c.ClientID == "zz-last" {
			t.Fatal("control: zz-last is on the first page")
		}
	}
	wantIntegrationClients(t, realm, "aa-first", "zz-last")
}

// What cannot be read is never a pass, and never a part of the list.
func TestCheckIntegrationClientsFailsWhenItCannotRead(t *testing.T) {
	const secret = "ic-secret"
	page := func(n int, more string) string {
		one := `{"clientId":"ic-found","serviceAccountsEnabled":true,"attributes":{"nava.registered":"true"}}`
		return "[" + strings.Repeat(one+",", n-1) + one + more + "]"
	}
	clients := func(code int, body string) func(http.ResponseWriter, *http.Request) bool {
		return func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/admin/realms/nava/clients" {
				return false
			}
			w.WriteHeader(code)
			_, _ = w.Write([]byte(body))
			return true
		}
	}
	for name, answer := range map[string]func(http.ResponseWriter, *http.Request) bool{
		"refused": clients(http.StatusForbidden, `{}`),
		// Keycloak's answer to an account that may not see clients.
		"no client is listed": clients(http.StatusOK, `[]`),
		"no list":             clients(http.StatusOK, `{}`),
		// Node's own message for a short answer like this quotes all of it.
		"not JSON": clients(http.StatusOK, `x `+secret),
		// Keycloak's short form, for an account that may only look clients up.
		"a client without its settings": clients(http.StatusOK, page(1, `,{"clientId":"ic-short"}`)),
		"the second page is refused": func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Query().Get("first") == "0" {
				return clients(http.StatusOK, page(100, ""))(w, r)
			}
			return clients(http.StatusForbidden, `{}`)(w, r)
		},
	} {
		t.Run(name, func(t *testing.T) {
			wantUnread(t, "nava", []string{checkIntegrationClients}, []string{noIntegrationClients, "ic-found", secret}, "KEYCLOAK_URL="+keycloakProxy(t, answer))
		})
	}
	t.Run("wrong password", func(t *testing.T) {
		wantUnread(t, "nava", []string{checkIntegrationClients}, []string{noIntegrationClients}, "KEYCLOAK_ADMIN_PASSWORD=wrong")
	})
	t.Run("no such realm", func(t *testing.T) {
		wantUnread(t, "ic-no-such-realm", []string{checkIntegrationClients}, []string{noIntegrationClients})
	})
}

// wantUnread wants a failed run that says why and shows none of never.
func wantUnread(t *testing.T, realm string, args, never []string, env ...string) {
	t.Helper()
	out, err := runUpgradeWith(t, realm, args, env...)
	if err == nil || !strings.Contains(out, "realm-upgrade: FAILED:") {
		t.Errorf("the run passed or says no reason: %v\n%s", err, out)
	}
	for _, s := range never {
		if strings.Contains(out, s) {
			t.Errorf("the output holds %q:\n%s", s, out)
		}
	}
}

func TestCheckIntegrationClientsRunsAlone(t *testing.T) {
	for _, other := range []string{"--remove-operators", "--add-operator-web", lockOperatorProfile, checkTokenLifetimes} {
		for _, args := range [][]string{{checkIntegrationClients, other}, {other, checkIntegrationClients}} {
			out, err := runUpgradeWith(t, "ic-no-such-realm", args)
			if err == nil || !strings.Contains(out, "runs alone, nothing was changed") {
				t.Errorf("%v: %v\n%s", args, err, out)
			}
		}
	}
}
