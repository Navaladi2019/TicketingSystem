package compose

// ADR-016 D11/D12 (S65, TICK-1498): the operator web app's sign-in client and
// the network nava-onboard serves it on.

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/contracttest"
)

func TestOperatorWebClient(t *testing.T) {
	t.Parallel()
	for path, redirects := range map[string][]any{
		// Keycloak fills the placeholder at import, so each stack's realm accepts its own port only.
		devOperatorsRealm:  {"http://localhost:${NAVA_OPERATOR_PORT:18082}/", "http://127.0.0.1:${NAVA_OPERATOR_PORT:18082}/"},
		prodOperatorsRealm: {}, // the installer adds the one exact URI
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			r := readRealm(t, path)
			var web map[string]any
			for _, c := range list(r, "clients") {
				if c["clientId"] == "nava-operator-web" {
					web = c
				}
			}
			if web == nil {
				t.Fatal("no client nava-operator-web")
			}
			for k, want := range map[string]any{
				"publicClient": true, "standardFlowEnabled": true, "directAccessGrantsEnabled": false,
				"implicitFlowEnabled": false, "serviceAccountsEnabled": false, "fullScopeAllowed": false,
			} {
				if web[k] != want {
					t.Errorf("%s = %v, want %v", k, web[k], want)
				}
			}
			if a, _ := web["attributes"].(map[string]any); a["pkce.code.challenge.method"] != "S256" {
				t.Errorf("PKCE S256 is not required: %v", a)
			}
			if got, _ := web["redirectUris"].([]any); !reflect.DeepEqual(got, redirects) {
				t.Errorf("redirectUris = %v, want %v", got, redirects)
			}
			origins := []any{}
			for _, u := range redirects {
				origins = append(origins, strings.TrimSuffix(u.(string), "/"))
			}
			if got, _ := web["webOrigins"].([]any); !reflect.DeepEqual(got, origins) {
				t.Errorf("webOrigins = %v, want %v", got, origins)
			}
			if got, _ := web["defaultClientScopes"].([]any); !reflect.DeepEqual(got, []any{"basic", "roles", "nava-operator-audience", "nava-operator-profile"}) {
				t.Errorf("defaultClientScopes = %v", got)
			}
			mapped := false
			for _, m := range list(r, "scopeMappings") {
				roles, _ := m["roles"].([]any)
				mapped = mapped || m["client"] == "nava-operator-web" && slices.Contains(roles, any("nava-operator"))
			}
			if !mapped {
				t.Error("the nava-operator role is not in the client's scope")
			}
			assertOperatorBrowserFlow(t, r, web)
		})
	}
}

// Password, the operator role, then the code, all three every time: no cookie
// step, so a session made any other way never skips one (RFC-038 D12).
func assertOperatorBrowserFlow(t *testing.T, r, web map[string]any) {
	t.Helper()
	flows := map[any]map[string]any{}
	for _, f := range list(r, "authenticationFlows") {
		flows[f["alias"]] = f
	}
	top, role := flows["nava-operator-browser"], flows["nava-operator-browser-role-check"]
	if top == nil || role == nil {
		t.Fatal("operator browser flow or its role check is missing")
	}
	if ov, _ := web["authenticationFlowBindingOverrides"].(map[string]any); ov["browser"] != top["id"] {
		t.Errorf("browser binding = %v, want %v", ov["browser"], top["id"])
	}
	steps := func(f map[string]any) []string {
		var out []string
		for _, e := range list(f, "authenticationExecutions") {
			name, _ := e["authenticator"].(string)
			if a, ok := e["flowAlias"].(string); ok {
				name = a
			}
			out = append(out, name+" "+e["requirement"].(string))
		}
		return out
	}
	if got, want := steps(top), []string{"auth-username-password-form REQUIRED", "nava-operator-browser-role-check CONDITIONAL", "auth-otp-form REQUIRED"}; !slices.Equal(got, want) {
		t.Errorf("browser flow = %v, want %v", got, want)
	}
	if got, want := steps(role), []string{"conditional-user-role REQUIRED", "deny-access-authenticator REQUIRED"}; !slices.Equal(got, want) {
		t.Errorf("role check = %v, want %v", got, want)
	}
	if e := list(role, "authenticationExecutions"); len(e) > 0 && e[0]["authenticatorConfig"] != "nava-deny-non-operator" {
		t.Errorf("role condition config = %v", e[0]["authenticatorConfig"])
	}
}

// ADR-016 D11: nava-onboard alone is on operator-edge, never on operator (the
// Temporal screen asks for no login), and publishes on 127.0.0.1 only.
func TestKeycloakGetsTheOperatorPort(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Services["keycloak"].Environment["NAVA_OPERATOR_PORT"]; got != "${NAVA_OPERATOR_PORT:-18082}" {
		t.Errorf("keycloak NAVA_OPERATOR_PORT = %q: the realm import cannot follow a moved port", got)
	}
}

// The internal overlay promises that no network has egress.
func TestInternalOverlayClosesOperatorEdge(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("compose.internal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Networks map[string]struct {
			Internal bool `yaml:"internal"`
		} `yaml:"networks"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.Networks["operator-edge"].Internal {
		t.Error("operator-edge is not internal in the overlay")
	}
}

func TestOperatorEdgeNetwork(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]struct {
			Networks yaml.Node `yaml:"networks"`
			Ports    []string  `yaml:"ports"`
		} `yaml:"services"`
		Networks map[string]any `yaml:"networks"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Networks["operator-edge"]; !ok {
		t.Fatal("no network operator-edge")
	}
	for name, s := range doc.Services {
		var nets []string
		_ = s.Networks.Decode(&nets)
		if name != "nava-onboard" && slices.Contains(nets, "operator-edge") {
			t.Errorf("%s joins operator-edge", name)
		}
	}
	onboard := doc.Services["nava-onboard"]
	var nets []string
	if err := onboard.Networks.Decode(&nets); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(nets, []string{"internal", "operator-edge"}) {
		t.Errorf("nava-onboard networks = %v", nets)
	}
	if want := []string{"127.0.0.1:${NAVA_OPERATOR_PORT:-18082}:8081"}; !slices.Equal(onboard.Ports, want) {
		t.Errorf("nava-onboard ports = %v, want %v", onboard.Ports, want)
	}
}

// ADR-016 D12: operators' refresh tokens and sessions are limited as nava-web's
// are (ADR-013 D3), in both environments.
func TestOperatorsRealmSessionLimitsAreNavaWebs(t *testing.T) {
	t.Parallel()
	for _, path := range []string{devOperatorsRealm, prodOperatorsRealm, devCustomersRealm, prodCustomersRealm} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var got contracttest.SessionPolicy
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if want := contracttest.ConsoleSessionPolicy(); got != want {
			t.Errorf("%s: session policy = %+v, want %+v", path, got, want)
		}
	}
}
