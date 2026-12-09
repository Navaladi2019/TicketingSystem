package keycloak

// CI-C14 (ADR-013 D3): what the shipped realm files may say. The files are
// read as they are; no Keycloak runs.

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/contracttest"
)

const (
	devRealmFile  = "../../../deploy/compose/keycloak/import/realm-nava.json"
	prodRealmFile = "../../../deploy/keycloak/realm-nava.production.json"
)

type realmFile struct {
	Raw     map[string]any
	Policy  contracttest.SessionPolicy
	Clients map[string]map[string]any
}

func readRealm(t *testing.T, path string) realmFile {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := realmFile{Clients: map[string]map[string]any{}}
	if err := json.Unmarshal(b, &r.Raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &r.Policy); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Raw["clients"].([]any) {
		m := c.(map[string]any)
		r.Clients[m["clientId"].(string)] = m
	}
	return r
}

// templateProblems lists what a production realm must not hold.
func templateProblems(r realmFile) []string {
	var out []string
	for id, c := range r.Clients {
		if id == "nava-test" {
			out = append(out, "the nava-test client")
		}
		for _, key := range []string{"redirectUris", "webOrigins"} {
			uris, _ := c[key].([]any)
			for _, u := range uris {
				s, _ := u.(string)
				if strings.Contains(s, "*") || s == "+" || strings.HasPrefix(strings.ToLower(s), "http://") {
					out = append(out, id+" "+key+" "+s)
				}
			}
		}
		if _, ok := c["secret"]; ok {
			out = append(out, id+" ships a secret")
		}
	}
	users, _ := r.Raw["users"].([]any)
	for _, u := range users {
		if _, ok := u.(map[string]any)["credentials"]; ok {
			out = append(out, "a user with credentials")
		}
	}
	return out
}

func TestProductionRealmTemplate(t *testing.T) {
	prod := readRealm(t, prodRealmFile)
	if p := templateProblems(prod); len(p) != 0 {
		t.Errorf("CI-C14: the production template holds %v", p)
	}
	if got := prod.Raw["sslRequired"]; got != "all" {
		t.Errorf("sslRequired = %v, want all", got)
	}
	if want := contracttest.ConsoleSessionPolicy(); prod.Policy != want {
		t.Errorf("session policy = %+v, want %+v", prod.Policy, want)
	}
	// The dev realm is the control: the check must see its wildcard, its
	// http:// URI and its nava-test client.
	dev := strings.Join(templateProblems(readRealm(t, devRealmFile)), "\n")
	for _, want := range []string{"nava-test client", "*", "http://", "secret", "credentials"} {
		if !strings.Contains(dev, want) {
			t.Errorf("the check does not report %q in the dev realm:\n%s", want, dev)
		}
	}
}

// The two files differ only where they must, so a realm change cannot reach one
// and miss the other.
func TestProductionRealmTemplateFollowsTheDevRealm(t *testing.T) {
	dev, prod := readRealm(t, devRealmFile), readRealm(t, prodRealmFile)
	delete(dev.Clients, "nava-test")
	for _, c := range dev.Clients {
		delete(c, "secret")
		c["name"] = strings.Replace(c["name"].(string), " (dev and tests)", "", 1)
	}
	dev.Clients["nava-web"]["redirectUris"], dev.Clients["nava-web"]["webOrigins"] = []any{}, []any{}
	if !reflect.DeepEqual(dev.Clients, prod.Clients) {
		t.Errorf("clients differ:\ndev  %v\nprod %v", dev.Clients, prod.Clients)
	}
	mappings := slices.DeleteFunc(dev.Raw["scopeMappings"].([]any), func(m any) bool { return m.(map[string]any)["client"] == "nava-test" })
	dev.Raw["scopeMappings"] = mappings
	// Production refuses plain HTTP from every address; dev serves it.
	delete(dev.Raw, "sslRequired")
	delete(prod.Raw, "sslRequired")
	// Seed data and what carries the clients is compared above or left out.
	for _, k := range []string{"clients", "users", "groups", "organizations", "identityProviders", "identityProviderMappers"} {
		delete(dev.Raw, k)
		delete(prod.Raw, k)
	}
	if !reflect.DeepEqual(dev.Raw, prod.Raw) {
		t.Error("realm settings, roles, scopes, flows or components differ between the dev realm and the production template")
	}
}
