package config_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
)

func onboardEnv() map[string]string {
	return map[string]string{
		"NAVA_DATABASE_URL":             "postgres://nava_app:p@db/nava",
		"NAVA_ONBOARD_DATABASE_URL":     "postgres://nava_onboard:onboard-pw@db/nava",
		"NAVA_TENANT_LIST_DATABASE_URL": "postgres://nava_tenant_list:list-pw@db/nava",
		"NAVA_OIDC_ISSUERS":             "http://kc/realms/nava,http://kc/realms/nava-operators",
		"NAVA_ONBOARD_ISSUER":           "http://kc/realms/nava",
		"NAVA_OPERATORS":                "http://kc/realms/nava-operators|op-1",
		"NAVA_KEYCLOAK_URL":             "http://kc",
		"NAVA_DIRECTORY_CLIENT_ID":      "dir",
		"NAVA_DIRECTORY_CLIENT_SECRET":  "dir-secret",
		"NAVA_ONBOARD_CLIENT_ID":        "onb",
		"NAVA_ONBOARD_CLIENT_SECRET":    "onboard-secret-value",
		"NAVA_FIRST_PARTY_CLIENTS":      "nava-web,nava-api",
	}
}

func lookup(m map[string]string) config.LookupFunc {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestLoadOnboard(t *testing.T) {
	cfg, err := config.LoadOnboard(lookup(onboardEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.KeycloakRealm != "nava" || len(cfg.Operators) != 1 || cfg.Operators[0].Subject != "op-1" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestLoadOnboardRequiresEverything(t *testing.T) {
	for k := range onboardEnv() {
		t.Run(k, func(t *testing.T) {
			env := onboardEnv()
			delete(env, k)
			_, err := config.LoadOnboard(lookup(env))
			if err == nil || !strings.Contains(err.Error(), k) || strings.Contains(err.Error(), "onboard-secret-value") {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestLoadOnboardRejectsBadOperatorsAndIssuer(t *testing.T) {
	env := onboardEnv()
	env["NAVA_OPERATORS"] = "no-pipe"
	if _, err := config.LoadOnboard(lookup(env)); err == nil {
		t.Error("want error for malformed operators")
	}
	env = onboardEnv()
	env["NAVA_ONBOARD_ISSUER"] = "http://other/realms/x"
	if _, err := config.LoadOnboard(lookup(env)); err == nil {
		t.Error("want error for an issuer outside NAVA_OIDC_ISSUERS")
	}
}

// The tenant-serving process never reads the onboarding secret or the
// nava_onboard database URL: Load ignores both, and nothing of them reaches
// the Config it returns (T21 / S2).
func TestLoadIgnoresOnboardingSecrets(t *testing.T) {
	env := onboardEnv()
	cfg, err := config.Load(lookup(env))
	if err != nil {
		t.Fatal(err)
	}
	dump := fmt.Sprintf("%+v", cfg)
	for _, secret := range []string{"onboard-secret-value", "onboard-pw", "list-pw", "dir-secret"} {
		if strings.Contains(dump, secret) {
			t.Errorf("Config carries %q", secret)
		}
	}
	// A malformed value is not even parsed: nava-core does not read the variable.
	env["NAVA_ONBOARD_DATABASE_URL"] = "not a url"
	if _, err := config.Load(lookup(env)); err != nil {
		t.Errorf("Load read NAVA_ONBOARD_DATABASE_URL: %v", err)
	}
	env["NAVA_TENANT_LIST_DATABASE_URL"] = "not a url"
	if _, err := config.Load(lookup(env)); err != nil {
		t.Errorf("Load read NAVA_TENANT_LIST_DATABASE_URL: %v", err)
	}
}

func TestLoadOnboardInviteTTL(t *testing.T) {
	cfg, err := config.LoadOnboard(lookup(onboardEnv()))
	if err != nil || cfg.InviteTTL != config.DefaultInviteTTL {
		t.Fatalf("default: %v, %v", cfg.InviteTTL, err)
	}
	env := onboardEnv()
	env["NAVA_INVITE_TTL"] = "24h"
	if cfg, err = config.LoadOnboard(lookup(env)); err != nil || cfg.InviteTTL.Hours() != 24 {
		t.Fatalf("24h: %v, %v", cfg.InviteTTL, err)
	}
	for _, bad := range []string{"0s", "-1h", "721h", "soon"} {
		env["NAVA_INVITE_TTL"] = bad
		if _, err := config.LoadOnboard(lookup(env)); err == nil {
			t.Errorf("NAVA_INVITE_TTL=%q accepted", bad)
		}
	}
}

// NAVA_OIDC_FETCH_BASE_URL is the optional back channel (TICK-278): read,
// trimmed, and refused when it is not a plain base URL.
func TestLoadOnboardFetchBaseURL(t *testing.T) {
	cfg, err := config.LoadOnboard(lookup(onboardEnv()))
	if err != nil || cfg.OIDCFetchBaseURL != "" {
		t.Fatalf("unset: %q, %v", cfg.OIDCFetchBaseURL, err)
	}
	env := onboardEnv()
	env["NAVA_OIDC_FETCH_BASE_URL"] = "http://keycloak:8080/"
	if cfg, err = config.LoadOnboard(lookup(env)); err != nil || cfg.OIDCFetchBaseURL != "http://keycloak:8080" {
		t.Errorf("set: %q, %v", cfg.OIDCFetchBaseURL, err)
	}
	for _, bad := range []string{"http://keycloak:8080/realms/nava", "http://keycloak:8080?x=1", "http://keycloak:8080/realms/nava?x=1"} {
		env["NAVA_OIDC_FETCH_BASE_URL"] = bad
		if _, err = config.LoadOnboard(lookup(env)); err == nil {
			t.Errorf("NAVA_OIDC_FETCH_BASE_URL=%q accepted", bad)
		}
	}
}

func TestLoadOnboardDevIdPHosts(t *testing.T) {
	cfg, err := config.LoadOnboard(lookup(onboardEnv()))
	if err != nil || len(cfg.DevIdPHosts) != 0 {
		t.Fatalf("default: hosts=%v err=%v, want none", cfg.DevIdPHosts, err)
	}
	env := onboardEnv()
	env["NAVA_ONBOARD_DEV_IDP_HOSTS"] = "Keycloak:8080, localhost:18081"
	cfg, err = config.LoadOnboard(lookup(env))
	if err != nil || len(cfg.DevIdPHosts) != 2 || cfg.DevIdPHosts[0] != "keycloak:8080" || cfg.DevIdPHosts[1] != "localhost:18081" {
		t.Fatalf("hosts=%v err=%v", cfg.DevIdPHosts, err)
	}
	for _, bad := range []string{"10.0.0.0/8", "*.internal", "http://keycloak:8080", "keycloak/x", "a,,b", "u@keycloak", "a b"} {
		env["NAVA_ONBOARD_DEV_IDP_HOSTS"] = bad
		if _, err := config.LoadOnboard(lookup(env)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// ADR-016 D12: an operator entry in the customers' issuer is refused at start.
func TestLoadOnboardRefusesOperatorInCustomersIssuer(t *testing.T) {
	env := onboardEnv()
	env["NAVA_OIDC_ISSUERS"] = "http://kc/realms/nava,http://kc/realms/nava-operators"
	env["NAVA_OPERATORS"] = "http://kc/realms/nava-operators|op-1"
	if _, err := config.LoadOnboard(lookup(env)); err != nil {
		t.Fatalf("operators realm entry refused: %v", err)
	}
	env["NAVA_OPERATORS"] = "http://kc/realms/nava-operators|op-1,http://kc/realms/nava|op-2"
	_, err := config.LoadOnboard(lookup(env))
	if err == nil || !strings.Contains(err.Error(), "NAVA_OPERATORS") {
		t.Fatalf("err = %v, want a NAVA_OPERATORS refusal", err)
	}
	if strings.Contains(err.Error(), "op-2") {
		t.Errorf("error echoes the subject: %v", err)
	}
}

// NAVA_BUILD_ID is the operator web app's build id (ADR-016 D11), as for
// nava-core's console.
func TestLoadOnboardBuildID(t *testing.T) {
	vars := onboardEnv()
	cfg, err := config.LoadOnboard(env(vars))
	if err != nil || cfg.BuildID != "" {
		t.Fatalf("default: %q, %v", cfg.BuildID, err)
	}
	vars["NAVA_BUILD_ID"] = "abc123"
	if cfg, err = config.LoadOnboard(env(vars)); err != nil || cfg.BuildID != "abc123" {
		t.Errorf("set: %q, %v", cfg.BuildID, err)
	}
}

func TestLoadOnboardPortalDomain(t *testing.T) {
	env := onboardEnv()
	if cfg, err := config.LoadOnboard(lookup(env)); err != nil || cfg.PortalDomain != "" {
		t.Errorf("unset: %q, %v, want empty", cfg.PortalDomain, err)
	}
	env["NAVA_PORTAL_DOMAIN"] = "support.example.com"
	if cfg, err := config.LoadOnboard(lookup(env)); err != nil || cfg.PortalDomain != "support.example.com" {
		t.Errorf("PortalDomain = %q, %v", cfg.PortalDomain, err)
	}
	for _, bad := range []string{"localhost", "Support.example.com", ".example.com", "example.com.", "example.com:443", "https://example.com", "*.example.com"} {
		env["NAVA_PORTAL_DOMAIN"] = bad
		if _, err := config.LoadOnboard(lookup(env)); err == nil {
			t.Errorf("NAVA_PORTAL_DOMAIN=%q accepted", bad)
		}
	}
}
