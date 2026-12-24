package portalcookie_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
)

const tenantText = "6f1c1e0e-3a4b-4c5d-8e9f-0a1b2c3d4e5f"

func testKey(t *testing.T, fill string) portalcookie.Key {
	t.Helper()
	k, err := portalcookie.ParseKey(base64.StdEncoding.EncodeToString([]byte(strings.Repeat(fill, 32))))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// The value is <tenant>.<secret>.<signature>, built here by hand from the
// contract, so nava-core and nava-portal cannot drift together.
func TestParseReadsTheContractsFormat(t *testing.T) {
	t.Parallel()
	secret := []byte(strings.Repeat("s", 32))
	signed := tenantText + "." + base64.RawURLEncoding.EncodeToString(secret)
	mac := hmac.New(sha256.New, []byte(strings.Repeat("k", 32)))
	mac.Write([]byte(signed))
	value := signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	got, ok := testKey(t, "k").Parse(value)
	if !ok || got.TenantID.String() != tenantText || got.TokenHash != sha256.Sum256(secret) {
		t.Errorf("Parse = %+v, %v, want the tenant and SHA-256 of the 32 secret bytes", got, ok)
	}
}

// Our own signature does not make a value good: what it covers must be a
// tenant and a secret in the one spelling.
func TestParseRefusesASignedValueThatIsNoSession(t *testing.T) {
	t.Parallel()
	secret := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("s", 32))) // ends in "M"
	for name, c := range map[string]struct {
		signed string
		ok     bool
	}{
		"a session":           {tenantText + "." + secret, true},
		"no tenant id":        {strings.Repeat("z", 36) + "." + secret, false},
		"the zero tenant":     {uuid.Nil.String() + "." + secret, false},
		"a respelled secret":  {tenantText + "." + secret[:42] + "N", false},
		"a secret not base64": {tenantText + "." + strings.Repeat("!", 43), false},
	} {
		mac := hmac.New(sha256.New, []byte(strings.Repeat("k", 32)))
		mac.Write([]byte(c.signed))
		if got, ok := testKey(t, "k").Parse(c.signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))); ok != c.ok {
			t.Errorf("%s: Parse = %+v, %v, want %v", name, got, ok, c.ok)
		}
	}
}

func TestNewMakesAValueParseAccepts(t *testing.T) {
	t.Parallel()
	k, tenant := testKey(t, "k"), uuid.MustParse(tenantText)
	v1, tok1, err1 := k.New(tenant)
	v2, tok2, err2 := k.New(tenant)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if got, ok := k.Parse(v1); !ok || got != tok1 || got.TenantID != tenant {
		t.Errorf("Parse(New) = %+v, %v, want %+v", got, ok, tok1)
	}
	if v1 == v2 || tok1.TokenHash == tok2.TokenHash {
		t.Error("two sessions share a secret")
	}
	if _, _, err := k.New(uuid.Nil); err == nil {
		t.Error("New made a cookie for no tenant")
	}
	if _, _, err := (portalcookie.Key{}).New(tenant); err == nil {
		t.Error("New signed with no key")
	}
}

func TestParseRefuses(t *testing.T) {
	t.Parallel()
	k := testKey(t, "k")
	value, _, err := k.New(uuid.MustParse(tenantText))
	if err != nil {
		t.Fatal(err)
	}
	p := strings.Split(value, ".")
	if len(p) != 3 {
		t.Fatalf("value has %d parts, want 3", len(p))
	}
	// The last character of 32 bytes in base64url carries 2 unused bits: a
	// lenient decoder accepts four spellings of one signature.
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	last := strings.IndexByte(alphabet, p[2][42])
	respelled := p[2][:42] + string(alphabet[last^1])
	for name, v := range map[string]string{
		"empty":             "",
		"another tenant":    uuid.NewString() + "." + p[1] + "." + p[2],
		"upper-case tenant": strings.ToUpper(p[0]) + "." + p[1] + "." + p[2],
		"another secret":    p[0] + "." + strings.Repeat("A", 43) + "." + p[2],
		"no signature":      p[0] + "." + p[1],
		"empty signature":   p[0] + "." + p[1] + ".",
		"respelled":         p[0] + "." + p[1] + "." + respelled,
		"padded":            value + "=",
		"a fourth part":     value + ".x",
		"a very long value": strings.Repeat("a", 1<<16),
	} {
		if got, ok := k.Parse(v); ok {
			t.Errorf("%s: Parse accepted %+v", name, got)
		}
	}
	if _, ok := testKey(t, "x").Parse(value); ok {
		t.Error("Parse accepted another key's signature")
	}
	if _, ok := (portalcookie.Key{}).Parse(value); ok {
		t.Error("the zero key accepted a value")
	}
}

func TestParseKeyWants32Bytes(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]string{
		"empty": "", "31 bytes": base64.StdEncoding.EncodeToString(make([]byte, 31)),
		"33 bytes": base64.StdEncoding.EncodeToString(make([]byte, 33)), "not base64": strings.Repeat("!", 44),
	} {
		if _, err := portalcookie.ParseKey(s); err == nil {
			t.Errorf("%s: accepted", name)
		} else if s != "" && strings.Contains(err.Error(), s) {
			t.Errorf("%s: the error echoes the key", name)
		}
	}
}

// A key in a logged or printed struct shows nothing of itself.
func TestKeyNeverPrints(t *testing.T) {
	t.Parallel()
	k := testKey(t, "k")
	holder := struct{ Key portalcookie.Key }{k}
	for _, s := range []string{fmt.Sprint(k), fmt.Sprintf("%#v", k), fmt.Sprintf("%+v", holder), fmt.Sprintf("%x", k), fmt.Sprintf("%d", k)} {
		if strings.Contains(s, "kkkk") || strings.Contains(s, "6b6b") || strings.Contains(s, "107") {
			t.Errorf("the key prints as %s", s)
		}
	}
}

func TestCookieAttributes(t *testing.T) {
	t.Parallel()
	c := portalcookie.Cookie("v")
	if c.Name != "__Host-nava_portal" || c.Value != "v" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("Cookie = %+v", c)
	}
	if e := portalcookie.Expired(); e.Name != c.Name || e.MaxAge >= 0 || !e.Secure || e.Path != "/" {
		t.Errorf("Expired = %+v, want the same cookie removed", e)
	}
}
