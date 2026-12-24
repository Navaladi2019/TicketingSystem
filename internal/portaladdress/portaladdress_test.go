package portaladdress

import (
	"errors"
	"strings"
	"testing"
)

func TestHost(t *testing.T) {
	t.Parallel()
	if h, err := Host("acme-2", "portal.example"); err != nil || h != "acme-2.portal.example" {
		t.Errorf("Host = %q, %v", h, err)
	}
	for _, slug := range []string{"", "Acme", "a.b", "-a", "a-", "a_b", "acme ", "xn--80ak6aa92e", "acme\n", strings.Repeat("a", 64)} {
		if h, err := Host(slug, "portal.example"); !errors.Is(err, ErrInvalidSlug) || h != "" {
			t.Errorf("Host(%q) = %q, %v, want refused", slug, h, err)
		}
	}
	if _, err := Host("acme", strings.Repeat("a", 250)); !errors.Is(err, ErrInvalidSlug) {
		t.Errorf("a host over 253 bytes = %v, want refused", err)
	}
}
