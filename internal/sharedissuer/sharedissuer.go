// Package sharedissuer knows the OpenID Connect issuers that sign in people of
// many organisations (ADR-017-E3 E3-8). A valid ID token from one of them says
// who someone is, but not which organisation manages the account.
package sharedissuer

import (
	"net/url"
	"strings"
)

// claims has, per shared issuer, the ID token claim that names the managing
// organisation, or "" when none is known. The keys are as normal returns them.
//
// Microsoft's common and organizations addresses are not here: the issuer they
// publish never matches theirs, so a sign-in through them is refused.
//
//nolint:gochecknoglobals // read-only table
var claims = map[string]string{
	"https://accounts.google.com": "hd",
	// Microsoft personal accounts.
	"https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0": "",
}

// Lookup reports whether issuer is shared by many organisations, and the ID
// token claim that names the one managing the account, "" if none is known. A
// trailing slash, the host's case, and an empty port or 443 are ignored here;
// everywhere else an issuer is compared exactly.
func Lookup(issuer string) (claim string, shared bool) {
	claim, shared = claims[normal(issuer)]
	return claim, shared
}

func normal(issuer string) string {
	u, err := url.Parse(issuer)
	if err != nil {
		return ""
	}
	u.Host = strings.ToLower(u.Host)
	if p := u.Port(); p == "" || p == "443" {
		u.Host = strings.TrimSuffix(strings.TrimSuffix(u.Host, p), ":")
	}
	return strings.TrimSuffix(u.String(), "/")
}
