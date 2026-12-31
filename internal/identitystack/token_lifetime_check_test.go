//go:build identitystack

package identitystack

// ADR-016-A1 upgrade step 0 (TICK-1858): tools/realm-upgrade
// --check-token-lifetimes finds every access-token lifetime above the 15
// minutes the services accept, and only reads.

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
)

const (
	checkTokenLifetimes = "--check-token-lifetimes"
	lifetimeAttribute   = "access.token.lifespan"
)

func checkLifetimes(t *testing.T, customers, operators string, extraEnv ...string) (string, error) {
	t.Helper()
	return runUpgradeWith(t, customers, []string{checkTokenLifetimes}, append([]string{"OPERATORS_REALM=" + operators}, extraEnv...)...)
}

func wantLifetimesPass(t *testing.T, customers, operators string) {
	t.Helper()
	out, err := checkLifetimes(t, customers, operators)
	if want := "no access-token lifetime above 900 s in " + customers + " and " + operators; err != nil || !strings.Contains(out, want) {
		t.Errorf("the check did not pass, want %q: %v\n%s", want, err, out)
	}
}

// wantLifetimeFinding wants exit 1 and one line that holds every part.
func wantLifetimeFinding(t *testing.T, customers, operators string, parts ...string) {
	t.Helper()
	out, err := checkLifetimes(t, customers, operators)
	if err == nil {
		t.Errorf("the check passed, want a finding with %q:\n%s", parts, out)
		return
	}
line:
	for line := range strings.Lines(out) {
		for _, p := range parts {
			if !strings.Contains(line, p) {
				continue line
			}
		}
		return
	}
	t.Errorf("no line holds all of %q:\n%s", parts, out)
}

func setRealm(t *testing.T, realm string, fields map[string]any) {
	t.Helper()
	body := map[string]any{"realm": realm}
	maps.Copy(body, fields)
	mustAdmin(t, realm, http.MethodPut, "", body, nil)
}

func addClient(t *testing.T, realm, id string, fields map[string]any) {
	t.Helper()
	body := map[string]any{"clientId": id, "enabled": true, "protocol": "openid-connect", "publicClient": true}
	maps.Copy(body, fields)
	mustAdmin(t, realm, http.MethodPost, "/clients", body, nil)
}

func TestCheckTokenLifetimesPassesTheShippedRealms(t *testing.T) {
	t.Run("development", func(t *testing.T) { wantLifetimesPass(t, "nava", operatorRealm) })
	t.Run("production", func(t *testing.T) {
		importRealmAs(t, "tl-prod", "../../deploy/keycloak/realm-nava.production.json")
		importOperatorsRealm(t, "tl-prod-ops", "../../deploy/keycloak/realm-nava-operators.production.json")
		wantLifetimesPass(t, "tl-prod", "tl-prod-ops")
	})
}

func TestCheckTokenLifetimesNamesEachLongLifetime(t *testing.T) {
	const realm = "tl-long"
	importRealmAs(t, realm, shippedRealm)

	setRealm(t, realm, map[string]any{"accessTokenLifespan": 900})
	wantLifetimesPass(t, realm, operatorRealm)
	setRealm(t, realm, map[string]any{"accessTokenLifespan": 1000})
	wantLifetimeFinding(t, realm, operatorRealm, realm, "accessTokenLifespan", "1000")
	// The operators' realm is held to the same.
	wantLifetimeFinding(t, "nava", realm, realm, "accessTokenLifespan", "1000")
	setRealm(t, realm, map[string]any{"accessTokenLifespan": 300})

	for name, c := range map[string]struct {
		enabled bool
		value   string
		finding bool
	}{
		"900 s":              {true, "900", false},
		"1,000 s":            {true, "1000", true},
		"1,000 s, disabled":  {false, "1000", true},
		"the session's life": {true, "-1", true},
		"zero":               {true, "0", true},
		"no number":          {true, "15m", true},
	} {
		t.Run(name, func(t *testing.T) {
			const id = "tl-client"
			addClient(t, realm, id, map[string]any{"enabled": c.enabled, "attributes": map[string]string{lifetimeAttribute: c.value}})
			defer mustAdmin(t, realm, http.MethodDelete, "/clients/"+clientNamed(t, realm, id)["id"].(string), nil, nil)
			if c.finding {
				wantLifetimeFinding(t, realm, operatorRealm, realm, id, lifetimeAttribute, c.value)
			} else {
				wantLifetimesPass(t, realm, operatorRealm)
			}
		})
	}
}

