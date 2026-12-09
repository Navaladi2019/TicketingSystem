package keycloak

import (
	"strings"
	"testing"
)

func TestDisplayNameNeverHoldsAnEmailOrUsername(t *testing.T) {
	attr := func(v ...string) map[string][]string { return map[string][]string{"displayName": v} }
	for _, tc := range []struct {
		name string
		user kcUser
		want string
	}{
		{"first and last", kcUser{FirstName: " Ada ", LastName: "Lovelace"}, "Ada Lovelace"},
		{"first only", kcUser{FirstName: "Ada"}, "Ada"},
		{"the IdP display name", kcUser{Attributes: attr("Ada L.")}, "Ada L."},
		{"nothing", kcUser{Email: "ada@x.test", Username: "ada"}, ""},
		{"an email as the name", kcUser{FirstName: "ada@x.test"}, ""},
		{"an email, then a display name", kcUser{FirstName: "ada@x.test", Attributes: attr("Ada")}, "Ada"},
		{"the username as the name", kcUser{FirstName: "ADA", Username: "ada"}, ""},
		{"two display names", kcUser{Attributes: attr("a", "b")}, ""},
		{"a bidi override", kcUser{FirstName: "Ada \u202eevoL\u202c", LastName: "Lovelace"}, "Ada evoL Lovelace"},
		{"zero-width and BOM", kcUser{FirstName: "\ufeffA\u200bd\u200da"}, "Ada"},
		{"control characters", kcUser{FirstName: "Ada\x00\x07\tL\nx"}, "Ada L x"},
		{"only format characters", kcUser{FirstName: "\u202e\u2066"}, ""},
		{"bounded", kcUser{FirstName: strings.Repeat("é", 300)}, strings.Repeat("é", maxDisplayNameRunes)},
	} {
		if got := displayName(tc.user); got != tc.want {
			t.Errorf("%s: displayName = %q, want %q", tc.name, got, tc.want)
		}
	}
}
