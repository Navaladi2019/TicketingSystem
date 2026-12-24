package portalhost_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
)

func rules() portalhost.Rules {
	return portalhost.Rules{Domain: "portal.example", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}}
}

func request(host, peer string, headers ...string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/me", nil)
	r.Host, r.RemoteAddr = host, peer
	for i := 0; i < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	return r
}

func TestPortalHost(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"acme.portal.example":      "acme.portal.example",
		"ACME.Portal.Example":      "acme.portal.example",
		"acme.portal.example:8443": "acme.portal.example",
		"acme.portal.example.":     "acme.portal.example",
		"acme.portal.example.:443": "acme.portal.example",
		"acme.portal.example:1:2":  "acme.portal.example",
		"a.b.portal.example":       "a.b.portal.example",
		"portal.example":           "",
		"evilportal.example":       "",
		"acme.portal.example.evil": "",
		"staff.example":            "",
		"[fd00::1]:8080":           "",
		"":                         "",
	} {
		host, ok := rules().Host(request(in, "10.0.0.1:1"))
		if host != want || ok != (want != "") {
			t.Errorf("Host(%q) = %q, %v, want %q", in, host, ok, want)
		}
	}
	if _, ok := (portalhost.Rules{}).Host(request("acme.portal.example", "10.0.0.1:1")); ok {
		t.Error("with no domain set an address is still a portal's")
	}
	if host, ok := rules().Host(request("staff.example", "10.0.0.1:1", "X-Forwarded-Host", "acme.portal.example")); ok {
		t.Errorf("X-Forwarded-Host made %q a portal address", host)
	}
}

func TestClient(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		peer    string
		headers []string
		trusted bool
		want    string
	}{
		"our proxy":          {"10.1.2.3:9", []string{"X-Real-IP", "203.0.113.7"}, true, "203.0.113.7/32"},
		"our proxy, mapped":  {"[::ffff:10.1.2.3]:9", []string{"X-Real-IP", "::ffff:203.0.113.7"}, true, "203.0.113.7/32"},
		"an IPv6 visitor":    {"[fd00::1]:9", []string{"X-Real-IP", "2001:db8:1:2:3:4:5:6"}, true, "2001:db8:1:2::/64"},
		"X-Forwarded-For":    {"10.1.2.3:9", []string{"X-Forwarded-For", "203.0.113.7"}, true, "10.1.2.3/32"},
		"no header":          {"10.1.2.3:9", nil, true, "10.1.2.3/32"},
		"two headers":        {"10.1.2.3:9", []string{"X-Real-IP", "203.0.113.7", "X-Real-IP", "203.0.113.8"}, true, "10.1.2.3/32"},
		"not an address":     {"10.1.2.3:9", []string{"X-Real-IP", "x"}, true, "10.1.2.3/32"},
		"somebody else":      {"192.0.2.1:9", []string{"X-Real-IP", "203.0.113.7"}, false, ""},
		"an unreadable peer": {"@", []string{"X-Real-IP", "203.0.113.7"}, false, ""},
	} {
		got, ok := rules().Client(request("acme.portal.example", c.peer, c.headers...))
		if ok != c.trusted || (ok && got.String() != c.want) {
			t.Errorf("%s: Client = %v, %v, want %s, %v", name, got, ok, c.want, c.trusted)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	t.Parallel()
	dev := rules()
	dev.OriginScheme, dev.OriginPort = "http", "18090"
	const host = "acme.portal.example"
	for name, c := range map[string]struct {
		rules  portalhost.Rules
		origin []string
		want   bool
	}{
		"this host":       {rules(), []string{"Origin", "https://acme.portal.example"}, true},
		"missing":         {rules(), nil, false},
		"null":            {rules(), []string{"Origin", "null"}, false},
		"a sibling":       {rules(), []string{"Origin", "https://beta.portal.example"}, false},
		"http":            {rules(), []string{"Origin", "http://acme.portal.example"}, false},
		"a port":          {rules(), []string{"Origin", "https://acme.portal.example:8443"}, false},
		"twice":           {rules(), []string{"Origin", "https://acme.portal.example", "Origin", "https://beta.portal.example"}, false},
		"dev":             {dev, []string{"Origin", "http://acme.portal.example:18090"}, true},
		"dev, production": {dev, []string{"Origin", "https://acme.portal.example"}, false},
	} {
		if got := c.rules.SameOrigin(request(host, "10.0.0.1:1", c.origin...), host); got != c.want {
			t.Errorf("%s: SameOrigin = %v, want %v", name, got, c.want)
		}
	}
}
