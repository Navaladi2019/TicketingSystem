package keycloak

import (
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// ADR-029 D3a: the operator's issuer, name and email come from the validated
// token. A name or email the platform cannot use counts as missing, and the
// token still resolves.
func TestResolveOperatorProfile(t *testing.T) {
	t.Parallel()
	h := newHarness(t, []string{realmNava})
	max255 := strings.Repeat("é", 255)
	for name, tc := range map[string]struct {
		name, email         any // nil leaves the claim out
		wantName, wantEmail string
	}{
		"both":                    {"Pat Nine", "pat@nava.test", "Pat Nine", "pat@nava.test"},
		"trimmed":                 {"  Pat Nine ", " pat@nava.test  ", "Pat Nine", "pat@nava.test"},
		"neither":                 {nil, nil, "", ""},
		"no email":                {"Pat Nine", nil, "Pat Nine", ""},
		"blank":                   {"   ", "", "", ""},
		"not strings":             {[]string{"Pat Nine"}, 7, "", ""},
		"255 characters":          {max255, "pat@nava.test", max255, "pat@nava.test"},
		"256 characters":          {max255 + "x", strings.Repeat("a", 256), "", ""},
		"control character":       {"Pat\u0000Nine", "pat@nava.test\r\nX: y", "", ""},
		"C1 control character":    {"Pat\u0085Nine", "pat\u007f@nava.test", "", ""},
		"control character first": {"\nPat Nine", "\tpat@nava.test", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := h.idp.operatorClaims(realmNava, h.clock.now())
			if tc.name != nil {
				c["name"] = tc.name
			}
			if tc.email != nil {
				c["email"] = tc.email
			}
			c["email_verified"] = false // not checked: only administrators set the address
			got, err := h.a.ResolveOperator(t.Context(), sign(t, h.idp.signer(realmNava), c))
			if err != nil {
				t.Fatal(err)
			}
			want := identity.Operator{PrincipalID: defaultSub, Issuer: h.idp.issuer(realmNava), Name: tc.wantName, Email: tc.wantEmail}
			if got.PrincipalID != want.PrincipalID || got.Issuer != want.Issuer || got.Name != want.Name || got.Email != want.Email {
				t.Errorf("got  %q %q %q %q\nwant %q %q %q %q", got.PrincipalID, got.Issuer, got.Name, got.Email, want.PrincipalID, want.Issuer, want.Name, want.Email)
			}
		})
	}
}
