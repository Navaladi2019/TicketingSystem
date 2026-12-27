package config

import (
	"errors"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
)

// Portal configures the addresses outside users sign in on (ADR-017 D5, D6).
// With no Rules.Domain there are none, and outside access is off.
type Portal struct {
	// Rules holds NAVA_PORTAL_DOMAIN, NAVA_TRUSTED_PROXIES and, for a
	// development stack with no TLS, NAVA_PORTAL_ORIGIN_SCHEME and
	// NAVA_PORTAL_ORIGIN_PORT.
	Rules portalhost.Rules
	// Key is NAVA_PORTAL_SESSION_KEY, 32 bytes as base64, the same in nava-core
	// and nava-portal. It is never logged or echoed in an error.
	Key portalcookie.Key
	// CodeKey is NAVA_PORTAL_CODE_KEY, the same in nava-core and nava-portal.
	// Load sets it. nava-portal keeps its own in PortalService.CodeKey and
	// leaves this one zero.
	CodeKey guestcode.Key
}

// portalDomain is a lower-case DNS name of two labels or more.
var portalDomain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// portalCodeKey reads nava-core's NAVA_PORTAL_CODE_KEY. It is apart from
// portal because nava-portal checks the key itself (LoadPortalService) and
// would report it twice. Without a domain the key is not read.
func (r *reader) portalCodeKey(domain string) guestcode.Key {
	if domain == "" {
		return guestcode.Key{}
	}
	key, err := guestcode.ParseKey(r.set("NAVA_PORTAL_CODE_KEY"))
	switch {
	case err != nil:
		r.errs = append(r.errs, errors.New("NAVA_PORTAL_CODE_KEY: required with NAVA_PORTAL_DOMAIN; want 32 random bytes as base64"))
	case r.sameKey("NAVA_PORTAL_SESSION_KEY", "NAVA_PORTAL_CODE_KEY"):
		r.errs = append(r.errs, errors.New(sameKeyMsg))
	}
	return key
}

// portal reads the portal variables. Errors name the variable only. The rest
// is not read without a domain.
func (r *reader) portal() Portal {
	domain := strings.ToLower(strings.TrimSpace(r.set("NAVA_PORTAL_DOMAIN")))
	if domain == "" {
		return Portal{}
	}
	fail := func(msg string) { r.errs = append(r.errs, errors.New(msg)) }
	// 189 leaves room for a 63-character tenant label in a 253-character name.
	if len(domain) > 189 || !portalDomain.MatchString(domain) {
		fail("NAVA_PORTAL_DOMAIN: want a DNS name such as portal.example.com")
	}
	p := Portal{Rules: portalhost.Rules{Domain: domain, OriginScheme: r.set("NAVA_PORTAL_ORIGIN_SCHEME"), OriginPort: r.set("NAVA_PORTAL_ORIGIN_PORT")}}
	var err error
	if p.Key, err = portalcookie.ParseKey(r.set("NAVA_PORTAL_SESSION_KEY")); err != nil {
		fail("NAVA_PORTAL_SESSION_KEY: required with NAVA_PORTAL_DOMAIN; want 32 random bytes as base64")
	}
	for entry := range strings.SplitSeq(r.set("NAVA_TRUSTED_PROXIES"), ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(entry))
		if err != nil || prefix.Bits() == 0 {
			// A /0 would trust everyone's X-Real-IP and Host.
			fail("NAVA_TRUSTED_PROXIES: required with NAVA_PORTAL_DOMAIN; want comma-separated networks such as 10.0.0.0/8, never /0")
			break
		}
		p.Rules.TrustedProxies = append(p.Rules.TrustedProxies, prefix.Masked())
	}
	if s := p.Rules.OriginScheme; s != "" && s != "http" && s != "https" {
		fail("NAVA_PORTAL_ORIGIN_SCHEME: want http or https")
	}
	if port := p.Rules.OriginPort; port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			fail("NAVA_PORTAL_ORIGIN_PORT: want a port number")
		}
	}
	return p
}
