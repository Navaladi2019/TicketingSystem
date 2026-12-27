package config

import (
	"encoding/base64"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func serviceEnv() map[string]string {
	return map[string]string{
		"NAVA_PORTAL_DATABASE_URL": "postgres://nava_portal:db-secret@db/nava",
		"NAVA_PORTAL_DOMAIN":       "portal.example",
		"NAVA_TRUSTED_PROXIES":     "10.0.0.0/8, 192.0.2.7/32",
		"NAVA_PORTAL_SESSION_KEY":  base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))),
		"NAVA_PORTAL_CODE_KEY":     base64.StdEncoding.EncodeToString([]byte(strings.Repeat("c", 32))),
		"NAVA_PORTAL_SMTP_ADDR":    "relay.example:587",
		"NAVA_PORTAL_MAIL_FROM":    "no-reply@portal.example",
	}
}

func loadPortalService(env map[string]string) (PortalService, error) {
	return LoadPortalService(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
}

func TestLoadPortalServiceDefaults(t *testing.T) {
	t.Parallel()
	c, err := loadPortalService(serviceEnv())
	if err != nil {
		t.Fatal(err)
	}
	if c.PuzzleBits != 18 || c.NewCodesPerDay != 2000 || c.MailAlertPerDay != 20000 || c.SMTPTLS != "starttls" || c.Portal.Rules.OriginScheme != "" || c.Portal.Rules.OriginPort != "" || c.Portal.Key.IsZero() {
		t.Errorf("defaults = bits %d, codes %d, alert %d, tls %q, portal %+v", c.PuzzleBits, c.NewCodesPerDay, c.MailAlertPerDay, c.SMTPTLS, c.Portal)
	}
	if want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.0.2.7/32")}; !slices.Equal(c.Portal.Rules.TrustedProxies, want) {
		t.Errorf("proxies = %v, want %v", c.Portal.Rules.TrustedProxies, want)
	}
}

func TestLoadPortalServiceRequires(t *testing.T) {
	t.Parallel()
	for k := range serviceEnv() {
		env := serviceEnv()
		delete(env, k)
		if _, err := loadPortalService(env); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("without %s: err = %v, want it named", k, err)
		}
	}
}

// nava-core reads the code key too, in the same package: nava-portal still
// says once that it is missing.
func TestLoadPortalServiceReportsAMissingCodeKeyOnce(t *testing.T) {
	t.Parallel()
	env := serviceEnv()
	delete(env, "NAVA_PORTAL_CODE_KEY")
	if _, err := loadPortalService(env); err == nil || strings.Count(err.Error(), "NAVA_PORTAL_CODE_KEY") != 1 {
		t.Errorf("err = %v, want NAVA_PORTAL_CODE_KEY named once", err)
	}
}

func TestLoadPortalServiceRefusesBadValuesWithoutEchoingThem(t *testing.T) {
	t.Parallel()
	same := serviceEnv()["NAVA_PORTAL_SESSION_KEY"]
	// The last character of 32 bytes holds 2 unused bits, which decoding drops.
	respelled := same[:42] + string(same[42]+1) + "="
	for name, set := range map[string][2]string{
		"domain with a dot at the front": {"NAVA_PORTAL_DOMAIN", ".zz-value.example"},
		"domain with a port":             {"NAVA_PORTAL_DOMAIN", "zz-value.example:80"},
		"proxy":                          {"NAVA_TRUSTED_PROXIES", "zz-value"},
		"every address is a proxy":       {"NAVA_TRUSTED_PROXIES", "0.0.0.0/0"},
		"bare proxy address":             {"NAVA_TRUSTED_PROXIES", "192.0.2.7"},
		"short session key":              {"NAVA_PORTAL_SESSION_KEY", "enotdmFsdWU="},
		"short code key":                 {"NAVA_PORTAL_CODE_KEY", "enotdmFsdWU="},
		"one key for both":               {"NAVA_PORTAL_CODE_KEY", same},
		"one key spelled two ways":       {"NAVA_PORTAL_CODE_KEY", respelled},
		"no bits":                        {"NAVA_PORTAL_PUZZLE_BITS", "0"},
		"too many bits":                  {"NAVA_PORTAL_PUZZLE_BITS", "33"},
		"origin port":                    {"NAVA_PORTAL_ORIGIN_PORT", "zz-value"},
		"origin scheme":                  {"NAVA_PORTAL_ORIGIN_SCHEME", "zz-value"},
		"tls":                            {"NAVA_PORTAL_SMTP_TLS", "zz-value"},
		"admin on the public address":    {"NAVA_ADMIN_ADDR", ":8082"},
		"stand-in company over https":    {"NAVA_PORTAL_DEV_IDP_HOSTS", "zz-value:1=keycloak:8080"},
	} {
		env := serviceEnv()
		maps.Copy(env, map[string]string{set[0]: set[1]})
		_, err := loadPortalService(env)
		if err == nil || !strings.Contains(err.Error(), set[0]) || strings.Contains(err.Error(), "zz-value") || strings.Contains(err.Error(), set[1]) && len(set[1]) > 10 {
			t.Errorf("%s: err = %v, want %s named and its value not shown", name, err, set[0])
		}
	}
}

func TestLoadPortalServiceCompanies(t *testing.T) {
	t.Parallel()
	env := serviceEnv()
	c, err := loadPortalService(env)
	if err != nil || c.ClientSecretsDir != "" || c.DevIdPHosts != nil {
		t.Errorf("defaults = %q, %v, %v", c.ClientSecretsDir, c.DevIdPHosts, err)
	}
	env["NAVA_PORTAL_CLIENT_SECRETS_DIR"] = "/run/secrets/companies"
	env["NAVA_PORTAL_ORIGIN_SCHEME"] = "http"
	env["NAVA_PORTAL_DEV_IDP_HOSTS"] = "localhost:18081=keycloak:8080,idp.test=127.0.0.1:1"
	c, err = loadPortalService(env)
	want := []DevIdPHost{{"localhost:18081", "keycloak:8080"}, {"idp.test", "127.0.0.1:1"}}
	if err != nil || c.ClientSecretsDir != "/run/secrets/companies" || !slices.Equal(c.DevIdPHosts, want) {
		t.Errorf("set = %q, %v, %v", c.ClientSecretsDir, c.DevIdPHosts, err)
	}
	for _, bad := range []string{"zz-value", "zz-value=", "=keycloak:8080", "zz-value=keycloak", "zz-value=keycloak:", "https://zz-value=keycloak:8080", "zz-value=keycloak:8080,", "a=b:1=zz-value:2"} {
		env["NAVA_PORTAL_DEV_IDP_HOSTS"] = bad
		if _, err := loadPortalService(env); err == nil || !strings.Contains(err.Error(), "NAVA_PORTAL_DEV_IDP_HOSTS") || strings.Contains(err.Error(), "zz-value") {
			t.Errorf("%q: err = %v, want the setting named and its value not shown", bad, err)
		}
	}
}
