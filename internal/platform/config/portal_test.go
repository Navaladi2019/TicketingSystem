package config

import (
	"encoding/base64"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func portalEnv() map[string]string {
	return map[string]string{
		"NAVA_PORTAL_DATABASE_URL": "postgres://nava_portal:db-secret@db/nava",
		"NAVA_PORTAL_DOMAIN":       "portal.example",
		"NAVA_TRUSTED_PROXIES":     "10.0.0.0/8, 192.0.2.7",
		"NAVA_PORTAL_SESSION_KEY":  base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))),
		"NAVA_PORTAL_CODE_KEY":     base64.StdEncoding.EncodeToString([]byte(strings.Repeat("c", 32))),
		"NAVA_PORTAL_SMTP_ADDR":    "relay.example:587",
		"NAVA_PORTAL_MAIL_FROM":    "no-reply@portal.example",
	}
}

func loadPortal(env map[string]string) (Portal, error) {
	return LoadPortal(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
}

func TestLoadPortalDefaults(t *testing.T) {
	t.Parallel()
	c, err := loadPortal(portalEnv())
	if err != nil {
		t.Fatal(err)
	}
	if c.PuzzleBits != 18 || c.NewCodesPerDay != 2000 || c.MailAlertPerDay != 20000 || c.SMTPTLS != "starttls" || c.OriginScheme != "https" || c.OriginPort != "" {
		t.Errorf("defaults = bits %d, codes %d, alert %d, tls %q, origin %q %q", c.PuzzleBits, c.NewCodesPerDay, c.MailAlertPerDay, c.SMTPTLS, c.OriginScheme, c.OriginPort)
	}
	if want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.0.2.7/32")}; !slices.Equal(c.TrustedProxies, want) {
		t.Errorf("proxies = %v, want %v", c.TrustedProxies, want)
	}
}

func TestLoadPortalRequires(t *testing.T) {
	t.Parallel()
	for k := range portalEnv() {
		env := portalEnv()
		delete(env, k)
		if _, err := loadPortal(env); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("without %s: err = %v, want it named", k, err)
		}
	}
}

func TestLoadPortalRefusesBadValuesWithoutEchoingThem(t *testing.T) {
	t.Parallel()
	same := portalEnv()["NAVA_PORTAL_SESSION_KEY"]
	for name, set := range map[string][2]string{
		"domain with a dot at the front": {"NAVA_PORTAL_DOMAIN", ".zz-value.example"},
		"domain in upper case":           {"NAVA_PORTAL_DOMAIN", "ZZ-VALUE.example"},
		"domain with a port":             {"NAVA_PORTAL_DOMAIN", "zz-value.example:80"},
		"proxy":                          {"NAVA_TRUSTED_PROXIES", "zz-value"},
		"every address is a proxy":       {"NAVA_TRUSTED_PROXIES", "0.0.0.0/0"},
		"proxy with host bits":           {"NAVA_TRUSTED_PROXIES", "10.1.2.3/8"},
		"short session key":              {"NAVA_PORTAL_SESSION_KEY", "enotdmFsdWU="},
		"short code key":                 {"NAVA_PORTAL_CODE_KEY", "enotdmFsdWU="},
		"one key for both":               {"NAVA_PORTAL_CODE_KEY", same},
		"no bits":                        {"NAVA_PORTAL_PUZZLE_BITS", "0"},
		"too many bits":                  {"NAVA_PORTAL_PUZZLE_BITS", "33"},
		"origin port":                    {"NAVA_PORTAL_ORIGIN_PORT", "zz-value"},
		"origin scheme":                  {"NAVA_PORTAL_ORIGIN_SCHEME", "zz-value"},
		"tls":                            {"NAVA_PORTAL_SMTP_TLS", "zz-value"},
		"admin on the public address":    {"NAVA_ADMIN_ADDR", ":8082"},
	} {
		env := portalEnv()
		maps.Copy(env, map[string]string{set[0]: set[1]})
		_, err := loadPortal(env)
		if err == nil || !strings.Contains(err.Error(), set[0]) || strings.Contains(err.Error(), "zz-value") || strings.Contains(err.Error(), set[1]) && len(set[1]) > 10 {
			t.Errorf("%s: err = %v, want %s named and its value not shown", name, err, set[0])
		}
	}
}