// Every finding of both realms is in one run's output.
func TestCheckTokenLifetimesListsEverything(t *testing.T) {
	const customers, operators = "tl-all", "tl-all-ops"
	importRealmAs(t, customers, shippedRealm)
	importOperatorsRealm(t, operators, "../../deploy/compose/keycloak/import/realm-nava-operators.json")
	setRealm(t, customers, map[string]any{"accessTokenLifespan": 1001})
	addClient(t, customers, "tl-one", map[string]any{"attributes": map[string]string{lifetimeAttribute: "1002"}})
	addClient(t, operators, "tl-two", map[string]any{"attributes": map[string]string{lifetimeAttribute: "1003"}})
	for _, parts := range [][]string{{customers, "1001"}, {customers, "tl-one", "1002"}, {operators, "tl-two", "1003"}} {
		wantLifetimeFinding(t, customers, operators, parts...)
	}
}

func TestCheckTokenLifetimesImplicitFlow(t *testing.T) {
	const realm, id = "tl-implicit", "tl-implicit-client"
	importRealmAs(t, realm, shippedRealm)
	setRealm(t, realm, map[string]any{"accessTokenLifespanForImplicitFlow": 1000})
	wantLifetimesPass(t, realm, operatorRealm) // no client has the flow on

	addClient(t, realm, id, map[string]any{"implicitFlowEnabled": true, "enabled": false, "redirectUris": []string{"https://app.example.test/"}})
	wantLifetimeFinding(t, realm, operatorRealm, realm, "accessTokenLifespanForImplicitFlow", "1000")
	setRealm(t, realm, map[string]any{"accessTokenLifespanForImplicitFlow": 900})
	wantLifetimesPass(t, realm, operatorRealm)
}

// What cannot be read is never a pass.
func TestCheckTokenLifetimesFailsWhenItCannotRead(t *testing.T) {
	const missing = "tl-no-such-realm"
	wantLifetimeFinding(t, missing, operatorRealm, missing, "404")
	wantLifetimeFinding(t, "nava", missing, missing, "404")

	target, err := url.Parse(nodeURL())
	if err != nil {
		t.Fatal(err)
	}
	keycloak := httputil.NewSingleHostReverseProxy(target)
	for name, answer := range map[string]struct {
		path, body string
		code       int
	}{
		"clients refused":     {"/admin/realms/nava/clients", `{}`, http.StatusForbidden},
		"no client is listed": {"/admin/realms/nava/clients", `[]`, http.StatusOK},
		// What Keycloak answers an account that may not see the realm.
		"realm without its settings": {"/admin/realms/nava", `{"realm":"nava"}`, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == answer.path {
					w.WriteHeader(answer.code)
					_, _ = w.Write([]byte(answer.body))
					return
				}
				keycloak.ServeHTTP(w, r)
			}))
			defer proxy.Close()
			if out, err := checkLifetimes(t, "nava", operatorRealm, "KEYCLOAK_URL="+proxy.URL); err == nil {
				t.Errorf("the check passed:\n%s", out)
			}
		})
	}
}

func TestCheckTokenLifetimesOnlyReads(t *testing.T) {
	target, err := url.Parse(nodeURL())
	if err != nil {
		t.Fatal(err)
	}
	keycloak := httputil.NewSingleHostReverseProxy(target)
	var mu sync.Mutex
	var reads int
	var writes []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if r.Method == http.MethodGet {
			reads++
		} else {
			writes = append(writes, r.Method+" "+r.URL.Path)
		}
		mu.Unlock()
		keycloak.ServeHTTP(w, r)
	}))
	defer proxy.Close()

	// A realm the step without this option would change.
	const realm = "tl-reads"
	importRealmAs(t, realm, preS23Realm)
	if out, err := checkLifetimes(t, realm, operatorRealm, "KEYCLOAK_URL="+proxy.URL); err != nil {
		t.Errorf("the check failed: %v\n%s", err, out)
	}
	mu.Lock()
	defer mu.Unlock()
	if reads == 0 {
		t.Error("control: no read went through the proxy")
	}
	if len(writes) != 1 || writes[0] != "POST /realms/master/protocol/openid-connect/token" {
		t.Errorf("requests that are no read = %v, want only the sign-in", writes)
	}
}

func TestCheckTokenLifetimesRunsAlone(t *testing.T) {
	for _, other := range []string{"--remove-operators", "--add-operator-web", lockOperatorProfile} {
		out, err := runUpgradeWith(t, "tl-no-such-realm", []string{checkTokenLifetimes, other})
		if err == nil || !strings.Contains(out, "runs alone") {
			t.Errorf("with %s: %v\n%s", other, err, out)
		}
	}
}
