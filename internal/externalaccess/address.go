package externalaccess

import (
	"errors"
	"regexp"
	"strings"
)

// ErrInvalidDomain and ErrInvalidEmail never carry the value.
var (
	ErrInvalidDomain = errors.New("externalaccess: not a mail domain")
	ErrInvalidEmail  = errors.New("externalaccess: not an email address")
)

const (
	maxDomainBytes = 253
	maxLabelBytes  = 63
	maxLocalBytes  = 64
	maxEmailBytes  = 254
)

var (
	// domainPattern is the CHECK on external_customer_domain.domain.
	domainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	// localPattern is the dot-atom of RFC 5322; a quoted local part is refused.
	localPattern = regexp.MustCompile("^[a-z0-9!#$%&'*+/=?^_`{|}~-]+(\\.[a-z0-9!#$%&'*+/=?^_`{|}~-]+)*$")
)

// NormalizeDomain returns a mail domain as it is stored and compared: lower
// case, ASCII. A domain with other letters must be given in its punycode form
// (xn--…); one that is not is refused.
func NormalizeDomain(v string) (string, error) {
	d := lowerASCII(v)
	if len(d) > maxDomainBytes || !domainPattern.MatchString(d) {
		return "", ErrInvalidDomain
	}
	for label := range strings.SplitSeq(d, ".") {
		if len(label) > maxLabelBytes {
			return "", ErrInvalidDomain
		}
	}
	return d, nil
}

// NormalizeEmail returns an address as external_invitation.email and
// external_identity.subject hold it, the whole address in lower case with any
// +tag kept, and its domain (external_identity.email_domain).
func NormalizeEmail(v string) (address, domain string, err error) {
	local, host, ok := strings.Cut(lowerASCII(v), "@")
	if !ok || len(v) > maxEmailBytes || len(local) > maxLocalBytes || !localPattern.MatchString(local) {
		return "", "", ErrInvalidEmail
	}
	if domain, err = NormalizeDomain(host); err != nil {
		return "", "", ErrInvalidEmail
	}
	return local + "@" + domain, domain, nil
}

// PublicMailDomain reports whether d, in lower case, is a public mail
// provider: its addresses belong to no company.
func PublicMailDomain(d string) bool {
	switch d {
	case "gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "live.com", "msn.com", "yahoo.com",
		"ymail.com", "aol.com", "icloud.com", "me.com", "mac.com", "proton.me", "protonmail.com", "pm.me",
		"gmx.com", "gmx.net", "mail.com", "zoho.com", "yandex.com", "yandex.ru", "mail.ru", "qq.com",
		"163.com", "126.com", "fastmail.com", "tutanota.com", "hey.com", "yahoo.co.uk", "yahoo.co.in",
		"hotmail.co.uk", "live.co.uk", "web.de":
		return true
	}
	return false
}

// lowerASCII lower-cases A to Z only. strings.ToLower would also turn letters
// such as the Kelvin sign into ASCII, so two addresses could become one.
func lowerASCII(v string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, v)
}
