// Package portalhost holds the rules by which nava-core and nava-portal read a
// request that arrives on a tenant's portal address (ADR-017 D6, D7): which
// hosts are portal addresses, which peers may say so, where the visitor comes
// from, and which Origin a write needs. It chooses no tenant.
package portalhost

import (
	"net/http"
	"net/netip"
	"strings"
)

// Rules are the operator's settings. The zero Rules has no portal address, so
// outside access is off.
type Rules struct {
	// Domain is NAVA_PORTAL_DOMAIN, lower case, with no dot at either end.
	Domain string
	// TrustedProxies is NAVA_TRUSTED_PROXIES: the peers whose Host and
	// X-Real-IP are believed.
	TrustedProxies []netip.Prefix
	// OriginScheme and OriginPort are NAVA_PORTAL_ORIGIN_SCHEME and _PORT, for
	// development. Empty means https and no port.
	OriginScheme, OriginPort string
}

// Host returns r's host, lower-cased and without its port, and whether it is a
// portal address. A trailing dot is dropped: "acme.portal.example." names the
// same address, and must not be taken for a staff one. Only the Host header
// counts, never X-Forwarded-Host.
func (c Rules) Host(r *http.Request) (string, bool) {
	if c.Domain == "" {
		return "", false
	}
	host, _, _ := strings.Cut(r.Host, ":")
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if !strings.HasSuffix(host, "."+c.Domain) {
		return "", false
	}
	return host, true
}

// Client returns the network the visitor comes from, and false when the peer
// is not one of our proxies: nothing such a peer says is believed. The network
// is one IPv4 address, or an IPv6 /64, which is what one visitor is given. A
// proxy that sends no single valid X-Real-IP is counted as the visitor itself,
// so a wrong setting limits too much, never too little.
func (c Rules) Client(r *http.Request) (netip.Prefix, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Prefix{}, false
	}
	peer := ap.Addr().Unmap().WithZone("")
	trusted := false
	for _, p := range c.TrustedProxies {
		trusted = trusted || p.Contains(peer)
	}
	if !trusted {
		return netip.Prefix{}, false
	}
	if vals := r.Header.Values("X-Real-IP"); len(vals) == 1 {
		if a, err := netip.ParseAddr(vals[0]); err == nil {
			return network(a.Unmap().WithZone("")), true
		}
	}
	return network(peer), true
}

func network(a netip.Addr) netip.Prefix {
	bits := 64
	if a.Is4() {
		bits = 32
	}
	p, _ := a.Prefix(bits)
	return p
}

// Origin is the one Origin a write to host may carry.
func (c Rules) Origin(host string) string {
	scheme, port := c.OriginScheme, c.OriginPort
	if scheme == "" {
		scheme = "https"
	}
	if port != "" {
		port = ":" + port
	}
	return scheme + "://" + host + port
}

// SameOrigin reports whether r carries exactly one Origin, and it is host's.
func (c Rules) SameOrigin(r *http.Request, host string) bool {
	vals := r.Header.Values("Origin")
	return len(vals) == 1 && vals[0] == c.Origin(host)
}
