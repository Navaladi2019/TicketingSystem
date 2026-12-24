package portal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNewCode(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for range 200 {
		c := newCode()
		if len(c) != 8 || strings.Trim(c, codeAlphabet) != "" {
			t.Fatalf("newCode() = %q, want 8 characters of %s", c, codeAlphabet)
		}
		seen[c] = true
	}
	if len(seen) != 200 {
		t.Errorf("%d different codes in 200", len(seen))
	}
	if len(codeAlphabet) != 32 || strings.ContainsAny(codeAlphabet, "ILOU") {
		t.Errorf("alphabet %q, want 32 characters with no look-alikes", codeAlphabet)
	}
}

func TestReadCode(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"7KQ4M2XR": "7KQ4M2XR", "7kq4m2xr": "7KQ4M2XR", " 7kq4-m2xr ": "7KQ4M2XR", "oilOIL00": "01101100",
		"": "", "7KQ4M2X": "", "7KQ4M2XRR": "", "7KQ4M2XU": "", "7KQ4M2XR" + strings.Repeat(" ", 24): "7KQ4M2XR", "7KQ4M2XR" + strings.Repeat(" ", 25): "", "7KQ4M2X\u00e9": "",
	} {
		if got := readCode(in); got != want {
			t.Errorf("readCode(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every part changes the HMAC, so a code works only where it was sent.
func TestCodeHMACCoversEveryPart(t *testing.T) {
	t.Parallel()
	k, tenant, challenge := testCodeKey(t, "k"), uuid.New(), uuid.New()
	seen := map[[32]byte]string{}
	for name, mac := range map[string][32]byte{
		"base":              k.codeHMAC(tenant, challenge, "a+x@d.example", "7KQ4M2XR"),
		"another key":       testCodeKey(t, "x").codeHMAC(tenant, challenge, "a+x@d.example", "7KQ4M2XR"),
		"another tenant":    k.codeHMAC(uuid.New(), challenge, "a+x@d.example", "7KQ4M2XR"),
		"another challenge": k.codeHMAC(tenant, uuid.New(), "a+x@d.example", "7KQ4M2XR"),
		"another tag":       k.codeHMAC(tenant, challenge, "a+y@d.example", "7KQ4M2XR"),
		"another code":      k.codeHMAC(tenant, challenge, "a+x@d.example", "7KQ4M2XS"),
	} {
		if other, dup := seen[mac]; dup {
			t.Errorf("%s and %s have one HMAC", name, other)
		}
		seen[mac] = name
	}
	again := k.codeHMAC(tenant, challenge, "a+x@d.example", "7KQ4M2XR")
	if _, same := seen[again]; !same {
		t.Error("the same input gives two HMACs")
	}
}

func TestReadAddress(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]address{
		"Ana@Acme.Example":        {full: "ana@acme.example", key: "ana@acme.example", domain: "acme.example"},
		" ana+x+y@acme.example ":  {full: "ana+x+y@acme.example", key: "ana@acme.example", domain: "acme.example"},
		"ana@b\u00fccher.example": {full: "ana@xn--bcher-kva.example", key: "ana@xn--bcher-kva.example", domain: "xn--bcher-kva.example"},
		"ana@B\u00dcCHER.example": {full: "ana@xn--bcher-kva.example", key: "ana@xn--bcher-kva.example", domain: "xn--bcher-kva.example"},
	} {
		if got, ok := readAddress(in); !ok || got != want {
			t.Errorf("readAddress(%q) = %+v, %v, want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "ana", "ana@", "@acme.example", "b\u00fcro@acme.example", "ana@\u00fc_.example", "a@b@c.example", "ana@acme.example\nBcc: b@c.example"} {
		if got, ok := readAddress(in); ok {
			t.Errorf("readAddress(%q) = %+v, want refused", in, got)
		}
	}
}

func TestBrowserToken(t *testing.T) {
	t.Parallel()
	v, hash := newBrowser()
	if got, ok := browserHash(v); !ok || got != hash {
		t.Errorf("browserHash(newBrowser) = %x, %v, want %x", got, ok, hash)
	}
	for _, bad := range []string{"", "x", v + "A", v[:len(v)-1] + "!"} {
		if _, ok := browserHash(bad); ok {
			t.Errorf("browserHash(%q) accepted", bad)
		}
	}
	c := browserCookie(v)
	if c.Name != "__Host-nava_portal_browser" || !c.Secure || !c.HttpOnly || c.Path != "/" || c.Domain != "" {
		t.Errorf("cookie = %+v", c)
	}
}

func TestCodeKeyPrintsNoKey(t *testing.T) {
	t.Parallel()
	if s := fmt.Sprintf("%v %+v %#v", testCodeKey(t, "k"), testCodeKey(t, "k"), testCodeKey(t, "k")); strings.Contains(s, "107") || strings.Contains(s, "kk") {
		t.Errorf("key printed: %s", s)
	}
}
