package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
)

// TestComposePublishesNoAdminPort: the admin listener has no auth, so no
// compose file may publish its port. The only mention allowed is the
// container's own healthcheck URL.
func TestComposePublishesNoAdminPort(t *testing.T) {
	t.Parallel()
	for _, f := range []string{"../../compose.yaml", "../../deploy/compose/compose.internal.yaml"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			code, _, _ := strings.Cut(line, "#")
			if strings.Contains(code, "9090") && !strings.Contains(code, "http://127.0.0.1:9090/") {
				t.Errorf("%s:%d mentions the admin port: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// composeEnv is a service's environment from a compose file, with
// ${VAR:-default} resolved to its default.
func composeEnv(t *testing.T, file, service string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]struct {
			Environment map[string]any `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for k, v := range doc.Services[service].Environment {
		s := fmt.Sprint(v)
		out[k] = composeDefault.ReplaceAllString(s, "$1")
	}
	return out
}

var composeDefault = regexp.MustCompile(`\$\{[A-Za-z_]+:-([^}]*)\}`)

// TestComposeKeycloakIssuerPinned (TICK-160): Keycloak's issuer is a fixed
// URL, not the request Host, and nava-core trusts exactly that one issuer.
// Proxy headers are on only with trusted proxy addresses.
func TestComposeKeycloakIssuerPinned(t *testing.T) {
	t.Parallel()
	kc := composeEnv(t, "../../compose.yaml", "keycloak")
	host := kc["KC_HOSTNAME"]
	u, err := url.Parse(host)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
		t.Fatalf("KC_HOSTNAME = %q, want the full public URL (scheme://host[:port])", host)
	}
	if kc["KC_HOSTNAME_STRICT"] != "true" {
		t.Errorf("KC_HOSTNAME_STRICT = %q, want true", kc["KC_HOSTNAME_STRICT"])
	}
	// The host is what a browser reaches: front-channel URLs (login redirects)
	// are built from it. It must be the published port, not a service name.
	if got, want := u.Host, "localhost:"+publishedKeycloakPort(t); got != want {
		t.Errorf("KC_HOSTNAME host = %q, want the host-published address %q", got, want)
	}
	// Dynamic back-channel URLs keep discovery's token and JWKS endpoints on
	// the host the caller used, so they stay reachable inside the network.
	// iss does not follow it: it stays KC_HOSTNAME.
	if kc["KC_HOSTNAME_BACKCHANNEL_DYNAMIC"] != "true" {
		t.Errorf("KC_HOSTNAME_BACKCHANNEL_DYNAMIC = %q, want true", kc["KC_HOSTNAME_BACKCHANNEL_DYNAMIC"])
	}
	core := composeEnv(t, "../../compose.yaml", "nava-core")
	// TICK-657: the allocator pool has PgBouncer's nava_alloc entry, a server
	// pool of its own; nava-core does not start without it.
	if alloc, err := url.Parse(core["NAVA_ALLOCATOR_DATABASE_URL"]); err != nil || alloc.Path != "/nava_alloc" || alloc.User.Username() != "nava_app" {
		t.Errorf("NAVA_ALLOCATOR_DATABASE_URL: want nava_app on PgBouncer's /nava_alloc entry")
	}
	if got, want := core["NAVA_OIDC_ISSUERS"], host+"/realms/nava"; got != want {
		t.Errorf("NAVA_OIDC_ISSUERS = %q, want exactly %q", got, want)
	}
	fb, err := url.Parse(core["NAVA_OIDC_FETCH_BASE_URL"])
	if err != nil || fb.Host == "" || (fb.Path != "" && fb.Path != "/") {
		t.Errorf("NAVA_OIDC_FETCH_BASE_URL = %q, want scheme://host[:port]", core["NAVA_OIDC_FETCH_BASE_URL"])
	} else if fb.Host == u.Host {
		t.Error("NAVA_OIDC_FETCH_BASE_URL is the browser address: nava-core cannot reach it from inside the network")
	}
	// nava-onboard also validates tokens: it trusts the same one issuer,
	// fetches keys from the back channel, and writes that issuer to the
	// tenant binding (TICK-278).
	ob := composeEnv(t, "../../compose.yaml", "nava-onboard")
	// ADR-016 D12: nava-onboard alone also trusts the operators' realm.
	if got, want := ob["NAVA_OIDC_ISSUERS"], host+"/realms/nava,"+host+"/realms/nava-operators"; got != want {
		t.Errorf("nava-onboard NAVA_OIDC_ISSUERS = %q, want exactly %q", got, want)
	}
	if got := ob["NAVA_OIDC_FETCH_BASE_URL"]; got != core["NAVA_OIDC_FETCH_BASE_URL"] {
		t.Errorf("nava-onboard NAVA_OIDC_FETCH_BASE_URL = %q, want %q", got, core["NAVA_OIDC_FETCH_BASE_URL"])
	}
	if got, want := ob["NAVA_ONBOARD_ISSUER"], host+"/realms/nava"; got != want {
		t.Errorf("NAVA_ONBOARD_ISSUER = %q, want the pinned issuer %q", got, want)
	}
	if iss, _, _ := strings.Cut(ob["NAVA_OPERATORS"], "|"); iss != host+"/realms/nava-operators" {
		t.Errorf("NAVA_OPERATORS issuer = %q, want the operators' realm %q", iss, host+"/realms/nava-operators")
	}
}

// publishedKeycloakPort is the host port compose.yaml publishes Keycloak on
// (KEYCLOAK_PORT's default), the one KC_HOSTNAME must name.
func publishedKeycloakPort(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]struct {
			Ports []string `yaml:"ports"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, p := range doc.Services["keycloak"].Ports {
		p = composeDefault.ReplaceAllString(p, "$1")
		if parts := strings.Split(p, ":"); len(parts) == 3 && parts[2] == "8080" {
			return parts[1]
		}
	}
	t.Fatal("keycloak publishes no port for 8080")
	return ""
}

// TestKeycloakProxyHeadersNeedTrustedAddresses: a proxy-header setting without
// trusted proxy addresses lets any client forge X-Forwarded-Host.
func TestKeycloakProxyHeadersNeedTrustedAddresses(t *testing.T) {
	t.Parallel()
	if err := checkKeycloakProxy(composeEnv(t, "../../compose.yaml", "keycloak")); err != nil {
		t.Error(err)
	}
	cases := []struct {
		name string
		env  map[string]string
		bad  bool
	}{
		{"none", map[string]string{}, false},
		{"headers with trusted", map[string]string{"KC_PROXY_HEADERS": "xforwarded", "KC_PROXY_TRUSTED_ADDRESSES": "10.0.0.0/8"}, false},
		{"headers alone", map[string]string{"KC_PROXY_HEADERS": "xforwarded"}, true},
		{"forwarded alone", map[string]string{"KC_PROXY_HEADERS": "forwarded"}, true},
		{"legacy proxy alone", map[string]string{"KC_PROXY": "edge"}, true},
		{"trusted alone", map[string]string{"KC_PROXY_TRUSTED_ADDRESSES": "10.0.0.0/8"}, true},
		{"empty trusted", map[string]string{"KC_PROXY_HEADERS": "xforwarded", "KC_PROXY_TRUSTED_ADDRESSES": " "}, true},
	}
	for _, c := range cases {
		if err := checkKeycloakProxy(c.env); (err != nil) != c.bad {
			t.Errorf("%s: err = %v, want error %v", c.name, err, c.bad)
		}
	}
}

func checkKeycloakProxy(env map[string]string) error {
	headers := strings.TrimSpace(env["KC_PROXY_HEADERS"]) != "" || strings.TrimSpace(env["KC_PROXY"]) != ""
	trusted := strings.TrimSpace(env["KC_PROXY_TRUSTED_ADDRESSES"]) != ""
	if headers != trusted {
		return errors.New("KC_PROXY_HEADERS and KC_PROXY_TRUSTED_ADDRESSES must be set together")
	}
	return nil
}

// TestComposePublishesOnlyAllowedUIs (TICK-330): a compose file publishes only
// the ports a browser or curl on the developer's machine needs, each bound to
// 127.0.0.1. The OTLP ports (4317, 4318), the Collector health check (13133)
// and every other service port stay on the compose networks. Publishing a new
// port means adding it here on purpose.
func TestComposePublishesOnlyAllowedUIs(t *testing.T) {
	t.Parallel()
	allowed := map[string]string{ // service -> container port
		"keycloak":     "8080",
		"nava-core":    "8080",
		"nava-onboard": "8081", // the operator web app and API (ADR-016 D11)
		"openobserve":  "5080",
		"prometheus":   "9091",
		"alertmanager": "9093", // sends the outage emails (ADR-027 D7)
	}
	for _, f := range []string{"../../compose.yaml", "../../deploy/compose/compose.internal.yaml"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Services map[string]struct {
				Ports []string `yaml:"ports"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		for name, svc := range doc.Services {
			for _, p := range svc.Ports {
				p = composeDefault.ReplaceAllString(p, "$1")
				parts := strings.Split(p, ":")
				if len(parts) != 3 || parts[0] != "127.0.0.1" {
					t.Errorf("%s: %s publishes %q, want 127.0.0.1:<host>:<container>", f, name, p)
					continue
				}
				if want, ok := allowed[name]; !ok || parts[2] != want {
					t.Errorf("%s: %s publishes container port %s, not in the allowlist", f, name, parts[2])
				}
			}
		}
	}
}

// TestComposeNavaCoreHasCursorKeyring (TICK-390): without a cursor keyring
// nava-core answers GET /api/v1/entity-types 501, so the compose service must
// pass keys that the configuration loader accepts.
func TestComposeNavaCoreHasCursorKeyring(t *testing.T) {
	t.Parallel()
	env := composeEnv(t, "../../compose.yaml", "nava-core")
	for _, k := range []string{"NAVA_CURSOR_KEYS", "NAVA_CURSOR_ACTIVE_KEY_ID"} {
		if env[k] == "" {
			t.Fatalf("compose nava-core does not set %s", k)
		}
	}
	cfg, err := config.Load(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})
	if err != nil {
		t.Fatalf("config.Load with the compose nava-core environment: %v", err)
	}
	if len(cfg.Cursor.Keys) == 0 || cfg.Cursor.ActiveKeyID == "" {
		t.Errorf("compose nava-core yields no cursor keyring: %+v", cfg.Cursor.ActiveKeyID)
	}
}

// TestComposeAuditReaderDSNOnNavaCoreOnly (ADR-004-A1 A1-6, PLAN-005-A1
// D-A1-6): nava-core gets the audit reader's DSN, logging in as
// nava_audit_reader through PgBouncer, and LoadAuditReader accepts it; no
// other service has it, nava-worker and nava-relay included. db-roles has
// the role's password (A1-11).
func TestComposeAuditReaderDSNOnNavaCoreOnly(t *testing.T) {
	t.Parallel()
	core := composeEnv(t, "../../compose.yaml", "nava-core")
	dsn := core[config.AuditReaderDatabaseURLKey]
	u, err := url.Parse(dsn)
	if err != nil || u.User.Username() != "nava_audit_reader" || u.Hostname() != "pgbouncer" {
		t.Fatalf("compose nava-core %s = %q, want nava_audit_reader through pgbouncer", config.AuditReaderDatabaseURLKey, dsn)
	}
	if _, err := config.LoadAuditReader(func(k string) (string, bool) { v, ok := core[k]; return v, ok }); err != nil {
		t.Errorf("LoadAuditReader with the compose nava-core environment: %v", err)
	}
	b, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"nava-worker", "nava-relay"} {
		if _, ok := doc.Services[s]; !ok {
			t.Fatalf("compose.yaml has no %s service", s)
		}
	}
	for s := range doc.Services {
		if s == "nava-core" {
			continue
		}
		if v, ok := composeEnv(t, "../../compose.yaml", s)[config.AuditReaderDatabaseURLKey]; ok {
			t.Errorf("compose %s sets %s = %q; only nava-core may hold the reader's DSN", s, config.AuditReaderDatabaseURLKey, v)
		}
	}
	for _, f := range []string{"../../compose.yaml", "../../deploy/compose/compose.internal.yaml", "../../deploy/compose/compose.test.yaml", "../../deploy/compose/compose.ci.yaml"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if f != "../../compose.yaml" && strings.Contains(string(b), config.AuditReaderDatabaseURLKey) {
			t.Errorf("%s sets %s; only compose.yaml's nava-core may", f, config.AuditReaderDatabaseURLKey)
		}
	}
	if pw := composeEnv(t, "../../compose.yaml", "db-roles")["DBROLES_PASSWORD_NAVA_AUDIT_READER"]; pw == "" {
		t.Errorf("compose db-roles has no DBROLES_PASSWORD_NAVA_AUDIT_READER; db-roles fails closed without it")
	} else if !strings.Contains(dsn, ":"+pw+"@") {
		t.Errorf("the nava-core reader DSN does not carry db-roles' nava_audit_reader password")
	}
}
