package externalaccess_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
)

func TestPublicMailDomain(t *testing.T) {
	t.Parallel()
	for d, want := range map[string]bool{"gmail.com": true, "yahoo.co.uk": true, "acme.example": false, "mail.gmail.com": false, "": false} {
		if got := externalaccess.PublicMailDomain(d); got != want {
			t.Errorf("PublicMailDomain(%q) = %v, want %v", d, got, want)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][2]string{
		"Ana@Acme.Example":     {"ana@acme.example", "acme.example"},
		"a+Tag@acme.example":   {"a+tag@acme.example", "acme.example"},
		"o'neil@xn--p1ai.test": {"o'neil@xn--p1ai.test", "xn--p1ai.test"},
	} {
		addr, domain, err := externalaccess.NormalizeEmail(in)
		if err != nil || addr != want[0] || domain != want[1] {
			t.Errorf("NormalizeEmail(%q) = %q, %q, %v, want %q", in, addr, domain, err, want)
		}
	}
	for _, in := range []string{
		"", "ana", "@acme.example", "ana@", "ana@acme", "a na@acme.example", "ana@acme.example\r\nBcc: x@y.example",
		"<ana@acme.example>", `"a b"@acme.example`, "a@b@acme.example", ".a@acme.example", "a..b@acme.example",
		"ana@-acme.example", "ana@\u212Aelvin.example", "ana@" + strings.Repeat("b", 64) + ".example", strings.Repeat("a", 65) + "@acme.example",
	} {
		if addr, _, err := externalaccess.NormalizeEmail(in); !errors.Is(err, externalaccess.ErrInvalidEmail) || addr != "" {
			t.Errorf("NormalizeEmail(%q) = %q, %v, want ErrInvalidEmail", in, addr, err)
		}
	}
}
