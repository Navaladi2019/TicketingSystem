package config_test

import (
	"encoding/base64"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
)

func portalEnv(change map[string]string) map[string]string {
	m := map[string]string{
		"NAVA_PORTAL_DOMAIN":      "Portal.Example.com",
		"NAVA_PORTAL_SESSION_KEY": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))),
		"NAVA_PORTAL_CODE_KEY":    base64.StdEncoding.EncodeToString([]byte(strings.Repeat("c", 32))),
		"NAVA_TRUSTED_PROXIES":    "10.1.2.3/8, fd00::/8",
	}
	maps.Copy(m, change)
	return m
}

func TestLoadPortal(t *testing.T) {
	t.Parallel()
	p := mustLoad(t, portalEnv(map[string]string{"NAVA_PORTAL_ORIGIN_SCHEME": "http", "NAVA_PORTAL_ORIGIN_PORT": "18090"})).Portal
	if p.Rules.Domain != "portal.example.com" || p.Key.IsZero() || p.Rules.OriginScheme != "http" || p.Rules.OriginPort != "18090" ||
		!slices.Equal(p.Rules.TrustedProxies, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}) {
		t.Fatalf("Portal = %+v", p)
	}
	if p := mustLoad(t, portalEnv(nil)).Portal; p.Rules.OriginScheme != "" || p.Rules.OriginPort != "" {
		t.Errorf("Portal = %+v, want the origin left to its default", p)
	}
	want, err := guestcode.ParseKey(portalEnv(nil)["NAVA_PORTAL_CODE_KEY"])
	if err != nil {
		t.Fatal(err)
	}
	if p.CodeKey.IsZero() {
		t.Fatal("no code key")
	}
	if tenant := uuid.New(); p.CodeKey.Subject(tenant, "0123456789AB") != want.Subject(tenant, "0123456789AB") {
		t.Error("the code key is not the one NAVA_PORTAL_CODE_KEY holds")
	}
}

// With no domain there are no portal addresses, whatever else is set.
func TestLoadPortalUnsetIsOff(t *testing.T) {
	t.Parallel()
	for _, m := range []map[string]string{nil, {"NAVA_PORTAL_DOMAIN": ""}, portalEnv(map[string]string{"NAVA_PORTAL_DOMAIN": ""}),
		{"NAVA_PORTAL_CODE_KEY": "c2VjcmV0"}} {
		if p := mustLoad(t, m).Portal; p.Rules.Domain != "" || !p.CodeKey.IsZero() {
			t.Errorf("Portal = %+v", p)
		}
	}
}

func TestLoadPortalRefusals(t *testing.T) {
	t.Parallel()
	same := portalEnv(nil)["NAVA_PORTAL_SESSION_KEY"]
	// The last character of 32 bytes holds 2 unused bits, which decoding drops.
	respelled := same[:42] + string(same[42]+1) + "="
	for name, c := range map[string]struct{ key, value string }{
		"no code key":         {"NAVA_PORTAL_CODE_KEY", ""},
		"short code key":      {"NAVA_PORTAL_CODE_KEY", "c2VjcmV0"},
		"code key not base64": {"NAVA_PORTAL_CODE_KEY", "not-base64!"},
		"one key for both":    {"NAVA_PORTAL_CODE_KEY", same},
		"one key respelled":   {"NAVA_PORTAL_CODE_KEY", respelled},
		"no key":              {"NAVA_PORTAL_SESSION_KEY", ""},
		"short key":           {"NAVA_PORTAL_SESSION_KEY", "c2VjcmV0"},
		"no proxies":          {"NAVA_TRUSTED_PROXIES", ""},
		"an address":          {"NAVA_TRUSTED_PROXIES", "10.1.2.3"},
		"everyone":            {"NAVA_TRUSTED_PROXIES", "10.0.0.0/8,0.0.0.0/0"},
		"everyone, IPv6":      {"NAVA_TRUSTED_PROXIES", "::/0"},
		"domain with port":    {"NAVA_PORTAL_DOMAIN", "portal.test:80"},
		"domain with a dot":   {"NAVA_PORTAL_DOMAIN", ".portal.test"},
		"one label":           {"NAVA_PORTAL_DOMAIN", "localhost"},
		"scheme":              {"NAVA_PORTAL_ORIGIN_SCHEME", "ftp"},
		"port":                {"NAVA_PORTAL_ORIGIN_PORT", "70000"},
	} {
		_, err := loadErr(portalEnv(map[string]string{c.key: c.value}))
		if err == nil || !strings.Contains(err.Error(), c.key) {
			t.Errorf("%s: err = %v, want one naming %s", name, err, c.key)
		} else if c.value != "" && strings.Contains(strings.ReplaceAll(err.Error(), c.key, ""), c.value) {
			t.Errorf("%s: the error echoes the value: %v", name, err)
		}
	}
}
